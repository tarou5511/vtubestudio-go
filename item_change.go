package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ItemMove は、アイテムの動かし方。nil の項目は変えない。1つ以上を指定する。
type ItemMove struct {
	ID string // Item の ID

	X, Y     *float64 // 画面の左下が -1, -1、右上が 1, 1
	Size     *float64 // 0〜1
	Rotation *float64 // 角度(度)
	Order    *int     // 重なりの順番
	Flip     *bool    // 真なら左右を反転し、偽なら元の向きにする

	Duration    time.Duration // かける時間で、30秒まで。0なら、すぐに動く
	Easing      Easing        // 空なら EaseLinear
	UserCanStop bool          // 真なら、動いている間に利用者がつかむと止まる
}

// Easing は、アイテムの動き方。
type Easing string

const (
	EaseLinear    Easing = "linear"    // 同じ速さ
	EaseIn        Easing = "easeIn"    // ゆっくり始まる
	EaseOut       Easing = "easeOut"   // ゆっくり終わる
	EaseBoth      Easing = "easeBoth"  // ゆっくり始まり、ゆっくり終わる
	EaseOvershoot Easing = "overshoot" // 行き過ぎてから戻る
	EaseZip       Easing = "zip"       // 一気に動く
)

// ItemMoveResult は、MoveItems の、アイテムごとの結果。
type ItemMoveResult struct {
	ID  string
	Err error // 成功なら nil、失敗なら *APIError
}

const (
	maxItemMoves = 64    // 公式では、65個目からは黙って無視される(R27.4)
	unchanged    = -1000 // 移動で、これ以下なら変えない(R27.2)
)

// MoveItems は、アイテムを動かし、結果を VTube Studio が返した順で返す。1度に64個まで。
// 動き終わるのは待たない。
//
//	// 1秒かけて、画面の中央に動かす
//	_, err := c.MoveItems(ctx, vts.ItemMove{ID: item.ID, X: new(0.0), Y: new(0.0), Duration: time.Second})
//
// 1つでも動かせなければ、すべての結果と、失敗をまとめたエラーの両方を返す。成功したものは
// 動いている。エラーは、errors.Is(err, ErrItemNotFound) のように調べられる。
//
// アイテムが0個か65個以上のとき、変える項目がないアイテムがあるとき、同じIDが2回あるとき、
// -1000以下の値があるときは、送らずに失敗する。
func (c *Client) MoveItems(ctx context.Context, moves ...ItemMove) ([]ItemMoveResult, error) {
	if len(moves) == 0 || len(moves) > maxItemMoves {
		return nil, fmt.Errorf("vts: ItemMove: %d items, want 1 to %d", len(moves), maxItemMoves)
	}
	type itemMove struct {
		ID          string  `json:"itemInstanceID"`
		Time        float64 `json:"timeInSeconds"`
		Easing      Easing  `json:"fadeMode"`
		X           float64 `json:"positionX"`
		Y           float64 `json:"positionY"`
		Size        float64 `json:"size"`
		Rotation    float64 `json:"rotation"`
		Order       int     `json:"order"`
		SetFlip     bool    `json:"setFlip"`
		Flip        bool    `json:"flip"`
		UserCanStop bool    `json:"userCanStop"`
	}
	list := make([]itemMove, len(moves))
	seen := map[string]bool{}
	for i, m := range moves {
		switch {
		case m.X == nil && m.Y == nil && m.Size == nil && m.Rotation == nil && m.Order == nil && m.Flip == nil:
			return nil, fmt.Errorf("vts: ItemMove: item %d has nothing to change", i)
		case seen[m.ID]:
			return nil, fmt.Errorf("vts: ItemMove: item %d has the same ID as another", i)
		case atMost(m.X, unchanged) || atMost(m.Y, unchanged) || atMost(m.Size, unchanged) ||
			atMost(m.Rotation, unchanged) || atMost(m.Order, unchanged):
			return nil, fmt.Errorf("vts: ItemMove: item %d has a value of %d or less", i, unchanged)
		}
		seen[m.ID] = true
		list[i] = itemMove{m.ID, m.Duration.Seconds(), m.Easing, or(m.X, unchanged), or(m.Y, unchanged), or(m.Size, unchanged),
			or(m.Rotation, unchanged), or(m.Order, unchanged), m.Flip != nil, or(m.Flip, false), m.UserCanStop}
		if m.Easing == "" {
			list[i].Easing = EaseLinear
		}
	}
	b, err := c.request(ctx, "ItemMoveRequest", struct {
		Items []itemMove `json:"itemsToMove"`
	}{list})
	if err != nil {
		return nil, err
	}
	var data struct {
		Items *[]struct {
			ID      *string `json:"itemInstanceID"`
			Success *bool   `json:"success"`
			ErrorID int     `json:"errorID"`
		} `json:"movedItems"`
	}
	if json.Unmarshal(b, &data) != nil || data.Items == nil {
		return nil, invalidFields("ItemMove")
	}
	var results []ItemMoveResult
	var failures []error
	for _, it := range *data.Items {
		if it.ID == nil || it.Success == nil {
			return nil, invalidFields("ItemMove")
		}
		r := ItemMoveResult{ID: *it.ID}
		if !*it.Success {
			r.Err = &APIError{ID: it.ErrorID}
			failures = append(failures, fmt.Errorf("vts: ItemMove: item %q: %w", c.secrets.mask(r.ID), r.Err))
		}
		results = append(results, r)
	}
	return results, errors.Join(failures...)
}

