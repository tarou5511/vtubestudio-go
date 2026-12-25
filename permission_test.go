package vts

import (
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
