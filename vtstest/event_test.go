package vtstest

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const eventType = "EventSubscriptionRequest"

func subscribed(t *testing.T, c *websocket.Conn, data, count, list string) {
	t.Helper()
	wantData(t, ask(t, c, eventType, data), "EventSubscriptionResponse",
		`{"subscribedEventCount":`+count+`,"subscribedEvents":[`+list+`]}`)
}

// quiet は、応答のほかに何も届いていないことを確かめる。
func quiet(t *testing.T, c *websocket.Conn) {
	t.Helper()
	if a := ask(t, c, stateType, ""); a.MessageType != "APIStateResponse" {
		t.Errorf("余分に届いた: %+v", a)
	}
}

func TestR7_18_Subscribe(t *testing.T) {
	_, c := scene(t)
	subscribed(t, c, `"eventName":"TestEvent","subscribe":true,"config":{"testMessageForEvent":"m"}`, "1", `"TestEvent"`)
	subscribed(t, c, `"eventName":"ModelLoadedEvent","subscribe":true`, "2", `"TestEvent","ModelLoadedEvent"`)
	subscribed(t, c, `"eventName":"TestEvent","subscribe":true`, "2", `"TestEvent","ModelLoadedEvent"`)
	subscribed(t, c, `"eventName":"TestEvent","subscribe":false`, "1", `"ModelLoadedEvent"`)
	subscribed(t, c, `"eventName":"TestEvent","subscribe":false`, "1", `"ModelLoadedEvent"`)
	for _, data := range []string{`"eventName":"NothingEvent","subscribe":true`, `"eventName":"NothingEvent","subscribe":false`, `"subscribe":true`} {
		wantError(t, ask(t, c, eventType, data), 950)
	}
	subscribed(t, c, `"subscribe":false`, "0", "")

	// 公式の16種類。
	names := []string{"TestEvent", "ModelLoadedEvent", "TrackingStatusChangedEvent", "BackgroundChangedEvent",
		"ModelConfigChangedEvent", "ModelMovedEvent", "ModelOutlineEvent", "HotkeyTriggeredEvent", "ExpressionToggledEvent",
		"ModelAnimationEvent", "ItemEvent", "ModelClickedEvent", "PostProcessingEvent", "Live2DCubismEditorConnectedEvent",
		"ArtMeshTrackingEvent", "ArtMeshOutlineEvent"}
	list := ""
	for i, name := range names {
		if i > 0 {
			list += ","
		}
		list += `"` + name + `"`
		subscribed(t, c, `"eventName":"`+name+`","subscribe":true`, fmt.Sprint(i+1), list)
	}
	subscribed(t, c, `"eventName":"","subscribe":false`, "0", "")
}

func TestR7_18_NotAuthenticated(t *testing.T) {
	s, _ := scene(t)
	c := dial(t, s)
	wantError(t, ask(t, c, eventType, `"eventName":"TestEvent","subscribe":true`), 8)
	s.Emit("TestEvent", object{})
	quiet(t, c)
}

func TestR7_19_Emit(t *testing.T) {
	s, a := scene(t)
	token := getToken(t, a)
	b, other := dial(t, s), dial(t, s)
	for _, c := range []*websocket.Conn{b, other} {
		if !auth(t, c, token) {
			t.Fatal("認証できない")
		}
	}
	subscribed(t, a, `"eventName":"TestEvent","subscribe":true`, "1", `"TestEvent"`)
	subscribed(t, b, `"eventName":"TestEvent","subscribe":true`, "1", `"TestEvent"`)
	subscribed(t, other, `"eventName":"ModelLoadedEvent","subscribe":true`, "1", `"ModelLoadedEvent"`)

	for i := range 3 {
		s.Emit("TestEvent", object{"yourTestMessage": "m", "counter": i})
	}
	ids := map[string]bool{}
	for _, c := range []*websocket.Conn{a, b} {
		for i := range 3 {
			e := receive(t, c)
			wantData(t, e, "TestEvent", fmt.Sprintf(`{"yourTestMessage":"m","counter":%d}`, i))
			if e.RequestID == "" || e.RequestID == "MyID" || ids[e.RequestID] {
				t.Errorf("requestID = %q", e.RequestID)
			}
			ids[e.RequestID] = true
		}
	}
	quiet(t, other)
	subscribed(t, a, `"eventName":"TestEvent","subscribe":false`, "0", "")
	s.Emit("TestEvent", json.RawMessage(`{"counter":9}`))
	quiet(t, a)
	wantData(t, receive(t, b), "TestEvent", `{"counter":9}`)
}

// JSONにできない値は、テストの書き誤りなので、すぐに分かるようにする。
func TestR7_19_EmitInvalid(t *testing.T) {
	s, _ := scene(t)
	defer func() {
		if recover() == nil {
			t.Error("panic しなかった")
		}
	}()
	s.Emit("TestEvent", func() {})
}

func TestR7_20_DisconnectClearsSubscriptions(t *testing.T) {
	s, c := scene(t)
	token := getToken(t, c)
	subscribed(t, c, `"eventName":"TestEvent","subscribe":true`, "1", `"TestEvent"`)
	s.Disconnect()
	s.Emit("TestEvent", object{})
	c = dial(t, s)
	if !auth(t, c, token) {
		t.Fatal("認証できない")
	}
	s.Emit("TestEvent", object{})
	quiet(t, c)
	subscribed(t, c, `"subscribe":false`, "0", "")
}

func TestR7_21_Refuse(t *testing.T) {
	s, c := scene(t)
	s.Refuse(true)
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if c, resp, err := websocket.Dial(ctx, s.URL, nil); err == nil || resp != nil {
			t.Errorf("受け付けたか、返事をした: %v, %v, %v", c, resp, err)
		}
	}
	quiet(t, c) // 今ある接続は切れない
	s.Refuse(false)
	quiet(t, dial(t, s))
}

func TestR7_22_RevokeTokens(t *testing.T) {
	s, c := scene(t)
	old := getToken(t, c)
	s.RevokeTokens()
	if !authenticated(t, c) {
		t.Error("認証済みの接続まで無効になった")
	}
	again := dial(t, s)
	if auth(t, again, old) {
		t.Error("無効にしたトークンで認証できた")
	}
	if !auth(t, again, getToken(t, again)) {
		t.Error("新しいトークンで認証できない")
	}
}

func TestQ2_ConcurrentEvents(t *testing.T) {
	s, c := scene(t)
	token := getToken(t, c)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { s.Emit("TestEvent", object{"counter": 1}) },
		func() { s.Emit("ModelLoadedEvent", object{}) },
		func() { s.Refuse(false) },
		func() { s.RevokeTokens() },
	} {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					f()
					time.Sleep(10 * time.Microsecond)
				}
			}
		})
	}
	for i := range 100 {
		write(t, c, fmt.Sprint(i), eventType, fmt.Sprintf(`"eventName":"TestEvent","subscribe":%v`, i%2 == 0))
		for receive(t, c).RequestID != fmt.Sprint(i) {
		}
	}
	auth2 := dial(t, s)
	auth(t, auth2, token)
	s.Disconnect()
	close(stop)
	wg.Wait()
}

// 実機と同じく、大文字と小文字が違っても、公式の名前で登録する。
func TestR7_18_EventNameCase(t *testing.T) {
	_, c := scene(t)
	subscribed(t, c, `"eventName":"testevent","subscribe":true`, "1", `"TestEvent"`)
	subscribed(t, c, `"eventName":"TESTEVENT","subscribe":false`, "0", ``)
}
