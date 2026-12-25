package vts

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

const itemsMoved = `{"movedItems":[{"itemInstanceID":"ItemInstanceId","success":true,"errorID":-1},
	{"itemInstanceID":"SomeOther_ItemInstanceId","success":false,"errorID":900}]}`

func TestR27_1_R27_2_R27_3_MoveItems(t *testing.T) {
	// 公式の例。
	want := object{"itemsToMove": []any{
		object{"itemInstanceID": "ItemInstanceId", "timeInSeconds": 1.0, "fadeMode": "easeOut", "positionX": 0.2, "positionY": -0.8, "size": 0.6,
			"rotation": 180.0, "order": -1000.0, "setFlip": true, "flip": false, "userCanStop": true},
		object{"itemInstanceID": "SomeOther_ItemInstanceId", "timeInSeconds": 0.5, "fadeMode": "zip", "positionX": 1.0, "positionY": 1.0,
			"size": 0.3, "rotation": 0.0, "order": 25.0, "setFlip": false, "flip": false, "userCanStop": false},
	}}
	wantRequest(t, "ItemMoveRequest", itemsMoved, want, func(c *Client) error {
		got, err := c.MoveItems(t.Context(),
			ItemMove{ID: "ItemInstanceId", Duration: time.Second, Easing: EaseOut, X: new(0.2), Y: new(-0.8), Size: new(0.6), Rotation: new(180.0),
				Flip: new(false), UserCanStop: true},
			ItemMove{ID: "SomeOther_ItemInstanceId", Duration: 500 * time.Millisecond, Easing: EaseZip, X: new(1.0), Y: new(1.0), Size: new(0.3),
				Rotation: new(0.0), Order: new(25)})
		if len(got) != 2 || got[0] != (ItemMoveResult{ID: "ItemInstanceId"}) || got[1].ID != "SomeOther_ItemInstanceId" ||
			!errors.Is(got[1].Err, ErrItemNotFound) {
			t.Errorf("got %+v", got)
		}
		if api, ok := errors.AsType[*APIError](err); !ok || api.ID != 900 || !errors.Is(err, ErrItemNotFound) ||
			!strings.Contains(err.Error(), "SomeOther_ItemInstanceId") {
			t.Errorf("全体の失敗 = %v", err)
		}
		return nil
	})

	const none = -1000.0
	for _, tt := range []struct {
		move ItemMove
		more object
	}{
		{ItemMove{X: new(0.0)}, object{"positionX": 0.0}}, {ItemMove{Y: new(0.0)}, object{"positionY": 0.0}},
		{ItemMove{Size: new(0.0)}, object{"size": 0.0}}, {ItemMove{Rotation: new(-999.5)}, object{"rotation": -999.5}},
		{ItemMove{Order: new(0)}, object{"order": 0.0}}, {ItemMove{Flip: new(true)}, object{"setFlip": true, "flip": true}},
	} {
		item := object{"itemInstanceID": "", "timeInSeconds": 0.0, "fadeMode": "linear", "positionX": none, "positionY": none, "size": none,
			"rotation": none, "order": none, "setFlip": false, "flip": false, "userCanStop": false}
		for k, v := range tt.more {
			item[k] = v
		}
		wantRequest(t, "ItemMoveRequest", `{"movedItems":[{"itemInstanceID":"","success":true,"errorID":-1}]}`, object{"itemsToMove": []any{item}},
			func(c *Client) error { _, err := c.MoveItems(t.Context(), tt.move); return err })
	}
}

func TestQ1_TokenNotInMoveError(t *testing.T) {
	c := respond(t, "ItemMoveResponse", `{"movedItems":[{"itemInstanceID":"`+secret+`","success":false,"errorID":900}]}`)
	c.secrets.add(secret)
	_, err := c.MoveItems(t.Context(), ItemMove{ID: secret, X: new(0.0)})
	if !errors.Is(err, ErrItemNotFound) {
		t.Error(err)
	}
	noSecret(t, err)
}

func TestR27_1_Easing(t *testing.T) {
	for easing, want := range map[Easing]string{"": "linear", EaseLinear: "linear", EaseIn: "easeIn", EaseOut: "easeOut", EaseBoth: "easeBoth",
		EaseOvershoot: "overshoot", EaseZip: "zip"} {
		m := exchange(t, "ItemMoveResponse", `{"movedItems":[]}`, func(c *Client) {
			c.MoveItems(t.Context(), ItemMove{X: new(0.0), Easing: easing, Duration: 1500 * time.Microsecond})
		})
		item := m["data"].(object)["itemsToMove"].([]any)[0].(object)
		if item["fadeMode"] != want || item["timeInSeconds"] != 0.0015 {
			t.Errorf("%q: 送った動き方 = %v、時間 = %v", easing, item["fadeMode"], item["timeInSeconds"])
		}
	}
}

