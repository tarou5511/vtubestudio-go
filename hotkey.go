package vts

import (
	"context"
	"encoding/json"
	"errors"
)

// HotkeyList は、ホットキーの一覧。
type HotkeyList struct {
	// ModelLoaded は、対象のモデルが今読み込まれているか。Client.Hotkeys では、
	// false は「モデルが読み込まれていない」ことを示す。Client.ItemHotkeys では、
	// 画面にあるアイテムでも false になる。
	ModelLoaded bool
	// ModelName と ModelID は、対象のモデルの名前とID。Client.ItemHotkeys では、
	// アイテムの中のモデルの名前と、アイテムのファイル名になる。
	ModelName string
	ModelID   string
	Hotkeys   []Hotkey // VTube Studio が返した順
}

// Hotkey は、VTube Studio のホットキー。
type Hotkey struct {
	ID   string
	Name string // 空のことや、ほかと重なることがある
	// Type は、ToggleExpression などの種類。VTube Studio の更新で増えることがある。
	// 知らない種類は、Description を見せるとよい。
	Type        string
	Description string
	File        string // 表情や背景などの名前。種類によっては空
	Button      int    // 画面のボタンの番号。1〜8で、割り当てがなければ0
}

type hotkeysRequest struct {
	ModelID  string `json:"modelID,omitempty"`
	ItemFile string `json:"live2DItemFileName,omitempty"`
}

type triggerRequest struct {
	Hotkey string `json:"hotkeyID"`
	ItemID string `json:"itemInstanceID,omitempty"`
}

// Hotkeys は、今のモデルのホットキーを返す。
//
// モデルが読み込まれていなければ、エラーではなく、ModelLoaded が false で
// 空の一覧を返す。
func (c *Client) Hotkeys(ctx context.Context) (HotkeyList, error) {
	return c.hotkeys(ctx, nil)
}

// ModelHotkeys は、Client.Models で調べたIDのモデルのホットキーを返す。モデルは
// 読み込まれていなくてもよい。ないモデルなら ErrModelNotFound を含むエラーを返す。
//
// 今のモデル以外のホットキーは、実行できない。
func (c *Client) ModelHotkeys(ctx context.Context, modelID string) (HotkeyList, error) {
	if modelID == "" { // 送ると、今のモデルの意味になる(R8.11)
		return HotkeyList{}, errors.New("vts: HotkeysInCurrentModel: empty model ID")
	}
	return c.hotkeys(ctx, hotkeysRequest{ModelID: modelID})
}

// ItemHotkeys は、Client.Items で調べたLive2Dアイテムのホットキーを返す。
// item の FileName だけを使う。ないファイルか、Live2D以外のアイテムなら、
// ErrModelNotFound を含むエラーを返す。
func (c *Client) ItemHotkeys(ctx context.Context, item Item) (HotkeyList, error) {
	if item.FileName == "" {
		return HotkeyList{}, errors.New("vts: HotkeysInCurrentModel: empty item file name")
	}
	return c.hotkeys(ctx, hotkeysRequest{ItemFile: item.FileName})
}

func (c *Client) hotkeys(ctx context.Context, target any) (HotkeyList, error) {
	b, err := c.request(ctx, "HotkeysInCurrentModelRequest", target)
	if err != nil {
		return HotkeyList{}, err
	}
	var data struct {
		ModelLoaded *bool  `json:"modelLoaded"`
		ModelName   string `json:"modelName"`
		ModelID     string `json:"modelID"`
		Hotkeys     *[]struct {
			ID          *string `json:"hotkeyID"`
			Name        string  `json:"name"`
			Type        string  `json:"type"`
			Description string  `json:"description"`
			File        string  `json:"file"`
			Button      int     `json:"onScreenButtonID"`
		} `json:"availableHotkeys"`
	}
	if json.Unmarshal(b, &data) != nil || data.ModelLoaded == nil || data.Hotkeys == nil {
		return HotkeyList{}, invalidFields("HotkeysInCurrentModel")
	}
	list := HotkeyList{ModelLoaded: *data.ModelLoaded, ModelName: data.ModelName, ModelID: data.ModelID}
	for _, h := range *data.Hotkeys {
		if h.ID == nil {
			return HotkeyList{}, invalidFields("HotkeysInCurrentModel")
		}
		// 割り当てがなければ -1 が届く(R8.4)。
		list.Hotkeys = append(list.Hotkeys, Hotkey{*h.ID, h.Name, h.Type, h.Description, h.File, max(h.Button, 0)})
	}
	return list, nil
}

// TriggerHotkey は、今のモデルでホットキーを実行し、実行されたホットキーのIDを返す。
//
// hotkey には、IDか名前をUTF-8で渡す。名前は大文字と小文字を区別せず、同じ名前が複数
// あれば、VTube Studio の画面の並びで最初の1つが実行される。
//
// VTube Studio は、ホットキーを32個まで順番待ちに入れて1つずつ実行する。結果は、
// 実行された後に返る。待ちがいっぱいなら ErrHotkeyQueueFull を含むエラーを返す。
//
// 失敗しても送り直さない。ctx の中断や切断で終わったときは、実行されていることもある。
func (c *Client) TriggerHotkey(ctx context.Context, hotkey string) (string, error) {
	return c.trigger(ctx, triggerRequest{Hotkey: hotkey})
}

// TriggerItemHotkey は、Client.Items で調べた、画面にあるLive2Dアイテムで
// ホットキーを実行する。item の ID だけを使う。ほかは TriggerHotkey と同じ。
//
// アイテムでは使えない種類のホットキーなら、ErrHotkeyUnsupported を含むエラーを返す。
func (c *Client) TriggerItemHotkey(ctx context.Context, item Item, hotkey string) (string, error) {
	if item.ID == "" { // 送ると、今のモデルで実行される(R9.6)
		return "", errors.New("vts: HotkeyTrigger: empty item ID")
	}
	return c.trigger(ctx, triggerRequest{Hotkey: hotkey, ItemID: item.ID})
}

func (c *Client) trigger(ctx context.Context, r triggerRequest) (string, error) {
	b, err := c.request(ctx, "HotkeyTriggerRequest", r)
	if err != nil {
		return "", err
	}
	var data struct {
		ID *string `json:"hotkeyID"`
	}
	if json.Unmarshal(b, &data) != nil || data.ID == nil {
		return "", invalidFields("HotkeyTrigger")
	}
	return *data.ID, nil
}
