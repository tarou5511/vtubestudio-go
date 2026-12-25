package vts_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	vts "github.com/tarou5511/vtubestudio-go"
	"github.com/tarou5511/vtubestudio-go/vtstest"
)

func Example() {
	// 本物につなぐときは、サーバーを作らず、Dial の2つ目の引数を nil にする。
	server := vtstest.NewServer()
	defer server.Close()

	// 許可の画面に人が答える時間を見込む。
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	saved := "" // 前に保存したトークン
	plugin := vts.Plugin{Name: "My Plugin", Developer: "My Name"}
	token, err := c.Login(ctx, plugin, saved)
	if token != saved {
		fmt.Println("新しいトークンを保存する")
	}
	if err != nil {
		log.Fatal(err)
	}

	state, err := c.APIState(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("認証済み:", state.Authenticated)
	// Output:
	// 新しいトークンを保存する
	// 認証済み: true
}

func ExampleClient_Login_denied() {
	server := vtstest.NewServer()
	defer server.Close()
	server.Fail("AuthenticationTokenRequest", 50) // 利用者が拒否した

	ctx := context.Background()
	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	_, err = c.Login(ctx, vts.Plugin{Name: "My Plugin", Developer: "My Name"}, "")
	fmt.Println(errors.Is(err, vts.ErrTokenDenied))
	// Output: true
}

// login は、例のためのサーバーにつないで認証する。
func login(ctx context.Context, server *vtstest.Server) *vts.Client {
	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL})
	if err != nil {
		log.Fatal(err)
	}
	if _, err := c.Login(ctx, vts.Plugin{Name: "My Plugin", Developer: "My Name"}, ""); err != nil {
		log.Fatal(err)
	}
	return c
}

func ExampleClient_TriggerHotkey() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetModels(vtstest.Model{ID: "m1", Name: "Akari", Loaded: true, Hotkeys: []vtstest.Hotkey{
		{ID: "h1", Name: "Smile", Type: "ToggleExpression"},
		{ID: "h2", Name: "Wave", Type: "TriggerAnimation"},
	}})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	list, err := c.Hotkeys(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, h := range list.Hotkeys {
		fmt.Println(h.Name, h.Type)
	}

	if _, err := c.TriggerHotkey(ctx, "Smile"); err != nil {
		log.Fatal(err)
	}
	_, err = c.TriggerHotkey(ctx, "Jump")
	fmt.Println("ない:", errors.Is(err, vts.ErrHotkeyNotFound))

	// テストでは、実行されたホットキーを調べられる。
	fmt.Println("実行された:", server.Triggered())
	// Output:
	// Smile ToggleExpression
	// Wave TriggerAnimation
	// ない: true
	// 実行された: [{ h1}]
}

func ExampleClient_TriggerItemHotkey() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetItems(
		vtstest.Item{ID: "i1", FileName: "chair.png", Type: "PNG"},
		vtstest.Item{ID: "i2", FileName: "pudding", Type: "Live2D", Hotkeys: []vtstest.Hotkey{{ID: "h1", Name: "Jump"}}},
	)
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	items, err := c.Items(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, it := range items {
		if it.Type != "Live2D" { // ホットキーがあるのはLive2Dだけ
			continue
		}
		list, err := c.ItemHotkeys(ctx, it)
		if err != nil {
			log.Fatal(err)
		}
		for _, h := range list.Hotkeys {
			if _, err := c.TriggerItemHotkey(ctx, it, h.ID); err != nil {
				log.Fatal(err)
			}
			fmt.Println(it.FileName, h.Name)
		}
	}
	// Output: pudding Jump
}

func ExampleClient_ModelHotkeys() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetModels(
		vtstest.Model{ID: "m1", Name: "Akari", Loaded: true},
		vtstest.Model{ID: "m2", Name: "Hiyori", Hotkeys: []vtstest.Hotkey{{ID: "h1", Name: "Wave"}}},
	)
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	models, err := c.Models(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range models {
		list, err := c.ModelHotkeys(ctx, m.ID)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(m.Name, m.Loaded, len(list.Hotkeys))
	}
	// Output:
	// Akari true 0
	// Hiyori false 1
}
