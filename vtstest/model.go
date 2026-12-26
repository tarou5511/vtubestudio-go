package vtstest

import (
	"encoding/hex"
	"encoding/json"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"
)

// ModelPosition は、モデルの位置、角度、大きさ。
type ModelPosition struct {
	X, Y     float64
	Rotation float64
	Size     float64
}

// Expression は、モデルの表情。名前には、File から .exp3.json を除いたものを返す。
type Expression struct {
	File         string // EyesCry.exp3.json など
	Active       bool
	OffOnRelease bool
	AutoOff      bool
	Remaining    time.Duration
	Hotkeys      []ExpressionHotkey
	Parameters   []ExpressionParameter
}

// ExpressionHotkey は、表情を使うホットキー。
type ExpressionHotkey struct {
	ID   string
	Name string
}

// ExpressionParameter は、表情が変えるLive2Dパラメータと、その値。
type ExpressionParameter struct {
	Name  string
	Value float64
}

// ArtMesh は、モデルのArtMesh。
type ArtMesh struct {
	Name string
	Tags []string
}

// ArtMeshGroup は、ArtMeshの組。
type ArtMeshGroup struct {
	ID        string
	Name      string
	ArtMeshes []string // ArtMeshの名前
}

// Tint は、受け取った、色を付ける要求。
type Tint struct {
	Color           color.NRGBA
	MixWithLighting *float64 // 指定がなければ nil
	Match           ArtMeshMatch
}

// ArtMeshMatch は、受け取った、対象のArtMeshの指定。
type ArtMeshMatch struct {
	All             bool
	Numbers         []int
	Names           []string
	NamesContaining []string
	Tags            []string
	TagsContaining  []string
	GroupIDs        []string
}

const expressionSuffix = ".exp3.json"

// clone は、中の一覧も複製する。
func (m Model) clone() Model {
	m.Hotkeys = slices.Clone(m.Hotkeys)
	m.Parameters = slices.Clone(m.Parameters)
	m.Expressions = slices.Clone(m.Expressions)
	for i, e := range m.Expressions {
		m.Expressions[i].Hotkeys = slices.Clone(e.Hotkeys)
		m.Expressions[i].Parameters = slices.Clone(e.Parameters)
	}
	m.ArtMeshes = slices.Clone(m.ArtMeshes)
	for i, a := range m.ArtMeshes {
		m.ArtMeshes[i].Tags = slices.Clone(a.Tags)
	}
	m.ArtMeshGroups = slices.Clone(m.ArtMeshGroups)
	for i, g := range m.ArtMeshGroups {
		m.ArtMeshGroups[i].ArtMeshes = slices.Clone(g.ArtMeshes)
	}
	if m.Physics != nil {
		p := *m.Physics
		p.Groups = slices.Clone(p.Groups)
		m.Physics = &p
	}
	return m
}

// Tints は、これまでに受け取った色と対象の指定を、受け取った順にすべて返す。
// 失敗した要求は含まない。対象が0個だった要求は、成功なので含む。
func (s *Server) Tints() []Tint {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Tint
	for _, data := range s.tints {
		t, _, _ := decodeTint(data) // 毎回読むので、返した値を変えても記録は変わらない
		list = append(list, t)
	}
	return list
}

func (s *Server) currentModel() (object, int, string) {
	var m Model
	if i := s.current(); i >= 0 {
		m = s.models[i]
	}
	return object{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID,
		"vtsModelName": "", "vtsModelIconName": "", "live2DModelName": "", "modelLoadTime": 0, "timeSinceModelLoaded": 0,
		"numberOfLive2DParameters": len(m.Parameters), "numberOfLive2DArtmeshes": len(m.ArtMeshes),
		"hasPhysicsFile": m.Physics != nil, "numberOfTextures": 0, "textureResolution": 0,
		"modelPosition": object{"positionX": m.Position.X, "positionY": m.Position.Y,
			"rotation": m.Position.Rotation, "size": m.Position.Size}}, 0, ""
}

func (s *Server) loadModel(data json.RawMessage) (object, int, string) {
	var d struct {
		ID *string `json:"modelID"`
	}
	json.Unmarshal(data, &d)
	if d.ID == nil {
		return nil, 150, "modelID is missing."
	}
	next := slices.IndexFunc(s.models, func(m Model) bool { return m.ID == *d.ID })
	if next < 0 && *d.ID != "" { // 空なら取り外し
		if b, err := hex.DecodeString(*d.ID); err != nil || len(b) != 16 { // 実機のIDは、16進数32文字
			return nil, 151, "Invalid model ID."
		}
		return nil, 152, "Model not found."
	}
	for i := range s.models {
		s.models[i].Loaded = i == next && *d.ID != ""
	}
	return object{"modelID": *d.ID}, 0, ""
}

