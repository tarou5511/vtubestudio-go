package vts

import (
	"context"
	"encoding/json"
	"time"
)

// Live2DParameterList は、今のモデルのLive2Dパラメータの一覧。
type Live2DParameterList struct {
	ModelLoaded bool // 偽なら、モデルが読み込まれていない
	ModelName   string
	ModelID     string
	Parameters  []Parameter // VTube Studio が返した順。AddedBy は空になる
}

// Statistics は、VTube Studio の動作の情報。
type Statistics struct {
	Uptime           time.Duration // 起動してからの時間
	FPS              int           // 1秒あたりの描画の回数
	Version          string
	AllowedPlugins   int // 利用者が許可したプラグインの数
	ConnectedPlugins int // 今つながっているプラグインの数
	StartedWithSteam bool
	WindowWidth      int // ピクセル
	WindowHeight     int
	Fullscreen       bool
}

// Folders は、VTube Studio のフォルダの名前。StreamingAssets フォルダの中にある。
type Folders struct {
	Models      string
	Backgrounds string
	Items       string
	Config      string
	Logs        string
	Backup      string
}

// SceneLighting は、画面の光の色をモデルに重ねる設定と、今の色。
type SceneLighting struct {
	Active        bool // 偽なら、色はすべて白になる
	ItemsIncluded bool // アイテムにも重ねるか
	WindowCapture bool // 真ならウィンドウ、偽なら画面から色を取る
	Brightness    int  // 0〜100
	Boost         int  // 0〜100
	Smoothing     int  // 0〜60
	Overlay       RGB  // 重ねる色。0〜459で、255を超えることがある
	Average       RGB  // 取った色の平均。0〜255

	// 色を取る場所ごとの色。
	Left, Middle, Right LightingPart
}

// LightingPart は、画面の一部から取った色。
type LightingPart struct {
	Active bool // 使っているか
	Color  RGB
}

// RGB は、VTube Studio が返す色。255を超えることがある。
type RGB struct {
	R, G, B int
}

// Parameter は、name のパラメータの今の値を返す。最初からあるものと、カスタムパラメータの
// どちらでもよい。なければ ErrParameterNotFound を含むエラーを返す。
func (c *Client) Parameter(ctx context.Context, name string) (Parameter, error) {
	b, err := c.request(ctx, "ParameterValueRequest", struct {
		Name string `json:"name"`
	}{name})
	if err != nil {
		return Parameter{}, err
	}
	var data parameterData
	if json.Unmarshal(b, &data) != nil {
		return Parameter{}, invalidFields("ParameterValue")
	}
	p, ok := data.value()
	if !ok {
		return Parameter{}, invalidFields("ParameterValue")
	}
	return p, nil
}

// Live2DParameters は、今のモデルのLive2Dパラメータと、その今の値をすべて返す。
//
// モデルが読み込まれていなければ、エラーではなく、ModelLoaded が false で空の一覧を返す。
func (c *Client) Live2DParameters(ctx context.Context) (Live2DParameterList, error) {
	b, err := c.request(ctx, "Live2DParameterListRequest", nil)
	if err != nil {
		return Live2DParameterList{}, err
	}
	var data struct {
		ModelLoaded *bool            `json:"modelLoaded"`
		ModelName   string           `json:"modelName"`
		ModelID     string           `json:"modelID"`
		Parameters  *[]parameterData `json:"parameters"`
	}
	if json.Unmarshal(b, &data) != nil || data.ModelLoaded == nil || data.Parameters == nil {
		return Live2DParameterList{}, invalidFields("Live2DParameterList")
	}
	list := Live2DParameterList{ModelLoaded: *data.ModelLoaded, ModelName: data.ModelName, ModelID: data.ModelID}
	for _, d := range *data.Parameters {
		p, ok := d.value()
		if !ok {
			return Live2DParameterList{}, invalidFields("Live2DParameterList")
		}
		list.Parameters = append(list.Parameters, p)
	}
	return list, nil
}

// FaceFound は、顔の追跡で、今、顔が見つかっているかを返す。
// 変化を知るには SubscribeTrackingStatus を使う。
func (c *Client) FaceFound(ctx context.Context) (bool, error) {
	b, err := c.request(ctx, "FaceFoundRequest", nil)
	if err != nil {
		return false, err
	}
	var data struct {
		Found *bool `json:"found"`
	}
	if json.Unmarshal(b, &data) != nil || data.Found == nil {
		return false, invalidFields("FaceFound")
	}
	return *data.Found, nil
}

