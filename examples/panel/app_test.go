package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tarou5511/vtubestudio-go/vtstest"
)

const ms = time.Millisecond

func akari() vtstest.Model {
	return vtstest.Model{ID: "m1", Name: "Akari", Loaded: true,
		Hotkeys:     []vtstest.Hotkey{{ID: "h1", Name: "Smile", Type: "ToggleExpression"}, {ID: "h2", Type: "TriggerAnimation"}},
		Expressions: []vtstest.Expression{{File: "Smile.exp3.json"}, {File: "Cry.exp3.json", Active: true}},
		ArtMeshes:   []vtstest.ArtMesh{{Name: "hair"}},
		Physics:     &vtstest.Physics{Enabled: true, Strength: 50}}
}

func hijiki() vtstest.Model {
	return vtstest.Model{ID: "m2", Name: "Hijiki", Loaded: true, Hotkeys: []vtstest.Hotkey{{ID: "h9", Name: "Wave"}}}
}

func newServer(t *testing.T) *vtstest.Server {
	t.Helper()
	s := vtstest.NewServer()
	t.Cleanup(s.Close)
	s.SetModels(akari())
	return s
}

// start は、待つ長さを短くした app を動かす。
func start(t *testing.T, s *vtstest.Server, store tokenStore, options ...func(*app)) *app {
	t.Helper()
	a := newApp(s.URL, store)
	a.retry, a.settle = 20*ms, 20*ms
	for _, set := range options {
		set(a)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("run が終わらない")
		}
	})
	return a
}

func current(t *testing.T, a *app) (s state) {
	t.Helper()
	if err := json.Unmarshal(a.snapshot(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// wait は、状態が ok になるまで、知らせを受けながら待つ。
func wait(t *testing.T, a *app, what string, ok func(state) bool) state {
	t.Helper()
	changed, stop := a.watch()
	defer stop()
	limit := time.After(3 * time.Second)
	for {
		s := current(t, a)
		if ok(s) {
			return s
		}
		select {
		case <-changed:
		case <-limit:
			t.Fatalf("%s にならない: %+v", what, s)
		}
	}
}

func waitPhase(t *testing.T, a *app, p phase) state {
	t.Helper()
	return wait(t, a, string(p), func(s state) bool { return s.Phase == p })
}

func ready(t *testing.T, s *vtstest.Server) *app {
	t.Helper()
	a := start(t, s, tokenStore{})
	waitPhase(t, a, phaseReady)
	return a
}

// eventually は、画面の状態に出ないことを待つ。
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(2 * ms) {
		if time.Now().After(end) {
			t.Fatalf("%s にならない", what)
		}
	}
}

// record は、s の前に立つ中継を作り、そのURLと、通った要求を返す関数を返す。
func record(t *testing.T, s *vtstest.Server) (url string, requests func(messageType string) []string) {
	t.Helper()
	var mu sync.Mutex
	var all []string
	pipe := func(ctx context.Context, from, to *websocket.Conn, seen func(string)) {
		for {
			kind, b, err := from.Read(ctx)
			if err != nil {
				return
			}
			seen(string(b))
			if to.Write(ctx, kind, b) != nil {
				return
			}
		}
	}
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer in.CloseNow()
		out, _, err := websocket.Dial(t.Context(), s.URL, nil)
		if err != nil {
			return
		}
		defer out.CloseNow()
		go func() {
			defer in.CloseNow()
			pipe(t.Context(), out, in, func(string) {})
		}()
		pipe(t.Context(), in, out, func(b string) { mu.Lock(); defer mu.Unlock(); all = append(all, b) })
	}))
	t.Cleanup(relay.Close)
	return "ws" + strings.TrimPrefix(relay.URL, "http"), func(messageType string) (list []string) {
		mu.Lock()
		defer mu.Unlock()
		for _, b := range all {
			if strings.Contains(b, `"messageType":"`+messageType+`"`) {
				list = append(list, b)
			}
		}
		return list
	}
}

