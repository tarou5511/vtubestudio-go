package vtstest

import (
	"image/color"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	currentType   = "CurrentModelRequest"
	loadType      = "ModelLoadRequest"
	moveType      = "MoveModelRequest"
	exprStateType = "ExpressionStateRequest"
	exprSetType   = "ExpressionActivationRequest"
	meshesType    = "ArtMeshListRequest"
	tintType      = "ColorTintRequest"
	valueType     = "ParameterValueRequest"
	live2DType    = "Live2DParameterListRequest"
	white         = `"colorTint":{"colorR":255,"colorG":255,"colorB":255,"colorA":255}`
)

func akari() Model {
	return Model{ID: "m1", Name: "Akari", Loaded: true, Position: ModelPosition{X: 0.25, Y: 0.5, Rotation: 350, Size: -50},
		Expressions: []Expression{
			{File: "EyesCry.exp3.json", OffOnRelease: true, Hotkeys: []ExpressionHotkey{{ID: "h1", Name: "Cry"}}, Parameters: []ExpressionParameter{{Name: "ParamCry", Value: 0.5}}},
			{File: "EyesLove.exp3.json", Active: true, OffOnRelease: true, AutoOff: true, Remaining: 1500 * time.Millisecond},
		},
		ArtMeshes: []ArtMesh{{Name: "Hair_1", Tags: []string{"Front", "Dark"}}, {Name: "hair_2", Tags: []string{"Dark"}}, {Name: "Eye"}},
		ArtMeshGroups: []ArtMeshGroup{{ID: "g1", Name: "Mix", ArtMeshes: []string{"hair_2", "Eye"}},
			{ID: "g2", Name: "Empty"}},
		Parameters: []Parameter{{Name: "ParamAngleX", Value: 1, Min: -30, Max: 30, Default: 0.5}},
	}
}

// stage は、2つのモデルを置いたサーバーに、認証済みの接続を作る。
func stage(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s, c := scene(t)
	s.SetModels(akari(), Model{ID: "m2", Name: "Hijiki"})
	return s, c
}

const noModel = `{"modelLoaded":false,"modelName":"","modelID":"","vtsModelName":"","vtsModelIconName":"","live2DModelName":"",
	"modelLoadTime":0,"timeSinceModelLoaded":0,"numberOfLive2DParameters":0,"numberOfLive2DArtmeshes":0,"hasPhysicsFile":false,
	"numberOfTextures":0,"textureResolution":0,"modelPosition":{"positionX":0,"positionY":0,"rotation":0,"size":0}}`

func wantPosition(t *testing.T, c *websocket.Conn, x, y, rotation, size float64) {
	t.Helper()
	want := map[string]any{"positionX": x, "positionY": y, "rotation": rotation, "size": size}
	if got := ask(t, c, currentType, "").Data["modelPosition"]; !reflect.DeepEqual(got, want) {
		t.Errorf("位置 = %v, want %v", got, want)
	}
}

func TestR7_23_Model(t *testing.T) {
	_, c := stage(t)
	wantData(t, ask(t, c, currentType, ""), "CurrentModelResponse", strings.NewReplacer(`"modelLoaded":false`, `"modelLoaded":true`,
		`"modelName":""`, `"modelName":"Akari"`, `"modelID":""`, `"modelID":"m1"`, `Parameters":0`, `Parameters":1`, `Artmeshes":0`, `Artmeshes":3`,
		`"positionX":0,"positionY":0,"rotation":0,"size":0`, `"positionX":0.25,"positionY":0.5,"rotation":350,"size":-50`).Replace(noModel))
	wantData(t, ask(t, c, live2DType, ""), "Live2DParameterListResponse", `{"modelLoaded":true,"modelName":"Akari","modelID":"m1",
		"parameters":[{"name":"ParamAngleX","value":1,"min":-30,"max":30,"defaultValue":0.5}]}`)
	wantData(t, ask(t, c, meshesType, ""), "ArtMeshListResponse", `{"modelLoaded":true,"numberOfArtMeshNames":3,"numberOfArtMeshTags":2,
		"artMeshNames":["Hair_1","hair_2","Eye"],"artMeshTags":["Front","Dark"],"numberOfArtMeshGroups":2,"artMeshGroups":[
		{"groupID":"g1","groupName":"Mix","numberOfArtMeshesInGroup":2,"artMeshNames":["hair_2","Eye"]},
		{"groupID":"g2","groupName":"Empty","numberOfArtMeshesInGroup":0,"artMeshNames":[]}]}`)
}

