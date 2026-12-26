package vts

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// PostProcessingState は、画面効果(VTube Studio の画面では Visual Effects)の、今の様子。
type PostProcessingState struct {
	Active        bool   // 画面効果が有効か
	Preset        string // 使っているプリセットの名前。なければ空
	ActiveEffects int    // 働いている効果の数
}

// PostProcessingStatus は、画面効果の様子と、今できること。
type PostProcessingStatus struct {
	PostProcessingState
	Supported         bool // このPCで使えるか。WindowsとmacOSでは真
	CanChange         bool // 今変えられるか。画面効果の設定の画面が開いていると偽
	RestrictedAllowed bool // 制限付きの効果を、利用者が VTube Studio の設定で許しているか
}

// Effect は、画面効果の1つ。
type Effect struct {
	ID          string // Bloom など。Effects に渡せる
	Explanation string // VTube Studio の説明。言葉は、VTube Studio の表示の言語になる
	Active      bool   // 働いているか
	Restricted  bool   // 制限付きか。モデルを意図しない形にゆがめることがある
	Settings    []EffectSetting
}

// EffectSetting は、画面効果の設定の1つ。
type EffectSetting struct {
	ID          string // Bloom_Strength など。EffectChange.Values に使う
	Explanation string // VTube Studio の説明。言葉は、VTube Studio の表示の言語になる
	Type        string // Float、Int、Bool、String、Color、SceneItem。ほかの種類なら、届いた文字のまま
	Activates   bool   // 効果を働かせる設定か。どれかが0より大きいと、効果が働く

	// 値は、そのまま EffectChange.Values に使える文字。Color は 77CCAAFF の形、SceneItem は
	// アイテムのファイル名。知らない種類では、どちらも空。Float は精度が低く、0.8を送っても
	// 0.800000011920929 と返ることがあるので、比べるなら数に直して差を見る。
	Value   string
	Default string

	Min, Max float64 // Float と Int の範囲。ほかでは0
	HasAlpha bool    // Color で、不透明度を変えられるか。ほかでは偽
}

// PresetOptions は、プリセットの読み込み方。
type PresetOptions struct {
	Fade    time.Duration // 変わるのにかける時間で、2秒まで。0なら、すぐに変わる
	KeepOff bool          // 真なら、画面効果を無効にする。値は変わるが、有効にするまで画面には出ない
}

// EffectChange は、画面効果の設定の変え方。
type EffectChange struct {
	// Values は、設定のID(EffectSetting.ID)ごとの値。範囲の外の数は、VTube Studio が端の値に変える。
	Values map[string]string
	// ResetOthers が真なら、Values にない設定を、すべて初期値に戻す。ほかの効果は止まる。
	ResetOthers bool

	Fade    time.Duration // 変わるのにかける時間で、2秒まで。0なら、すぐに変わる
	KeepOff bool          // 真なら、画面効果を無効にする。値は変わるが、有効にするまで画面には出ない

	// UseRestricted は、制限付きの効果を使うときに真にする。利用者が VTube Studio の設定で
	// 許していなければ、真でも ErrEffectRestricted になる。
	UseRestricted bool
}

// PostProcessing は、画面効果の様子を返す。効果とプリセットの一覧は求めないので、軽い。
func (c *Client) PostProcessing(ctx context.Context) (PostProcessingStatus, error) {
	b, err := c.listEffects(ctx, false, false, nil)
	if err != nil {
		return PostProcessingStatus{}, err
	}
	var data struct {
		Supported         bool  `json:"postProcessingSupported"`
		CanChange         *bool `json:"canSendPostProcessingUpdateRequestRightNow"`
		RestrictedAllowed bool  `json:"restrictedEffectsAllowed"`
	}
	state, ok := decodeState(b)
	if !ok || json.Unmarshal(b, &data) != nil || data.CanChange == nil {
		return PostProcessingStatus{}, invalidFields("PostProcessingList")
	}
	return PostProcessingStatus{state, data.Supported, *data.CanChange, data.RestrictedAllowed}, nil
}

// PostProcessingPresets は、利用者が作った画面効果のプリセットの名前を返す。
// VTube Studio がファイルを読むので、何度も続けて呼ばない。
func (c *Client) PostProcessingPresets(ctx context.Context) ([]string, error) {
	b, err := c.listEffects(ctx, true, false, nil)
	if err != nil {
		return nil, err
	}
	var data struct {
		Presets *[]string `json:"postProcessingPresets"`
	}
	if json.Unmarshal(b, &data) != nil || data.Presets == nil {
		return nil, invalidFields("PostProcessingList")
	}
	return *data.Presets, nil
}

