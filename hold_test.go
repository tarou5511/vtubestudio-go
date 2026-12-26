package vts

import (
	"context"
	"errors"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// sending は、サーバーに届いた送信。at は、始めてからの時間。
type sending struct {
	at    time.Duration
	value float64
}

type holdServer struct {
	mu    sync.Mutex
	start time.Time
	got   []sending
	data  []any // 送信ごとの data 全体
}

func (s *holdServer) sent() []sending {
	synctest.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

// startHold は、届いた送信を記録するサーバーにつなぐ。answer は、n 番目(0から)の送信に
// 応答する。nil なら、いつもすぐに成功を返す。
func startHold(t *testing.T, answer func(n int, c *websocket.Conn, id string)) (*Client, *holdServer) {
	t.Helper()
	s := &holdServer{}
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
		for n := 0; ; n++ {
			m := read(c)
			if m == nil {
				return
			}
			v := m["data"].(map[string]any)["parameterValues"].([]any)[0].(map[string]any)["value"].(float64)
			s.mu.Lock()
			s.got = append(s.got, sending{time.Since(s.start), v})
			s.data = append(s.data, m["data"])
			s.mu.Unlock()
			if answer != nil {
				answer(n, c, m.id())
			} else {
				accepted(c, m.id())
			}
		}
	}))
	s.start = time.Now()
	return c, s
}

func accepted(c *websocket.Conn, id string) { reply(c, id, "InjectParameterDataResponse", `{}`) }

func mustHold(t *testing.T, c *Client, in Injection) *Hold[Injection] {
	t.Helper()
	h, err := c.HoldParameters(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func wantSent(t *testing.T, s *holdServer, want ...sending) {
	t.Helper()
	if got := s.sent(); !slices.Equal(got, want) {
		t.Errorf("届いた送信\n got %v\nwant %v", got, want)
	}
}

func ended[T any](h *Hold[T]) bool {
	select {
	case <-h.Done():
		return true
	default:
		return false
	}
}

const ms = time.Millisecond

func TestR13_2_R13_6_ResendForAnHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		h := mustHold(t, c, values(1))
		time.Sleep(time.Hour)
		got := s.sent()
		if len(got) != 7201 { // 最初の1回と、0.5秒ごとの7,200回
			t.Fatalf("%d回送った", len(got))
		}
		for i, g := range got {
			if g.value != 1 || g.at != time.Duration(i)*500*ms {
				t.Fatalf("%d回目: %v", i, g)
			}
		}
		if ended(h) || h.Err() != nil {
			t.Errorf("続いているはずなのに終わっている: %v", h.Err())
		}
		h.Stop()
		time.Sleep(time.Minute)
		if n := len(s.sent()); n != 7201 {
			t.Errorf("やめた後に%d回送った", n-7201)
		}
		if err := h.Err(); err != nil {
			t.Errorf("やめた後の Err: %v", err)
		}
		if h.Set(values(2)) == nil {
			t.Error("やめた後の Set が成功した")
		}
	})
}

func TestR13_1_StartFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(_ int, c *websocket.Conn, id string) {
			reply(c, id, "APIError", `{"errorID":453,"message":"m"}`)
		})
		h, err := c.HoldParameters(t.Context(), values(1))
		if h != nil || !errors.Is(err, ErrParameterNotFound) {
			t.Errorf("got %v, %v", h, err)
		}
		time.Sleep(time.Minute)
		wantSent(t, s, sending{0, 1})
	})
}

// 始めるときの期限は、最初の送信だけに使う。
func TestR13_1_StartDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		ctx, cancel := context.WithTimeout(t.Context(), 100*ms)
		defer cancel()
		h, err := c.HoldParameters(ctx, values(1))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * ms)
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1}, sending{1000 * ms, 1})
		h.Stop()
	})
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(int, *websocket.Conn, string) {}) // 応答しない
		ctx, cancel := context.WithTimeout(t.Context(), 100*ms)
		defer cancel()
		if h, err := c.HoldParameters(ctx, values(1)); h != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, %v", h, err)
		}
		time.Sleep(10 * time.Second)
		wantSent(t, s, sending{0, 1})
	})
}

func TestR13_3_SetSendsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		h := mustHold(t, c, values(1))
		time.Sleep(200 * ms)
		if err := h.Set(values(2)); err != nil {
			t.Error(err)
		}
		time.Sleep(1100 * ms)
		wantSent(t, s, sending{0, 1}, sending{200 * ms, 2}, sending{700 * ms, 2}, sending{1200 * ms, 2})
		h.Stop()
	})
}

