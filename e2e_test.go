package vts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	vts "github.com/tarou5511/vtubestudio-go"
)

// 本物の VTube Studio で確かめるテスト。VTS_E2E=1 のときだけ動く。
//
//	VTS_E2E=1 go test -v -count=1 -run E2E .
//
// 名前に Popup が付くテストは許可の画面を出す。画面に出る名前のとおりに答える。
// 受け取ったトークンは、表示も保存もしない。

func e2eDial(t *testing.T) *vts.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c, err := vts.Dial(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func e2eStart(t *testing.T) {
	t.Helper()
	if os.Getenv("VTS_E2E") != "1" {
		t.Skip("VTS_E2E=1 のときだけ動かす")
	}
}

func e2eAuthenticated(t *testing.T, c *vts.Client, want bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := c.APIState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Active || s.Version == "" || s.Authenticated != want {
		t.Errorf("状態 = %+v、認証済みは %v のはず", s, want)
	}
}

func TestR1_1_R3_1_E2E_State(t *testing.T) {
	e2eStart(t)
	t.Parallel()
	e2eAuthenticated(t, e2eDial(t), false)
}

func TestR4_5_E2E_InvalidToken(t *testing.T) {
	e2eStart(t)
	t.Parallel()
	c := e2eDial(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := c.Authenticate(ctx, vts.Plugin{Name: "vts E2E", Developer: "vts"}, "invalid")
	if ae, ok := errors.AsType[*vts.AuthError](err); !ok || ae.Reason == "" {
		t.Errorf("err = %v、理由の付いた AuthError のはず", err)
	}
	e2eAuthenticated(t, c, false)
}

// 何も送らずに、pingの間隔(20秒)2回分より長く待つ。
func TestR6_7_E2E_Idle(t *testing.T) {
	e2eStart(t)
	t.Parallel()
	c := e2eDial(t)
	select {
	case <-c.Done():
		t.Fatal(c.Err())
	case <-time.After(45 * time.Second):
	}
	e2eAuthenticated(t, c, false)
}

func TestR4_1_R4_4_E2E_PopupAllow(t *testing.T) {
	e2eStart(t)
	p := vts.Plugin{Name: "許可してください", Developer: "vts E2E"}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	c := e2eDial(t)
	token, err := c.Login(ctx, p, "")
	if err != nil {
		t.Fatal(err)
	}
	e2eAuthenticated(t, c, true)

	// つなぎ直しても、同じトークンが使える。
	c = e2eDial(t)
	e2eAuthenticated(t, c, false)
	again, err := c.Login(ctx, p, token)
	if err != nil {
		t.Fatal(err)
	}
	if again != token {
		t.Error("保存したトークンが使われなかった")
	}
	e2eAuthenticated(t, c, true)
}

func TestR5_2_E2E_PopupDeny(t *testing.T) {
	e2eStart(t)
	p := vts.Plugin{Name: "拒否してください", Developer: "vts E2E"}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	c, other := e2eDial(t), e2eDial(t)
	first := make(chan error, 1)
	go func() {
		_, err := c.RequestToken(ctx, p)
		first <- err
	}()

	// 許可の画面が出ている間は、別の接続から求められない。
	time.Sleep(time.Second)
	if _, err := other.RequestToken(ctx, p); !errors.Is(err, vts.ErrTokenPending) {
		t.Errorf("許可待ちの間の要求: %v", err)
	}

	err := <-first
	if !errors.Is(err, vts.ErrTokenDenied) {
		t.Errorf("err = %v、ErrTokenDenied のはず", err)
	}
	if err != nil && strings.Contains(err.Error(), "disconnected") {
		t.Error("拒否で接続が切れた")
	}
	e2eAuthenticated(t, c, false)
}

// 準備: アニメーションのホットキーがあるモデルを読み込み、同じくホットキーがある
// Live2Dアイテムを置く(標準の Akari と live2d_pudding でよい)。
// 表情は切り替わったまま残るので、アニメーションだけを実行する。
func TestR8_1_R8_8_R8_9_R9_1_R9_5_R10_1_R11_1_E2E_PopupHotkeys(t *testing.T) {
	e2eStart(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := e2eDial(t)
	if _, err := c.Login(ctx, vts.Plugin{Name: "許可してください", Developer: "vts E2E"}, ""); err != nil {
		t.Fatal(err)
	}
	animation := func(list vts.HotkeyList) vts.Hotkey {
		for _, h := range list.Hotkeys {
			if h.Type == "TriggerAnimation" && h.Name != "" {
				return h
			}
		}
		t.Fatalf("%s に、名前の付いたアニメーションのホットキーがない", list.ModelName)
		panic("unreachable")
	}

	current, err := c.Hotkeys(ctx)
	if err != nil || !current.ModelLoaded {
		t.Fatalf("モデルが読み込まれていない: %+v, %v", current, err)
	}
	t.Logf("今のモデル: %s、ホットキー%d件", current.ModelName, len(current.Hotkeys))

	models, err := c.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	loaded := 0
	for _, m := range models {
		list, err := c.ModelHotkeys(ctx, m.ID)
		if err != nil || list.ModelID != m.ID || list.ModelLoaded != m.Loaded || m.Loaded != (m.ID == current.ModelID) {
			t.Errorf("%+v の一覧: %+v, %v", m, list, err)
		}
		if m.Loaded {
			loaded++
		}
		t.Logf("モデル: %s、読み込み中 %v、ホットキー%d件", m.Name, m.Loaded, len(list.Hotkeys))
	}
	if loaded != 1 {
		t.Errorf("読み込み中のモデルが%d個", loaded)
	}

	h := animation(current)
	for _, hotkey := range []string{h.ID, strings.ToUpper(h.Name)} {
		if id, err := c.TriggerHotkey(ctx, hotkey); err != nil || id != h.ID {
			t.Errorf("TriggerHotkey(%q) = %q, %v", hotkey, id, err)
		}
	}

	items, err := c.Items(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	for _, it := range items {
		t.Logf("アイテム: %s、%s", it.FileName, it.Type)
		if it.Type != "Live2D" || ran {
			continue
		}
		list, err := c.ItemHotkeys(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		h := animation(list)
		if id, err := c.TriggerItemHotkey(ctx, it, h.ID); err != nil || id != h.ID {
			t.Errorf("TriggerItemHotkey(%q) = %q, %v", h.Name, id, err)
		}
		_, err = c.TriggerHotkey(ctx, h.ID) // 今のモデルにはない
		if !errors.Is(err, vts.ErrHotkeyNotFound) {
			t.Errorf("今のモデルにないホットキー: %v", err)
		}
		ran = true
	}
	if !ran {
		t.Error("Live2Dアイテムが置かれていない")
	}

	if _, err := c.ModelHotkeys(ctx, "no-such-model"); !errors.Is(err, vts.ErrModelNotFound) {
		t.Errorf("ないモデル: %v", err)
	}
	if _, err := c.ItemHotkeys(ctx, vts.Item{FileName: "no-such-item"}); !errors.Is(err, vts.ErrModelNotFound) {
		t.Errorf("ないファイル: %v", err)
	}
	if _, err := c.TriggerItemHotkey(ctx, vts.Item{ID: "no-such-item"}, h.ID); !errors.Is(err, vts.ErrItemNotFound) {
		t.Errorf("ないアイテム: %v", err)
	}
}

// 準備はいらない。試験用のカスタムパラメータを作り、最後に消す。モデルは動かない。
func TestR12_1_R13_2_R13_3_R13_6_R14_1_R14_3_R15_1_E2E_PopupParameters(t *testing.T) {
	e2eStart(t)
	const plugin, name = "許可してください", "vtsE2ETest"
	login, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := e2eDial(t)
	start := time.Now()
	if _, err := c.Login(login, vts.Plugin{Name: plugin, Developer: "vts E2E"}, ""); err != nil {
		t.Fatal(err)
	}
	t.Logf("許可まで%v", time.Since(start).Round(time.Second))
	// 許可を待った時間が、ここからの期限を縮めないようにする。
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	find := func(list []vts.Parameter, name string) (vts.Parameter, bool) {
		for _, p := range list {
			if p.Name == name {
				return p, true
			}
		}
		return vts.Parameter{}, false
	}
	custom := func() (vts.Parameter, bool) {
		t.Helper()
		list, err := c.Parameters(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return find(list.Custom, name)
	}
	wantValue := func(when string, want float64) {
		t.Helper()
		if p, ok := custom(); !ok || p.Value != want {
			t.Errorf("%s: 値 = %v(ある: %v)、%v のはず", when, p.Value, ok, want)
		}
	}
	values := func(name string, v float64) vts.Injection {
		return vts.Injection{Values: []vts.ParameterValue{{Name: name, Value: v}}}
	}

	list, err := c.Parameters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("最初からあるもの%d個、カスタム%d個", len(list.Default), len(list.Custom))
	if p, ok := find(list.Default, "FaceAngleX"); !ok || p.AddedBy != "VTube Studio" || p.Min >= p.Max {
		t.Errorf("FaceAngleX = %+v(ある: %v)", p, ok)
	}
	if p, ok := find(list.Custom, name); ok && p.AddedBy != plugin {
		t.Fatalf("%s は %s が作っている。上書きしないで終わる", name, p.AddedBy)
	}

	if err := c.CreateParameter(ctx, vts.CustomParameter{Name: name, Explanation: "test", Max: 100, Default: 10}); err != nil {
		t.Fatal(err)
	}
	deleted := false
	t.Cleanup(func() {
		if deleted {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.DeleteParameter(ctx, name); err != nil {
			t.Errorf("%s が残っている: %v", name, err)
		}
	})
	time.Sleep(200 * time.Millisecond)
	want := vts.Parameter{Name: name, AddedBy: plugin, Value: 10, Max: 100, Default: 10}
	if p, _ := custom(); p != want {
		t.Errorf("作ったもの = %+v、%+v のはず", p, want)
	}

	if err := c.InjectParameters(ctx, values(name, 50)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	wantValue("1回送った後", 50)
	time.Sleep(1300 * time.Millisecond)
	wantValue("1回送って1.5秒後", 10)

	h, err := c.HoldParameters(ctx, values(name, 70))
	if err != nil {
		t.Fatal(err)
	}
	for range 40 { // 4秒より長く、途切れずに保つ
		time.Sleep(100 * time.Millisecond)
		wantValue("保っている間", 70)
	}
	if err := h.Set(values(name, 30)); err != nil {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	wantValue("変えた後", 30)
	time.Sleep(1500 * time.Millisecond)
	wantValue("変えて1.7秒後", 30)
	h.Stop()
	if err := h.Err(); err != nil {
		t.Error(err)
	}
	time.Sleep(1500 * time.Millisecond)
	wantValue("やめて1.5秒後", 10)

	if err := c.InjectParameters(ctx, values("ParamAngleX", 0)); !errors.Is(err, vts.ErrParameterNotFound) {
		t.Errorf("Live2Dパラメータ: %v", err)
	}
	if h, err := c.HoldParameters(ctx, values("vtsE2ENothing", 0)); h != nil || !errors.Is(err, vts.ErrParameterNotFound) {
		t.Errorf("ないパラメータを保つ: %v", err)
	}
	if err := c.DeleteParameter(ctx, "vtsE2ENothing"); !errors.Is(err, vts.ErrParameterNotFound) {
		t.Errorf("ないものを消す: %v", err)
	}

	if err := c.DeleteParameter(ctx, name); err != nil {
		t.Fatal(err)
	}
	deleted = true
	time.Sleep(200 * time.Millisecond)
	if _, ok := custom(); ok {
		t.Error("消したのに一覧に残っている")
	}
}

// 準備: アニメーションのホットキーがあるモデルを読み込んでおく(標準の Akari でよい)。
// 許可の後、次の順に操作する。
//
//  1. 別のモデルに切り替え、元のモデルに戻す
//  2. VTube Studio を終了し、もう一度起動する
//
// 待つ時間が長いので、-timeout 15m を付ける。
func TestR16_1_R16_5_R17_1_R17_2_R17_3_R18_4_R18_6_R18_7_E2E_PopupReconnect(t *testing.T) {
	e2eStart(t)
	const name = "vtsE2EHold"
	ctx, cancel := context.WithTimeout(t.Context(), 13*time.Minute)
	defer cancel()
	c, err := vts.Dial(ctx, &vts.Options{Reconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err := c.Login(ctx, vts.Plugin{Name: "許可してください", Developer: "vts E2E"}, ""); err != nil {
		t.Fatal(err)
	}

	tests, err := c.SubscribeTest(ctx, "vts E2E")
	if err != nil {
		t.Fatal(err)
	}
	models, err := c.SubscribeModelLoaded(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hotkeys, err := c.SubscribeHotkeyTriggered(ctx, vts.HotkeyFilter{Type: "TriggerAnimation"})
	if err != nil {
		t.Fatal(err)
	}

	// 毎秒の通知は読み続けて、最後の1つだけを残す。
	latest := make(chan vts.TestEvent, 1)
	go func() {
		for e := range tests.Events() {
			select {
			case <-latest:
			default:
			}
			latest <- e
		}
		close(latest)
	}()
	nextTest := func() vts.TestEvent {
		t.Helper()
		select {
		case <-latest: // たまっていた古いもの
		default:
		}
		select {
		case e, ok := <-latest:
			if !ok || e.Message != "vts E2E" {
				t.Fatalf("試験用の通知 = %+v(続いている: %v), %v", e, ok, tests.Err())
			}
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("試験用の通知が5秒届かない")
			panic("unreachable")
		}
	}
	trigger := func() {
		t.Helper()
		list, err := c.Hotkeys(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range list.Hotkeys {
			if h.Type != "TriggerAnimation" {
				continue
			}
			if _, err := c.TriggerHotkey(ctx, h.ID); err != nil {
				t.Fatal(err)
			}
			select {
			case e := <-hotkeys.Events():
				if e.ID != h.ID || e.Name != h.Name || e.Type != h.Type || !e.ByAPI || e.ModelID != list.ModelID || e.IsItem {
					t.Errorf("ホットキーの通知 = %+v、%+v のはず", e, h)
				}
			case <-time.After(5 * time.Second):
				t.Error("ホットキーの通知が5秒届かない", hotkeys.Err())
			}
			return
		}
		t.Errorf("%s に、アニメーションのホットキーがない", list.ModelName)
	}
	hold := func(v float64) vts.Injection {
		return vts.Injection{Values: []vts.ParameterValue{{Name: name, Value: v}}}
	}
	wantHeld := func(when string, want float64) {
		t.Helper()
		list, err := c.Parameters(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list.Custom {
			if p.Name == name {
				if p.Value != want {
					t.Errorf("%s: 値 = %v、%v のはず", when, p.Value, want)
				}
				return
			}
		}
		t.Errorf("%s: %s がない", when, name)
	}

	a, b := nextTest(), nextTest()
	if b.Counter <= a.Counter {
		t.Errorf("数が増えない: %d、%d", a.Counter, b.Counter)
	}
	trigger()

	if err := c.CreateParameter(ctx, vts.CustomParameter{Name: name, Explanation: "test", Max: 100, Default: 10}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // Close より先に動く
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.DeleteParameter(ctx, name); err != nil {
			t.Errorf("%s を消せない: %v", name, err)
		}
	})
	h, err := c.HoldParameters(ctx, hold(40))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	wantHeld("切れる前", 40)

	t.Log("操作1: 別のモデルに切り替え、元のモデルに戻す")
	unloaded, loaded := 0, 0
	for unloaded < 2 || loaded < 2 {
		select {
		case e, ok := <-models.Events():
			if !ok {
				t.Fatal("モデルの通知が終わった", models.Err())
			}
			if e.ModelID == "" {
				t.Errorf("モデルのIDがない: %+v", e)
			}
			t.Logf("モデル: %s、読み込み %v", e.ModelName, e.Loaded)
			if e.Loaded {
				loaded++
			} else {
				unloaded++
			}
		case s := <-c.StateChanges():
			t.Fatalf("モデルを切り替える前に切れた: %+v", s)
		case <-ctx.Done():
			t.Fatal("モデルが切り替わらない")
		}
	}

	t.Log("操作2: VTube Studio を終了し、もう一度起動する")
	wait := func(connected bool) {
		t.Helper()
		select {
		case s := <-c.StateChanges():
			if s.Connected != connected || !connected && !errors.Is(s.Err, vts.ErrDisconnected) {
				t.Fatalf("変化 = %+v、つながった = %v のはず", s, connected)
			}
		case <-c.Done():
			t.Fatal(c.Err())
		case <-ctx.Done():
			t.Fatalf("つながった = %v にならない", connected)
		}
	}
	wait(false)
	start := time.Now()
	if _, err := c.APIState(ctx); !errors.Is(err, vts.ErrDisconnected) {
		t.Errorf("切れている間の要求: %v", err)
	}
	if err := h.Set(hold(60)); err != nil {
		t.Errorf("切れている間に値を変える: %v", err)
	}
	wait(true)
	t.Logf("%v後につながった", time.Since(start).Round(time.Second))

	e2eAuthenticated(t, c, true)
	t.Logf("試験用の通知の数: 前は%d、起動し直した後は%d", b.Counter, nextTest().Counter)
	time.Sleep(1500 * time.Millisecond)
	if err := h.Err(); err != nil {
		t.Errorf("値を保つことが終わった: %v", err)
	}
	wantHeld("つなぎ直した後", 60)
	h.Stop()

	// 起動の途中なら、モデルの読み込みを待つ。
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		list, err := c.Hotkeys(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if list.ModelLoaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("起動の後、モデルが読み込まれない")
		}
	}
	trigger()

	// 解除した通知は届かず、他の通知は続く。
	if err := tests.Unsubscribe(ctx); err != nil {
		t.Error(err)
	}
	if err := tests.Err(); err != nil {
		t.Error(err)
	}
	trigger()
	for _, err := range []error{models.Err(), hotkeys.Err(), models.Unsubscribe(ctx), hotkeys.Unsubscribe(ctx)} {
		if err != nil {
			t.Error(err)
		}
	}
}

// 準備: 表情のあるモデルを読み込み、別のモデルも使えるようにし、設定の画面を閉じておく。
// 色、表情、位置、モデルを変え、最後に始めた時の状態に戻す。
func TestR17_7_R17_10_R17_12_R19_1_R19_4_R20_1_R21_1_R21_6_R22_4_R23_1_R23_4_R24_1_E2E_PopupModel(t *testing.T) {
	e2eStart(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := e2eDial(t)
	if _, err := c.Login(ctx, vts.Plugin{Name: "許可してください", Developer: "vts E2E"}, ""); err != nil {
		t.Fatal(err)
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := c.CurrentModel(ctx)
	ok(err)
	if !first.Loaded || first.ID == "" || first.Parameters == 0 || first.ArtMeshes == 0 || first.TextureSize == 0 || first.Live2DFile == "" {
		t.Fatalf("今のモデル = %+v", first)
	}
	expressions, err := c.ExpressionDetails(ctx)
	ok(err)
	loads, err := c.SubscribeModelLoaded(ctx)
	ok(err)
	// load は、切り替えて、読み込みが終わるのを待つ。
	load := func(ctx context.Context, id string) error {
		time.Sleep(2500 * time.Millisecond) // 前の切り替えから2秒空ける
		if got, err := c.LoadModel(ctx, id); err != nil || got != id {
			t.Errorf("LoadModel = %q, %v", got, err)
			return err
		}
		for {
			select {
			case e, ok := <-loads.Events():
				if !ok {
					return loads.Err()
				}
				if e.Loaded && e.ModelID == id {
					return nil
				}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	t.Cleanup(func() { // 途中で失敗しても、始めた時の状態に戻す
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if m, err := c.CurrentModel(ctx); err != nil || m.ID != first.ID {
			if err := load(ctx, first.ID); err != nil {
				t.Errorf("元のモデルに戻せない: %v", err)
			}
		}
		p := first.Position
		if err := c.MoveModel(ctx, vts.ModelMove{X: &p.X, Y: &p.Y, Rotation: &p.Rotation, Size: &p.Size}); err != nil {
			t.Errorf("元の位置に戻せない: %v", err)
		}
		for _, e := range expressions.Expressions {
			if now, err := c.Expression(ctx, e.File); err != nil {
				t.Error(err)
			} else if now.Active != e.Active {
				if err := c.SetExpression(ctx, vts.ExpressionChange{File: e.File, Active: e.Active}); err != nil {
					t.Errorf("元の表情に戻せない: %v", err)
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
		m, err := c.CurrentModel(ctx)
		if err != nil || m.ID != first.ID || !near(m.Position, first.Position) {
			t.Errorf("元に戻っていない: %+v, %v", m, err)
		}
	})

	// 通知。
	moves, err := c.SubscribeModelMoved(ctx)
	ok(err)
	if e := e2eReceive(ctx, t, moves); e.ModelID != first.ID || !near(e.Position, first.Position) {
		t.Errorf("登録した直後の位置 = %+v", e)
	}
	animations, err := c.SubscribeModelAnimation(ctx, vts.AnimationFilter{})
	ok(err)
	outlines, err := c.SubscribeModelOutline(ctx, false)
	ok(err)
	if e := e2eReceive(ctx, t, outlines); e.ModelID != first.ID || len(e.Points) < 3 || e.WindowWidth <= 0 || e.WindowHeight <= 0 {
		t.Errorf("輪郭 = %+v", e)
	}
	ok(outlines.Unsubscribe(ctx))
	cubism, err := c.SubscribeCubismEditor(ctx)
	ok(err)
	t.Logf("Cubism Editor: %+v", e2eReceive(ctx, t, cubism))
	_, err = c.SubscribeTrackingStatus(ctx)
	ok(err)
	_, err = c.SubscribeBackgroundChanged(ctx)
	ok(err)
	_, err = c.SubscribeModelConfigChanged(ctx)
	ok(err)
	_, err = c.SubscribePostProcessing(ctx)
	ok(err)
	test, err := c.SubscribeRaw(ctx, "TestEvent", json.RawMessage(`{"testMessageForEvent":"hello"}`))
	ok(err)
	if b := e2eReceive(ctx, t, test); !strings.Contains(string(b), `"hello"`) {
		t.Errorf("試験用の通知 = %s", b)
	}

	// 今の値。
	stats, err := c.Statistics(ctx)
	ok(err)
	if stats.Uptime <= 0 || stats.Version == "" || stats.WindowWidth <= 0 || stats.WindowHeight <= 0 || stats.ConnectedPlugins < 1 {
		t.Errorf("動作の情報 = %+v", stats)
	}
	b, err := c.Request(ctx, "StatisticsRequest", nil)
	ok(err)
	if !strings.Contains(string(b), stats.Version) {
		t.Errorf("名前を指定した要求の応答 = %s", b)
	}
	folders, err := c.Folders(ctx)
	ok(err)
	lighting, err := c.SceneLighting(ctx)
	ok(err)
	face, err := c.FaceFound(ctx)
	ok(err)
	t.Logf("フォルダ: %+v\n光の色: %+v\n顔: %v", folders, lighting, face)
	if p, err := c.Parameter(ctx, "FaceAngleX"); err != nil || p.Name != "FaceAngleX" || p.Min >= p.Max {
		t.Errorf("パラメータ = %+v, %v", p, err)
	}
	if _, err := c.Parameter(ctx, "NoSuchParameter"); !errors.Is(err, vts.ErrParameterNotFound) {
		t.Errorf("ないパラメータ: %v", err)
	}
	live2D, err := c.Live2DParameters(ctx)
	ok(err)
	if live2D.ModelID != first.ID || len(live2D.Parameters) != first.Parameters {
		t.Errorf("Live2Dパラメータ%d個、%d個のはず", len(live2D.Parameters), first.Parameters)
	}

	// 表情。
	for _, e := range expressions.Expressions {
		if e.Active {
			continue
		}
		for _, active := range []bool{true, false} {
			ok(c.SetExpression(ctx, vts.ExpressionChange{File: e.File, Active: active, Fade: new(200 * time.Millisecond)}))
			time.Sleep(500 * time.Millisecond)
			if now, err := c.Expression(ctx, e.File); err != nil || now.Active != active {
				t.Errorf("%v にした後の表情 = %+v, %v", active, now, err)
			}
		}
		break
	}
	if len(expressions.Expressions) == 0 {
		t.Error("表情がない")
	}
	if err := c.SetExpression(ctx, vts.ExpressionChange{File: "NoSuch.exp3.json"}); !errors.Is(err, vts.ErrExpressionNotFound) {
		t.Errorf("ない表情: %v", err)
	}

	// 移動。
	want := first.Position
	want.X += 0.1
	ok(c.MoveModel(ctx, vts.ModelMove{X: new(0.1), Relative: true, Duration: 300 * time.Millisecond}))
	for e := e2eReceive(ctx, t, moves); !near(e.Position, want); e = e2eReceive(ctx, t, moves) {
	}
	ok(c.MoveModel(ctx, vts.ModelMove{X: &first.Position.X}))

	// 色。
	meshes, err := c.ArtMeshes(ctx)
	ok(err)
	if !meshes.ModelLoaded || len(meshes.Names) != first.ArtMeshes {
		t.Errorf("ArtMesh%d個、%d個のはず", len(meshes.Names), first.ArtMeshes)
	}
	for _, tint := range []color.NRGBA{{R: 255, G: 120, B: 120, A: 255}, {R: 255, G: 255, B: 255, A: 255}} {
		if n, err := c.TintArtMeshes(ctx, vts.Tint{Color: tint}, vts.ArtMeshMatch{All: true}); err != nil || n != first.ArtMeshes {
			t.Errorf("色を付けたArtMesh = %d, %v", n, err)
		}
		time.Sleep(time.Second)
	}

	// 待機中のアニメーションの、開始か終了を待つ。
	if e := e2eReceive(ctx, t, animations); e.Type == "" || e.Name == "" {
		t.Errorf("アニメーション = %+v", e)
	}

	// 切り替え。
	models, err := c.Models(ctx)
	ok(err)
	for _, m := range models {
		if m.ID == first.ID {
			continue
		}
		ok(load(ctx, m.ID))
		if _, err := c.LoadModel(ctx, first.ID); !errors.Is(err, vts.ErrModelCooldown) {
			t.Errorf("2秒空けない切り替え: %v", err)
		}
		if now, err := c.CurrentModel(ctx); err != nil || now.ID != m.ID {
			t.Errorf("切り替えた後のモデル = %+v, %v", now, err)
		}
		ok(load(ctx, first.ID))
		return
	}
	t.Error("別のモデルがない")
}

// near は、位置が、ほぼ同じかを返す。角度は、360度の違いを同じとみなす。
func near(a, b vts.ModelPosition) bool {
	turn := math.Mod(math.Abs(a.Rotation-b.Rotation), 360)
	return math.Abs(a.X-b.X) < 0.001 && math.Abs(a.Y-b.Y) < 0.001 && math.Abs(a.Size-b.Size) < 0.01 && min(turn, 360-turn) < 0.1
}

// e2eReceive は、通知を1つ受け取る。30秒届かなければ失敗にする。
func e2eReceive[E any](ctx context.Context, t *testing.T, s *vts.Subscription[E]) E {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case e, ok := <-s.Events():
		if !ok {
			t.Fatalf("登録が終わった: %v", s.Err())
		}
		return e
	case <-ctx.Done():
		t.Fatal("通知が届かない")
		panic("unreachable")
	}
}

// 画面では、プラグインの許可、画像を置く許可、画像の確認に「許可」と答え、ArtMeshを2つ選び、
// モデルを1回クリックする。
func TestR17_17_R17_18_R25_1_R25_2_R26_1_R26_3_R26_4_R26_6_R27_1_R27_3_R28_1_R29_1_R29_3_R29_5_R30_1_R31_1_E2E_PopupItems(t *testing.T) {
	e2eStart(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	plugin := vts.Plugin{Name: "許可してください", Developer: "vts E2E"}
	c := e2eDial(t)
	token, err := c.Login(ctx, plugin, "")
	ok(err)
	before, err := c.Items(ctx)
	ok(err)

	var placed []string // このテストが置いたもの
	t.Cleanup(func() {  // 途中で失敗しても、置いたものだけを消す
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c, err := vts.Dial(ctx, nil) // e2eDial の ctx は、もう終わっている
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		if err := c.Authenticate(ctx, plugin, token); err != nil {
			t.Error(err)
			return
		}
		if len(placed) > 0 {
			if _, err := c.UnloadItems(ctx, vts.ItemMatch{IDs: placed, IncludeOthers: true}); err != nil {
				t.Errorf("置いたものを消せない: %v", err)
			}
		}
		time.Sleep(500 * time.Millisecond)
		after, err := c.Items(ctx)
		if err != nil || len(after) != len(before) {
			t.Errorf("アイテム = %d個, %v。はじめは%d個", len(after), err, len(before))
		}
		for _, it := range before {
			if !slices.ContainsFunc(after, func(a vts.Item) bool { return a.ID == it.ID && a.Order == it.Order && a.Pinned == it.Pinned }) {
				t.Errorf("元のアイテムが変わった: %+v", it)
			}
		}
	})

	// 許可と、置くこと。
	ok(c.RequestPermission(ctx, vts.PermissionLoadImages))
	permissions, err := c.Permissions(ctx)
	ok(err)
	if !slices.Contains(permissions, vts.Permission{Name: vts.PermissionLoadImages, Granted: true}) {
		t.Errorf("許可 = %+v", permissions)
	}
	events, err := c.SubscribeItem(ctx, vts.ItemFilter{})
	ok(err)
	// wait は、id のアイテムの、kind の通知を待つ。
	wait := func(kind, id string) {
		t.Helper()
		for {
			if e := e2eReceive(ctx, t, events); e.Type == kind && e.ItemID == id {
				return
			}
		}
	}
	slots, err := c.ItemSlots(ctx)
	ok(err)
	if !slots.CanLoad || slots.Count != len(before) || len(slots.FreeOrders)+slots.Count != slots.Max {
		t.Errorf("置ける状態 = %+v", slots)
	}
	picture := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for i := range 128 * 128 {
		if x, y := i%128-64, i/128-64; x*x+y*y < 60*60 {
			picture.Set(i%128, i/128, color.NRGBA{60, 120, 230, 255})
		}
	}
	var data bytes.Buffer
	ok(png.Encode(&data, picture))
	order := slots.FreeOrders[len(slots.FreeOrders)-1]
	gone, err := c.LoadItemImage(ctx, vts.ItemImage{FileName: "vts-e2e.png", Data: data.Bytes()}, // 確認の画面が出る
		vts.ItemOptions{X: new(-0.6), Y: new(0.5), Size: new(0.2), Rotation: new(0.0), Order: &order, Flipped: true, Smoothing: new(0.25), Fade: new(200 * time.Millisecond)})
	ok(err)
	placed = append(placed, gone.ID)
	wait("Added", gone.ID)
	keep, err := c.LoadItem(ctx, gone.FileName, vts.ItemOptions{X: new(0.6), Y: new(0.5), Size: new(0.2), KeepAfterDisconnect: true}) // 付いた名前で置く
	ok(err)
	placed = append(placed, keep.ID)
	find := func(c *vts.Client, id string) (vts.Item, bool) {
		t.Helper()
		items, err := c.Items(ctx)
		ok(err)
		i := slices.IndexFunc(items, func(it vts.Item) bool { return it.ID == id })
		if i < 0 {
			return vts.Item{}, false
		}
		return items[i], true
	}
	if it, _ := find(c, gone.ID); it.Type != "PNG" || it.Order != order || !it.Flipped || it.Locked || it.Censored || it.Smoothing != 0.25 || it.Pinned {
		t.Errorf("置いたアイテム = %+v", it)
	}
	if _, err := c.LoadItem(ctx, "no-such-file.png", vts.ItemOptions{}); !errors.Is(err, vts.ErrItemFileNotFound) {
		t.Errorf("ないファイル: %v", err)
	}
	if _, err := c.LoadItem(ctx, gone.FileName, vts.ItemOptions{Order: &order, FailIfOrderTaken: true}); !errors.Is(err, vts.ErrItemOrderTaken) {
		t.Errorf("埋まっている順番: %v", err)
	}
	files, err := c.ItemFiles(ctx)
	ok(err)
	t.Logf("PCのファイル%d個、置く前のアイテム%d個", len(files), len(before))

	// 動かす、見た目、挟む。
	results, err := c.MoveItems(ctx,
		vts.ItemMove{ID: gone.ID, X: new(-0.4), Flip: new(false), Duration: 300 * time.Millisecond, Easing: vts.EaseBoth},
		vts.ItemMove{ID: "none", X: new(0.0)},
		vts.ItemMove{ID: keep.ID, X: new(0.4), Rotation: new(45.0)})
	if !errors.Is(err, vts.ErrItemNotFound) || len(results) != 3 || results[0].Err != nil || !errors.Is(results[1].Err, vts.ErrItemNotFound) || results[2].Err != nil {
		t.Errorf("移動 = %+v, %v", results, err)
	}
	if it, _ := find(c, gone.ID); it.Flipped {
		t.Errorf("反転が戻らない: %+v", it)
	}
	animation, err := c.ControlItem(ctx, gone.ID, vts.ItemControl{Brightness: new(0.5), Opacity: new(0.8)})
	ok(err)
	t.Logf("動かない画像の状態: %+v", animation)
	if _, err := c.ControlItem(ctx, "none", vts.ItemControl{Opacity: new(1.0)}); !errors.Is(err, vts.ErrItemNotFound) {
		t.Errorf("ないアイテムの見た目: %v", err)
	}
	meshes, err := c.ArtMeshes(ctx)
	ok(err)
	for _, sort := range []vts.ItemSort{
		{Insert: true, Front: vts.ItemLayer{ArtMesh: meshes.Names[0]}},
		{Insert: true, Front: vts.ItemLayer{ArtMesh: "no such ArtMesh"}},
		{Insert: true, Front: vts.ItemLayer{FullyBehind: true}},
		{InsertBack: true, Back: vts.ItemLayer{FullyBehind: true}},
		{Front: vts.ItemLayer{FullyInFront: true}}, // 挟むのをやめる
	} {
		r, err := c.SortItem(ctx, gone.ID, sort)
		if err != nil || !r.ModelLoaded || sort.Front.ArtMesh != "" && r.FrontFound != (sort.Front.ArtMesh == meshes.Names[0]) {
			t.Errorf("挟む %+v: %+v, %v", sort, r, err)
		}
		t.Logf("挟む %+v: 前 %v、後ろ %v", sort, r.FrontFound, r.BackFound)
	}

	// 選んでもらい、その1つに固定して、外す。
	choice, err := c.SelectArtMeshes(ctx, vts.ArtMeshSelection{Count: 2, Text: "2つ選んで OK を押してください"})
	ok(err)
	if len(choice.Selected) != 2 || len(choice.Rest) != len(meshes.Names)-2 {
		t.Errorf("選ばれたもの%d個、残り%d個", len(choice.Selected), len(choice.Rest))
	}
	time.Sleep(time.Second) // 画面が閉じるのを待つ
	ok(c.PinItem(ctx, gone.ID, vts.ItemPin{At: vts.PinPosition{ArtMesh: choice.Selected[0]}}))
	wait("DroppedPinned", gone.ID)
	if it, _ := find(c, gone.ID); !it.Pinned || it.PinnedArtMesh != choice.Selected[0] || it.PinnedModelID == "" {
		t.Errorf("固定したアイテム = %+v", it)
	}
	ok(c.UnpinItem(ctx, gone.ID))
	wait("DroppedUnpinned", gone.ID)
	if err := c.PinItem(ctx, gone.ID, vts.ItemPin{At: vts.PinPosition{ArtMesh: "no such ArtMesh"}}); !errors.Is(err, vts.ErrArtMeshNotFound) {
		t.Errorf("ないArtMesh: %v", err)
	}

	// クリックされた位置に固定する。
	clicks, err := c.SubscribeModelClicked(ctx, true)
	ok(err)
	var click vts.ModelClickedEvent
	t.Log("モデルのクリックを待つ")
	select {
	case click = <-clicks.Events():
	case <-ctx.Done():
		t.Fatal("クリックが届かない")
	}
	if !click.OnModel || !click.ModelLoaded || click.ModelID == "" || click.WindowWidth <= 0 || click.WindowHeight <= 0 || len(click.ArtMeshes) == 0 {
		t.Fatalf("クリック = %+v", click)
	}
	hit := click.ArtMeshes[0]
	ok(c.PinItem(ctx, gone.ID, vts.ItemPin{At: hit.Position, AngleFrom: vts.AngleFromWindow, Size: 0.15, AbsoluteSize: true}))
	if it, _ := find(c, gone.ID); it.PinnedArtMesh != hit.Position.ArtMesh || it.PinnedModelID != click.ModelID {
		t.Errorf("クリックの位置に固定したアイテム = %+v", it)
	}
	time.Sleep(2 * time.Second) // 目で確かめられるようにする

	// 切れたら、残すように置いたものだけが残る。
	ok(c.Close())
	time.Sleep(time.Second)
	c = e2eDial(t)
	ok(c.Authenticate(ctx, plugin, token))
	if it, found := find(c, gone.ID); found {
		t.Errorf("切れても消えない: %+v", it)
	}
	if _, found := find(c, keep.ID); !found {
		t.Error("残すように置いたものが消えた")
	}
	unloaded, err := c.UnloadItems(ctx, vts.ItemMatch{Own: true}) // つなぎ直しても、自分のもの
	ok(err)
	if len(unloaded) != 1 || unloaded[0].ID != keep.ID {
		t.Errorf("消したもの = %+v", unloaded)
	}
}

// 始める前に、物理演算のあるモデルを読み込み、画面効果のプリセットを1つ以上作り、画面効果を無効にして、
// 設定の画面を閉じておく。プリセットは、何かの効果が働くものにする。画面では、プラグインの許可に答える。
func TestR17_13_R32_1_R32_4_R32_7_R32_8_R33_1_R33_2_R33_3_R33_5_R33_6_R33_7_R34_1_R34_2_E2E_PopupEffects(t *testing.T) {
	e2eStart(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	plugin := vts.Plugin{Name: "許可してください", Developer: "vts E2E"}
	c := e2eDial(t)
	token, err := c.Login(ctx, plugin, "")
	ok(err)

	// 何かを変える前に、始める条件をすべて確かめる。
	physics, err := c.Physics(ctx)
	ok(err)
	status, err := c.PostProcessing(ctx)
	ok(err)
	presets, err := c.PostProcessingPresets(ctx)
	ok(err)
	effects, err := c.Effects(ctx)
	ok(err)
	ndi, err := c.NDI(ctx)
	ok(err)
	switch {
	case !physics.ModelLoaded || !physics.Available || !physics.Enabled || physics.OverriddenBy != "" || len(physics.Groups) == 0:
		t.Fatalf("物理演算を使えない: %+v", physics)
	case !status.Supported || !status.CanChange || status.Active || status.Preset != "":
		t.Fatalf("画面効果を無効にし、設定の画面を閉じてから始める: %+v", status)
	case len(presets) == 0:
		t.Fatal("画面効果のプリセットがない")
	case len(effects) == 0:
		t.Fatal("画面効果がない")
	}

	t.Cleanup(func() { // 途中で失敗しても、始める前に戻す
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c, err := vts.Dial(ctx, nil) // e2eDial の ctx は、もう終わっている
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		if err := c.Authenticate(ctx, plugin, token); err != nil {
			t.Error(err)
			return
		}
		now, err := c.Effects(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		values, restricted := e2eDiff(effects, now)
		if len(values) > 0 {
			if _, err := c.ChangeEffects(ctx, vts.EffectChange{Values: values, KeepOff: true, UseRestricted: restricted}); err != nil {
				t.Errorf("画面効果の値を戻せない: %v", err)
			}
		}
		if _, err := c.SetPostProcessing(ctx, false); err != nil {
			t.Errorf("画面効果を無効に戻せない: %v", err)
		}
		now, err = c.Effects(ctx)
		if left, _ := e2eDiff(effects, now); err != nil || len(left) > 0 {
			t.Errorf("始める前と違う画面効果の設定 = %v, %v", left, err)
		}
		if s, err := c.PostProcessing(ctx); err != nil || s != status {
			t.Errorf("画面効果 = %+v, %v。始める前は %+v", s, err, status)
		}
		if n, err := c.NDI(ctx); err != nil || n != ndi {
			time.Sleep(3500 * time.Millisecond) // 続けて変えるには3秒空ける
			if _, err := c.SetNDI(ctx, ndi); err != nil {
				t.Errorf("NDIを戻せない: %v", err)
			}
		}
		if n, err := c.NDI(ctx); err != nil || n != ndi {
			t.Errorf("NDI = %+v, %v。始める前は %+v", n, err, ndi)
		}
	})

	// 物理演算。上書き中も、返る値は利用者の設定のまま。
	overridden := func(when string, want bool) {
		t.Helper()
		p, err := c.Physics(ctx)
		ok(err)
		name := ""
		if want {
			name = plugin.Name
		}
		if p.OverriddenBy != name || p.Strength != physics.Strength || p.Wind != physics.Wind || !slices.Equal(p.Groups, physics.Groups) {
			t.Errorf("%s: %+v\n始める前: %+v", when, p, physics)
		}
	}
	t.Log("物理演算: 約6秒、風が吹く")
	ok(c.OverridePhysics(ctx, vts.PhysicsOverride{Strength: new(100), Wind: new(100)}, time.Second))
	overridden("上書きの直後", true)
	time.Sleep(1500 * time.Millisecond)
	overridden("時間が過ぎた後", false)
	hold, err := c.HoldPhysics(ctx, vts.PhysicsOverride{Wind: new(100), GroupWind: map[string]float64{physics.Groups[0].ID: 2}})
	ok(err)
	time.Sleep(3 * time.Second) // 1回の上書き(2秒)より長い
	overridden("保っている間", true)
	ok(hold.Set(vts.PhysicsOverride{Strength: new(100), Wind: new(0)}))
	time.Sleep(500 * time.Millisecond)
	overridden("内容を変えた後", true)
	hold.Stop()
	if err := hold.Err(); err != nil {
		t.Errorf("保つことをやめた後: %v", err)
	}
	time.Sleep(2500 * time.Millisecond)
	overridden("やめた後", false)

	// 画面効果。
	events, err := c.SubscribePostProcessing(ctx)
	ok(err)
	wait := func(active bool, preset string) {
		t.Helper()
		for {
			e := e2eReceive(ctx, t, events)
			t.Logf("通知: %+v", e)
			if e.Active == active && e.Preset == preset {
				return
			}
		}
	}
	bloom, err := c.Effects(ctx, "bloom")
	ok(err)
	if len(bloom) != 1 || bloom[0].ID != "Bloom" || len(bloom[0].Settings) == 0 {
		t.Fatalf("絞り込んだ効果 = %+v", bloom)
	}
	state, err := c.SetPostProcessing(ctx, true)
	ok(err)
	if !state.Active || state.Preset != "" || state.ActiveEffects != status.ActiveEffects {
		t.Errorf("有効にした後 = %+v", state)
	}
	wait(true, "")
	now, err := c.Effects(ctx)
	ok(err)
	if d, _ := e2eDiff(effects, now); len(d) > 0 {
		t.Errorf("有効にしただけで変わった設定 = %v", d)
	}

	t.Log("画面効果: 光がにじむ")
	_, err = c.ChangeEffects(ctx, vts.EffectChange{Values: map[string]string{"Bloom_Strength": "0.8"}, Fade: 500 * time.Millisecond})
	ok(err)
	time.Sleep(2 * time.Second) // 目で確かめられるようにする
	now, err = c.Effects(ctx)
	ok(err)
	d, _ := e2eDiff(now, effects)
	if v, err := strconv.ParseFloat(d["Bloom_Strength"], 64); len(d) != 1 || err != nil || math.Abs(v-0.8) > 1e-6 { // 実機は0.800000011920929と答える
		t.Errorf("変わった設定 = %v", d)
	}
	if s, err := c.PostProcessing(ctx); err != nil || !s.Active || s.ActiveEffects == 0 {
		t.Errorf("値を変えた後 = %+v, %v", s, err)
	}

	t.Logf("画面効果: プリセット %q", presets[0])
	_, err = c.LoadPostProcessingPreset(ctx, presets[0], vts.PresetOptions{Fade: 500 * time.Millisecond})
	ok(err)
	wait(true, presets[0])
	time.Sleep(2 * time.Second)
	if s, err := c.PostProcessing(ctx); err != nil || !s.Active || s.Preset != presets[0] || s.ActiveEffects == 0 {
		t.Errorf("プリセットの後 = %+v, %v", s, err)
	}
	if _, err := c.LoadPostProcessingPreset(ctx, "no such preset", vts.PresetOptions{}); !errors.Is(err, vts.ErrPresetNotFound) {
		t.Errorf("ないプリセット: %v", err)
	}
	// 公式文書にない動きなので、記録だけする。
	state, err = c.ChangeEffects(ctx, vts.EffectChange{Values: map[string]string{"Bloom_Strength": "0.5"}})
	t.Logf("プリセットの後に値を変えた結果: %+v, %v", state, err)
	_, err = c.LoadPostProcessingPreset(ctx, presets[0], vts.PresetOptions{})
	ok(err)
	state, err = c.SetPostProcessing(ctx, false)
	ok(err)
	t.Logf("プリセットの後に無効にした結果: %+v", state)
	wait(false, "")
	state, err = c.SetPostProcessing(ctx, true)
	ok(err)
	t.Logf("有効に戻した結果: %+v", state)
	_, err = c.SetPostProcessing(ctx, false)
	ok(err)
	wait(false, "")

	// NDI。有効か無効かは変えず、映像を送り始めない。
	change := ndi
	change.NDI5, change.Width, change.Height = !ndi.NDI5, 0, 0
	got, err := c.SetNDI(ctx, change)
	ok(err)
	if got != change {
		t.Errorf("SetNDI = %+v, want %+v", got, change)
	}
	want := ndi
	want.NDI5 = change.NDI5
	if got, err := c.NDI(ctx); err != nil || got != want {
		t.Errorf("NDI = %+v, %v, want %+v", got, err, want)
	}
	ok(c.Close())
	c = e2eDial(t)
	ok(c.Authenticate(ctx, plugin, token))
	got, err = c.NDI(ctx)
	ok(err)
	t.Logf("閉じた後のNDI: %+v。変えたまま残ったか: %v", got, got == want) // 公式文書にない動き
	time.Sleep(3500 * time.Millisecond)                     // 続けて変えるには3秒空ける
	if got, err := c.SetNDI(ctx, ndi); err != nil || got != ndi {
		t.Errorf("元に戻した NDI = %+v, %v, want %+v", got, err, ndi)
	}
}

// e2eDiff は、now と違う old の設定の値と、その中に制限付きの効果のものがあるかを返す。
func e2eDiff(old, now []vts.Effect) (values map[string]string, restricted bool) {
	current := map[string]string{}
	for _, e := range now {
		for _, s := range e.Settings {
			current[s.ID] = s.Value
		}
	}
	values = map[string]string{}
	for _, e := range old {
		for _, s := range e.Settings {
			if current[s.ID] != s.Value {
				values[s.ID] = s.Value
				restricted = restricted || e.Restricted
			}
		}
	}
	return values, restricted
}
