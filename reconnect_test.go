package vts

import (
	"context"
	"errors"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// world は、切ったり止めたりできるサーバー。時間は、つないだ時からの長さ。
type world struct {
	mu    sync.Mutex
	start time.Time
	dials []time.Duration // Dial の後の、つなごうとした時間
	conn  *websocket.Conn
	n     int       // 何本目の接続か(1から)
	got   []arrival // 届いた要求
	dial  func(ctx context.Context) error
	reply func(n int, c *websocket.Conn, m message) bool // 真なら応答済み
}

type arrival struct {
	n    int
	at   time.Duration
	kind string
	data object
}

func (w *world) opts(t *testing.T) *Options {
	o := pipeServer(t, nil, func(c *websocket.Conn) {
		w.mu.Lock()
		w.conn = c
		w.n++
		n := w.n
		w.mu.Unlock()
		for m := read(c); m != nil; m = read(c) {
			kind, _ := strings.CutSuffix(m["messageType"].(string), "Request")
			data, _ := m["data"].(object)
			w.mu.Lock()
			w.got = append(w.got, arrival{n, time.Since(w.start), kind, data})
			answer := w.reply
			w.mu.Unlock()
			switch {
			case answer != nil && answer(n, c, m):
			case kind == "Authentication":
				reply(c, m.id(), "AuthenticationResponse", `{"authenticated":true,"reason":"r"}`)
			case kind == "EventSubscription":
				reply(c, m.id(), "EventSubscriptionResponse", accept1)
			default:
				reply(c, m.id(), kind+"Response", `{}`)
			}
		}
	})
	tr := o.httpClient.Transport.(*http.Transport)
	next := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		w.mu.Lock()
		w.dials = append(w.dials, time.Since(w.start))
		dial := w.dial
		w.mu.Unlock()
		if dial != nil {
			if err := dial(ctx); err != nil {
				return nil, err
			}
		}
		return next(ctx, network, addr)
	}
	o.Reconnect = true
	return o
}

func startWorld(t *testing.T) (*Client, *world) {
	t.Helper()
	w := &world{start: time.Now()}
	c := mustDial(t, w.opts(t))
	synctest.Wait()
	w.set(func() { w.start, w.dials = time.Now(), nil })
	return c, w
}

func (w *world) set(f func()) { w.mu.Lock(); defer w.mu.Unlock(); f() }

func (w *world) down() {
	w.set(func() { w.dial = func(context.Context) error { return errors.New("refused") } })
}
func (w *world) up() { w.set(func() { w.dial = nil }) }

// cut は、サーバーの側から切る。
func (w *world) cut() {
	synctest.Wait()
	w.set(func() { w.conn.CloseNow() })
	synctest.Wait()
}

// arrivals は、n 本目の接続に届いた要求の種類を返す。
func (w *world) arrivals(n int) (kinds []string) {
	synctest.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.got {
		if a.n == n {
			kinds = append(kinds, a.kind)
		}
	}
	return kinds
}

func (w *world) wantDials(t *testing.T, want ...time.Duration) {
	t.Helper()
	synctest.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.dials, want) {
		t.Errorf("つなごうとした時間 = %v、%v のはず", w.dials, want)
	}
}

func wantState(t *testing.T, c *Client, connected bool) {
	t.Helper()
	synctest.Wait()
	select {
	case s := <-c.StateChanges():
		if s.Connected != connected || connected && s.Err != nil || !connected && !errors.Is(s.Err, ErrDisconnected) {
			t.Errorf("変化 = %+v、つながった = %v のはず", s, connected)
		}
	default:
		t.Errorf("変化がない(つながった = %v のはず)", connected)
	}
}

func wantNoState(t *testing.T, c *Client) {
	t.Helper()
	synctest.Wait()
	select {
	case s := <-c.StateChanges():
		t.Errorf("余分な変化: %+v", s)
	default:
	}
}

func closed(c *Client) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

var plugin1 = Plugin{Name: "My Plugin", Developer: "My Name"}

func mustAuth(t *testing.T, c *Client, token string) {
	t.Helper()
	if err := c.Authenticate(t.Context(), plugin1, token); err != nil {
		t.Fatal(err)
	}
}