func TestR13_4_R13_5_SlowResponses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			if n == 1 || n == 3 {
				time.Sleep(2 * time.Second)
			}
			accepted(c, id)
		})
		h := mustHold(t, c, values(1))
		time.Sleep(100 * ms)
		start := time.Now()
		h.Set(values(2)) // 応答は2100ミリ秒の時点に届く
		synctest.Wait()
		for v := range 5 {
			h.Set(values(float64(10 + v)))
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("Set が %v 待った", d)
		}
		time.Sleep(5900 * ms)
		h.Stop()
		wantSent(t, s, sending{0, 1}, sending{100 * ms, 2},
			sending{2100 * ms, 14}, // 待っている間の値は、最後のものだけ
			sending{2600 * ms, 14}, // この応答も2秒かかる
			sending{4600 * ms, 14}, // 届いたら、すぐに送る
			sending{5100 * ms, 14}, sending{5600 * ms, 14},
		)
	})
}

func TestR13_7_StopsOnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			if n == 2 {
				reply(c, id, "APIError", `{"errorID":454,"message":"m"}`)
				return
			}
			accepted(c, id)
		})
		h := mustHold(t, c, values(1))
		<-h.Done()
		if d := time.Since(s.start); d != time.Second || !errors.Is(h.Err(), ErrParameterInUse) {
			t.Errorf("%v 後に %v", d, h.Err())
		}
		if err := h.Set(values(2)); !errors.Is(err, ErrParameterInUse) {
			t.Errorf("終わった後の Set: %v", err)
		}
		h.Stop()
		if !errors.Is(h.Err(), ErrParameterInUse) {
			t.Errorf("Stop で原因が変わった: %v", h.Err())
		}
		time.Sleep(time.Minute)
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1}, sending{1000 * ms, 1})
		if err := c.InjectParameters(t.Context(), values(3)); err != nil {
			t.Errorf("接続が使えない: %v", err)
		}
	})
}

func TestR13_8_Q3_ConnectionEnds(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  func(*Client)
		want error
	}{
		{"closed", func(c *Client) { c.Close() }, ErrClosed},
		{"disconnected", func(c *Client) { c.session.disconnect("test") }, ErrDisconnected},
	} {
		for _, wait := range []bool{false, true} { // true なら、応答を待っている間に終わる
			t.Run(tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, _ := startHold(t, func(n int, c *websocket.Conn, id string) {
						if !wait || n == 0 {
							accepted(c, id)
						}
					})
					h := mustHold(t, c, values(1))
					time.Sleep(700 * ms)
					start := time.Now()
					go tt.end(c)
					<-h.Done()
					if d := time.Since(start); d != 0 || !errors.Is(h.Err(), tt.want) {
						t.Errorf("%v 後に %v", d, h.Err())
					}
					if err := h.Set(values(2)); !errors.Is(err, tt.want) {
						t.Errorf("Set: %v", err)
					}
					if h, err := c.HoldParameters(t.Context(), values(1)); h != nil || !errors.Is(err, tt.want) {
						t.Errorf("終わった後に始めた: %v, %v", h, err)
					}
				})
			})
		}
	}
}

func TestR13_9_IndependentHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		a := mustHold(t, c, values(1))
		time.Sleep(100 * ms)
		b := mustHold(t, c, values(2))
		time.Sleep(450 * ms)
		a.Stop()
		time.Sleep(100 * ms)
		b.Set(values(3))
		time.Sleep(600 * ms)
		b.Stop()
		wantSent(t, s, sending{0, 1}, sending{100 * ms, 2}, sending{500 * ms, 1}, sending{600 * ms, 2},
			sending{650 * ms, 3}, sending{1150 * ms, 3})
	})
}

func TestR13_10_InvalidSetKeepsOldValue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		h := mustHold(t, c, values(1))
		time.Sleep(100 * ms)
		if err := h.Set(values(math.NaN())); err == nil {
			t.Error("失敗しなかった")
		}
		time.Sleep(500 * ms)
		if ended(h) {
			t.Errorf("終わった: %v", h.Err())
		}
		if err := errors.Join(h.Err(), h.Set(values(2))); err != nil {
			t.Errorf("失敗した Set の後: %v", err)
		}
		synctest.Wait()
		h.Stop()
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1}, sending{600 * ms, 2})
	})
}