// atMost は、p が指定されていて、limit 以下かを返す。
func atMost[T int | float64](p *T, limit T) bool { return p != nil && *p <= limit }

// or は、p の指す値を返す。nil なら other を返す。
func or[T any](p *T, other T) T {
	if p == nil {
		return other
	}
	return *p
}

// ItemSort は、アイテムをモデルの部品の間に挟む位置。
type ItemSort struct {
	Insert     bool // 真ならモデルの間に挟み、偽なら挟むのをやめる
	InsertBack bool // Live2Dアイテムの後ろ側も挟む。ほかのアイテムでは無視される

	Front ItemLayer // 挟む先。Live2Dアイテムでは、前側を挟む先
	Back  ItemLayer // Live2Dアイテムの後ろ側を挟む先。FullyInFront は使えない

	// SplitAt は、Live2Dアイテムを前側と後ろ側に分ける、アイテムのArtMeshの名前。空なら変えない。
	SplitAt string
}

// ItemLayer は、挟む先。どれか1つだけを指定する。ゼロ値なら変えない。
type ItemLayer struct {
	ArtMesh      string // 今のモデルの、このArtMeshの所
	FullyInFront bool   // モデルより完全に前
	FullyBehind  bool   // モデルより完全に後ろ
}

// value は、送る種類と値を返す。2つ以上が指定されていれば偽を返す。
func (l ItemLayer) value() (kind, value string, ok bool) {
	switch l {
	case ItemLayer{}:
		return "Unchanged", "", true
	case ItemLayer{FullyInFront: true}:
		return "UseSpecialID", "FullyInFront", true
	case ItemLayer{FullyBehind: true}:
		return "UseSpecialID", "FullyInBack", true
	case ItemLayer{ArtMesh: l.ArtMesh}:
		return "UseArtMeshID", l.ArtMesh, true
	}
	return "", "", false
}

// ItemSortResult は、SortItem の結果。
type ItemSortResult struct {
	ModelLoaded bool
	ModelID     string
	ModelName   string
	FrontFound  bool // ItemSort.Front の挟む先が、今のモデルにあったか。変えなければ偽
	BackFound   bool // ItemSort.Back の挟む先が、今のモデルにあったか。変えないときと FullyBehind では偽
}

// SortItem は、itemID のアイテムを、モデルの部品の間に挟む。
//
// 挟む先のArtMeshが今のモデルになくても、失敗にはならない。ItemSortResult の FrontFound と
// BackFound で分かる。アイテムがなければ ErrItemNotFound を含むエラーを返す。
func (c *Client) SortItem(ctx context.Context, itemID string, sort ItemSort) (ItemSortResult, error) {
	front, frontValue, ok1 := sort.Front.value()
	back, backValue, ok2 := sort.Back.value()
	if !ok1 || !ok2 || sort.Back.FullyInFront {
		return ItemSortResult{}, errors.New("vts: ItemSort: invalid ItemLayer")
	}
	split := "Unchanged"
	if sort.SplitAt != "" {
		split = "UseArtMeshID"
	}
	b, err := c.request(ctx, "ItemSortRequest", struct {
		ID         string `json:"itemInstanceID"`
		FrontOn    bool   `json:"frontOn"`
		BackOn     bool   `json:"backOn"`
		SetSplit   string `json:"setSplitPoint"`
		SetFront   string `json:"setFrontOrder"`
		SetBack    string `json:"setBackOrder"`
		SplitAt    string `json:"splitAt"`
		FrontOrder string `json:"withinModelOrderFront"`
		BackOrder  string `json:"withinModelOrderBack"`
	}{itemID, sort.Insert, sort.InsertBack, split, front, back, sort.SplitAt, frontValue, backValue})
	if err != nil {
		return ItemSortResult{}, err
	}
	var data struct {
		ModelLoaded *bool  `json:"modelLoaded"`
		ModelID     string `json:"modelID"`
		ModelName   string `json:"modelName"`
		FrontFound  bool   `json:"loadedModelHadRequestedFrontLayer"`
		BackFound   bool   `json:"loadedModelHadRequestedBackLayer"`
	}
	if json.Unmarshal(b, &data) != nil || data.ModelLoaded == nil {
		return ItemSortResult{}, invalidFields("ItemSort")
	}
	return ItemSortResult{*data.ModelLoaded, data.ModelID, data.ModelName, data.FrontFound, data.BackFound}, nil
}

