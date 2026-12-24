# 偽の時計で試す

`synctest` の中では、全部のgoroutineが待ちに入ると時計が進む。本物の通信で待っている間は進まないので、`net.Pipe` でつなぐ。

次のコードは、`coder/websocket` v1.8.17 と Go 1.27.5 で `-race` を付けて動作を確かめた(2026-12-24)。0.5秒ごとの送信1時間分が約0.2秒で終わる。

- goroutineが残っていると、テストは終わらずに失敗する。最後に、接続、`Transport`、サーバーを必ず閉じる
- 値を確かめる前に `synctest.Wait()` を呼び、相手が読み終わるのを待つ

```go
package vts_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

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

// 偽の時計で1時間、0.5秒ごとに送る。
func TestKeepAliveFakeClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &pipeListener{ch: make(chan net.Conn), done: make(chan struct{})}
		got := 0
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			for {
				if _, _, err := c.Read(context.Background()); err != nil {
					return
				}
				got++
			}
		})}
		go srv.Serve(l)
		tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			a, b := net.Pipe()
			l.ch <- b
			return a, nil
		}}
		ctx, cancel := context.WithCancel(context.Background())
		c, _, err := websocket.Dial(ctx, "ws://vts/", &websocket.DialOptions{HTTPClient: &http.Client{Transport: tr}})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		tick := time.NewTicker(500 * time.Millisecond)
		for range 7200 {
			<-tick.C
			if err := c.Write(ctx, websocket.MessageText, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
		}
		tick.Stop()
		synctest.Wait()
		if got != 7200 || time.Since(start) != time.Hour {
			t.Fatalf("got %d in %v", got, time.Since(start))
		}
		c.CloseNow()
		cancel()
		tr.CloseIdleConnections()
		if err := srv.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	})
}
```
