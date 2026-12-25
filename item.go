package vts

import (
	"context"
	"encoding/json"
)

// Item は、画面に置かれたアイテム。
type Item struct {
	ID       string // 置いたアイテムごとに違う
	FileName string // 同じファイルのアイテムを複数置くと重なる
	Type     string // Live2D、PNG、JPG、GIF、AnimationFolder など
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
			ID       *string `json:"instanceID"`
			FileName *string `json:"fileName"`
			Type     string  `json:"type"`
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
		items = append(items, Item{*it.ID, *it.FileName, it.Type})
	}
	return items, nil
}