// ItemControl は、アイテムの見た目とアニメーションの変え方。nil の項目は変えない。1つ以上を
// 指定する。動かない画像では、Brightness と Opacity だけが使える。
type ItemControl struct {
	Brightness *float64 // 1が元の明るさで、小さいほど暗い。公式に範囲の記載はない
	Opacity    *float64 // 1が元のままで、小さいほど透ける。公式に範囲の記載はない
	FrameRate  *float64 // 1秒あたりのコマ数。0.1〜120
	Frame      *int     // 移るコマ。0から数える
	Play       *bool    // 真なら再生し、偽なら止める

	// StopFrames は、アニメーションが自動で止まるコマで、1024個まで。nil なら変えず、
	// nil でない空の一覧なら、すべて取り消す。
	StopFrames []int
}

// ItemAnimation は、アイテムのアニメーションの状態。動かない画像では意味がない。
type ItemAnimation struct {
	Frame   int  // 今のコマ
	Playing bool // 再生中か
}

// ControlItem は、itemID のアイテムの見た目とアニメーションを変える。Live2Dのアイテムには
// 使えない。アイテムがなければ ErrItemNotFound を含むエラーを返す。
//
// 変える項目が1つもないか、負の値があれば、送らずに失敗する。
func (c *Client) ControlItem(ctx context.Context, itemID string, control ItemControl) (ItemAnimation, error) {
	const unchanged = -1 // R28.2
	if control.Brightness == nil && control.Opacity == nil && control.FrameRate == nil && control.Frame == nil &&
		control.Play == nil && control.StopFrames == nil {
		return ItemAnimation{}, errors.New("vts: ItemAnimationControl: nothing to change")
	}
	if negative(control.Brightness) || negative(control.Opacity) || negative(control.FrameRate) || negative(control.Frame) {
		return ItemAnimation{}, errors.New("vts: ItemAnimationControl: negative value")
	}
	b, err := c.request(ctx, "ItemAnimationControlRequest", struct {
		ID         string  `json:"itemInstanceID"`
		FrameRate  float64 `json:"framerate"`
		Frame      int     `json:"frame"`
		Brightness float64 `json:"brightness"`
		Opacity    float64 `json:"opacity"`
		SetStops   bool    `json:"setAutoStopFrames"`
		StopFrames []int   `json:"autoStopFrames"`
		SetPlay    bool    `json:"setAnimationPlayState"`
		Play       bool    `json:"animationPlayState"`
	}{itemID, or(control.FrameRate, unchanged), or(control.Frame, unchanged), or(control.Brightness, unchanged),
		or(control.Opacity, unchanged), control.StopFrames != nil, append([]int{}, control.StopFrames...),
		control.Play != nil, or(control.Play, false)})
	if err != nil {
		return ItemAnimation{}, err
	}
	var data struct {
		Frame   int  `json:"frame"`
		Playing bool `json:"animationPlaying"`
	}
	if json.Unmarshal(b, &data) != nil {
		return ItemAnimation{}, invalidFields("ItemAnimationControl")
	}
	return ItemAnimation(data), nil
}

func negative[T int | float64](p *T) bool { return p != nil && *p < 0 }

// ItemPin は、アイテムをモデルに固定する位置、角度、大きさ。
type ItemPin struct {
	At PinPosition

	Angle     float64   // 角度(度)
	AngleFrom AngleBase // Angle の基準。空なら AngleFromItem なので、Angle が0なら変わらない

	// Size は、今の大きさに足す値で、-1〜1。AbsoluteSize が真なら、画面での大きさで、0〜1。
	Size         float64
	AbsoluteSize bool
}

