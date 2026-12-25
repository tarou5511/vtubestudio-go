package vts

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"
)

// kind は、通知の種類の1つ。
type kind struct {
	name, example string
	want          any
	required      []string
	receive       func(t *testing.T, name, data string) (any, error)
}

func receiver[E any](subscribe func(*Client, context.Context) (*Subscription[E], error)) func(*testing.T, string, string) (any, error) {
	return func(t *testing.T, name, data string) (any, error) {
		return receiveOne(t, name, data, func(c *Client) (*Subscription[E], error) { return subscribe(c, context.Background()) })
	}
}

var eventKinds = []kind{
	{"TrackingStatusChangedEvent", `{"faceFound":true,"leftHandFound":false,"rightHandFound":true}`,
		TrackingStatusEvent{Face: true, RightHand: true}, []string{"faceFound", "leftHandFound", "rightHandFound"},
		receiver((*Client).SubscribeTrackingStatus)},
	{"BackgroundChangedEvent", `{"backgroundName":"my_cool_background"}`,
		BackgroundChangedEvent{Name: "my_cool_background"}, []string{"backgroundName"},
		receiver((*Client).SubscribeBackgroundChanged)},
	{"ModelConfigChangedEvent", `{"modelID":"UniqueIDToIdentifyThisModelBy","modelName":"My Cool Model","hotkeyConfigChanged":true}`,
		ModelConfigChangedEvent{ModelID: "UniqueIDToIdentifyThisModelBy", ModelName: "My Cool Model", HotkeysChanged: true},
		[]string{"modelID", "hotkeyConfigChanged"}, receiver((*Client).SubscribeModelConfigChanged)},
	{"ModelMovedEvent", `{"modelID":"UniqueIDToIdentifyThisModelBy","modelName":"My Cool Model",
		"modelPosition":{"positionX":-0.20491,"positionY":0.1,"size":-74.49664306640625,"rotation":341.3}}`,
		ModelMovedEvent{ModelID: "UniqueIDToIdentifyThisModelBy", ModelName: "My Cool Model",
			Position: ModelPosition{X: -0.20491, Y: 0.1, Rotation: 341.3, Size: -74.49664306640625}},
		[]string{"modelID", "modelPosition", "modelPosition.positionX", "modelPosition.positionY", "modelPosition.rotation", "modelPosition.size"},
		receiver((*Client).SubscribeModelMoved)},
	{"ModelOutlineEvent", `{"modelName":"My VTS Model Name","modelID":"165131471d8a4e42aae01a9738f255ef",
		"convexHull":[{"x":0.2,"y":0.8},{"x":0.5,"y":-0.3},{"x":0.28,"y":-1.17}],
		"convexHullCenter":{"x":0.35,"y":-0.25},"windowSize":{"x":1920,"y":1080.0}}`,
		ModelOutlineEvent{ModelID: "165131471d8a4e42aae01a9738f255ef", ModelName: "My VTS Model Name",
			Points: []Point{{0.2, 0.8}, {0.5, -0.3}, {0.28, -1.17}}, Center: Point{0.35, -0.25}, WindowWidth: 1920, WindowHeight: 1080},
		[]string{"modelID", "convexHull", "convexHull.x", "convexHull.y"},
		receiver(func(c *Client, ctx context.Context) (*Subscription[ModelOutlineEvent], error) {
			return c.SubscribeModelOutline(ctx, false)
		})},
	{"ModelAnimationEvent", `{"animationEventType":"Custom","animationEventTime":0.423317,"animationEventData":"My Test Event 123456789",
		"animationName":"event_test_anim_4_final.motion3.json","animationLength":1.6670000553131104,"isIdleAnimation":true,
		"modelID":"4a7b131d2394f7ae61b0226d00ef471e","modelName":"Akari","isLive2DItem":true}`,
		ModelAnimationEvent{Type: "Custom", Time: 423317 * time.Microsecond, Data: "My Test Event 123456789",
			Name: "event_test_anim_4_final.motion3.json", Length: 1667000055 * time.Nanosecond, Idle: true,
			ModelID: "4a7b131d2394f7ae61b0226d00ef471e", ModelName: "Akari", IsItem: true},
		[]string{"animationEventType", "animationName"},
		receiver(func(c *Client, ctx context.Context) (*Subscription[ModelAnimationEvent], error) {
			return c.SubscribeModelAnimation(ctx, AnimationFilter{})
		})},
	{"PostProcessingEvent", `{"currentOnState":true,"currentPreset":"my_preset"}`,
		PostProcessingEvent{Active: true, Preset: "my_preset"}, []string{"currentOnState"},
		receiver((*Client).SubscribePostProcessing)},
	{"Live2DCubismEditorConnectedEvent", `{"tryingToConnect":true,"connected":true,"shouldSendParameters":false}`,
		CubismEditorEvent{Connecting: true, Connected: true}, []string{"tryingToConnect", "connected", "shouldSendParameters"},
		receiver((*Client).SubscribeCubismEditor)},
}

