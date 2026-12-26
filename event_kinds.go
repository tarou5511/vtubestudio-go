package vts

import (
	"context"
	"encoding/json"
	"time"
)

// TrackingStatusEvent は、顔か手が見つかったか、見失ったときの通知。
type TrackingStatusEvent struct {
	Face, LeftHand, RightHand bool // 見つかっているか
}

// BackgroundChangedEvent は、背景が変わったときの通知。
type BackgroundChangedEvent struct {
	Name string // 画面の一覧に出る名前
}

// ModelConfigChangedEvent は、利用者が画面でモデルの設定を変えたときの通知。
type ModelConfigChangedEvent struct {
	ModelID        string
	ModelName      string
	HotkeysChanged bool // ホットキーの設定が変わったか
}

// ModelMovedEvent は、モデルの位置、角度、大きさが変わったときの通知。
type ModelMovedEvent struct {
	ModelID   string
	ModelName string
	Position  ModelPosition
}

// ModelOutlineEvent は、モデルのおおまかな輪郭の通知。
type ModelOutlineEvent struct {
	ModelID      string
	ModelName    string
	Points       []Point // 輪郭の順に並ぶ。3つ以上で、数は毎回変わる
	Center       Point   // Points の平均
	WindowWidth  int     // ピクセル
	WindowHeight int
}

// Point は、画面の中の位置。左下が -1, -1、右上が 1, 1 で、画面の外なら超える。
type Point struct {
	X, Y float64
}

// ModelAnimationEvent は、アニメーションの開始、終了と、アニメーションに付けた独自の通知。
type ModelAnimationEvent struct {
	Type      string        // Start、End、Custom
	Time      time.Duration // アニメーションの中の時間
	Data      string        // Custom なら付けられた文字、Start なら Anim_Start、End なら Anim_End
	Name      string        // アニメーションのファイル名
	Length    time.Duration // アニメーションの長さ
	Idle      bool          // 待機中のアニメーションか
	ModelID   string
	ModelName string
	IsItem    bool // Live2Dアイテムのアニメーションか
}

// AnimationFilter は、受け取るアニメーションの通知の絞り込み。ゼロ値なら、すべて受け取る。
type AnimationFilter struct {
	IgnoreItems bool // Live2Dアイテムを除く
	IgnoreIdle  bool // 待機中のアニメーションを除く
}

// PostProcessingEvent は、画面効果の有効と無効か、プリセットが変わったときの通知。続けて変わると、
// 途中の状態は届かないことがある。
type PostProcessingEvent struct {
	Active bool
	Preset string // 使っているプリセットの名前。なければ空
}

// CubismEditorEvent は、Live2D Cubism Editor との接続の変化の通知。
type CubismEditorEvent struct {
	Connecting        bool // 画面で、つなぐ設定になっているか
	Connected         bool // つながっているか
	SendingParameters bool // 画面で、パラメータを送る設定になっているか
}

// SubscribeTrackingStatus は、顔と手の追跡の変化の通知を登録する。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeTrackingStatus(ctx context.Context) (*Subscription[TrackingStatusEvent], error) {
	return subscribe(ctx, c, "TrackingStatusChangedEvent", struct{}{}, func(b json.RawMessage) (e TrackingStatusEvent, ok bool) {
		var d struct {
			Face  *bool `json:"faceFound"`
			Left  *bool `json:"leftHandFound"`
			Right *bool `json:"rightHandFound"`
		}
		if json.Unmarshal(b, &d) != nil || d.Face == nil || d.Left == nil || d.Right == nil {
			return e, false
		}
		return TrackingStatusEvent{*d.Face, *d.Left, *d.Right}, true
	})
}

