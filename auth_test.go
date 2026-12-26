package vts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/tarou5511/vtubestudio-go/vtstest"
)

const (
	tokenType = "AuthenticationTokenRequest"
	authType  = "AuthenticationRequest"
	secret    = "adcd-123-ef09-some-token-string-abcd"
)

var plugin = Plugin{Name: "My Cool Plugin", Developer: "My Name"}

// exchange は、fn が送った最初の要求を返す。サーバーは決まった応答を返す。
func exchange(t *testing.T, messageType, data string, fn func(*Client)) message {
	t.Helper()
	sent := make(chan message, 1)
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) { // 何度もつなぐので、本物のポートは使わない
		m := read(c)
		sent <- m
		reply(c, m.id(), messageType, data)
		for m := read(c); m != nil; m = read(c) { // 待たせずに失敗させる
			t.Errorf("2つ目の要求を送った: %v", m["messageType"])
			reply(c, m.id(), messageType, data)
		}
	}))
	fn(c)
	return await(t, sent)
}

func TestR4_1_R4_2_R4_3_RequestToken(t *testing.T) {
	icon := []byte{0x89, 'P', 'N', 'G', 0, 0xff, 0xfe}
	tests := []struct {
		name string
		icon []byte
		want map[string]any
	}{
		{"no icon", nil, map[string]any{"pluginName": "My Cool Plugin", "pluginDeveloper": "My Name"}},
		{"empty icon", []byte{}, map[string]any{"pluginName": "My Cool Plugin", "pluginDeveloper": "My Name"}},
		{"icon", icon, map[string]any{"pluginName": "My Cool Plugin", "pluginDeveloper": "My Name",
			"pluginIcon": base64.StdEncoding.EncodeToString(icon)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := exchange(t, "AuthenticationTokenResponse", `{"authenticationToken":"`+secret+`"}`, func(c *Client) {
				p := plugin
				p.Icon = tt.icon
				if token, err := c.RequestToken(t.Context(), p); err != nil || token != secret {
					t.Errorf("got %q, %v", token, err)
				}
			})
			if m["messageType"] != tokenType || !reflect.DeepEqual(m["data"], any(tt.want)) {
				t.Errorf("送った要求: %v", m)
			}
		})
	}
}

// 大きいアイコンでも、偽のサーバーが切らない。
func TestR4_2_LargeIcon(t *testing.T) {
	_, c := fakeVTS(t)
	p := plugin
	p.Icon = make([]byte, 1<<20)
	if _, err := c.RequestToken(t.Context(), p); err != nil {
		t.Error(err)
	}
}

func TestR5_4_TokenMissing(t *testing.T) {
	for _, data := range []string{`{}`, `{"authenticationToken":""}`, `{"authenticationToken":5}`, `null`} {
		token, err := respond(t, "AuthenticationTokenResponse", data).RequestToken(t.Context(), plugin)
		if !errors.Is(err, ErrUnexpectedResponse) || token != "" {
			t.Errorf("%s: got %q, %v", data, token, err)
		}
	}
}

func TestR4_4_Authenticate(t *testing.T) {
	m := exchange(t, "AuthenticationResponse", `{"authenticated":true,"reason":"Token valid."}`, func(c *Client) {
		if err := c.Authenticate(t.Context(), Plugin{"My Cool Plugin", "My Name", []byte("icon")}, secret); err != nil {
			t.Error(err)
		}
	})
	want := map[string]any{"pluginName": "My Cool Plugin", "pluginDeveloper": "My Name", "authenticationToken": secret}
	if m["messageType"] != authType || !reflect.DeepEqual(m["data"], any(want)) {
		t.Errorf("送った要求: %v", m)
	}
}

func TestR4_5_NotAuthenticated(t *testing.T) {
	err := respond(t, "AuthenticationResponse", `{"authenticated":false,"reason":"Token revoked."}`).
		Authenticate(t.Context(), plugin, secret)
	var auth *AuthError
	if !errors.As(err, &auth) || auth.Reason != "Token revoked." || !strings.Contains(err.Error(), "Token revoked.") {
		t.Errorf("err = %v", err)
	}
	if errors.Is(err, ErrUnexpectedResponse) || errors.Is(err, ErrDisconnected) {
		t.Errorf("他の失敗と見分けられない: %v", err)
	}
}

func TestR5_4_AuthenticatedMissing(t *testing.T) {
	for _, data := range []string{`{}`, `{"reason":"x"}`, `{"authenticated":null}`, `{"authenticated":"true"}`} {
		err := respond(t, "AuthenticationResponse", data).Authenticate(t.Context(), plugin, secret)
		var auth *AuthError
		if !errors.Is(err, ErrUnexpectedResponse) || errors.As(err, &auth) {
			t.Errorf("%s: err = %v", data, err)
		}
	}
}

