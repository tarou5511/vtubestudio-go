package vts

import (
	"errors"
	"testing"

	"github.com/coder/websocket"
)

// respond は、どの要求にも同じ応答を返すサーバーにつなぐ。
func respond(t *testing.T, messageType, data string) *Client {
	t.Helper()
	return mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			reply(c, m.id(), messageType, data)
		}
	})})
}

func TestR3_1_R2_3_APIState(t *testing.T) {
	tests := []struct {
		name, data string
		want       APIState
	}{
		{"official example", `{"active":true,"vTubeStudioVersion":"1.9.0","currentSessionAuthenticated":false}`,
			APIState{Active: true, Version: "1.9.0", Authenticated: false}},
		{"other values", `{"active":false,"vTubeStudioVersion":"1.35.10","currentSessionAuthenticated":true}`,
			APIState{Active: false, Version: "1.35.10", Authenticated: true}},
		{"unknown field", `{"active":true,"vTubeStudioVersion":"2","currentSessionAuthenticated":true,"new":{"a":1}}`,
			APIState{Active: true, Version: "2", Authenticated: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := respond(t, "APIStateResponse", tt.data).APIState(t.Context())
			if err != nil || got != tt.want {
				t.Errorf("got %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestR5_4_APIStateMissingFields(t *testing.T) {
	for _, data := range []string{
		`{"vTubeStudioVersion":"1.9.0","currentSessionAuthenticated":false}`,
		`{"active":true,"currentSessionAuthenticated":false}`,
		`{"active":true,"vTubeStudioVersion":"1.9.0"}`,
		`{"active":"true","vTubeStudioVersion":"1.9.0","currentSessionAuthenticated":false}`,
		`{}`, `null`, `[]`,
	} {
		t.Run(data, func(t *testing.T) {
			got, err := respond(t, "APIStateResponse", data).APIState(t.Context())
			if !errors.Is(err, ErrUnexpectedResponse) || got != (APIState{}) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

// 認証していなくても、ライブラリは止めずに送る。
func TestR3_2_APIStateBeforeAuthentication(t *testing.T) {
	sent := make(chan message, 1)
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		m := read(c)
		sent <- m
		reply(c, m.id(), "APIStateResponse", `{"active":true,"vTubeStudioVersion":"1.9.0","currentSessionAuthenticated":false}`)
		drain(c)
	})})
	if _, err := c.APIState(t.Context()); err != nil {
		t.Error(err)
	}
	m := await(t, sent)
	if m["messageType"] != "APIStateRequest" {
		t.Errorf("messageType = %v", m["messageType"])
	}
	if _, ok := m["data"]; ok {
		t.Errorf("公式の例にない data がある: %v", m["data"])
	}
}
