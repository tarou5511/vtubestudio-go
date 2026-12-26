package vtstest

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const (
	physicsType     = "GetCurrentModelPhysicsRequest"
	setPhysicsType  = "SetCurrentModelPhysicsRequest"
	effectsType     = "PostProcessingListRequest"
	setEffectsType  = "PostProcessingUpdateRequest"
	ndiType         = "NDIConfigRequest"
	fillEffects     = `"fillPostProcessingEffectsArray":true`
	effectsOn       = `"postProcessingOn":true,"postProcessingFadeTime":0`
	setValues       = effectsOn + `,"setPostProcessingValues":true,"postProcessingValues":`
	setPreset       = effectsOn + `,"setPostProcessingPreset":true,"presetToSet":`
	ndiData         = `{"setNewConfig":%v,"ndiActive":%v,"useNDI5":%v,"useCustomResolution":%v,"customWidthNDI":%d,"customHeightNDI":%d}`
	effectsResponse = `{"postProcessingActive":%v,"presetIsActive":%v,"activePreset":%q,"activeEffectCount":%d}`
)

// studio は、物理演算、画面効果、NDIを決めたサーバーに、認証済みの接続を作る。
func studio(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s, c := stage(t)
	m := akari()
	m.Physics = &Physics{Enabled: true, Strength: 50, Wind: 17, Groups: []PhysicsGroup{
		{ID: "PhysicsSetting1", Name: "Hair", Strength: 1.5, Wind: 0.3}, {ID: "PhysicsSetting2", Strength: 1, Wind: 2}}}
	s.SetModels(m, Model{ID: "m2", Name: "Hijiki"})
	s.SetEffects(
		Effect{ID: "Bloom", Settings: []EffectSetting{
			{ID: "Bloom_Strength", Type: "Float", Activates: true, Value: "0", Default: "0", Max: 1},
			{ID: "Bloom_StreakVertical", Type: "Bool", Value: "true", Default: "true"},
			{ID: "Bloom_StreakColorTint", Type: "Color", Value: "FFFFFFFF", Default: "FFFFFFFF"}}},
		Effect{ID: "ModelGlitch", Restricted: true, Settings: []EffectSetting{
			{ID: "ModelGlitch_Strength", Type: "Float", Activates: true, Value: "0", Default: "0", Max: 1},
			{ID: "ModelGlitch_Count", Type: "Int", Value: "3", Default: "2", Min: 1, Max: 9},
			{ID: "ModelGlitch_Text", Type: "String", Value: "a", Default: "b"},
			{ID: "ModelGlitch_Item", Type: "SceneItem", Value: "a.png", Default: "b.png"}}})
	s.SetPresets("p1", "p2")
	return s, c
}

func TestR7_35_Physics(t *testing.T) {
	s, c := studio(t)
	const groups = `[{"groupID":"PhysicsSetting1","groupName":"Hair","strengthMultiplier":1.5,"windMultiplier":0.3},
		{"groupID":"PhysicsSetting2","groupName":"","strengthMultiplier":1,"windMultiplier":2}]`
	want := func(loaded bool, name, id string, has, on bool, strength, wind int, groups string) {
		t.Helper()
		wantData(t, ask(t, c, physicsType, ""), "GetCurrentModelPhysicsResponse", fmt.Sprintf(`{"modelLoaded":%v,"modelName":%q,"modelID":%q,
			"modelHasPhysics":%v,"physicsSwitchedOn":%v,"usingLegacyPhysics":false,"physicsFPSSetting":-1,"baseStrength":%d,"baseWind":%d,
			"apiPhysicsOverrideActive":false,"apiPhysicsOverridePluginName":"","physicsGroups":%s}`, loaded, name, id, has, on, strength, wind, groups))
	}
	want(true, "Akari", "m1", true, true, 50, 17, groups)
	if a := ask(t, c, currentType, ""); a.Data["hasPhysicsFile"] != true {
		t.Errorf("今のモデル: %v", a.Data)
	}
	ask(t, c, setPhysicsType, `"windOverrides":[{"id":"","value":80,"setBaseValue":true,"overrideSeconds":5}]`)
	want(true, "Akari", "m1", true, true, 50, 17, groups) // 上書きは反映しない

	m := akari()
	m.Physics = &Physics{Strength: 50, Wind: 17, Groups: []PhysicsGroup{{ID: "a"}}}
	s.SetModels(m)
	m.Physics.Groups[0].ID, m.Physics.Wind = "x", 99                                                                            // 渡した後に変えても影響しない
	want(true, "Akari", "m1", true, false, 0, 17, `[{"groupID":"a","groupName":"","strengthMultiplier":0,"windMultiplier":0}]`) // 実機は、無効なら強さを0と答える
	ask(t, c, loadType, `"modelID":""`)
	want(false, "", "", false, false, 0, 0, `[]`)
	s.SetModels(akari())
	want(true, "Akari", "m1", false, false, 0, 0, `[]`)
	if a := ask(t, c, currentType, ""); a.Data["hasPhysicsFile"] != false {
		t.Errorf("今のモデル: %v", a.Data)
	}
}