func TestR7_23_Expressions(t *testing.T) {
	_, c := stage(t)
	const (
		head = `{"modelLoaded":true,"modelName":"Akari","modelID":"m1","expressions":[`
		cry  = `{"name":"EyesCry","file":"EyesCry.exp3.json","active":false,"deactivateWhenKeyIsLetGo":true,
			"autoDeactivateAfterSeconds":false,"secondsRemaining":0,`
		love = `{"name":"EyesLove","file":"EyesLove.exp3.json","active":true,"deactivateWhenKeyIsLetGo":true,
			"autoDeactivateAfterSeconds":true,"secondsRemaining":1.5,"usedInHotkeys":[],"parameters":[]}`
		brief    = `"usedInHotkeys":[],"parameters":[]}`
		detailed = `"usedInHotkeys":[{"name":"Cry","id":"h1"}],"parameters":[{"name":"ParamCry","value":0.5}]}`
	)
	wantData(t, ask(t, c, exprStateType, `"details":false`), "ExpressionStateResponse", head+cry+brief+","+love+"]}")
	wantData(t, ask(t, c, exprStateType, `"details":true,"expressionFile":""`), "ExpressionStateResponse", head+cry+detailed+","+love+"]}")
	wantData(t, ask(t, c, exprStateType, `"details":true,"expressionFile":"EyesCry.exp3.json"`), "ExpressionStateResponse", head+cry+detailed+"]}")
	wantError(t, ask(t, c, exprStateType, `"expressionFile":"eyescry.exp3.json"`), 601)
	wantError(t, ask(t, c, exprStateType, `"expressionFile":"EyesCry"`), 600)
	wantError(t, ask(t, c, exprSetType, `"expressionFile":"No.exp3.json","active":true`), 651)
	wantError(t, ask(t, c, exprSetType, `"expressionFile":"EyesCry","active":true`), 650)
}

func TestR7_23_Values(t *testing.T) {
	s, c := stage(t)
	s.SetParameters(Parameter{Name: "FaceAngleX", Value: 3, Min: -30, Max: 30, Default: 1})
	ask(t, c, "ParameterCreationRequest", `"parameterName":"Mine","min":0,"max":2,"defaultValue":1`)
	const face = `{"name":"FaceAngleX","addedBy":"VTube Studio","value":3,"min":-30,"max":30,"defaultValue":1}`
	wantData(t, ask(t, c, valueType, `"name":"FaceAngleX"`), "ParameterValueResponse", face)
	wantData(t, ask(t, c, valueType, `"name":"faceanglex"`), "ParameterValueResponse", face)
	wantData(t, ask(t, c, valueType, `"name":"mine"`), "ParameterValueResponse",
		`{"name":"Mine","addedBy":"My Cool Plugin","value":1,"min":0,"max":2,"defaultValue":1}`)
	wantError(t, ask(t, c, valueType, `"name":"ParamAngleX"`), 500)

	// 公式の例。
	wantData(t, ask(t, c, "FaceFoundRequest", ""), "FaceFoundResponse", `{"found":true}`)
	wantData(t, ask(t, c, "StatisticsRequest", ""), "StatisticsResponse", `{"uptime":1439384,"framerate":73,"vTubeStudioVersion":"1.9.0",
		"allowedPlugins":7,"connectedPlugins":2,"startedWithSteam":true,"windowWidth":1031,"windowHeight":812,"windowIsFullscreen":false}`)
	wantData(t, ask(t, c, "VTSFolderInfoRequest", ""), "VTSFolderInfoResponse", `{"models":"Live2DModels","backgrounds":"Backgrounds",
		"items":"Items","config":"Config","logs":"Logs","backup":"Backup"}`)
	wantData(t, ask(t, c, "SceneColorOverlayInfoRequest", ""), "SceneColorOverlayInfoResponse", `{"active":true,"itemsIncluded":true,
		"isWindowCapture":false,"baseBrightness":16,"colorBoost":35,"smoothing":6,"colorOverlayR":206,"colorOverlayG":150,"colorOverlayB":153,
		"colorAvgR":237,"colorAvgG":157,"colorAvgB":162,"leftCapturePart":{"active":true,"colorR":243,"colorG":231,"colorB":234},
		"middleCapturePart":{"active":true,"colorR":230,"colorG":83,"colorB":89},"rightCapturePart":{"active":false,"colorR":235,"colorG":95,"colorB":101}}`)
}

