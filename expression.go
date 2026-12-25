package vts

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"
)

// ExpressionList は、今のモデルの表情の一覧。
type ExpressionList struct {
	ModelLoaded bool // 偽なら、モデルが読み込まれていない
	ModelName   string
	ModelID     string
	Expressions []Expression // VTube Studio が返した順
}

// Expression は、モデルの表情。
type Expression struct {
	Name   string // File から .exp3.json を除いたもの
	File   string
	Active bool // 今、有効か

	// 次の3つは、ホットキーで有効にしたときの設定。
	OffOnRelease bool          // キーを離すと無効になるか
	AutoOff      bool          // 時間がたつと無効になるか
	Remaining    time.Duration // AutoOff のとき、無効になるまでの時間

	// 次の2つは、Client.ExpressionDetails と Client.Expression でだけ入る。
	Hotkeys    []ExpressionHotkey    // この表情を使うホットキー
	Parameters []ExpressionParameter // この表情が変えるLive2Dパラメータ
}

// ExpressionHotkey は、表情を使うホットキー。
type ExpressionHotkey struct {
	ID   string
	Name string
}

// ExpressionParameter は、表情が変えるLive2Dパラメータと、その値。
type ExpressionParameter struct {
	Name  string
	Value float64
}

// ExpressionChange は、表情の切り替え方。
type ExpressionChange struct {
	File   string // EyesCry.exp3.json のような、Expression の File
	Active bool   // 有効にするなら真、無効にするなら偽
	// Fade は、かける時間で、2秒まで。nil なら指定せず、0.25秒と同じになる。
	// 無効にするときは使われず、有効にしたときと同じ時間がかかる。
	Fade *time.Duration
}

// Expressions は、今のモデルの表情をすべて返す。Hotkeys と Parameters は入らない。
//
// モデルが読み込まれていなければ、エラーではなく、ModelLoaded が false で空の一覧を返す。
func (c *Client) Expressions(ctx context.Context) (ExpressionList, error) {
	return c.expressions(ctx, false, "")
}

// ExpressionDetails は、Hotkeys と Parameters も入れて、今のモデルの表情をすべて返す。
// ほかは Expressions と同じ。
func (c *Client) ExpressionDetails(ctx context.Context) (ExpressionList, error) {
	return c.expressions(ctx, true, "")
}

// Expression は、file の表情を、Hotkeys と Parameters も入れて返す。なければ
// ErrExpressionNotFound、モデルが読み込まれていなければ ErrNoModelLoaded を含むエラーを返す。
func (c *Client) Expression(ctx context.Context, file string) (Expression, error) {
	if file == "" { // 送ると、すべての表情の意味になる(R21.3)
		return Expression{}, errors.New("vts: ExpressionState: empty expression file name")
	}
	list, err := c.expressions(ctx, true, file)
	switch {
	case err != nil:
		return Expression{}, err
	case !list.ModelLoaded:
		return Expression{}, ErrNoModelLoaded
	case len(list.Expressions) == 0:
		return Expression{}, invalidFields("ExpressionState")
	}
	return list.Expressions[0], nil
}

func (c *Client) expressions(ctx context.Context, details bool, file string) (ExpressionList, error) {
	b, err := c.request(ctx, "ExpressionStateRequest", struct {
		Details bool   `json:"details"`
		File    string `json:"expressionFile,omitempty"`
	}{details, file})
	if err != nil {
		return ExpressionList{}, err
	}
	var data struct {
		ModelLoaded *bool  `json:"modelLoaded"`
		ModelName   string `json:"modelName"`
		ModelID     string `json:"modelID"`
		Expressions *[]struct {
			Name         string  `json:"name"`
			File         *string `json:"file"`
			Active       *bool   `json:"active"`
			OffOnRelease bool    `json:"deactivateWhenKeyIsLetGo"`
			AutoOff      bool    `json:"autoDeactivateAfterSeconds"`
			Remaining    float64 `json:"secondsRemaining"`
			Hotkeys      []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"usedInHotkeys"`
			Parameters []struct {
				Name  string  `json:"name"`
				Value float64 `json:"value"`
			} `json:"parameters"`
		} `json:"expressions"`
	}
	if json.Unmarshal(b, &data) != nil || data.ModelLoaded == nil || data.Expressions == nil {
		return ExpressionList{}, invalidFields("ExpressionState")
	}
	list := ExpressionList{ModelLoaded: *data.ModelLoaded, ModelName: data.ModelName, ModelID: data.ModelID}
	for _, d := range *data.Expressions {
		if d.File == nil || d.Active == nil {
			return ExpressionList{}, invalidFields("ExpressionState")
		}
		e := Expression{Name: d.Name, File: *d.File, Active: *d.Active,
			OffOnRelease: d.OffOnRelease, AutoOff: d.AutoOff, Remaining: seconds(d.Remaining)}
		for _, h := range d.Hotkeys {
			e.Hotkeys = append(e.Hotkeys, ExpressionHotkey(h))
		}
		for _, p := range d.Parameters {
			e.Parameters = append(e.Parameters, ExpressionParameter(p))
		}
		list.Expressions = append(list.Expressions, e)
	}
	return list, nil
}

// seconds は、届いた秒数を時間に変える。
func seconds(s float64) time.Duration {
	return time.Duration(math.Round(s * float64(time.Second)))
}

// SetExpression は、今のモデルの表情を有効か無効にする。なければ ErrExpressionNotFound、
// モデルが読み込まれていなければ ErrNoModelLoaded を含むエラーを返す。
//
// ホットキーのない表情を有効にすると、利用者が画面で戻せなくなることがある。
// ホットキーがあるなら、Client.TriggerHotkey を使うとよい。
func (c *Client) SetExpression(ctx context.Context, e ExpressionChange) error {
	data := struct {
		File   string   `json:"expressionFile"`
		Fade   *float64 `json:"fadeTime,omitempty"`
		Active bool     `json:"active"`
	}{File: e.File, Active: e.Active}
	if e.Fade != nil {
		data.Fade = new(e.Fade.Seconds())
	}
	_, err := c.request(ctx, "ExpressionActivationRequest", data)
	return err
}
