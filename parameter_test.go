package vts

import (
	"context"
	"errors"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func values(v ...float64) Injection {
	in := Injection{}
	for _, v := range v {
		in.Values = append(in.Values, ParameterValue{Name: "FaceAngleX", Value: v})
	}
	return in
}

func TestR12_1_R12_2_R12_3_R12_4_Inject(t *testing.T) {
	type object = map[string]any
	for _, tt := range []struct {
		name string
		in   Injection
		want object
	}{
		{"official example", Injection{FaceFound: new(false), Values: []ParameterValue{
			{Name: "FaceAngleX", Value: 12.31},
			{Name: "MyNewParamName", Value: 0.7, Weight: new(0.8)},
		}}, object{"faceFound": false, "mode": "set", "parameterValues": []any{
			object{"id": "FaceAngleX", "value": 12.31},
			object{"id": "MyNewParamName", "weight": 0.8, "value": 0.7},
		}}},
		{"zero is sent", Injection{FaceFound: new(true), Values: []ParameterValue{{Name: "a", Value: 0, Weight: new(0.0)}}},
			object{"faceFound": true, "mode": "set", "parameterValues": []any{object{"id": "a", "value": 0.0, "weight": 0.0}}}},
		{"add", Injection{Add: true, Values: []ParameterValue{{Name: "a", Value: -1}}},
			object{"mode": "add", "parameterValues": []any{object{"id": "a", "value": -1.0}}}},
		{"no values", Injection{}, object{"mode": "set", "parameterValues": []any{}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := exchange(t, "InjectParameterDataResponse", `{}`, func(c *Client) {
				if err := c.InjectParameters(t.Context(), tt.in); err != nil {
					t.Error(err)
				}
			})
			if m["messageType"] != "InjectParameterDataRequest" || !reflect.DeepEqual(m["data"], any(tt.want)) {
				t.Errorf("送った要求: %v", m)
			}
		})
	}
}

// JSONで表せない値は、何も送らずに失敗する。
func TestR12_5_NotANumber(t *testing.T) {
	calls := map[string]func(context.Context, *Client, Injection) error{
		"inject": func(ctx context.Context, c *Client, in Injection) error { return c.InjectParameters(ctx, in) },
		"hold": func(ctx context.Context, c *Client, in Injection) error {
			h, err := c.HoldParameters(ctx, in)
			if h != nil {
				t.Error("失敗したのに Hold を返した")
			}
			return err
		},
	}
	for name, call := range calls {
		for _, in := range []Injection{
			values(1, math.NaN()), values(math.Inf(1)), values(math.Inf(-1)),
			{Values: []ParameterValue{{Name: "a", Weight: new(math.NaN())}}},
		} {
			t.Run(name, func(t *testing.T) {
				state := `{"active":true,"vTubeStudioVersion":"1","currentSessionAuthenticated":true}`
				first := exchange(t, "APIStateResponse", state, func(c *Client) {
					if call(t.Context(), c, in) == nil {
						t.Error("失敗しなかった")
					}
					c.APIState(t.Context())
				})
				if first["messageType"] != "APIStateRequest" {
					t.Errorf("送った: %v", first)
				}
			})
		}
	}
}

func TestR12_6_NoRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int32
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			for m := read(c); m != nil; m = read(c) {
				sent.Add(1)
				reply(c, m.id(), "APIError", `{"errorID":454,"message":"m"}`)
			}
		}))
		if err := c.InjectParameters(t.Context(), values(1)); !errors.Is(err, ErrParameterInUse) {
			t.Errorf("err = %v", err)
		}
		time.Sleep(time.Minute)
		if n := sent.Load(); n != 1 {
			t.Errorf("%d回送った", n)
		}
	})
}

