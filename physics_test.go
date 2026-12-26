package vts

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// 公式の例。真偽を見分けられるように、旧方式と上書きを真にした。
const physicsSettings = `{"modelLoaded":true,"modelName":"My Currently Loaded Model","modelID":"UniqueIDOfModel","modelHasPhysics":true,
	"physicsSwitchedOn":true,"usingLegacyPhysics":true,"physicsFPSSetting":-1,"baseStrength":50,"baseWind":17,
	"apiPhysicsOverrideActive":true,"apiPhysicsOverridePluginName":"Other Plugin","physicsGroups":[
	{"groupID":"PhysicsSetting1","groupName":"Hair Front Physics","strengthMultiplier":1.5,"windMultiplier":0.3},
	{"groupID":"PhysicsSetting2","groupName":"","strengthMultiplier":1,"windMultiplier":2}]}`

func TestR32_1_R32_2_Physics(t *testing.T) {
	want := Physics{ModelLoaded: true, ModelName: "My Currently Loaded Model", ModelID: "UniqueIDOfModel", Available: true, Enabled: true, Legacy: true,
		Strength: 50, Wind: 17, OverriddenBy: "Other Plugin", Groups: []PhysicsGroup{
			{ID: "PhysicsSetting1", Name: "Hair Front Physics", Strength: 1.5, Wind: 0.3}, {ID: "PhysicsSetting2", Strength: 1, Wind: 2}}}
	wantRequest(t, "GetCurrentModelPhysicsRequest", physicsSettings, nil, func(c *Client) error {
		got, err := c.Physics(t.Context())
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		return err
	})
	eachBool(t, physicsSettings, map[string]string{"modelLoaded": "", "modelHasPhysics": "Available", "physicsSwitchedOn": "Enabled",
		"usingLegacyPhysics": "Legacy", "apiPhysicsOverrideActive": ""}, want, func(data string) (any, error) {
		return respond(t, "GetCurrentModelPhysicsResponse", data).Physics(t.Context())
	})
	for _, tt := range []struct {
		old, new string
		check    func(Physics) bool
	}{
		{`"physicsFPSSetting":-1`, `"physicsFPSSetting":60`, func(p Physics) bool { return p.FPS == 60 }},
		{`"apiPhysicsOverrideActive":true`, `"apiPhysicsOverrideActive":false`, func(p Physics) bool { return p.OverriddenBy == "" && p.Strength == 50 }},
		{`"modelLoaded":true`, `"modelLoaded":false`, func(p Physics) bool { return reflect.DeepEqual(p, Physics{}) }}, // ほかの値に意味はない
	} {
		got, err := respond(t, "GetCurrentModelPhysicsResponse", strings.Replace(physicsSettings, tt.old, tt.new, 1)).Physics(t.Context())
		if err != nil || !tt.check(got) {
			t.Errorf("%s: %+v, %v", tt.new, got, err)
		}
	}
	if got, err := respond(t, "GetCurrentModelPhysicsResponse", `{"modelLoaded":false}`).Physics(t.Context()); err != nil || !reflect.DeepEqual(got, Physics{}) {
		t.Errorf("モデルなし: %+v, %v", got, err)
	}
}

func TestR32_3_MissingFields(t *testing.T) {
	eachResponseField(t, "GetCurrentModelPhysicsResponse", physicsSettings, []string{"modelLoaded", "modelHasPhysics", "physicsSwitchedOn",
		"baseStrength", "baseWind", "physicsGroups", "physicsGroups.groupID"}, func(c *Client) error { _, err := c.Physics(t.Context()); return err })
}

func base(value, seconds float64) object {
	return object{"id": "", "value": value, "setBaseValue": true, "overrideSeconds": seconds}
}

func group(id string, value, seconds float64) object {
	return object{"id": id, "value": value, "setBaseValue": false, "overrideSeconds": seconds}
}

func overrides(strength, wind []any) object {
	if strength == nil {
		strength = []any{}
	}
	if wind == nil {
		wind = []any{}
	}
	return object{"strengthOverrides": strength, "windOverrides": wind}
}

func TestR32_4_R32_5_OverridePhysics(t *testing.T) {
	for _, tt := range []struct {
		override PhysicsOverride
		d        time.Duration
		want     object
	}{
		{PhysicsOverride{GroupStrength: map[string]float64{"PhysicsSetting1": 1.5}, Wind: new(85)}, 2 * time.Second, // 公式の例。時間だけそろえた
			overrides([]any{group("PhysicsSetting1", 1.5, 2)}, []any{base(85, 2)})},
		{PhysicsOverride{Strength: new(0)}, 500 * time.Millisecond, overrides([]any{base(0, 0.5)}, nil)},
		{PhysicsOverride{Wind: new(0)}, 5 * time.Second, overrides(nil, []any{base(0, 5)})},
		{PhysicsOverride{GroupStrength: map[string]float64{"a": 0}}, time.Second, overrides([]any{group("a", 0, 1)}, nil)},
		{PhysicsOverride{Strength: new(100), GroupWind: map[string]float64{"c": 2, "a": 0, "b": 0.5}}, 1500 * time.Millisecond, // IDの順に並ぶ
			overrides([]any{base(100, 1.5)}, []any{group("a", 0, 1.5), group("b", 0.5, 1.5), group("c", 2, 1.5)})},
	} {
		wantRequest(t, "SetCurrentModelPhysicsRequest", `{}`, tt.want, func(c *Client) error { return c.OverridePhysics(t.Context(), tt.override, tt.d) })
	}
}