func TestR7_24_Load(t *testing.T) {
	s, c := stage(t)
	loaded := func(id string) {
		t.Helper()
		if got := ask(t, c, currentType, "").Data; got["modelID"] != id || got["modelLoaded"] != (id != "") {
			t.Errorf("今のモデル = %v, want %q", got, id)
		}
		var ids string
		for _, m := range ask(t, c, modelsType, "").Data["availableModels"].([]any) {
			if m := m.(map[string]any); m["modelLoaded"] == true {
				ids += m["modelID"].(string)
			}
		}
		if ids != id {
			t.Errorf("一覧で読み込み中 = %q, want %q", ids, id)
		}
	}
	wantData(t, ask(t, c, loadType, `"modelID":"m2"`), "ModelLoadResponse", `{"modelID":"m2"}`)
	loaded("m2")
	wantError(t, ask(t, c, loadType, `"modelID":"0123456789abcdef0123456789abcdef"`), 152)
	for _, id := range []string{"none", "0123456789abcdef0123456789abcde", "0123456789abcdef0123456789abcdeg"} { // 32文字の16進数でない
		wantError(t, ask(t, c, loadType, `"modelID":"`+id+`"`), 151)
	}
	wantError(t, ask(t, c, loadType, ""), 150)
	loaded("m2")
	for range 2 { // 読み込まれていなくても成功する
		wantData(t, ask(t, c, loadType, `"modelID":""`), "ModelLoadResponse", `{"modelID":""}`)
		loaded("")
	}
	ask(t, c, loadType, `"modelID":"m1"`)
	loaded("m1")
	s.SetModels(Model{Name: "IDなし", Loaded: true})
	ask(t, c, loadType, `"modelID":""`)
	loaded("")
	quiet(t, c) // 通知は、自動では送らない
}

func TestR7_24_Move(t *testing.T) {
	_, c := stage(t)
	const absolute, relative = `"timeInSeconds":0.5,"valuesAreRelativeToModel":false`, `"timeInSeconds":0,"valuesAreRelativeToModel":true`
	wantData(t, ask(t, c, moveType, absolute+`,"positionX":0,"size":10`), "MoveModelResponse", `{}`)
	wantPosition(t, c, 0, 0.5, 350, 10)
	ask(t, c, moveType, relative+`,"positionX":0.5,"positionY":-1,"rotation":20,"size":-5`)
	wantPosition(t, c, 0.5, -0.5, 10, 5)
	ask(t, c, moveType, absolute+`,"rotation":-90`)
	wantPosition(t, c, 0.5, -0.5, 270, 5)
	for sent, want := range map[string]float64{"0": 0, "360": 360, "-360": 0, "370": 10} { // 360は、実機でも360のまま
		ask(t, c, moveType, absolute+`,"rotation":`+sent)
		wantPosition(t, c, 0.5, -0.5, want, 5)
	}
	ask(t, c, moveType, absolute+`,"rotation":270`)
	ask(t, c, moveType, absolute)
	wantPosition(t, c, 0.5, -0.5, 270, 5)
	wantError(t, ask(t, c, moveType, `"valuesAreRelativeToModel":true,"positionX":1`), 301)
	wantError(t, ask(t, c, moveType, `"timeInSeconds":0,"positionX":1`), 301)
	wantPosition(t, c, 0.5, -0.5, 270, 5)
}

func TestR7_24_SetExpression(t *testing.T) {
	_, c := stage(t)
	active := func(file string) any {
		t.Helper()
		return ask(t, c, exprStateType, `"expressionFile":"`+file+`"`).Data["expressions"].([]any)[0].(map[string]any)["active"]
	}
	wantData(t, ask(t, c, exprSetType, `"expressionFile":"EyesCry.exp3.json","fadeTime":0.5,"active":true`), "ExpressionActivationResponse", `{}`)
	ask(t, c, exprSetType, `"expressionFile":"EyesLove.exp3.json","active":false`)
	if a, b := active("EyesCry.exp3.json"), active("EyesLove.exp3.json"); a != true || b != false {
		t.Errorf("有効か = %v, %v", a, b)
	}
}