func TestR7_38_Override(t *testing.T) {
	s, c := studio(t)
	set := func(strength, wind string) answer {
		return ask(t, c, setPhysicsType, `"strengthOverrides":[`+strength+`],"windOverrides":[`+wind+`]`)
	}
	const group, base = `{"id":"PhysicsSetting1","value":0,"setBaseValue":false,"overrideSeconds":2}`, `{"id":"","value":0,"setBaseValue":true,"overrideSeconds":2}`
	for _, a := range []answer{set(group, ""), set("", group), set(base, base), set(group+","+strings.Replace(group, "1", "2", 1), group),
		ask(t, c, setPhysicsType, `"windOverrides":[`+base+`]`)} {
		wantData(t, a, "SetCurrentModelPhysicsResponse", `{}`)
	}
	wantError(t, set("", ""), 703)
	wantError(t, ask(t, c, setPhysicsType, ""), 703)
	wantError(t, set(base, strings.Replace(group, "PhysicsSetting1", "none", 1)), 704)
	wantError(t, set(strings.Replace(base, "true", "false", 1), ""), 704)
	wantError(t, set(strings.Replace(group, `"value":0,`, "", 1), ""), 705)
	wantError(t, set(group+","+group, ""), 706)
	wantError(t, set("", group+","+group), 706)
	s.SetModels(akari())
	wantError(t, set(base, ""), 701)
	s.SetModels()
	wantError(t, set(base, ""), 700)
}

func config(id, kind, activates, more string) string {
	fields := object{"floatValue": 0, "floatMin": 0, "floatMax": 0, "floatDefault": 0, "intValue": 0, "intMin": 0, "intMax": 0, "intDefault": 0,
		"colorValue": `""`, "colorDefault": `""`, "colorHasAlpha": false, "boolValue": false, "boolDefault": false, "stringValue": `""`, "stringDefault": `""`,
		"sceneItemValue": `""`, "sceneItemDefault": `""`}
	for _, f := range strings.Split(more, ",") {
		k, v, _ := strings.Cut(f, "=")
		fields[k] = v
	}
	b := fmt.Sprintf(`{"internalID":%q,"enumID":%q,"explanation":"","type":%q,"activationConfig":%s`, strings.ToLower(id), id, kind, activates)
	for k, v := range fields {
		b += fmt.Sprintf(`,%q:%v`, k, v)
	}
	return b + "}"
}