func TestR35_7_TokenStore(t *testing.T) {
	t.Parallel()
	s := tokenStore{path: filepath.Join(t.TempDir(), "new", "token")}
	if token, err := s.load(); token != "" || err != nil {
		t.Errorf("保存する前: %q, %v", token, err)
	}
	for _, want := range []string{"first", "second"} {
		if err := s.save(want); err != nil {
			t.Fatal(err)
		}
		if token, err := s.load(); token != want || err != nil {
			t.Errorf("got %q, %v; want %q", token, err, want)
		}
	}
	files, err := os.ReadDir(filepath.Dir(s.path))
	if err != nil || len(files) != 1 {
		t.Errorf("一時ファイルが残った: %v, %v", files, err)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{s.path: 0o600, filepath.Dir(s.path): 0o700} {
			if info, err := os.Stat(path); err != nil {
				t.Error(err)
			} else if info.Mode().Perm() != want {
				t.Errorf("%s の権限 = %v", path, info.Mode())
			}
		}
	}
	folder := tokenStore{path: filepath.Dir(s.path)} // 置き換えられない
	if err := folder.save("x"); err == nil {
		t.Error("フォルダを置き換えた")
	}
	if files, err := os.ReadDir(filepath.Dir(folder.path)); err != nil || len(files) != 1 {
		t.Errorf("失敗した後に一時ファイルが残った: %v, %v", files, err)
	}
	if err := (tokenStore{}).save("x"); err != nil {
		t.Errorf("保存しない指定: %v", err)
	}
	if token, err := (tokenStore{}).load(); token != "" || err != nil {
		t.Errorf("保存しない指定: %q, %v", token, err)
	}
}

func TestR35_7_Reuse(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	store := tokenStore{path: filepath.Join(t.TempDir(), "token")}
	waitPhase(t, start(t, s, store), phaseReady)
	if token, err := store.load(); token == "" || err != nil {
		t.Fatalf("保存していない: %v", err)
	}
	s.Fail("AuthenticationTokenRequest", 50) // もう一度求めたら、許可がないことになる
	waitPhase(t, start(t, s, store), phaseReady)
}

func TestR35_7_CannotSave(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a := start(t, newServer(t), tokenStore{path: filepath.Join(file, "token")}) // フォルダを作れない
	if s := waitPhase(t, a, phaseReady); !strings.Contains(s.Notice, "保存") {
		t.Errorf("保存できないことを示さない: %+v", s)
	}
}

func TestR35_4_WaitForStart(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Refuse(true)
	a := start(t, s, tokenStore{})
	got := wait(t, a, "つながらない説明", func(s state) bool { return s.Phase == phaseOffline && s.Message != "" })
	for _, want := range []string{"起動", "ポート", "Allow Plugin API access"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("確かめる点に %s がない: %s", want, got.Message)
		}
	}
	time.Sleep(100 * ms) // 何度か失敗しても、試し続ける
	s.Refuse(false)
	if got := waitPhase(t, a, phaseReady); got.Message != "" {
		t.Errorf("つながった後の説明 = %q", got.Message)
	}
	if a := newApp("", tokenStore{}); a.limit != 5*time.Second || a.retry != 5*time.Second {
		t.Errorf("期限 = %v、間隔 = %v", a.limit, a.retry)
	}
}

// 返事をしない相手でも、期限が来たら示し、間を空けてから次を試す。
func TestR35_4_Silent(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var conns atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			conns.Add(1)
		}
	}()
	short := func(a *app) { a.limit, a.retry = 100*ms, time.Hour }
	a := start(t, newServer(t), tokenStore{}, short, func(a *app) { a.url = "ws://" + l.Addr().String() })
	wait(t, a, "つながらない説明", func(s state) bool { return strings.Contains(s.Message, "ポート") })
	time.Sleep(100 * ms)
	if n := conns.Load(); n != 1 {
		t.Errorf("待たずに %d回つないだ", n)
	}

	// つながった後に返事がなければ、起動やポートのせいにしない。
	for _, request := range []string{"AuthenticationRequest", "EventSubscriptionRequest"} {
		s := newServer(t)
		s.Silence(request)
		got := wait(t, start(t, s, tokenStore{}, short), request+" の説明", func(s state) bool { return s.Phase == phaseOffline && s.Message != "" })
		if !strings.Contains(got.Message, "応答") || strings.Contains(got.Message, "ポート") {
			t.Errorf("%s: %q", request, got.Message)
		}
	}
	s := newServer(t)
	s.Silence("HotkeysInCurrentModelRequest")
	wait(t, start(t, s, tokenStore{}, short), "一覧の説明", func(s state) bool { return s.Phase == phaseReady && strings.Contains(s.Stale, "応答") })
}

