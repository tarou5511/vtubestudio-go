package vts

import (
	"context"
	"encoding/json"
	"errors"
)

// NDIConfig は、NDI(映像をネットワークで送る仕組み)の設定。
type NDIConfig struct {
	Active           bool // NDIで映像を送るか
	NDI5             bool // NDI 4の代わりに、NDI 5を使うか
	CustomResolution bool // 真なら Width と Height、偽なら VTube Studio の画面と同じ解像度で送る

	// 解像度は、どちらも256〜8192で、幅は16、高さは8の倍数。SetNDI でどちらも0なら、変えない。
	// そのときは、SetNDI の結果でも0になる。今の値は Client.NDI で分かる。
	Width, Height int
}

// NDI は、NDIの設定を返す。設定は変えない。
//
// 公式の説明では、新しい VTube Studio で、許可(PermissionControlNDI)が必要になる。許可がなければ
// ErrPermissionRequired を含むエラーを返すので、先に RequestPermission を呼ぶ。SetNDI も同じ。
func (c *Client) NDI(ctx context.Context) (NDIConfig, error) {
	return c.ndi(ctx, struct {
		Set bool `json:"setNewConfig"`
	}{false})
}

// SetNDI は、NDIの設定を変え、変わった後の設定を返す。Active、NDI5、CustomResolution は、必ず
// 送られる。一部だけを変えるには、NDI で調べた設定を直して渡す。
//
//	config, err := c.NDI(ctx)
//	...
//	config.Active = true
//	config, err = c.SetNDI(ctx, config)
//
// 続けて変えるには3秒空ける。短いと ErrNDICooldown を含むエラーを返す。
func (c *Client) SetNDI(ctx context.Context, n NDIConfig) (NDIConfig, error) {
	if n.Width < 0 || n.Height < 0 || (n.Width == 0) != (n.Height == 0) {
		return NDIConfig{}, errors.New("vts: NDIConfig: width and height must be both positive or both zero")
	}
	unchanged := n.Width == 0
	if unchanged {
		n.Width, n.Height = -1, -1 // 公式の「変えない」
	}
	after, err := c.ndi(ctx, struct {
		Set              bool `json:"setNewConfig"`
		Active           bool `json:"ndiActive"`
		NDI5             bool `json:"useNDI5"`
		CustomResolution bool `json:"useCustomResolution"`
		Width            int  `json:"customWidthNDI"`
		Height           int  `json:"customHeightNDI"`
	}{true, n.Active, n.NDI5, n.CustomResolution, n.Width, n.Height})
	if unchanged { // 実機は -1 を返す。0なら、そのまま次の変更に渡せる(R34.2)
		after.Width, after.Height = 0, 0
	}
	return after, err
}

func (c *Client) ndi(ctx context.Context, request any) (NDIConfig, error) {
	b, err := c.request(ctx, "NDIConfigRequest", request)
	if err != nil {
		return NDIConfig{}, err
	}
	var data struct {
		Active           *bool `json:"ndiActive"`
		NDI5             *bool `json:"useNDI5"`
		CustomResolution *bool `json:"useCustomResolution"`
		Width            *int  `json:"customWidthNDI"`
		Height           *int  `json:"customHeightNDI"`
	}
	if json.Unmarshal(b, &data) != nil || data.Active == nil || data.NDI5 == nil || data.CustomResolution == nil ||
		data.Width == nil || data.Height == nil {
		return NDIConfig{}, invalidFields("NDIConfig")
	}
	return NDIConfig{*data.Active, *data.NDI5, *data.CustomResolution, *data.Width, *data.Height}, nil
}
