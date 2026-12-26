package vtstest

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	itemLoadType    = "ItemLoadRequest"
	itemUnloadType  = "ItemUnloadRequest"
	itemMoveType    = "ItemMoveRequest"
	itemControlType = "ItemAnimationControlRequest"
	itemPinType     = "ItemPinRequest"
	itemSortType    = "ItemSortRequest"
	permissionType  = "PermissionRequest"
	selectionType   = "ArtMeshSelectionRequest"

	loadImages = "LoadCustomImagesAsItems"
	unchanged  = `"timeInSeconds":0,"fadeMode":"linear","positionX":-1000,"positionY":-1000,"size":-1000,"rotation":-1000`
)

// props は、モデル、ファイル、アイテムを置いたサーバーに、認証済みの接続を作る。
func props(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s, c := stage(t)
	s.SetItemFiles(ItemFile{Name: "hat.png", Type: "PNG"}, ItemFile{Name: "pudding", Type: "Live2D"})
	s.SetItems(
		Item{ID: "i1", FileName: "pudding", Type: "Live2D", Order: 1},
		Item{ID: "i2", FileName: "fly.gif", Type: "GIF", Order: 2, Censored: true, Smoothing: 0.25, FrameRate: 15, FrameCount: 7, Frame: 3,
			GroupName: "g", SceneName: "s", FromWorkshop: true},
	)
	return s, c
}

// login は、name のプラグインとして認証した接続を作る。
func login(t *testing.T, s *Server, name string) *websocket.Conn {
	t.Helper()
	c := dial(t, s)
	a := ask(t, c, "AuthenticationRequest", fmt.Sprintf(`"pluginName":%q,"pluginDeveloper":"d","authenticationToken":%q`, name, getToken(t, c)))
	if a.Data["authenticated"] != true {
		t.Fatal(a)
	}
	return c
}

// items は、一覧にあるアイテムを、IDごとに返す。
func items(t *testing.T, c *websocket.Conn) map[string]object {
	t.Helper()
	m := map[string]object{}
	for _, it := range ask(t, c, itemsType, inScene).Data["itemInstancesInScene"].([]any) {
		m[it.(object)["instanceID"].(string)] = it.(object)
	}
	return m
}

// put は、アイテムを置いて、そのIDを返す。
func put(t *testing.T, c *websocket.Conn, data string) string {
	t.Helper()
	a := ask(t, c, itemLoadType, data)
	id, _ := a.Data["instanceID"].(string)
	if a.MessageType != "ItemLoadResponse" || len(id) != 32 || len(a.Data) != 2 {
		t.Fatalf("got %+v", a)
	}
	return id
}

func wantIDs(t *testing.T, c *websocket.Conn, want ...string) {
	t.Helper()
	got := items(t, c)
	ok := len(got) == len(want)
	for _, id := range want {
		ok = ok && got[id] != nil
	}
	if !ok {
		t.Errorf("置かれているアイテム = %v, want %v", got, want)
	}
}

func TestR7_30_ItemDetails(t *testing.T) {
	_, c := props(t)
	got := items(t, c)
	for id, want := range map[string]string{
		"i1": `{"fileName":"pudding","instanceID":"i1","order":1,"type":"Live2D","censored":false,"flipped":false,"locked":false,"smoothing":0,
			"framerate":0,"frameCount":-1,"currentFrame":-1,"pinnedToModel":false,"pinnedModelID":"","pinnedArtMeshID":"","groupName":"",
			"sceneName":"","fromWorkshop":false}`,
		"i2": `{"fileName":"fly.gif","instanceID":"i2","order":2,"type":"GIF","censored":true,"flipped":false,"locked":false,"smoothing":0.25,
			"framerate":15,"frameCount":7,"currentFrame":3,"pinnedToModel":false,"pinnedModelID":"","pinnedArtMeshID":"","groupName":"g",
			"sceneName":"s","fromWorkshop":true}`,
	} {
		var w object
		if err := json.Unmarshal([]byte(want), &w); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[id], w) {
			t.Errorf("got  %v\nwant %v", got[id], w)
		}
	}
}

