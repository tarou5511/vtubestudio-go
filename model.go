package vts

import (
	"context"
	"encoding/json"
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