func fakeVTS(t *testing.T) (*vtstest.Server, *Client) {
	t.Helper()
	s := vtstest.NewServer()
	t.Cleanup(s.Close)
	return s, mustDial(t, &Options{URL: s.URL})
}

func TestR4_6_NoAutomaticToken(t *testing.T) {
	s, c := fakeVTS(t)
	s.Fail(tokenType, 50) // 求めれば、拒否になって分かる
	var auth *AuthError
	if err := c.Authenticate(t.Context(), plugin, "old"); !errors.As(err, &auth) {
		t.Fatalf("err = %v", err)
	}
	s.Reset(tokenType)
	token, err := c.RequestToken(t.Context(), plugin) // 同じ接続を使える
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Authenticate(t.Context(), plugin, token); err != nil {
		t.Fatal(err)
	}
	if st, err := c.APIState(t.Context()); err != nil || !st.Authenticated {
		t.Errorf("got %+v, %v", st, err)
	}
}

// script は、要求の種類ごとに、決めた応答を順に返すサーバー。届いた種類を記録する。
// 応答が "cut" なら切断、"hang" なら何も返さない。
func script(t *testing.T, answers map[string][]string) (*Client, func() []string) {
	t.Helper()
	log := make(chan string, 100)
	c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			typ := m["messageType"].(string)
			if typ == authType {
				log <- "auth:" + m["data"].(map[string]any)["authenticationToken"].(string)
			} else {
				log <- "token"
			}
			a := answers[typ][0]
			answers[typ] = answers[typ][1:]
			switch {
			case a == "cut":
				return
			case a == "hang":
			case strings.Contains(a, "errorID"):
				reply(c, m.id(), "APIError", a)
			default:
				reply(c, m.id(), strings.TrimSuffix(typ, "Request")+"Response", a)
			}
		}
	})})
	return c, func() []string {
		var got []string
		for {
			select {
			case s := <-log:
				got = append(got, s)
			default:
				return got
			}
		}
	}
}

func TestR4_7_R4_8_R4_9_R4_10_Login(t *testing.T) {
	const (
		yes    = `{"authenticated":true,"reason":"ok"}`
		no     = `{"authenticated":false,"reason":"bad"}`
		issue  = `{"authenticationToken":"NEW"}`
		denied = `{"errorID":50,"message":"denied"}`
		broken = `{"errorID":0,"message":"internal"}`
	)
	isAuth := func(err error) bool { var e *AuthError; return errors.As(err, &e) }
	is := func(target error) func(error) bool { return func(err error) bool { return errors.Is(err, target) } }
	isAPI := func(id int) func(error) bool {
		return func(err error) bool { var e *APIError; return errors.As(err, &e) && e.ID == id }
	}
	tests := []struct {
		name          string
		saved         string
		tokens, auths []string // それぞれの要求への応答
		want          string
		wantErr       func(error) bool
		wantLog       []string
	}{
		{"R4.7 saved token works", "OLD", nil, []string{yes}, "OLD", nil, []string{"auth:OLD"}},
		{"R4.8 no saved token", "", []string{issue}, []string{yes}, "NEW", nil, []string{"token", "auth:NEW"}},
		{"R4.8 saved token is invalid", "OLD", []string{issue}, []string{no, yes}, "NEW", nil, []string{"auth:OLD", "token", "auth:NEW"}},
		{"R4.8 denied without saved token", "", []string{denied}, nil, "", is(ErrTokenDenied), []string{"token"}},
		{"R4.8 denied after invalid token", "OLD", []string{denied}, []string{no}, "OLD", is(ErrTokenDenied), []string{"auth:OLD", "token"}},
		{"R4.8 new token is invalid", "OLD", []string{issue}, []string{no, no}, "NEW", isAuth, []string{"auth:OLD", "token", "auth:NEW"}},
		{"R4.9 API error", "OLD", nil, []string{broken}, "OLD", isAPI(0), []string{"auth:OLD"}},
		{"R4.9 disconnected", "OLD", nil, []string{"cut"}, "OLD", is(ErrDisconnected), []string{"auth:OLD"}},
		{"R4.9 deadline", "OLD", nil, []string{"hang"}, "OLD", is(context.DeadlineExceeded), []string{"auth:OLD"}},
		{"R4.9 unexpected response", "OLD", nil, []string{`{}`}, "OLD", is(ErrUnexpectedResponse), []string{"auth:OLD"}},
		{"R4.10 API error with new token", "", []string{issue}, []string{broken}, "NEW", isAPI(0), []string{"token", "auth:NEW"}},
		{"R4.10 disconnected with new token", "", []string{issue}, []string{"cut"}, "NEW", is(ErrDisconnected), []string{"token", "auth:NEW"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, log := script(t, map[string][]string{tokenType: tt.tokens, authType: tt.auths})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			if tt.name == "R4.9 deadline" {
				ctx, cancel = context.WithTimeout(t.Context(), 200*time.Millisecond)
			}
			defer cancel()
			got, err := c.Login(ctx, plugin, tt.saved)
			if got != tt.want {
				t.Errorf("token = %q, want %q", got, tt.want)
			}
			if (tt.wantErr == nil && err != nil) || (tt.wantErr != nil && !tt.wantErr(err)) {
				t.Errorf("err = %v", err)
			}
			if l := log(); !reflect.DeepEqual(l, tt.wantLog) {
				t.Errorf("送った要求 %v, want %v", l, tt.wantLog)
			}
		})
	}
}

