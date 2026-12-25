package vts

import (
	"reflect"
	"testing"
	"time"
)

const (
	oneParameter = `{"name":"MyCustomParamName1","addedBy":"My Plugin Name","value":12.4,"min":-30,"max":30,"defaultValue":0}`
	live2D       = `{"modelLoaded":true,"modelName":"My Currently Loaded Model","modelID":"UniqueIDOfModel","parameters":[
		{"name":"MyLive2DParameterID1","value":12.4,"min":-30,"max":30,"defaultValue":0},
		{"name":"MyLive2DParameterID2","value":0,"min":0,"max":1,"defaultValue":0.5}]}`
	statistics = `{"uptime":1439384,"framerate":73,"vTubeStudioVersion":"1.9.0","allowedPlugins":7,"connectedPlugins":2,
		"startedWithSteam":true,"windowWidth":1031,"windowHeight":812,"windowIsFullscreen":false}`
	folders  = `{"models":"Live2DModels","backgrounds":"Backgrounds","items":"Items","config":"Config","logs":"Logs","backup":"Backup"}`
	lighting = `{"active":true,"itemsIncluded":true,"isWindowCapture":false,"baseBrightness":16,"colorBoost":35,"smoothing":6,
		"colorOverlayR":459,"colorOverlayG":150,"colorOverlayB":153,"colorAvgR":237,"colorAvgG":157,"colorAvgB":162,
		"leftCapturePart":{"active":true,"colorR":243,"colorG":231,"colorB":234},
		"middleCapturePart":{"active":true,"colorR":230,"colorG":83,"colorB":89},
		"rightCapturePart":{"active":false,"colorR":235,"colorG":95,"colorB":101}}`
)

// reading は、値を読む関数の1つ。
type reading struct {
	name, example string
	data          any // 送る data
	want          any
	required      []string
	call          func(*testing.T, *Client) (any, error)
}

var readings = []reading{
	{"ParameterValue", oneParameter, object{"name": "MyCustomParamName1"},
		Parameter{Name: "MyCustomParamName1", AddedBy: "My Plugin Name", Value: 12.4, Min: -30, Max: 30}, []string{"name", "value"},
		func(t *testing.T, c *Client) (any, error) { return c.Parameter(t.Context(), "MyCustomParamName1") }},
	{"Live2DParameterList", live2D, nil,
		Live2DParameterList{ModelLoaded: true, ModelName: "My Currently Loaded Model", ModelID: "UniqueIDOfModel", Parameters: []Parameter{
			{Name: "MyLive2DParameterID1", Value: 12.4, Min: -30, Max: 30}, {Name: "MyLive2DParameterID2", Max: 1, Default: 0.5}}},
		[]string{"modelLoaded", "parameters", "parameters.name", "parameters.value"},
		func(t *testing.T, c *Client) (any, error) { return c.Live2DParameters(t.Context()) }},
	{"FaceFound", `{"found":true}`, nil, true, []string{"found"},
		func(t *testing.T, c *Client) (any, error) { return c.FaceFound(t.Context()) }},
	{"Statistics", statistics, nil, Statistics{Uptime: 1439384 * time.Millisecond, FPS: 73, Version: "1.9.0", AllowedPlugins: 7,
		ConnectedPlugins: 2, StartedWithSteam: true, WindowWidth: 1031, WindowHeight: 812},
		[]string{"uptime", "framerate", "windowWidth", "windowHeight"},
		func(t *testing.T, c *Client) (any, error) { return c.Statistics(t.Context()) }},
	{"VTSFolderInfo", folders, nil, Folders{Models: "Live2DModels", Backgrounds: "Backgrounds", Items: "Items", Config: "Config",
		Logs: "Logs", Backup: "Backup"}, []string{"models", "items"},
		func(t *testing.T, c *Client) (any, error) { return c.Folders(t.Context()) }},
	{"SceneColorOverlayInfo", lighting, nil, SceneLighting{Active: true, ItemsIncluded: true, Brightness: 16, Boost: 35, Smoothing: 6,
		Overlay: RGB{459, 150, 153}, Average: RGB{237, 157, 162}, Left: LightingPart{true, RGB{243, 231, 234}},
		Middle: LightingPart{true, RGB{230, 83, 89}}, Right: LightingPart{false, RGB{235, 95, 101}}},
		[]string{"active", "colorOverlayR", "colorOverlayG", "colorOverlayB"},
		func(t *testing.T, c *Client) (any, error) { return c.SceneLighting(t.Context()) }},
}