func TestR32_6_InvalidOverride(t *testing.T) {
	ok := PhysicsOverride{Wind: new(1)}
	for _, d := range []time.Duration{0, -time.Second, 500*time.Millisecond - 1, 5*time.Second + 1} {
		notSent(t, func(c *Client) error { return c.OverridePhysics(t.Context(), ok, d) })
	}
	for _, o := range []PhysicsOverride{{}, {GroupStrength: map[string]float64{}, GroupWind: map[string]float64{}},
		{GroupStrength: map[string]float64{"a": math.NaN()}}, {GroupWind: map[string]float64{"a": math.Inf(1)}}} {
		notSent(t, func(c *Client) error { return c.OverridePhysics(t.Context(), o, time.Second) })
		notSent(t, func(c *Client) error { _, err := c.HoldPhysics(t.Context(), o); return err })
	}
}

// overridden は、届いた上書きの時間と data を返す。
func (w *world) overridden() (list []arrival) {
	synctest.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.got {
		if a.kind == "SetCurrentModelPhysics" {
			list = append(list, a)
		}
	}
	return list
}

func TestR32_7_R32_8_HoldPhysics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		ctx, cancel := context.WithCancel(t.Context())
		h, err := c.HoldPhysics(ctx, PhysicsOverride{Wind: new(80), GroupStrength: map[string]float64{"a": 1.5}})
		if err != nil {
			t.Fatal(err)
		}
		cancel() // 最初の送信だけに使う
		time.Sleep(700 * ms)
		if err := h.Set(PhysicsOverride{Strength: new(10)}); err != nil {
			t.Error(err)
		}
		time.Sleep(100 * ms)
		for _, o := range []PhysicsOverride{{}, {GroupWind: map[string]float64{"a": math.NaN()}}} { // 前の内容を保ち続ける
			if h.Set(o) == nil {
				t.Errorf("%+v: 失敗しなかった", o)
			}
		}
		time.Sleep(500 * ms)
		w.cut()
		time.Sleep(1200 * ms)
		h.Stop()
		time.Sleep(time.Minute)
		if h.Err() != nil || h.Set(PhysicsOverride{Wind: new(1)}) == nil {
			t.Errorf("やめた後: %v", h.Err())
		}
		first, second := overrides([]any{group("a", 1.5, 2)}, []any{base(80, 2)}), overrides([]any{base(10, 2)}, nil)
		want := []arrival{ // 1300ミリ秒に切れ、2300ミリ秒につなぐ
			{1, 0, "SetCurrentModelPhysics", first}, {1, 500 * ms, "SetCurrentModelPhysics", first},
			{1, 700 * ms, "SetCurrentModelPhysics", second}, {1, 1200 * ms, "SetCurrentModelPhysics", second},
			{2, 2300 * ms, "SetCurrentModelPhysics", second}}
		if got := w.overridden(); !reflect.DeepEqual(got, want) {
			t.Errorf("届いた上書き\n got %v\nwant %v", got, want)
		}
	})
}

func TestR32_7_HoldPhysicsFails(t *testing.T) {
	apiError := func(c *websocket.Conn, m message) { reply(c, m.id(), "APIError", `{"errorID":702,"message":"m"}`) }
	silent := func(*websocket.Conn, message) {}
	for _, tt := range []struct {
		name   string
		answer func(*websocket.Conn, message)
		n      int // 何回目の送信から answer で答えるか
		want   error
		at     time.Duration
	}{
		{"first rejected", apiError, 1, ErrPhysicsInUse, 0},
		{"rejected", apiError, 3, ErrPhysicsInUse, time.Second},
		{"no response", silent, 2, ErrNoResponse, 5500 * ms},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, w := startWorld(t)
				n := 0
				w.set(func() {
					w.reply = func(_ int, c *websocket.Conn, m message) bool {
						if n++; n < tt.n {
							return false
						}
						tt.answer(c, m)
						return true
					}
				})
				h, err := c.HoldPhysics(t.Context(), PhysicsOverride{Wind: new(80)})
				if err == nil {
					<-h.Done()
					err = h.Err()
				} else if h != nil {
					t.Error("失敗したのに Hold を返した")
				}
				if d := time.Since(w.start); !errors.Is(err, tt.want) || d != tt.at || !strings.Contains(err.Error(), "SetCurrentModelPhysics") {
					t.Errorf("%v 後に %v", d, err)
				}
				time.Sleep(time.Minute)
				if got := w.overridden(); len(got) != tt.n {
					t.Errorf("%d回送った、%d回のはず", len(got), tt.n)
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		c, _ := startWorld(t)
		h, err := c.HoldPhysics(t.Context(), PhysicsOverride{Wind: new(80)})
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if !ended(h) || !errors.Is(h.Err(), ErrClosed) || !strings.Contains(h.Err().Error(), "SetCurrentModelPhysics") {
			t.Errorf("閉じた後: %v", h.Err())
		}
	})
}