// 相手がトークンを文に入れて返しても、失敗の文や値の表示に出さない。
func TestQ1_TokenNotInErrors(t *testing.T) {
	leak := "echo " + secret
	tests := []struct {
		name string
		h    func(*websocket.Conn, message)
	}{
		{"auth error", func(c *websocket.Conn, m message) {
			reply(c, m.id(), "AuthenticationResponse", `{"authenticated":false,"reason":"`+leak+`"}`)
		}},
		{"API error", func(c *websocket.Conn, m message) {
			reply(c, m.id(), "APIError", `{"errorID":0,"message":"`+leak+`"}`)
		}},
		{"messageType", func(c *websocket.Conn, m message) { reply(c, m.id(), leak, `{}`) }},
		{"missing field", func(c *websocket.Conn, m message) {
			reply(c, m.id(), "AuthenticationResponse", `{"x":"`+leak+`"}`)
		}},
		{"invalid JSON", func(c *websocket.Conn, m message) { send(c, `{"x":"`+leak) }},
		{"close reason", func(c *websocket.Conn, m message) { c.Close(websocket.StatusPolicyViolation, leak) }},
	}
	for _, how := range []string{"passed", "received"} {
		for _, tt := range tests {
			t.Run(how+"/"+tt.name, func(t *testing.T) {
				c := mustDial(t, &Options{URL: rawServer(t, func(c *websocket.Conn) {
					if how == "received" {
						reply(c, read(c).id(), "AuthenticationTokenResponse", `{"authenticationToken":"`+secret+`"}`)
					}
					tt.h(c, read(c))
					drain(c)
				})})
				var err error
				if how == "passed" {
					err = c.Authenticate(t.Context(), plugin, secret)
				} else {
					if _, err := c.RequestToken(t.Context(), plugin); err != nil {
						t.Fatal(err)
					}
					_, err = c.APIState(t.Context()) // 別の要求の失敗にも出さない
				}
				if err == nil {
					t.Fatal("no error")
				}
				noSecret(t, err)
				if c.Err() != nil {
					noSecret(t, c.Err())
				}
				for e := err; e != nil; e = errors.Unwrap(e) {
					noSecret(t, e)
				}
			})
		}
	}
}

// 一方が他方の先頭と同じトークンでも、残りを出さない。
func TestQ1_OverlappingTokens(t *testing.T) {
	c := respond(t, "AuthenticationResponse", `{"authenticated":false,"reason":"bad `+secret+`"}`)
	c.Authenticate(t.Context(), plugin, secret[:8])
	err := c.Authenticate(t.Context(), plugin, secret)
	if err == nil || strings.Contains(err.Error(), secret[8:]) {
		t.Errorf("err = %v", err)
	}
}

// Client を表示しても、トークンが出ない。
func TestQ1_TokenNotInPrintedClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
			reply(c, read(c).id(), "AuthenticationTokenResponse", `{"authenticationToken":"`+secret+`"}`)
			reply(c, read(c).id(), "AuthenticationResponse", `{"authenticated":true}`)
			drain(c)
		}))
		token, err := c.RequestToken(t.Context(), plugin)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Authenticate(t.Context(), plugin, token); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // 通信ライブラリの後片付けと重ならないように待つ
		noSecret(t, c)
	})
}

func noSecret(t *testing.T, v any) {
	t.Helper()
	type app struct{ v any }
	var b bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
		fmt.Fprintf(&b, verb+"\n", v)
		fmt.Fprintf(&b, verb+"\n", app{v})
	}
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "v", v)
	slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "v", v)
	j, _ := json.Marshal(v)
	b.Write(j)
	if s := b.String(); strings.Contains(s, secret) || strings.Contains(s, fmt.Sprintf("%x", secret)) {
		t.Errorf("トークンが出ている (%T): %.300s", v, s)
	}
}