// SubscribeBackgroundChanged は、背景の変化の通知を登録する。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeBackgroundChanged(ctx context.Context) (*Subscription[BackgroundChangedEvent], error) {
	return subscribe(ctx, c, "BackgroundChangedEvent", struct{}{}, func(b json.RawMessage) (e BackgroundChangedEvent, ok bool) {
		var d struct {
			Name *string `json:"backgroundName"`
		}
		if json.Unmarshal(b, &d) != nil || d.Name == nil {
			return e, false
		}
		return BackgroundChangedEvent{*d.Name}, true
	})
}

// SubscribeModelConfigChanged は、利用者が画面で変えた、モデルの設定の変化の通知を登録する。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelConfigChanged(ctx context.Context) (*Subscription[ModelConfigChangedEvent], error) {
	return subscribe(ctx, c, "ModelConfigChangedEvent", struct{}{}, func(b json.RawMessage) (e ModelConfigChangedEvent, ok bool) {
		var d struct {
			ID      *string `json:"modelID"`
			Name    string  `json:"modelName"`
			Hotkeys *bool   `json:"hotkeyConfigChanged"`
		}
		if json.Unmarshal(b, &d) != nil || d.ID == nil || d.Hotkeys == nil {
			return e, false
		}
		return ModelConfigChangedEvent{*d.ID, d.Name, *d.Hotkeys}, true
	})
}

// SubscribeModelMoved は、モデルの移動の通知を登録する。モデルが読み込まれていれば、登録した
// 直後に今の位置が届き、その後は、動いている間、描画のたびに届く。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelMoved(ctx context.Context) (*Subscription[ModelMovedEvent], error) {
	return subscribe(ctx, c, "ModelMovedEvent", struct{}{}, func(b json.RawMessage) (e ModelMovedEvent, ok bool) {
		var d struct {
			ID       *string   `json:"modelID"`
			Name     string    `json:"modelName"`
			Position *position `json:"modelPosition"`
		}
		if json.Unmarshal(b, &d) != nil || d.ID == nil {
			return e, false
		}
		p, ok := d.Position.value()
		if !ok {
			return e, false
		}
		return ModelMovedEvent{*d.ID, d.Name, p}, true
	})
}

// SubscribeModelOutline は、モデルの輪郭の通知を登録する。モデルが読み込まれている間、
// 毎秒15回届く。draw が真なら、VTube Studio の画面にも輪郭を描く。重くなることがあるので、
// 確かめるときにだけ使う。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelOutline(ctx context.Context, draw bool) (*Subscription[ModelOutlineEvent], error) {
	config := struct {
		Draw bool `json:"draw,omitempty"`
	}{draw}
	return subscribe(ctx, c, "ModelOutlineEvent", config, func(b json.RawMessage) (e ModelOutlineEvent, ok bool) {
		var d struct {
			ID     *string `json:"modelID"`
			Name   string  `json:"modelName"`
			Points *[]struct {
				X *float64 `json:"x"`
				Y *float64 `json:"y"`
			} `json:"convexHull"`
			Center struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"convexHullCenter"`
			Window struct { // 1920.0 の形で届いても読めるようにする
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"windowSize"`
		}
		if json.Unmarshal(b, &d) != nil || d.ID == nil || d.Points == nil {
			return e, false
		}
		out := ModelOutlineEvent{ModelID: *d.ID, ModelName: d.Name, Center: Point(d.Center),
			WindowWidth: int(d.Window.X), WindowHeight: int(d.Window.Y)}
		for _, p := range *d.Points {
			if p.X == nil || p.Y == nil {
				return e, false
			}
			out.Points = append(out.Points, Point{*p.X, *p.Y})
		}
		return out, true
	})
}

