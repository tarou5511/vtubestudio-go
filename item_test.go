package vts

import (
	"encoding/base64"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestR11_1_R11_3_R11_5_Items(t *testing.T) {
	// 公式の例から、1件ごとの項目を減らし、知らない種類を足したもの。
	m := exchange(t, "ItemListResponse", `{
		"itemsInSceneCount": 3, "totalItemsAllowedCount": 60, "canLoadItemsRightNow": true, "availableSpots": [],
		"itemInstancesInScene": [
			{"fileName": "Ribbon (@denchisoft)", "instanceID": "18de53dc47154b00afdd382a6ebd2194", "order": 1,
			 "type": "Live2D", "framerate": 0.0, "pinnedToModel": true},
			{"fileName": "akari_fly (@walfieee)", "instanceID": "716cddf2e12a438ab5da05bbbf8b341c", "order": 2,
			 "type": "AnimationFolder", "framerate": 15.0, "pinnedToModel": false},
			{"fileName": "x", "instanceID": "y", "type": "BrandNew"}
		],
		"availableItemFiles": []
	}`, func(c *Client) {
		got, err := c.Items(t.Context())
		want := []Item{
			{ID: "18de53dc47154b00afdd382a6ebd2194", FileName: "Ribbon (@denchisoft)", Type: "Live2D", Order: 1, Pinned: true},
			{ID: "716cddf2e12a438ab5da05bbbf8b341c", FileName: "akari_fly (@walfieee)", Type: "AnimationFolder", Order: 2, FrameRate: 15},
			{ID: "y", FileName: "x", Type: "BrandNew"},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	want := map[string]any{"includeAvailableSpots": false, "includeItemInstancesInScene": true, "includeAvailableItemFiles": false}
	if m["messageType"] != "ItemListRequest" || !reflect.DeepEqual(m["data"], any(want)) {
		t.Errorf("送った要求: %v", m)
	}
}

func TestR11_2_NoItems(t *testing.T) {
	got, err := respond(t, "ItemListResponse", `{"itemsInSceneCount":0,"itemInstancesInScene":[]}`).Items(t.Context())
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestR11_4_MissingFields(t *testing.T) {
	for _, data := range []string{
		`{"itemsInSceneCount":0}`,
		`{"itemInstancesInScene":null}`,
		`{"itemInstancesInScene":[{"instanceID":"a","fileName":"f","type":5}]}`,
		`{"itemInstancesInScene":[{"instanceID":"a","type":"Live2D"}]}`,
		`{"itemInstancesInScene":[{"instanceID":"a","fileName":"f"},{"fileName":"f","type":"Live2D"}]}`,
		`null`,
	} {
		t.Run(data, func(t *testing.T) {
			got, err := respond(t, "ItemListResponse", data).Items(t.Context())
			if !errors.Is(err, ErrUnexpectedResponse) || got != nil {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

const itemsInScene = `{"itemsInSceneCount":2,"totalItemsAllowedCount":60,"canLoadItemsRightNow":true,"availableSpots":[],"itemInstancesInScene":[
	{"fileName":"Ribbon (@denchisoft)","instanceID":"18de53dc47154b00afdd382a6ebd2194","order":1,"type":"Live2D","censored":false,
	 "flipped":false,"locked":false,"smoothing":0.0,"framerate":0.0,"frameCount":-1,"currentFrame":-1,"pinnedToModel":true,
	 "pinnedModelID":"47c71722c5304a039b0570b60a189875","pinnedArtMeshID":"D_FACE_00","groupName":"","sceneName":"","fromWorkshop":false},
	{"fileName":"b.gif","instanceID":"716cddf2e12a438ab5da05bbbf8b341c","order":2,"type":"GIF","censored":false,
	 "flipped":true,"locked":false,"smoothing":0.25,"framerate":15.0,"frameCount":7,"currentFrame":3,"pinnedToModel":false,
	 "pinnedModelID":"","pinnedArtMeshID":"","groupName":"g","sceneName":"s","fromWorkshop":true}]}`

func TestR25_1_ItemDetails(t *testing.T) {
	want := []Item{
		{ID: "18de53dc47154b00afdd382a6ebd2194", FileName: "Ribbon (@denchisoft)", Type: "Live2D", Order: 1, FrameCount: -1, Frame: -1,
			Pinned: true, PinnedModelID: "47c71722c5304a039b0570b60a189875", PinnedArtMesh: "D_FACE_00"},
		{ID: "716cddf2e12a438ab5da05bbbf8b341c", FileName: "b.gif", Type: "GIF", Order: 2, Flipped: true, Smoothing: 0.25,
			FrameRate: 15, FrameCount: 7, Frame: 3, GroupName: "g", SceneName: "s", FromWorkshop: true},
	}
	got, err := respond(t, "ItemListResponse", itemsInScene).Items(t.Context())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
	eachResponseField(t, "ItemListResponse", itemsInScene,
		[]string{"itemInstancesInScene", "itemInstancesInScene.instanceID", "itemInstancesInScene.fileName"},
		func(c *Client) error { _, err := c.Items(t.Context()); return err })

	type list struct{ Items []Item } // eachBool が項目をたどれるようにする
	eachBool(t, itemsInScene, map[string]string{"canLoadItemsRightNow": "", "itemInstancesInScene.censored": "Items.Censored",
		"itemInstancesInScene.flipped": "Items.Flipped", "itemInstancesInScene.locked": "Items.Locked",
		"itemInstancesInScene.pinnedToModel": "Items.Pinned", "itemInstancesInScene.fromWorkshop": "Items.FromWorkshop"},
		list{want}, func(data string) (any, error) {
			items, err := respond(t, "ItemListResponse", data).Items(t.Context())
			return list{items}, err
		})
}

func TestR25_2_R25_4_ItemFiles(t *testing.T) {
	const response = `{"itemsInSceneCount":2,"itemInstancesInScene":[],"availableItemFiles":[
		{"fileName":"Ribbon (@denchisoft)","type":"Live2D","loadedCount":1},{"fileName":"b_woozy (@denchisoft).png","type":"BrandNew","loadedCount":0}]}`
	wantRequest(t, "ItemListRequest", response,
		object{"includeAvailableSpots": false, "includeItemInstancesInScene": false, "includeAvailableItemFiles": true}, func(c *Client) error {
			got, err := c.ItemFiles(t.Context())
			if !reflect.DeepEqual(got, []ItemFile{{"Ribbon (@denchisoft)", "Live2D", 1}, {"b_woozy (@denchisoft).png", "BrandNew", 0}}) {
				t.Errorf("got %+v", got)
			}
			return err
		})
	eachResponseField(t, "ItemListResponse", response, []string{"availableItemFiles", "availableItemFiles.fileName"},
		func(c *Client) error { _, err := c.ItemFiles(t.Context()); return err })
}

func TestR25_3_R25_4_ItemSlots(t *testing.T) {
	const response = `{"itemsInSceneCount":2,"totalItemsAllowedCount":60,"canLoadItemsRightNow":true,"availableSpots":[-2,-1,3],"itemInstancesInScene":[]}`
	wantRequest(t, "ItemListRequest", response,
		object{"includeAvailableSpots": true, "includeItemInstancesInScene": false, "includeAvailableItemFiles": false}, func(c *Client) error {
			got, err := c.ItemSlots(t.Context())
			if !reflect.DeepEqual(got, ItemSlots{CanLoad: true, Count: 2, Max: 60, FreeOrders: []int{-2, -1, 3}}) {
				t.Errorf("got %+v", got)
			}
			return err
		})
	if got, err := respond(t, "ItemListResponse", `{"canLoadItemsRightNow":false,"availableSpots":[]}`).ItemSlots(t.Context()); err != nil || got.CanLoad {
		t.Errorf("置けないとき: %+v, %v", got, err)
	}
	eachResponseField(t, "ItemListResponse", response, []string{"canLoadItemsRightNow", "availableSpots"},
		func(c *Client) error { _, err := c.ItemSlots(t.Context()); return err })
}

const itemLoaded = `{"instanceID":"SomeUniqueItemInstanceId","fileName":"some_item_name.jpg"}`

// loadData は、何も指定しないときに送る data に、more を足したもの。
func loadData(more object) object {
	o := object{"fileName": "some_item_name.jpg", "failIfOrderTaken": false, "censored": false, "flipped": false, "locked": false,
		"unloadWhenPluginDisconnects": true}
	for k, v := range more {
		o[k] = v
	}
	return o
}

func TestR26_1_R26_2_R26_3_LoadItem(t *testing.T) {
	zero := 0.0
	for _, tt := range []struct {
		name string
		opts ItemOptions
		more object
	}{
		{"nothing", ItemOptions{}, nil},
		{"official example", ItemOptions{X: new(0.0), Y: new(0.5), Size: new(0.33), Rotation: new(90.0), Fade: new(500 * time.Millisecond),
			Order: new(4), Smoothing: new(0.0)},
			object{"positionX": 0.0, "positionY": 0.5, "size": 0.33, "rotation": 90.0, "fadeTime": 0.5, "order": 4.0, "smoothing": 0.0}},
		{"zeros", ItemOptions{X: &zero, Y: &zero, Size: &zero, Rotation: &zero, Smoothing: &zero, Fade: new(time.Duration(0)), Order: new(0)},
			object{"positionX": 0.0, "positionY": 0.0, "size": 0.0, "rotation": 0.0, "fadeTime": 0.0, "order": 0.0, "smoothing": 0.0}},
		{"fail if taken", ItemOptions{FailIfOrderTaken: true}, object{"failIfOrderTaken": true}},
		{"censored", ItemOptions{Censored: true}, object{"censored": true}},
		{"flipped", ItemOptions{Flipped: true}, object{"flipped": true}},
		{"locked", ItemOptions{Locked: true}, object{"locked": true}},
		{"keep", ItemOptions{KeepAfterDisconnect: true}, object{"unloadWhenPluginDisconnects": false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantRequest(t, "ItemLoadRequest", itemLoaded, loadData(tt.more), func(c *Client) error {
				got, err := c.LoadItem(t.Context(), "some_item_name.jpg", tt.opts)
				if got != (Item{ID: "SomeUniqueItemInstanceId", FileName: "some_item_name.jpg"}) {
					t.Errorf("got %+v", got)
				}
				return err
			})
		})
	}
	eachResponseField(t, "ItemLoadResponse", itemLoaded, []string{"instanceID", "fileName"}, func(c *Client) error {
		_, err := c.LoadItem(t.Context(), "a", ItemOptions{})
		_, err2 := c.LoadItemImage(t.Context(), ItemImage{Data: []byte{1}}, ItemOptions{})
		if (err == nil) != (err2 == nil) {
			t.Errorf("結果が違う: %v, %v", err, err2)
		}
		return err
	})
}

func TestR26_4_R26_5_LoadItemImage(t *testing.T) {
	data := []byte{0x89, 'P', 'N', 'G', 0, 0xff, 0xfe}
	for _, tt := range []struct {
		name      string
		image     ItemImage
		ask, skip bool
		timer     float64
	}{
		{"asks by default", ItemImage{}, true, true, -1},
		{"skip", ItemImage{SkipConfirm: true}, false, true, -1},
		{"always", ItemImage{AlwaysConfirm: true}, true, false, -1},
		{"10s", ItemImage{ConfirmTimeout: 10 * time.Second}, true, true, 10},
		{"rounded up", ItemImage{ConfirmTimeout: time.Second + 1}, true, true, 2},
		{"negative", ItemImage{ConfirmTimeout: -5 * time.Second}, true, true, -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.image.FileName, tt.image.Data = "some_item_name.jpg", data
			want := loadData(object{"size": 0.5, "customDataBase64": base64.StdEncoding.EncodeToString(data), "customDataAskUserFirst": tt.ask,
				"customDataSkipAskingUserIfWhitelisted": tt.skip, "customDataAskTimer": tt.timer})
			wantRequest(t, "ItemLoadRequest", itemLoaded, want, func(c *Client) error {
				got, err := c.LoadItemImage(t.Context(), tt.image, ItemOptions{Size: new(0.5)})
				if got != (Item{ID: "SomeUniqueItemInstanceId", FileName: "some_item_name.jpg"}) {
					t.Errorf("got %+v", got)
				}
				return err
			})
		})
	}
	for _, empty := range [][]byte{nil, {}} {
		notSent(t, func(c *Client) error {
			_, err := c.LoadItemImage(t.Context(), ItemImage{FileName: "some-item.png", Data: empty}, ItemOptions{})
			return err
		})
	}
}

func TestR26_6_R26_7_R26_8_UnloadItems(t *testing.T) {
	const response = `{"unloadedItems":[{"instanceID":"SomeInstanceId","fileName":"SomeFileName"},{"instanceID":"b","fileName":"SomeFileName"}]}`
	base := func(more object) object {
		o := object{"unloadAllInScene": false, "unloadAllLoadedByThisPlugin": false, "allowUnloadingItemsLoadedByUserOrOtherPlugins": false}
		for k, v := range more {
			o[k] = v
		}
		return o
	}
	check := func(want object, call func(*Client) ([]Item, error)) {
		t.Helper()
		wantRequest(t, "ItemUnloadRequest", response, want, func(c *Client) error {
			got, err := call(c)
			if !reflect.DeepEqual(got, []Item{{ID: "SomeInstanceId", FileName: "SomeFileName"}, {ID: "b", FileName: "SomeFileName"}}) {
				t.Errorf("got %+v", got)
			}
			return err
		})
	}
	for _, tt := range []struct {
		match ItemMatch
		want  object
	}{
		{ItemMatch{Own: true}, object{"unloadAllLoadedByThisPlugin": true}},
		{ItemMatch{IDs: []string{"a", "b"}}, object{"instanceIDs": []any{"a", "b"}}},
		{ItemMatch{FileNames: []string{"f"}}, object{"fileNames": []any{"f"}}},
		{ItemMatch{Own: true, IDs: []string{"a"}, FileNames: []string{"f"}, IncludeOthers: true}, object{"unloadAllLoadedByThisPlugin": true,
			"allowUnloadingItemsLoadedByUserOrOtherPlugins": true, "instanceIDs": []any{"a"}, "fileNames": []any{"f"}}},
	} {
		check(base(tt.want), func(c *Client) ([]Item, error) { return c.UnloadItems(t.Context(), tt.match) })
	}
	check(base(object{"unloadAllInScene": true, "allowUnloadingItemsLoadedByUserOrOtherPlugins": true}),
		func(c *Client) ([]Item, error) { return c.UnloadAllItems(t.Context()) })

	for _, match := range []ItemMatch{{}, {IncludeOthers: true}, {IDs: []string{}, FileNames: []string{}}} {
		notSent(t, func(c *Client) error { _, err := c.UnloadItems(t.Context(), match); return err })
	}
	if got, err := respond(t, "ItemUnloadResponse", `{"unloadedItems":[]}`).UnloadItems(t.Context(), ItemMatch{Own: true}); err != nil || len(got) != 0 {
		t.Errorf("1つも消えない: %+v, %v", got, err)
	}
	for _, call := range []func(*Client) error{
		func(c *Client) error { _, err := c.UnloadItems(t.Context(), ItemMatch{Own: true}); return err },
		func(c *Client) error { _, err := c.UnloadAllItems(t.Context()); return err },
	} {
		eachResponseField(t, "ItemUnloadResponse", response, []string{"unloadedItems"}, call)
	}
}

func TestR26_9_NoLoadAfterReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if m["messageType"] != "ItemLoadRequest" {
					return false
				}
				reply(c, m.id(), "ItemLoadResponse", itemLoaded)
				return true
			}
		})
		if _, err := c.LoadItem(t.Context(), "a", ItemOptions{}); err != nil {
			t.Fatal(err)
		}
		w.cut()
		time.Sleep(time.Minute)
		wantState(t, c, false)
		wantState(t, c, true)
		if got := w.arrivals(2); !slices.Equal(got, []string{"Authentication"}) {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

func TestR26_10_NotANumber(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, opts := range []ItemOptions{{X: &v}, {Y: &v}, {Size: &v}, {Rotation: &v}, {Smoothing: &v}} {
			notSent(t, func(c *Client) error { _, err := c.LoadItem(t.Context(), "a", opts); return err })
		}
		for _, m := range []ItemMove{{X: &v}, {Y: &v}, {Size: &v}, {Rotation: &v}} {
			notSent(t, func(c *Client) error { _, err := c.MoveItems(t.Context(), m); return err })
		}
		for _, control := range []ItemControl{{Brightness: &v}, {Opacity: &v}, {FrameRate: &v}} {
			notSent(t, func(c *Client) error { _, err := c.ControlItem(t.Context(), "a", control); return err })
		}
		for _, pin := range []ItemPin{{Angle: v}, {Size: v}, {At: PinPosition{Weights: [3]float64{0, v, 0}}}} {
			notSent(t, func(c *Client) error { return c.PinItem(t.Context(), "a", pin) })
		}
	}
}