func TestR18_1_NotChosen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &world{start: time.Now()}
		o := w.opts(t)
		o.Reconnect = false
		c := mustDial(t, o)
		w.cut()
		if !closed(c) || !errors.Is(c.Err(), ErrDisconnected) {
			t.Errorf("Err = %v", c.Err())
		}
		time.Sleep(time.Hour)
		w.wantDials(t, 0)
		wantNoState(t, c)
	})
}

func TestR18_2_FirstDialFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &world{start: time.Now()}
		w.down()
		if c, err := Dial(t.Context(), w.opts(t)); c != nil || err == nil {
			t.Errorf("got %v, %v", c, err)
		}
		time.Sleep(time.Hour)
		w.wantDials(t, 0)
	})
}

func TestR18_3_R18_10_Interval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.down()
		w.cut()
		time.Sleep(time.Hour)
		var want []time.Duration
		for d := time.Second; d <= time.Hour; d += 5 * time.Second {
			want = append(want, d)
		}
		if len(want) != 720 {
			t.Fatal(len(want))
		}
		w.wantDials(t, want...)
		if closed(c) || c.Err() != nil {
			t.Errorf("つなぎ直しの間に終わった: %v", c.Err())
		}
		wantState(t, c, false)
		wantNoState(t, c)
		w.up()
		time.Sleep(5 * time.Second)
		wantState(t, c, true)
		if err := c.InjectParameters(t.Context(), values(1)); err != nil {
			t.Error(err)
		}

		// 次に切れたら、また1秒後から始める。
		w.set(func() { w.start, w.dials = time.Now(), nil })
		w.cut()
		time.Sleep(10 * time.Second)
		w.wantDials(t, time.Second)
		wantState(t, c, false)
		wantState(t, c, true)
		wantNoState(t, c)
	})
}

// 5秒は、失敗した時から数える。1回は10秒で打ち切る。
func TestR18_3_R18_4_SlowDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, w := startWorld(t)
		var n atomic.Int32
		w.set(func() {
			w.dial = func(ctx context.Context) error {
				if n.Add(1) == 1 {
					time.Sleep(2 * time.Second)
					return errors.New("refused")
				}
				<-ctx.Done()
				return ctx.Err()
			}
		})
		w.cut()
		time.Sleep(30 * time.Second)
		w.wantDials(t, 1*time.Second, 8*time.Second, 23*time.Second)
	})
}

func TestR18_4_Reauthenticate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if m["data"].(object)["authenticationToken"] == "bad" {
					reply(c, m.id(), "AuthenticationResponse", `{"authenticated":false,"reason":"r"}`)
					return true
				}
				return false
			}
		})
		mustAuth(t, c, "old")
		mustAuth(t, c, "token")
		if err := c.Authenticate(t.Context(), Plugin{Name: "x", Developer: "y"}, "bad"); err == nil {
			t.Error("成功した")
		}
		w.cut()
		time.Sleep(2 * time.Second)
		w.mu.Lock()
		defer w.mu.Unlock()
		last := w.got[len(w.got)-1]
		want := arrival{2, time.Second, "Authentication", object{"pluginName": "My Plugin", "pluginDeveloper": "My Name", "authenticationToken": "token"}}
		if len(w.got) != 4 || !reflect.DeepEqual(last, want) {
			t.Errorf("届いた要求 = %+v", w.got)
		}
	})
}

func TestR18_4_NeverAuthenticated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.cut()
		time.Sleep(2 * time.Second)
		wantState(t, c, false)
		wantState(t, c, true)
		if got := w.arrivals(2); len(got) != 0 {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

// 認証の応答がないか、「認証できない」以外の失敗なら、もう一度試す。
func TestR18_4_AuthenticationRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		w.set(func() {
			w.reply = func(n int, c *websocket.Conn, m message) bool {
				switch n {
				case 2: // 応答しない
				case 3:
					reply(c, m.id(), "APIError", `{"errorID":1,"message":"m"}`)
				case 4:
					c.CloseNow()
				default:
					return false
				}
				return true
			}
		})
		w.cut()
		time.Sleep(time.Minute)
		w.wantDials(t, 1*time.Second, 16*time.Second, 21*time.Second, 26*time.Second)
		wantState(t, c, false)
		wantState(t, c, true)
		wantNoState(t, c)
	})
}