func TestR7_35_Effects(t *testing.T) {
	s, c := studio(t)
	bloom := `{"internalID":"bloom","enumID":"Bloom","explanation":"","effectIsActive":false,"effectIsRestricted":false,"configEntries":[` +
		config("Bloom_Strength", "Float", "true", "floatMax=1") + "," + config("Bloom_StreakVertical", "Bool", "false", "boolValue=true,boolDefault=true") + "," +
		config("Bloom_StreakColorTint", "Color", "false", `colorValue="FFFFFFFF",colorDefault="FFFFFFFF",colorHasAlpha=true`) + `]}`
	glitch := `{"internalID":"modelglitch","enumID":"ModelGlitch","explanation":"","effectIsActive":false,"effectIsRestricted":true,"configEntries":[` +
		config("ModelGlitch_Strength", "Float", "true", "floatMax=1") + "," + config("ModelGlitch_Count", "Int", "false", "intValue=3,intDefault=2,intMin=1,intMax=9") + "," +
		config("ModelGlitch_Text", "String", "false", `stringValue="a",stringDefault="b"`) + "," +
		config("ModelGlitch_Item", "SceneItem", "false", `sceneItemValue="a.png",sceneItemDefault="b.png"`) + `]}`
	for _, tt := range []struct {
		data, effects, presets     string
		presetCount, after, config int
	}{
		{"", "", "", 0, 0, 0},
		{fillEffects, bloom + "," + glitch, "", 0, 2, 7},
		{`"fillPostProcessingPresetsArray":true`, "", `"p1","p2"`, 2, 0, 0},
		{fillEffects + `,"effectIDFilter":["MODEL_glitch","none"]`, glitch, "", 0, 1, 4},
		{fillEffects + `,"effectIDFilter":["none"]`, "", "", 0, 0, 0},
	} {
		wantData(t, ask(t, c, effectsType, tt.data), "PostProcessingListResponse", fmt.Sprintf(`{"postProcessingSupported":true,"postProcessingActive":false,
			"canSendPostProcessingUpdateRequestRightNow":true,"restrictedEffectsAllowed":true,"presetIsActive":false,"activePreset":"","presetCount":%d,
			"activeEffectCount":0,"effectCountBeforeFilter":2,"configCountBeforeFilter":7,"effectCountAfterFilter":%d,"configCountAfterFilter":%d,
			"postProcessingEffects":[%s],"postProcessingPresets":[%s]}`, tt.presetCount, tt.after, tt.config, tt.effects, tt.presets))
	}
	filter := func(n int) answer {
		return ask(t, c, effectsType, `"effectIDFilter":["a"`+strings.Repeat(`,"a"`, n-1)+`]`)
	}
	if a := filter(512); a.MessageType == "APIError" {
		t.Errorf("512個: %v", a)
	}
	wantError(t, filter(513), 1150)

	// 渡した後の変更は影響しない。
	names, list := []string{"a"}, []Effect{{ID: "E", Settings: []EffectSetting{{ID: "S", Type: "Float", Value: "1"}}}}
	s.SetPresets(names...)
	s.SetEffects(list...)
	names[0], list[0].ID, list[0].Settings[0].ID = "x", "x", "x"
	a := ask(t, c, effectsType, fillEffects+`,"fillPostProcessingPresetsArray":true`)
	effect := a.Data["postProcessingEffects"].([]any)[0].(object)
	if effect["enumID"] != "E" || effect["configEntries"].([]any)[0].(object)["enumID"] != "S" || !reflect.DeepEqual(a.Data["postProcessingPresets"], []any{"a"}) {
		t.Errorf("got %v", a.Data)
	}
	ask(t, c, setEffectsType, setValues+`[{"configID":"S","configValue":"0"}]`)
	if list[0].Settings[0].Value != "1" {
		t.Error("要求が、渡した値を変えた")
	}

	// 種類は大文字と小文字を区別しない。範囲を書かなければ、送った値のままにする。
	s.SetEffects(Effect{ID: "E", Settings: []EffectSetting{{ID: "C", Type: "color", Value: "11223344"}, {ID: "F", Type: "float"}, {ID: "I", Type: "Int"}}})
	ask(t, c, setEffectsType, setValues+`[{"configID":"F","configValue":"0.8"},{"configID":"I","configValue":"-7"}]`)
	entries := ask(t, c, effectsType, fillEffects).Data["postProcessingEffects"].([]any)[0].(object)["configEntries"].([]any)
	if c, f, i := entries[0].(object), entries[1].(object), entries[2].(object); c["type"] != "color" || c["colorValue"] != "11223344" ||
		f["floatValue"] != 0.8 || i["intValue"] != -7.0 {
		t.Errorf("got %v", entries)
	}
}

