package vts

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestR1_1_DefaultURL(t *testing.T) {
	for name, opts := range map[string]*Options{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			// 本物の8001番にはつながず、つなごうとした先だけを見る。
			stop := errors.New("stop")
			var addr string
			var o Options
			if opts != nil {
				o = *opts
			}
			if got := o.url(); got != "ws://localhost:8001" {
				t.Errorf("url() = %q", got)
			}
			o.httpClient = &http.Client{Transport: &http.Transport{
				DialContext: func(_ context.Context, _, a string) (net.Conn, error) { addr = a; return nil, stop },
			}}
			if _, err := Dial(t.Context(), &o); !errors.Is(err, stop) {
				t.Fatalf("err = %v", err)
			}
			if addr != "localhost:8001" {
				t.Errorf("dialed %q", addr)
			}
		})
	}
}

func TestR1_2_CustomURL(t *testing.T) {
	connected := make(chan struct{}, 1)
	url := rawServer(t, func(c *websocket.Conn) { connected <- struct{}{}; drain(c) })
	mustDial(t, &Options{URL: url})
	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("指定した接続先につながらない")
	}
}

// http.DefaultTransport の差し替えに影響されない。
func TestR1_2_R6_4_ReplacedDefaultTransport(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = roundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("replaced")
	})
	c := mustDial(t, &Options{URL: rawServer(t, serveEcho)})
	if c.session.raw == nil {
		t.Error("下の接続が分からないので、Close を打ち切れない")
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestR1_2_WSS(t *testing.T) {
	s := httptest.NewTLSServer(accept(nil, serveEcho))
	defer s.Close()
	c := mustDial(t, &Options{URL: "wss" + strings.TrimPrefix(s.URL, "https"), httpClient: s.Client()})
	if err := ask(t.Context(), c, 1); err != nil {
		t.Error(err)
	}
	if _, ok := c.session.raw.(*net.TCPConn); !ok {
		t.Errorf("下の接続が %T", c.session.raw)
	}
}

func TestR1_3_InvalidURL(t *testing.T) {
	for _, url := range []string{
		"http://localhost:8001", "https://localhost:8001", "localhost:8001", "127.0.0.1:8001",
		"ws://", "ws:///path", "ws:localhost:8001", "://x", "ws://user:hunter2@host:bad",
		"ws:user:hunter2@host:8001", "user:hunter2@host:8001", "http:user:hunter2@host", "ws:///user:hunter2@host",
	} {
		t.Run(url, func(t *testing.T) {
			var calls atomic.Int32
			_, err := Dial(t.Context(), &Options{URL: url, httpClient: &http.Client{
				Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
					calls.Add(1)
					return nil, errors.New("dialed")
				}},
			}})
			if err == nil {
				t.Fatal("no error")
			}
			if calls.Load() != 0 {
				t.Error("通信した")
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("パスワードが出ている: %v", err)
			}
		})
	}
}

func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestR1_4_DialFailureNamesURL(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "no websocket here", http.StatusNotFound)
	}))
	defer s.Close()
	addr := strings.TrimPrefix(s.URL, "http://")
	_, err := Dial(t.Context(), &Options{URL: "ws://user:hunter2@" + addr})
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), addr) || !strings.Contains(err.Error(), "404") {
		t.Errorf("接続先か原因がない: %v", err)
	}
	if strings.Contains(err.Error(), "Allow Plugin API access") {
		t.Errorf("返事があったのに、設定の確認を促している: %v", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("パスワードが出ている: %v", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d回つないだ", n)
	}
}

func TestR1_5_DialCanceled(t *testing.T) {
	// 接続は受けるが、WebSocketの返事をしない相手。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	opts := &Options{URL: "ws://" + l.Addr().String()}

	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)
		_, err := Dial(ctx, opts)
		if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
		if strings.Contains(err.Error(), "Allow Plugin API access") {
			t.Errorf("自分で中断したのに、設定の確認を促している: %v", err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		_, err := Dial(ctx, opts)
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("already canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Dial(ctx, opts); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestR1_6_RefusedHint(t *testing.T) {
	_, err := Dial(t.Context(), &Options{URL: fmt.Sprintf("ws://127.0.0.1:%d", closedPort(t))})
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"VTube Studio is running", "port", "Allow Plugin API access"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q がない: %v", want, err)
		}
	}
}

// WSLのミラーモードでは、誰もいないポートでも、一度つながってから切れることがある。
func TestR1_6_HintWhenPeerHangsUp(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, err = Dial(t.Context(), &Options{URL: "ws://" + l.Addr().String()})
	if err == nil || !strings.Contains(err.Error(), "Allow Plugin API access") {
		t.Errorf("err = %v", err)
	}
}

// WSLのミラーモードでは、VTube Studio が動いていないと、応答なしのまま期限が来る。
func TestR1_5_R1_6_HintOnDeadline(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0") // 接続は受けるが、返事をしない
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = Dial(ctx, &Options{URL: "ws://" + l.Addr().String()})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "Allow Plugin API access") {
		t.Errorf("err = %v", err)
	}
}

func TestR1_7_BothIPVersions(t *testing.T) {
	addrs, err := net.LookupHost("localhost")
	if err != nil {
		t.Skip("localhost を調べられない:", err)
	}
	if !slices.Contains(addrs, "127.0.0.1") || !slices.Contains(addrs, "::1") {
		t.Skip("localhost に両方のアドレスがない:", addrs)
	}
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		t.Run(host, func(t *testing.T) {
			l, err := net.Listen("tcp", host+":0")
			if err != nil {
				t.Skip("待ち受けできない:", err)
			}
			s := &http.Server{Handler: accept(nil, drain)}
			go s.Serve(l)
			defer s.Close()
			c, err := Dial(t.Context(), &Options{URL: fmt.Sprintf("ws://localhost:%d", l.Addr().(*net.TCPAddr).Port)})
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
		})
	}
}