// 認証の返事がないだけなら、保存したトークンを捨てない。
func TestR35_6_KeepToken(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	store := tokenStore{path: filepath.Join(t.TempDir(), "token")}
	waitPhase(t, start(t, s, store), phaseReady)
	s.Fail("AuthenticationTokenRequest", 50) // もう一度求めたら、許可がないことになる
	s.Silence("AuthenticationRequest")
	a := start(t, s, store, func(a *app) { a.limit = 100 * ms })
	wait(t, a, "応答なし", func(s state) bool { return s.Phase == phaseOffline && s.Message != "" })
	s.Reset("AuthenticationRequest")
	waitPhase(t, a, phaseReady)
}

func TestR35_5_Asking(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Silence("AuthenticationTokenRequest")
	a := start(t, s, tokenStore{}, func(a *app) { a.limit = 200 * ms })
	waitPhase(t, a, phaseAsking)
	time.Sleep(400 * ms) // 人が答えるまで、期限を付けずに待つ
	if got := current(t, a); got.Phase != phaseAsking {
		t.Errorf("待っていない: %+v", got)
	}
	// 答える前に VTube Studio が終わっても、次につながったら求める。
	s.Reset("AuthenticationTokenRequest")
	s.Disconnect()
	waitPhase(t, a, phaseReady)
}

func TestR35_6_Denied(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Fail("AuthenticationTokenRequest", 50)
	a := start(t, s, tokenStore{})
	if got := waitPhase(t, a, phaseRefused); !strings.Contains(got.Message, "断られ") {
		t.Error("断られたことを示さない")
	}
	s.Reset("AuthenticationTokenRequest") // ここからは、求めれば許可される
	stays := func(when string) {
		t.Helper()
		time.Sleep(100 * ms)
		if got := waitPhase(t, a, phaseRefused); got.Phase != phaseRefused {
			t.Errorf("%s: %+v", when, got)
		}
	}
	stays("求められていない間")
	s.Refuse(true)
	s.Disconnect()
	waitPhase(t, a, phaseOffline) // 待っている間に切れたことも示す
	s.Refuse(false)
	stays("つなぎ直した後")
	if err := a.askPermission(); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, phaseReady)
	if err := a.askPermission(); err == nil {
		t.Error("許可があるのに、求められた")
	}
}

func TestR35_6_InvalidToken(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	store := tokenStore{path: filepath.Join(t.TempDir(), "token")}
	if err := store.save("old"); err != nil {
		t.Fatal(err)
	}
	a := start(t, s, store)
	waitPhase(t, a, phaseRefused)
	time.Sleep(100 * ms)
	waitPhase(t, a, phaseRefused)
	if err := a.askPermission(); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, phaseReady)
	if token, _ := store.load(); token == "old" {
		t.Error("新しいトークンを保存していない")
	}
	// 使っている間に許可が消えた。前に続けて押された分があっても、求めない。
	if err := a.setWind(t.Context(), true, 50); err != nil {
		t.Fatal(err)
	}
	a.ask <- struct{}{}
	s.RevokeTokens()
	s.Disconnect()
	wait(t, a, "許可なしと、風が終わった理由", func(s state) bool { return s.Phase == phaseRefused && !s.Wind.On && s.Wind.Stopped != "" })
	time.Sleep(100 * ms)
	waitPhase(t, a, phaseRefused)
	if err := a.askPermission(); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, phaseReady)
}

// 使っている間に許可を取り消された。接続は切れず、どの要求も50番になる。
func TestR35_6_Revoked(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := start(t, s, tokenStore{}, func(a *app) { a.retry = time.Hour }) // 「つながらない」として待たない
	waitPhase(t, a, phaseReady)
	s.RevokeTokens()
	s.Fail("HotkeyTriggerRequest", 50)
	if err := a.triggerHotkey(t.Context(), "h1"); err == nil {
		t.Error("許可がないのに成功した")
	}
	waitPhase(t, a, phaseRefused)
	time.Sleep(100 * ms)
	waitPhase(t, a, phaseRefused)
	s.Reset("HotkeyTriggerRequest")
	notify(a.revoked) // 同時に失敗した、ほかの操作の分
	if err := a.askPermission(); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, phaseReady)
	time.Sleep(100 * ms)
	waitPhase(t, a, phaseReady)
	// 何も押さなくても、保っている風で気づく。
	if err := a.setWind(t.Context(), true, 50); err != nil {
		t.Fatal(err)
	}
	s.RevokeTokens()
	s.Fail("SetCurrentModelPhysicsRequest", 50)
	if got := waitPhase(t, a, phaseRefused).Wind; got.On || got.Stopped == "" {
		t.Errorf("風が終わったことを示さない: %+v", got)
	}
}