// SubscribeModelAnimation は、アニメーションの開始、終了と、アニメーションに付けた独自の通知を
// 登録する。待機中のアニメーションでは、繰り返すたびに開始と終了が届く。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelAnimation(ctx context.Context, f AnimationFilter) (*Subscription[ModelAnimationEvent], error) {
	config := struct {
		IgnoreItems bool `json:"ignoreLive2DItems,omitempty"`
		IgnoreIdle  bool `json:"ignoreIdleAnimations,omitempty"`
	}(f)
	return subscribe(ctx, c, "ModelAnimationEvent", config, func(b json.RawMessage) (e ModelAnimationEvent, ok bool) {
		var d struct {
			Type      *string `json:"animationEventType"`
			Time      float64 `json:"animationEventTime"`
			Data      string  `json:"animationEventData"`
			Name      *string `json:"animationName"`
			Length    float64 `json:"animationLength"`
			Idle      bool    `json:"isIdleAnimation"`
			ModelID   string  `json:"modelID"`
			ModelName string  `json:"modelName"`
			IsItem    bool    `json:"isLive2DItem"`
		}
		if json.Unmarshal(b, &d) != nil || d.Type == nil || d.Name == nil {
			return e, false
		}
		return ModelAnimationEvent{*d.Type, seconds(d.Time), d.Data, *d.Name, seconds(d.Length), d.Idle, d.ModelID, d.ModelName, d.IsItem}, true
	})
}

// SubscribePostProcessing は、画面効果の変化の通知を登録する。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribePostProcessing(ctx context.Context) (*Subscription[PostProcessingEvent], error) {
	return subscribe(ctx, c, "PostProcessingEvent", struct{}{}, func(b json.RawMessage) (e PostProcessingEvent, ok bool) {
		var d struct {
			Active *bool  `json:"currentOnState"`
			Preset string `json:"currentPreset"`
		}
		if json.Unmarshal(b, &d) != nil || d.Active == nil {
			return e, false
		}
		return PostProcessingEvent{*d.Active, d.Preset}, true
	})
}

// SubscribeCubismEditor は、Live2D Cubism Editor との接続の変化の通知を登録する。
// 登録した直後に、今の状態が1回届く。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeCubismEditor(ctx context.Context) (*Subscription[CubismEditorEvent], error) {
	return subscribe(ctx, c, "Live2DCubismEditorConnectedEvent", struct{}{}, func(b json.RawMessage) (e CubismEditorEvent, ok bool) {
		var d struct {
			Connecting *bool `json:"tryingToConnect"`
			Connected  *bool `json:"connected"`
			Sending    *bool `json:"shouldSendParameters"`
		}
		if json.Unmarshal(b, &d) != nil || d.Connecting == nil || d.Connected == nil || d.Sending == nil {
			return e, false
		}
		return CubismEditorEvent{*d.Connecting, *d.Connected, *d.Sending}, true
	})
}

// ItemEvent は、アイテムが置かれた、消された、クリックされたなどの通知。
type ItemEvent struct {
	// Type は、何が起きたか。VTube Studio から届いた文字のまま。
	//   - Added、Removed: 置かれた、消された
	//   - DroppedPinned、DroppedUnpinned: モデルに固定された、固定されずに置き直された
	//   - Clicked: クリックされた
	//   - Locked、Unlocked: 動かせなくなった、動かせるようになった
	Type     string
	ItemID   string // Item の ID
	FileName string
	Position Point // Added では、置く位置に動く前の 0, 0 になる
}

// ItemFilter は、受け取るアイテムの通知の絞り込み。IDs と FileNames のどれか1つに合えば
// 受け取る。ゼロ値なら、すべて受け取る。
type ItemFilter struct {
	IDs       []string // Item の ID
	FileNames []string // ファイル名の一部
}