func TestR7_25_Tints(t *testing.T) {
	s, c := stage(t)
	if got := s.Tints(); len(got) != 0 {
		t.Errorf("初め = %v", got)
	}
	for _, tt := range []struct {
		match string
		want  float64
	}{
		{`{"tintAll":true}`, 3}, {`{"tintAll":false}`, 0}, {`{}`, 0}, // 実機では、指定が空でも失敗しない
		{`{"artMeshNumber":[0,2,9]}`, 2},
		{`{"nameExact":["HAIR_1","hair"]}`, 1}, {`{"nameContains":["HAIR"]}`, 2},
		{`{"tagExact":["dark"]}`, 2}, {`{"tagExact":["dar"]}`, 0}, {`{"tagContains":["RON"]}`, 1},
		{`{"artMeshGroupIDExact":["G1"]}`, 2}, {`{"artMeshGroupIDExact":["g2","Mix"]}`, 0},
		{`{"artMeshNumber":[0],"nameExact":["Hair_1"],"tagExact":["Front"]}`, 1}, // 重ねて数えない
	} {
		a := ask(t, c, tintType, white+`,"artMeshMatcher":`+tt.match)
		if a.MessageType != "ColorTintResponse" || len(a.Data) != 1 || a.Data["matchedArtMeshes"] != tt.want {
			t.Errorf("%s: got %+v, want %v", tt.match, a, tt.want)
		}
	}
	before := len(s.Tints())
	wantError(t, ask(t, c, tintType, `"artMeshMatcher":{"tintAll":true}`), 251)
	for _, name := range []string{"colorR", "colorG", "colorB", "colorA"} {
		wantError(t, ask(t, c, tintType, strings.Replace(white, name, "other", 1)+`,"artMeshMatcher":{"tintAll":true}`), 251)
	}
	wantError(t, ask(t, c, tintType, strings.Replace(white, "255", "256", 1)+`,"artMeshMatcher":{"tintAll":true}`), 252)
	wantError(t, ask(t, c, tintType, strings.Replace(white, "255", "-1", 1)+`,"artMeshMatcher":{"tintAll":true}`), 252)
	ask(t, c, tintType, `"colorTint":{"colorR":1,"colorG":2,"colorB":3,"colorA":4,"mixWithSceneLightingColor":0},"artMeshMatcher":{"tintAll":true,
		"artMeshNumber":[1],"nameExact":["a"],"nameContains":["b"],"tagExact":["c"],"tagContains":["d"],"artMeshGroupIDExact":["e"]}`)
	want := Tint{Color: color.NRGBA{1, 2, 3, 4}, MixWithLighting: new(0.0), Match: ArtMeshMatch{All: true, Numbers: []int{1}, Names: []string{"a"},
		NamesContaining: []string{"b"}, Tags: []string{"c"}, TagsContaining: []string{"d"}, GroupIDs: []string{"e"}}}
	for range 2 { // 返した値を変えても、記録は変わらない
		got := s.Tints()
		if before != 12 || len(got) != 13 || !reflect.DeepEqual(got[12], want) ||
			!reflect.DeepEqual(got[0], Tint{Color: color.NRGBA{255, 255, 255, 255}, Match: ArtMeshMatch{All: true}}) {
			t.Fatalf("got %+v", got)
		}
		got[12].Match.Names[0] = "x"
	}
}

func TestR7_26_NoModelLoaded(t *testing.T) {
	s, c := stage(t)
	s.SetModels(Model{ID: "m1", Name: "Akari"})
	wantError(t, ask(t, c, moveType, `"timeInSeconds":0,"valuesAreRelativeToModel":true`), 300)
	wantError(t, ask(t, c, exprSetType, `"expressionFile":"a.exp3.json","active":true`), 652)
	wantError(t, ask(t, c, tintType, white+`,"artMeshMatcher":{"tintAll":true}`), 250)
	if got := s.Tints(); len(got) != 0 {
		t.Errorf("失敗した要求を記録した: %v", got)
	}
	wantData(t, ask(t, c, currentType, ""), "CurrentModelResponse", noModel)
	const empty = `{"modelLoaded":false,"modelName":"","modelID":"",`
	wantData(t, ask(t, c, exprStateType, `"expressionFile":"a.exp3.json"`), "ExpressionStateResponse", empty+`"expressions":[]}`)
	wantData(t, ask(t, c, live2DType, ""), "Live2DParameterListResponse", empty+`"parameters":[]}`)
	wantData(t, ask(t, c, meshesType, ""), "ArtMeshListResponse",
		`{"modelLoaded":false,"numberOfArtMeshNames":0,"numberOfArtMeshTags":0,"artMeshNames":[],"artMeshTags":[]}`)
}