func TestR23_1_R23_2_R23_3_R23_4_R23_5_R23_6_OfficialExamples(t *testing.T) {
	for _, r := range readings {
		t.Run(r.name, func(t *testing.T) {
			wantRequest(t, r.name+"Request", r.example, r.data, func(c *Client) error {
				got, err := r.call(t, c)
				if !reflect.DeepEqual(got, r.want) {
					t.Errorf("got  %+v\nwant %+v", got, r.want)
				}
				return err
			})
		})
	}
}

// 真偽の項目を取り違えない。
func TestR19_1_R21_1_R23_2_R23_3_R23_4_R23_6_Bools(t *testing.T) {
	check := func(messageType, example string, fields map[string]string, call func(*Client) (any, error)) {
		t.Run(messageType, func(t *testing.T) {
			want, err := call(respond(t, messageType, example))
			if err != nil {
				t.Fatal(err)
			}
			eachBool(t, example, fields, want, func(data string) (any, error) { return call(respond(t, messageType, data)) })
		})
	}
	for _, r := range readings {
		if fields := map[string]map[string]string{
			"Live2DParameterList": {"modelLoaded": "ModelLoaded"},
			"Statistics":          {"startedWithSteam": "StartedWithSteam", "windowIsFullscreen": "Fullscreen"},
			"SceneColorOverlayInfo": {"active": "Active", "itemsIncluded": "ItemsIncluded", "isWindowCapture": "WindowCapture",
				"leftCapturePart.active": "Left.Active", "middleCapturePart.active": "Middle.Active", "rightCapturePart.active": "Right.Active"},
		}[r.name]; fields != nil {
			check(r.name+"Response", r.example, fields, func(c *Client) (any, error) { return r.call(t, c) })
		}
	}
	check("CurrentModelResponse", currentModel, map[string]string{"modelLoaded": "", "hasPhysicsFile": "HasPhysics"},
		func(c *Client) (any, error) { return c.CurrentModel(t.Context()) })
	check("ExpressionStateResponse", expressions, map[string]string{"modelLoaded": "ModelLoaded", "expressions.active": "Expressions.Active",
		"expressions.deactivateWhenKeyIsLetGo": "Expressions.OffOnRelease", "expressions.autoDeactivateAfterSeconds": "Expressions.AutoOff"},
		func(c *Client) (any, error) { return c.Expressions(t.Context()) })
}

// 0や偽と、項目がないことを区別する。
func TestR23_7_MissingFields(t *testing.T) {
	for _, r := range readings {
		t.Run(r.name, func(t *testing.T) {
			eachResponseField(t, r.name+"Response", r.example, r.required, func(c *Client) error {
				got, err := r.call(t, c)
				if err != nil && !reflect.ValueOf(got).IsZero() {
					t.Errorf("失敗したのに %+v を返した", got)
				}
				return err
			})
		})
	}
}

func TestR23_2_NoModel(t *testing.T) {
	got, err := respond(t, "Live2DParameterListResponse", `{"modelLoaded":false,"modelName":"","modelID":"","parameters":[]}`).Live2DParameters(t.Context())
	if err != nil || !reflect.DeepEqual(got, Live2DParameterList{}) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestR23_3_FaceNotFound(t *testing.T) {
	if got, err := respond(t, "FaceFoundResponse", `{"found":false}`).FaceFound(t.Context()); got || err != nil {
		t.Errorf("got %v, %v", got, err)
	}
}
