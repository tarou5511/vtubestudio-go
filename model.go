package vts

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Model は、VTube Studio で使えるモデル。
type Model struct {
	ID     string
	Name   string
	Loaded bool // 今読み込まれているか
}

// Models は、VTube Studio で使えるモデルをすべて返す。
func (c *Client) Models(ctx context.Context) ([]Model, error) {
	b, err := c.request(ctx, "AvailableModelsRequest", nil)
	if err != nil {
		return nil, err
	}
	var data struct {
		Models *[]struct {
			ID     *string `json:"modelID"`
			Name   string  `json:"modelName"`
			Loaded *bool   `json:"modelLoaded"`
		} `json:"availableModels"`
	}
	if json.Unmarshal(b, &data) != nil || data.Models == nil {
		return nil, invalidFields("AvailableModels")
	}
	var models []Model
	for _, m := range *data.Models {
		if m.ID == nil || m.Loaded == nil {
			return nil, invalidFields("AvailableModels")
		}
		models = append(models, Model{*m.ID, m.Name, *m.Loaded})
	}
	return models, nil
}

// ModelInfo は、今のモデル。
type ModelInfo struct {
	Loaded bool // 偽なら、読み込まれていないか、読み込みの途中。ほかの項目はゼロ値になる
	ID     string
	Name   string

	// ファイル名は、モデルのフォルダからの場所。
	File       string // VTube Studio の設定のファイル
	IconFile   string // なければ空
	Live2DFile string

	LoadTime    time.Duration // 読み込みにかかった時間
	SinceLoaded time.Duration // 読み込んでからの時間
	Parameters  int           // Live2Dパラメータの数
	ArtMeshes   int
	HasPhysics  bool // 物理演算のファイルがあるか
	Textures    int
	TextureSize int // テクスチャの1辺のピクセル数
	Position    ModelPosition
}

// ModelPosition は、モデルの位置、角度、大きさ。
type ModelPosition struct {
	X, Y     float64 // 画面の左下が -1, -1、右上が 1, 1
	Rotation float64 // 時計回りの角度(度)。VTube Studio からは0〜360で届き、傾いていなくても360のことがある
	Size     float64 // -100〜100
}

// ModelMove は、モデルの動かし方。nil の項目は変えない。
type ModelMove struct {
	X, Y     *float64 // -1000〜1000。画面の端が -1 と 1
	Rotation *float64 // 時計回りの角度で、-360〜360
	Size     *float64 // -100〜100

	Duration time.Duration // かける時間で、2秒まで。0なら、すぐに動く
	Relative bool          // 真なら、今の位置、角度、大きさからの差として動かす
}

// position は、届いた modelPosition。
type position struct {
	X        *float64 `json:"positionX"`
	Y        *float64 `json:"positionY"`
	Rotation *float64 `json:"rotation"`
	Size     *float64 `json:"size"`
}

// value は、項目がそろっていなければ偽を返す。
func (p *position) value() (ModelPosition, bool) {
	if p == nil || p.X == nil || p.Y == nil || p.Rotation == nil || p.Size == nil {
		return ModelPosition{}, false
	}
	return ModelPosition{*p.X, *p.Y, *p.Rotation, *p.Size}, true
}

