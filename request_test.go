package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// ask は、番号を付けた要求を送り、応答の番号が同じことを確かめる。
func ask(ctx context.Context, c *Client, n int) error {
	data, err := c.request(ctx, "TestRequest", map[string]int{"n": n})
	if err != nil {
		return err
	}
	if want := fmt.Sprintf(`{"n":%d}`, n); string(data) != want {
		return fmt.Errorf("data = %s, want %s", data, want)
	}
	return nil
}

func echo(c *websocket.Conn, m message) {
	b, _ := json.Marshal(m["data"])
	reply(c, m.id(), "TestResponse", string(b))
}

func serveEcho(c *websocket.Conn) {
	for m := read(c); m != nil; m = read(c) {
		echo(c, m)
	}
}

func TestR2_1_RequestFormat(t *testing.T) {
	type frame struct {
		typ  websocket.MessageType
		body []byte
	}
	got := make(chan frame, 2)
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		for {
			typ, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			got <- frame{typ, b}
			var m message
			json.Unmarshal(b, &m)
			reply(c, m.id(), "APIStateResponse", `{}`)
		}
	})})
	tests := []struct {
		name string
		data any
		want message
	}{
		{"no data", nil, message{
			"apiName": "VTubeStudioPublicAPI", "apiVersion": "1.0", "messageType": "APIStateRequest",
		}},
		{"data", map[string]any{"a": "b"}, message{
			"apiName": "VTubeStudioPublicAPI", "apiVersion": "1.0", "messageType": "APIStateRequest",
			"data": map[string]any{"a": "b"},
		}},
	}
	ids := map[string]bool{}
	for _, tt := range tests {
		if _, err := c.request(t.Context(), "APIStateRequest", tt.data); err != nil {
			t.Fatal(err)
		}
		f := await(t, got)
		if f.typ != websocket.MessageText {
			t.Errorf("%s: type = %v", tt.name, f.typ)
		}
		var m message
		if err := json.Unmarshal(f.body, &m); err != nil {
			t.Fatal(err)
		}
		id := m.id()
		if !regexp.MustCompile(`^[\x21-\x7e]{1,64}$`).MatchString(id) {
			t.Errorf("%s: requestID = %q", tt.name, id)
		}
		if ids[id] {
			t.Errorf("%s: requestID %q が重なっている", tt.name, id)
		}
		ids[id] = true
		delete(m, "requestID")
		if !reflect.DeepEqual(m, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, m, tt.want)
		}
	}
}

func TestR2_2_OutOfOrderResponses(t *testing.T) {
	const n = 20
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		var all []message
		for range n {
			all = append(all, read(c))
		}
		for i := range all {
			echo(c, all[n-1-i])
		}
		drain(c)
	})})
	errs := make(chan error, n)
	for i := range n {
		go func() { errs <- ask(t.Context(), c, i) }()
	}
	for range n {
		if err := await(t, errs); err != nil {
			t.Error(err)
		}
	}
}

func TestR2_3_UnknownEnvelopeFields(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		m := read(c)
		send(c, fmt.Sprintf(`{"futureField":{"x":[1]},"requestID":%q,"messageType":"TestResponse","data":{"n":1}}`, m.id()))
		drain(c)
	})})
	if err := ask(t.Context(), c, 1); err != nil {
		t.Error(err)
	}
}

func TestR2_4_UnmatchedMessages(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		m := read(c)
		reply(c, "someone-else", "TestResponse", `{"n":999}`)
		reply(c, "", "ModelLoadedEvent", `{}`)
		for _, s := range []string{`{}`, `null`, `[]`, `123`, `"x"`, `{"requestID":5}`} {
			send(c, s)
		}
		echo(c, m)
		serveEcho(c)
	})})
	for i := range 2 {
		if err := ask(t.Context(), c, i); err != nil {
			t.Error(err)
		}
	}
}

