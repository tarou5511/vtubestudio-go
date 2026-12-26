package vts

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// configJSON は、公式の形の設定1つ。more にない項目は、公式の例と同じ、意味のない値にする。
func configJSON(id, kind, activation, more string) string {
	fields := []string{`"floatValue":0.0`, `"floatMin":0.0`, `"floatMax":0.0`, `"floatDefault":0.0`, `"intValue":0`, `"intMin":0`, `"intMax":0`,
		`"intDefault":0`, `"colorValue":""`, `"colorDefault":""`, `"colorHasAlpha":false`, `"boolValue":false`, `"boolDefault":false`,
		`"stringValue":""`, `"stringDefault":""`, `"sceneItemValue":""`, `"sceneItemDefault":""`}
	for _, f := range strings.Split(more, ",") {
		key, _, _ := strings.Cut(f, ":")
		if i := slices.IndexFunc(fields, func(s string) bool { return strings.HasPrefix(s, key+":") }); i >= 0 {
			fields[i] = f
		}
	}
	return fmt.Sprintf(`{"internalID":"internal","enumID":%q,"explanation":"about %s","type":%q,"activationConfig":%s,%s}`,
		id, id, kind, activation, strings.Join(fields, ","))
}

func effectList(configs ...string) string {
	return `{"postProcessingSupported":true,"postProcessingActive":true,"canSendPostProcessingUpdateRequestRightNow":true,"restrictedEffectsAllowed":true,
	"presetIsActive":true,"activePreset":"some_effects_preset_3","presetCount":2,"activeEffectCount":5,"effectCountBeforeFilter":29,
	"configCountBeforeFilter":258,"effectCountAfterFilter":4,"configCountAfterFilter":31,"postProcessingEffects":[
	{"internalID":"color_grading","enumID":"ColorGrading","explanation":"Color grading","effectIsActive":true,"effectIsRestricted":true,
	"configEntries":[` + strings.Join(configs, ",") + `]}],"postProcessingPresets":["My Cool Preset","some_effects_preset_1"]}`
}

func listRequest(presets, effects bool) object {
	return object{"fillPostProcessingPresetsArray": presets, "fillPostProcessingEffectsArray": effects}
}

func TestR33_1_PostProcessing(t *testing.T) {
	want := PostProcessingStatus{PostProcessingState{Active: true, Preset: "some_effects_preset_3", ActiveEffects: 5}, true, true, true}
	list := strings.NewReplacer("\n", "", "\t", "").Replace(effectList())
	list = list[:strings.Index(list, `,"postProcessingEffects"`)] + "}"
	wantRequest(t, "PostProcessingListRequest", list, listRequest(false, false), func(c *Client) error {
		got, err := c.PostProcessing(t.Context())
		if got != want {
			t.Errorf("got %+v", got)
		}
		return err
	})
	get := func(data string) (any, error) {
		return respond(t, "PostProcessingListResponse", data).PostProcessing(t.Context())
	}
	eachBool(t, list, map[string]string{"postProcessingSupported": "Supported", "postProcessingActive": "Active",
		"canSendPostProcessingUpdateRequestRightNow": "CanChange", "restrictedEffectsAllowed": "RestrictedAllowed", "presetIsActive": ""}, want, get)
	want.Preset = ""
	if got, err := get(strings.Replace(list, `"presetIsActive":true`, `"presetIsActive":false`, 1)); err != nil || got != want {
		t.Errorf("使っているプリセットがない: %+v, %v", got, err)
	}
}

func TestR33_2_Presets(t *testing.T) {
	wantRequest(t, "PostProcessingListRequest", effectList(), listRequest(true, false), func(c *Client) error {
		got, err := c.PostProcessingPresets(t.Context())
		if !slices.Equal(got, []string{"My Cool Preset", "some_effects_preset_1"}) {
			t.Errorf("got %q", got)
		}
		return err
	})
	if got, err := respond(t, "PostProcessingListResponse", `{"postProcessingPresets":[]}`).PostProcessingPresets(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("空の一覧: %q, %v", got, err)
	}
}

