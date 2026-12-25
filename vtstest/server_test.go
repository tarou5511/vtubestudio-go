package vtstest

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	plugin      = `"pluginName":"My Cool Plugin","pluginDeveloper":"My Name"`
	tokenType   = "AuthenticationTokenRequest"
	authType    = "AuthenticationRequest"
	stateType   = "APIStateRequest"
	tokenLength = 64 // 公式の上限
)

func start(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s := NewServer()
	t.Cleanup(s.Close)
	return s, dial(t, s)
}

func dial(t *testing.T, s *Server) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(t.Context(), s.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func write(t *testing.T, c *websocket.Conn, id, messageType, data string) {
	t.Helper()
	raw(t, c, fmt.Sprintf(`{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","requestID":%q,"messageType":%q,"data":{%s}}`,
		id, messageType, data))
}

func raw(t *testing.T, c *websocket.Conn, s string) {
	t.Helper()
	if err := c.Write(t.Context(), websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

type answer struct {
	APIName     string
	APIVersion  string
	Timestamp   int64
	RequestID   string
	MessageType string
	Data        map[string]any
}

func receive(t *testing.T, c *websocket.Conn) answer {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var a answer
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	if typ != websocket.MessageText || a.APIName != "VTubeStudioPublicAPI" || a.APIVersion != "1.0" || a.Timestamp < 1e12 {
		t.Errorf("封筒の項目が違う: %s", b)
	}
	return a
}

func ask(t *testing.T, c *websocket.Conn, messageType, data string) answer {
	t.Helper()
	write(t, c, "MyID", messageType, data)
	a := receive(t, c)
	if a.RequestID != "MyID" {
		t.Errorf("requestID = %q", a.RequestID)
	}
	return a
}

func wantError(t *testing.T, a answer, id float64) {
	t.Helper()
	if msg, _ := a.Data["message"].(string); a.MessageType != "APIError" || a.Data["errorID"] != id || msg == "" {
		t.Errorf("got %+v, want error %v", a, id)
	}
}

func authenticated(t *testing.T, c *websocket.Conn) bool {
	t.Helper()
	a := ask(t, c, stateType, "")
	if v, _ := a.Data["vTubeStudioVersion"].(string); a.MessageType != "APIStateResponse" || a.Data["active"] != true || v == "" {
		t.Errorf("got %+v", a)
	}
	return a.Data["currentSessionAuthenticated"].(bool)
}

func getToken(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	a := ask(t, c, tokenType, plugin)
	token, _ := a.Data["authenticationToken"].(string)
	if a.MessageType != "AuthenticationTokenResponse" || token == "" || len(token) > tokenLength {
		t.Fatalf("got %+v", a)
	}
	return token
}

func auth(t *testing.T, c *websocket.Conn, token string) bool {
	t.Helper()
	a := ask(t, c, authType, plugin+`,"authenticationToken":"`+token+`"`)
	if r, _ := a.Data["reason"].(string); a.MessageType != "AuthenticationResponse" || r == "" {
		t.Errorf("got %+v", a)
	}
	return a.Data["authenticated"].(bool)
}

func TestR7_1_R7_3_AuthenticationFlow(t *testing.T) {
	s, c := start(t)
	if authenticated(t, c) {
		t.Error("初めから認証済みになっている")
	}
	token := getToken(t, c)
	if auth(t, c, "not-issued") || authenticated(t, c) {
		t.Error("発行していないトークンで認証できた")
	}
	if !auth(t, c, token) || !authenticated(t, c) {
		t.Error("発行したトークンで認証できない")
	}
	if getToken(t, c) == token {
		t.Error("同じトークンを2回発行した")
	}
	// 認証は接続ごと。トークンは次の接続でも使える。
	c2 := dial(t, s)
	if authenticated(t, c2) {
		t.Error("新しい接続が認証済みになっている")
	}
	if !auth(t, c2, token) {
		t.Error("次の接続でトークンが使えない")
	}
}

func TestR7_2_Permission(t *testing.T) {
	s, c := start(t)
	getToken(t, c) // 初めは許可
	s.Fail(tokenType, 50)
	wantError(t, ask(t, c, tokenType, plugin), 50)
	s.Silence(tokenType)
	write(t, c, "ignored", tokenType, plugin)
	authenticated(t, c) // 次に届くのは、こちらの応答
	s.Reset(tokenType)
	getToken(t, c)
}

func TestR7_4_Fail(t *testing.T) {
	s, c := start(t)
	for _, id := range []float64{0, 1, 99999} {
		s.Fail(stateType, int(id))
		wantError(t, ask(t, c, stateType, ""), id)
	}
	getToken(t, c) // 他の種類には影響しない
	s.Reset(stateType)
	authenticated(t, c)
}

func TestR7_5_Disconnect(t *testing.T) {
	s, c := start(t)
	c2 := dial(t, s)
	token := getToken(t, c)
	s.Disconnect()
	for _, c := range []*websocket.Conn{c, c2} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
			t.Errorf("切れていない: %v", err)
		}
		cancel()
	}
	if !auth(t, dial(t, s), token) {
		t.Error("つなぎ直した後にトークンが使えない")
	}
}

// つながった直後でも、切り損ねない。
func TestR7_5_DisconnectRightAfterDial(t *testing.T) {
	s := NewServer()
	defer s.Close()
	for i := range 100 {
		c := dial(t, s)
		s.Disconnect()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
			t.Fatalf("%d回目で切れていない: %v", i, err)
		}
		cancel()
		c.CloseNow()
	}
}

