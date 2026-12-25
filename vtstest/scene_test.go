package vtstest

import (
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const (
	listType    = "HotkeysInCurrentModelRequest"
	triggerType = "HotkeyTriggerRequest"
	modelsType  = "AvailableModelsRequest"
	itemsType   = "ItemListRequest"
	inScene     = `"includeAvailableSpots":false,"includeItemInstancesInScene":true,"includeAvailableItemFiles":false`
)

// scene は、モデルとアイテムを置いたサーバーに、認証済みの接続を作る。
func scene(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s, c := start(t)
	s.SetModels(
		Model{ID: "m0", Name: "Hijiki"},
		Model{ID: "m1", Name: "Akari", Loaded: true, Hotkeys: []Hotkey{
			{ID: "h1", Name: "Heart Eyes", Type: "ToggleExpression", Description: "Toggles an expression", File: "EyesLove.exp3.json", Button: 1},
			{ID: "h2", Name: "", Type: "TriggerAnimation", File: "Shock.motion3.json"},
			{ID: "h3", Name: "HEART EYES"},
		}},
		Model{ID: "m2", Name: "Hiyori_A", Hotkeys: []Hotkey{{ID: "h4", Name: "Other"}}},
	)
	s.SetItems(
		Item{ID: "i1", FileName: "pudding (@a)", Type: "Live2D", Hotkeys: []Hotkey{{ID: "h5", Name: "Cherry Jump"}}},
		Item{ID: "i2", FileName: "pudding (@a)", Type: "Live2D", Hotkeys: []Hotkey{{ID: "h5", Name: "Cherry Jump"}}},
		Item{ID: "i3", FileName: "b.png", Type: "PNG"},
	)
	if !auth(t, c, getToken(t, c)) {
		t.Fatal("認証できない")
	}
	return s, c
}

// wantData は、応答の data が、項目の過不足なく want と同じかを確かめる。
func wantData(t *testing.T, a answer, messageType, want string) {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if a.MessageType != messageType || !reflect.DeepEqual(a.Data, w) {
		t.Errorf("got  %s %v\nwant %s %v", a.MessageType, a.Data, messageType, w)
	}
}

func TestR7_7_Hotkeys(t *testing.T) {
	_, c := scene(t)
	const response = "HotkeysInCurrentModelResponse"
	akari := `{"modelLoaded":true,"modelName":"Akari","modelID":"m1","availableHotkeys":[
		{"name":"Heart Eyes","type":"ToggleExpression","description":"Toggles an expression","file":"EyesLove.exp3.json",
		 "hotkeyID":"h1","keyCombination":[],"onScreenButtonID":1},
		{"name":"","type":"TriggerAnimation","description":"","file":"Shock.motion3.json",
		 "hotkeyID":"h2","keyCombination":[],"onScreenButtonID":-1},
		{"name":"HEART EYES","type":"","description":"","file":"","hotkeyID":"h3","keyCombination":[],"onScreenButtonID":-1}]}`
	hiyori := `{"modelLoaded":false,"modelName":"Hiyori_A","modelID":"m2","availableHotkeys":[
		{"name":"Other","type":"","description":"","file":"","hotkeyID":"h4","keyCombination":[],"onScreenButtonID":-1}]}`
	for _, tt := range []struct{ name, data, want string }{
		{"current", ``, akari},
		{"empty means current", `"modelID":"","live2DItemFileName":""`, akari},
		{"loaded model", `"modelID":"m1"`, akari},
		{"other model", `"modelID":"m2"`, hiyori},
		{"no hotkeys", `"modelID":"m0"`, `{"modelLoaded":false,"modelName":"Hijiki","modelID":"m0","availableHotkeys":[]}`},
		{"model wins over item", `"modelID":"m2","live2DItemFileName":"pudding (@a)"`, hiyori},
		// 実機では、画面にあるアイテムでも false。modelID にはファイル名が入る。
		{"item", `"live2DItemFileName":"pudding (@a)"`, `{"modelLoaded":false,"modelName":"pudding (@a)","modelID":"pudding (@a)",
			"availableHotkeys":[{"name":"Cherry Jump","type":"","description":"","file":"","hotkeyID":"h5","keyCombination":[],"onScreenButtonID":-1}]}`},
	} {
		t.Run(tt.name, func(t *testing.T) { wantData(t, ask(t, c, listType, tt.data), response, tt.want) })
	}
	// data は省略できる。
	raw(t, c, `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","requestID":"a","messageType":"HotkeysInCurrentModelRequest"}`)
	wantData(t, receive(t, c), response, akari)
}

func TestR7_7_ModelsAndItems(t *testing.T) {
	s, c := scene(t)
	wantData(t, ask(t, c, modelsType, ""), "AvailableModelsResponse", `{"numberOfModels":3,"availableModels":[
		{"modelLoaded":false,"modelName":"Hijiki","modelID":"m0","vtsModelName":"","vtsModelIconName":""},
		{"modelLoaded":true,"modelName":"Akari","modelID":"m1","vtsModelName":"","vtsModelIconName":""},
		{"modelLoaded":false,"modelName":"Hiyori_A","modelID":"m2","vtsModelName":"","vtsModelIconName":""}]}`)

	item := func(id, file, typ, rate string) string {
		return `{"fileName":"` + file + `","instanceID":"` + id + `","order":0,"type":"` + typ + `","censored":false,"flipped":false,
			"locked":false,"smoothing":0,"framerate":` + rate + `,"frameCount":-1,"currentFrame":-1,"pinnedToModel":false,"pinnedModelID":"",
			"pinnedArtMeshID":"","groupName":"","sceneName":"","fromWorkshop":false}`
	}
	list := func(items string) string {
		return `{"itemsInSceneCount":3,"totalItemsAllowedCount":60,"canLoadItemsRightNow":true,"availableSpots":[],
			"itemInstancesInScene":[` + items + `],"availableItemFiles":[]}`
	}
	wantData(t, ask(t, c, itemsType, inScene), "ItemListResponse",
		list(item("i1", "pudding (@a)", "Live2D", "0")+","+item("i2", "pudding (@a)", "Live2D", "0")+","+item("i3", "b.png", "PNG", "-1")))
	wantData(t, ask(t, c, itemsType, `"includeItemInstancesInScene":false`), "ItemListResponse", list(""))

	// 後から入れ替えられる。
	s.SetModels()
	s.SetItems()
	if a := ask(t, c, modelsType, ""); len(a.Data["availableModels"].([]any)) != 0 {
		t.Errorf("got %+v", a)
	}
	if a := ask(t, c, itemsType, inScene); len(a.Data["itemInstancesInScene"].([]any)) != 0 {
		t.Errorf("got %+v", a)
	}
}

func TestR7_8_NoModelLoaded(t *testing.T) {
	s, c := scene(t)
	for name, models := range map[string][]Model{"no models": nil, "not loaded": {{ID: "m1", Hotkeys: []Hotkey{{ID: "h1"}}}}} {
		t.Run(name, func(t *testing.T) {
			s.SetModels(models...)
			wantData(t, ask(t, c, listType, ""), "HotkeysInCurrentModelResponse",
				`{"modelLoaded":false,"modelName":"","modelID":"","availableHotkeys":[]}`)
			wantError(t, ask(t, c, triggerType, `"hotkeyID":"h1"`), 201)
		})
	}
	// アイテムのホットキーは、モデルがなくても使える。
	wantData(t, ask(t, c, triggerType, `"hotkeyID":"h5","itemInstanceID":"i1"`), "HotkeyTriggerResponse", `{"hotkeyID":"h5"}`)
}

func TestR7_9_R7_11_R7_13_Trigger(t *testing.T) {
	s, c := scene(t)
	if got := s.Triggered(); len(got) != 0 {
		t.Errorf("初めから記録がある: %v", got)
	}
	for _, tt := range []struct {
		name, data, executed string
		id                   float64 // executed が空のときの番号
	}{
		{"by ID", `"hotkeyID":"h3"`, "h3", 0},
		{"first of the same name, ignoring case", `"hotkeyID":"heart eyes"`, "h1", 0},
		{"leading space is ignored", `"hotkeyID":"  Heart Eyes"`, "h1", 0}, // 実機で確かめた動き
		{"no name, by ID", `"hotkeyID":"h2","itemInstanceID":""`, "h2", 0},
		{"item", `"hotkeyID":"cherry jump","itemInstanceID":"i2"`, "h5", 0},
		{"unknown", `"hotkeyID":"nothing"`, "", 202},
		{"empty does not match an empty name", `"hotkeyID":""`, "", 202},
		{"space does not match an empty name", `"hotkeyID":" "`, "", 202},
		{"hotkey of another model", `"hotkeyID":"h4"`, "", 202},
		{"item hotkey on the model", `"hotkeyID":"h5"`, "", 202},
		{"model hotkey on an item", `"hotkeyID":"h1","itemInstanceID":"i1"`, "", 202},
		{"unknown item", `"hotkeyID":"h5","itemInstanceID":"i9"`, "", 207},
		{"file name is not an instance ID", `"hotkeyID":"h5","itemInstanceID":"pudding (@a)"`, "", 207},
		{"not Live2D", `"hotkeyID":"h5","itemInstanceID":"i3"`, "", 207},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := ask(t, c, triggerType, tt.data)
			if tt.executed == "" {
				wantError(t, a, tt.id)
				return
			}
			wantData(t, a, "HotkeyTriggerResponse", `{"hotkeyID":"`+tt.executed+`"}`)
		})
	}
	// 失敗したものは入らない。
	want := []Trigger{{"", "h3"}, {"", "h1"}, {"", "h1"}, {"", "h2"}, {"i2", "h5"}}
	got := s.Triggered()
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	got[0].HotkeyID = "changed"
	if !slices.Equal(s.Triggered(), want) {
		t.Error("返した値を変えると、記録も変わる")
	}
	// わざと失敗させたものも入らない。
	s.Fail(triggerType, 203)
	wantError(t, ask(t, c, triggerType, `"hotkeyID":"h3"`), 203)
	if !slices.Equal(s.Triggered(), want) {
		t.Error("失敗した実行が記録された")
	}
}