func TestR18_5_Q1_InvalidToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "secret-token")
		sub := mustSubscribe(t, c)
		h := mustHold(t, c, values(1))
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				reply(c, m.id(), "AuthenticationResponse", `{"authenticated":false,"reason":"secret-token is revoked"}`)
				return true
			}
		})
		w.cut()
		time.Sleep(time.Hour)
		w.wantDials(t, time.Second)
		if got := w.arrivals(2); !slices.Equal(got, []string{"Authentication"}) {
			t.Errorf("届いた要求 = %v", got)
		}
		_, reqErr := c.APIState(t.Context())
		_, subErr := c.SubscribeTest(t.Context(), "")
		for name, err := range map[string]error{"Client": c.Err(), "通知": sub.Err(), "Hold": h.Err(), "要求": reqErr, "登録": subErr} {
			if ae, ok := errors.AsType[*AuthError](err); !ok || ae.Reason != "[token] is revoked" || !errors.Is(err, ErrDisconnected) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if !closed(c) || !ended(h) {
			t.Error("終わっていない")
		}
		wantState(t, c, false)
		wantNoState(t, c)
	})
}

func TestR18_8_R18_9_RequestsFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		w.set(func() {
			w.reply = func(n int, c *websocket.Conn, m message) bool {
				if n == 2 {
					time.Sleep(3 * time.Second) // 認証に3秒かかる
				}
				return n == 1
			}
		})
		waiting := make(chan error, 1)
		go func() { waiting <- c.InjectParameters(t.Context(), values(1)) }()
		synctest.Wait()
		w.cut()
		if err := <-waiting; !errors.Is(err, ErrDisconnected) {
			t.Errorf("待っていた要求: %v", err)
		}
		for _, d := range []time.Duration{500 * ms, 3400 * ms} { // つなぐ前と、認証の途中
			time.Sleep(d - time.Since(w.start))
			if err := c.InjectParameters(t.Context(), values(2)); !errors.Is(err, ErrDisconnected) {
				t.Errorf("%v: %v", d, err)
			}
		}
		time.Sleep(time.Second)
		if err := c.InjectParameters(t.Context(), values(3)); err != nil {
			t.Error(err)
		}
		if got := w.arrivals(2); !slices.Equal(got, []string{"Authentication", "InjectParameterData"}) {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

// 読まなくても止まらない。いっぱいなら、古いものから捨てる。
func TestR18_10_UnreadStates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		for range 20 {
			w.cut()
			time.Sleep(2 * time.Second)
		}
		w.cut()
		for range 7 {
			wantState(t, c, true)
			wantState(t, c, false)
		}
		wantState(t, c, true)
		wantState(t, c, false)
		wantNoState(t, c)
	})
}

func TestR18_11_Q3_CloseWhileReconnecting(t *testing.T) {
	hang := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	silent := func(int, *websocket.Conn, message) bool { return true }
	refused := func(context.Context) error { return errors.New("refused") }
	for _, tt := range []struct {
		name  string
		dial  func(context.Context) error
		reply func(int, *websocket.Conn, message) bool
		at    time.Duration
		dials int
	}{
		{"before the first try", nil, nil, 500 * ms, 0},
		{"dialing", hang, nil, 1500 * ms, 1},
		{"between tries", refused, nil, 1500 * ms, 1},
		{"authenticating", nil, silent, 1500 * ms, 1},
		{"subscribing", nil, func(_ int, _ *websocket.Conn, m message) bool { return m["messageType"] == subscribeType }, 1500 * ms, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, w := startWorld(t)
				mustAuth(t, c, "token")
				sub := mustSubscribe(t, c)
				h := mustHold(t, c, values(1))
				w.set(func() { w.dial, w.reply = tt.dial, tt.reply })
				w.cut()
				time.Sleep(tt.at)
				start := time.Now()
				c.Close()
				if d := time.Since(start); d > 5*time.Second {
					t.Errorf("Close に%vかかった", d)
				}
				if !errors.Is(c.Err(), ErrClosed) || !errors.Is(sub.Err(), ErrClosed) || !errors.Is(h.Err(), ErrClosed) {
					t.Errorf("Err = %v, %v, %v", c.Err(), sub.Err(), h.Err())
				}
				time.Sleep(time.Hour)
				wantState(t, c, false)
				wantNoState(t, c)
				w.set(func() {
					if len(w.dials) != tt.dials {
						t.Errorf("つなごうとした時間 = %v", w.dials)
					}
				})
			})
		})
	}
}

