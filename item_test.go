package vts

import (
	"errors"
	"reflect"
	"testing"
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
			{ID: "18de53dc47154b00afdd382a6ebd2194", FileName: "Ribbon (@denchisoft)", Type: "Live2D"},
			{ID: "716cddf2e12a438ab5da05bbbf8b341c", FileName: "akari_fly (@walfieee)", Type: "AnimationFolder"},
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