func TestR27_3_SeveralFailures(t *testing.T) {
	c := respond(t, "ItemMoveResponse", `{"movedItems":[{"itemInstanceID":"a","success":false,"errorID":902},
		{"itemInstanceID":"b","success":true,"errorID":-1},{"itemInstanceID":"c","success":false,"errorID":903}]}`)
	got, err := c.MoveItems(t.Context(), ItemMove{ID: "a", X: new(1.0)})
	if !errors.Is(err, ErrItemOrderTaken) || !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrItemNotFound) {
		t.Errorf("全体の失敗 = %v", err)
	}
	if len(got) != 3 || !errors.Is(got[0].Err, ErrItemOrderTaken) || got[1].Err != nil || !errors.Is(got[2].Err, ErrUnavailable) {
		t.Errorf("got %+v", got)
	}
}

func TestR27_1_R27_4_NumberOfItems(t *testing.T) {
	moves := func(n int) (list []ItemMove) {
		for i := range n {
			list = append(list, ItemMove{ID: fmt.Sprint(i), X: new(0.0)})
		}
		return list
	}
	for _, n := range []int{1, 64} {
		m := exchange(t, "ItemMoveResponse", `{"movedItems":[]}`, func(c *Client) {
			if _, err := c.MoveItems(t.Context(), moves(n)...); err != nil {
				t.Error(err)
			}
		})
		if got := len(m["data"].(object)["itemsToMove"].([]any)); got != n {
			t.Errorf("%d個を送った、%d個のはず", got, n)
		}
	}
	x := new(0.0)
	for _, list := range [][]ItemMove{
		nil, moves(65),
		{{ID: "a"}}, {{ID: "a", Duration: time.Second, Easing: EaseIn, UserCanStop: true}}, {{ID: "a", X: x}, {ID: "b"}},
		{{ID: "a", X: x}, {ID: "b", X: x}, {ID: "a", X: x}},
		{{X: new(-1000.0)}}, {{Y: new(-1000.0)}}, {{Size: new(-1000.0)}}, {{Rotation: new(-1000.0)}}, {{Order: new(-1000)}}, {{X: new(-1001.0)}},
	} {
		notSent(t, func(c *Client) error { _, err := c.MoveItems(t.Context(), list...); return err })
	}
}

const itemSorted = `{"itemInstanceID":"b616cf51fe3444729ccbf6ee54a14d1a","modelLoaded":true,"modelID":"d87b771d2902473bbaa0226d03ef4754",
	"modelName":"Akari","loadedModelHadRequestedFrontLayer":true,"loadedModelHadRequestedBackLayer":false}`

func TestR27_5_SortItem(t *testing.T) {
	data := func(more object) object {
		o := object{"itemInstanceID": "i", "frontOn": false, "backOn": false, "setSplitPoint": "Unchanged", "setFrontOrder": "Unchanged",
			"setBackOrder": "Unchanged", "splitAt": "", "withinModelOrderFront": "", "withinModelOrderBack": ""}
		for k, v := range more {
			o[k] = v
		}
		return o
	}
	result := ItemSortResult{ModelLoaded: true, ModelID: "d87b771d2902473bbaa0226d03ef4754", ModelName: "Akari", FrontFound: true}
	for _, tt := range []struct {
		sort ItemSort
		want object
	}{
		{ItemSort{Insert: true, InsertBack: true, SplitAt: "MyArtMeshIDInItemModel91", Front: ItemLayer{ArtMesh: "MyArtMeshIDInMainModel73"},
			Back: ItemLayer{FullyBehind: true}}, // 公式の例
			object{"frontOn": true, "backOn": true, "setSplitPoint": "UseArtMeshID", "setFrontOrder": "UseArtMeshID", "setBackOrder": "UseSpecialID",
				"splitAt": "MyArtMeshIDInItemModel91", "withinModelOrderFront": "MyArtMeshIDInMainModel73", "withinModelOrderBack": "FullyInBack"}},
		{ItemSort{}, nil},
		{ItemSort{Insert: true, Front: ItemLayer{FullyInFront: true}}, object{"frontOn": true, "setFrontOrder": "UseSpecialID", "withinModelOrderFront": "FullyInFront"}},
		{ItemSort{InsertBack: true, Back: ItemLayer{ArtMesh: "a"}}, object{"backOn": true, "setBackOrder": "UseArtMeshID", "withinModelOrderBack": "a"}},
	} {
		wantRequest(t, "ItemSortRequest", itemSorted, data(tt.want), func(c *Client) error {
			got, err := c.SortItem(t.Context(), "i", tt.sort)
			if got != result {
				t.Errorf("got %+v", got)
			}
			return err
		})
	}
	for _, layer := range []ItemLayer{{ArtMesh: "a", FullyBehind: true}, {ArtMesh: "a", FullyInFront: true}, {FullyInFront: true, FullyBehind: true}} {
		notSent(t, func(c *Client) error { _, err := c.SortItem(t.Context(), "i", ItemSort{Front: layer}); return err })
		notSent(t, func(c *Client) error { _, err := c.SortItem(t.Context(), "i", ItemSort{Back: layer}); return err })
	}
	notSent(t, func(c *Client) error { // 後ろ側は、モデルより前にできない
		_, err := c.SortItem(t.Context(), "i", ItemSort{Back: ItemLayer{FullyInFront: true}})
		return err
	})
	eachBool(t, itemSorted, map[string]string{"modelLoaded": "ModelLoaded", "loadedModelHadRequestedFrontLayer": "FrontFound",
		"loadedModelHadRequestedBackLayer": "BackFound"}, result, func(data string) (any, error) {
		return respond(t, "ItemSortResponse", data).SortItem(t.Context(), "i", ItemSort{})
	})
}