// Effects は、画面効果と、その設定の今の値を返す。effectIDs があれば、その効果だけを返す。
// IDは、大文字と小文字、_ と - の違いを区別しない。
//
// すべての効果では、設定が250個を超える。必要な効果が決まっていれば、IDを渡す。
func (c *Client) Effects(ctx context.Context, effectIDs ...string) ([]Effect, error) {
	b, err := c.listEffects(ctx, false, true, effectIDs)
	if err != nil {
		return nil, err
	}
	var data struct {
		Effects *[]struct {
			ID          *string         `json:"enumID"`
			Explanation string          `json:"explanation"`
			Active      *bool           `json:"effectIsActive"`
			Restricted  bool            `json:"effectIsRestricted"`
			Settings    *[]effectConfig `json:"configEntries"`
		} `json:"postProcessingEffects"`
	}
	if json.Unmarshal(b, &data) != nil || data.Effects == nil {
		return nil, invalidFields("PostProcessingList")
	}
	var effects []Effect
	for _, e := range *data.Effects {
		if e.ID == nil || e.Active == nil || e.Settings == nil {
			return nil, invalidFields("PostProcessingList")
		}
		effect := Effect{ID: *e.ID, Explanation: e.Explanation, Active: *e.Active, Restricted: e.Restricted}
		for _, s := range *e.Settings {
			setting, ok := s.value()
			if !ok {
				return nil, invalidFields("PostProcessingList")
			}
			effect.Settings = append(effect.Settings, setting)
		}
		effects = append(effects, effect)
	}
	return effects, nil
}

func (c *Client) listEffects(ctx context.Context, presets, effects bool, ids []string) (json.RawMessage, error) {
	return c.request(ctx, "PostProcessingListRequest", struct {
		Presets bool     `json:"fillPostProcessingPresetsArray"`
		Effects bool     `json:"fillPostProcessingEffectsArray"`
		IDs     []string `json:"effectIDFilter,omitempty"`
	}{presets, effects, ids})
}

// effectConfig は、届いた設定。種類に合う項目だけに意味がある。
type effectConfig struct {
	ID          *string `json:"enumID"`
	Explanation string  `json:"explanation"`
	Type        *string `json:"type"`
	Activates   bool    `json:"activationConfig"`

	Float            *float64 `json:"floatValue"`
	FloatDefault     *float64 `json:"floatDefault"`
	FloatMin         float64  `json:"floatMin"`
	FloatMax         float64  `json:"floatMax"`
	Int              *int     `json:"intValue"`
	IntDefault       *int     `json:"intDefault"`
	IntMin           int      `json:"intMin"`
	IntMax           int      `json:"intMax"`
	Bool             *bool    `json:"boolValue"`
	BoolDefault      *bool    `json:"boolDefault"`
	String           *string  `json:"stringValue"`
	StringDefault    *string  `json:"stringDefault"`
	Color            *string  `json:"colorValue"`
	ColorDefault     *string  `json:"colorDefault"`
	HasAlpha         bool     `json:"colorHasAlpha"`
	SceneItem        *string  `json:"sceneItemValue"`
	SceneItemDefault *string  `json:"sceneItemDefault"`
}

// value は、必要な項目がなければ偽を返す。
func (e effectConfig) value() (s EffectSetting, ok bool) {
	if e.ID == nil || e.Type == nil {
		return s, false
	}
	s = EffectSetting{ID: *e.ID, Explanation: e.Explanation, Type: *e.Type, Activates: e.Activates}
	switch strings.ToLower(s.Type) { // 公式の例には、小文字の color もある
	case "float":
		s.Type, s.Min, s.Max = "Float", e.FloatMin, e.FloatMax
		ok = setText(&s, e.Float, e.FloatDefault, func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) })
	case "int":
		s.Type, s.Min, s.Max = "Int", float64(e.IntMin), float64(e.IntMax)
		ok = setText(&s, e.Int, e.IntDefault, strconv.Itoa)
	case "bool":
		s.Type = "Bool"
		ok = setText(&s, e.Bool, e.BoolDefault, strconv.FormatBool)
	case "string":
		s.Type = "String"
		ok = setText(&s, e.String, e.StringDefault, strings.Clone)
	case "color":
		s.Type, s.HasAlpha = "Color", e.HasAlpha
		ok = setText(&s, e.Color, e.ColorDefault, strings.Clone)
	case "sceneitem":
		s.Type = "SceneItem"
		ok = setText(&s, e.SceneItem, e.SceneItemDefault, strings.Clone)
	default:
		ok = true
	}
	return s, ok
}

