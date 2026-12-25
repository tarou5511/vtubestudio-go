package vts

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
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

// 要求を送っている最中に切られても、相手が示した理由が残る。
func TestR6_8_ReasonWhileSending(t *testing.T) {
	url := rawServer(t, func(c *websocket.Conn) {
		read(c)
		c.Close(websocket.StatusGoingAway, "shutting-down")
	})
	lost := 0
	for range 30 {
		c := mustDial(t, &Options{URL: url})
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				for c.Err() == nil {
					ask(t.Context(), c, i)
				}
			})
		}
		wg.Wait()
		if !strings.Contains(c.Err().Error(), "shutting-down") {
			lost++
		}
		c.Close()
	}
	if lost > 0 {
		t.Errorf("30回中%d回、理由が消えた", lost)
	}
}

// 閉じた接続への書き込みの失敗は、原因として記録しない。
func TestR6_8_ClosedWriteIsNotCause(t *testing.T) {
	c := &Client{done: make(chan struct{}), secrets: newSecrets()}
	defer func() {
		if recover() != nil || c.Err() != nil {
			t.Errorf("記録された: %v", c.Err())
		}
	}()
	newSession(c, nil, nil).sendFailed(fmt.Errorf("write: %w", net.ErrClosed))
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

// 前の要求の書き込みが詰まり、送る順番を待っている要求も、閉じるとすぐに終わる。
func TestR6_3_CloseWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop := make(chan struct{})
		t.Cleanup(func() { close(stop) })
		c := mustDial(t, pipeServer(t, nil, func(*websocket.Conn) { <-stop })) // 読まない
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()
		done := make(chan struct{}, 3)
		for i := range 3 {
			go func() {
				if err := ask(ctx, c, i); !errors.Is(err, ErrClosed) || time.Since(start) != 0 {
					t.Errorf("%v 後に %v", time.Since(start), err)
				}
				done <- struct{}{}
			}()
		}
		synctest.Wait()
		c.Close()
		for range 3 {
			<-done
		}
	})
}

// rawPeer は、接続の手順だけを行い、その後のやり取りを h に任せる。
// websocket を通さないので、close に返事をしない相手を作れる。
func rawPeer(t *testing.T, h func(net.Conn)) *Options {
	l := &pipeListener{ch: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
		h(conn)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return &Options{httpClient: &http.Client{Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			a, b := net.Pipe()
			l.ch <- b
			return a, nil
		},
	}}}
}

// close に返事をしない相手から、閉じている途中にメッセージが届く。
func TestR6_4_CloseWhileReceiving(t *testing.T) {
	message := []byte{0x81, 2, '{', '}'} // テキストのフレーム
	tests := []struct {
		name    string
		peer    func(net.Conn)
		request bool // 閉じる前に、要求の書き込みを詰まらせる
	}{
		{"one message", func(c net.Conn) {
			go func() { time.Sleep(time.Second); c.Write(message) }()
			io.Copy(io.Discard, c)
		}, false},
		{"many messages", func(c net.Conn) {
			go func() {
				for {
					time.Sleep(300 * time.Millisecond)
					if _, err := c.Write(message); err != nil {
						return
					}
				}
			}()
			io.Copy(io.Discard, c)
		}, false},
		{"blocked write", func(c net.Conn) {
			time.Sleep(2500 * time.Millisecond)
			go func() { time.Sleep(200 * time.Millisecond); c.Write(message) }()
			io.Copy(io.Discard, c)
		}, true},
		{"stalled message", func(c net.Conn) {
			go io.Copy(io.Discard, c)
			// 1MiBのメッセージを、閉じている途中まで少しずつ送って止まる。
			c.Write([]byte{0x81, 127, 0, 0, 0, 0, 0, 0x10, 0, 0})
			for range 40 {
				time.Sleep(20 * time.Millisecond)
				if _, err := c.Write(make([]byte, 700)); err != nil {
					return
				}
			}
			time.Sleep(time.Minute)
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := mustDial(t, rawPeer(t, tt.peer))
				if tt.request {
					go ask(t.Context(), c, 1)
				}
				time.Sleep(300 * time.Millisecond)
				start := time.Now()
				c.Close()
				if d := time.Since(start); d >= 5*time.Second {
					t.Errorf("Close に %v かかった", d)
				}
				time.Sleep(2 * time.Minute) // 相手のgoroutineが終わるのを待つ
			})
		})
	}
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

// Close は、始めたgoroutineが全部終わるまで戻らない。
func TestQ3_CloseWaitsForGoroutines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := mustDial(t, pipeServer(t, nil, drain))
		start := time.Now()
		c.wg.Go(func() { time.Sleep(time.Minute) }) // 終わるのが遅い係の代わり
		c.Close()
		if d := time.Since(start); d != time.Minute {
			t.Errorf("%v で戻った", d)
		}
	})
}

// Close が戻ったとき、接続の3つの係は終わっている。
func TestQ3_CloseWaitsForSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for range 100 {
			c := mustDial(t, pipeServer(t, nil, drain))
			s := c.session
			c.Close()
			select {
			case <-s.gone:
			default:
				t.Fatal("係が残っている")
			}
		}
	})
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