func TestR7_29_Files(t *testing.T) {
	s, c := props(t)
	files := func(want string) {
		t.Helper()
		wantData(t, ask(t, c, itemsType, `"includeAvailableItemFiles":true`), "ItemListResponse", `{"itemsInSceneCount":2,"totalItemsAllowedCount":60,
			"canLoadItemsRightNow":true,"availableSpots":[],"itemInstancesInScene":[],"availableItemFiles":[`+want+`]}`)
	}
	files(`{"fileName":"hat.png","type":"PNG","loadedCount":0},{"fileName":"pudding","type":"Live2D","loadedCount":1}`)

	var spots []any
	for i := -30; i <= 30; i++ { // 公式の例では、0と、埋まっている順番がない
		if i < 0 || i > 2 {
			spots = append(spots, float64(i))
		}
	}
	if got := ask(t, c, itemsType, `"includeAvailableSpots":true`).Data["availableSpots"]; !reflect.DeepEqual(got, any(spots)) {
		t.Errorf("空いている順番 = %v", got)
	}

	wantError(t, ask(t, c, itemLoadType, `"fileName":"none.png"`), 751)
	wantError(t, ask(t, c, itemLoadType, `"fileName":"HAT.png"`), 751)
	wantError(t, ask(t, c, itemLoadType, ""), 750)
	wantIDs(t, c, "i1", "i2")
	s.SetItemFiles()
	files("")
	wantError(t, ask(t, c, itemLoadType, `"fileName":"hat.png"`), 751)
}

func TestR7_30_Load(t *testing.T) {
	s, c := props(t)
	id := put(t, c, `"fileName":"hat.png","order":7,"smoothing":0.5,"censored":true,"flipped":true,"locked":true`)
	want := object{"fileName": "hat.png", "instanceID": id, "order": 7.0, "type": "PNG", "censored": true, "flipped": true, "locked": true,
		"smoothing": 0.5, "framerate": -1.0, "frameCount": -1.0, "currentFrame": -1.0, "pinnedToModel": false, "pinnedModelID": "",
		"pinnedArtMeshID": "", "groupName": "", "sceneName": "", "fromWorkshop": false}
	if got := items(t, c)[id]; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}

	order := func(data string, want float64) string {
		t.Helper()
		id := put(t, c, `"fileName":"hat.png"`+data)
		if got := items(t, c)[id]["order"]; got != want {
			t.Errorf("%s: 順番 = %v, want %v", data, got, want)
		}
		return id
	}
	order("", 3) // 1と2は埋まっている
	order(`,"order":7`, 8)
	order(`,"order":29`, 29)
	order(`,"order":29`, 30)
	order(`,"order":30,"failIfOrderTaken":false`, 28) // 上が満杯なら、下を探す
	order(`,"order":-30,"failIfOrderTaken":true`, -30)
	wantError(t, ask(t, c, itemLoadType, `"fileName":"hat.png","order":7,"failIfOrderTaken":true`), 756)
	order(`,"failIfOrderTaken":true`, 4) // 順番を求めていない
	for _, n := range []string{"0", "31", "-31"} {
		wantError(t, ask(t, c, itemLoadType, `"fileName":"hat.png","order":`+n), 755)
	}
	if got := items(t, c); len(got) != 10 {
		t.Errorf("失敗したのに置かれた: %d個", len(got))
	}
	s.SetItems()
	order("", 1)
	for i := 1; i < 60; i++ {
		put(t, c, `"fileName":"hat.png"`)
	}
	wantError(t, ask(t, c, itemLoadType, `"fileName":"hat.png"`), 754) // 空いている順番がない

	s.SetItems(Item{ID: "jpg", Type: "JPG"})
	if got := items(t, c)["jpg"]["framerate"]; got != -1.0 {
		t.Errorf("JPGのコマ数 = %v", got)
	}
}

