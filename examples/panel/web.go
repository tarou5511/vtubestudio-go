package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
)

//go:embed web
var webFiles embed.FS

const maxBody = 4 << 10

// handler は、画面と操作を受け付ける。port は、画面を開いているポート。
func (a *app) handler(port int) http.Handler {
	files, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err) // 埋め込んだフォルダの名前が違う
	}
	// Windowsでは、PCの設定によって .js が別の種類になり、画面が動かないことがある。
	for ext, kind := range map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml"} {
		if err := mime.AddExtensionType(ext, kind); err != nil {
			panic(err)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /events", a.events)
	mux.Handle("POST /api/permission", action(func(context.Context, struct{}) error { return a.askPermission() }))
	mux.Handle("POST /api/hotkey", action(func(ctx context.Context, d struct {
		ID string `json:"id"`
	}) error {
		return a.triggerHotkey(ctx, d.ID)
	}))
	mux.Handle("POST /api/expression", action(func(ctx context.Context, d struct {
		File   string `json:"file"`
		Active bool   `json:"active"`
	}) error {
		return a.setExpression(ctx, d.File, d.Active)
	}))
	mux.Handle("POST /api/tint", action(func(ctx context.Context, d struct {
		Color string `json:"color"`
	}) error {
		return a.tint(ctx, d.Color)
	}))
	mux.Handle("POST /api/wind", action(func(ctx context.Context, d struct {
		On       bool `json:"on"`
		Strength int  `json:"strength"`
	}) error {
		return a.setWind(ctx, d.On, d.Strength)
	}))
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "POST only", http.StatusMethodNotAllowed) })
	return guard(port, mux)
}

// guard は、この画面からでない要求を断る(R38.2)。
//
// CrossOriginProtection は、ほかのサイトのページからの操作を断る。ただし、ほかのサイトが
// 自分の名前を 127.0.0.1 に向け直すと、同じサイトからに見えるので、Host も確かめる。
// ほかのサイトがこの画面を透明にして重ね、利用者に押させることは、frame-ancestors で防ぐ。
func guard(port int, next http.Handler) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next)
	hosts := map[string]bool{fmt.Sprintf("127.0.0.1:%d", port): true, fmt.Sprintf("localhost:%d", port): true}
	if port == 80 { // ブラウザは、80番を省く
		hosts["127.0.0.1"], hosts["localhost"] = true, true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// action は、JSONを読んで f を呼ぶ。失敗は {"error": "..."} で返す。
//
// 頼んだ画面が閉じても、途中でやめない。VTube Studio には届いていて、ほかの画面に
// 結果を示すため。期限は app が付け、アプリが終わるときは、接続が閉じて終わる。
func action[T any](f func(context.Context, T) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data T
		status := http.StatusBadGateway
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&data)
		if err != nil {
			status = http.StatusBadRequest
		} else if err = f(context.WithoutCancel(r.Context()), data); err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
	})
}

// events は、状態が変わるたびに、全体を送る。遅い画面には、途中の状態を飛ばす。
func (a *app) events(w http.ResponseWriter, r *http.Request) {
	changed, stop := a.watch()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, "retry: 1000\n\n") // 切れたら、ブラウザが1秒後につなぎ直す(R37.4)
	for {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", a.snapshot()); err != nil {
			return
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}