func TestR33_3_R33_4_Effects(t *testing.T) {
	list := effectList(
		configJSON("Strength", "Float", "true", `"floatValue":0.25,"floatMin":-1.5,"floatMax":100,"floatDefault":0.5`),
		configJSON("Small", "Float", "false", `"floatValue":1e-7,"floatMax":1,"floatDefault":0.0`), // 指数の形では送らない
		configJSON("Count", "Int", "false", `"intValue":3,"intMin":-2,"intMax":9,"intDefault":1`),
		configJSON("On", "Bool", "false", `"boolValue":true,"boolDefault":false`),
		configJSON("Off", "Bool", "false", `"boolValue":false,"boolDefault":true`),
		configJSON("Text", "String", "false", `"stringValue":"a b","stringDefault":"d"`),
		configJSON("Filter", "color", "false", `"colorValue":"77CCAAFF","colorDefault":"FFFFFFFF","colorHasAlpha":true`), // 公式の例は小文字
		configJSON("Particle", "SceneItem", "false", `"sceneItemValue":"a.png","sceneItemDefault":"b.jpg"`),
		configJSON("New", "vector", "false", `"floatValue":1,"floatMin":2,"floatMax":3,"floatDefault":4,"colorHasAlpha":true`))
	want := []Effect{{ID: "ColorGrading", Explanation: "Color grading", Active: true, Restricted: true, Settings: []EffectSetting{
		{ID: "Strength", Explanation: "about Strength", Type: "Float", Activates: true, Value: "0.25", Default: "0.5", Min: -1.5, Max: 100},
		{ID: "Small", Explanation: "about Small", Type: "Float", Value: "0.0000001", Default: "0", Max: 1},
		{ID: "Count", Explanation: "about Count", Type: "Int", Value: "3", Default: "1", Min: -2, Max: 9},
		{ID: "On", Explanation: "about On", Type: "Bool", Value: "true", Default: "false"},
		{ID: "Off", Explanation: "about Off", Type: "Bool", Value: "false", Default: "true"},
		{ID: "Text", Explanation: "about Text", Type: "String", Value: "a b", Default: "d"},
		{ID: "Filter", Explanation: "about Filter", Type: "Color", Value: "77CCAAFF", Default: "FFFFFFFF", HasAlpha: true},
		{ID: "Particle", Explanation: "about Particle", Type: "SceneItem", Value: "a.png", Default: "b.jpg"},
		{ID: "New", Explanation: "about New", Type: "vector"},
	}}}
	filtered := listRequest(false, true)
	filtered["effectIDFilter"] = []any{"ASCII", "ColorGrading"}
	for _, tt := range []struct {
		ids  []string
		want object
	}{{nil, listRequest(false, true)}, {[]string{"ASCII", "ColorGrading"}, filtered}} {
		wantRequest(t, "PostProcessingListRequest", list, tt.want, func(c *Client) error {
			got, err := c.Effects(t.Context(), tt.ids...)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
			return err
		})
	}
	for _, off := range []string{"effectIsActive", "effectIsRestricted"} {
		got, err := respond(t, "PostProcessingListResponse", strings.Replace(list, `"`+off+`":true`, `"`+off+`":false`, 1)).Effects(t.Context())
		if err != nil || len(got) != 1 || got[0].Active != (off != "effectIsActive") || got[0].Restricted != (off != "effectIsRestricted") {
			t.Errorf("%s が偽: %+v, %v", off, got, err)
		}
	}
}

func TestR33_13_MissingFields(t *testing.T) {
	eachResponseField(t, "PostProcessingListResponse", effectList(), []string{"postProcessingActive", "canSendPostProcessingUpdateRequestRightNow"},
		func(c *Client) error { _, err := c.PostProcessing(t.Context()); return err })
	eachResponseField(t, "PostProcessingListResponse", effectList(), []string{"postProcessingPresets"},
		func(c *Client) error { _, err := c.PostProcessingPresets(t.Context()); return err })
	for kind, name := range map[string]string{"Float": "float", "Int": "int", "Bool": "bool", "String": "string", "Color": "color", "SceneItem": "sceneItem"} {
		const config = "postProcessingEffects.configEntries."
		eachResponseField(t, "PostProcessingListResponse", effectList(configJSON("a", kind, "true", "")), []string{"postProcessingEffects",
			"postProcessingEffects.enumID", "postProcessingEffects.effectIsActive", "postProcessingEffects.configEntries",
			config + "enumID", config + "type", config + name + "Value", config + name + "Default"},
			func(c *Client) error { _, err := c.Effects(t.Context()); return err })
	}
	for _, change := range effectChanges {
		eachResponseField(t, "PostProcessingUpdateResponse", postProcessingUpdated, []string{"postProcessingActive"},
			func(c *Client) error { _, err := change(t, c); return err })
	}
}

const postProcessingUpdated = `{"postProcessingActive":true,"presetIsActive":true,"activePreset":"p","activeEffectCount":2}`