func TestR7_27_NotAuthenticated(t *testing.T) {
	s, c := start(t)
	s.SetModels(akari(), Model{ID: "m2"})
	for messageType, data := range map[string]string{
		currentType: "", loadType: `"modelID":"m2"`, moveType: `"timeInSeconds":0,"valuesAreRelativeToModel":false,"positionX":9`,
		exprStateType: "", exprSetType: `"expressionFile":"EyesCry.exp3.json","active":true`, meshesType: "",
		tintType: white + `,"artMeshMatcher":{"tintAll":true}`, valueType: `"name":"a"`, live2DType: "", "FaceFoundRequest": "",
		"StatisticsRequest": "", "VTSFolderInfoRequest": "", "SceneColorOverlayInfoRequest": "",
	} {
		wantError(t, ask(t, c, messageType, data), 8)
	}
	auth(t, c, getToken(t, c))
	wantPosition(t, c, 0.25, 0.5, 350, -50)
	if len(s.Tints()) != 0 {
		t.Error("認証していない要求を実行した")
	}
}

func TestR7_28_Respond(t *testing.T) {
	s, c := start(t)
	s.Respond("FaceFoundRequest", map[string]any{"found": false})
	wantData(t, ask(t, c, "FaceFoundRequest", ""), "FaceFoundResponse", `{"found":false}`) // 認証の確認より優先する
	if !auth(t, c, getToken(t, c)) {
		t.Fatal("認証できない")
	}
	data := map[string]any{"a": []int{1}}
	s.Respond("ArtMeshAtPositionRequest", data) // 知らない種類でもよい
	data["a"] = "変えても影響しない"
	wantData(t, ask(t, c, "ArtMeshAtPositionRequest", ""), "ArtMeshAtPositionResponse", `{"a":[1]}`)
	// 最後に指定したものが効く。
	s.Fail("ArtMeshAtPositionRequest", 9)
	wantError(t, ask(t, c, "ArtMeshAtPositionRequest", ""), 9)
	s.Respond("ArtMeshAtPositionRequest", struct{}{})
	wantData(t, ask(t, c, "ArtMeshAtPositionRequest", ""), "ArtMeshAtPositionResponse", `{}`)
	s.Reset("ArtMeshAtPositionRequest")
	wantError(t, ask(t, c, "ArtMeshAtPositionRequest", ""), 7)
	defer func() {
		if recover() == nil {
			t.Error("JSONに変えられない値で panic しない")
		}
	}()
	s.Respond("ArtMeshAtPositionRequest", func() {})
}

func TestR7_23_SetCopies(t *testing.T) {
	s, c := stage(t)
	m := akari()
	s.SetModels(m)
	before := []answer{ask(t, c, exprStateType, `"details":true`), ask(t, c, meshesType, ""), ask(t, c, live2DType, "")}
	m.Expressions[0].Hotkeys[0].ID, m.Expressions[0].Parameters[0].Name, m.Expressions[1].File = "x", "x", "x"
	m.ArtMeshes[0].Tags[0], m.ArtMeshes[1].Name = "x", "x"
	m.ArtMeshGroups[0].ArtMeshes[0], m.ArtMeshGroups[1].ID, m.Parameters[0].Name = "x", "x", "x"
	for i, a := range []answer{ask(t, c, exprStateType, `"details":true`), ask(t, c, meshesType, ""), ask(t, c, live2DType, "")} {
		if !reflect.DeepEqual(a.Data, before[i].Data) {
			t.Errorf("渡した後の変更が影響した: %v", a.Data)
		}
	}
	ask(t, c, exprSetType, `"expressionFile":"EyesCry.exp3.json","active":true`)
	if m.Expressions[0].Active {
		t.Error("要求が、渡した値を変えた")
	}
}

// 要求を受けている間に、どの関数を同時に呼んでもよい(go test -race で確かめる)。
func TestQ2_ConcurrentModel(t *testing.T) {
	s, c := stage(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { s.SetModels(akari()) },
		func() { s.Tints() },
		func() { s.Respond("StatisticsRequest", struct{}{}) },
	} {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					f()
				}
			}
		})
	}
	for range 30 {
		ask(t, c, exprSetType, `"expressionFile":"EyesCry.exp3.json","active":true`)
		ask(t, c, moveType, `"timeInSeconds":0,"valuesAreRelativeToModel":true,"positionX":1`)
		ask(t, c, tintType, white+`,"artMeshMatcher":{"tintAll":true}`)
		for _, messageType := range []string{currentType, exprStateType, meshesType, live2DType, "StatisticsRequest"} {
			ask(t, c, messageType, "")
		}
	}
	close(stop)
	wg.Wait()
}
