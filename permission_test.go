package vts

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

const permission = `{"grantSuccess":true,"requestedPermission":"LoadCustomImagesAsItems",
	"permissions":[{"name":"LoadCustomImagesAsItems","granted":true},{"name":"ControlNDISettings","granted":false}]}`

func TestR30_1_R30_2_R30_4_RequestPermission(t *testing.T) {
	for name, want := range map[string]string{PermissionLoadImages: "LoadCustomImagesAsItems", PermissionControlNDI: "ControlNDISettings", "New": "New"} {
		wantRequest(t, "PermissionRequest", permission, object{"requestedPermission": want},
			func(c *Client) error { return c.RequestPermission(t.Context(), name) })
	}
	err := respond(t, "PermissionResponse", `{"grantSuccess":false,"requestedPermission":"a","permissions":[]}`).RequestPermission(t.Context(), "a")
	if !errors.Is(err, ErrPermissionDenied) || errors.Is(err, ErrPermissionRequired) || errors.Is(err, ErrUnexpectedResponse) {
		t.Errorf("断られた: %v", err)
	}
	notSent(t, func(c *Client) error { return c.RequestPermission(t.Context(), "") })
}

func TestR30_3_Permissions(t *testing.T) {
	// 一覧では grantSuccess を見ない。
	const response = `{"grantSuccess":false,"requestedPermission":"","permissions":[{"name":"LoadCustomImagesAsItems","granted":true},{"name":"ControlNDISettings","granted":false}]}`
	wantRequest(t, "PermissionRequest", response, object{"requestedPermission": ""}, func(c *Client) error {
		got, err := c.Permissions(t.Context())
		if !reflect.DeepEqual(got, []Permission{{"LoadCustomImagesAsItems", true}, {"ControlNDISettings", false}}) {
			t.Errorf("got %+v", got)
		}
		return err
	})
}

func TestR30_5_MissingFields(t *testing.T) {
	eachResponseField(t, "PermissionResponse", permission, []string{"grantSuccess"},
		func(c *Client) error { return c.RequestPermission(t.Context(), "a") })
	eachResponseField(t, "PermissionResponse", permission, []string{"permissions", "permissions.name"},
		func(c *Client) error { _, err := c.Permissions(t.Context()); return err })
}

func TestR30_6_NeverAsksByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				reply(c, m.id(), "APIError", `{"errorID":9,"message":"m"}`)
				return true
			}
		})
		if _, err := c.LoadItemImage(t.Context(), ItemImage{Data: []byte{1}}, ItemOptions{}); !errors.Is(err, ErrPermissionRequired) {
			t.Error(err)
		}
		time.Sleep(time.Minute)
		if got := w.arrivals(1); !slices.Equal(got, []string{"ItemLoad"}) {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}

// userAnswers は、利用者が画面で答えるまで待つ要求。
var userAnswers = []struct {
	kind string
	call func(context.Context, *Client) error
}{
	{"ItemLoad", func(ctx context.Context, c *Client) error {
		_, err := c.LoadItemImage(ctx, ItemImage{FileName: "my-badge.png", Data: []byte{1}}, ItemOptions{})
		return err
	}},
	{"Permission", func(ctx context.Context, c *Client) error { return c.RequestPermission(ctx, PermissionLoadImages) }},
	{"ArtMeshSelection", func(ctx context.Context, c *Client) error {
		_, err := c.SelectArtMeshes(ctx, ArtMeshSelection{})
		return err
	}},
}

// 利用者が答えない間も、ほかの要求は進む。中断するとすぐに戻り、切れると失敗し、つなぎ直しても
// 送り直さない。
func TestR26_1_R26_5_R30_1_R31_1_WhileUserAnswers(t *testing.T) {
	for _, tt := range userAnswers {
		for _, how := range []string{"cancel", "cut"} {
			t.Run(tt.kind+"/"+how, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, w := startWorld(t)
					mustAuth(t, c, "token")
					w.set(func() {
						w.reply = func(_ int, _ *websocket.Conn, m message) bool { return m["messageType"] == tt.kind+"Request" }
					})
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					done := make(chan error, 1)
					go func() { done <- tt.call(ctx, c) }()
					time.Sleep(time.Hour)
					if err := c.MoveModel(t.Context(), ModelMove{X: new(0.0)}); err != nil {
						t.Errorf("待つ間の要求: %v", err)
					}
					want := context.Canceled
					if how == "cancel" {
						cancel()
					} else {
						want = ErrDisconnected
						w.cut()
					}
					synctest.Wait()
					select {
					case err := <-done:
						if !errors.Is(err, want) {
							t.Errorf("err = %v、%v のはず", err, want)
						}
					default:
						t.Fatal("戻らない")
					}
					time.Sleep(time.Minute)
					if got := w.arrivals(1); !slices.Equal(got, []string{"Authentication", tt.kind, "MoveModel"}) {
						t.Errorf("届いた要求 = %v", got)
					}
					if got := w.arrivals(2); how == "cut" && !slices.Equal(got, []string{"Authentication"}) {
						t.Errorf("つなぎ直した後に届いた要求 = %v", got)
					}
				})
			})
		}
	}
}

func TestR30_1_R30_2_AsksOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, w := startWorld(t)
		w.set(func() {
			w.reply = func(_ int, c *websocket.Conn, m message) bool {
				reply(c, m.id(), "PermissionResponse", `{"grantSuccess":false}`)
				return true
			}
		})
		if err := c.RequestPermission(t.Context(), "a"); !errors.Is(err, ErrPermissionDenied) {
			t.Error(err)
		}
		time.Sleep(time.Minute)
		if got := w.arrivals(1); !slices.Equal(got, []string{"Permission"}) {
			t.Errorf("届いた要求 = %v", got)
		}
	})
}
