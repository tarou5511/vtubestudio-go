package vts

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"
)

// Item は、画面に置かれたアイテム。
type Item struct {
	ID       string // 置いたアイテムごとに違う
	FileName string // 同じファイルのアイテムを複数置くと重なる
	Type     string // Live2D、PNG、JPG、GIF、AnimationFolder など

	Order         int     // 重なりの順番。大きいほど前
	Censored      bool    // 隠す効果が付いているか
	Flipped       bool    // 左右を反転しているか
	Locked        bool    // 利用者が動かせない設定か
	Smoothing     float64 // 動きのなめらかさ。0〜1
	FrameRate     float64 // 1秒あたりのコマ数。アニメーションでなければ、0か -1
	FrameCount    int     // コマの数。アニメーションでなければ -1
	Frame         int     // 今のコマ。アニメーションでなければ -1
	Pinned        bool    // モデルに固定しているか
	PinnedModelID string  // 固定しているモデル
	PinnedArtMesh string  // 固定しているArtMesh
	GroupName     string  // 利用者が画面で付けた組の名前
	SceneName     string  // アイテムの場面から置いたときの、場面の名前
	FromWorkshop  bool    // Steamワークショップのものか
}

type itemsRequest struct {
	Spots   bool `json:"includeAvailableSpots"`
	InScene bool `json:"includeItemInstancesInScene"`
	Files   bool `json:"includeAvailableItemFiles"` // true にすると、VTube Studio が一瞬重くなる(R11.5)
}

// Items は、画面に置かれているアイテムをすべて返す。Live2D以外のアイテムも含む。
func (c *Client) Items(ctx context.Context) ([]Item, error) {
	b, err := c.request(ctx, "ItemListRequest", itemsRequest{InScene: true})
	if err != nil {
		return nil, err
	}
	var data struct {
		Items *[]struct {
			ID            *string `json:"instanceID"`
			FileName      *string `json:"fileName"`
			Type          string  `json:"type"`
			Order         int     `json:"order"`
			Censored      bool    `json:"censored"`
			Flipped       bool    `json:"flipped"`
			Locked        bool    `json:"locked"`
			Smoothing     float64 `json:"smoothing"`
			FrameRate     float64 `json:"framerate"`
			FrameCount    int     `json:"frameCount"`
			Frame         int     `json:"currentFrame"`
			Pinned        bool    `json:"pinnedToModel"`
			PinnedModelID string  `json:"pinnedModelID"`
			PinnedArtMesh string  `json:"pinnedArtMeshID"`
			GroupName     string  `json:"groupName"`
			SceneName     string  `json:"sceneName"`
			FromWorkshop  bool    `json:"fromWorkshop"`
		} `json:"itemInstancesInScene"`
	}
	if json.Unmarshal(b, &data) != nil || data.Items == nil {
		return nil, invalidFields("ItemList")
	}
	var items []Item
	for _, it := range *data.Items {
		if it.ID == nil || it.FileName == nil {
			return nil, invalidFields("ItemList")
		}
		items = append(items, Item{*it.ID, *it.FileName, it.Type, it.Order, it.Censored, it.Flipped, it.Locked,
			it.Smoothing, it.FrameRate, it.FrameCount, it.Frame, it.Pinned, it.PinnedModelID, it.PinnedArtMesh,
			it.GroupName, it.SceneName, it.FromWorkshop})
	}
	return items, nil
}

// ItemFile は、PCにあるアイテムのファイル。
type ItemFile struct {
	Name   string // LoadItem にそのまま渡せる
	Type   string // Item.Type と同じ
	Loaded int    // 今、画面に置かれている数
}

// ItemFiles は、PCにあるアイテムのファイルをすべて返す。
//
// VTube Studio がファイルを読み直すので、画面が一瞬止まることがある。何度も呼ばない。
func (c *Client) ItemFiles(ctx context.Context) ([]ItemFile, error) {
	b, err := c.request(ctx, "ItemListRequest", itemsRequest{Files: true})
	if err != nil {
		return nil, err
	}
	var data struct {
		Files *[]struct {
			Name   *string `json:"fileName"`
			Type   string  `json:"type"`
			Loaded int     `json:"loadedCount"`
		} `json:"availableItemFiles"`
	}
	if json.Unmarshal(b, &data) != nil || data.Files == nil {
		return nil, invalidFields("ItemList")
	}
	var files []ItemFile
	for _, f := range *data.Files {
		if f.Name == nil {
			return nil, invalidFields("ItemList")
		}
		files = append(files, ItemFile{*f.Name, f.Type, f.Loaded})
	}
	return files, nil
}

// ItemSlots は、アイテムを置ける状態。
type ItemSlots struct {
	CanLoad    bool  // 偽なら、設定の画面が開いているなどで、今は置けない
	Count      int   // 置かれている数
	Max        int   // 置ける数の上限
	FreeOrders []int // 空いている重なりの順番
}