func TestR18_6_Resubscribe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		test := mustSubscribe(t, c)
		models, err := c.SubscribeModelLoaded(t.Context(), "a")
		if err != nil {
			t.Fatal(err)
		}
		hotkeys, err := c.SubscribeHotkeyTriggered(t.Context(), HotkeyFilter{})
		if err != nil {
			t.Fatal(err)
		}
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if m["data"].(object)["eventName"] != "ModelLoadedEvent" {
					return false
				}
				reply(c, m.id(), "APIError", `{"errorID":100050,"message":"m"}`)
				return true
			}
		})
		w.cut()
		if err := hotkeys.Unsubscribe(t.Context()); err != nil { // 切れている間の解除
			t.Error(err)
		}
		if again, err := c.SubscribeHotkeyTriggered(t.Context(), HotkeyFilter{}); again != nil || !errors.Is(err, ErrDisconnected) {
			t.Errorf("切れている間の登録: %v, %v", again, err)
		}
		time.Sleep(2 * time.Second)
		wantState(t, c, false)
		wantState(t, c, true)

		w.mu.Lock()
		var got []any
		for _, a := range w.got {
			if a.n == 2 && a.kind == "EventSubscription" {
				got = append(got, a.data)
			}
		}
		w.mu.Unlock()
		slices.SortFunc(got, func(a, b any) int {
			return strings.Compare(a.(object)["eventName"].(string), b.(object)["eventName"].(string))
		})
		want := []any{
			object{"eventName": "ModelLoadedEvent", "subscribe": true, "config": object{"modelID": []any{"a"}}},
			object{"eventName": "TestEvent", "subscribe": true, "config": object{"testMessageForEvent": "m"}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("登録し直し = %v", got)
		}
		if e, ok := errors.AsType[*APIError](models.Err()); !ok || e.ID != 100050 {
			t.Errorf("拒否された登録: %v", models.Err())
		}
		reply(w.conn, "e", "TestEvent", testEvent(7))
		synctest.Wait()
		wantEvents(t, test, false, 7)
		if test.Err() != nil {
			t.Error(test.Err())
		}
		// 拒否されたものは、もう一度登録できる。
		w.set(func() { w.reply = nil })
		if _, err := c.SubscribeModelLoaded(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// 登録し直しに応答がなければ、10秒でその登録だけを終わらせる。
func TestR18_6_NoResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		test := mustSubscribe(t, c)
		models, err := c.SubscribeModelLoaded(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		w.set(func() {
			w.reply = func(_ int, _ *websocket.Conn, m message) bool { return m["data"].(object)["eventName"] == "TestEvent" }
		})
		w.cut()
		wantState(t, c, false)
		time.Sleep(10900 * ms)
		wantNoState(t, c) // 登録し直しが終わるまで、つながったと知らせない
		if test.Err() != nil {
			t.Errorf("10秒より前に終わった: %v", test.Err())
		}
		time.Sleep(200 * ms)
		wantState(t, c, true)
		if !errors.Is(test.Err(), ErrNoResponse) || models.Err() != nil {
			t.Errorf("Err = %v, %v", test.Err(), models.Err())
		}
	})
}

// 登録し直す途中でまた切れたら、次につないだときにやり直す。
func TestR18_6_DisconnectedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.set(func() { w.reply = func(n int, _ *websocket.Conn, _ message) bool { return n == 2 } })
		w.cut()
		time.Sleep(2 * time.Second)
		wantState(t, c, false)
		w.cut() // 応答を待っている
		wantNoState(t, c)
		time.Sleep(2 * time.Second)
		if got := w.arrivals(3); !slices.Equal(got, []string{"EventSubscription"}) || sub.Err() != nil {
			t.Errorf("届いた要求 = %v, Err = %v", got, sub.Err())
		}
		// つながったと知らせる前に切れたので、切れたことを重ねて知らせない。
		wantState(t, c, true)
		wantNoState(t, c)
		w.wantDials(t, time.Second, 3*time.Second)
	})
}

