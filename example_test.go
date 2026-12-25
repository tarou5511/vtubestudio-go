package vts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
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

func ExampleClient_InjectParameters() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetParameters(vtstest.Parameter{Name: "FaceAngleX", Min: -30, Max: 30})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	// 自分用のパラメータ。モデルへの割り当ては、VTube Studio の画面で行う。
	err := c.CreateParameter(ctx, vts.CustomParameter{Name: "HeartRate", Min: 40, Max: 200, Default: 60})
	if err != nil {
		log.Fatal(err)
	}
	err = c.InjectParameters(ctx, vts.Injection{Values: []vts.ParameterValue{
		{Name: "FaceAngleX", Value: 12.5, Weight: new(0.5)}, // 顔の追跡と半分ずつ混ぜる
		{Name: "HeartRate", Value: 82},
	}})
	if err != nil {
		log.Fatal(err)
	}

	// モデルのLive2Dパラメータには、直接送れない。
	err = c.InjectParameters(ctx, vts.Injection{Values: []vts.ParameterValue{{Name: "ParamAngleX", Value: 1}}})
	fmt.Println("ない:", errors.Is(err, vts.ErrParameterNotFound))

	// テストでは、届いた値を調べられる。
	for _, in := range server.Injected() {
		for _, v := range in.Values {
			fmt.Println(v.Name, v.Value)
		}
	}
	// Output:
	// ない: true
	// FaceAngleX 12.5
	// HeartRate 82
}

func ExampleClient_HoldParameters() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetParameters(vtstest.Parameter{Name: "MouthOpen", Max: 1})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	mouth := func(v float64) vts.Injection {
		return vts.Injection{Values: []vts.ParameterValue{{Name: "MouthOpen", Value: v}}}
	}
	hold, err := c.HoldParameters(ctx, mouth(0.2)) // ここから0.5秒ごとに送り直す
	if err != nil {
		log.Fatal(err)
	}
	defer hold.Stop()

	// ほかのプラグインが、同じパラメータを操作し始めたことにする。
	server.Fail("InjectParameterDataRequest", 454)
	if err := hold.Set(mouth(0.8)); err != nil { // すぐに戻る。送った結果は Done と Err で分かる
		log.Fatal(err)
	}
	<-hold.Done()
	fmt.Println("取り合い:", errors.Is(hold.Err(), vts.ErrParameterInUse))
	// Output: 取り合い: true
}

func ExampleClient_SubscribeHotkeyTriggered() {
	server := vtstest.NewServer()
	defer server.Close()
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	sub, err := c.SubscribeHotkeyTriggered(ctx, vts.HotkeyFilter{Type: "ToggleExpression"})
	if err != nil {
		log.Fatal(err)
	}

	// 本物では、ホットキーが実行されると届く。テストでは Emit で送る。
	server.Emit("HotkeyTriggeredEvent", map[string]any{
		"hotkeyID": "h1", "hotkeyName": "Smile", "hotkeyAction": "ToggleExpression", "hotkeyTriggeredByAPI": false,
	})
	for e := range sub.Events() {
		fmt.Println(e.Name, e.Type)
		if err := sub.Unsubscribe(ctx); err != nil { // Events が閉じ、ループが終わる
			log.Fatal(err)
		}
	}
	fmt.Println(sub.Err())
	// Output:
	// Smile ToggleExpression
	// <nil>
}

func ExampleOptions_reconnect() {
	server := vtstest.NewServer()
	defer server.Close()
	ctx := context.Background()
	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL, Reconnect: true})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close() // 呼ぶまで、つなぎ直し続ける
	if _, err := c.Login(ctx, vts.Plugin{Name: "My Plugin", Developer: "My Name"}, ""); err != nil {
		log.Fatal(err)
	}
	sub, err := c.SubscribeModelLoaded(ctx)
	if err != nil {
		log.Fatal(err)
	}

	server.Disconnect() // VTube Studio が起動し直したことにする
	for s := range c.StateChanges() {
		fmt.Println("つながっている:", s.Connected)
		if s.Connected {
			break // 認証と通知の登録は、もう終わっている
		}
	}
	server.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": true, "modelName": "Akari", "modelID": "m1"})
	fmt.Println((<-sub.Events()).ModelName)
	// Output:
	// つながっている: false
	// つながっている: true
	// Akari
}

