package vts

import (
	"context"
	"encoding/json"
	"fmt"
)

// APIState は、VTube Studio のAPIの状態。
type APIState struct {
	Active        bool   // APIが有効か
	Version       string // VTube Studio の版
	Authenticated bool   // この接続が認証済みか
}

// APIState は、APIの状態を確認する。認証の前でも使える。
//
// ctx に期限がなければ、応答か切断まで待つ。
func (c *Client) APIState(ctx context.Context) (APIState, error) {
	b, err := c.request(ctx, "APIStateRequest", nil)
	if err != nil {
		return APIState{}, err
	}
	var data struct {
		Active        *bool   `json:"active"`
		Version       *string `json:"vTubeStudioVersion"`
		Authenticated *bool   `json:"currentSessionAuthenticated"`
	}
	if json.Unmarshal(b, &data) != nil || data.Active == nil || data.Version == nil || data.Authenticated == nil {
		return APIState{}, fmt.Errorf("vts: APIState: %w: missing or invalid fields", ErrUnexpectedResponse)
	}
	return APIState{*data.Active, *data.Version, *data.Authenticated}, nil
}
