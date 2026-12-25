package vts

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

const accept1 = `{"subscribedEventCount":1,"subscribedEvents":["TestEvent"]}`

// eventServer は、受け取った要求を記録し、テストから通知を送れるサーバー。
type eventServer struct {
	mu   sync.Mutex
	conn *websocket.Conn
	got  []message
}

// startEvents は、登録と解除にすぐ成功を返すサーバーにつなぐ。
// answer が真を返した要求には、応答しない。
func startEvents(t *testing.T, answer func(c *websocket.Conn, m message) bool) (*Client, *eventServer) {
	t.Helper()
	s := &eventServer{}
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
		s.mu.Lock()
		s.conn = c
		s.mu.Unlock()
		for m := read(c); m != nil; m = read(c) {
			s.mu.Lock()
			s.got = append(s.got, m)
			s.mu.Unlock()
			switch {
			case answer != nil && answer(c, m):
			case m["messageType"] == subscribeType:
				reply(c, m.id(), "EventSubscriptionResponse", accept1)
			default:
				reply(c, m.id(), "InjectParameterDataResponse", `{}`)
			}
		}
	}))
	return c, s
}

// send は通知を送り、読み終わるまで待つ。
func (s *eventServer) send(name, data string) {
	reply(s.conn, "event", name, data)
	synctest.Wait()
}

// requests は、受け取った登録と解除の data を返す。
func (s *eventServer) requests() (list []any) {
	synctest.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.got {
		if m["messageType"] == subscribeType {
			list = append(list, m["data"])
		}
	}
	return list
}

func testEvent(n int) string { return fmt.Sprintf(`{"yourTestMessage":"m","counter":%d}`, n) }

func mustSubscribe(t *testing.T, c *Client) *Subscription[TestEvent] {
	t.Helper()
	s, err := c.SubscribeTest(t.Context(), "m")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// buffered は、今すぐ読める通知の数字と、チャネルが閉じているかを返す。
func buffered(s *Subscription[TestEvent]) (got []int, closed bool) {
	for {
		select {
		case e, ok := <-s.Events():
			if !ok {
				return got, true
			}
			got = append(got, e.Counter)
		default:
			return got, false
		}
	}
}

func wantEvents(t *testing.T, s *Subscription[TestEvent], closed bool, want ...int) {
	t.Helper()
	got, c := buffered(s)
	if !reflect.DeepEqual(got, want) || c != closed {
		t.Errorf("届いた通知 = %v(閉じた: %v)、%v(%v)のはず", got, c, want, closed)
	}
}

type object = map[string]any

func TestR16_1_SubscribeAndReceive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		sub := mustSubscribe(t, c)
		for i := range 5 {
			s.send("TestEvent", testEvent(i))
		}
		wantEvents(t, sub, false, 0, 1, 2, 3, 4)
		if sub.Err() != nil || sub.Dropped() != 0 {
			t.Errorf("Err = %v, Dropped = %d", sub.Err(), sub.Dropped())
		}
		want := []any{object{"eventName": "TestEvent", "subscribe": true, "config": object{"testMessageForEvent": "m"}}}
		if got := s.requests(); !reflect.DeepEqual(got, want) {
			t.Errorf("送った要求 = %v", got)
		}
	})
}

func TestR16_2_EventBeforeResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, func(c *websocket.Conn, m message) bool {
			reply(c, "event", "TestEvent", testEvent(1))
			return false
		})
		sub := mustSubscribe(t, c)
		s.send("TestEvent", testEvent(2))
		wantEvents(t, sub, false, 1, 2)
	})
}

func TestR16_3_Refused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := 0
		c, s := startEvents(t, func(c *websocket.Conn, m message) bool {
			if n++; n > 1 {
				return false
			}
			reply(c, m.id(), "APIError", `{"errorID":950,"message":"m"}`)
			return true
		})
		sub, err := c.SubscribeTest(t.Context(), "m")
		if e, ok := errors.AsType[*APIError](err); sub != nil || !ok || e.ID != 950 {
			t.Errorf("got %v, %v", sub, err)
		}
		s.send("TestEvent", testEvent(1)) // 捨てる
		wantEvents(t, mustSubscribe(t, c), false)
	})
}