func TestR7_36_R7_38_ChangeEffects(t *testing.T) {
	_, c := studio(t)
	values := func() (list string) {
		for _, e := range ask(t, c, effectsType, fillEffects).Data["postProcessingEffects"].([]any) {
			for _, s := range e.(object)["configEntries"].([]any) {
				s, kind := s.(object), ""
				kind = s["type"].(string)
				list += fmt.Sprint(s[strings.ToLower(kind[:1])+kind[1:]+"Value"], " ")
			}
		}
		return strings.TrimSpace(list)
	}
	change := func(data string, on bool, preset string, active int, want string) {
		t.Helper()
		wantData(t, ask(t, c, setEffectsType, data), "PostProcessingUpdateResponse", fmt.Sprintf(effectsResponse, on, preset != "", preset, active))
		a := ask(t, c, effectsType, "").Data
		if a["postProcessingActive"] != on || a["activePreset"] != preset || a["presetIsActive"] != (preset != "") || a["activeEffectCount"] != float64(active) {
			t.Errorf("状態 = %v", a)
		}
		if got := values(); got != want {
			t.Errorf("設定の値 = %s, want %s", got, want)
		}
	}
	one := func(id, value string) string { return fmt.Sprintf(`{"configID":%q,"configValue":%q}`, id, value) }
	const restricted = `"usingRestrictedEffects":true,`
	change(effectsOn, true, "", 0, "0 true FFFFFFFF 0 3 a a.png")
	change(setValues+"["+one("bloom-strength", "0.8")+","+one("Bloom_StreakVertical", "FALSE")+","+one("Bloom_StreakColorTint", "220308FF")+"]",
		true, "", 1, "0.8 false 220308FF 0 3 a a.png")
	change(setPreset+`"p2"`, true, "p2", 1, "0.8 false 220308FF 0 3 a a.png")
	change(effectsOn, true, "p2", 1, "0.8 false 220308FF 0 3 a a.png")
	change(restricted+setValues+"["+one("ModelGlitch_Strength", "7")+","+one("ModelGlitch_Count", "-5")+","+one("ModelGlitch_Text", "t")+","+
		one("ModelGlitch_Item", "i.png")+"]", true, "", 2, "0.8 false 220308FF 1 1 t i.png") // 範囲の外は、端の値になる
	change(setPreset+`"p1"`, true, "p1", 2, "0.8 false 220308FF 1 1 t i.png")
	change(`"postProcessingOn":false,"postProcessingFadeTime":2`, false, "", 2, "0.8 false 220308FF 1 1 t i.png") // 効果の数は、無効でも変わらない
	change(`"setAllOtherValuesToDefault":true,`+setValues+"["+one("Bloom_Strength", "-1")+"]", true, "", 0, "0 true FFFFFFFF 0 2 b b.png")
	change(restricted+setValues+"["+one("ModelGlitch_Count", "9")+"]", true, "", 0, "0 true FFFFFFFF 0 9 b b.png")
	change(`"setAllOtherValuesToDefault":true,`+setValues+"[]", true, "", 0, "0 true FFFFFFFF 0 2 b b.png")

	good := one("Bloom_Strength", "1")
	for data, id := range map[string]float64{
		`"postProcessingOn":true,"postProcessingFadeTime":2.1`: 1201, `"postProcessingOn":true,"postProcessingFadeTime":-0.1`: 1201,
		setValues + "[" + good + `],"setPostProcessingPreset":true,"presetToSet":"p1"`: 1202,
		setPreset + `"none"`: 1203, setPreset + `""`: 1203,
		setValues + "[" + good + "," + one("none", "1") + "]":                                1204,
		setValues + "[" + good + "," + one("Bloom_StreakVertical", "1") + "]":                1204,
		restricted + setValues + "[" + good + "," + one("ModelGlitch_Count", "1.5") + "]":    1204,
		restricted + setValues + "[" + good + "," + one("ModelGlitch_Strength", "NaN") + "]": 1204,
		setValues + "[" + one("Bloom_Strength", "") + "]":                                    1204,
		setValues + "[" + good + "," + one("BLOOM-Strength", "1") + "]":                      1205,
		setValues + "[" + good + "," + one("ModelGlitch_Strength", "1") + "]":                1206,
	} {
		wantError(t, ask(t, c, setEffectsType, data), id)
	}
	if got := values(); got != "0 true FFFFFFFF 0 2 b b.png" {
		t.Errorf("失敗したのに変わった: %s", got)
	}
}

