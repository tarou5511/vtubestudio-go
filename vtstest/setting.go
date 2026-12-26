package vtstest

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Physics は、モデルの物理演算の設定。
type Physics struct {
	Enabled  bool // 利用者が有効にしているか。偽の間、強さは0と答える
	Strength int
	Wind     int
	Groups   []PhysicsGroup
}

// PhysicsGroup は、物理演算の組。
type PhysicsGroup struct {
	ID       string
	Name     string
	Strength float64 // 倍率
	Wind     float64 // 倍率
}

// Effect は、画面効果。Activates が真の設定のどれかが0より大きいと、働いていることになる。
type Effect struct {
	ID         string
	Restricted bool // 制限付きか
	Settings   []EffectSetting
}

// EffectSetting は、画面効果の設定。
type EffectSetting struct {
	ID        string
	Type      string // Float、Int、Bool、String、Color、SceneItem。大文字と小文字は区別しない
	Activates bool
	Value     string // 小数も整数も、文字で書く
	Default   string
	Min, Max  float64 // Float と Int の範囲。どちらも0なら、範囲を決めない
}

// NDI は、NDIの設定。
type NDI struct {
	Active           bool
	NDI5             bool
	CustomResolution bool
	Width, Height    int
}

// SetEffects は、画面効果を入れ替える。初めは効果がない。
func (s *Server) SetEffects(effects ...Effect) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.effects = slices.Clone(effects)
	for i, e := range s.effects {
		s.effects[i].Settings = slices.Clone(e.Settings)
	}
}

// SetPresets は、画面効果のプリセットを入れ替える。初めはプリセットがない。
func (s *Server) SetPresets(names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.presets = slices.Clone(names)
}

// SetNDI は、NDIの設定を変える。初めは、無効で、解像度は1024×576。
func (s *Server) SetNDI(n NDI) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ndi = n
}

// SettingRequests は、これまでに受け付けた、物理演算を上書きする要求と、画面効果かNDIの設定を
// 変える要求を、受け取った順にすべて返す。失敗した要求と、Respond で答えた要求は含まない。
func (s *Server) SettingRequests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRequests(s.settingRequests)
}

// changeSettings は、設定を変える要求を行い、成功したら記録する。
func (s *Server) changeSettings(messageType string, data json.RawMessage) (o object, errorID int, message string) {
	changing := true
	switch messageType {
	case "SetCurrentModelPhysicsRequest":
		o, errorID, message = s.overridePhysics(data)
	case "PostProcessingUpdateRequest":
		o, errorID, message = s.updateEffects(data)
	case "NDIConfigRequest":
		o, changing, errorID, message = s.configureNDI(data)
	}
	if errorID == 0 && changing {
		s.settingRequests = append(s.settingRequests, Request{messageType, data})
	}
	return o, errorID, message
}

func (s *Server) physics() (object, int, string) {
	var m Model
	if i := s.current(); i >= 0 {
		m = s.models[i]
	}
	var p Physics
	if m.Physics != nil {
		p = *m.Physics
	}
	if !p.Enabled {
		p.Strength = 0 // 実機の値
	}
	groups := []object{}
	for _, g := range p.Groups {
		groups = append(groups, object{"groupID": g.ID, "groupName": g.Name, "strengthMultiplier": g.Strength, "windMultiplier": g.Wind})
	}
	return object{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID, "modelHasPhysics": m.Physics != nil,
		"physicsSwitchedOn": p.Enabled, "usingLegacyPhysics": false, "physicsFPSSetting": -1, "baseStrength": p.Strength, "baseWind": p.Wind,
		"apiPhysicsOverrideActive": false, "apiPhysicsOverridePluginName": "", "physicsGroups": groups}, 0, ""
}

func (s *Server) overridePhysics(data json.RawMessage) (object, int, string) {
	type override struct {
		ID    string   `json:"id"`
		Value *float64 `json:"value"`
		Base  bool     `json:"setBaseValue"`
	}
	var d struct {
		Strength []override `json:"strengthOverrides"`
		Wind     []override `json:"windOverrides"`
	}
	json.Unmarshal(data, &d)
	i := s.current()
	switch {
	case i < 0:
		return nil, 700, "No model is loaded."
	case s.models[i].Physics == nil:
		return nil, 701, "The model has no physics."
	case len(d.Strength)+len(d.Wind) == 0:
		return nil, 703, "Provide at least one physics override."
	}
	for _, list := range [][]override{d.Strength, d.Wind} {
		seen := map[string]bool{}
		for _, o := range list {
			switch {
			case o.Value == nil:
				return nil, 705, "No override value provided."
			case o.Base:
				continue
			case !slices.ContainsFunc(s.models[i].Physics.Groups, func(g PhysicsGroup) bool { return g.ID == o.ID }):
				return nil, 704, "Physics group not found: " + o.ID
			case seen[o.ID]:
				return nil, 706, "Duplicate physics group: " + o.ID
			}
			seen[o.ID] = true
		}
	}
	return object{}, 0, ""
}

