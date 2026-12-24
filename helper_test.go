package vts

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// rawServer は、本物のTCPで待ち受け、接続ごとに h を呼ぶ。接続先を返す。
func rawServer(t *testing.T, h func(*websocket.Conn)) string {
	t.Helper()
	s := httptest.NewServer(accept(nil, h))
	t.Cleanup(s.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http")
}

func accept(opts *websocket.AcceptOptions, h func(*websocket.Conn)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, opts)
		if err != nil {
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(-1)
		h(c)
	}
}

type pipeListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// pipeServer は、偽の時計(synctest)で使うメモリ上のサーバー。
func pipeServer(t *testing.T, opts *websocket.AcceptOptions, h func(*websocket.Conn)) *Options {
	l := &pipeListener{ch: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: accept(opts, h)}
	go srv.Serve(l)
	tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		l.ch <- b
		return a, nil
	}}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		srv.Close()
	})
	return &Options{httpClient: &http.Client{Transport: tr}}
}

func mustDial(t *testing.T, opts *Options) *Client {
	t.Helper()
	c, err := Dial(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// drain は、接続が終わるまで読み捨てる。
func drain(c *websocket.Conn) {
	for {
		if _, _, err := c.Read(context.Background()); err != nil {
			return
		}
	}
}

// message は、テストの側で読み書きするメッセージ。vts の型は使わない。
type message map[string]any

func (m message) id() string { s, _ := m["requestID"].(string); return s }

// read は、次の要求を読む。接続が終わったら nil を返す。
func read(c *websocket.Conn) message {
	_, b, err := c.Read(context.Background())
	if err != nil {
		return nil
	}
	var m message
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	return m
}

func send(c *websocket.Conn, s string) {
	c.Write(context.Background(), websocket.MessageText, []byte(s))
}

func reply(c *websocket.Conn, id, messageType, data string) {
	send(c, fmt.Sprintf(`{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","timestamp":1625405710728,`+
		`"messageType":%q,"requestID":%q,"data":%s}`, messageType, id, data))
}

// await は、ch から1つ受け取る。止まったままなら失敗にする。
func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("5秒待っても届かない")
		panic("unreachable")
	}
}