func TestR16_4_AlreadySubscribed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		c, s := startEvents(t, func(*websocket.Conn, message) bool { <-release; return false })
		first := make(chan *Subscription[TestEvent])
		go func() { first <- mustSubscribe(t, c) }()
		again := func(when string) {
			t.Helper()
			synctest.Wait()
			if sub, err := c.SubscribeTest(t.Context(), "other"); sub != nil || !errors.Is(err, ErrAlreadySubscribed) {
				t.Errorf("%s: %v, %v", when, sub, err)
			}
		}
		again("応答を待つ間")
		close(release)
		sub := <-first
		again("登録の後")
		if got := s.requests(); len(got) != 1 {
			t.Errorf("%d件送った", len(got))
		}
		s.send("TestEvent", testEvent(1))
		wantEvents(t, sub, false, 1)
		if _, err := c.SubscribeModelLoaded(t.Context()); err != nil {
			t.Errorf("他の種類: %v", err)
		}
	})
}

func TestR16_5_Unsubscribe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		sub := mustSubscribe(t, c)
		other, err := c.SubscribeModelLoaded(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.send("TestEvent", testEvent(1)) // 読む前に解除する
		for range 2 {
			if err := sub.Unsubscribe(t.Context()); err != nil {
				t.Error(err)
			}
		}
		s.send("TestEvent", testEvent(2))
		wantEvents(t, sub, true)
		if sub.Err() != nil {
			t.Errorf("Err = %v", sub.Err())
		}
		s.send("ModelLoadedEvent", `{"modelLoaded":true,"modelID":"m1"}`)
		if len(other.Events()) != 1 {
			t.Error("他の種類が届かない")
		}
		again := mustSubscribe(t, c)
		s.send("TestEvent", testEvent(3))
		wantEvents(t, again, false, 3)
		got := s.requests()
		if len(got) != 4 || !reflect.DeepEqual(got[2], any(object{"eventName": "TestEvent", "subscribe": false})) {
			t.Errorf("送った要求 = %v", got)
		}
	})
}

// 解除の応答が来なくても、通知はもう渡さない。
func TestR16_5_UnsubscribeWithoutResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, func(_ *websocket.Conn, m message) bool { return m["data"].(object)["subscribe"] == false })
		sub := mustSubscribe(t, c)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		done := make(chan error)
		go func() { done <- sub.Unsubscribe(ctx) }()
		synctest.Wait()
		s.send("TestEvent", testEvent(1))
		wantEvents(t, sub, true)
		if _, err := c.SubscribeTest(t.Context(), ""); !errors.Is(err, ErrAlreadySubscribed) {
			t.Errorf("解除が終わる前の登録: %v", err)
		}
		if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
		again := mustSubscribe(t, c)
		s.send("TestEvent", testEvent(2))
		wantEvents(t, again, false, 2)
	})
}

func TestR16_6_R16_7_SlowReceiver(t *testing.T) {
	for _, tt := range []struct{ sent, dropped int }{{255, 0}, {256, 0}, {257, 1}, {600, 344}} {
		t.Run(fmt.Sprint(tt.sent), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := startEvents(t, nil)
				sub := mustSubscribe(t, c)
				other, err := c.SubscribeModelLoaded(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				for i := range tt.sent {
					s.send("TestEvent", testEvent(i))
				}
				// 読まなくても、要求、他の通知、pingは止まらない。
				if err := c.InjectParameters(t.Context(), values(1)); err != nil {
					t.Error(err)
				}
				s.send("ModelLoadedEvent", `{"modelLoaded":true,"modelID":"m1"}`)
				if len(other.Events()) != 1 {
					t.Error("他の種類が届かない")
				}
				time.Sleep(5 * time.Minute)
				if c.Err() != nil {
					t.Error(c.Err())
				}
				if n := sub.Dropped(); n != tt.dropped {
					t.Errorf("捨てた数 = %d、%d のはず", n, tt.dropped)
				}
				var want []int
				for i := tt.dropped; i < tt.sent; i++ {
					want = append(want, i)
				}
				wantEvents(t, sub, false, want...)
			})
		})
	}
}

