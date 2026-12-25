package vts

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestR10_1_Models(t *testing.T) {
	// 公式の例。
	m := exchange(t, "AvailableModelsResponse", `{
		"numberOfModels": 2,
		"availableModels": [
			{"modelLoaded": false, "modelName": "My First Model", "modelID": "UniqueIDToIdentifyThisModelBy1",
			 "vtsModelName": "Model_1.vtube.json", "vtsModelIconName": "ModelIconPNGorJPG_1.png"},
			{"modelLoaded": true, "modelName": "My Second Model", "modelID": "UniqueIDToIdentifyThisModelBy2",
			 "vtsModelName": "Model_2.vtube.json", "vtsModelIconName": "ModelIconPNGorJPG_1.png"}
		]
	}`, func(c *Client) {
		got, err := c.Models(t.Context())
		want := []Model{
			{ID: "UniqueIDToIdentifyThisModelBy1", Name: "My First Model", Loaded: false},
			{ID: "UniqueIDToIdentifyThisModelBy2", Name: "My Second Model", Loaded: true},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	if data, ok := m["data"]; m["messageType"] != "AvailableModelsRequest" || ok {
		t.Errorf("messageType = %v, data = %v", m["messageType"], data)
	}
}

func TestR10_2_NoModels(t *testing.T) {
	got, err := respond(t, "AvailableModelsResponse", `{"numberOfModels":0,"availableModels":[]}`).Models(t.Context())
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestR10_3_MissingFields(t *testing.T) {
	for _, data := range []string{
		`{"numberOfModels":0}`,
		`{"availableModels":null}`,
		`{"availableModels":[{"modelLoaded":true,"modelID":"a","modelName":5}]}`,
		`{"availableModels":[{"modelLoaded":true,"modelName":"n"}]}`,
		`{"availableModels":[{"modelLoaded":true,"modelID":"a"},{"modelID":"b","modelName":"n"}]}`,
		`null`,
	} {
		t.Run(data, func(t *testing.T) {
			got, err := respond(t, "AvailableModelsResponse", data).Models(t.Context())
			if !errors.Is(err, ErrUnexpectedResponse) || got != nil {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

const currentModel = `{"modelLoaded":true,"modelName":"My Currently Loaded Model","modelID":"UniqueIDToIdentifyThisModelBy",
	"vtsModelName":"Model.vtube.json","vtsModelIconName":"ModelIconPNGorJPG.png","live2DModelName":"Model.model3.json",
	"modelLoadTime":3021,"timeSinceModelLoaded":419903,"numberOfLive2DParameters":29,"numberOfLive2DArtmeshes":136,
	"hasPhysicsFile":true,"numberOfTextures":2,"textureResolution":4096,
	"modelPosition":{"positionX":-0.1,"positionY":0.4,"rotation":9.33,"size":-61.9}}`

func TestR19_1_CurrentModel(t *testing.T) {
	wantRequest(t, "CurrentModelRequest", currentModel, nil, func(c *Client) error {
		got, err := c.CurrentModel(t.Context())
		want := ModelInfo{Loaded: true, ID: "UniqueIDToIdentifyThisModelBy", Name: "My Currently Loaded Model",
			File: "Model.vtube.json", IconFile: "ModelIconPNGorJPG.png", Live2DFile: "Model.model3.json",
			LoadTime: 3021 * time.Millisecond, SinceLoaded: 419903 * time.Millisecond, Parameters: 29, ArtMeshes: 136,
			HasPhysics: true, Textures: 2, TextureSize: 4096, Position: ModelPosition{X: -0.1, Y: 0.4, Rotation: 9.33, Size: -61.9}}
		if got != want {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		return err
	})
}

func TestR19_2_NoCurrentModel(t *testing.T) {
	for _, data := range []string{
		`{"modelLoaded":false}`,
		`{"modelLoaded":false,"modelName":"","modelID":"","modelLoadTime":0,"modelPosition":{"positionX":0,"positionY":0,"rotation":0,"size":0}}`,
	} {
		got, err := respond(t, "CurrentModelResponse", data).CurrentModel(t.Context())
		if err != nil || got != (ModelInfo{}) {
			t.Errorf("%s: got %+v, %v", data, got, err)
		}
	}
}

func TestR19_3_CurrentModelMissingFields(t *testing.T) {
	eachResponseField(t, "CurrentModelResponse", currentModel, []string{"modelLoaded", "modelID", "modelPosition",
		"modelPosition.positionX", "modelPosition.positionY", "modelPosition.rotation", "modelPosition.size"},
		func(c *Client) error {
			got, err := c.CurrentModel(t.Context())
			if err != nil && got != (ModelInfo{}) {
				t.Errorf("失敗したのに %+v を返した", got)
			}
			return err
		})
}

func TestR19_4_LoadModel(t *testing.T) {
	const response = `{"modelID":"UniqueIDOfModelThatWasJustLoaded"}`
	wantRequest(t, "ModelLoadRequest", response, object{"modelID": "UniqueIDOfModelToLoad"}, func(c *Client) error {
		id, err := c.LoadModel(t.Context(), "UniqueIDOfModelToLoad")
		if id != "UniqueIDOfModelThatWasJustLoaded" {
			t.Errorf("ID = %q", id)
		}
		return err
	})
	eachResponseField(t, "ModelLoadResponse", response, []string{"modelID"}, func(c *Client) error {
		_, err := c.LoadModel(t.Context(), "m")
		return err
	})
}

func TestR19_5_EmptyModelID(t *testing.T) {
	notSent(t, func(c *Client) error { _, err := c.LoadModel(t.Context(), ""); return err })
}

func TestR19_6_UnloadModel(t *testing.T) {
	for _, response := range []string{`{"modelID":""}`, `{}`} {
		wantRequest(t, "ModelLoadRequest", response, object{"modelID": ""}, func(c *Client) error { return c.UnloadModel(t.Context()) })
	}
}

func TestR19_7_NoRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				reply(c, m.id(), "APIError", `{"errorID":153,"message":"m"}`)
				return true
			}
		})
		start := time.Now()
		if id, err := c.LoadModel(t.Context(), "m"); id != "" || !errors.Is(err, ErrModelCooldown) {
			t.Errorf("got %q, %v", id, err)
		}
		if err := c.UnloadModel(t.Context()); !errors.Is(err, ErrModelCooldown) {
			t.Error(err)
		}
		if time.Since(start) != 0 {
			t.Errorf("%v 待った", time.Since(start))
		}
		time.Sleep(time.Minute)
		if got := w.arrivals(1); len(got) != 2 {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

func TestR20_1_R20_2_R20_3_MoveModel(t *testing.T) {
	for _, tt := range []struct {
		name string
		move ModelMove
		want object
	}{
		{"official example", ModelMove{X: new(0.1), Y: new(-0.7), Rotation: new(16.3), Size: new(-22.5), Duration: 200 * time.Millisecond},
			object{"timeInSeconds": 0.2, "valuesAreRelativeToModel": false, "positionX": 0.1, "positionY": -0.7, "rotation": 16.3, "size": -22.5}},
		{"zeros are sent", ModelMove{X: new(0.0), Y: new(0.0), Rotation: new(0.0), Size: new(0.0)},
			object{"timeInSeconds": 0.0, "valuesAreRelativeToModel": false, "positionX": 0.0, "positionY": 0.0, "rotation": 0.0, "size": 0.0}},
		{"x", ModelMove{X: new(1.0), Relative: true}, object{"timeInSeconds": 0.0, "valuesAreRelativeToModel": true, "positionX": 1.0}},
		{"y", ModelMove{Y: new(1.0)}, object{"timeInSeconds": 0.0, "valuesAreRelativeToModel": false, "positionY": 1.0}},
		{"rotation", ModelMove{Rotation: new(1.0)}, object{"timeInSeconds": 0.0, "valuesAreRelativeToModel": false, "rotation": 1.0}},
		{"size", ModelMove{Size: new(1.0), Duration: 2 * time.Second}, object{"timeInSeconds": 2.0, "valuesAreRelativeToModel": false, "size": 1.0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantRequest(t, "MoveModelRequest", `{}`, tt.want, func(c *Client) error { return c.MoveModel(t.Context(), tt.move) })
		})
	}
}

func TestR20_4_InvalidMove(t *testing.T) {
	for _, move := range []ModelMove{
		{}, {Duration: time.Second, Relative: true},
		{X: new(math.NaN())}, {Y: new(math.Inf(1))}, {Rotation: new(math.Inf(-1))}, {X: new(1.0), Size: new(math.NaN())},
	} {
		notSent(t, func(c *Client) error { return c.MoveModel(t.Context(), move) })
	}
}

// 前の移動の応答を待たずに、次を送る。
func TestR20_5_MoveWhileMoving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() { w.reply = func(int, *websocket.Conn, message) bool { return true } })
		for range 3 {
			go c.MoveModel(t.Context(), ModelMove{X: new(1.0)})
		}
		if got := w.arrivals(1); len(got) != 3 {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}
