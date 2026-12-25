package vts

import (
	"context"
	"errors"
	"image/color"
	"math"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

const artMeshes = `{"modelLoaded":true,"numberOfArtMeshNames":5,"numberOfArtMeshTags":2,
	"artMeshNames":["ArtMesh1","ArtMesh2","HairFront1","HairFront2","SomeArtMesh"],"artMeshTags":["my_tag","SomeOtherTag"],
	"numberOfArtMeshGroups":2,"artMeshGroups":[
	{"groupID":"5c1dc47c3b7447efa3cdd1bca56f4c27","groupName":"Model Hair","numberOfArtMeshesInGroup":2,"artMeshNames":["hair_1","hair_2"]},
	{"groupID":"2ed325b7d3dd4f92af8dbc1c47cd3143","groupName":"empty_group_test","numberOfArtMeshesInGroup":0,"artMeshNames":[]}]}`

func TestR22_1_ArtMeshes(t *testing.T) {
	want := ArtMeshList{ModelLoaded: true, Names: []string{"ArtMesh1", "ArtMesh2", "HairFront1", "HairFront2", "SomeArtMesh"},
		Tags: []string{"my_tag", "SomeOtherTag"}, Groups: []ArtMeshGroup{
			{ID: "5c1dc47c3b7447efa3cdd1bca56f4c27", Name: "Model Hair", ArtMeshes: []string{"hair_1", "hair_2"}},
			{ID: "2ed325b7d3dd4f92af8dbc1c47cd3143", Name: "empty_group_test", ArtMeshes: []string{}}}}
	wantRequest(t, "ArtMeshListRequest", artMeshes, nil, func(c *Client) error {
		got, err := c.ArtMeshes(t.Context())
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		return err
	})
}

func TestR22_2_NoModel(t *testing.T) {
	got, err := respond(t, "ArtMeshListResponse", `{"modelLoaded":false,"artMeshNames":[],"artMeshTags":[],"artMeshGroups":[]}`).ArtMeshes(t.Context())
	if err != nil || got.ModelLoaded || len(got.Names)+len(got.Tags)+len(got.Groups) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestR22_3_MissingFields(t *testing.T) {
	eachResponseField(t, "ArtMeshListResponse", artMeshes, []string{"modelLoaded", "artMeshNames"},
		func(c *Client) error { _, err := c.ArtMeshes(t.Context()); return err })
}

func TestR22_4_R22_5_R22_7_Tint(t *testing.T) {
	white := color.NRGBA{255, 255, 255, 255}
	whiteJSON := object{"colorR": 255.0, "colorG": 255.0, "colorB": 255.0, "colorA": 255.0}
	for _, tt := range []struct {
		name        string
		tint        Tint
		match       ArtMeshMatch
		color, want object
	}{
		{"official example", Tint{Color: color.NRGBA{255, 150, 0, 255}, MixWithLighting: new(1.0)},
			ArtMeshMatch{Numbers: []int{1, 3, 5}, Names: []string{"eye_white_left", "eye_white_right"}, NamesContaining: []string{"mouth"},
				TagsContaining: []string{"MyTag"}, GroupIDs: []string{"5c1dc47c3b7447efa3cdd1bca56f4c27"}},
			object{"colorR": 255.0, "colorG": 150.0, "colorB": 0.0, "colorA": 255.0, "mixWithSceneLightingColor": 1.0},
			object{"artMeshNumber": []any{1.0, 3.0, 5.0}, "nameExact": []any{"eye_white_left", "eye_white_right"}, "nameContains": []any{"mouth"},
				"tagContains": []any{"MyTag"}, "artMeshGroupIDExact": []any{"5c1dc47c3b7447efa3cdd1bca56f4c27"}}},
		{"all, zero mix", Tint{Color: color.NRGBA{1, 2, 3, 4}, MixWithLighting: new(0.0)}, ArtMeshMatch{All: true},
			object{"colorR": 1.0, "colorG": 2.0, "colorB": 3.0, "colorA": 4.0, "mixWithSceneLightingColor": 0.0}, object{"tintAll": true}},
		{"number zero", Tint{Color: white}, ArtMeshMatch{Numbers: []int{0}}, whiteJSON, object{"artMeshNumber": []any{0.0}}},
		{"name", Tint{Color: white}, ArtMeshMatch{Names: []string{"a"}}, whiteJSON, object{"nameExact": []any{"a"}}},
		{"part of name", Tint{Color: white}, ArtMeshMatch{NamesContaining: []string{"a"}}, whiteJSON, object{"nameContains": []any{"a"}}},
		{"tag", Tint{Color: white}, ArtMeshMatch{Tags: []string{"a"}}, whiteJSON, object{"tagExact": []any{"a"}}},
		{"part of tag", Tint{Color: white}, ArtMeshMatch{TagsContaining: []string{"a"}}, whiteJSON, object{"tagContains": []any{"a"}}},
		{"group", Tint{Color: white}, ArtMeshMatch{GroupIDs: []string{"a"}}, whiteJSON, object{"artMeshGroupIDExact": []any{"a"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantRequest(t, "ColorTintRequest", `{"matchedArtMeshes":3}`, object{"colorTint": tt.color, "artMeshMatcher": tt.want}, func(c *Client) error {
				n, err := c.TintArtMeshes(t.Context(), tt.tint, tt.match)
				if n != 3 {
					t.Errorf("%d個", n)
				}
				return err
			})
		})
	}
	if n, err := respond(t, "ColorTintResponse", `{"matchedArtMeshes":0}`).TintArtMeshes(t.Context(), Tint{}, ArtMeshMatch{All: true}); n != 0 || err != nil {
		t.Errorf("0個: %d, %v", n, err)
	}
	eachResponseField(t, "ColorTintResponse", `{"matchedArtMeshes":3}`, []string{"matchedArtMeshes"}, func(c *Client) error {
		_, err := c.TintArtMeshes(t.Context(), Tint{}, ArtMeshMatch{All: true})
		return err
	})
}

func TestR22_6_R22_7_InvalidTint(t *testing.T) {
	all := ArtMeshMatch{All: true}
	for _, tt := range []struct {
		tint  Tint
		match ArtMeshMatch
	}{
		{Tint{}, ArtMeshMatch{}},
		{Tint{}, ArtMeshMatch{Numbers: []int{}, Names: []string{}, NamesContaining: []string{}, Tags: []string{}, TagsContaining: []string{}, GroupIDs: []string{}}},
		{Tint{MixWithLighting: new(math.NaN())}, all},
		{Tint{MixWithLighting: new(math.Inf(1))}, all},
	} {
		notSent(t, func(c *Client) error { _, err := c.TintArtMeshes(t.Context(), tt.tint, tt.match); return err })
	}
}

func TestR22_8_NoTintAfterReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		mustAuth(t, c, "token")
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				if m["messageType"] != "ColorTintRequest" {
					return false
				}
				reply(c, m.id(), "ColorTintResponse", `{"matchedArtMeshes":1}`)
				return true
			}
		})
		if _, err := c.TintArtMeshes(t.Context(), Tint{}, ArtMeshMatch{All: true}); err != nil {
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

const selection = `{"success":true,"activeArtMeshes":["D_BROW_00","D_EYE_BALL_03"],"inactiveArtMeshes":["D_EAR_06"]}`

func TestR31_1_R31_2_R31_4_SelectArtMeshes(t *testing.T) {
	for _, tt := range []struct {
		selection ArtMeshSelection
		want      object
	}{
		{ArtMeshSelection{Count: 5, Selected: []string{"D_BODY_00", "D_ARM_R_05"}, Text: "This text is shown over the ArtMesh selection list.",
			Help: "This text is shown when the user presses the ? button."},
			object{"requestedArtMeshCount": 5.0, "activeArtMeshes": []any{"D_BODY_00", "D_ARM_R_05"},
				"textOverride": "This text is shown over the ArtMesh selection list.", "helpOverride": "This text is shown when the user presses the ? button."}},
		{ArtMeshSelection{}, object{"requestedArtMeshCount": 0.0}},
	} {
		wantRequest(t, "ArtMeshSelectionRequest", selection, tt.want, func(c *Client) error {
			got, err := c.SelectArtMeshes(t.Context(), tt.selection)
			if !reflect.DeepEqual(got, ArtMeshChoice{Selected: []string{"D_BROW_00", "D_EYE_BALL_03"}, Rest: []string{"D_EAR_06"}}) {
				t.Errorf("got %+v", got)
			}
			return err
		})
	}
	notSent(t, func(c *Client) error {
		_, err := c.SelectArtMeshes(t.Context(), ArtMeshSelection{Count: -1})
		return err
	})
}

func TestR31_3_R31_5_Canceled(t *testing.T) {
	for _, data := range []string{`{"success":false}`, `{"success":false,"activeArtMeshes":["a"],"inactiveArtMeshes":["b"]}`} {
		got, err := respond(t, "ArtMeshSelectionResponse", data).SelectArtMeshes(t.Context(), ArtMeshSelection{})
		if !errors.Is(err, ErrSelectionCanceled) || !reflect.DeepEqual(got, ArtMeshChoice{}) {
			t.Errorf("%s: got %+v, %v", data, got, err)
		}
	}
	eachResponseField(t, "ArtMeshSelectionResponse", selection, []string{"success", "activeArtMeshes"},
		func(c *Client) error { _, err := c.SelectArtMeshes(t.Context(), ArtMeshSelection{}); return err })
}

// 利用者が選んでいる間も、ほかの要求は進み、中断するとすぐに戻る。
func TestR31_1_WhileSelecting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			w.reply = func(_ int, _ *websocket.Conn, m message) bool { return m["messageType"] == "ArtMeshSelectionRequest" }
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { _, err := c.SelectArtMeshes(ctx, ArtMeshSelection{}); done <- err }()
		time.Sleep(time.Hour)
		if err := c.MoveModel(t.Context(), ModelMove{X: new(0.0)}); err != nil {
			t.Errorf("選んでいる間の要求: %v", err)
		}
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		default:
			t.Error("中断しても戻らない")
		}
	})
}