const maxEffectFilter = 512

// effectID は、IDを比べる形にする。公式では、大文字と小文字、_ と - を区別しない。
func effectID(id string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(id))
}

// active は、効果が働いているかを返す。
func (e Effect) active() bool {
	return slices.ContainsFunc(e.Settings, func(s EffectSetting) bool {
		v, err := strconv.ParseFloat(s.Value, 64)
		return s.Activates && err == nil && v > 0
	})
}

func (s *Server) effectState() object {
	n := 0
	for _, e := range s.effects {
		if e.active() {
			n++
		}
	}
	return object{"postProcessingActive": s.effectsOn, "presetIsActive": s.preset != "", "activePreset": s.preset, "activeEffectCount": n}
}

func (s *Server) listEffects(data json.RawMessage) (object, int, string) {
	var d struct {
		Presets bool     `json:"fillPostProcessingPresetsArray"`
		Effects bool     `json:"fillPostProcessingEffectsArray"`
		IDs     []string `json:"effectIDFilter"`
	}
	json.Unmarshal(data, &d)
	if len(d.IDs) > maxEffectFilter {
		return nil, 1150, "Too many effect IDs."
	}
	for i := range d.IDs {
		d.IDs[i] = effectID(d.IDs[i])
	}
	effects, presets := []object{}, []string{}
	before, after := 0, 0
	for _, e := range s.effects {
		before += len(e.Settings)
		if !d.Effects || len(d.IDs) > 0 && !slices.Contains(d.IDs, effectID(e.ID)) {
			continue
		}
		after += len(e.Settings)
		entries := []object{}
		for _, c := range e.Settings {
			entries = append(entries, c.entry())
		}
		effects = append(effects, object{"internalID": strings.ToLower(e.ID), "enumID": e.ID, "explanation": "",
			"effectIsActive": e.active(), "effectIsRestricted": e.Restricted, "configEntries": entries})
	}
	if d.Presets {
		presets = append(presets, s.presets...)
	}
	o := s.effectState()
	maps.Copy(o, object{"postProcessingSupported": true, "canSendPostProcessingUpdateRequestRightNow": true, "restrictedEffectsAllowed": true,
		"presetCount": len(presets), "effectCountBeforeFilter": len(s.effects), "configCountBeforeFilter": before,
		"effectCountAfterFilter": len(effects), "configCountAfterFilter": after,
		"postProcessingEffects": effects, "postProcessingPresets": presets})
	return o, 0, ""
}

// entry は、一覧の応答での設定。種類に合わない項目は、0か空にする。
func (e EffectSetting) entry() object {
	o := object{"internalID": strings.ToLower(e.ID), "enumID": e.ID, "explanation": "", "type": e.Type, "activationConfig": e.Activates,
		"floatValue": 0, "floatMin": 0, "floatMax": 0, "floatDefault": 0, "intValue": 0, "intMin": 0, "intMax": 0, "intDefault": 0,
		"colorValue": "", "colorDefault": "", "colorHasAlpha": false, "boolValue": false, "boolDefault": false,
		"stringValue": "", "stringDefault": "", "sceneItemValue": "", "sceneItemDefault": ""}
	number := func(v string) float64 { f, _ := strconv.ParseFloat(v, 64); return f }
	switch strings.ToLower(e.Type) {
	case "float":
		maps.Copy(o, object{"floatValue": number(e.Value), "floatDefault": number(e.Default), "floatMin": e.Min, "floatMax": e.Max})
	case "int":
		maps.Copy(o, object{"intValue": number(e.Value), "intDefault": number(e.Default), "intMin": e.Min, "intMax": e.Max})
	case "bool":
		maps.Copy(o, object{"boolValue": strings.EqualFold(e.Value, "true"), "boolDefault": strings.EqualFold(e.Default, "true")})
	case "string":
		maps.Copy(o, object{"stringValue": e.Value, "stringDefault": e.Default})
	case "color":
		maps.Copy(o, object{"colorValue": e.Value, "colorDefault": e.Default, "colorHasAlpha": true})
	case "sceneitem":
		maps.Copy(o, object{"sceneItemValue": e.Value, "sceneItemDefault": e.Default})
	}
	return o
}