var effectChanges = []func(*testing.T, *Client) (PostProcessingState, error){
	func(t *testing.T, c *Client) (PostProcessingState, error) {
		return c.SetPostProcessing(t.Context(), true)
	},
	func(t *testing.T, c *Client) (PostProcessingState, error) {
		return c.LoadPostProcessingPreset(t.Context(), "p", PresetOptions{})
	},
	func(t *testing.T, c *Client) (PostProcessingState, error) {
		return c.ChangeEffects(t.Context(), EffectChange{Values: map[string]string{"a": "1"}})
	},
}

func TestR33_5_R33_6_R33_7_R33_8_R33_9_R33_10_R33_11_Change(t *testing.T) {
	data := func(more object) object {
		o := object{"postProcessingOn": true, "setPostProcessingPreset": false, "setPostProcessingValues": false, "postProcessingFadeTime": 0.0,
			"setAllOtherValuesToDefault": false, "usingRestrictedEffects": false, "randomizeAll": false}
		for k, v := range more {
			o[k] = v
		}
		return o
	}
	value := func(id, v string) object { return object{"configID": id, "configValue": v} }
	set := func(on bool) func(*Client) (PostProcessingState, error) {
		return func(c *Client) (PostProcessingState, error) { return c.SetPostProcessing(t.Context(), on) }
	}
	preset := func(o PresetOptions) func(*Client) (PostProcessingState, error) {
		return func(c *Client) (PostProcessingState, error) {
			return c.LoadPostProcessingPreset(t.Context(), "my_preset", o)
		}
	}
	change := func(e EffectChange) func(*Client) (PostProcessingState, error) {
		return func(c *Client) (PostProcessingState, error) { return c.ChangeEffects(t.Context(), e) }
	}
	one, sent := map[string]string{"a": "1"}, []any{value("a", "1")}
	for _, tt := range []struct {
		call func(*Client) (PostProcessingState, error)
		want object
	}{
		{set(true), nil},
		{set(false), object{"postProcessingOn": false}},
		{preset(PresetOptions{}), object{"setPostProcessingPreset": true, "presetToSet": "my_preset"}},
		{preset(PresetOptions{Fade: 1300 * time.Millisecond, KeepOff: true}),
			object{"postProcessingOn": false, "setPostProcessingPreset": true, "presetToSet": "my_preset", "postProcessingFadeTime": 1.3}},
		{change(EffectChange{Fade: 1300 * time.Millisecond, ResetOthers: true, Values: map[string]string{ // 公式の例。IDの順に並ぶ
			"Backlight_Strength": "0.8", "Bloom_Strength": "1.0", "Bloom_StreakVertical": "false", "Bloom_StreakColorTint": "220308FF"}}),
			object{"setPostProcessingValues": true, "postProcessingFadeTime": 1.3, "setAllOtherValuesToDefault": true, "postProcessingValues": []any{
				value("Backlight_Strength", "0.8"), value("Bloom_StreakColorTint", "220308FF"), value("Bloom_StreakVertical", "false"), value("Bloom_Strength", "1.0")}}},
		{change(EffectChange{Values: one}), object{"setPostProcessingValues": true, "postProcessingValues": sent}},
		{change(EffectChange{Values: one, KeepOff: true}), object{"postProcessingOn": false, "setPostProcessingValues": true, "postProcessingValues": sent}},
		{change(EffectChange{Values: one, UseRestricted: true}), object{"usingRestrictedEffects": true, "setPostProcessingValues": true, "postProcessingValues": sent}},
		{change(EffectChange{ResetOthers: true}), object{"setAllOtherValuesToDefault": true, "setPostProcessingValues": true, "postProcessingValues": []any{}}},
	} {
		for response, want := range map[string]PostProcessingState{postProcessingUpdated: {Active: true, Preset: "p", ActiveEffects: 2},
			`{"postProcessingActive":false,"presetIsActive":false,"activePreset":"old","activeEffectCount":0}`: {}} {
			wantRequest(t, "PostProcessingUpdateRequest", response, data(tt.want), func(c *Client) error {
				got, err := tt.call(c)
				if got != want {
					t.Errorf("got %+v, want %+v", got, want)
				}
				return err
			})
		}
	}
}

