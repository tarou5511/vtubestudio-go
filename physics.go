package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

const physicsType = "SetCurrentModelPhysicsRequest"

// 1回の上書きを続ける時間の範囲。公式では、外の値は、知らせずに端の値に変えられる(R32.6)。
const (
	minOverride = 500 * time.Millisecond
	maxOverride = 5 * time.Second
)

// holdOverride は、保つときの1回の上書きの時間(R32.7)。0.5秒ごとに送り直すので、少し遅れても切れない。
const holdOverride = 2 * time.Second

// Physics は、今のモデルの物理演算の設定。利用者が画面で決めた値で、OverridePhysics と
// HoldPhysics で上書きした値は入らない。
type Physics struct {
	ModelLoaded bool // 偽なら、ほかの項目はゼロ値になる
	ModelName   string
	ModelID     string

	Available    bool   // モデルに、使える物理演算があるか
	Enabled      bool   // 利用者が有効にしているか。APIからは変えられない
	Legacy       bool   // 旧方式(Legacy Physics)か
	FPS          int    // 1秒あたりの計算の回数。0なら、アプリの描画と同じ
	Strength     int    // 全体の揺れの強さ。0〜100で、50が標準。Enabled が偽の間は、設定に関係なく0になる
	Wind         int    // 全体の風。0〜100
	OverriddenBy string // 上書きしているプラグインの名前。なければ空
	Groups       []PhysicsGroup
}

// PhysicsGroup は、髪や服など、一緒に揺れる組。
type PhysicsGroup struct {
	ID       string
	Name     string  // ないこともある
	Strength float64 // 全体の強さにかける倍率。0〜2
	Wind     float64 // 全体の風にかける倍率。0〜2
}

// PhysicsOverride は、物理演算の上書き。指定しないものは、上書きしない。
// 範囲の外の値は、VTube Studio が端の値に変える。
type PhysicsOverride struct {
	Strength *int // 全体の揺れの強さ。0〜100
	Wind     *int // 全体の風。0〜100

	// 組のID(PhysicsGroup.ID)ごとの倍率。0〜2。
	GroupStrength map[string]float64
	GroupWind     map[string]float64
}

// Physics は、今のモデルの物理演算の設定を返す。モデルが読み込まれていなければ、エラーでは
// なく、ModelLoaded が false の結果を返す。
func (c *Client) Physics(ctx context.Context) (Physics, error) {
	b, err := c.request(ctx, "GetCurrentModelPhysicsRequest", nil)
	if err != nil {
		return Physics{}, err
	}
	var data struct {
		Loaded     *bool  `json:"modelLoaded"`
		Name       string `json:"modelName"`
		ID         string `json:"modelID"`
		Available  *bool  `json:"modelHasPhysics"`
		Enabled    *bool  `json:"physicsSwitchedOn"`
		Legacy     bool   `json:"usingLegacyPhysics"`
		FPS        int    `json:"physicsFPSSetting"`
		Strength   *int   `json:"baseStrength"`
		Wind       *int   `json:"baseWind"`
		Overridden bool   `json:"apiPhysicsOverrideActive"`
		By         string `json:"apiPhysicsOverridePluginName"`
		Groups     *[]struct {
			ID       *string `json:"groupID"`
			Name     string  `json:"groupName"`
			Strength float64 `json:"strengthMultiplier"`
			Wind     float64 `json:"windMultiplier"`
		} `json:"physicsGroups"`
	}
	if json.Unmarshal(b, &data) != nil || data.Loaded == nil {
		return Physics{}, invalidFields("GetCurrentModelPhysics")
	}
	if !*data.Loaded { // ほかの値に意味はない
		return Physics{}, nil
	}
	if data.Available == nil || data.Enabled == nil || data.Strength == nil || data.Wind == nil || data.Groups == nil {
		return Physics{}, invalidFields("GetCurrentModelPhysics")
	}
	p := Physics{ModelLoaded: true, ModelName: data.Name, ModelID: data.ID,
		Available: *data.Available, Enabled: *data.Enabled, Legacy: data.Legacy,
		FPS:      max(data.FPS, 0), // -1 が「アプリと同じ」
		Strength: *data.Strength, Wind: *data.Wind}
	if data.Overridden {
		p.OverriddenBy = data.By
	}
	for _, g := range *data.Groups {
		if g.ID == nil {
			return Physics{}, invalidFields("GetCurrentModelPhysics")
		}
		p.Groups = append(p.Groups, PhysicsGroup{*g.ID, g.Name, g.Strength, g.Wind})
	}
	return p, nil
}

// OverridePhysics は、今のモデルの物理演算を、d の間だけ上書きする。過ぎると、VTube Studio が
// 利用者の設定に戻す。途中でやめる方法はない。d は0.5〜5秒で、もっと続けるには HoldPhysics を使う。
//
// 利用者が物理演算を無効にしていても、エラーにはならないが、有効にはできない。Physics の
// Enabled で分かる。
//
// 上書きできるプラグインは、同時に1つだけ。ほかのプラグインが上書きしていれば ErrPhysicsInUse、
// 組が今のモデルになければ ErrPhysicsGroupNotFound を含むエラーを返す。
func (c *Client) OverridePhysics(ctx context.Context, o PhysicsOverride, d time.Duration) error {
	if d < minOverride || d > maxOverride {
		return fmt.Errorf("vts: SetCurrentModelPhysics: duration %v is out of range (%v to %v)", d, minOverride, maxOverride)
	}
	data, err := o.encode(d)
	if err != nil {
		return err
	}
	_, err = c.request(ctx, physicsType, data)
	return err
}

// HoldPhysics は、Hold.Stop を呼ぶまで、今のモデルの物理演算を上書きし続ける。
// やめると、長くて2秒で利用者の設定に戻る。ctx は最初の送信だけに使う。
//
// 送り直しに失敗すると、保つことをやめる。モデルを切り替えたときも、組がないか
// モデルがないという失敗で終わることがある。Hold.Done と Hold.Err で分かる。
//
// Hold.Set で上書きする組を減らすと、外した組は、長くて2秒で元に戻る。
func (c *Client) HoldPhysics(ctx context.Context, o PhysicsOverride) (*Hold[PhysicsOverride], error) {
	return startHolding(ctx, c, physicsType, o, func(o PhysicsOverride) (json.RawMessage, error) { return o.encode(holdOverride) })
}

// encode は、送る内容をJSONに変える。上書きするものがないか、NaNか無限大があれば失敗する(R32.6)。
func (o PhysicsOverride) encode(d time.Duration) (json.RawMessage, error) {
	type override struct {
		ID      string  `json:"id"`
		Value   float64 `json:"value"`
		Base    bool    `json:"setBaseValue"`
		Seconds float64 `json:"overrideSeconds"`
	}
	list := func(base *int, groups map[string]float64) []override {
		list := []override{}
		if base != nil {
			list = append(list, override{"", float64(*base), true, d.Seconds()})
		}
		for _, id := range slices.Sorted(maps.Keys(groups)) {
			list = append(list, override{id, groups[id], false, d.Seconds()})
		}
		return list
	}
	data := struct {
		Strength []override `json:"strengthOverrides"`
		Wind     []override `json:"windOverrides"`
	}{list(o.Strength, o.GroupStrength), list(o.Wind, o.GroupWind)}
	if len(data.Strength)+len(data.Wind) == 0 {
		return nil, errors.New("vts: SetCurrentModelPhysics: nothing to override")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("vts: SetCurrentModelPhysics: %w", err)
	}
	return b, nil
}
