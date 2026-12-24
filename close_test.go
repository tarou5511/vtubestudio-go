package vts

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestR6_1_R6_2_R6_8_Disconnect(t *testing.T) {
	for name, cut := range map[string]func(*websocket.Conn){
		"abrupt":      func(c *websocket.Conn) { c.CloseNow() },
		"close frame": func(c *websocket.Conn) { c.Close(websocket.StatusGoingAway, "bye") },
	} {
		t.Run(name, func(t *testing.T) {
			c := failsAll(t, cut)
			await(t, c.Done())
			if err := c.Err(); !errors.Is(err, ErrDisconnected) || err.Error() == ErrDisconnected.Error() {
				t.Errorf("原因が分からない: %v", err)
			}
			if err := ask(t.Context(), c, 9); !errors.Is(err, ErrDisconnected) {
				t.Errorf("切断の後の要求: %v", err)
			}
			// 先に起きた切断が、原因として残る。
			if err := c.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
			if err := c.Err(); !errors.Is(err, ErrDisconnected) || errors.Is(err, ErrClosed) {
				t.Errorf("Close の後の Err: %v", err)
			}
		})
	}
}

// 要求を送っていなくても、切断が分かる。
func TestR6_8_DoneWithoutRequest(t *testing.T) {
	cut := make(chan struct{})
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) { <-cut })})
	select {
	case <-c.Done():
		t.Fatal("接続中なのに Done が閉じている")
	default:
	}
	if err := c.Err(); err != nil {
		t.Fatalf("接続中の Err: %v", err)
	}
	close(cut)
	await(t, c.Done())
	if !errors.Is(c.Err(), ErrDisconnected) {
		t.Errorf("Err = %v", c.Err())
	}
}

// 返事をしない相手でも、待っている要求はすぐに、Close は5秒以内に終わる。
// synctest は、残ったgoroutineがあれば失敗する(Q3)。
func TestR6_3_R6_4_Q3_CloseSilentPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop := make(chan struct{})
		t.Cleanup(func() { close(stop) })
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) { read(c); <-stop }))
		start := time.Now()
		waited := make(chan time.Duration, 1)
		go func() {
			if err := ask(t.Context(), c, 1); !errors.Is(err, ErrClosed) || errors.Is(err, ErrDisconnected) {
				t.Errorf("err = %v", err)
			}
			waited <- time.Since(start)
		}()
		synctest.Wait()
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		// 本物の時計では少し遅れるので、ちょうど5秒でも失敗にする。
		if d := time.Since(start); d >= 5*time.Second {
			t.Errorf("Close に %v かかった", d)
		}
		if d := <-waited; d != 0 {
			t.Errorf("待っていた要求に %v かかった", d)
		}
	})
}

func TestR6_4_CloseHandshake(t *testing.T) {
	status := make(chan websocket.StatusCode, 1)
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		_, _, err := c.Read(context.Background())
		status <- websocket.CloseStatus(err)
	})})
	c.Close()
	if s := await(t, status); s != websocket.StatusNormalClosure {
		t.Errorf("status = %v", s)
	}
}

func TestR6_5_R6_6_CloseTwice(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, serveEcho)})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := c.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		})
	}
	wg.Wait()
	if err := c.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := ask(t.Context(), c, 1); !errors.Is(err, ErrClosed) || errors.Is(err, ErrDisconnected) {
		t.Errorf("閉じた後の要求: %v", err)
	}
	await(t, c.Done())
	if !errors.Is(c.Err(), ErrClosed) {
		t.Errorf("Err = %v", c.Err())
	}
}

// Close が戻ったときには、もうgoroutineが残っていない。
func TestQ3_CloseWaitsForGoroutines(t *testing.T) {
	url := rawServer(t, serveEcho)
	buf := make([]byte, 1<<20)
	for range 200 {
		c, err := Dial(t.Context(), &Options{URL: url})
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if s := string(buf[:runtime.Stack(buf, true)]); strings.Contains(s, "vtubestudio-go.(*Client).") {
			t.Fatalf("goroutineが残っている:\n%s", s)
		}
	}
}

// 切れたときは、Close を呼ばなくてもgoroutineが残らない。
func TestQ3_NoLeakAfterDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := Dial(t.Context(), pipeServer(t, nil, func(c *websocket.Conn) { read(c) }))
		if err != nil {
			t.Fatal(err)
		}
		if err := ask(t.Context(), c, 1); !errors.Is(err, ErrDisconnected) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestR6_7_Ping(t *testing.T) {
	t.Run("alive", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var pings []time.Duration
			start := time.Now()
			c := mustDial(t, pipeServer(t, &websocket.AcceptOptions{
				OnPingReceived: func(context.Context, []byte) bool {
					pings = append(pings, time.Since(start))
					return true
				},
			}, serveEcho))
			time.Sleep(time.Hour + time.Second)
			if err := ask(t.Context(), c, 1); err != nil {
				t.Errorf("1時間後の要求: %v", err)
			}
			if len(pings) != 180 || pings[0] != 20*time.Second || pings[179] != time.Hour {
				t.Errorf("pingが%d回", len(pings))
			}
		})
	})
	t.Run("no pong", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := mustDial(t, pipeServer(t, &websocket.AcceptOptions{
				OnPingReceived: func(context.Context, []byte) bool { return false },
			}, drain))
			start := time.Now()
			if err := ask(t.Context(), c, 1); !errors.Is(err, ErrDisconnected) {
				t.Errorf("err = %v", err)
			}
			if d := time.Since(start); d != 40*time.Second {
				t.Errorf("%v で気づいた", d)
			}
		})
	})
}
