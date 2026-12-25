package vts

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

const expressions = `{"modelLoaded":true,"modelName":"My Currently Loaded Model","modelID":"UniqueIDOfModel","expressions":[
	{"name":"myExpression_optional_1","file":"myExpression_optional_1.exp3.json","active":false,"deactivateWhenKeyIsLetGo":false,
	 "autoDeactivateAfterSeconds":false,"secondsRemaining":0,
	 "usedInHotkeys":[{"name":"Some Hotkey","id":"SomeUniqueIdToIdentifyHotkeyWith1"},{"name":"Some other Hotkey","id":"SomeUniqueIdToIdentifyHotkeyWith2"}],
	 "parameters":[{"name":"SomeLive2DParamID","value":0.5}]},
	{"name":"b","file":"b.exp3.json","active":true,"deactivateWhenKeyIsLetGo":true,"autoDeactivateAfterSeconds":true,"secondsRemaining":1.5,
	 "usedInHotkeys":[],"parameters":[]}]}`

func TestR21_1_R21_2_Expressions(t *testing.T) {
	want := ExpressionList{ModelLoaded: true, ModelName: "My Currently Loaded Model", ModelID: "UniqueIDOfModel", Expressions: []Expression{
		{Name: "myExpression_optional_1", File: "myExpression_optional_1.exp3.json",
			Hotkeys: []ExpressionHotkey{{ID: "SomeUniqueIdToIdentifyHotkeyWith1", Name: "Some Hotkey"},
				{ID: "SomeUniqueIdToIdentifyHotkeyWith2", Name: "Some other Hotkey"}},
			Parameters: []ExpressionParameter{{Name: "SomeLive2DParamID", Value: 0.5}}},
		{Name: "b", File: "b.exp3.json", Active: true, OffOnRelease: true, AutoOff: true, Remaining: 1500 * time.Millisecond},
	}}
	wantRequest(t, "ExpressionStateRequest", expressions, object{"details": false}, func(c *Client) error {
		got, err := c.Expressions(t.Context())
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		return err
	})
	wantRequest(t, "ExpressionStateRequest", expressions, object{"details": true}, func(c *Client) error {
		got, err := c.ExpressionDetails(t.Context())
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		return err
	})
}

func TestR21_3_OneExpression(t *testing.T) {
	const one = `{"modelLoaded":true,"modelName":"m","modelID":"i","expressions":[{"name":"b","file":"b.exp3.json","active":true}]}`
	wantRequest(t, "ExpressionStateRequest", one, object{"details": true, "expressionFile": "b.exp3.json"}, func(c *Client) error {
		got, err := c.Expression(t.Context(), "b.exp3.json")
		if !reflect.DeepEqual(got, Expression{Name: "b", File: "b.exp3.json", Active: true}) {
			t.Errorf("got %+v", got)
		}
		return err
	})
	notSent(t, func(c *Client) error { _, err := c.Expression(t.Context(), ""); return err })
	for data, want := range map[string]error{
		`{"modelLoaded":false,"expressions":[]}`: ErrNoModelLoaded,
		`{"modelLoaded":true,"expressions":[]}`:  ErrUnexpectedResponse,
	} {
		if got, err := respond(t, "ExpressionStateResponse", data).Expression(t.Context(), "b"); !errors.Is(err, want) || got.File != "" {
			t.Errorf("%s: got %+v, %v", data, got, err)
		}
	}
}

func TestR21_4_NoExpressions(t *testing.T) {
	for data, want := range map[string]ExpressionList{
		`{"modelLoaded":false,"modelName":"","modelID":"","expressions":[]}`:  {},
		`{"modelLoaded":true,"modelName":"n","modelID":"i","expressions":[]}`: {ModelLoaded: true, ModelName: "n", ModelID: "i"},
	} {
		got, err := respond(t, "ExpressionStateResponse", data).Expressions(t.Context())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v", data, got, err)
		}
	}
}

func TestR21_5_MissingFields(t *testing.T) {
	required := []string{"modelLoaded", "expressions", "expressions.file", "expressions.active"}
	eachResponseField(t, "ExpressionStateResponse", expressions, required, func(c *Client) error {
		_, err := c.Expressions(t.Context())
		_, err2 := c.ExpressionDetails(t.Context())
		_, err3 := c.Expression(t.Context(), "b")
		if (err == nil) != (err2 == nil) || (err == nil) != (err3 == nil) {
			t.Errorf("結果が違う: %v, %v, %v", err, err2, err3)
		}
		return err
	})
}

func TestR21_6_R21_7_SetExpression(t *testing.T) {
	for _, tt := range []struct {
		change ExpressionChange
		want   object
	}{
		{ExpressionChange{File: "myExpression_1.exp3.json", Active: true, Fade: new(500 * time.Millisecond)},
			object{"expressionFile": "myExpression_1.exp3.json", "fadeTime": 0.5, "active": true}},
		{ExpressionChange{File: "a", Fade: new(time.Duration(0))}, object{"expressionFile": "a", "fadeTime": 0.0, "active": false}},
		{ExpressionChange{File: "a"}, object{"expressionFile": "a", "active": false}},
	} {
		wantRequest(t, "ExpressionActivationRequest", `{}`, tt.want, func(c *Client) error { return c.SetExpression(t.Context(), tt.change) })
	}
}
