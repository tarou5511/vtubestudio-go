package vts_test

import (
	"context"
	"errors"
	"os"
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
