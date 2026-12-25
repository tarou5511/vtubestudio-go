package vts

import (
	"context"
	"encoding/json"
	"fmt"
)

// Injection は、1回に送るパラメータの値。
type Injection struct {
	Values []ParameterValue
	// Add が真なら、置き換えずに、今の値に足す。Weight は使われない。
	// 顔の追跡などの値がないカスタムパラメータでは、Default ではなく0に足される。
	Add bool
	// FaceFound は、顔が見つかっているとみなすか。nil なら指定しない。
	FaceFound *bool
}

// ParameterValue は、送るパラメータの値。
type ParameterValue struct {
	Name  string  // FaceAngleX や、作ったカスタムパラメータの名前
	Value float64 // -1000000〜1000000
	// Weight は、顔の追跡の値と混ぜる割合で、0〜1。nil なら指定せず、1と同じになる。
	Weight *float64
}

// CustomParameter は、作るカスタムパラメータ。
type CustomParameter struct {
	Name        string // 英数字で4〜32文字
	Explanation string // 利用者に見せる説明。256文字未満。なくてもよい
	// Min と Max は、モデルに割り当てるときの初めの範囲。送れる値の制限ではない。
	Min, Max float64
	Default  float64 // 値を送っていないときの値
}

// ParameterList は、パラメータの一覧。どちらも VTube Studio が返した順。
type ParameterList struct {
	Default []Parameter // 最初からあるもの
	Custom  []Parameter // プラグインが作ったもの
}

// Parameter は、VTube Studio のパラメータ。
type Parameter struct {
	Name     string
	AddedBy  string // 作ったプラグインの名前。最初からあるものは VTube Studio
	Value    float64
	Min, Max float64
	Default  float64
}

const injectType = "InjectParameterDataRequest"

// encode は、送る data を作る。JSONで表せない値(NaNと無限大)があれば失敗する(R12.5)。
func (in Injection) encode() (json.RawMessage, error) {
	type value struct {
		Name   string   `json:"id"`
		Value  float64  `json:"value"`
		Weight *float64 `json:"weight,omitempty"`
	}
	data := struct {
		FaceFound *bool   `json:"faceFound,omitempty"`
		Mode      string  `json:"mode"`
		Values    []value `json:"parameterValues"`
	}{in.FaceFound, "set", []value{}}
	if in.Add {
		data.Mode = "add"
	}
	for _, v := range in.Values {
		data.Values = append(data.Values, value(v))
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("vts: InjectParameterData: %w", err)
	}
	return b, nil
}

// InjectParameters は、パラメータの値を1回だけ送る。約1秒たつと、元の値に戻る。
// 値を保つには HoldParameters を使う。
//
// 送れるのは、最初からあるパラメータと、作ったカスタムパラメータだけ。モデルの
// Live2Dパラメータには直接送れない。1つでも誤りがあると、どの値も反映されない。
func (c *Client) InjectParameters(ctx context.Context, in Injection) error {
	data, err := in.encode()
	if err != nil {
		return err
	}
	_, err = c.request(ctx, injectType, data)
	return err
}

// CreateParameter は、カスタムパラメータを作る。モデルのLive2Dパラメータへの
// 割り当ては、VTube Studio の画面で行う。
//
// 同じプラグイン名で作ってあれば、範囲と初期値を上書きする。Client.Close でも、
// VTube Studio を終えても残る。プラグインの許可を取り消すと消える。
func (c *Client) CreateParameter(ctx context.Context, p CustomParameter) error {
	_, err := c.request(ctx, "ParameterCreationRequest", struct {
		Name        string  `json:"parameterName"`
		Explanation string  `json:"explanation,omitempty"`
		Min         float64 `json:"min"`
		Max         float64 `json:"max"`
		Default     float64 `json:"defaultValue"`
	}(p))
	return err
}

// DeleteParameter は、このプラグインが作ったカスタムパラメータを消す。
func (c *Client) DeleteParameter(ctx context.Context, name string) error {
	_, err := c.request(ctx, "ParameterDeletionRequest", struct {
		Name string `json:"parameterName"`
	}{name})
	return err
}

type parameterData struct {
	Name    *string  `json:"name"`
	AddedBy string   `json:"addedBy"`
	Value   *float64 `json:"value"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Default float64  `json:"defaultValue"`
}

// value は、名前か今の値がなければ偽を返す。
func (p parameterData) value() (Parameter, bool) {
	if p.Name == nil || p.Value == nil {
		return Parameter{}, false
	}
	return Parameter{*p.Name, p.AddedBy, *p.Value, p.Min, p.Max, p.Default}, true
}

// Parameters は、使えるパラメータと、その今の値をすべて返す。
// 100個を超えるので、毎フレーム呼ぶような使い方には向かない。
func (c *Client) Parameters(ctx context.Context) (ParameterList, error) {
	b, err := c.request(ctx, "InputParameterListRequest", nil)
	if err != nil {
		return ParameterList{}, err
	}
	var data struct {
		Default *[]parameterData `json:"defaultParameters"`
		Custom  *[]parameterData `json:"customParameters"`
	}
	if json.Unmarshal(b, &data) != nil || data.Default == nil || data.Custom == nil {
		return ParameterList{}, invalidFields("InputParameterList")
	}
	var list ParameterList
	for _, l := range []struct {
		from []parameterData
		to   *[]Parameter
	}{{*data.Default, &list.Default}, {*data.Custom, &list.Custom}} {
		for _, p := range l.from {
			v, ok := p.value()
			if !ok {
				return ParameterList{}, invalidFields("InputParameterList")
			}
			*l.to = append(*l.to, v)
		}
	}
	return list, nil
}
