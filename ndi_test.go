package vts

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

const ndiConfig = `{"setNewConfig":true,"ndiActive":true,"useNDI5":true,"useCustomResolution":true,"customWidthNDI":1024,"customHeightNDI":512}`

func TestR34_1_R34_2_R34_3_NDI(t *testing.T) {
	want := NDIConfig{Active: true, NDI5: true, CustomResolution: true, Width: 1024, Height: 512}
	check := func(got NDIConfig, err error) error {
		if got != want {
			t.Errorf("got %+v", got)
		}
		return err
	}
	wantRequest(t, "NDIConfigRequest", ndiConfig, object{"setNewConfig": false}, func(c *Client) error { return check(c.NDI(t.Context())) })
	for _, tt := range []struct {
		config NDIConfig
		want   object
	}{
		{want, object{"setNewConfig": true, "ndiActive": true, "useNDI5": true, "useCustomResolution": true, "customWidthNDI": 1024.0, "customHeightNDI": 512.0}},
		{NDIConfig{}, object{"setNewConfig": true, "ndiActive": false, "useNDI5": false, "useCustomResolution": false, "customWidthNDI": -1.0, "customHeightNDI": -1.0}},
		{NDIConfig{Active: true}, object{"setNewConfig": true, "ndiActive": true, "useNDI5": false, "useCustomResolution": false, "customWidthNDI": -1.0, "customHeightNDI": -1.0}},
		{NDIConfig{NDI5: true}, object{"setNewConfig": true, "ndiActive": false, "useNDI5": true, "useCustomResolution": false, "customWidthNDI": -1.0, "customHeightNDI": -1.0}},
	} {
		wantRequest(t, "NDIConfigRequest", ndiConfig, tt.want, func(c *Client) error {
			want := want
			if tt.config.Width == 0 { // 指定しなければ、応答に値があっても0にする
				want.Width, want.Height = 0, 0
			}
			got, err := c.SetNDI(t.Context(), tt.config)
			if got != want {
				t.Errorf("%+v: got %+v", tt.config, got)
			}
			return err
		})
	}
	for _, size := range [][2]int{{1024, 0}, {0, 512}, {-1, -1}, {-1, 512}, {1024, -1}} {
		notSent(t, func(c *Client) error {
			_, err := c.SetNDI(t.Context(), NDIConfig{Width: size[0], Height: size[1]})
			return err
		})
	}
	eachBool(t, ndiConfig, map[string]string{"setNewConfig": "", "ndiActive": "Active", "useNDI5": "NDI5", "useCustomResolution": "CustomResolution"}, want,
		func(data string) (any, error) { return respond(t, "NDIConfigResponse", data).NDI(t.Context()) })
}

// 幅と高さを変えないと、実機は -1 を返す。そのまま次の変更に渡せるように、0にする。
func TestR34_2_UnchangedResolution(t *testing.T) {
	unchanged := strings.NewReplacer("1024", "-1", "512", "-1").Replace(ndiConfig)
	wantRequest(t, "NDIConfigRequest", unchanged, object{"setNewConfig": true, "ndiActive": true, "useNDI5": true, "useCustomResolution": true,
		"customWidthNDI": -1.0, "customHeightNDI": -1.0}, func(c *Client) error {
		want := NDIConfig{Active: true, NDI5: true, CustomResolution: true}
		got, err := c.SetNDI(t.Context(), want)
		if got != want {
			t.Errorf("got %+v", got)
		}
		return err
	})
}

func TestR34_4_MissingFields(t *testing.T) {
	required := []string{"ndiActive", "useNDI5", "useCustomResolution", "customWidthNDI", "customHeightNDI"}
	eachResponseField(t, "NDIConfigResponse", ndiConfig, required, func(c *Client) error { _, err := c.NDI(t.Context()); return err })
	eachResponseField(t, "NDIConfigResponse", ndiConfig, required, func(c *Client) error { _, err := c.SetNDI(t.Context(), NDIConfig{}); return err })
}

// 失敗しても、待ったり、送り直したり、許可を求めたりしない。
func TestR34_5_NoRetry(t *testing.T) {
	for id, want := range map[string]error{"550": ErrNDICooldown, "9": ErrPermissionRequired} {
		synctest.Test(t, func(t *testing.T) {
			c, w := startWorld(t)
			w.set(func() {
				w.reply = func(_ int, c *websocket.Conn, m message) bool {
					reply(c, m.id(), "APIError", `{"errorID":`+id+`,"message":"m"}`)
					return true
				}
			})
			if _, err := c.NDI(t.Context()); !errors.Is(err, want) {
				t.Errorf("%s: %v", id, err)
			}
			if _, err := c.SetNDI(t.Context(), NDIConfig{Active: true}); !errors.Is(err, want) || time.Since(w.start) != 0 {
				t.Errorf("%s: %v 後に %v", id, time.Since(w.start), err)
			}
			time.Sleep(time.Minute)
			if got := w.arrivals(1); len(got) != 2 || got[0] != "NDIConfig" || got[1] != "NDIConfig" {
				t.Errorf("%s: 届いた要求 = %v", id, got)
			}
		})
	}
}