// 登録し直しの応答を待つ間に解除したら、応答の後で解除を送る。
func TestR18_6_UnsubscribeWhileResubscribing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.set(func() {
			w.reply = func(_ int, _ *websocket.Conn, m message) bool {
				if m["data"].(object)["subscribe"] == true {
					time.Sleep(3 * time.Second)
				}
				return false
			}
		})
		w.cut()
		time.Sleep(2 * time.Second)
		done := make(chan error)
		go func() { done <- sub.Unsubscribe(t.Context()) }()
		synctest.Wait()
		w.set(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if n := len(c.session.pending); n != 1 {
				t.Errorf("登録し直しの応答を待つ間に、要求が%d件ある", n)
			}
		})
		if err := <-done; err != nil {
			t.Error(err)
		}
		if d := time.Since(w.start); d != 4*time.Second {
			t.Errorf("%v で戻った", d)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if last := w.got[len(w.got)-1]; last.n != 2 || last.data["subscribe"] != false {
			t.Errorf("最後の要求 = %+v", last)
		}
	})
}

func (w *world) injected() (list []sending) {
	synctest.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.got {
		if a.kind == "InjectParameterData" {
			list = append(list, sending{a.at, a.data["parameterValues"].([]any)[0].(object)["value"].(float64)})
		}
	}
	return list
}

func TestR18_7_HoldContinues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		h := mustHold(t, c, values(1))
		other := mustHold(t, c, values(9))
		other.Stop()
		w.down()
		time.Sleep(200 * ms)
		w.cut()
		time.Sleep(3 * time.Second)
		for v := range 3 {
			if err := h.Set(values(float64(v + 2))); err != nil {
				t.Error(err)
			}
		}
		if ended(h) || h.Err() != nil {
			t.Fatalf("切断で終わった: %v", h.Err())
		}
		w.up() // 200ミリ秒に切れたので、1200、6200ミリ秒につなぐ
		time.Sleep(4100 * ms)
		h.Stop()
		if h.Err() != nil {
			t.Error(h.Err())
		}
		want := []sending{{0, 1}, {0, 9}, {6200 * ms, 4}, {6700 * ms, 4}, {7200 * ms, 4}}
		if got := w.injected(); !slices.Equal(got, want) {
			t.Errorf("届いた値 = %v、%v のはず", got, want)
		}
	})
}

// 応答を待つ間に切れても続く。つないだ後に拒否されたら終わる。
func TestR18_7_HoldWaitingForResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		h := mustHold(t, c, values(1))
		w.set(func() {
			w.reply = func(n int, c *websocket.Conn, m message) bool {
				if n == 2 {
					reply(c, m.id(), "APIError", `{"errorID":454,"message":"m"}`)
				}
				return true
			}
		})
		time.Sleep(700 * ms)
		w.cut()
		<-h.Done()
		if d := time.Since(w.start); d != 1700*ms || !errors.Is(h.Err(), ErrParameterInUse) {
			t.Errorf("%v 後に %v", d, h.Err())
		}
	})
}

func TestR18_7_StopWhileDisconnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		h := mustHold(t, c, values(1))
		w.cut()
		time.Sleep(700 * ms)
		start := time.Now()
		h.Stop()
		if time.Since(start) != 0 || h.Err() != nil || h.Set(values(2)) == nil {
			t.Errorf("%v 待った, Err = %v", time.Since(start), h.Err())
		}
		time.Sleep(time.Minute)
		if got := w.injected(); len(got) != 1 {
			t.Errorf("届いた値 = %v", got)
		}
	})
}

// 前の接続の係が残っている間は、つなぎ直さない。
func TestR18_3_WaitsForOldSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &world{}
		o := w.opts(t)
		o.Reconnect = false
		c := mustDial(t, o)
		w.down()
		w.set(func() { w.start, w.dials = time.Now(), nil })
		old := newSession(c, nil, nil)
		close(old.done)
		c.wg.Go(func() { c.keepConnected(old) })
		time.Sleep(time.Minute)
		w.wantDials(t)
		close(old.gone)
		time.Sleep(2 * time.Second)
		w.wantDials(t, 61*time.Second)
	})
}