func TestR27_6_MissingFields(t *testing.T) {
	eachResponseField(t, "ItemMoveResponse", `{"movedItems":[{"itemInstanceID":"a","success":true,"errorID":-1}]}`,
		[]string{"movedItems", "movedItems.itemInstanceID", "movedItems.success"},
		func(c *Client) error { _, err := c.MoveItems(t.Context(), ItemMove{X: new(0.0)}); return err })
	eachResponseField(t, "ItemSortResponse", itemSorted, []string{"modelLoaded"},
		func(c *Client) error { _, err := c.SortItem(t.Context(), "i", ItemSort{}); return err })
}

func TestR28_1_R28_2_R28_3_ControlItem(t *testing.T) {
	data := func(more object) object {
		o := object{"itemInstanceID": "ItemInstanceId", "framerate": -1.0, "frame": -1.0, "brightness": -1.0, "opacity": -1.0,
			"setAutoStopFrames": false, "autoStopFrames": []any{}, "setAnimationPlayState": false, "animationPlayState": false}
		for k, v := range more {
			o[k] = v
		}
		return o
	}
	for _, tt := range []struct {
		control ItemControl
		want    object
	}{
		{ItemControl{FrameRate: new(12.0), Frame: new(3), Brightness: new(1.0), Opacity: new(1.0), StopFrames: []int{0, 7, 26}, Play: new(true)}, // 公式の例
			object{"framerate": 12.0, "frame": 3.0, "brightness": 1.0, "opacity": 1.0, "setAutoStopFrames": true, "autoStopFrames": []any{0.0, 7.0, 26.0},
				"setAnimationPlayState": true, "animationPlayState": true}},
		{ItemControl{FrameRate: new(0.0)}, object{"framerate": 0.0}}, {ItemControl{Frame: new(0)}, object{"frame": 0.0}},
		{ItemControl{Brightness: new(0.0)}, object{"brightness": 0.0}}, {ItemControl{Opacity: new(0.0)}, object{"opacity": 0.0}},
		{ItemControl{Play: new(false)}, object{"setAnimationPlayState": true}},
		{ItemControl{StopFrames: []int{}}, object{"setAutoStopFrames": true}}, // すべて取り消す
	} {
		wantRequest(t, "ItemAnimationControlRequest", `{"frame":3,"animationPlaying":true}`, data(tt.want), func(c *Client) error {
			got, err := c.ControlItem(t.Context(), "ItemInstanceId", tt.control)
			if got != (ItemAnimation{Frame: 3, Playing: true}) {
				t.Errorf("got %+v", got)
			}
			return err
		})
	}
	for _, control := range []ItemControl{{}, {FrameRate: new(-1.0)}, {Frame: new(-1)}, {Brightness: new(-0.1)}, {Opacity: new(-1.0)}} {
		notSent(t, func(c *Client) error { _, err := c.ControlItem(t.Context(), "a", control); return err })
	}
	for data, want := range map[string]error{`{}`: nil, `{"frame":"x"}`: ErrUnexpectedResponse} {
		if _, err := respond(t, "ItemAnimationControlResponse", data).ControlItem(t.Context(), "a", ItemControl{Frame: new(0)}); !errors.Is(err, want) {
			t.Errorf("%s: %v", data, err)
		}
	}
}