func TestR13_6_Stop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			if n == 0 { // 2回目からは応答しない
				accepted(c, id)
			}
		})
		h := mustHold(t, c, values(1))
		time.Sleep(700 * ms)
		start := time.Now()
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(h.Stop)
		}
		wg.Wait()
		h.Stop()
		if d := time.Since(start); d != 0 {
			t.Errorf("Stop が %v 待った", d)
		}
		if !ended(h) || h.Err() != nil {
			t.Errorf("Done = %v, Err = %v", ended(h), h.Err())
		}
		if h.Set(values(2)) == nil {
			t.Error("やめた後の Set が成功した")
		}
		c.Close()
		if h.Err() != nil {
			t.Errorf("Close で原因が変わった: %v", h.Err())
		}
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1})
	})
}

// 渡した値を後から変えても、送る値は変わらない。
func TestR13_2_HoldCopies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		in := values(1)
		h := mustHold(t, c, in)
		in.Values[0].Value = 9
		time.Sleep(600 * ms)
		in = values(2)
		h.Set(in)
		in.Values[0].Value = 9
		time.Sleep(600 * ms)
		h.Stop()
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1}, sending{600 * ms, 2}, sending{1100 * ms, 2})
	})
}

// 始める、変える、やめる、閉じるを同時に行う(go test -race で確かめる)。
func TestQ2_Q3_ConcurrentHold(t *testing.T) {
	url := rawServer(t, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			accepted(c, m.id())
		}
	})
	for i := range 20 {
		c := mustDial(t, &Options{URL: url})
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for {
					h, err := c.HoldParameters(t.Context(), values(1))
					if err != nil {
						return
					}
					wg.Go(func() { h.Set(values(2)); h.Err() })
					wg.Go(h.Stop)
				}
			})
		}
		time.Sleep(time.Duration(i) * ms / 4)
		c.Close()
		wg.Wait()
	}
}

// 最初の応答が届いた直後に接続が閉じられたら、係を始めない。
func TestR13_8_Q3_ClosedWhileStarting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		c.Close()
		if h, err := keep(c, injectType, Injection.encode, []byte(`{}`), time.NewTimer(holdInterval)); h != nil || !errors.Is(err, ErrClosed) ||
			!strings.Contains(err.Error(), "InjectParameterData") {
			t.Errorf("got %v, %v", h, err)
		}
		time.Sleep(time.Minute)
		wantSent(t, s)
	})
}

// Close は、保つ係が終わるまで戻らない。
func TestQ3_CloseWaitsForHold(t *testing.T) {
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			accepted(c, m.id())
		}
	})})
	h := mustHold(t, c, values(1))
	closed := make(chan struct{})
	h.mu.Lock() // 係が、終わる途中で止まる
	go func() { c.Close(); close(closed) }()
	select {
	case <-closed:
		t.Error("係が残っているのに Close が戻った")
	case <-time.After(100 * ms):
	}
	h.mu.Unlock()
	await(t, closed)
}

// Stop は、保つ係が終わるまで戻らない。
func TestR13_6_StopWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hold[Injection]{cancel: func() {}, done: make(chan struct{})}
		time.AfterFunc(time.Minute, func() { close(h.done) })
		start := time.Now()
		h.Stop()
		if d := time.Since(start); d != time.Minute {
			t.Errorf("%v で戻った", d)
		}
	})
}

// 時間が来たのと同時に Set されても、同じ値を続けて2回送らない。
func TestR13_5_OneSignalOneSend(t *testing.T) {
	h := &Hold[Injection]{changed: make(chan struct{}, 1), encode: Injection.encode}
	h.Set(values(1))
	h.Set(values(2))
	h.latest()
	select {
	case <-h.changed:
		t.Error("送る値を取り出した後に、合図が残っている")
	default:
	}
}

// 0.5秒は、最初の送信を始めてから数える。
func TestR13_2_SlowFirstResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			if n == 0 {
				time.Sleep(600 * ms)
			}
			accepted(c, id)
		})
		h := mustHold(t, c, values(1))
		time.Sleep(700 * ms)
		h.Stop()
		wantSent(t, s, sending{0, 1}, sending{600 * ms, 1}, sending{1100 * ms, 1})
	})
}