func TestR35_8_Reconnect(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	if err := a.tint(t.Context(), "#ff0000"); err != nil {
		t.Fatal(err)
	}
	s.SetModels(hijiki())
	s.Disconnect()
	if got := waitPhase(t, a, phaseReconnecting); got.Color != "" { // 色は VTube Studio が戻す
		t.Errorf("切れた後の色 = %q", got.Color)
	}
	if err := a.triggerHotkey(t.Context(), "h1"); err == nil {
		t.Error("切れている間に操作できた")
	}
	got := waitPhase(t, a, phaseReady)
	if got.Model != "Hijiki" || len(got.Hotkeys) != 1 {
		t.Errorf("取り直していない: %+v", got)
	}
}

// つなぎ直した後に、通知だけ登録できなかった。
func TestR35_8_NoSubscription(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	if err := a.tint(t.Context(), "#ff0000"); err != nil {
		t.Fatal(err)
	}
	s.Fail("EventSubscriptionRequest", 9999)
	s.Disconnect()
	if got := waitPhase(t, a, phaseOffline); got.Color != "" {
		t.Errorf("切れた後の色 = %q", got.Color)
	}
	s.Reset("EventSubscriptionRequest")
	waitPhase(t, a, phaseReady)
	trigger(s, "h1", "Smile")
	wait(t, a, "通知", func(s state) bool { return len(s.Log) == 1 })
}

func TestR36_1_State(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	got := current(t, a)
	if !got.ModelLoaded || got.Model != "Akari" || got.Wind.On || got.Wind.Unavailable != "" ||
		!reflect.DeepEqual(got.Hotkeys, []hotkey{{"h1", "Smile", "ToggleExpression"}, {"h2", "", "TriggerAnimation"}}) ||
		!reflect.DeepEqual(got.Expressions, []expression{{"Smile.exp3.json", "Smile", false}, {"Cry.exp3.json", "Cry", true}}) {
		t.Errorf("got %+v", got)
	}
	s.SetModels()
	if got := current(t, ready(t, s)); got.ModelLoaded || got.Model != "" || len(got.Hotkeys)+len(got.Expressions) != 0 || got.Wind.Unavailable == "" {
		t.Errorf("モデルなし: %+v", got)
	}
}

func TestR36_2_Hotkey(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	if err := a.triggerHotkey(t.Context(), "h2"); err != nil {
		t.Fatal(err)
	}
	if got := s.Triggered(); len(got) != 1 || got[0].HotkeyID != "h2" {
		t.Errorf("実行 = %v", got)
	}
}

func TestR36_3_Expression(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	for _, on := range []bool{true, false} {
		if err := a.setExpression(t.Context(), "Smile.exp3.json", on); err != nil {
			t.Fatal(err)
		}
		wait(t, a, "切り替えた後の状態", func(s state) bool { return s.Expressions[0].Active == on && s.Expressions[1].Active })
	}
}

// 返事がなくても、実行されていることがある。今の状態を取り直す。
func TestR36_3_NoResponse(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := start(t, s, tokenStore{}, func(a *app) { a.limit = 200 * ms })
	waitPhase(t, a, phaseReady)
	s.Silence("ExpressionActivationRequest")
	m := akari()
	m.Expressions[0].Active = true
	s.SetModels(m)
	if err := a.setExpression(t.Context(), "Smile.exp3.json", true); err == nil {
		t.Error("応答がないのに成功した")
	}
	wait(t, a, "今の状態", func(s state) bool { return s.Expressions[0].Active })
}