func TestR7_10_NotAuthenticated(t *testing.T) {
	s, _ := scene(t)
	c := dial(t, s)
	for typ, data := range map[string]string{listType: "", modelsType: "", itemsType: inScene, triggerType: `"hotkeyID":"h1"`} {
		wantError(t, ask(t, c, typ, data), 8)
	}
	if got := s.Triggered(); len(got) != 0 {
		t.Errorf("認証していないのに実行した: %v", got)
	}
}

func TestR7_12_UnknownTarget(t *testing.T) {
	_, c := scene(t)
	for _, data := range []string{
		`"modelID":"nothing"`,
		`"modelID":"Akari"`, // 名前では指定できない
		`"modelID":"nothing","live2DItemFileName":"pudding (@a)"`,
		`"live2DItemFileName":"nothing"`,
		`"live2DItemFileName":"PUDDING (@a)"`,
		`"live2DItemFileName":"b.png"`,
		`"live2DItemFileName":"i1"`,
	} {
		t.Run(data, func(t *testing.T) { wantError(t, ask(t, c, listType, data), 150) })
	}
}

// 渡した値を後から変えても、サーバーの中身は変わらない。
func TestR7_7_SetCopies(t *testing.T) {
	s, c := scene(t)
	hotkeys := []Hotkey{{ID: "a"}}
	models := []Model{{ID: "m", Loaded: true, Hotkeys: hotkeys}}
	s.SetModels(models...)
	models[0].Loaded = false
	hotkeys[0].ID = "b"
	wantData(t, ask(t, c, triggerType, `"hotkeyID":"a"`), "HotkeyTriggerResponse", `{"hotkeyID":"a"}`)

	hotkeys = []Hotkey{{ID: "a"}}
	items := []Item{{ID: "i", Type: "Live2D", Hotkeys: hotkeys}}
	s.SetItems(items...)
	items[0].ID = "j"
	hotkeys[0].ID = "b"
	wantData(t, ask(t, c, triggerType, `"hotkeyID":"a","itemInstanceID":"i"`), "HotkeyTriggerResponse", `{"hotkeyID":"a"}`)
}