func TestR7_35_R7_36_NDI(t *testing.T) {
	s, c := studio(t)
	want := func(data string, args ...any) {
		t.Helper()
		wantData(t, ask(t, c, ndiType, data), "NDIConfigResponse", fmt.Sprintf(ndiData, args...))
	}
	set := func(on bool, width, height int) string {
		return strings.Trim(fmt.Sprintf(ndiData, true, on, true, on, width, height), "{}")
	}
	want(`"setNewConfig":false,"ndiActive":true`, false, false, false, false, 1024, 576)
	want(set(true, 256, 8192), true, true, true, true, 256, 8192)
	want("", false, true, true, true, 256, 8192)
	want(set(false, -1, -1), true, false, true, false, -1, -1) // 実機は、変えなかった解像度を -1 と答える
	want("", false, false, true, false, 256, 8192)
	for _, size := range [][2]int{{240, 512}, {8208, 512}, {1000, 512}, {1024, 248}, {1024, 8200}, {1024, 516}, {-1, 512}, {1024, -1}, {0, 0}} {
		wantError(t, ask(t, c, ndiType, set(true, size[0], size[1])), 551)
	}
	want("", false, false, true, false, 256, 8192)
	s.SetNDI(NDI{Active: true, Width: 512, Height: 256})
	want("", false, true, false, false, 512, 256)
}

func TestR7_37_SettingRequests(t *testing.T) {
	s, c := studio(t)
	sent := []struct{ typ, data string }{
		{setPhysicsType, `"later":1,"windOverrides":[{"id":"","value":80,"setBaseValue":true,"overrideSeconds":5}]`},
		{setEffectsType, effectsOn},
		{ndiType, `"setNewConfig":true,"ndiActive":true,"customWidthNDI":-1,"customHeightNDI":-1`},
	}
	for _, r := range sent {
		if a := ask(t, c, r.typ, r.data); a.MessageType == "APIError" {
			t.Errorf("%s: %+v", r.typ, a)
		}
		// 調べるだけの要求と、失敗した要求は残らない。
		for _, typ := range []string{physicsType, effectsType, ndiType} {
			ask(t, c, typ, "")
		}
		wantError(t, ask(t, c, setPhysicsType, ""), 703)
		wantError(t, ask(t, c, setEffectsType, setPreset+`"none"`), 1203)
		wantError(t, ask(t, c, ndiType, `"setNewConfig":true`), 551)
	}
	for range 2 {
		got := s.SettingRequests()
		if len(got) != len(sent) {
			t.Fatalf("got %d件: %v", len(got), got)
		}
		for i, r := range got {
			if r.MessageType != sent[i].typ || string(r.Data) != "{"+sent[i].data+"}" {
				t.Errorf("got %s %s\nwant %v", r.MessageType, r.Data, sent[i])
			}
			clear(r.Data) // 変えても、記録は変わらない
		}
	}
	if got := s.ItemRequests(); len(got) != 0 {
		t.Errorf("アイテムの記録に入った: %v", got)
	}
}

func TestR7_39_NotAuthenticated(t *testing.T) {
	s, _ := studio(t)
	c := dial(t, s)
	for typ, data := range map[string]string{physicsType: "", setPhysicsType: `"windOverrides":[{"id":"","value":80,"setBaseValue":true,"overrideSeconds":5}]`,
		effectsType: "", setEffectsType: effectsOn, ndiType: `"setNewConfig":true,"customWidthNDI":-1,"customHeightNDI":-1`} {
		wantError(t, ask(t, c, typ, data), 8)
	}
	if got := s.SettingRequests(); len(got) != 0 {
		t.Errorf("認証していないのに残った: %v", got)
	}
}