func TestR2_5_CancelOneRequest(t *testing.T) {
	received := make(chan message, 10)
	release := make(chan struct{})
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		var held []message
		for range 3 {
			m := read(c)
			held = append(held, m)
			received <- m
		}
		<-release
		for _, m := range held { // 中断した要求にも、遅れて返す
			echo(c, m)
		}
		for m := read(c); m != nil; m = read(c) {
			received <- m
			echo(c, m)
		}
	})})
	canceled, cancel := context.WithCancel(t.Context())
	expired, cancel2 := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel2()
	e1, e2, e3 := make(chan error, 1), make(chan error, 1), make(chan error, 1)
	go func() { e1 <- ask(canceled, c, 1) }()
	go func() { e2 <- ask(expired, c, 2) }()
	go func() { e3 <- ask(t.Context(), c, 3) }()
	for range 3 {
		await(t, received)
	}
	cancel()
	if err := await(t, e1); !errors.Is(err, context.Canceled) {
		t.Errorf("中断: %v", err)
	}
	if err := await(t, e2); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("期限切れ: %v", err)
	}
	c.mu.Lock()
	if len(c.session.pending) != 1 {
		t.Errorf("中断の後、待ち行列に%d件ある", len(c.session.pending))
	}
	c.mu.Unlock()
	close(release)
	if err := await(t, e3); err != nil {
		t.Errorf("他の要求: %v", err)
	}
	// すでに中断されていれば、送らない。
	if err := ask(canceled, c, 4); !errors.Is(err, context.Canceled) {
		t.Errorf("送る前の中断: %v", err)
	}
	if err := ask(t.Context(), c, 5); err != nil {
		t.Errorf("その後の要求: %v", err)
	}
	if n := await(t, received)["data"].(map[string]any)["n"]; n != 5.0 {
		t.Errorf("中断済みの要求が送られた: n = %v", n)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.session.pending) != 0 {
		t.Errorf("待ち行列に%d件残っている", len(c.session.pending))
	}
}

// 同じ要求に応答が2回届いても、読む係は止まらない。
func TestR2_4_DuplicateResponse(t *testing.T) {
	s := newSession(&Client{}, nil, nil)
	id, _ := s.register()
	done := make(chan bool, 1)
	go func() {
		s.deliver([]byte(`{"requestID":"` + id + `"}`))
		done <- s.deliver([]byte(`{"requestID":"` + id + `"}`))
	}()
	if !await(t, done) {
		t.Error("読めるJSONが拒まれた")
	}
}

// 待つ側がいなくなった直後に応答が届いても、読む係は止まらない。
func TestR2_5_DeliverWithoutReceiver(t *testing.T) {
	s := newSession(&Client{}, nil, nil)
	id, _ := s.register()
	done := make(chan bool, 1)
	go func() { done <- s.deliver([]byte(`{"requestID":"` + id + `"}`)) }()
	if !await(t, done) {
		t.Error("読めるJSONが拒まれた")
	}
}

// 相手が読まず、書き込みが詰まっていても、中断したらすぐに戻る。
func TestR2_5_CancelWhileWriting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop := make(chan struct{})
		t.Cleanup(func() { close(stop) })
		c := mustDial(t, pipeServer(t, nil, func(*websocket.Conn) { <-stop }))
		start := time.Now()
		errs := make(chan error, 2)
		for i := range 2 { // 1つは書き込み中、もう1つは書く順番を待つ
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			go func() { errs <- ask(ctx, c, i) }()
		}
		for range 2 {
			if err := <-errs; !errors.Is(err, context.DeadlineExceeded) {
				t.Error(err)
			}
		}
		if d := time.Since(start); d != time.Second {
			t.Errorf("%v かかった", d)
		}
		if c.Err() != nil {
			t.Errorf("接続が終わった: %v", c.Err())
		}
	})
}

func TestR2_6_NoBuiltInTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			m := read(c)
			go func() {
				time.Sleep(24 * time.Hour)
				echo(c, m)
			}()
			drain(c)
		}))
		start := time.Now()
		if err := ask(context.Background(), c, 1); err != nil {
			t.Error(err)
		}
		if d := time.Since(start); d != 24*time.Hour {
			t.Errorf("%v 待った", d)
		}
	})
}