func TestR29_1_R29_2_R29_3_R29_4_PinItem(t *testing.T) {
	const pinned = `{"isPinned":true,"itemInstanceID":"4a241269394f463ca16b8b21aa636568","itemFileName":"my_test_item_2.png"}`
	data := func(angle, size, at string, info object) object {
		all := object{"modelID": "", "artMeshID": "", "angle": 0.0, "size": 0.0}
		for k, v := range info {
			all[k] = v
		}
		return object{"pin": true, "itemInstanceID": "i", "angleRelativeTo": angle, "sizeRelativeTo": size, "vertexPinType": at, "pinInfo": all}
	}
	const itemAngle, itemSize = "RelativeToCurrentItemRotation", "RelativeToCurrentItemSize"
	position := PinPosition{ModelID: "d87b771d2902473bbaa0226d03ef4754", ArtMesh: "hair_right_4", Vertices: [3]int{17, 9, 55},
		Weights: [3]float64{0.25928378105163576, 0.6850675940513611, 0.055648624897003177}}
	both := position
	both.Random = true
	provided := object{"modelID": "d87b771d2902473bbaa0226d03ef4754", "artMeshID": "hair_right_4", "vertexID1": 17.0, "vertexID2": 9.0, "vertexID3": 55.0,
		"vertexWeight1": 0.25928378105163576, "vertexWeight2": 0.6850675940513611, "vertexWeight3": 0.055648624897003177}
	example := object{"angle": 23.938, "size": 0.33}
	for k, v := range provided {
		example[k] = v
	}
	for _, tt := range []struct {
		pin  ItemPin
		want object
	}{
		{ItemPin{At: position, Angle: 23.938, AngleFrom: AngleFromModel, Size: 0.33, AbsoluteSize: true}, // 公式の例
			data("RelativeToModel", "RelativeToWorld", "Provided", example)},
		{ItemPin{At: position}, data(itemAngle, itemSize, "Provided", provided)},
		{ItemPin{At: both}, data(itemAngle, itemSize, "Provided", provided)}, // Weights があれば、Random は使わない
		{ItemPin{At: PinPosition{ArtMesh: "a"}}, data(itemAngle, itemSize, "Center", object{"artMeshID": "a"})},
		{ItemPin{At: PinPosition{ArtMesh: "a", Random: true}, AngleFrom: AngleFromItem}, data(itemAngle, itemSize, "Random", object{"artMeshID": "a"})},
		{ItemPin{At: PinPosition{Random: true}, AngleFrom: AngleFromWindow}, data("RelativeToWorld", itemSize, "Random", nil)},
		{ItemPin{At: PinPosition{ArtMesh: "a"}, AngleFrom: AngleFromPin, Size: -0.1}, data("RelativeToPinPosition", itemSize, "Center", object{"artMeshID": "a", "size": -0.1})},
	} {
		wantRequest(t, "ItemPinRequest", pinned, tt.want, func(c *Client) error { return c.PinItem(t.Context(), "i", tt.pin) })
	}

	// クリックの通知で受け取った位置を、そのまま渡す。
	e, err := receiveOne(t, "ModelClickedEvent", modelClicked, onModel)
	if err != nil {
		t.Fatal(err)
	}
	m := exchange(t, "ItemPinResponse", pinned, func(c *Client) { c.PinItem(t.Context(), "i", ItemPin{At: e.ArtMeshes[0].Position}) })
	info := m["data"].(object)["pinInfo"]
	if want := (object{"modelID": "d87b771d2902473bbaa0226d03ef4754", "artMeshID": "hair_right6", "angle": 0.0, "size": 0.0, "vertexID1": 80.0, "vertexID2": 76.0,
		"vertexID3": 75.0, "vertexWeight1": 0.4725686013698578, "vertexWeight2": 0.07506437599658966, "vertexWeight3": 0.45236700773239136}); !reflect.DeepEqual(info, want) {
		t.Errorf("クリックの位置: %v", info)
	}
}

func TestR29_5_R29_6_Unpin(t *testing.T) {
	wantRequest(t, "ItemPinRequest", `{"isPinned":false,"itemInstanceID":"i"}`, object{"pin": false, "itemInstanceID": "i"},
		func(c *Client) error { return c.UnpinItem(t.Context(), "i") })
	pin := func(c *Client) error { return c.PinItem(t.Context(), "i", ItemPin{}) }
	unpin := func(c *Client) error { return c.UnpinItem(t.Context(), "i") }
	eachResponseField(t, "ItemPinResponse", `{"isPinned":true,"itemInstanceID":"i","itemFileName":"f"}`, []string{"isPinned"}, pin)
	eachResponseField(t, "ItemPinResponse", `{"isPinned":false,"itemInstanceID":"i","itemFileName":"f"}`, []string{"isPinned"}, unpin)
	if err := pin(respond(t, "ItemPinResponse", `{"isPinned":false}`)); !errors.Is(err, ErrUnexpectedResponse) {
		t.Errorf("固定されない: %v", err)
	}
	if err := unpin(respond(t, "ItemPinResponse", `{"isPinned":true}`)); !errors.Is(err, ErrUnexpectedResponse) {
		t.Errorf("外れない: %v", err)
	}
}