func TestR16_8_MissingField(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		sub := mustSubscribe(t, c)
		other, err := c.SubscribeModelLoaded(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.send("TestEvent", testEvent(1))
		s.send("TestEvent", `{"yourTestMessage":"m"}`)
		s.send("TestEvent", testEvent(2))
		wantEvents(t, sub, true, 1)
		if !errors.Is(sub.Err(), ErrUnexpectedResponse) {
			t.Errorf("Err = %v", sub.Err())
		}
		if err := sub.Unsubscribe(t.Context()); err != nil || !errors.Is(sub.Err(), ErrUnexpectedResponse) {
			t.Errorf("終わった後の解除: %v, Err = %v", err, sub.Err())
		}
		s.send("ModelLoadedEvent", `{"modelLoaded":true,"modelID":"m1"}`)
		if len(other.Events()) != 1 || c.Err() != nil {
			t.Errorf("他の登録か接続が終わった: %v", c.Err())
		}
		again := mustSubscribe(t, c)
		s.send("TestEvent", testEvent(3))
		wantEvents(t, again, false, 3)
	})
}

// 登録の応答を待つ間に、形の違う通知が届いた。
func TestR16_8_MissingFieldBeforeResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := 0
		c, _ := startEvents(t, func(c *websocket.Conn, m message) bool {
			if n++; n == 1 {
				reply(c, "event", "TestEvent", `{}`)
			}
			return false
		})
		if sub, err := c.SubscribeTest(t.Context(), ""); sub != nil || !errors.Is(err, ErrUnexpectedResponse) {
			t.Errorf("got %v, %v", sub, err)
		}
		mustSubscribe(t, c)
	})
}

func TestR16_9_R16_10_ConnectionEnds(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  func(*Client)
		want error
	}{
		{"closed", func(c *Client) { c.Close() }, ErrClosed},
		{"disconnected", func(c *Client) { c.session.disconnect("test") }, ErrDisconnected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := startEvents(t, nil)
				sub := mustSubscribe(t, c)
				s.send("TestEvent", testEvent(1))
				tt.end(c)
				wantEvents(t, sub, true, 1) // 届いていたものは読める
				if !errors.Is(sub.Err(), tt.want) || sub.Err().Error() != c.Err().Error() {
					t.Errorf("Err = %v、接続は %v", sub.Err(), c.Err())
				}
				if err := sub.Unsubscribe(t.Context()); err != nil {
					t.Errorf("終わった後の解除: %v", err)
				}
				if again, err := c.SubscribeTest(t.Context(), ""); again != nil || !errors.Is(err, tt.want) {
					t.Errorf("終わった後の登録: %v, %v", again, err)
				}
			})
		})
	}
}

// 登録と解除の応答を待つ間に切れた。
func TestR16_9_DisconnectedWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := false
		c, _ := startEvents(t, func(*websocket.Conn, message) bool { return silent })
		sub := mustSubscribe(t, c)
		silent = true
		subscribed, unsubscribed := make(chan error, 1), make(chan error, 1)
		go func() { _, err := c.SubscribeModelLoaded(t.Context()); subscribed <- err }()
		go func() { unsubscribed <- sub.Unsubscribe(t.Context()) }()
		synctest.Wait()
		c.session.disconnect("test")
		if err := <-subscribed; !errors.Is(err, ErrDisconnected) {
			t.Errorf("登録: %v", err)
		}
		if err := <-unsubscribed; err != nil { // 切れれば、登録は消えている
			t.Errorf("解除: %v", err)
		}
	})
}

