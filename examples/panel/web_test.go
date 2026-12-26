package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// serve は、app の画面を配り、そのURLを返す。
func serve(t *testing.T, a *app) string {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	port := s.Listener.Addr().(*net.TCPAddr).Port
	s.Config.Handler = a.handler(port)
	s.Start()
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func request(t *testing.T, method, url, body string, header ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		if r.Header.Set(header[i], header[i+1]); header[i] == "Host" {
			r.Host = header[i+1]
		}
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// events は、画面と同じように /events を読む。
func events(t *testing.T, url string) <-chan state {
	t.Helper()
	res, err := http.Get(url + "/events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		t.Fatalf("/events: %d %s", res.StatusCode, ct)
	}
	c := make(chan state, 1000)
	go func() {
		defer close(c)
		for r := bufio.NewScanner(res.Body); r.Scan(); {
			if data, ok := strings.CutPrefix(r.Text(), "data: "); ok {
				var s state
				if json.Unmarshal([]byte(data), &s) == nil {
					c <- s
				}
			}
		}
	}()
	return c
}

func next(t *testing.T, c <-chan state, ok func(state) bool) state {
	t.Helper()
	limit := time.After(3 * time.Second)
	for {
		select {
		case s, open := <-c:
			if !open {
				t.Fatal("配信が終わった")
			}
			if ok(s) {
				return s
			}
		case <-limit:
			t.Fatal("届かない")
		}
	}
}

func TestR37_3_R37_4_SameState(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	url := serve(t, a)
	first, second := events(t, url), events(t, url)
	for _, c := range []<-chan state{first, second} {
		if got := next(t, c, func(state) bool { return true }); got.Phase != phaseReady || got.Model != "Akari" { // 最初の1通で、すべて分かる
			t.Errorf("最初の1通 = %+v", got)
		}
	}
	if code, body := request(t, "POST", url+"/api/tint", `{"color":"#00ff00"}`); code != 204 || body != "" {
		t.Errorf("色: %d %s", code, body)
	}
	for _, c := range []<-chan state{first, second, events(t, url)} {
		next(t, c, func(s state) bool { return s.Color == "#00ff00" })
	}
}

func TestR36_2_R36_3_R36_5_R36_8_API(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	a := ready(t, s)
	url := serve(t, a) + "/api/"
	for path, body := range map[string]string{"hotkey": `{"id":"h1"}`, "expression": `{"file":"Smile.exp3.json","active":true}`, "wind": `{"on":true,"strength":70}`} {
		if code, b := request(t, "POST", url+path, body); code != 204 {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	got := wait(t, a, "表情", func(s state) bool { return s.Expressions[0].Active })
	if len(s.Triggered()) != 1 || !got.Wind.On || got.Wind.Strength != 70 {
		t.Errorf("操作の後 = %+v", got)
	}
	failed := func(path, body, want string) {
		t.Helper()
		code, b := request(t, "POST", url+path, body)
		var e struct{ Error string }
		if json.Unmarshal([]byte(b), &e); code < 400 || !strings.Contains(e.Error, want) || e.Error == "" {
			t.Errorf("%s %.40s: %d %s", path, body, code, b)
		}
	}
	failed("hotkey", `{"id":"none"}`, "ホットキー")
	failed("permission", `{}`, "")
	failed("wind", `{`, "")
	failed("wind", `{"on":false,"later":"`+strings.Repeat("a", 5000)+`"}`, "") // 4KBまで
}

// 頼んだ画面が閉じても、操作を途中でやめず、結果をほかの画面に示す。
func TestR37_3_ViewerLeaves(t *testing.T) {
	t.Parallel()
	ctx, leave := context.WithCancel(t.Context())
	r := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	action(func(ctx context.Context, _ struct{}) error { leave(); return ctx.Err() }).ServeHTTP(w, r)
	if w.Code != 204 {
		t.Errorf("途中でやめた: %d %s", w.Code, w.Body)
	}
}

func TestR35_7_NoConfigDir(t *testing.T) {
	for _, k := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(k, "")
	}
	s := newServer(t)
	url, _, quit := launch(t, "-port", "0", "-vts", s.URL)
	got := next(t, events(t, url), func(s state) bool { return s.Phase == phaseReady })
	if !strings.Contains(got.Notice, "保存") {
		t.Errorf("保存できないことを示さない: %+v", got)
	}
	if _, err := quit(); err != nil {
		t.Error(err)
	}
}

func TestR38_1_R38_2_Refuse(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	url := serve(t, ready(t, s))
	port := url[strings.LastIndex(url, ":"):]
	const press = `{"id":"h1"}`
	for name, h := range map[string][]string{
		"ほかのサイト":          {"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"},
		"古いブラウザのほかのサイト":   {"Origin", "https://evil.example"},
		"ほかのポート":          {"Origin", "http://127.0.0.1:1", "Sec-Fetch-Site", "same-site"},
		"名前の付け替え":         {"Host", "evil.example" + port, "Origin", "http://evil.example" + port, "Sec-Fetch-Site", "same-origin"},
		"名前の付け替え、ポートなし":   {"Host", "evil.example"},
		"ほかの機器のアドレス":      {"Host", "192.168.1.5" + port},
		"同じPCの、ほかのポートの名前": {"Host", "127.0.0.1:1"},
	} {
		if code, _ := request(t, "POST", url+"/api/hotkey", press, h...); code != 403 {
			t.Errorf("%s: %d", name, code)
		}
	}
	for _, path := range []string{"/", "/events"} {
		if code, _ := request(t, "GET", url+path, "", "Host", "evil.example"+port); code != 403 {
			t.Errorf("ほかの名前で %s を読めた: %d", path, code)
		}
	}
	if code, _ := request(t, "GET", url+"/api/hotkey", press); code != 405 {
		t.Errorf("GETでの操作: %d", code)
	}
	if n := len(s.Triggered()); n != 0 {
		t.Fatalf("断ったのに %d 回実行した", n)
	}
	for i, h := range [][]string{{"Origin", url, "Sec-Fetch-Site", "same-origin"}, {"Host", "localhost" + port, "Origin", "http://localhost" + port}} {
		if code, b := request(t, "POST", url+"/api/hotkey", press, h...); code != 204 || len(s.Triggered()) != i+1 {
			t.Errorf("この画面からの操作 %v: %d %s", h, code, b)
		}
	}
}

func TestR38_3_NoToken(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	store := tokenStore{path: filepath.Join(t.TempDir(), "token")}
	a := start(t, s, store)
	waitPhase(t, a, phaseReady)
	token, err := store.load()
	if err != nil || len(token) < 10 {
		t.Fatal("トークンがない")
	}
	if bytes.Contains(a.snapshot(), []byte(token)) {
		t.Error("状態にトークンがある")
	}
	broken := tokenStore{path: filepath.Join(store.path, "token")}
	if err := broken.save(token); err == nil || strings.Contains(err.Error(), token) {
		t.Error("保存の失敗の文が違う")
	}
	// 保存に失敗した、切れた、無効になった後も出さない。
	url, requests := record(t, s)
	a = start(t, s, broken, func(a *app) { a.url = url })
	old := token
	check := func(p phase) state {
		t.Helper()
		got := waitPhase(t, a, p)
		b, _ := json.Marshal(got)
		for _, m := range regexp.MustCompile(`"authenticationToken":"([^"]+)"`).FindAllStringSubmatch(strings.Join(requests("AuthenticationRequest"), ""), -1) {
			if token = m[1]; bytes.Contains(b, []byte(token)) {
				t.Errorf("%s の状態にトークンがある", p)
			}
		}
		return got
	}
	if s := check(phaseReady); s.Notice == "" || token == old {
		t.Error("保存に失敗していないか、新しいトークンを見つけられない")
	}
	s.RevokeTokens()
	s.Disconnect()
	check(phaseReconnecting)
	check(phaseRefused)
}

// 画面は、届いた文字を文字のまま入れる。ブラウザでの見え方は、手で確かめる。
func TestR38_4_Q4_Page(t *testing.T) {
	t.Parallel()
	url := serve(t, newApp("", tokenStore{}))
	for path, want := range map[string]string{"/": "text/html", "/app.js": "text/javascript", "/style.css": "text/css"} {
		res, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), want) || len(b) == 0 {
			t.Errorf("%s: %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
		if h := res.Header; h.Get("Content-Security-Policy") != "default-src 'self'; frame-ancestors 'none'" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: 守る指定 = %v", path, h)
		}
		if m := regexp.MustCompile(`(?i)innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(|https?://|data:|\son\w+="|<script>|\sstyle="`).Find(b); m != nil {
			t.Errorf("%s に %s がある", path, m)
		}
	}
	names := []string{`<img src=x onerror=alert(1)>`, `"&'`}
	s := newServer(t)
	m := akari()
	m.Name, m.Hotkeys[0].Name = names[0], names[1]
	s.SetModels(m)
	if got := current(t, ready(t, s)); got.Model != names[0] || got.Hotkeys[0].Name != names[1] {
		t.Errorf("名前が変わった: %+v", got)
	}
}

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.b.Write(p) }
func (b *buffer) String() string              { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

// launch は、main と同じ手順で起動し、画面のURLと、終わらせて結果を返す関数を返す。
func launch(t *testing.T, args ...string) (url string, out *buffer, quit func() (time.Duration, error)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	out = &buffer{}
	done := make(chan error, 1)
	go func() { done <- run(ctx, args, out) }()
	eventually(t, "URLの表示", func() bool {
		url = regexp.MustCompile(`http://127\.0\.0\.1:\d+`).FindString(out.String())
		return url != ""
	})
	return url, out, func() (time.Duration, error) {
		begin := time.Now()
		cancel()
		select {
		case err := <-done:
			return time.Since(begin), err
		case <-time.After(10 * time.Second):
			t.Fatal("終わらない")
			return 0, nil
		}
	}
}

// useConfigDir は、設定のフォルダを一時のものに変える。
func useConfigDir(t *testing.T) string {
	dir := t.TempDir()
	for _, k := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(k, dir)
	}
	return dir
}

func countFiles(t *testing.T, dir string) (n int) {
	t.Helper()
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestR35_1_R35_2_R35_9_R38_1_Run(t *testing.T) {
	dir := useConfigDir(t)
	s := newServer(t)
	before := runtime.NumGoroutine()
	url, out, quit := launch(t, "-port", "0", "-vts", s.URL)
	c := events(t, url)
	next(t, c, func(s state) bool { return s.Phase == phaseReady && !s.Demo })
	if code, body := request(t, "POST", url+"/api/wind", `{"on":true,"strength":10}`); code != 204 {
		t.Fatal(body)
	}
	// ほかの機器から見えるアドレスでは、待ち受けていない。
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		if ip, ok := addr.(*net.IPNet); ok && ip.IP.IsGlobalUnicast() && ip.IP.To4() != nil {
			if c, err := net.DialTimeout("tcp", ip.IP.String()+url[strings.LastIndex(url, ":"):], time.Second); err == nil {
				c.Close()
				t.Error("ほかの機器から見えるアドレスで待ち受けている")
			}
		}
	}
	if countFiles(t, dir) != 1 {
		t.Error("設定のフォルダにトークンを保存していない")
	}
	if d, err := quit(); err != nil || d > 2*time.Second {
		t.Errorf("%v かかって %v", d, err)
	}
	time.Sleep(50 * ms)
	n := len(winds(t, s))
	time.Sleep(600 * ms)
	if got := len(winds(t, s)); got != n {
		t.Error("終わった後も風を送った")
	}
	b, err := os.ReadFile(func() (p string) {
		filepath.WalkDir(dir, func(q string, d os.DirEntry, _ error) error {
			if !d.IsDir() {
				p = q
			}
			return nil
		})
		return p
	}())
	if err != nil || strings.Contains(out.String(), strings.TrimSpace(string(b))) {
		t.Error("標準出力にトークンがある")
	}
	http.DefaultClient.CloseIdleConnections()
	eventually(t, "goroutineの終わり", func() bool { return runtime.NumGoroutine() <= before+2 })
}

func TestR35_2_R35_3_BadArguments(t *testing.T) {
	if defaultPort != 8787 { // R35.1
		t.Errorf("初めのポート = %d", defaultPort)
	}
	useConfigDir(t)
	used, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer used.Close()
	port := fmt.Sprint(used.Addr().(*net.TCPAddr).Port)
	for _, tt := range []struct {
		args []string
		want string
	}{{[]string{"-port", port}, "-port"}, {[]string{"-port", "70000"}, "-port"}, {[]string{"-vts", "localhost:8001"}, "ws://"}, {[]string{"-demo", "-vts", "ws://localhost:8001"}, "-demo"},
		{[]string{"-none"}, "none"}, {[]string{"extra"}, "extra"}} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		if err := run(ctx, tt.args, io.Discard); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: %v", tt.args, err)
		}
		cancel()
	}
}