func TestR36_4_Tint(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	for _, c := range []string{"#ff8000", ""} {
		if err := a.tint(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		if got := current(t, a).Color; got != c {
			t.Errorf("色 = %q, want %q", got, c)
		}
	}
	got := s.Tints()
	if len(got) != 2 || !got[0].Match.All || !got[1].Match.All || fmt.Sprint(got[0].Color, got[1].Color) != "{255 128 0 255} {255 255 255 255}" {
		t.Errorf("送った色 = %+v", got)
	}
	for _, c := range []string{"red", "#ff80", "#ff80000", "#gg0000", "ff8000", "xff8000", "#+f8000"} {
		if a.tint(t.Context(), c) == nil {
			t.Errorf("%q を受け付けた", c)
		}
	}
	if len(s.Tints()) != 2 || current(t, a).Color != "" {
		t.Error("誤った色で変わった")
	}
}

// winds は、送った風の強さを返す。
func winds(t *testing.T, s *vtstest.Server) (list []int) {
	t.Helper()
	for _, r := range s.SettingRequests() {
		var d struct {
			Strength []any `json:"strengthOverrides"`
			Wind     []struct {
				Value int  `json:"value"`
				Base  bool `json:"setBaseValue"`
			} `json:"windOverrides"`
		}
		if err := json.Unmarshal(r.Data, &d); err != nil || len(d.Strength) != 0 || len(d.Wind) != 1 || !d.Wind[0].Base {
			t.Fatalf("上書き = %s", r.Data)
		}
		list = append(list, d.Wind[0].Value)
	}
	return list
}

func TestR36_5_Wind(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	set := func(on bool, strength int) {
		t.Helper()
		if err := a.setWind(t.Context(), on, strength); err != nil {
			t.Fatal(err)
		}
		if got := current(t, a).Wind; got.On != on || on && got.Strength != strength || got.Stopped != "" {
			t.Errorf("風 = %+v", got)
		}
	}
	set(true, 0)
	eventually(t, "送り直し", func() bool { return len(winds(t, s)) >= 2 })
	set(true, 100)
	eventually(t, "強さの変更", func() bool { return slices.Contains(winds(t, s), 100) })
	set(false, 0)
	time.Sleep(50 * ms) // やめる直前の1件は、届くことがある
	n := len(winds(t, s))
	time.Sleep(700 * ms)
	if got := winds(t, s); len(got) != n {
		t.Errorf("やめた後も送った: %v", got)
	}
	set(false, 0)
	for _, strength := range []int{-1, 101} {
		if a.setWind(t.Context(), true, strength) == nil || current(t, a).Wind.On {
			t.Errorf("%d を受け付けた", strength)
		}
	}
	set(true, 30)
}

// 一覧を取り直せないことを示し、取り直せたら消す。
func TestR36_8_Stale(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Fail("ExpressionStateRequest", 9999)
	a := ready(t, s)
	if got := current(t, a); got.Stale == "" {
		t.Errorf("取得の失敗を示さない: %+v", got)
	}
	s.Reset("ExpressionStateRequest")
	trigger(s, "h1", "Smile")
	wait(t, a, "取り直し", func(s state) bool { return s.Stale == "" && len(s.Expressions) == 2 })
}

// 新しいモデルを取り直せなかった後、次の機会に、表情だけでなく全部を取り直す。
func TestR37_1_StaleModel(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	s.SetModels(hijiki())
	s.Fail("GetCurrentModelPhysicsRequest", 9999)
	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": true, "modelName": "Hijiki", "modelID": "m2"})
	wait(t, a, "古いという知らせ", func(s state) bool { return s.Stale != "" })
	s.Reset("GetCurrentModelPhysicsRequest")
	trigger(s, "h9", "Wave")
	if got := wait(t, a, "取り直し", func(s state) bool { return s.Stale == "" }); got.Model != "Hijiki" || len(got.Expressions) != 0 {
		t.Errorf("前のモデルと混ざった: %+v", got)
	}
}

// 風の操作が重なっても、待つ時間は1回分。
func TestR36_8_WindQueue(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := start(t, s, tokenStore{}, func(a *app) { a.limit = 300 * ms })
	waitPhase(t, a, phaseReady)
	s.Silence("GetCurrentModelPhysicsRequest")
	took := make(chan time.Duration)
	for range 4 {
		go func() {
			begin := time.Now()
			a.setWind(t.Context(), true, 50)
			took <- time.Since(begin)
		}()
	}
	for range 4 {
		if d := <-took; d > 550*ms {
			t.Errorf("%v かかった", d)
		}
	}
}

// 2つの画面から同時に操作しても、保つのは1つ。
func TestR36_5_Q2_WindTogether(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	done := make(chan error)
	for i := range 8 {
		go func() { done <- a.setWind(t.Context(), true, i) }()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if err := a.setWind(t.Context(), false, 0); err != nil {
		t.Error(err)
	}
	time.Sleep(50 * ms) // やめる直前の1件は、届くことがある
	n := len(winds(t, s))
	time.Sleep(700 * ms)
	if got := winds(t, s); len(got) != n {
		t.Errorf("保っているものが残った: %v", got[n:])
	}
}

func TestR36_6_WindUnavailable(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	disabled, none := akari(), akari()
	disabled.Physics.Enabled = false
	none.Physics = nil
	reasons := map[string]bool{}
	for _, m := range []vtstest.Model{disabled, none} {
		s.SetModels(m)
		a := ready(t, s)
		reason := current(t, a).Wind.Unavailable
		if reason == "" || a.setWind(t.Context(), true, 50) == nil || current(t, a).Wind.On {
			t.Errorf("使えないのに有効になった: %+v", current(t, a).Wind)
		}
		reasons[reason] = true
	}
	if len(reasons) != 2 {
		t.Errorf("理由を見分けられない: %v", reasons)
	}
	// 利用者が画面を見ている間に、物理演算を有効か無効にした。通知はない。
	s.SetModels(akari())
	a := ready(t, s)
	s.SetModels(disabled)
	if a.setWind(t.Context(), true, 50) == nil || current(t, a).Wind.Unavailable == "" {
		t.Error("無効にされたことに気づかない")
	}
	s.SetModels(akari())
	if err := a.setWind(t.Context(), true, 50); err != nil || current(t, a).Wind.Unavailable != "" {
		t.Errorf("有効に戻されたことに気づかない: %v", err)
	}
	if n := len(winds(t, s)); n != 1 {
		t.Errorf("送った数 = %d", n)
	}
}

func TestR36_7_WindStopped(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	if err := a.setWind(t.Context(), true, 50); err != nil {
		t.Fatal(err)
	}
	s.Fail("SetCurrentModelPhysicsRequest", 702)
	got := wait(t, a, "風が終わる", func(s state) bool { return !s.Wind.On }).Wind
	if !strings.Contains(got.Stopped, "ほかのプラグイン") {
		t.Errorf("理由 = %q", got.Stopped)
	}
	s.Reset("SetCurrentModelPhysicsRequest")
	if err := a.setWind(t.Context(), true, 50); err != nil {
		t.Fatal(err)
	}
	if got := current(t, a).Wind; !got.On || got.Stopped != "" {
		t.Errorf("もう一度有効にした後 = %+v", got)
	}
}

func TestR36_8_Failures(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := start(t, s, tokenStore{}, func(a *app) { a.limit = 200 * ms })
	waitPhase(t, a, phaseReady)
	ctx := t.Context()
	for _, tt := range []struct {
		request, want string
		call          func() error
	}{
		{"HotkeyTriggerRequest", "ホットキー", func() error { return a.triggerHotkey(ctx, "h1") }},
		{"ExpressionActivationRequest", "表情", func() error { return a.setExpression(ctx, "Smile.exp3.json", true) }},
		{"ColorTintRequest", "色", func() error { return a.tint(ctx, "#000000") }},
		{"SetCurrentModelPhysicsRequest", "風", func() error { return a.setWind(ctx, true, 1) }},
	} {
		s.Fail(tt.request, 9999)
		if err := tt.call(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s の失敗: %v", tt.request, err)
		}
		s.Silence(tt.request)
		begin := time.Now()
		if err := tt.call(); err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "応答") ||
			!strings.Contains(err.Error(), "届いて") { // 届いて、実行されたかもしれない
			t.Errorf("%s の応答なし: %v", tt.request, err)
		}
		if d := time.Since(begin); d > time.Second {
			t.Errorf("%s: %v かかった", tt.request, d)
		}
		if got := current(t, a); tt.request == "ColorTintRequest" && got.Color != "" || got.Wind.On {
			t.Errorf("%s: 失敗したのに、変わったと示した: %+v", tt.request, got)
		}
		s.Reset(tt.request)
		if err := tt.call(); err != nil {
			t.Errorf("%s: 失敗の後に使えない: %v", tt.request, err)
		}
	}
	if n := len(s.Triggered()); n != 1 {
		t.Errorf("ホットキーの実行 = %d回", n)
	}
}

// 絞り込まずに登録し、失敗した操作は送り直さない。
func TestR36_8_R37_2_Requests(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	url, requests := record(t, s)
	a := start(t, s, tokenStore{}, func(a *app) { a.url = url })
	waitPhase(t, a, phaseReady)
	list := requests("EventSubscriptionRequest")
	if len(list) != 2 || !slices.ContainsFunc(list, func(b string) bool {
		return strings.Contains(b, "HotkeyTriggeredEvent") && strings.Contains(b, `"config":{}`)
	}) {
		t.Errorf("登録 = %v", list)
	}
	s.Fail("HotkeyTriggerRequest", 200)
	if err := a.triggerHotkey(t.Context(), "h1"); err == nil || !strings.Contains(err.Error(), "多すぎ") {
		t.Errorf("err = %v", err)
	}
	time.Sleep(50 * ms)
	if n := len(requests("HotkeyTriggerRequest")); n != 1 {
		t.Errorf("%d回送った", n)
	}
}

func TestR37_1_ModelChanged(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	if err := a.tint(t.Context(), "#ff0000"); err != nil {
		t.Fatal(err)
	}
	s.SetModels(hijiki())
	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": true, "modelName": "hijiki", "modelID": "m2"})
	got := wait(t, a, "新しいモデル", func(s state) bool { return s.Model == "Hijiki" && s.Wind.Unavailable != "" && s.Color == "" })
	if len(got.Hotkeys) != 1 || len(got.Expressions) != 0 {
		t.Errorf("一覧 = %+v", got)
	}
	s.SetModels()
	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": false, "modelName": "hijiki", "modelID": "m2"})
	wait(t, a, "モデルなし", func(s state) bool { return !s.ModelLoaded && len(s.Hotkeys) == 0 })
	// 取り外した直後は、前のモデルの表情が返ることがある(docs/protocol.md)。
	s.SetModels(akari())
	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": true, "modelName": "Akari", "modelID": "m1"})
	wait(t, a, "モデル", func(s state) bool { return len(s.Expressions) == 2 })
	s.SetModels()
	s.Respond("ExpressionStateRequest", map[string]any{"modelLoaded": true, "modelName": "Akari", "modelID": "m1",
		"expressions": []any{map[string]any{"name": "Smile", "file": "Smile.exp3.json", "active": true}}})
	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": false, "modelName": "Akari", "modelID": "m1"})
	if got := wait(t, a, "モデルなし", func(s state) bool { return !s.ModelLoaded }); len(got.Expressions) != 0 {
		t.Errorf("取り外したモデルの表情が残った: %+v", got.Expressions)
	}
}

func trigger(s *vtstest.Server, id, name string) {
	s.Emit("HotkeyTriggeredEvent", map[string]any{"hotkeyID": id, "hotkeyName": name, "hotkeyAction": "ToggleExpression", "hotkeyFile": "",
		"hotkeyTriggeredByAPI": false, "modelID": "m1", "modelName": "Akari", "isLive2DItem": false})
}

func TestR37_2_Log(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	begin := time.Now().Add(-time.Second)
	for i := range 51 {
		trigger(s, "h", fmt.Sprint("name", i))
	}
	trigger(s, "h2", "") // 名前がなければ、IDを出す
	got := wait(t, a, "記録", func(s state) bool { return len(s.Log) > 0 && s.Log[0].Name == "h2" }).Log
	if len(got) != 50 || got[1].Name != "name50" || got[49].Name != "name2" || got[0].Time.Before(begin) || got[0].Time.After(time.Now()) {
		t.Errorf("%d件: %v", len(got), got)
	}
	// 通知の後に変わった表情も、取り直して示す。
	trigger(s, "h1", "Smile")
	m := akari()
	m.Expressions[0].Active = true
	s.SetModels(m)
	wait(t, a, "表情", func(s state) bool { return s.Expressions[0].Active })
	if d := newApp("", tokenStore{}).settle; d != 100*ms {
		t.Errorf("取り直すまで = %v", d)
	}
}