func TestR7_30_Unload(t *testing.T) {
	s, c := props(t)
	other := login(t, s, "Other")
	mine, mine2 := put(t, c, `"fileName":"hat.png"`), put(t, c, `"fileName":"hat.png"`)
	theirs := put(t, other, `"fileName":"hat.png","unloadWhenPluginDisconnects":true`)
	unload := func(data string, want ...string) {
		t.Helper()
		a := ask(t, c, itemUnloadType, data)
		got := []string{}
		for _, it := range a.Data["unloadedItems"].([]any) {
			got = append(got, it.(object)["instanceID"].(string)+" "+it.(object)["fileName"].(string))
		}
		if a.MessageType != "ItemUnloadResponse" || strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: 消したもの = %v, want %v", data, got, want)
		}
	}
	unload(`"instanceIDs":["none"]`)
	unload(`"instanceIDs":["i1","` + theirs + `"],"allowUnloadingItemsLoadedByUserOrOtherPlugins":false`) // 自分のものではない
	unload(`"fileNames":["pudding"]`)
	unload(`"instanceIDs":["`+mine+`"]`, mine+" hat.png")
	unload(`"unloadAllLoadedByThisPlugin":true,"allowUnloadingItemsLoadedByUserOrOtherPlugins":true`, mine2+" hat.png")
	wantIDs(t, c, "i1", "i2", theirs)
	unload(`"instanceIDs":["i2"],"fileNames":["hat.png"],"allowUnloadingItemsLoadedByUserOrOtherPlugins":true`, "i2 fly.gif", theirs+" hat.png")
	unload(`"unloadAllInScene":true`, "i1 pudding")
	wantIDs(t, c)
}

func TestR7_30_UnloadOnDisconnect(t *testing.T) {
	for name, cut := range map[string]func(*Server, *websocket.Conn){
		"利用者が切る":     func(_ *Server, c *websocket.Conn) { c.CloseNow() },
		"Disconnect": func(s *Server, _ *websocket.Conn) { s.Disconnect() },
	} {
		t.Run(name, func(t *testing.T) {
			s, c := props(t)
			put(t, c, `"fileName":"hat.png","unloadWhenPluginDisconnects":true`)
			stay, omitted := put(t, c, `"fileName":"hat.png","unloadWhenPluginDisconnects":false`), put(t, c, `"fileName":"hat.png"`)
			cut(s, c)
			viewer := login(t, s, "My Cool Plugin") // 同じプラグインの、別の接続
			for deadline := time.Now().Add(5 * time.Second); len(items(t, viewer)) > 4 && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
			wantIDs(t, viewer, "i1", "i2", stay, omitted)
			ask(t, viewer, itemUnloadType, `"unloadAllLoadedByThisPlugin":true`) // つなぎ直しても、自分のもの
			wantIDs(t, viewer, "i1", "i2")
		})
	}
	t.Run("ほかの接続が切れても残る", func(t *testing.T) {
		s, c := props(t)
		id := put(t, c, `"fileName":"hat.png","unloadWhenPluginDisconnects":true`)
		other := login(t, s, "Other")
		gone := put(t, other, `"fileName":"hat.png","unloadWhenPluginDisconnects":true`)
		other.CloseNow()
		for deadline := time.Now().Add(5 * time.Second); items(t, c)[gone] != nil && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		wantIDs(t, c, "i1", "i2", id)
	})
}

func TestR7_29_R7_33_SetCopies(t *testing.T) {
	s, c := props(t)
	files, names := []ItemFile{{Name: "a.png", Type: "PNG"}}, []string{"Eye"}
	s.SetItemFiles(files...)
	s.AnswerSelection(names...)
	files[0].Name, names[0] = "b.png", "Hair_1"
	put(t, c, `"fileName":"a.png"`)
	if got := ask(t, c, selectionType, "").Data["activeArtMeshes"]; !reflect.DeepEqual(got, []any{"Eye"}) {
		t.Errorf("選んだもの = %v", got)
	}
}