func (s *Server) moveModel(data json.RawMessage) (object, int, string) {
	i := s.current()
	if i < 0 {
		return nil, 300, "No model is loaded."
	}
	var d struct {
		Seconds  *float64 `json:"timeInSeconds"`
		Relative *bool    `json:"valuesAreRelativeToModel"`
		X        *float64 `json:"positionX"`
		Y        *float64 `json:"positionY"`
		Rotation *float64 `json:"rotation"`
		Size     *float64 `json:"size"`
	}
	json.Unmarshal(data, &d)
	if d.Seconds == nil || d.Relative == nil {
		return nil, 301, "Required fields are missing."
	}
	p := &s.models[i].Position
	for _, v := range []struct {
		to    *float64
		value *float64
	}{{&p.X, d.X}, {&p.Y, d.Y}, {&p.Rotation, d.Rotation}, {&p.Size, d.Size}} {
		switch {
		case v.value == nil:
		case *d.Relative:
			*v.to += *v.value
		default:
			*v.to = *v.value
		}
	}
	if p.Rotation < 0 || p.Rotation > 360 { // 360は、実機でも0にならない
		p.Rotation = math.Mod(math.Mod(p.Rotation, 360)+360, 360)
	}
	return object{}, 0, ""
}

func (s *Server) expressionState(data json.RawMessage) (object, int, string) {
	var d struct {
		Details bool   `json:"details"`
		File    string `json:"expressionFile"`
	}
	json.Unmarshal(data, &d)
	list := []object{}
	i := s.current()
	if i < 0 { // 実機では、ファイル名を指定しても失敗にならない
		return object{"modelLoaded": false, "modelName": "", "modelID": "", "expressions": list}, 0, ""
	}
	if d.File != "" && !strings.HasSuffix(d.File, expressionSuffix) {
		return nil, 600, "Invalid expression file name."
	}
	m := s.models[i]
	for _, e := range m.Expressions {
		if d.File != "" && d.File != e.File {
			continue
		}
		hotkeys, parameters := []object{}, []object{}
		if d.Details {
			for _, h := range e.Hotkeys {
				hotkeys = append(hotkeys, object{"name": h.Name, "id": h.ID})
			}
			for _, p := range e.Parameters {
				parameters = append(parameters, object{"name": p.Name, "value": p.Value})
			}
		}
		list = append(list, object{"name": strings.TrimSuffix(e.File, expressionSuffix), "file": e.File, "active": e.Active,
			"deactivateWhenKeyIsLetGo": e.OffOnRelease, "autoDeactivateAfterSeconds": e.AutoOff,
			"secondsRemaining": e.Remaining.Seconds(), "usedInHotkeys": hotkeys, "parameters": parameters})
	}
	if d.File != "" && len(list) == 0 {
		return nil, 601, "Expression not found."
	}
	return object{"modelLoaded": true, "modelName": m.Name, "modelID": m.ID, "expressions": list}, 0, ""
}

func (s *Server) setExpression(data json.RawMessage) (object, int, string) {
	i := s.current()
	if i < 0 {
		return nil, 652, "No model is loaded."
	}
	var d struct {
		File   string `json:"expressionFile"`
		Active bool   `json:"active"`
	}
	json.Unmarshal(data, &d)
	if !strings.HasSuffix(d.File, expressionSuffix) {
		return nil, 650, "Invalid expression file name."
	}
	expressions := s.models[i].Expressions
	j := slices.IndexFunc(expressions, func(e Expression) bool { return e.File == d.File })
	if j < 0 {
		return nil, 651, "Expression not found."
	}
	expressions[j].Active = d.Active
	return object{}, 0, ""
}