// 閉じる返事をしない相手でも、5秒以内に終わる。
func TestR35_9_Unresponsive(t *testing.T) {
	useConfigDir(t)
	release := make(chan struct{})
	accepted := make(chan struct{}, 10)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		accepted <- struct{}{}
		<-release
	}))
	defer s.Close()
	defer close(release)
	url, _, quit := launch(t, "-port", "0", "-vts", "ws"+strings.TrimPrefix(s.URL, "http"))
	<-accepted
	next(t, events(t, url), func(s state) bool { return s.Phase == phaseAsking })
	if d, err := quit(); err != nil || d >= 5*time.Second || quitLimit >= 5*time.Second {
		t.Errorf("%v かかって %v", d, err)
	}
}

func TestR39_1_R39_2_Demo(t *testing.T) {
	dir := useConfigDir(t)
	url, _, quit := launch(t, "-demo", "-port", "0")
	c := events(t, url)
	s := next(t, c, func(s state) bool { return s.Phase == phaseReady })
	if !s.Demo || !s.ModelLoaded || len(s.Hotkeys) < 3 || len(s.Expressions) < 2 || s.Wind.Unavailable != "" {
		t.Errorf("用意したもの = %+v", s)
	}
	post := func(path, format string, args ...any) {
		t.Helper()
		if code, b := request(t, "POST", url+"/api/"+path, fmt.Sprintf(format, args...)); code != 204 {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	press := func(s state, kind string) hotkey {
		t.Helper()
		for _, h := range s.Hotkeys {
			if h.Type == kind {
				post("hotkey", `{"id":%q}`, h.ID)
				return h
			}
		}
		t.Fatalf("%s がない", kind)
		return hotkey{}
	}
	post("tint", `{"color":"#ff0000"}`)
	post("wind", `{"on":true,"strength":50}`)
	post("expression", `{"file":%q,"active":%v}`, s.Expressions[1].File, !s.Expressions[1].Active)

	// ホットキーで表情が切り替わり、記録に残る。画面で変えた表情は変わらない。
	h := press(s, "ToggleExpression")
	got := next(t, c, func(n state) bool {
		return len(n.Log) == 1 && n.Log[0].Name == h.Name && n.Expressions[0].Active != s.Expressions[0].Active
	})
	if got.Expressions[1].Active == s.Expressions[1].Active || got.Color == "" || !got.Wind.On {
		t.Errorf("ほかの操作が戻った: %+v", got)
	}
	press(s, "ToggleExpression")
	next(t, c, func(n state) bool { return len(n.Log) == 2 && n.Expressions[0].Active == s.Expressions[0].Active })

	// モデルが切り替わり、また戻れる。
	press(s, "ChangeVTSModel")
	other := next(t, c, func(n state) bool { return n.ModelLoaded && n.Model != s.Model && len(n.Hotkeys) > 0 })
	press(other, "ChangeVTSModel")
	next(t, c, func(n state) bool { return n.Model == s.Model && len(n.Hotkeys) == len(s.Hotkeys) })
	if d, err := quit(); err != nil || d > 2*time.Second {
		t.Errorf("%v かかって %v", d, err)
	}
	if n := countFiles(t, dir); n != 0 {
		t.Errorf("ファイルを %d 個作った", n)
	}
}