func setText[T any](s *EffectSetting, value, initial *T, text func(T) string) bool {
	if value == nil || initial == nil {
		return false
	}
	s.Value, s.Default = text(*value), text(*initial)
	return true
}

// SetPostProcessing は、画面効果の全体を有効か無効にする。プリセットと設定の値は変えない。
//
// 画面効果の設定の画面が開いていると、ErrUnavailable を含むエラーを返す。
// LoadPostProcessingPreset と ChangeEffects も同じ。
func (c *Client) SetPostProcessing(ctx context.Context, on bool) (PostProcessingState, error) {
	return c.updateEffects(ctx, effectUpdate{On: on})
}

// LoadPostProcessingPreset は、プリセットを読み込み、画面効果を有効にする。name は
// PostProcessingPresets の名前で、なければ ErrPresetNotFound を含むエラーを返す。
//
// 変えた画面効果を、ライブラリは元に戻さない。戻すには、変える前に PostProcessing と Effects で
// 調べておく。
func (c *Client) LoadPostProcessingPreset(ctx context.Context, name string, o PresetOptions) (PostProcessingState, error) {
	if name == "" {
		return PostProcessingState{}, errors.New("vts: PostProcessingUpdate: the preset name is empty")
	}
	return c.updateEffects(ctx, effectUpdate{On: !o.KeepOff, SetPreset: true, Preset: name, Fade: o.Fade.Seconds()})
}

// ChangeEffects は、画面効果の設定を変え、画面効果を有効にする。Values と ResetOthers の
// どちらかが必要。
//
//	c.ChangeEffects(ctx, vts.EffectChange{Values: map[string]string{"Bloom_Strength": "0.8"}})
//
// 効果を止めるには、EffectSetting.Activates が真の設定を、すべて 0 にする。
//
// 毎フレーム呼ぶような使い方には向かない。なめらかに変えるには、Fade を使う。変えた画面効果を、
// ライブラリは元に戻さない。戻すには、変える前に PostProcessing と Effects で調べておく。
func (c *Client) ChangeEffects(ctx context.Context, e EffectChange) (PostProcessingState, error) {
	if len(e.Values) == 0 && !e.ResetOthers {
		return PostProcessingState{}, errors.New("vts: PostProcessingUpdate: nothing to change")
	}
	values := []effectValue{}
	for _, id := range slices.Sorted(maps.Keys(e.Values)) {
		if id == "" {
			return PostProcessingState{}, errors.New("vts: PostProcessingUpdate: a setting ID is empty")
		}
		values = append(values, effectValue{id, e.Values[id]})
	}
	return c.updateEffects(ctx, effectUpdate{On: !e.KeepOff, SetValues: true, Values: &values, Fade: e.Fade.Seconds(),
		ResetOthers: e.ResetOthers, UseRestricted: e.UseRestricted})
}

type effectUpdate struct {
	On            bool           `json:"postProcessingOn"`
	SetPreset     bool           `json:"setPostProcessingPreset"`
	Preset        string         `json:"presetToSet,omitempty"`
	SetValues     bool           `json:"setPostProcessingValues"`
	Values        *[]effectValue `json:"postProcessingValues,omitempty"`
	Fade          float64        `json:"postProcessingFadeTime"` // 秒
	ResetOthers   bool           `json:"setAllOtherValuesToDefault"`
	UseRestricted bool           `json:"usingRestrictedEffects"`
	Randomize     bool           `json:"randomizeAll"` // いつも偽。真だと、ほかの指定が無視される
}

type effectValue struct {
	ID    string `json:"configID"`
	Value string `json:"configValue"`
}

func (c *Client) updateEffects(ctx context.Context, u effectUpdate) (PostProcessingState, error) {
	b, err := c.request(ctx, "PostProcessingUpdateRequest", u)
	if err != nil {
		return PostProcessingState{}, err
	}
	state, ok := decodeState(b)
	if !ok {
		return PostProcessingState{}, invalidFields("PostProcessingUpdate")
	}
	return state, nil
}

func decodeState(b json.RawMessage) (PostProcessingState, bool) {
	var data struct {
		Active        *bool  `json:"postProcessingActive"`
		PresetActive  bool   `json:"presetIsActive"`
		Preset        string `json:"activePreset"`
		ActiveEffects int    `json:"activeEffectCount"`
	}
	if json.Unmarshal(b, &data) != nil || data.Active == nil {
		return PostProcessingState{}, false
	}
	if !data.PresetActive {
		data.Preset = ""
	}
	return PostProcessingState{*data.Active, data.Preset, data.ActiveEffects}, true
}