// accept は、value を、範囲に収めた値に変える。種類に合わなければ偽を返す。
func (e EffectSetting) accept(value string) (string, bool) {
	if e.Min == 0 && e.Max == 0 {
		e.Min, e.Max = math.MinInt32, math.MaxInt32
	}
	switch strings.ToLower(e.Type) {
	case "float":
		v, err := strconv.ParseFloat(value, 64)
		return strconv.FormatFloat(min(max(v, e.Min), e.Max), 'f', -1, 64), err == nil && !math.IsNaN(v)
	case "int":
		v, err := strconv.Atoi(value)
		return strconv.Itoa(min(max(v, int(e.Min)), int(e.Max))), err == nil
	case "bool":
		value = strings.ToLower(value)
		return value, value == "true" || value == "false"
	}
	return value, true
}

func (s *Server) updateEffects(data json.RawMessage) (object, int, string) {
	var d struct {
		On         bool    `json:"postProcessingOn"`
		SetPreset  bool    `json:"setPostProcessingPreset"`
		Preset     string  `json:"presetToSet"`
		SetValues  bool    `json:"setPostProcessingValues"`
		Fade       float64 `json:"postProcessingFadeTime"`
		Reset      bool    `json:"setAllOtherValuesToDefault"`
		Restricted bool    `json:"usingRestrictedEffects"`
		Values     []struct {
			ID    string `json:"configID"`
			Value string `json:"configValue"`
		} `json:"postProcessingValues"`
	}
	json.Unmarshal(data, &d)
	switch {
	case d.Fade < 0 || d.Fade > 2:
		return nil, 1201, "Invalid fade time."
	case d.SetPreset && d.SetValues:
		return nil, 1202, "Cannot load a preset and set values at the same time."
	case d.SetPreset && !slices.Contains(s.presets, d.Preset):
		return nil, 1203, "Preset not found: " + d.Preset
	}
	if d.SetValues { // 実機と同じく、1つでも誤りがあれば、どれも変えない
		values := map[string]string{}
		for _, v := range d.Values {
			id := effectID(v.ID)
			if _, ok := values[id]; ok {
				return nil, 1205, "Duplicate config: " + v.ID
			}
			setting, restricted := s.effectSetting(id)
			if setting == nil {
				return nil, 1204, "Config not found: " + v.ID
			}
			if restricted && !d.Restricted {
				return nil, 1206, "Restricted effect: " + v.ID
			}
			value, ok := setting.accept(v.Value)
			if !ok {
				return nil, 1204, "Invalid value: " + v.ID
			}
			values[id] = value
		}
		for i := range s.effects {
			for j := range s.effects[i].Settings {
				setting := &s.effects[i].Settings[j]
				if v, ok := values[effectID(setting.ID)]; ok {
					setting.Value = v
				} else if d.Reset {
					setting.Value = setting.Default
				}
			}
		}
		s.preset = "" // 本物の動きは未確認
	}
	if d.SetPreset {
		s.preset = d.Preset
	}
	if s.effectsOn = d.On; !d.On {
		s.preset = "" // 公式では、プリセットの指定と無効を同時に送ると、使っていることにならない。ほかの場合は未確認
	}
	return s.effectState(), 0, ""
}

// effectSetting は、id の設定と、制限付きの効果のものかを返す。なければ nil を返す。
func (s *Server) effectSetting(id string) (*EffectSetting, bool) {
	for i, e := range s.effects {
		for j := range e.Settings {
			if effectID(e.Settings[j].ID) == id {
				return &s.effects[i].Settings[j], e.Restricted
			}
		}
	}
	return nil, false
}

func (s *Server) configureNDI(data json.RawMessage) (o object, changing bool, errorID int, message string) {
	var d struct {
		Set              bool `json:"setNewConfig"`
		Active           bool `json:"ndiActive"`
		NDI5             bool `json:"useNDI5"`
		CustomResolution bool `json:"useCustomResolution"`
		Width            int  `json:"customWidthNDI"`
		Height           int  `json:"customHeightNDI"`
	}
	json.Unmarshal(data, &d)
	width, height := s.ndi.Width, s.ndi.Height
	if d.Set {
		if d.Width != -1 || d.Height != -1 {
			valid := func(v, multiple int) bool { return 256 <= v && v <= 8192 && v%multiple == 0 }
			if !valid(d.Width, 16) || !valid(d.Height, 8) {
				return nil, true, 551, "Invalid resolution."
			}
			width, height = d.Width, d.Height
		}
		s.ndi = NDI{d.Active, d.NDI5, d.CustomResolution, width, height}
		width, height = d.Width, d.Height // 実機は、変えなければ -1 を返す
	}
	return object{"setNewConfig": d.Set, "ndiActive": s.ndi.Active, "useNDI5": s.ndi.NDI5, "useCustomResolution": s.ndi.CustomResolution,
		"customWidthNDI": width, "customHeightNDI": height}, d.Set, 0, ""
}