func TestR16_11_R16_12_UnrelatedEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, func(c *websocket.Conn, m message) bool {
			// 応答の前に、同じ requestID の通知を送る。
			reply(c, m.id(), "TestEvent", testEvent(1))
			reply(c, m.id(), "ModelMovedEvent", `{}`)
			return false
		})
		if err := c.InjectParameters(t.Context(), values(1)); err != nil {
			t.Errorf("通知を応答とみなした: %v", err)
		}
		sub := mustSubscribe(t, c)
		s.send("ModelMovedEvent", `{}`)
		wantEvents(t, sub, false, 1)
		if c.Err() != nil {
			t.Error(c.Err())
		}
	})
}

// 一方の種類の通知を1つ受け取る。
func receiveOne[E any](t *testing.T, name, data string, subscribe func(*Client) (*Subscription[E], error)) (E, error) {
	t.Helper()
	var got E
	var err error
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		sub, e := subscribe(c)
		if e != nil {
			t.Fatal(e)
		}
		s.send(name, data)
		select {
		case got = <-sub.Events():
		default:
			t.Error("届かない")
		}
		err = sub.Err()
	})
	return got, err
}

func modelLoaded(c *Client) (*Subscription[ModelLoadedEvent], error) {
	return c.SubscribeModelLoaded(context.Background())
}

func hotkeyTriggered(c *Client) (*Subscription[HotkeyTriggeredEvent], error) {
	return c.SubscribeHotkeyTriggered(context.Background(), HotkeyFilter{})
}

func testEvents(c *Client) (*Subscription[TestEvent], error) {
	return c.SubscribeTest(context.Background(), "")
}

func check[E comparable](t *testing.T, name, data string, subscribe func(*Client) (*Subscription[E], error), want E) {
	t.Run(name, func(t *testing.T) {
		if got, err := receiveOne(t, name, data, subscribe); got != want || err != nil {
			t.Errorf("got %+v, %v\nwant %+v", got, err, want)
		}
	})
}

// 公式の例。
func TestR17_1_R17_2_R17_3_OfficialExamples(t *testing.T) {
	check(t, "ModelLoadedEvent", `{"modelLoaded":true,"modelName":"My VTS Model Name","modelID":"165131471d8a4e42aae01a9738f255ef"}`,
		modelLoaded, ModelLoadedEvent{Loaded: true, ModelID: "165131471d8a4e42aae01a9738f255ef", ModelName: "My VTS Model Name"})
	check(t, "HotkeyTriggeredEvent", `{"hotkeyID":"21bf7ade9e664f3ec29d05156e4ce5c1","hotkeyName":"Eyes Cry","hotkeyAction":"ToggleExpression",
		"hotkeyFile":"EyesCry.exp3.json","hotkeyTriggeredByAPI":false,"modelID":"d8ee771d2909873b1aa0226d03ef4f51","modelName":"Akari","isLive2DItem":false}`,
		hotkeyTriggered, HotkeyTriggeredEvent{ID: "21bf7ade9e664f3ec29d05156e4ce5c1", Name: "Eyes Cry", Type: "ToggleExpression",
			File: "EyesCry.exp3.json", ModelID: "d8ee771d2909873b1aa0226d03ef4f51", ModelName: "Akari"})
	check(t, "TestEvent", `{"yourTestMessage":"text the event will return","counter":672}`,
		testEvents, TestEvent{Message: "text the event will return", Counter: 672})
}

func TestR17_5_R17_6_OptionalFields(t *testing.T) {
	check(t, "ModelLoadedEvent", `{"modelLoaded":false,"modelID":""}`, modelLoaded, ModelLoadedEvent{})
	check(t, "HotkeyTriggeredEvent", `{"hotkeyID":"h","hotkeyTriggeredByAPI":true}`, hotkeyTriggered, HotkeyTriggeredEvent{ID: "h", ByAPI: true})
	check(t, "HotkeyTriggeredEvent", `{"hotkeyID":"h","hotkeyTriggeredByAPI":false,"hotkeyAction":"BrandNew","isLive2DItem":true,"added":1}`,
		hotkeyTriggered, HotkeyTriggeredEvent{ID: "h", Type: "BrandNew", IsItem: true})
	check(t, "TestEvent", `{"counter":0}`, testEvents, TestEvent{})
}