func TestR7_30_R7_32_Move(t *testing.T) {
	_, c := props(t)
	move := func(list, want string) {
		t.Helper()
		wantData(t, ask(t, c, itemMoveType, `"itemsToMove":[`+list+`]`), "ItemMoveResponse", `{"movedItems":[`+want+`]}`)
	}
	const ok = `"success":true,"errorID":-1}`
	move(`{"itemInstanceID":"i1",`+unchanged+`,"order":5,"setFlip":true,"flip":true},{"itemInstanceID":"none",`+unchanged+`,"order":-1000},
		{"itemInstanceID":"i2",`+unchanged+`,"order":-1000,"setFlip":false,"flip":true}`,
		`{"itemInstanceID":"i1",`+ok+`,{"itemInstanceID":"none","success":false,"errorID":900},{"itemInstanceID":"i2",`+ok)
	got := items(t, c)
	if got["i1"]["order"] != 5.0 || got["i1"]["flipped"] != true || got["i2"]["order"] != 2.0 || got["i2"]["flipped"] != false {
		t.Errorf("got %v", got)
	}
	move(`{"itemInstanceID":"i1",`+unchanged+`,"order":2,"setFlip":true,"flip":false}`, `{"itemInstanceID":"i1","success":false,"errorID":902}`)
	move(`{"itemInstanceID":"i1",`+unchanged+`,"order":31}`, `{"itemInstanceID":"i1","success":false,"errorID":902}`)
	if got := items(t, c)["i1"]; got["order"] != 5.0 || got["flipped"] != true {
		t.Errorf("失敗したのに変わった: %v", got)
	}
	move(`{"itemInstanceID":"i1",`+unchanged+`,"order":5,"setFlip":true,"flip":false}`, `{"itemInstanceID":"i1",`+ok) // 今と同じ順番
	if got := items(t, c)["i1"]; got["order"] != 5.0 || got["flipped"] != false {
		t.Errorf("got %v", got)
	}

	var list, want []string
	for i := range 65 {
		list = append(list, fmt.Sprintf(`{"itemInstanceID":"%d"}`, i))
		want = append(want, fmt.Sprintf(`{"itemInstanceID":"%d","success":false,"errorID":900}`, i))
	}
	move(strings.Join(list, ","), strings.Join(want[:64], ",")) // 65個目からは無視される
}

func TestR7_30_R7_32_Control(t *testing.T) {
	_, c := props(t)
	hat := put(t, c, `"fileName":"hat.png"`)
	const look = `,"brightness":0.5,"opacity":1,"framerate":-1,"frame":-1`
	control := func(id, data, want string) {
		t.Helper()
		wantData(t, ask(t, c, itemControlType, `"itemInstanceID":"`+id+`"`+data), "ItemAnimationControlResponse", want)
	}
	control(hat, look, `{"frame":-1,"animationPlaying":false}`)
	control("i2", look, `{"frame":3,"animationPlaying":true}`)
	control("i2", `,"framerate":12,"frame":0,"setAnimationPlayState":true,"animationPlayState":false`, `{"frame":0,"animationPlaying":false}`)
	control("i2", `,"framerate":-1,"frame":6,"setAnimationPlayState":false,"animationPlayState":true`, `{"frame":6,"animationPlaying":false}`)
	if got := items(t, c)["i2"]; got["framerate"] != 12.0 || got["currentFrame"] != 6.0 {
		t.Errorf("got %v", got)
	}
	wantError(t, ask(t, c, itemControlType, `"itemInstanceID":"none"`+look), 850)
	wantError(t, ask(t, c, itemControlType, `"itemInstanceID":"i1"`+look), 851)
	for _, data := range []string{`,"framerate":1,"frame":-1`, `,"framerate":-1,"frame":0`, `,"framerate":-1,"frame":-1,"setAnimationPlayState":true`,
		`,"framerate":-1,"frame":-1,"setAutoStopFrames":true`} {
		wantError(t, ask(t, c, itemControlType, `"itemInstanceID":"`+hat+`"`+data), 854)
	}
}

// GIFとコマのフォルダは、ファイルから置いても操作できる。
func TestR7_30_ControlLoaded(t *testing.T) {
	s, c := props(t)
	s.SetItemFiles(ItemFile{Name: "a.gif", Type: "GIF", FrameCount: 4}, ItemFile{Name: "frames", Type: "AnimationFolder"})
	gif, folder := put(t, c, `"fileName":"a.gif"`), put(t, c, `"fileName":"frames"`)
	wantData(t, ask(t, c, itemControlType, `"itemInstanceID":"`+gif+`","frame":2,"setAnimationPlayState":true,"animationPlayState":false`),
		"ItemAnimationControlResponse", `{"frame":2,"animationPlaying":false}`)
	if got := items(t, c)[gif]; got["frameCount"] != 4.0 || got["currentFrame"] != 2.0 {
		t.Errorf("got %v", got)
	}
	wantData(t, ask(t, c, itemControlType, `"itemInstanceID":"`+folder+`","setAnimationPlayState":true,"animationPlayState":false`),
		"ItemAnimationControlResponse", `{"frame":0,"animationPlaying":false}`)
}

