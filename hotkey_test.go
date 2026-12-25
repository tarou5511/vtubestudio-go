package vts

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

const (
	listType    = "HotkeysInCurrentModelRequest"
	triggerType = "HotkeyTriggerRequest"

	// 公式の例から3件を残したもの。
	officialHotkeys = `{
		"modelLoaded": true,
		"modelName": "My Currently Loaded Model",
		"modelID": "UniqueIDOfModel",
		"availableHotkeys": [
			{"name": "My first hotkey", "type": "ToggleExpression", "description": "Toggles an expression",
			 "file": "myExpression_1.exp3.json", "hotkeyID": "SomeUniqueIdToIdentifyHotkeyWith1",
			 "keyCombination": [], "onScreenButtonID": 8},
			{"name": "My second hotkey", "type": "TriggerAnimation", "description": "Triggers an animation",
			 "file": "myAnimation.motion3.json", "hotkeyID": "SomeUniqueIdToIdentifyHotkeyWith2",
			 "keyCombination": [], "onScreenButtonID": -1},
			{"name": "My fifth hotkey", "type": "Unset", "description": "No action set for hotkey",
			 "file": "", "hotkeyID": "SomeUniqueIdToIdentifyHotkeyWith5",
			 "keyCombination": [], "onScreenButtonID": 5}
		]
	}`
	emptyHotkeys = `{"modelLoaded":true,"modelName":"n","modelID":"m","availableHotkeys":[]}`
)

// 置いたアイテム。IDとファイル名を取り違えると分かるように、違う値にする。
var ribbon = Item{ID: "18de53dc47154b00afdd382a6ebd2194", FileName: "Ribbon (@denchisoft)", Type: "Live2D"}

