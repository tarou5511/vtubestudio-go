package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
)

// ArtMeshList は、今のモデルのArtMesh(モデルを作る部品の絵)の一覧。
type ArtMeshList struct {
	ModelLoaded bool     // 偽なら、モデルが読み込まれていない
	Names       []string // VTube Studio が返した順
	Tags        []string // Live2D Cubism Editor で付けたタグ。重なりはない
	Groups      []ArtMeshGroup
}

// ArtMeshGroup は、VTube Studio の画面で利用者が作った、ArtMeshの組。
type ArtMeshGroup struct {
	ID        string
	Name      string // ほかと重なることがある
	ArtMeshes []string
}

// Tint は、ArtMeshに付ける色。
type Tint struct {
	// Color は、元の絵に掛け合わせる色。白(255, 255, 255, 255)で元に戻る。元より明るくは
	// ならない。ゼロ値は白ではなく、透明な黒になる。
	Color color.NRGBA
	// MixWithLighting は、画面の光の色と混ぜる割合で、0〜1。1なら Color だけ、0なら光の色
	// だけになる。nil なら指定せず、1と同じになる。
	MixWithLighting *float64
}

// ArtMeshMatch は、対象のArtMesh。どれか1つに合えば選ばれる。大文字と小文字は区別しない。
type ArtMeshMatch struct {
	All             bool     // すべて
	Numbers         []int    // モデルの中の順番。0から数える
	Names           []string // 名前の全部が一致
	NamesContaining []string // 名前の一部に含む
	Tags            []string // タグの全部が一致
	TagsContaining  []string // タグの一部に含む
	GroupIDs        []string // ArtMeshGroup の ID
}

// ArtMeshes は、今のモデルのArtMeshをすべて返す。
//
// モデルが読み込まれていなければ、エラーではなく、ModelLoaded が false で空の一覧を返す。
func (c *Client) ArtMeshes(ctx context.Context) (ArtMeshList, error) {
	b, err := c.request(ctx, "ArtMeshListRequest", nil)
	if err != nil {
		return ArtMeshList{}, err
	}
	var data struct {
		ModelLoaded *bool     `json:"modelLoaded"`
		Names       *[]string `json:"artMeshNames"`
		Tags        []string  `json:"artMeshTags"`
		Groups      []struct {
			ID        string   `json:"groupID"`
			Name      string   `json:"groupName"`
			ArtMeshes []string `json:"artMeshNames"`
		} `json:"artMeshGroups"`
	}
	if json.Unmarshal(b, &data) != nil || data.ModelLoaded == nil || data.Names == nil {
		return ArtMeshList{}, invalidFields("ArtMeshList")
	}
	list := ArtMeshList{ModelLoaded: *data.ModelLoaded, Names: *data.Names, Tags: data.Tags}
	for _, g := range data.Groups {
		list.Groups = append(list.Groups, ArtMeshGroup(g))
	}
	return list, nil
}