func TestR7_30_R7_32_Pin(t *testing.T) {
	s, c := props(t)
	pin := func(info string) answer {
		return ask(t, c, itemPinType, `"pin":true,"itemInstanceID":"i1","angleRelativeTo":"RelativeToWorld","sizeRelativeTo":"RelativeToWorld",
			"vertexPinType":"Center","pinInfo":{`+info+`"angle":0,"size":0.3}`)
	}
	pinned := func(yes bool, model, mesh string) {
		t.Helper()
		if got := items(t, c)["i1"]; got["pinnedToModel"] != yes || got["pinnedModelID"] != model || got["pinnedArtMeshID"] != mesh {
			t.Errorf("got %v", got)
		}
	}
	wantData(t, pin(`"modelID":"m1","artMeshID":"Eye",`), "ItemPinResponse", `{"isPinned":true,"itemInstanceID":"i1","itemFileName":"pudding"}`)
	pinned(true, "m1", "Eye")
	wantError(t, pin(`"modelID":"m2","artMeshID":"Eye",`), 1052)
	wantError(t, pin(`"modelID":"","artMeshID":"none",`), 1053)
	pinned(true, "m1", "Eye")
	wantData(t, ask(t, c, itemPinType, `"pin":false,"itemInstanceID":"i1"`), "ItemPinResponse", `{"isPinned":false,"itemInstanceID":"i1","itemFileName":"pudding"}`)
	pinned(false, "", "")
	pin("")
	if got := items(t, c)["i1"]; got["pinnedToModel"] != true || got["pinnedArtMeshID"] == "" { // どれが選ばれるかは決めない
		t.Errorf("got %v", got)
	}
	wantError(t, ask(t, c, itemPinType, `"pin":true,"itemInstanceID":"none"`), 1050)
	wantError(t, ask(t, c, itemPinType, `"pin":false,"itemInstanceID":"none"`), 1050)
	s.SetModels()
	wantError(t, pin(""), 1052)
}

func TestR7_32_Sort(t *testing.T) {
	s, c := props(t)
	sort := func(front, frontID, back, backID string) answer {
		return ask(t, c, itemSortType, fmt.Sprintf(`"itemInstanceID":"i1","frontOn":true,"backOn":true,"setSplitPoint":"Unchanged","setFrontOrder":%q,
			"setBackOrder":%q,"splitAt":"","withinModelOrderFront":%q,"withinModelOrderBack":%q`, front, back, frontID, backID))
	}
	want := func(a answer, front, back bool) {
		t.Helper()
		wantData(t, a, "ItemSortResponse", fmt.Sprintf(`{"itemInstanceID":"i1","modelLoaded":true,"modelID":"m1","modelName":"Akari",
			"loadedModelHadRequestedFrontLayer":%v,"loadedModelHadRequestedBackLayer":%v}`, front, back))
	}
	want(sort("UseArtMeshID", "Eye", "UseArtMeshID", "none"), true, false)
	want(sort("UseArtMeshID", "none", "UseArtMeshID", "Eye"), false, true)
	want(sort("Unchanged", "Eye", "Unchanged", "Eye"), false, false)
	wantError(t, ask(t, c, itemSortType, `"itemInstanceID":"none","setSplitPoint":"Unchanged","setFrontOrder":"Unchanged","setBackOrder":"Unchanged"`), 1250)
	want(sort("UseSpecialID", "FullyInFront", "Unchanged", ""), true, false)
	want(sort("Unchanged", "", "UseSpecialID", "FullyInBack"), false, false) // 実機の1.35.10と同じ
	wantError(t, sort("Wrong", "", "Unchanged", ""), 1251)
	wantError(t, sort("UseSpecialID", "Wrong", "Unchanged", ""), 1252)
	wantError(t, sort("Unchanged", "", "UseSpecialID", "FullyInFront"), 1253)
	s.SetModels()
	wantData(t, sort("UseArtMeshID", "Eye", "UseArtMeshID", "Eye"), "ItemSortResponse", `{"itemInstanceID":"i1","modelLoaded":false,"modelID":"",
		"modelName":"","loadedModelHadRequestedFrontLayer":false,"loadedModelHadRequestedBackLayer":false}`)
}