func TestR8_1_R8_2_R8_4_Hotkeys(t *testing.T) {
	var got HotkeyList
	m := exchange(t, "HotkeysInCurrentModelResponse", officialHotkeys, func(c *Client) {
		var err error
		if got, err = c.Hotkeys(t.Context()); err != nil {
			t.Error(err)
		}
	})
	want := HotkeyList{
		ModelLoaded: true, ModelName: "My Currently Loaded Model", ModelID: "UniqueIDOfModel",
		Hotkeys: []Hotkey{
			{ID: "SomeUniqueIdToIdentifyHotkeyWith1", Name: "My first hotkey", Type: "ToggleExpression",
				Description: "Toggles an expression", File: "myExpression_1.exp3.json", Button: 8},
			{ID: "SomeUniqueIdToIdentifyHotkeyWith2", Name: "My second hotkey", Type: "TriggerAnimation",
				Description: "Triggers an animation", File: "myAnimation.motion3.json", Button: 0},
			{ID: "SomeUniqueIdToIdentifyHotkeyWith5", Name: "My fifth hotkey", Type: "Unset",
				Description: "No action set for hotkey", File: "", Button: 5},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if data, ok := m["data"]; m["messageType"] != listType || ok {
		t.Errorf("messageType = %v, data = %v", m["messageType"], data)
	}
}

func TestR8_3_NoModelLoaded(t *testing.T) {
	for _, tt := range []struct {
		name, data string
		loaded     bool
	}{
		{"no model", `{"modelLoaded":false,"modelName":"","modelID":"","availableHotkeys":[]}`, false},
		{"model without hotkeys", emptyHotkeys, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := respond(t, "HotkeysInCurrentModelResponse", tt.data).Hotkeys(t.Context())
			if err != nil || got.ModelLoaded != tt.loaded || len(got.Hotkeys) != 0 {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestR8_5_R8_7_LenientFields(t *testing.T) {
	for _, tt := range []struct {
		name, hotkey string
		want         Hotkey
	}{
		{"unknown type", `{"hotkeyID":"a","name":"n","type":"BrandNew","description":"d","file":"f","onScreenButtonID":1}`,
			Hotkey{ID: "a", Name: "n", Type: "BrandNew", Description: "d", File: "f", Button: 1}},
		{"only ID", `{"hotkeyID":"a"}`, Hotkey{ID: "a"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := `{"modelLoaded":true,"availableHotkeys":[` + tt.hotkey + `]}`
			got, err := respond(t, "HotkeysInCurrentModelResponse", data).Hotkeys(t.Context())
			if want := (HotkeyList{ModelLoaded: true, Hotkeys: []Hotkey{tt.want}}); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestR8_6_MissingFields(t *testing.T) {
	for _, data := range []string{
		`{"availableHotkeys":[]}`,
		`{"modelLoaded":true}`,
		`{"modelLoaded":true,"availableHotkeys":null}`,
		`{"modelLoaded":true,"availableHotkeys":[{"hotkeyID":"a"},{"name":"n"}]}`,
		`{"modelLoaded":true,"availableHotkeys":[{"hotkeyID":"a","name":5}]}`,
		`null`,
	} {
		t.Run(data, func(t *testing.T) {
			got, err := respond(t, "HotkeysInCurrentModelResponse", data).Hotkeys(t.Context())
			if !errors.Is(err, ErrUnexpectedResponse) || !reflect.DeepEqual(got, HotkeyList{}) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestR8_8_R8_9_R8_10_OtherTargets(t *testing.T) {
	for _, tt := range []struct {
		name string
		list func(context.Context, *Client) (HotkeyList, error)
		want map[string]any // 送る data のすべて
	}{
		{"model", func(ctx context.Context, c *Client) (HotkeyList, error) { return c.ModelHotkeys(ctx, "id-1") },
			map[string]any{"modelID": "id-1"}},
		{"item", func(ctx context.Context, c *Client) (HotkeyList, error) { return c.ItemHotkeys(ctx, ribbon) },
			map[string]any{"live2DItemFileName": ribbon.FileName}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// 読み込まれていないモデルでも、ホットキーは返る。
			data := `{"modelLoaded":false,"modelName":"n","modelID":"id-1","availableHotkeys":[{"hotkeyID":"a"}]}`
			m := exchange(t, "HotkeysInCurrentModelResponse", data, func(c *Client) {
				got, err := tt.list(t.Context(), c)
				want := HotkeyList{ModelName: "n", ModelID: "id-1", Hotkeys: []Hotkey{{ID: "a"}}}
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("got %+v, %v", got, err)
				}
			})
			if m["messageType"] != listType || !reflect.DeepEqual(m["data"], any(tt.want)) {
				t.Errorf("送った要求: %v", m)
			}
		})
	}
}

// 空は、公式では「今のモデル」の意味になる。取り違えて動かさないように、送らない。
func TestR8_11_R9_6_EmptyTarget(t *testing.T) {
	for name, call := range map[string]func(context.Context, *Client) error{
		"model": func(ctx context.Context, c *Client) error { _, err := c.ModelHotkeys(ctx, ""); return err },
		"item list": func(ctx context.Context, c *Client) error {
			_, err := c.ItemHotkeys(ctx, Item{ID: "a", Type: "Live2D"})
			return err
		},
		"item trigger": func(ctx context.Context, c *Client) error {
			_, err := c.TriggerItemHotkey(ctx, Item{FileName: "a", Type: "Live2D"}, "hotkey")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			state := `{"active":true,"vTubeStudioVersion":"1","currentSessionAuthenticated":true}`
			first := exchange(t, "APIStateResponse", state, func(c *Client) {
				if err := call(t.Context(), c); err == nil || errors.Is(err, ErrUnexpectedResponse) {
					t.Errorf("err = %v", err)
				}
				c.APIState(t.Context())
			})
			if first["messageType"] != "APIStateRequest" {
				t.Errorf("空の指定なのに送った: %v", first)
			}
		})
	}
}

func TestR9_1_R9_2_R9_5_Trigger(t *testing.T) {
	current := func(ctx context.Context, c *Client, hotkey string) (string, error) {
		return c.TriggerHotkey(ctx, hotkey)
	}
	item := func(ctx context.Context, c *Client, hotkey string) (string, error) {
		return c.TriggerItemHotkey(ctx, ribbon, hotkey)
	}
	for _, tt := range []struct {
		name, hotkey string
		trigger      func(context.Context, *Client, string) (string, error)
		want         map[string]any
	}{
		{"current model", "My Hotkey", current, map[string]any{"hotkeyID": "My Hotkey"}},
		{"not altered", " 笑顔 SMILE ", current, map[string]any{"hotkeyID": " 笑顔 SMILE "}},
		{"empty hotkey", "", current, map[string]any{"hotkeyID": ""}},
		{"item", "My Hotkey", item, map[string]any{"hotkeyID": "My Hotkey", "itemInstanceID": ribbon.ID}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := exchange(t, "HotkeyTriggerResponse", `{"hotkeyID":"UniqueIdOfHotkeyThatWasExecuted"}`, func(c *Client) {
				if id, err := tt.trigger(t.Context(), c, tt.hotkey); err != nil || id != "UniqueIdOfHotkeyThatWasExecuted" {
					t.Errorf("got %q, %v", id, err)
				}
			})
			if m["messageType"] != triggerType || !reflect.DeepEqual(m["data"], any(tt.want)) {
				t.Errorf("送った要求: %v", m)
			}
		})
	}
}

func TestR5_4_R9_1_TriggerWithoutID(t *testing.T) {
	for _, data := range []string{`{}`, `null`, `{"hotkeyID":null}`, `{"hotkeyID":5}`} {
		id, err := respond(t, "HotkeyTriggerResponse", data).TriggerHotkey(t.Context(), "a")
		if !errors.Is(err, ErrUnexpectedResponse) || id != "" {
			t.Errorf("%s: got %q, %v", data, id, err)
		}
	}
}

// 失敗しても結果が分からなくても、二重に動かさないように送り直さない。
func TestR9_3_NoRetry(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer func(*websocket.Conn, message, context.CancelFunc)
		want   error
	}{
		{"error", func(c *websocket.Conn, m message, _ context.CancelFunc) {
			reply(c, m.id(), "APIError", `{"errorID":203,"message":"cooldown"}`)
		}, ErrHotkeyCooldown},
		{"canceled", func(_ *websocket.Conn, _ message, cancel context.CancelFunc) { cancel() }, context.Canceled},
		{"deadline", func(*websocket.Conn, message, context.CancelFunc) {}, context.DeadlineExceeded},
		{"disconnected", func(c *websocket.Conn, _ message, _ context.CancelFunc) { c.CloseNow() }, ErrDisconnected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				var sent atomic.Int32
				c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
					for m := read(c); m != nil; m = read(c) {
						if sent.Add(1) == 1 {
							tt.answer(c, m, cancel)
						}
					}
				}))
				if _, err := c.TriggerHotkey(ctx, "a"); !errors.Is(err, tt.want) {
					t.Errorf("err = %v, want %v", err, tt.want)
				}
				time.Sleep(time.Minute)
				if n := sent.Load(); n != 1 {
					t.Errorf("%d回送った", n)
				}
			})
		})
	}
}

func TestR9_4_NoDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int32
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			for m := read(c); m != nil; m = read(c) {
				sent.Add(1)
				reply(c, m.id(), "HotkeyTriggerResponse", `{"hotkeyID":"a"}`)
			}
		}))
		start := time.Now()
		for range 50 {
			if _, err := c.TriggerHotkey(t.Context(), "a"); err != nil {
				t.Fatal(err)
			}
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("50回の実行で %v 待った", d)
		}
		if n := sent.Load(); n != 50 {
			t.Errorf("50回の実行で%d回送った", n)
		}
	})
}