// ItemSlots は、今アイテムを置けるかと、空いている順番を返す。
func (c *Client) ItemSlots(ctx context.Context) (ItemSlots, error) {
	b, err := c.request(ctx, "ItemListRequest", itemsRequest{Spots: true})
	if err != nil {
		return ItemSlots{}, err
	}
	var data struct {
		CanLoad *bool  `json:"canLoadItemsRightNow"`
		Count   int    `json:"itemsInSceneCount"`
		Max     int    `json:"totalItemsAllowedCount"`
		Orders  *[]int `json:"availableSpots"`
	}
	if json.Unmarshal(b, &data) != nil || data.CanLoad == nil || data.Orders == nil {
		return ItemSlots{}, invalidFields("ItemList")
	}
	return ItemSlots{*data.CanLoad, data.Count, data.Max, *data.Orders}, nil
}

// ItemOptions は、アイテムの置き方。nil の項目は送らず、VTube Studio に任せる。
type ItemOptions struct {
	X, Y      *float64       // 画面の左下が -1, -1、右上が 1, 1。画面の外にも置ける
	Size      *float64       // 0〜1。手で置くと約0.32
	Rotation  *float64       // 角度(度)
	Smoothing *float64       // 動きのなめらかさ。0〜1
	Fade      *time.Duration // 現れるまでの時間。2秒まで
	Order     *int           // 重なりの順番。埋まっていれば、空いている順番になる

	FailIfOrderTaken bool // 真なら、Order が埋まっているときに ErrItemOrderTaken になる
	Censored         bool // 隠す効果を付ける
	Flipped          bool // 左右を反転する
	Locked           bool // 利用者が動かせないようにする

	// KeepAfterDisconnect が真なら、接続が切れてもアイテムを残す。偽なら、切れたときに
	// VTube Studio が消す。
	KeepAfterDisconnect bool
}

type itemLoadRequest struct {
	FileName         string   `json:"fileName"`
	X                *float64 `json:"positionX,omitempty"`
	Y                *float64 `json:"positionY,omitempty"`
	Size             *float64 `json:"size,omitempty"`
	Rotation         *float64 `json:"rotation,omitempty"`
	Fade             *float64 `json:"fadeTime,omitempty"`
	Order            *int     `json:"order,omitempty"`
	FailIfOrderTaken bool     `json:"failIfOrderTaken"`
	Smoothing        *float64 `json:"smoothing,omitempty"`
	Censored         bool     `json:"censored"`
	Flipped          bool     `json:"flipped"`
	Locked           bool     `json:"locked"`
	Unload           bool     `json:"unloadWhenPluginDisconnects"`
	*itemImage                // 画像のデータを置くときだけ
}

type itemImage struct {
	Data            []byte `json:"customDataBase64"` // encoding/json が Base64 にする
	Ask             bool   `json:"customDataAskUserFirst"`
	SkipWhitelisted bool   `json:"customDataSkipAskingUserIfWhitelisted"`
	Timer           int    `json:"customDataAskTimer"`
}

// LoadItem は、PCにあるファイルのアイテムを置く。fileName は ItemFile.Name と同じ。返す Item
// には、ID と FileName だけが入る。
//
// ファイルがなければ ErrItemFileNotFound、置ける数を超えていれば ErrTooManyItems、設定の画面が
// 開いているなどで今は置けなければ ErrUnavailable を含むエラーを返す。
//
// 接続が切れると、VTube Studio がアイテムを消す。Options.Reconnect が真でも、置き直さない。
// 切れても残すには ItemOptions.KeepAfterDisconnect を使う。
func (c *Client) LoadItem(ctx context.Context, fileName string, opts ItemOptions) (Item, error) {
	return c.loadItem(ctx, fileName, nil, opts)
}

// ItemImage は、アイテムとして置く画像のデータ。
type ItemImage struct {
	// FileName は、英数字とハイフンの名前に .png、.jpg、.gif のどれかを付けた、8〜32文字。
	FileName string
	// Data は、PNG、JPG、GIFのファイルの中身。5MB未満で、縦横は64〜2048ピクセル。
	Data []byte

	SkipConfirm    bool          // 真なら、置いてよいかを利用者に確かめない
	AlwaysConfirm  bool          // 真なら、前に許した画像も確かめる。SkipConfirm が真なら効かない
	ConfirmTimeout time.Duration // 確かめる画面を出しておく時間。1秒に切り上げる。0なら時間切れなし
}