func TestR7_31_Requests(t *testing.T) {
	s, c := props(t)
	sent := []struct{ typ, data string }{
		{itemLoadType, `"fileName":"hat.png","positionX":0.5,"later":true`},
		{itemMoveType, `"itemsToMove":[{"itemInstanceID":"i1","positionX":0},{"itemInstanceID":"none"}]`},
		{itemControlType, `"itemInstanceID":"i2","brightness":0,"opacity":-1,"framerate":-1,"frame":-1`},
		{itemPinType, `"pin":false,"itemInstanceID":"i1"`},
		{itemSortType, `"itemInstanceID":"i1","setSplitPoint":"Unchanged","setFrontOrder":"Unchanged","setBackOrder":"Unchanged"`},
		{itemUnloadType, `"instanceIDs":["none"]`},
	}
	for _, r := range sent {
		if a := ask(t, c, r.typ, r.data); a.MessageType == "APIError" {
			t.Errorf("%s: %+v", r.typ, a)
		}
		// 失敗した要求と、一覧は残らない。
		ask(t, c, itemsType, inScene)
		wantError(t, ask(t, c, itemPinType, `"itemInstanceID":"none"`), 1050)
	}
	s.Respond(itemMoveType, object{"movedItems": []object{}})
	ask(t, c, itemMoveType, `"itemsToMove":[]`)
	for range 2 {
		got := s.ItemRequests()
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
}

func TestR7_33_Permission(t *testing.T) {
	s, c := props(t)
	list := func(images bool) string {
		return fmt.Sprintf(`"permissions":[{"name":"LoadCustomImagesAsItems","granted":%v},{"name":"ControlNDISettings","granted":false}]}`, images)
	}
	const image = `"fileName":"my-badge.png","customDataBase64":"iVBORw0KGgo="`
	request := func(c *websocket.Conn, name, want string) {
		t.Helper()
		wantData(t, ask(t, c, permissionType, `"requestedPermission":"`+name+`"`), "PermissionResponse", want)
	}
	request(c, "", `{"grantSuccess":false,"requestedPermission":"",`+list(false))
	wantError(t, ask(t, c, itemLoadType, image), 9)
	s.AnswerPermission(false)
	request(c, loadImages, `{"grantSuccess":false,"requestedPermission":"LoadCustomImagesAsItems",`+list(false))
	wantError(t, ask(t, c, itemLoadType, image), 9)
	wantError(t, ask(t, c, permissionType, `"requestedPermission":"none"`), 1100)
	wantIDs(t, c, "i1", "i2")

	s.AnswerPermission(true)
	request(c, loadImages, `{"grantSuccess":true,"requestedPermission":"LoadCustomImagesAsItems",`+list(true))
	s.AnswerPermission(false) // 一度許可すれば、もう尋ねない
	request(c, loadImages, `{"grantSuccess":true,"requestedPermission":"LoadCustomImagesAsItems",`+list(true))
	request(c, "", `{"grantSuccess":false,"requestedPermission":"",`+list(true))
	a := ask(t, c, itemLoadType, image)
	name, _ := a.Data["fileName"].(string)
	if !strings.HasPrefix(name, "api_temp_item_") || !strings.HasSuffix(name, "_my-badge.png") {
		t.Errorf("got %+v", a)
	}
	if got := items(t, c)[a.Data["instanceID"].(string)]; got["type"] != "PNG" || got["fileName"] != name {
		t.Errorf("got %v", got)
	}
	put(t, c, `"fileName":"`+name+`"`) // 付いた名前で、もう一度置ける

	// 許可は、プラグインごと。
	other := login(t, s, "Other")
	wantError(t, ask(t, other, itemLoadType, image), 9)
}

func TestR7_33_PermissionByDefault(t *testing.T) {
	_, c := props(t)
	if a := ask(t, c, permissionType, `"requestedPermission":"ControlNDISettings"`); a.Data["grantSuccess"] != true {
		t.Errorf("got %+v", a)
	}
}

func TestR7_33_Selection(t *testing.T) {
	s, c := props(t)
	want := func(data string, success bool, active, inactive string) {
		t.Helper()
		wantData(t, ask(t, c, selectionType, data), "ArtMeshSelectionResponse",
			fmt.Sprintf(`{"success":%v,"activeArtMeshes":[%s],"inactiveArtMeshes":[%s]}`, success, active, inactive))
	}
	want(`"requestedArtMeshCount":0`, true, `"Hair_1"`, `"hair_2","Eye"`)
	want(`"requestedArtMeshCount":2`, true, `"Hair_1","hair_2"`, `"Eye"`)
	want("", true, `"Hair_1"`, `"hair_2","Eye"`)
	s.AnswerSelection("Eye", "Hair_1")
	want(`"requestedArtMeshCount":2`, true, `"Hair_1","Eye"`, `"hair_2"`)
	s.CancelSelection()
	want(`"requestedArtMeshCount":2,"activeArtMeshes":["Eye"]`, false, "", `"Hair_1","hair_2","Eye"`)
	s.AnswerSelection()
	want(`"requestedArtMeshCount":1`, true, `"Hair_1"`, `"hair_2","Eye"`)

	// 本物では、数が合うまで決定できない。応答せず、次の要求には答える。
	unanswered := func(data string) {
		t.Helper()
		write(t, c, "unanswered", selectionType, data)
		if a := ask(t, c, currentType, ""); a.MessageType != "CurrentModelResponse" {
			t.Errorf("%s: 応答した: %+v", data, a)
		}
	}
	want(`"requestedArtMeshCount":-1`, true, `"Hair_1"`, `"hair_2","Eye"`)
	unanswered(`"requestedArtMeshCount":4`)
	s.AnswerSelection("Eye", "Hair_1")
	unanswered(`"requestedArtMeshCount":1`)
	unanswered(`"requestedArtMeshCount":3`)
	want(`"requestedArtMeshCount":0`, true, `"Hair_1","Eye"`, `"hair_2"`)
	s.AnswerSelection("none")
	unanswered("")
	wantError(t, ask(t, c, selectionType, `"activeArtMeshes":["Eye","none"]`), 1002)
	s.SetModels()
	wantError(t, ask(t, c, selectionType, ""), 1000)
}

func TestR7_34_NotAuthenticated(t *testing.T) {
	s, _ := props(t)
	c := dial(t, s)
	for typ, data := range map[string]string{itemLoadType: `"fileName":"hat.png"`, itemUnloadType: `"unloadAllInScene":true`,
		itemMoveType: `"itemsToMove":[{"itemInstanceID":"i1","setFlip":true,"flip":true}]`, itemControlType: `"itemInstanceID":"i2","frame":0`,
		itemPinType: `"pin":false,"itemInstanceID":"i1"`, itemSortType: `"itemInstanceID":"i1"`,
		permissionType: `"requestedPermission":"LoadCustomImagesAsItems"`, selectionType: ""} {
		wantError(t, ask(t, c, typ, data), 8)
	}
	if got := s.ItemRequests(); len(got) != 0 {
		t.Errorf("認証していないのに残った: %v", got)
	}
	wantIDs(t, login(t, s, "a"), "i1", "i2")
}

func TestQ2_ConcurrentItems(t *testing.T) {
	s, _ := props(t)
	var wg sync.WaitGroup
	for i := range 4 {
		c := login(t, s, fmt.Sprint(i))
		wg.Go(func() {
			for range 20 {
				ask(t, c, itemLoadType, `"fileName":"hat.png","unloadWhenPluginDisconnects":true`)
				ask(t, c, itemUnloadType, `"unloadAllLoadedByThisPlugin":true`)
				ask(t, c, permissionType, `"requestedPermission":"LoadCustomImagesAsItems"`)
				ask(t, c, selectionType, "")
			}
		})
		wg.Go(func() {
			for range 500 {
				s.SetItemFiles(ItemFile{Name: "hat.png", Type: "PNG"})
				s.AnswerPermission(i%2 == 0)
				s.AnswerSelection("Eye")
				s.CancelSelection()
				s.ItemRequests()
			}
		})
	}
	wg.Wait()
	if got := len(s.ItemRequests()); got != 4*20*2 {
		t.Errorf("記録 = %d件", got)
	}
}