// PinPosition は、モデルの中の、固定する位置。クリックの通知の ArtMeshHit.Position は、
// そのまま使える。
type PinPosition struct {
	ModelID string // 空なら今のモデル。今のモデルと違えば ErrModelNotFound になる
	ArtMesh string // 空なら、VTube Studio がでたらめに選ぶ
	Random  bool   // 真なら、ArtMeshの中のでたらめな位置。偽なら中央

	// Weights があれば、Random は使わず、ArtMeshの中の三角形の、この位置にする。Vertices は
	// 三角形の頂点の番号、Weights はそれぞれの割合で、合わせて1になる。
	Vertices [3]int
	Weights  [3]float64
}

// AngleBase は、固定するときの角度の基準。
type AngleBase string

const (
	AngleFromItem   AngleBase = "RelativeToCurrentItemRotation" // 今のアイテムの角度
	AngleFromWindow AngleBase = "RelativeToWorld"               // 画面
	AngleFromModel  AngleBase = "RelativeToModel"               // モデルの角度
	AngleFromPin    AngleBase = "RelativeToPinPosition"         // 固定した場所の向き
)

type itemPinRequest struct {
	Pin       bool      `json:"pin"`
	ID        string    `json:"itemInstanceID"`
	AngleFrom AngleBase `json:"angleRelativeTo,omitempty"`
	SizeFrom  string    `json:"sizeRelativeTo,omitempty"`
	Type      string    `json:"vertexPinType,omitempty"`
	Info      *pinInfo  `json:"pinInfo,omitempty"`
}

type pinInfo struct {
	ModelID string  `json:"modelID"`
	ArtMesh string  `json:"artMeshID"`
	Angle   float64 `json:"angle"`
	Size    float64 `json:"size"`
	*pinVertices
}

type pinVertices struct {
	ID1     int     `json:"vertexID1"`
	ID2     int     `json:"vertexID2"`
	ID3     int     `json:"vertexID3"`
	Weight1 float64 `json:"vertexWeight1"`
	Weight2 float64 `json:"vertexWeight2"`
	Weight3 float64 `json:"vertexWeight3"`
}

// PinItem は、itemID のアイテムを、今のモデルに固定する。固定したアイテムは、モデルと一緒に
// 動く。
//
//	// 髪の部品の中央に、今の角度と大きさのまま固定する
//	err := c.PinItem(ctx, item.ID, vts.ItemPin{At: vts.PinPosition{ArtMesh: "hair_right_4"}})
//
// アイテムがなければ ErrItemNotFound、ArtMeshがなければ ErrArtMeshNotFound を含むエラーを返す。
func (c *Client) PinItem(ctx context.Context, itemID string, pin ItemPin) error {
	req := itemPinRequest{true, itemID, pin.AngleFrom, "RelativeToCurrentItemSize", "Center",
		&pinInfo{ModelID: pin.At.ModelID, ArtMesh: pin.At.ArtMesh, Angle: pin.Angle, Size: pin.Size}}
	if pin.AngleFrom == "" {
		req.AngleFrom = AngleFromItem
	}
	if pin.AbsoluteSize {
		req.SizeFrom = "RelativeToWorld"
	}
	if v, w := pin.At.Vertices, pin.At.Weights; w != [3]float64{} {
		req.Type = "Provided"
		req.Info.pinVertices = &pinVertices{v[0], v[1], v[2], w[0], w[1], w[2]}
	} else if pin.At.Random {
		req.Type = "Random"
	}
	return c.pinItem(ctx, req)
}

// UnpinItem は、itemID のアイテムの固定を外す。アイテムがなければ ErrItemNotFound を含む
// エラーを返す。
func (c *Client) UnpinItem(ctx context.Context, itemID string) error {
	return c.pinItem(ctx, itemPinRequest{ID: itemID})
}

func (c *Client) pinItem(ctx context.Context, req itemPinRequest) error {
	b, err := c.request(ctx, "ItemPinRequest", req)
	if err != nil {
		return err
	}
	var data struct {
		Pinned *bool `json:"isPinned"`
	}
	if json.Unmarshal(b, &data) != nil || data.Pinned == nil {
		return invalidFields("ItemPin")
	}
	if *data.Pinned != req.Pin {
		return fmt.Errorf("vts: ItemPin: %w: isPinned is %v", ErrUnexpectedResponse, *data.Pinned)
	}
	return nil
}