func TestR14_1_R14_2_CreateParameter(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    CustomParameter
		want map[string]any
	}{
		{"official example", CustomParameter{Name: "MyNewParamName", Explanation: "This is my new parameter.", Min: -50, Max: 50, Default: 10},
			map[string]any{"parameterName": "MyNewParamName", "explanation": "This is my new parameter.", "min": -50.0, "max": 50.0, "defaultValue": 10.0}},
		{"zeros, no explanation", CustomParameter{Name: "Zero"},
			map[string]any{"parameterName": "Zero", "min": 0.0, "max": 0.0, "defaultValue": 0.0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := exchange(t, "ParameterCreationResponse", `{"parameterName":"x"}`, func(c *Client) {
				if err := c.CreateParameter(t.Context(), tt.p); err != nil {
					t.Error(err)
				}
			})
			if m["messageType"] != "ParameterCreationRequest" || !reflect.DeepEqual(m["data"], any(tt.want)) {
				t.Errorf("送った要求: %v", m)
			}
		})
	}
	err := respond(t, "APIError", `{"errorID":352,"message":"m"}`).CreateParameter(t.Context(), CustomParameter{Name: "a"})
	if !errors.Is(err, ErrParameterOwned) {
		t.Errorf("err = %v", err)
	}
}

func TestR14_3_DeleteParameter(t *testing.T) {
	m := exchange(t, "ParameterDeletionResponse", `{"parameterName":"MyNewParamName"}`, func(c *Client) {
		if err := c.DeleteParameter(t.Context(), "MyNewParamName"); err != nil {
			t.Error(err)
		}
	})
	if m["messageType"] != "ParameterDeletionRequest" || !reflect.DeepEqual(m["data"], any(map[string]any{"parameterName": "MyNewParamName"})) {
		t.Errorf("送った要求: %v", m)
	}
	err := respond(t, "APIError", `{"errorID":401,"message":"m"}`).DeleteParameter(t.Context(), "a")
	if !errors.Is(err, ErrParameterNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestR14_4_CloseKeepsParameters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int32
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			for m := read(c); m != nil; m = read(c) {
				sent.Add(1)
				reply(c, m.id(), "ParameterCreationResponse", `{}`)
			}
		}))
		if err := c.CreateParameter(t.Context(), CustomParameter{Name: "Test"}); err != nil {
			t.Error(err)
		}
		c.Close()
		synctest.Wait()
		if n := sent.Load(); n != 1 {
			t.Errorf("%d件送った", n)
		}
	})
}

func TestR15_1_Parameters(t *testing.T) {
	// 公式の例。
	m := exchange(t, "InputParameterListResponse", `{
		"modelLoaded": true, "modelName": "My Currently Loaded Model", "modelID": "UniqueIDOfModel",
		"customParameters": [
			{"name": "MyCustomParamName1", "addedBy": "My Plugin Name", "value": 12.4, "min": -30, "max": 30, "defaultValue": 0},
			{"name": "MyCustomParamName3", "addedBy": "My Other Plugin Name", "value": 0, "min": 0, "max": 1, "defaultValue": 0.5}
		],
		"defaultParameters": [
			{"name": "FaceAngleX", "addedBy": "VTube Studio", "value": 45.78, "min": -30, "max": 30, "defaultValue": 0}
		]
	}`, func(c *Client) {
		got, err := c.Parameters(t.Context())
		want := ParameterList{
			Default: []Parameter{{Name: "FaceAngleX", AddedBy: "VTube Studio", Value: 45.78, Min: -30, Max: 30}},
			Custom: []Parameter{
				{Name: "MyCustomParamName1", AddedBy: "My Plugin Name", Value: 12.4, Min: -30, Max: 30},
				{Name: "MyCustomParamName3", AddedBy: "My Other Plugin Name", Max: 1, Default: 0.5},
			},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	if data, ok := m["data"]; m["messageType"] != "InputParameterListRequest" || ok {
		t.Errorf("messageType = %v, data = %v", m["messageType"], data)
	}
}

func TestR15_2_MissingFields(t *testing.T) {
	for _, data := range []string{
		`{"defaultParameters":[]}`,
		`{"customParameters":[]}`,
		`{"defaultParameters":[],"customParameters":null}`,
		`{"defaultParameters":[{"name":"a"}],"customParameters":[]}`,
		`{"defaultParameters":[],"customParameters":[{"name":"a","value":1},{"value":1}]}`,
		`{"defaultParameters":[],"customParameters":[{"name":"a","value":"1"}]}`,
		`{"defaultParameters":[],"customParameters":[{"name":"a","value":1,"min":"0"}]}`,
	} {
		t.Run(data, func(t *testing.T) {
			got, err := respond(t, "InputParameterListResponse", data).Parameters(t.Context())
			if !errors.Is(err, ErrUnexpectedResponse) || !reflect.DeepEqual(got, ParameterList{}) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}