// 保つ内容は、値だけでなく、すべての項目を送る。
func TestR13_1_R13_2_R13_3_HoldsEverything(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, nil)
		h := mustHold(t, c, Injection{Add: true, FaceFound: new(false), Values: []ParameterValue{
			{Name: "a", Value: 1, Weight: new(0.0)}, {Name: "b", Value: 2}}})
		time.Sleep(600 * ms)
		h.Set(Injection{Add: true, FaceFound: new(true), Values: []ParameterValue{
			{Name: "c", Value: 3}, {Name: "d", Value: 4, Weight: new(0.5)}}})
		time.Sleep(600 * ms)
		h.Stop()
		s.sent()
		type object = map[string]any
		first := object{"mode": "add", "faceFound": false, "parameterValues": []any{
			object{"id": "a", "value": 1.0, "weight": 0.0}, object{"id": "b", "value": 2.0}}}
		second := object{"mode": "add", "faceFound": true, "parameterValues": []any{
			object{"id": "c", "value": 3.0}, object{"id": "d", "value": 4.0, "weight": 0.5}}}
		if want := []any{first, first, second, second}; !reflect.DeepEqual(s.data, want) {
			t.Errorf("got %v\nwant %v", s.data, want)
		}
	})
}

// 先に起きた終わりの原因を、直後の Stop で消さない。
func TestR13_7_R13_8_StopKeepsCause(t *testing.T) {
	for _, tt := range []struct {
		name string
		at   time.Duration
		want error
	}{
		{"disconnected while waiting for a response", 550 * ms, ErrDisconnected},
		{"disconnected while idle", 250 * ms, ErrDisconnected},
		{"rejected", 600 * ms, ErrParameterInUse},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range 100 { // どちらを先に見るかは決まっていない
				synctest.Test(t, func(t *testing.T) {
					rejected := make(chan struct{})
					c, _ := startHold(t, func(n int, c *websocket.Conn, id string) {
						if n == 0 {
							accepted(c, id)
						} else if tt.want == ErrParameterInUse {
							time.Sleep(100 * ms)
							reply(c, id, "APIError", `{"errorID":454,"message":"m"}`)
							close(rejected)
						}
					})
					h := mustHold(t, c, values(1))
					time.Sleep(tt.at)
					if tt.want == ErrDisconnected {
						c.session.disconnect("test")
					} else {
						<-rejected
						for !ended(h) && c.waiting() { // 応答が、待っている要求に渡るまで
							runtime.Gosched()
						}
					}
					h.Stop()
					if !errors.Is(h.Err(), tt.want) {
						t.Fatalf("Err = %v", h.Err())
					}
				})
			}
		})
	}
}

// waiting は、応答を待っている要求があるかを返す。
func (c *Client) waiting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session != nil && len(c.session.pending) > 0
}

func TestR13_11_NoResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			switch n {
			case 1:
				time.Sleep(4900 * ms) // 間に合う
			case 3:
				time.Sleep(5100 * ms) // 間に合わない
			}
			accepted(c, id)
		})
		h := mustHold(t, c, values(1))
		time.Sleep(5450 * ms)
		if ended(h) {
			t.Fatalf("4.9秒の応答で終わった: %v", h.Err())
		}
		time.Sleep(300 * ms)
		h.Set(values(2)) // 5.75秒の時点
		select {
		case <-h.Done():
		case <-time.After(5050 * ms):
			t.Fatal("5秒応答がないのに終わらない")
		}
		if d := time.Since(s.start); d != 10750*ms || !errors.Is(h.Err(), ErrNoResponse) {
			t.Errorf("%v 後に %v", d, h.Err())
		}
		if errors.Is(h.Err(), context.DeadlineExceeded) || errors.Is(h.Err(), ErrDisconnected) {
			t.Errorf("他の失敗と見分けられない: %v", h.Err())
		}
		if err := h.Set(values(3)); !errors.Is(err, ErrNoResponse) {
			t.Errorf("Set: %v", err)
		}
		// 遅れて届いた応答は捨て、接続は使える。
		if err := c.InjectParameters(t.Context(), values(4)); err != nil {
			t.Error(err)
		}
		wantSent(t, s, sending{0, 1}, sending{500 * ms, 1}, sending{5400 * ms, 1}, sending{5750 * ms, 2}, sending{10850 * ms, 4})
	})
}

// 最初の送信は、利用者の ctx だけに従う。
func TestR13_11_FirstSendWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startHold(t, func(n int, c *websocket.Conn, id string) {
			if n == 0 {
				time.Sleep(15 * time.Second)
			}
			accepted(c, id)
		})
		h := mustHold(t, c, values(1))
		time.Sleep(ms)
		h.Stop()
		wantSent(t, s, sending{0, 1}, sending{15 * time.Second, 1})
	})
}