func TestQ2_ConcurrentSettings(t *testing.T) {
	s, _ := studio(t)
	var wg sync.WaitGroup
	for i := range 4 {
		c := login(t, s, fmt.Sprint(i))
		wg.Go(func() {
			for range 20 {
				ask(t, c, setEffectsType, setPreset+`"p1"`)
				ask(t, c, setEffectsType, effectsOn)
				ask(t, c, effectsType, fillEffects+`,"fillPostProcessingPresetsArray":true`)
				ask(t, c, ndiType, `"setNewConfig":true,"customWidthNDI":-1,"customHeightNDI":-1`)
				ask(t, c, physicsType, "")
			}
		})
		wg.Go(func() {
			for range 500 {
				s.SetEffects(Effect{ID: "a", Settings: []EffectSetting{{ID: "a", Type: "Float", Value: "1"}}})
				s.SetPresets("p1")
				s.SetNDI(NDI{Active: true})
				s.SettingRequests()
			}
		})
	}
	wg.Wait()
	if got := len(s.SettingRequests()); got != 4*20*3 {
		t.Errorf("記録 = %d件", got)
	}
}

func TestR7_36_ChangeWhileOff(t *testing.T) {
	_, c := studio(t)
	const off = `"postProcessingOn":false,"postProcessingFadeTime":0,"usingRestrictedEffects":true,`
	for sent, want := range map[string]float64{"5": 5, "9": 9, "10": 9, "1": 1, "0": 1} {
		ask(t, c, setEffectsType, off+`"setPostProcessingValues":true,"postProcessingValues":[{"configID":"ModelGlitch_Count","configValue":"`+sent+`"}]`)
		a := ask(t, c, effectsType, fillEffects+`,"effectIDFilter":["ModelGlitch"]`)
		if got := a.Data["postProcessingEffects"].([]any)[0].(object)["configEntries"].([]any)[1].(object)["intValue"]; got != want {
			t.Errorf("%s を送った後の値 = %v", sent, got)
		}
	}
	wantData(t, ask(t, c, setEffectsType, off+`"setPostProcessingPreset":true,"presetToSet":"p1"`), "PostProcessingUpdateResponse",
		fmt.Sprintf(effectsResponse, false, false, "", 0))
}

func TestR7_36_R7_38_OverrideDetails(t *testing.T) {
	_, c := studio(t)
	before := ask(t, c, physicsType, "").Data
	const all = `[{"id":"","value":80,"setBaseValue":true,"overrideSeconds":5},{"id":"PhysicsSetting1","value":0.7,"overrideSeconds":5}]`
	if a := ask(t, c, setPhysicsType, `"strengthOverrides":`+all+`,"windOverrides":`+all); a.MessageType == "APIError" {
		t.Error(a)
	}
	if after := ask(t, c, physicsType, "").Data; !reflect.DeepEqual(after, before) {
		t.Errorf("上書きが反映された\n前 %v\n後 %v", before, after)
	}
	wantError(t, ask(t, c, setPhysicsType, `"windOverrides":[{"id":"","setBaseValue":true,"overrideSeconds":5}]`), 705)
}

func TestR7_38_Ranges(t *testing.T) {
	s, c := studio(t)
	if a := ask(t, c, ndiType, `"setNewConfig":true,"customWidthNDI":1024,"customHeightNDI":520`); a.MessageType == "APIError" { // 8の倍数で、16の倍数ではない
		t.Error(a)
	}
	s.SetEffects(Effect{ID: "E", Settings: []EffectSetting{{ID: "F", Type: "Float", Min: -10}}})
	ask(t, c, setEffectsType, setValues+`[{"configID":"F","configValue":"5"}]`)
	a := ask(t, c, effectsType, fillEffects)
	if got := a.Data["postProcessingEffects"].([]any)[0].(object)["configEntries"].([]any)[0].(object)["floatValue"]; got != 0.0 {
		t.Errorf("上限の0に収めた値 = %v", got)
	}
}