func TestR17_7_R17_8_R17_9_R17_10_R17_11_R17_12_R17_13_R17_14_OfficialExamples(t *testing.T) {
	for _, k := range eventKinds {
		t.Run(k.name, func(t *testing.T) {
			if got, err := k.receive(t, k.name, k.example); !reflect.DeepEqual(got, k.want) || err != nil {
				t.Errorf("got  %+v, %v\nwant %+v", got, err, k.want)
			}
		})
	}
	unknown := `{"animationEventType":"BrandNew","animationName":"a"}`
	if got, err := eventKinds[5].receive(t, "ModelAnimationEvent", unknown); got != any(ModelAnimationEvent{Type: "BrandNew", Name: "a"}) || err != nil {
		t.Errorf("知らない種類: %+v, %v", got, err)
	}
}

// 真偽の項目を取り違えない。
func TestR17_7_R17_9_R17_12_R17_13_R17_14_Bools(t *testing.T) {
	fields := map[string]map[string]string{
		"TrackingStatusChangedEvent":       {"faceFound": "Face", "leftHandFound": "LeftHand", "rightHandFound": "RightHand"},
		"ModelConfigChangedEvent":          {"hotkeyConfigChanged": "HotkeysChanged"},
		"ModelAnimationEvent":              {"isIdleAnimation": "Idle", "isLive2DItem": "IsItem"},
		"PostProcessingEvent":              {"currentOnState": "Active"},
		"Live2DCubismEditorConnectedEvent": {"tryingToConnect": "Connecting", "connected": "Connected", "shouldSendParameters": "SendingParameters"},
	}
	for _, k := range eventKinds {
		t.Run(k.name, func(t *testing.T) {
			eachBool(t, k.example, fields[k.name], k.want, func(data string) (any, error) { return k.receive(t, k.name, data) })
		})
	}
}

// 空の文字と空の一覧は、項目がないこととは違う。
func TestR17_16_EmptyValues(t *testing.T) {
	if got, err := eventKinds[1].receive(t, "BackgroundChangedEvent", `{"backgroundName":""}`); got != any(BackgroundChangedEvent{}) || err != nil {
		t.Errorf("背景: %+v, %v", got, err)
	}
	got, err := eventKinds[4].receive(t, "ModelOutlineEvent", `{"modelID":"i","convexHull":[]}`)
	if !reflect.DeepEqual(got, ModelOutlineEvent{ModelID: "i"}) || err != nil {
		t.Errorf("輪郭: %+v, %v", got, err)
	}
}

func TestR17_16_Fields(t *testing.T) {
	for _, k := range eventKinds {
		t.Run(k.name, func(t *testing.T) {
			eachField(t, k.example, k.required, func(data string) error {
				got, err := k.receive(t, k.name, data)
				if err != nil && !reflect.ValueOf(got).IsZero() {
					t.Errorf("失敗したのに %+v を渡した", got)
				}
				return err
			})
		})
	}
}

func TestR17_15_Config(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := startEvents(t, nil)
		ctx := t.Context()
		var want []any
		add := func(name string, config object, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			want = append(want, object{"eventName": name, "subscribe": true, "config": config})
		}
		for _, f := range []struct {
			filter AnimationFilter
			config object
		}{
			{AnimationFilter{}, object{}},
			{AnimationFilter{IgnoreItems: true}, object{"ignoreLive2DItems": true}},
			{AnimationFilter{IgnoreIdle: true}, object{"ignoreIdleAnimations": true}},
		} {
			sub, err := c.SubscribeModelAnimation(ctx, f.filter)
			add("ModelAnimationEvent", f.config, err)
			sub.Unsubscribe(ctx)
			want = append(want, object{"eventName": "ModelAnimationEvent", "subscribe": false})
		}
		outline, err := c.SubscribeModelOutline(ctx, true)
		add("ModelOutlineEvent", object{"draw": true}, err)
		outline.Unsubscribe(ctx)
		want = append(want, object{"eventName": "ModelOutlineEvent", "subscribe": false})
		_, err = c.SubscribeModelOutline(ctx, false)
		add("ModelOutlineEvent", object{}, err)
		_, err = c.SubscribeTrackingStatus(ctx)
		add("TrackingStatusChangedEvent", object{}, err)
		if got := s.requests(); !reflect.DeepEqual(got, want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	})
}