// 今のモデルは1つだけ。Loaded を2つ指定しても、応答どうしが食い違わない。
func TestR7_7_OneLoadedModel(t *testing.T) {
	s, c := scene(t)
	s.SetModels(Model{ID: "m0"}, Model{ID: "m1", Loaded: true}, Model{ID: "m2", Loaded: true})
	var loaded []any
	for _, m := range ask(t, c, modelsType, "").Data["availableModels"].([]any) {
		if m := m.(map[string]any); m["modelLoaded"] == true {
			loaded = append(loaded, m["modelID"])
		}
	}
	if !reflect.DeepEqual(loaded, []any{"m1"}) {
		t.Errorf("読み込み中のモデル = %v", loaded)
	}
	if id := ask(t, c, listType, "").Data["modelID"]; id != "m1" {
		t.Errorf("今のモデル = %v", id)
	}
	if a := ask(t, c, listType, `"modelID":"m2"`); a.Data["modelLoaded"] != false {
		t.Errorf("got %+v", a)
	}
}

// 切る直前に届いていた要求を、切った後に実行しない。
func TestR7_5_R7_11_NothingAfterDisconnect(t *testing.T) {
	s, _ := scene(t)
	var conn *websocket.Conn
	for conn = range s.conns {
	}
	s.Disconnect()
	plugin := "p"
	messageType, _, _ := s.answer(conn, []byte(`{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0",
		"messageType":"HotkeyTriggerRequest","data":{"hotkeyID":"h1"}}`), &plugin)
	if got := s.Triggered(); messageType != "" || len(got) != 0 {
		t.Errorf("切った後に %s を返し、%v を実行した", messageType, got)
	}
}

// 要求を受けている間に、どの関数を同時に呼んでもよい(go test -race で確かめる)。
func TestQ2_ConcurrentUse(t *testing.T) {
	s, c := scene(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { s.SetModels(Model{ID: "m", Loaded: true, Hotkeys: []Hotkey{{ID: "h1"}}}) },
		func() { s.SetItems(Item{ID: "i", Type: "Live2D"}) },
		func() { s.Triggered() },
		func() { s.Fail(modelsType, 1) },
		func() { s.Silence(itemsType) },
		func() { s.Reset(modelsType) },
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
	for range 100 {
		ask(t, c, triggerType, `"hotkeyID":"h1"`)
		ask(t, c, triggerType, `"hotkeyID":"h1","itemInstanceID":"i"`)
		ask(t, c, modelsType, "")
		ask(t, c, listType, "")
	}
	close(stop)
	wg.Wait()
	s.Disconnect()
}