func TestR33_12_InvalidChange(t *testing.T) {
	notSent(t, func(c *Client) error {
		_, err := c.LoadPostProcessingPreset(t.Context(), "", PresetOptions{})
		return err
	})
	for _, e := range []EffectChange{{}, {Values: map[string]string{}, UseRestricted: true, Fade: time.Second}, {Values: map[string]string{"a": "1", "": "2"}},
		{Values: map[string]string{"": "2"}, ResetOthers: true}} {
		notSent(t, func(c *Client) error { _, err := c.ChangeEffects(t.Context(), e); return err })
	}
}

// 変えた画面効果を、つなぎ直しても閉じても、送り直しも戻しもしない。
func TestR33_14_NoRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		w.set(func() { w.reply = replyWith("PostProcessingUpdate", postProcessingUpdated) })
		for _, change := range effectChanges {
			if _, err := change(t, c); err != nil {
				t.Fatal(err)
			}
		}
		w.cut()
		time.Sleep(time.Minute)
		if err := errors.Join(c.Err(), c.Close()); err != nil {
			t.Error(err)
		}
		const update = "PostProcessingUpdate"
		if got := w.arrivals(1); !slices.Equal(got, []string{"Authentication", update, update, update}) {
			t.Errorf("届いた要求 = %v", got)
		}
		if got := w.arrivals(2); !slices.Equal(got, []string{"Authentication"}) {
			t.Errorf("つなぎ直した後に届いた要求 = %v", got)
		}
	})
}

// replyWith は、kind の要求にだけ data で答える。
func replyWith(kind, data string) func(int, *websocket.Conn, message) bool {
	return func(_ int, c *websocket.Conn, m message) bool {
		if m["messageType"] != kind+"Request" {
			return false
		}
		reply(c, m.id(), kind+"Response", data)
		return true
	}
}

// VTube Studio が断ったら、送り直さずに失敗を返す。
func TestR32_1_R32_4_R33_1_R33_2_R33_3_R33_5_R33_6_R33_7_Refused(t *testing.T) {
	var sent atomic.Int32
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			sent.Add(1)
			reply(c, m.id(), "APIError", `{"errorID":702,"message":"m"}`)
		}
	}))
	ctx := t.Context()
	for name, call := range map[string]func() error{
		"Physics":                  func() error { _, err := c.Physics(ctx); return err },
		"OverridePhysics":          func() error { return c.OverridePhysics(ctx, PhysicsOverride{Wind: new(1)}, time.Second) },
		"PostProcessing":           func() error { _, err := c.PostProcessing(ctx); return err },
		"PostProcessingPresets":    func() error { _, err := c.PostProcessingPresets(ctx); return err },
		"Effects":                  func() error { _, err := c.Effects(ctx); return err },
		"SetPostProcessing":        func() error { _, err := c.SetPostProcessing(ctx, true); return err },
		"LoadPostProcessingPreset": func() error { _, err := c.LoadPostProcessingPreset(ctx, "p", PresetOptions{}); return err },
		"ChangeEffects":            func() error { _, err := c.ChangeEffects(ctx, EffectChange{ResetOthers: true}); return err },
	} {
		sent.Store(0)
		if err := call(); !errors.Is(err, ErrPhysicsInUse) || sent.Load() != 1 {
			t.Errorf("%s: %v、送った数 = %d", name, err, sent.Load())
		}
	}
}

func TestR33_3_EffectOrder(t *testing.T) {
	const list = `{"postProcessingEffects":[{"enumID":"B","effectIsActive":true,"configEntries":[]},{"enumID":"A","effectIsActive":false,"configEntries":[]}]}`
	got, err := respond(t, "PostProcessingListResponse", list).Effects(t.Context())
	if err != nil || len(got) != 2 || got[0].ID != "B" || got[1].ID != "A" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestR33_4_KindCase(t *testing.T) {
	for kind, values := range map[string]string{
		"Float": `"floatValue":0.5,"floatMax":1`, "Int": `"intValue":2,"intMax":3`, "Bool": `"boolValue":true`,
		"String": `"stringValue":"s"`, "Color": `"colorValue":"77CCAAFF"`, "SceneItem": `"sceneItemValue":"a.png"`,
	} {
		for _, k := range []string{kind, strings.ToLower(kind), strings.ToUpper(kind)} {
			got, err := respond(t, "PostProcessingListResponse", effectList(configJSON("a", k, "true", values))).Effects(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			_, value, _ := strings.Cut(strings.Split(values, ",")[0], ":")
			if s := got[0].Settings[0]; s.Type != kind || s.Value != strings.Trim(value, `"`) {
				t.Errorf("%s: %+v", k, s)
			}
		}
	}
}
