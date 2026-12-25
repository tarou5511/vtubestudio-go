package vts

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestR24_1_Request(t *testing.T) {
	const response = `{"a": 1.50, "big":12345678901234567890,  "s":"<&>"}`
	for _, tt := range []struct {
		data string
		want any
	}{
		{`{"unloadAllInScene":false,"zero":0,"none":null,"list":[1,"<&>"]}`,
			object{"unloadAllInScene": false, "zero": 0.0, "none": nil, "list": []any{1.0, "<&>"}}},
		{" \t\r\n{}", object{}},
		{"", nil},
	} {
		var data json.RawMessage
		if tt.data != "" {
			data = json.RawMessage(tt.data)
		}
		m := exchange(t, "ItemUnloadResponse", response, func(c *Client) {
			if got, err := c.Request(t.Context(), "ItemUnloadRequest", data); string(got) != response || err != nil {
				t.Errorf("got %s, %v", got, err)
			}
		})
		if _, ok := m["data"]; m["messageType"] != "ItemUnloadRequest" || !reflect.DeepEqual(m["data"], tt.want) || ok != (tt.data != "") {
			t.Errorf("送った要求: %v", m)
		}
	}
}

func TestR24_2_Failures(t *testing.T) {
	if got, err := respond(t, "ItemLoadResponse", `{}`).Request(t.Context(), "ItemUnloadRequest", nil); got != nil || !errors.Is(err, ErrUnexpectedResponse) {
		t.Errorf("違う種類の応答: %s, %v", got, err)
	}
	_, err := respond(t, "APIError", `{"errorID":9,"message":"m"}`).Request(t.Context(), "NDIConfigRequest", nil)
	if e, ok := errors.AsType[*APIError](err); !ok || e.ID != 9 || !errors.Is(err, ErrPermissionRequired) {
		t.Errorf("APIError: %v", err)
	}
}

func TestR24_3_R24_4_InvalidRequest(t *testing.T) {
	for _, name := range []string{"", "Request", "ItemUnload", "ItemUnloadrequest", "ItemUnloadRequest ",
		"AuthenticationTokenRequest", "AuthenticationRequest", "EventSubscriptionRequest", "authenticationtokenRequest"} {
		t.Run(name, func(t *testing.T) {
			notSent(t, func(c *Client) error { _, err := c.Request(t.Context(), name, nil); return err })
		})
	}
	for _, data := range []string{"", " ", "null", "[]", `"a"`, "1", "{", `{"a":}`, "{}{}", "{} x", "{\"a\":\"\xff\"}"} {
		t.Run(data, func(t *testing.T) {
			notSent(t, func(c *Client) error {
				_, err := c.Request(t.Context(), "ItemUnloadRequest", json.RawMessage(data))
				return err
			})
			notSent(t, func(c *Client) error {
				_, err := c.SubscribeRaw(t.Context(), "ItemEvent", json.RawMessage(data))
				return err
			})
		})
	}
}

func TestR24_6_InvalidEventName(t *testing.T) {
	for _, name := range []string{"", "Event", "Item", "Itemevent", "ItemEvent "} {
		notSent(t, func(c *Client) error { _, err := c.SubscribeRaw(t.Context(), name, nil); return err })
	}
}

func TestR24_5_SubscribeRaw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		config := json.RawMessage(`{"itemFileNames":["a"],"x":0}`)
		items, err := c.SubscribeRaw(t.Context(), "ItemEvent", config)
		if err != nil {
			t.Fatal(err)
		}
		copy(config, `{"itemFileNames":["b"],"x":1}`) // 後から変えても影響しない
		test, err := c.SubscribeRaw(t.Context(), "TestEvent", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.SubscribeTest(t.Context(), ""); !errors.Is(err, ErrAlreadySubscribed) {
			t.Errorf("専用の関数との二重の登録: %v", err)
		}
		if _, err := c.SubscribeRaw(t.Context(), "ItemEvent", nil); !errors.Is(err, ErrAlreadySubscribed) {
			t.Errorf("二重の登録: %v", err)
		}
		// どの内容でも、変えずに渡して続ける。
		sent := []string{`{"a": 1.50}`, `{}`, `[1, 2]`, `null`}
		for _, data := range sent {
			reply(w.conn, "e", "ItemEvent", data)
		}
		synctest.Wait()
		for _, want := range sent {
			select {
			case got := <-items.Events():
				if string(got) != want {
					t.Errorf("届いた内容 = %s、%s のはず", got, want)
				}
			default:
				t.Errorf("%s が届かない", want)
			}
		}
		if items.Err() != nil {
			t.Error(items.Err())
		}

		w.cut()
		time.Sleep(2 * time.Second)
		if err := test.Unsubscribe(t.Context()); err != nil {
			t.Error(err)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		on := object{"eventName": "ItemEvent", "subscribe": true, "config": object{"itemFileNames": []any{"a"}, "x": 0.0}}
		onTest := object{"eventName": "TestEvent", "subscribe": true}
		off := object{"eventName": "TestEvent", "subscribe": false}
		for n, want := range map[int][]object{1: {on, onTest}, 2: {on, onTest, off}} {
			var got []object
			for _, a := range w.got {
				if a.n == n {
					got = append(got, a.data)
				}
			}
			slices.SortStableFunc(got, func(a, b object) int {
				if a["eventName"].(string) < b["eventName"].(string) {
					return -1
				} else if a["eventName"] == b["eventName"] {
					return 0
				}
				return 1
			})
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%d本目の要求 = %v、%v のはず", n, got, want)
			}
		}
	})
}

// 実機では、大文字と小文字が違う名前でも登録でき、通知は公式の名前で届く。
func TestR24_5_EventNameCase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		sub, err := c.SubscribeRaw(t.Context(), "testEvent", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.SubscribeTest(t.Context(), ""); !errors.Is(err, ErrAlreadySubscribed) {
			t.Errorf("二重の登録: %v", err)
		}
		reply(w.conn, "e", "TestEvent", `{}`)
		synctest.Wait()
		select {
		case <-sub.Events():
		default:
			t.Error("通知が届かない")
		}
		if err := sub.Unsubscribe(t.Context()); err != nil {
			t.Error(err)
		}
		if _, err := c.SubscribeTest(t.Context(), ""); err != nil {
			t.Errorf("解除した後の登録: %v", err)
		}
	})
}

// 名前とトークンを取り違えても、エラー文にトークンを出さない。
func TestQ1_RequestNameIsMasked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, secret)
		check := func(name string) {
			t.Helper()
			_, err := c.Request(t.Context(), secret+"Request", nil)
			if err == nil || strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %v", name, err)
			}
		}
		answer := func(messageType, data string) {
			w.set(func() {
				w.reply = func(_ int, c *websocket.Conn, m message) bool { reply(c, m.id(), messageType, data); return true }
			})
		}
		answer("APIError", `{"errorID":7,"message":"m"}`)
		check("失敗")
		answer("OtherResponse", `{}`)
		check("違う種類")
		c.Close()
		check("閉じた後")
	})
}