// サーバーを閉じた後に、接続が残らない。
func TestR7_5_CloseRightAfterDial(t *testing.T) {
	for i := range 20 {
		s := NewServer()
		c := dial(t, s)
		s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
			t.Fatalf("%d回目で切れていない: %v", i, err)
		}
		cancel()
		c.CloseNow()
	}
}

func TestR7_6_Silence(t *testing.T) {
	s, c := start(t)
	s.Silence(stateType)
	write(t, c, "ignored", stateType, "")
	getToken(t, c) // 接続は保たれ、他の種類には応答する
	s.Reset(stateType)
	authenticated(t, c)
}

func TestR7_1_InvalidRequests(t *testing.T) {
	_, c := start(t)
	for _, tt := range []struct {
		name, body string
		id         float64
	}{
		{"JSON", `{`, 2},
		{"apiName", `{"apiName":"x","apiVersion":"1.0","requestID":"a","messageType":"APIStateRequest"}`, 3},
		{"apiVersion", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"9","requestID":"a","messageType":"APIStateRequest"}`, 4},
		{"messageType", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","requestID":"a","messageType":"NoSuchRequest"}`, 8}, // 認証前は、種類より先に認証を見る
		{"no messageType", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","requestID":"a"}`, 8},
		{"no token", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{` + plugin + `}}`, 100},
		{"no name", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{"pluginDeveloper":"a","authenticationToken":"b"}}`, 101},
		{"no developer", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{"pluginName":"a","authenticationToken":"b"}}`, 102},
		{"empty token", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{"pluginName":"a","pluginDeveloper":"a","authenticationToken":""}}`, 100},
		{"empty name", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{"pluginName":"","pluginDeveloper":"a","authenticationToken":"b"}}`, 101},
		{"empty developer", `{"apiName":"VTubeStudioPublicAPI","apiVersion":"1.0","messageType":"AuthenticationRequest","data":{"pluginName":"a","pluginDeveloper":"","authenticationToken":"b"}}`, 102},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw(t, c, tt.body)
			wantError(t, receive(t, c), tt.id)
		})
	}
	if !auth(t, c, getToken(t, c)) {
		t.Fatal("認証できない")
	}
	wantError(t, ask(t, c, "NoSuchRequest", ""), 7)
	wantError(t, ask(t, c, "", ""), 6)
}

// 同じ誤りを両方に入れないように、vts を使わない。
func TestR7_1_DoesNotImportVTS(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Skip("go list を実行できない:", err)
	}
	for pkg := range strings.Lines(string(out)) {
		if strings.TrimSpace(pkg) == "github.com/tarou5511/vtubestudio-go" {
			t.Error("vts を使っている")
		}
	}
}