// failsAll は、2つの要求が待っている間に after を行い、両方が切断になることを確かめる。
func failsAll(t *testing.T, after func(*websocket.Conn)) *Client {
	t.Helper()
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		read(c)
		read(c)
		after(c)
	})})
	errs := make(chan error, 2)
	for i := range 2 {
		go func() { errs <- ask(t.Context(), c, i) }()
	}
	for range 2 {
		if err := await(t, errs); !errors.Is(err, ErrDisconnected) || errors.Is(err, ErrClosed) {
			t.Errorf("err = %v", err)
		}
	}
	return c
}

func TestR2_7_InvalidJSON(t *testing.T) {
	for _, s := range []string{`{"requestID":`, `not json`, ``} {
		t.Run(s, func(t *testing.T) {
			ended := make(chan struct{})
			failsAll(t, func(c *websocket.Conn) {
				send(c, s)
				drain(c) // 相手から切られたら戻る
				close(ended)
			})
			await(t, ended)
		})
	}
}

func TestR2_8_MessageSize(t *testing.T) {
	const limit = 10485760
	big := func(id string, size int) string {
		head := fmt.Sprintf(`{"requestID":%q,"messageType":"TestResponse","data":{"n":1},"pad":"`, id)
		return head + strings.Repeat("a", size-len(head)-2) + `"}`
	}
	t.Run("limit", func(t *testing.T) {
		c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
			s := big(read(c).id(), limit)
			if len(s) != limit {
				panic(len(s))
			}
			send(c, s)
			drain(c)
		})})
		if err := ask(t.Context(), c, 1); err != nil {
			t.Error(err)
		}
	})
	t.Run("over", func(t *testing.T) {
		failsAll(t, func(c *websocket.Conn) { send(c, big("1", limit+1)); drain(c) })
	})
}

func TestR5_1_APIErrorKeepsConnection(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		reply(c, read(c).id(), "APIError", `{"errorID":50,"message":"User has denied API access for your plugin."}`)
		serveEcho(c)
	})})
	err := ask(t.Context(), c, 1)
	var api *APIError
	if !errors.As(err, &api) || api.ID != 50 || api.Message != "User has denied API access for your plugin." {
		t.Errorf("err = %v", err)
	}
	if err := ask(t.Context(), c, 2); err != nil {
		t.Errorf("次の要求: %v", err)
	}
}

func TestR5_4_UnexpectedResponse(t *testing.T) {
	tests := []struct{ name, messageType, data string }{
		{"other type", "OtherResponse", `{"private":"SECRET"}`},
		{"request type", "TestRequest", `{"private":"SECRET"}`},
		{"no type", "", `{"private":"SECRET"}`},
		{"error without id", "APIError", `{"message":"SECRET"}`},
		{"error with wrong data", "APIError", `"SECRET"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
				reply(c, read(c).id(), tt.messageType, tt.data)
				serveEcho(c)
			})})
			err := ask(t.Context(), c, 1)
			if !errors.Is(err, ErrUnexpectedResponse) {
				t.Errorf("err = %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "SECRET") {
				t.Errorf("応答の中身が出ている: %v", err)
			}
			if err := ask(t.Context(), c, 2); err != nil {
				t.Errorf("次の要求: %v", err)
			}
		})
	}
}

// 送信、中断、終了を同時に行う。go test -race で見る。
func TestQ2_ConcurrentUse(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, serveEcho)})
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			for j := range 20 {
				ctx, cancel := context.WithCancel(t.Context())
				if j%3 == 0 {
					go cancel()
				}
				err := ask(ctx, c, i*100+j)
				if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrClosed) {
					t.Error(err)
				}
				cancel()
				c.Err()
			}
			if i == 49 {
				c.Close()
			}
		})
	}
	wg.Wait()
}