// SubscribeItem は、アイテムの通知を登録する。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeItem(ctx context.Context, f ItemFilter) (*Subscription[ItemEvent], error) {
	config := struct {
		IDs       []string `json:"itemInstanceIDs,omitempty"`
		FileNames []string `json:"itemFileNames,omitempty"`
	}(f)
	return subscribe(ctx, c, "ItemEvent", config, func(b json.RawMessage) (e ItemEvent, ok bool) {
		var d struct {
			Type     *string `json:"itemEventType"`
			ID       *string `json:"itemInstanceID"`
			FileName string  `json:"itemFileName"`
			Position struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"itemPosition"`
		}
		if json.Unmarshal(b, &d) != nil || d.Type == nil || d.ID == nil {
			return e, false
		}
		return ItemEvent{*d.Type, *d.ID, d.FileName, Point(d.Position)}, true
	})
}

// ModelClickedEvent は、VTube Studio の画面がクリックされたときの通知。
type ModelClickedEvent struct {
	ModelLoaded  bool
	ModelID      string
	ModelName    string
	OnModel      bool // モデルの上か
	Button       int  // 0が左、1が右、2が中
	Position     Point
	WindowWidth  int // ピクセル
	WindowHeight int
	ArtMeshes    []ArtMeshHit // クリックした位置にあるArtMesh。届いた順
}

// ArtMeshHit は、クリックした位置にあるArtMesh。
type ArtMeshHit struct {
	Order    int         // 重なりの順。0がいちばん前
	Masked   bool        // 隠されているか。公式文書に、詳しい説明はない
	Position PinPosition // ItemPin.At にそのまま使える
}

// SubscribeModelClicked は、クリックの通知を登録する。onlyModel が真なら、モデルの上の
// クリックだけを受け取る。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelClicked(ctx context.Context, onlyModel bool) (*Subscription[ModelClickedEvent], error) {
	config := struct {
		OnlyModel bool `json:"onlyClicksOnModel"`
	}{onlyModel}
	return subscribe(ctx, c, "ModelClickedEvent", config, func(b json.RawMessage) (e ModelClickedEvent, ok bool) {
		var d struct {
			ModelLoaded bool   `json:"modelLoaded"`
			ModelID     string `json:"loadedModelID"`
			ModelName   string `json:"loadedModelName"`
			OnModel     *bool  `json:"modelWasClicked"`
			Button      *int   `json:"mouseButtonID"`
			Position    struct {
				X *float64 `json:"x"`
				Y *float64 `json:"y"`
			} `json:"clickPosition"`
			Window struct { // 1920.0 の形で届いても読めるようにする
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"windowSize"`
			Hits []struct {
				Order  int  `json:"artMeshOrder"`
				Masked bool `json:"isMasked"`
				Info   struct {
					ModelID string   `json:"modelID"`
					ArtMesh *string  `json:"artMeshID"`
					ID1     *int     `json:"vertexID1"`
					ID2     *int     `json:"vertexID2"`
					ID3     *int     `json:"vertexID3"`
					Weight1 *float64 `json:"vertexWeight1"`
					Weight2 *float64 `json:"vertexWeight2"`
					Weight3 *float64 `json:"vertexWeight3"`
				} `json:"hitInfo"`
			} `json:"artMeshHits"`
		}
		if json.Unmarshal(b, &d) != nil || d.OnModel == nil || d.Button == nil || d.Position.X == nil || d.Position.Y == nil {
			return e, false
		}
		out := ModelClickedEvent{ModelLoaded: d.ModelLoaded, ModelID: d.ModelID, ModelName: d.ModelName, OnModel: *d.OnModel,
			Button: *d.Button, Position: Point{*d.Position.X, *d.Position.Y}, WindowWidth: int(d.Window.X), WindowHeight: int(d.Window.Y)}
		for _, h := range d.Hits {
			i := h.Info
			if i.ArtMesh == nil || i.ID1 == nil || i.ID2 == nil || i.ID3 == nil || i.Weight1 == nil || i.Weight2 == nil || i.Weight3 == nil {
				return e, false
			}
			out.ArtMeshes = append(out.ArtMeshes, ArtMeshHit{h.Order, h.Masked, PinPosition{ModelID: i.ModelID, ArtMesh: *i.ArtMesh,
				Vertices: [3]int{*i.ID1, *i.ID2, *i.ID3}, Weights: [3]float64{*i.Weight1, *i.Weight2, *i.Weight3}}})
		}
		return out, true
	})
}