// LoadItemImage は、画像のデータをアイテムとして置く。返す Item には、ID と、VTube Studio が
// 付けた FileName だけが入る。その名前は、VTube Studio を起動し直すまで LoadItem で使える。
//
// 先に RequestPermission で PermissionLoadImages の許可をもらう。なければ ErrPermissionRequired
// を含むエラーを返す。
//
// SkipConfirm が偽なら、利用者が画面で答えるまで戻らない。断られるか時間切れなら
// ErrItemRejected を含むエラーを返す。ctx を中断するとすぐに戻るが、画面は残るので、その後に
// 利用者が許すと、アイテムは置かれる。
//
// 画像を送り終わるまで、同じ Client のほかの要求は待つ。送るのに5秒以上かかると、接続を確かめる
// 処理が失敗し、接続が切れることがある。同じPCの VTube Studio ではまず起きないが、遅い回線の
// 先につなぐなら、画像を小さくする。
func (c *Client) LoadItemImage(ctx context.Context, image ItemImage, opts ItemOptions) (Item, error) {
	if len(image.Data) == 0 {
		return Item{}, errors.New("vts: ItemLoad: the image is empty")
	}
	timer := -1 // 時間切れなし
	if image.ConfirmTimeout > 0 {
		timer = int(math.Ceil(image.ConfirmTimeout.Seconds()))
	}
	return c.loadItem(ctx, image.FileName, &itemImage{image.Data, !image.SkipConfirm, !image.AlwaysConfirm, timer}, opts)
}

func (c *Client) loadItem(ctx context.Context, fileName string, image *itemImage, opts ItemOptions) (Item, error) {
	req := itemLoadRequest{fileName, opts.X, opts.Y, opts.Size, opts.Rotation, nil, opts.Order, opts.FailIfOrderTaken,
		opts.Smoothing, opts.Censored, opts.Flipped, opts.Locked, !opts.KeepAfterDisconnect, image}
	if opts.Fade != nil {
		req.Fade = new(opts.Fade.Seconds())
	}
	b, err := c.request(ctx, "ItemLoadRequest", req)
	if err != nil {
		return Item{}, err
	}
	var data struct {
		ID       *string `json:"instanceID"`
		FileName *string `json:"fileName"`
	}
	if json.Unmarshal(b, &data) != nil || data.ID == nil || data.FileName == nil {
		return Item{}, invalidFields("ItemLoad")
	}
	return Item{ID: *data.ID, FileName: *data.FileName}, nil
}

// ItemMatch は、消すアイテム。Own、IDs、FileNames のどれか1つに合えば消す。
type ItemMatch struct {
	Own       bool     // このプラグインが置いたものすべて
	IDs       []string // Item の ID
	FileNames []string // Item の FileName。同じファイルのものをすべて消す

	// IncludeOthers が真なら、IDs と FileNames に合えば、利用者や他のプラグインが置いたものも
	// 消す。これだけでは、何も選ばない。
	IncludeOthers bool
}

type itemUnloadRequest struct {
	All         bool     `json:"unloadAllInScene"`
	Own         bool     `json:"unloadAllLoadedByThisPlugin"`
	AllowOthers bool     `json:"allowUnloadingItemsLoadedByUserOrOtherPlugins"`
	IDs         []string `json:"instanceIDs,omitempty"`
	FileNames   []string `json:"fileNames,omitempty"`
}

// UnloadItems は、match に合うアイテムを消し、消したものを返す。1つも消えなくても失敗に
// しない。返す Item には、ID と FileName だけが入る。設定の画面が開いているなどで今は消せなければ、
// ErrUnavailable を含むエラーを返す。
//
// match に何も指定しなければ、送らずに失敗する。すべてを消すには UnloadAllItems を使う。
func (c *Client) UnloadItems(ctx context.Context, match ItemMatch) ([]Item, error) {
	if !match.Own && len(match.IDs)+len(match.FileNames) == 0 {
		return nil, errors.New("vts: ItemUnload: no item is specified")
	}
	return c.unloadItems(ctx, itemUnloadRequest{false, match.Own, match.IncludeOthers, match.IDs, match.FileNames})
}

// UnloadAllItems は、画面のアイテムをすべて消し、消したものを返す。利用者や他のプラグインが
// 置いたものも消える。自分が置いたものだけを消すには、UnloadItems で ItemMatch.Own を使う。
// 今は消せなければ ErrUnavailable を含むエラーを返す。
func (c *Client) UnloadAllItems(ctx context.Context) ([]Item, error) {
	return c.unloadItems(ctx, itemUnloadRequest{All: true, AllowOthers: true})
}

func (c *Client) unloadItems(ctx context.Context, req itemUnloadRequest) ([]Item, error) {
	b, err := c.request(ctx, "ItemUnloadRequest", req)
	if err != nil {
		return nil, err
	}
	var data struct {
		Items *[]struct {
			ID       string `json:"instanceID"`
			FileName string `json:"fileName"`
		} `json:"unloadedItems"`
	}
	if json.Unmarshal(b, &data) != nil || data.Items == nil {
		return nil, invalidFields("ItemUnload")
	}
	var items []Item
	for _, it := range *data.Items {
		items = append(items, Item{ID: it.ID, FileName: it.FileName})
	}
	return items, nil
}