// 前の応答を待たずに、同時に求められたものをすべて送る。
func TestR9_4_NoQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int32
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			for read(c) != nil { // 応答しない
				sent.Add(1)
			}
		}))
		for range 40 {
			go c.TriggerHotkey(t.Context(), "a")
		}
		synctest.Wait()
		if n := sent.Load(); n != 40 {
			t.Errorf("40件のうち%d件しか送っていない", n)
		}
		c.Close()
	})
}

// どの関数も、応答を待つ間に期限が来たら戻る。
func TestR2_5_DeadlineForEveryCall(t *testing.T) {
	for name, call := range map[string]func(context.Context, *Client) error{
		"Hotkeys":       func(ctx context.Context, c *Client) error { _, err := c.Hotkeys(ctx); return err },
		"ModelHotkeys":  func(ctx context.Context, c *Client) error { _, err := c.ModelHotkeys(ctx, "a"); return err },
		"ItemHotkeys":   func(ctx context.Context, c *Client) error { _, err := c.ItemHotkeys(ctx, ribbon); return err },
		"TriggerHotkey": func(ctx context.Context, c *Client) error { _, err := c.TriggerHotkey(ctx, "a"); return err },
		"TriggerItemHotkey": func(ctx context.Context, c *Client) error {
			_, err := c.TriggerItemHotkey(ctx, ribbon, "a")
			return err
		},
		"Models": func(ctx context.Context, c *Client) error { _, err := c.Models(ctx); return err },
		"Items":  func(ctx context.Context, c *Client) error { _, err := c.Items(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stop := make(chan struct{})
				t.Cleanup(func() { close(stop) })
				c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) { read(c); <-stop }))
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				start := time.Now()
				if err := call(ctx, c); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
					t.Errorf("%v 後に %v", time.Since(start), err)
				}
			})
		})
	}
}