func ExampleClient_MoveModel() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetModels(
		vtstest.Model{ID: "m1", Name: "Akari", Loaded: true},
		vtstest.Model{ID: "m2", Name: "Hiyori", Position: vtstest.ModelPosition{X: 0.5, Size: -70}},
	)
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	// 本物では、読み込みが終わる前に戻る。終わったことは SubscribeModelLoaded で分かる。
	if _, err := c.LoadModel(ctx, "m2"); err != nil {
		log.Fatal(err)
	}
	// 1秒かけて横の中央に動かし、大きさを10増やす。nil の項目は変わらない。
	if err := c.MoveModel(ctx, vts.ModelMove{X: new(0.0), Duration: time.Second}); err != nil {
		log.Fatal(err)
	}
	if err := c.MoveModel(ctx, vts.ModelMove{Size: new(10.0), Relative: true}); err != nil {
		log.Fatal(err)
	}
	m, err := c.CurrentModel(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(m.Name, m.Position.X, m.Position.Size)
	// Output: Hiyori 0 -60
}

func ExampleClient_SetExpression() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetModels(vtstest.Model{ID: "m1", Name: "Akari", Loaded: true, Expressions: []vtstest.Expression{
		{File: "EyesCry.exp3.json", Active: true}, {File: "EyesLove.exp3.json"},
	}})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	// 有効な表情をすべて無効にする。
	list, err := c.Expressions(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, e := range list.Expressions {
		if e.Active {
			if err := c.SetExpression(ctx, vts.ExpressionChange{File: e.File, Active: false}); err != nil {
				log.Fatal(err)
			}
			fmt.Println("無効にした:", e.Name)
		}
	}
	err = c.SetExpression(ctx, vts.ExpressionChange{File: "Smile.exp3.json", Active: true})
	fmt.Println("ない:", errors.Is(err, vts.ErrExpressionNotFound))
	// Output:
	// 無効にした: EyesCry
	// ない: true
}

func ExampleClient_TintArtMeshes() {
	server := vtstest.NewServer()
	defer server.Close()
	server.SetModels(vtstest.Model{ID: "m1", Name: "Akari", Loaded: true, ArtMeshes: []vtstest.ArtMesh{
		{Name: "hair_front"}, {Name: "hair_back"}, {Name: "eye_left"},
	}})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	hair := vts.ArtMeshMatch{NamesContaining: []string{"hair"}}
	n, err := c.TintArtMeshes(ctx, vts.Tint{Color: color.NRGBA{R: 255, G: 120, B: 120, A: 255}}, hair)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("赤くした:", n)
	// 白にすると、元の色に戻る。
	if _, err := c.TintArtMeshes(ctx, vts.Tint{Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}, hair); err != nil {
		log.Fatal(err)
	}

	// テストでは、受け取った色を調べられる。
	for _, tint := range server.Tints() {
		fmt.Println(tint.Color, tint.Match.NamesContaining)
	}
	// Output:
	// 赤くした: 2
	// {255 120 120 255} [hair]
	// {255 255 255 255} [hair]
}

func ExampleClient_Request() {
	server := vtstest.NewServer()
	defer server.Close()
	server.Respond("ItemUnloadRequest", map[string]any{
		"unloadedItems": []map[string]any{{"instanceID": "i1", "fileName": "pudding"}},
	})
	ctx := context.Background()
	c := login(ctx, server)
	defer c.Close()

	b, err := c.Request(ctx, "ItemUnloadRequest", json.RawMessage(`{"unloadAllLoadedByThisPlugin":true}`))
	if err != nil {
		log.Fatal(err)
	}
	var data struct {
		Items []struct {
			File string `json:"fileName"`
		} `json:"unloadedItems"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		log.Fatal(err)
	}
	fmt.Println(data.Items[0].File)
	// Output: pudding
}
