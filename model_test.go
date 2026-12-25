package vts

import (
	"errors"
	"reflect"
	"testing"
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