// CurrentModel は、今のモデルを返す。
//
// モデルが読み込まれていないか、読み込みの途中なら、エラーではなく、Loaded が
// false の結果を返す。
func (c *Client) CurrentModel(ctx context.Context) (ModelInfo, error) {
	b, err := c.request(ctx, "CurrentModelRequest", nil)
	if err != nil {
		return ModelInfo{}, err
	}
	var data struct {
		Loaded      *bool     `json:"modelLoaded"`
		ID          *string   `json:"modelID"`
		Name        string    `json:"modelName"`
		File        string    `json:"vtsModelName"`
		IconFile    string    `json:"vtsModelIconName"`
		Live2DFile  string    `json:"live2DModelName"`
		LoadTime    int64     `json:"modelLoadTime"`
		SinceLoaded int64     `json:"timeSinceModelLoaded"`
		Parameters  int       `json:"numberOfLive2DParameters"`
		ArtMeshes   int       `json:"numberOfLive2DArtmeshes"`
		HasPhysics  bool      `json:"hasPhysicsFile"`
		Textures    int       `json:"numberOfTextures"`
		TextureSize int       `json:"textureResolution"`
		Position    *position `json:"modelPosition"`
	}
	if json.Unmarshal(b, &data) != nil || data.Loaded == nil {
		return ModelInfo{}, invalidFields("CurrentModel")
	}
	if !*data.Loaded {
		return ModelInfo{}, nil
	}
	p, ok := data.Position.value()
	if !ok || data.ID == nil {
		return ModelInfo{}, invalidFields("CurrentModel")
	}
	return ModelInfo{
		Loaded: true, ID: *data.ID, Name: data.Name,
		File: data.File, IconFile: data.IconFile, Live2DFile: data.Live2DFile,
		LoadTime:    time.Duration(data.LoadTime) * time.Millisecond,
		SinceLoaded: time.Duration(data.SinceLoaded) * time.Millisecond,
		Parameters:  data.Parameters, ArtMeshes: data.ArtMeshes, HasPhysics: data.HasPhysics,
		Textures: data.Textures, TextureSize: data.TextureSize, Position: p,
	}, nil
}

// LoadModel は、Client.Models で調べたIDのモデルへの切り替えを求め、応答にあるモデルのIDを返す。
//
// 読み込みが終わる前に返る。終わったことは SubscribeModelLoaded の通知で分かり、それまで
// Client.CurrentModel の Loaded は false になる。
//
// modelID のモデルがなければ ErrModelNotFound を含むエラーを返す。16進数32文字でないIDは、
// 番号が151の *APIError になる。続けて切り替えるには、2秒空ける必要がある。短すぎると ErrModelCooldown、設定の画面が
// 開いているか、別の読み込みの途中なら ErrModelUnavailable を含むエラーを返す。待ったり
// 送り直したりはしない。ctx の中断や切断で終わったときは、切り替わっていることもある。
func (c *Client) LoadModel(ctx context.Context, modelID string) (string, error) {
	if modelID == "" { // 送ると、今のモデルが取り外される(R19.5)
		return "", errors.New("vts: ModelLoad: empty model ID")
	}
	b, err := c.loadModel(ctx, modelID)
	if err != nil {
		return "", err
	}
	var data struct {
		ID *string `json:"modelID"`
	}
	if json.Unmarshal(b, &data) != nil || data.ID == nil {
		return "", invalidFields("ModelLoad")
	}
	return *data.ID, nil
}

// UnloadModel は、今のモデルを取り外す。読み込まれていなければ何もしない。
// 続けて呼ぶ間隔とエラーは LoadModel と同じで、取り外しが終わる前に返る。
func (c *Client) UnloadModel(ctx context.Context) error {
	_, err := c.loadModel(ctx, "")
	return err
}

func (c *Client) loadModel(ctx context.Context, modelID string) (json.RawMessage, error) {
	return c.request(ctx, "ModelLoadRequest", struct {
		ID string `json:"modelID"`
	}{modelID})
}

// MoveModel は、今のモデルを動かす。動かす項目が1つもなければ、送らずに失敗する。
//
//	// 1秒かけて、画面の中央に動かす。角度と大きさは変えない
//	err := c.MoveModel(ctx, vts.ModelMove{X: new(0.0), Y: new(0.0), Duration: time.Second})
//
// 前の移動の途中で呼ぶと、新しい移動に置き換わる。動いている間は、利用者が画面で
// 動かすことはできない。モデルが読み込まれていなければ ErrNoModelLoaded を含むエラーを返す。
func (c *Client) MoveModel(ctx context.Context, m ModelMove) error {
	if m.X == nil && m.Y == nil && m.Rotation == nil && m.Size == nil {
		return errors.New("vts: MoveModel: nothing to move")
	}
	_, err := c.request(ctx, "MoveModelRequest", struct {
		Seconds  float64  `json:"timeInSeconds"`
		Relative bool     `json:"valuesAreRelativeToModel"`
		X        *float64 `json:"positionX,omitempty"`
		Y        *float64 `json:"positionY,omitempty"`
		Rotation *float64 `json:"rotation,omitempty"`
		Size     *float64 `json:"size,omitempty"`
	}{m.Duration.Seconds(), m.Relative, m.X, m.Y, m.Rotation, m.Size})
	return err
}