// Statistics は、VTube Studio の動作の情報を返す。
func (c *Client) Statistics(ctx context.Context) (Statistics, error) {
	b, err := c.request(ctx, "StatisticsRequest", nil)
	if err != nil {
		return Statistics{}, err
	}
	var data struct {
		Uptime           *int64 `json:"uptime"`
		FPS              *int   `json:"framerate"`
		Version          string `json:"vTubeStudioVersion"`
		AllowedPlugins   int    `json:"allowedPlugins"`
		ConnectedPlugins int    `json:"connectedPlugins"`
		StartedWithSteam bool   `json:"startedWithSteam"`
		WindowWidth      *int   `json:"windowWidth"`
		WindowHeight     *int   `json:"windowHeight"`
		Fullscreen       bool   `json:"windowIsFullscreen"`
	}
	if json.Unmarshal(b, &data) != nil || data.Uptime == nil || data.FPS == nil || data.WindowWidth == nil || data.WindowHeight == nil {
		return Statistics{}, invalidFields("Statistics")
	}
	return Statistics{time.Duration(*data.Uptime) * time.Millisecond, *data.FPS, data.Version, data.AllowedPlugins,
		data.ConnectedPlugins, data.StartedWithSteam, *data.WindowWidth, *data.WindowHeight, data.Fullscreen}, nil
}

// Folders は、VTube Studio のフォルダの名前を返す。
func (c *Client) Folders(ctx context.Context) (Folders, error) {
	b, err := c.request(ctx, "VTSFolderInfoRequest", nil)
	if err != nil {
		return Folders{}, err
	}
	var data struct {
		Models      *string `json:"models"`
		Backgrounds string  `json:"backgrounds"`
		Items       *string `json:"items"`
		Config      string  `json:"config"`
		Logs        string  `json:"logs"`
		Backup      string  `json:"backup"`
	}
	if json.Unmarshal(b, &data) != nil || data.Models == nil || data.Items == nil {
		return Folders{}, invalidFields("VTSFolderInfo")
	}
	return Folders{*data.Models, data.Backgrounds, *data.Items, data.Config, data.Logs, data.Backup}, nil
}

// SceneLighting は、画面の光の色をモデルに重ねる設定と、今の色を返す。
func (c *Client) SceneLighting(ctx context.Context) (SceneLighting, error) {
	b, err := c.request(ctx, "SceneColorOverlayInfoRequest", nil)
	if err != nil {
		return SceneLighting{}, err
	}
	type part struct {
		Active bool `json:"active"`
		R      int  `json:"colorR"`
		G      int  `json:"colorG"`
		B      int  `json:"colorB"`
	}
	var data struct {
		Active        *bool `json:"active"`
		ItemsIncluded bool  `json:"itemsIncluded"`
		WindowCapture bool  `json:"isWindowCapture"`
		Brightness    int   `json:"baseBrightness"`
		Boost         int   `json:"colorBoost"`
		Smoothing     int   `json:"smoothing"`
		OverlayR      *int  `json:"colorOverlayR"`
		OverlayG      *int  `json:"colorOverlayG"`
		OverlayB      *int  `json:"colorOverlayB"`
		AverageR      int   `json:"colorAvgR"`
		AverageG      int   `json:"colorAvgG"`
		AverageB      int   `json:"colorAvgB"`
		Left          part  `json:"leftCapturePart"`
		Middle        part  `json:"middleCapturePart"`
		Right         part  `json:"rightCapturePart"`
	}
	if json.Unmarshal(b, &data) != nil || data.Active == nil || data.OverlayR == nil || data.OverlayG == nil || data.OverlayB == nil {
		return SceneLighting{}, invalidFields("SceneColorOverlayInfo")
	}
	convert := func(p part) LightingPart { return LightingPart{p.Active, RGB{p.R, p.G, p.B}} }
	return SceneLighting{
		Active: *data.Active, ItemsIncluded: data.ItemsIncluded, WindowCapture: data.WindowCapture,
		Brightness: data.Brightness, Boost: data.Boost, Smoothing: data.Smoothing,
		Overlay: RGB{*data.OverlayR, *data.OverlayG, *data.OverlayB},
		Average: RGB{data.AverageR, data.AverageG, data.AverageB},
		Left:    convert(data.Left), Middle: convert(data.Middle), Right: convert(data.Right),
	}, nil
}