func missing[E any](t *testing.T, name, data string, subscribe func(*Client) (*Subscription[E], error)) {
	t.Run(name, func(t *testing.T) {
		if got, err := receiveOne(t, name, data, subscribe); !errors.Is(err, ErrUnexpectedResponse) {
			t.Errorf("%s: got %+v, %v", data, got, err)
		}
	})
}

func TestR17_5_RequiredFields(t *testing.T) {
	missing(t, "ModelLoadedEvent", `{"modelID":"m"}`, modelLoaded)
	missing(t, "ModelLoadedEvent", `{"modelLoaded":true}`, modelLoaded)
	missing(t, "ModelLoadedEvent", `{"modelLoaded":"true","modelID":"m"}`, modelLoaded)
	missing(t, "HotkeyTriggeredEvent", `{"hotkeyTriggeredByAPI":true}`, hotkeyTriggered)
	missing(t, "HotkeyTriggeredEvent", `{"hotkeyID":"h"}`, hotkeyTriggered)
	missing(t, "TestEvent", `{"yourTestMessage":"m"}`, testEvents)
}

func TestR17_4_Config(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		ctx := t.Context()
		ids := []string{"a", "b"}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		m, err := c.SubscribeModelLoaded(ctx, ids...)
		must(err)
		h, err := c.SubscribeHotkeyTriggered(ctx, HotkeyFilter{Type: "ToggleExpression", IgnoreAPI: true})
		must(err)
		e, err := c.SubscribeTest(ctx, "text the event will return")
		must(err)
		must(errors.Join(m.Unsubscribe(ctx), h.Unsubscribe(ctx), e.Unsubscribe(ctx)))
		_, err = c.SubscribeModelLoaded(ctx)
		must(err)
		_, err = c.SubscribeHotkeyTriggered(ctx, HotkeyFilter{})
		must(err)
		_, err = c.SubscribeTest(ctx, "")
		must(err)
		on := func(name string, config object) any {
			return object{"eventName": name, "subscribe": true, "config": config}
		}
		off := func(name string) any { return object{"eventName": name, "subscribe": false} }
		want := []any{
			on("ModelLoadedEvent", object{"modelID": []any{"a", "b"}}),
			on("HotkeyTriggeredEvent", object{"onlyForAction": "ToggleExpression", "ignoreHotkeysTriggeredByAPI": true}),
			on("TestEvent", object{"testMessageForEvent": "text the event will return"}),
			off("ModelLoadedEvent"), off("HotkeyTriggeredEvent"), off("TestEvent"),
			on("ModelLoadedEvent", object{}), on("HotkeyTriggeredEvent", object{}), on("TestEvent", object{}),
		}
		if got := s.requests(); !reflect.DeepEqual(got, want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
}

// 登録、解除、受け取り、終了を同時に行う(go test -race で確かめる)。
func TestQ2_Q3_ConcurrentSubscriptions(t *testing.T) {
	url := rawServer(t, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			reply(c, "e", "TestEvent", testEvent(1))
			reply(c, m.id(), "EventSubscriptionResponse", accept1)
			reply(c, "e", "TestEvent", testEvent(2))
		}
	})
	for i := range 20 {
		c := mustDial(t, &Options{URL: url})
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for {
					sub, err := c.SubscribeTest(t.Context(), "")
					if errors.Is(err, ErrAlreadySubscribed) {
						time.Sleep(10 * time.Microsecond)
						continue
					}
					if err != nil {
						return
					}
					wg.Go(func() {
						for range sub.Events() {
						}
						sub.Err()
						sub.Dropped()
					})
					sub.Unsubscribe(t.Context())
				}
			})
		}
		time.Sleep(time.Duration(i) * ms / 4)
		c.Close()
		wg.Wait()
	}
}