// 認証の直後、入れ替える前に、切れたか閉じられた。
func TestR18_4_R18_11_EndsBeforeSwap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		n := 0
		c.login = func(_ context.Context, s *session) error {
			if n++; n == 1 {
				s.disconnect("test")
			}
			return nil
		}
		w.cut()
		wantState(t, c, false)
		time.Sleep(2 * time.Second)
		wantNoState(t, c)
		if _, err := c.current(); !errors.Is(err, ErrDisconnected) {
			t.Errorf("切れた接続に入れ替えた: %v", err)
		}
		time.Sleep(5 * time.Second)
		wantState(t, c, true)
		w.wantDials(t, 1*time.Second, 6*time.Second)
	})
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		c.login = func(context.Context, *session) error {
			go c.Close()
			<-c.Done()
			return nil
		}
		w.cut()
		time.Sleep(2 * time.Second)
		start := time.Now()
		c.Close()
		if time.Since(start) != 0 || c.session != nil {
			t.Error("閉じた後に入れ替えた")
		}
	})
}

// 解除に応答がなくても、つながったことを10秒以内に知らせる。
func TestR18_6_R18_10_UnansweredUnsubscribe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.cut()
		wantState(t, c, false)
		sub.r.busy <- struct{}{} // つながった瞬間に、解除が先に送られた
		time.Sleep(10900 * ms)
		wantNoState(t, c)
		time.Sleep(200 * ms)
		wantState(t, c, true)
		if sub.Err() != nil {
			t.Error(sub.Err())
		}
		<-sub.r.busy
	})
}

// 応答を待っている登録は、つなぎ直しの側では送らない。
func TestR18_6_PendingSubscription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() { w.reply = func(int, *websocket.Conn, message) bool { return true } })
		go c.SubscribeTest(t.Context(), "")
		synctest.Wait()
		c.resume(c.session)
		if got := w.arrivals(1); len(got) != 1 {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

// 登録し直す直前に解除されたら、登録し直さない。
func TestR18_6_UnsubscribedBeforeResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		sub.r.busy <- struct{}{}
		go sub.r.resume(c.session)
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := sub.Unsubscribe(ctx); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		<-sub.r.busy
		if got := w.arrivals(1); len(got) != 1 {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

// 解除が登録し直しを待つ間に、登録し直しが拒否された。解除が終わるまで場所を空けない。
func TestR18_6_RejectedWhileUnsubscribing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if m["data"].(object)["subscribe"] == true {
					time.Sleep(time.Second)
					reply(c, m.id(), "APIError", `{"errorID":950,"message":"m"}`)
					return true
				}
				time.Sleep(time.Second)
				return false
			}
		})
		w.cut()
		time.Sleep(1500 * ms)
		go sub.Unsubscribe(t.Context())
		time.Sleep(1000 * ms) // 拒否は届いた。解除の応答を待っている
		ctx, cancel := context.WithTimeout(t.Context(), 100*ms)
		defer cancel()
		if _, err := c.SubscribeTest(ctx, ""); !errors.Is(err, ErrAlreadySubscribed) {
			t.Error(err)
		}
		time.Sleep(time.Minute)
	})
}

// 登録し直せなかったとき、残っている通知は読める。
func TestR18_6_RemainingEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		reply(w.conn, "e", "TestEvent", testEvent(1))
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				reply(c, m.id(), "APIError", `{"errorID":950,"message":"m"}`)
				return true
			}
		})
		w.cut()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		wantEvents(t, sub, true, 1)
	})
}

// Close の後に、変化を知らせない。
func TestR18_11_NoStateAfterClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _ := startWorld(t)
		c.Close()
		wantNoState(t, c)
	})
}

