package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// 追加の許可の名前。
const (
	PermissionLoadImages = "LoadCustomImagesAsItems" // LoadItemImage に必要
	PermissionControlNDI = "ControlNDISettings"      // NDI(映像をネットワークで送る仕組み)の設定の変更に必要。1.35.10 の一覧にはない
)

// Permission は、VTube Studio にある追加の許可。
type Permission struct {
	Name    string
	Granted bool // このプラグインに許可されているか
}

// RequestPermission は、追加の許可を求める。VTube Studio に画面が出て、利用者が答えるまで
// 戻らない。すでに許可されていれば、画面を出さずに成功する。
//
// 利用者が断ると ErrPermissionDenied、許可の設定の画面が開いていれば ErrUnavailable を含む
// エラーを返す。ctx を中断するとすぐに戻るが、画面は
// 残るので、その後に利用者が許可することがある。
//
// ライブラリが自分で許可を求めることはない。許可が必要な要求の前に、これを呼ぶ。
func (c *Client) RequestPermission(ctx context.Context, name string) error {
	if name == "" { // 公式では、一覧だけを求める指定になる(R30.4)
		return errors.New("vts: Permission: the name is empty")
	}
	data, err := c.permission(ctx, name)
	if err != nil {
		return err
	}
	if data.Granted == nil {
		return invalidFields("Permission")
	}
	if !*data.Granted {
		return fmt.Errorf("vts: Permission: %w", ErrPermissionDenied)
	}
	return nil
}

// Permissions は、VTube Studio にあるすべての追加の許可と、このプラグインに許可されているかを
// 返す。画面は出ない。
func (c *Client) Permissions(ctx context.Context) ([]Permission, error) {
	data, err := c.permission(ctx, "")
	if err != nil {
		return nil, err
	}
	if data.List == nil {
		return nil, invalidFields("Permission")
	}
	var list []Permission
	for _, p := range *data.List {
		if p.Name == nil {
			return nil, invalidFields("Permission")
		}
		list = append(list, Permission{*p.Name, p.Granted})
	}
	return list, nil
}

type permissionResponse struct {
	Granted *bool `json:"grantSuccess"`
	List    *[]struct {
		Name    *string `json:"name"`
		Granted bool    `json:"granted"`
	} `json:"permissions"`
}

func (c *Client) permission(ctx context.Context, name string) (data permissionResponse, err error) {
	b, err := c.request(ctx, "PermissionRequest", struct {
		Name string `json:"requestedPermission"`
	}{name})
	if err != nil {
		return data, err
	}
	if json.Unmarshal(b, &data) != nil {
		return data, invalidFields("Permission")
	}
	return data, nil
}