func (s *Server) artMeshes() (object, int, string) {
	names, tags := []string{}, []string{}
	i := s.current()
	if i < 0 { // 実機では、artMeshGroups がない
		return object{"modelLoaded": false, "numberOfArtMeshNames": 0, "numberOfArtMeshTags": 0,
			"artMeshNames": names, "artMeshTags": tags}, 0, ""
	}
	for _, a := range s.models[i].ArtMeshes {
		names = append(names, a.Name)
		for _, tag := range a.Tags {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	groups := []object{}
	for _, g := range s.models[i].ArtMeshGroups {
		groups = append(groups, object{"groupID": g.ID, "groupName": g.Name, "numberOfArtMeshesInGroup": len(g.ArtMeshes),
			"artMeshNames": append([]string{}, g.ArtMeshes...)})
	}
	return object{"modelLoaded": true, "numberOfArtMeshNames": len(names), "numberOfArtMeshTags": len(tags),
		"artMeshNames": names, "artMeshTags": tags, "numberOfArtMeshGroups": len(groups), "artMeshGroups": groups}, 0, ""
}

func (s *Server) tint(data json.RawMessage) (object, int, string) {
	i := s.current()
	if i < 0 {
		return nil, 250, "No model is loaded."
	}
	t, errorID, message := decodeTint(data)
	if errorID != 0 {
		return nil, errorID, message
	}
	s.tints = append(s.tints, data)
	n := 0
	for j, a := range s.models[i].ArtMeshes {
		if t.Match.matches(j, a, s.models[i].ArtMeshGroups) {
			n++
		}
	}
	return object{"matchedArtMeshes": n}, 0, ""
}

func decodeTint(data json.RawMessage) (t Tint, errorID int, message string) {
	var d struct {
		Tint struct {
			R   *int     `json:"colorR"`
			G   *int     `json:"colorG"`
			B   *int     `json:"colorB"`
			A   *int     `json:"colorA"`
			Mix *float64 `json:"mixWithSceneLightingColor"`
		} `json:"colorTint"`
		Match struct {
			All             bool     `json:"tintAll"`
			Numbers         []int    `json:"artMeshNumber"`
			Names           []string `json:"nameExact"`
			NamesContaining []string `json:"nameContains"`
			Tags            []string `json:"tagExact"`
			TagsContaining  []string `json:"tagContains"`
			GroupIDs        []string `json:"artMeshGroupIDExact"`
		} `json:"artMeshMatcher"`
	}
	json.Unmarshal(data, &d)
	c := d.Tint
	if c.R == nil || c.G == nil || c.B == nil || c.A == nil {
		return t, 251, "colorTint is missing."
	}
	for _, v := range []int{*c.R, *c.G, *c.B, *c.A} {
		if v < 0 || v > 255 {
			return t, 252, "Color values must be between 0 and 255."
		}
	}
	return Tint{color.NRGBA{uint8(*c.R), uint8(*c.G), uint8(*c.B), uint8(*c.A)}, c.Mix, ArtMeshMatch(d.Match)}, 0, ""
}

// matches は、number 番目のArtMeshが対象かを返す。大文字と小文字は区別しない。
func (m ArtMeshMatch) matches(number int, a ArtMesh, groups []ArtMeshGroup) bool {
	equal := func(list []string, s string) bool {
		return slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, s) })
	}
	contain := func(list []string, s string) bool {
		return slices.ContainsFunc(list, func(v string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(v)) })
	}
	return m.All || slices.Contains(m.Numbers, number) || equal(m.Names, a.Name) || contain(m.NamesContaining, a.Name) ||
		slices.ContainsFunc(a.Tags, func(tag string) bool { return equal(m.Tags, tag) || contain(m.TagsContaining, tag) }) ||
		slices.ContainsFunc(groups, func(g ArtMeshGroup) bool {
			return equal(m.GroupIDs, g.ID) && slices.Contains(g.ArtMeshes, a.Name)
		})
}

func (s *Server) parameterValue(data json.RawMessage) (object, int, string) {
	var d struct {
		Name string `json:"name"`
	}
	json.Unmarshal(data, &d)
	for _, p := range s.parameters {
		if strings.EqualFold(p.Name, d.Name) { // 実機は、大文字と小文字を区別しない
			return parameterEntry(p, "VTube Studio"), 0, ""
		}
	}
	for _, p := range s.customs {
		if strings.EqualFold(p.Name, d.Name) {
			return parameterEntry(p.Parameter, p.addedBy), 0, ""
		}
	}
	return nil, 500, "Parameter not found: " + d.Name
}

func (s *Server) live2DParameters() (object, int, string) {
	var m Model
	if i := s.current(); i >= 0 {
		m = s.models[i]
	}
	list := []object{}
	for _, p := range m.Parameters {
		list = append(list, object{"name": p.Name, "value": p.Value, "min": p.Min, "max": p.Max, "defaultValue": p.Default})
	}
	return object{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID, "parameters": list}, 0, ""
}

// fixed は、状態によらない応答。値は公式の例と同じで、Respond で変えられる。
func fixed(messageType string) object {
	switch messageType {
	case "FaceFoundRequest":
		return object{"found": true}
	case "StatisticsRequest":
		return object{"uptime": 1439384, "framerate": 73, "vTubeStudioVersion": "1.9.0", "allowedPlugins": 7, "connectedPlugins": 2,
			"startedWithSteam": true, "windowWidth": 1031, "windowHeight": 812, "windowIsFullscreen": false}
	case "VTSFolderInfoRequest":
		return object{"models": "Live2DModels", "backgrounds": "Backgrounds", "items": "Items", "config": "Config",
			"logs": "Logs", "backup": "Backup"}
	case "SceneColorOverlayInfoRequest":
		part := func(active bool, r, g, b int) object {
			return object{"active": active, "colorR": r, "colorG": g, "colorB": b}
		}
		return object{"active": true, "itemsIncluded": true, "isWindowCapture": false,
			"baseBrightness": 16, "colorBoost": 35, "smoothing": 6,
			"colorOverlayR": 206, "colorOverlayG": 150, "colorOverlayB": 153, "colorAvgR": 237, "colorAvgG": 157, "colorAvgB": 162,
			"leftCapturePart": part(true, 243, 231, 234), "middleCapturePart": part(true, 230, 83, 89),
			"rightCapturePart": part(false, 235, 95, 101)}
	}
	return nil
}