// TintArtMeshes は、match に合うArtMeshに色を付け、その数を返す。0個でも失敗にしない。
//
//	// 名前に hair を含むArtMeshを赤くする
//	n, err := c.TintArtMeshes(ctx, vts.Tint{Color: color.NRGBA{255, 0, 0, 255}},
//		vts.ArtMeshMatch{NamesContaining: []string{"hair"}})
//
// match に何も指定しなければ、送らずに失敗する。すべてを選ぶには All を使う。モデルが
// 読み込まれていなければ ErrNoModelLoaded を含むエラーを返す。
//
// 接続が切れると、VTube Studio がすべて元の色に戻す。Options.Reconnect が真でも、
// 付け直さない。続けるには、Client.StateChanges でつながったことを知り、もう一度呼ぶ。
func (c *Client) TintArtMeshes(ctx context.Context, tint Tint, match ArtMeshMatch) (int, error) {
	if !match.All && len(match.Numbers)+len(match.Names)+len(match.NamesContaining)+
		len(match.Tags)+len(match.TagsContaining)+len(match.GroupIDs) == 0 {
		return 0, errors.New("vts: ColorTint: no ArtMesh is specified")
	}
	type colorTint struct {
		R   uint8    `json:"colorR"`
		G   uint8    `json:"colorG"`
		B   uint8    `json:"colorB"`
		A   uint8    `json:"colorA"`
		Mix *float64 `json:"mixWithSceneLightingColor,omitempty"`
	}
	type matcher struct {
		All             bool     `json:"tintAll,omitempty"`
		Numbers         []int    `json:"artMeshNumber,omitempty"`
		Names           []string `json:"nameExact,omitempty"`
		NamesContaining []string `json:"nameContains,omitempty"`
		Tags            []string `json:"tagExact,omitempty"`
		TagsContaining  []string `json:"tagContains,omitempty"`
		GroupIDs        []string `json:"artMeshGroupIDExact,omitempty"`
	}
	b, err := c.request(ctx, "ColorTintRequest", struct {
		Tint  colorTint `json:"colorTint"`
		Match matcher   `json:"artMeshMatcher"`
	}{colorTint{tint.Color.R, tint.Color.G, tint.Color.B, tint.Color.A, tint.MixWithLighting}, matcher(match)})
	if err != nil {
		return 0, err
	}
	var data struct {
		Matched *int `json:"matchedArtMeshes"`
	}
	if json.Unmarshal(b, &data) != nil || data.Matched == nil {
		return 0, invalidFields("ColorTint")
	}
	return *data.Matched, nil
}

// ArtMeshSelection は、利用者にArtMeshを選んでもらう画面の指定。
type ArtMeshSelection struct {
	Count    int      // 選んでもらう数。0なら、1個以上の好きな数
	Selected []string // 初めから選んでおくArtMeshの名前
	Text     string   // 一覧の上に出す文で、4〜1024文字。空か、長さが外れると、VTube Studio の文になる
	Help     string   // 「?」のボタンで出る説明。長さは Text と同じ
}

// ArtMeshChoice は、利用者が選んだ結果。
type ArtMeshChoice struct {
	Selected []string // 選ばれたArtMeshの名前
	Rest     []string // 選ばれなかったArtMeshの名前
}

// SelectArtMeshes は、VTube Studio に画面を出し、今のモデルのArtMeshを利用者に選んでもらう。
// 利用者が決めるまで戻らない。待っている間も、同じ Client でほかの要求を送れるが、
// アイテムを消すなど、画面が開いていると ErrUnavailable になるものがある。
//
// 利用者が取り消すと ErrSelectionCanceled、モデルが読み込まれていなければ ErrNoModelLoaded、
// 別の画面が開いていれば ErrUnavailable、Selected の名前がモデルになければ ErrArtMeshNotFound
// を含むエラーを返す。ctx を中断するとすぐに戻るが、画面は残る。
func (c *Client) SelectArtMeshes(ctx context.Context, sel ArtMeshSelection) (ArtMeshChoice, error) {
	if sel.Count < 0 {
		return ArtMeshChoice{}, errors.New("vts: ArtMeshSelection: negative Count")
	}
	b, err := c.request(ctx, "ArtMeshSelectionRequest", struct {
		Count    int      `json:"requestedArtMeshCount"`
		Selected []string `json:"activeArtMeshes,omitempty"`
		Text     string   `json:"textOverride,omitempty"`
		Help     string   `json:"helpOverride,omitempty"`
	}(sel))
	if err != nil {
		return ArtMeshChoice{}, err
	}
	var data struct {
		Success  *bool     `json:"success"`
		Selected *[]string `json:"activeArtMeshes"`
		Rest     []string  `json:"inactiveArtMeshes"`
	}
	if json.Unmarshal(b, &data) != nil || data.Success == nil {
		return ArtMeshChoice{}, invalidFields("ArtMeshSelection")
	}
	if !*data.Success {
		return ArtMeshChoice{}, fmt.Errorf("vts: ArtMeshSelection: %w", ErrSelectionCanceled)
	}
	if data.Selected == nil {
		return ArtMeshChoice{}, invalidFields("ArtMeshSelection")
	}
	return ArtMeshChoice{*data.Selected, data.Rest}, nil
}