// 切れた原因が、変化と、切れている間の失敗に入る。2回目は2回目の原因。
func TestR18_9_R18_10_Reason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		for _, reason := range []string{"first", "second"} {
			w.set(func() { go w.conn.Close(websocket.StatusGoingAway, reason) })
			synctest.Wait()
			s := <-c.StateChanges()
			if !strings.Contains(s.Err.Error(), reason) {
				t.Errorf("変化: %v", s.Err)
			}
			if err := c.InjectParameters(t.Context(), values(1)); !strings.Contains(err.Error(), reason) {
				t.Errorf("要求: %v", err)
			}
			time.Sleep(2 * time.Second)
			wantState(t, c, true)
		}
	})
}

// 登録し直しは同時に行う。
func TestR18_6_Together(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustSubscribe(t, c)
		if _, err := c.SubscribeModelLoaded(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.set(func() { w.reply = func(int, *websocket.Conn, message) bool { return true } })
		w.cut()
		time.Sleep(11100 * ms)
		wantState(t, c, false)
		wantState(t, c, true)
	})
}

// 解除の応答を待つ間に Close。
func TestR16_9_CloseWhileUnsubscribing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.set(func() { w.reply = func(int, *websocket.Conn, message) bool { return true } })
		done := make(chan error, 1)
		go func() { done <- sub.Unsubscribe(t.Context()) }()
		synctest.Wait()
		c.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

// 形の違う通知で終わった登録の応答待ちが、後の登録の場所を空けない。
func TestR16_8_StaleResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			n := 0
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if n++; n == 1 {
					reply(c, "e", "TestEvent", `{}`)
					go func() { time.Sleep(time.Second); reply(c, m.id(), "EventSubscriptionResponse", accept1) }()
					return true
				}
				return false
			}
		})
		go c.SubscribeTest(t.Context(), "")
		synctest.Wait()
		sub := mustSubscribe(t, c)
		time.Sleep(2 * time.Second)
		reply(w.conn, "e", "TestEvent", testEvent(5))
		synctest.Wait()
		wantEvents(t, sub, false, 5)
	})
}

// 登録し直しの応答を待つ間に解除を中断したら、それが終わるまで同じ種類を登録できない。
// 古い設定が後から届いて、新しい設定を上書きしないように。
func TestR18_6_AbandonedUnsubscribe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub := mustSubscribe(t, c)
		w.set(func() {
			w.reply = func(int, *websocket.Conn, message) bool {
				time.Sleep(3 * time.Second)
				return false
			}
		})
		w.cut()
		time.Sleep(2 * time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := sub.Unsubscribe(ctx); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		if _, err := c.SubscribeTest(t.Context(), ""); !errors.Is(err, ErrAlreadySubscribed) {
			t.Errorf("登録し直しの途中の登録: %v", err)
		}
		time.Sleep(3 * time.Second)
		if _, err := c.SubscribeTest(t.Context(), ""); err != nil {
			t.Errorf("登録し直しが終わった後の登録: %v", err)
		}
	})
}

// 切断と、すべての操作を同時に行う(go test -race で確かめる)。
func TestQ2_Q3_ConcurrentReconnect(t *testing.T) {
	for i := range 50 {
		synctest.Test(t, func(t *testing.T) {
			c, w := startWorld(t)
			mustAuth(t, c, "token")
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var wg sync.WaitGroup
			loop := func(d time.Duration, f func()) {
				wg.Go(func() {
					for ctx.Err() == nil {
						f()
						time.Sleep(d)
					}
				})
			}
			for k := range 3 {
				d := time.Duration(7+i+k*13) * ms
				loop(d, func() {
					if s, err := c.SubscribeTest(ctx, ""); err == nil {
						time.Sleep(3 * d)
						s.Unsubscribe(ctx)
					}
				})
				loop(d, func() {
					if h, err := c.HoldParameters(ctx, values(1)); err == nil {
						h.Set(values(2))
						time.Sleep(100 * d)
						h.Stop()
					}
				})
				loop(d, func() { c.InjectParameters(ctx, values(3)) })
			}
			loop(500*ms, func() { c.Authenticate(ctx, plugin1, "token"); c.Err() })
			loop(time.Duration(900+i*41)*ms, func() { w.set(func() { w.conn.CloseNow() }) })
			time.Sleep(time.Duration(i) * 390 * ms)
			c.Close()
			cancel()
			wg.Wait()
			if !errors.Is(c.Err(), ErrClosed) {
				t.Error(c.Err())
			}
		})
	}
}
