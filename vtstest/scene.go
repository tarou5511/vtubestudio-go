package vtstest

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// Model は、偽の VTube Studio で使えるモデル。
type Model struct {
	ID      string
	Name    string
	Loaded  bool // 今読み込まれているか
	Hotkeys []Hotkey

	// 次は、今のモデルになっている間の応答に使う。
	Position      ModelPosition
	Expressions   []Expression
	ArtMeshes     []ArtMesh
	ArtMeshGroups []ArtMeshGroup
	Parameters    []Parameter // Live2Dパラメータ
}

// Item は、画面に置かれたアイテム。ホットキーを使えるのは、Type が Live2D のものだけ。
//
// ホットキーの一覧の modelName には、本物ではアイテムの中のモデルの名前が入るが、
// このサーバーは FileName を返す。
type Item struct {
	ID       string // 置いたアイテムごとに違う
	FileName string
	Type     string // Live2D、PNG、JPG、GIF、AnimationFolder など
	Hotkeys  []Hotkey
}

// Hotkey は、モデルかアイテムのホットキー。
type Hotkey struct {
	ID          string
	Name        string
	Type        string // ToggleExpression など
	Description string
	File        string
	Button      int // 画面のボタンの番号。1〜8で、割り当てがなければ0
}

// Trigger は、実行されたホットキー。
type Trigger struct {
	ItemID   string // 実行したアイテム。今のモデルなら空
	HotkeyID string
}

// SetModels は、使えるモデルを入れ替える。Loaded の最初の1つが今のモデルになる。
// 2つ目からの Loaded は、偽とみなす。なければ、モデルが読み込まれていない状態になる。初めはモデルがない。
func (s *Server) SetModels(models ...Model) {
	models = slices.Clone(models)
	loaded := false
	for i := range models {
		models[i] = models[i].clone()
		models[i].Loaded = models[i].Loaded && !loaded
		loaded = loaded || models[i].Loaded
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.models = models
}

// SetItems は、画面に置いたアイテムを入れ替える。初めはアイテムがない。
func (s *Server) SetItems(items ...Item) {
	items = slices.Clone(items)
	for i := range items {
		items[i].Hotkeys = slices.Clone(items[i].Hotkeys)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = items
}

// Triggered は、これまでに実行されたホットキーを、実行した順にすべて返す。
// 失敗した要求は含まない。
func (s *Server) Triggered() []Trigger {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.triggered)
}

// answerScene は、認証が必要な要求への応答を作る。失敗なら errorID を返す。
// plugin は、要求したプラグインの名前。
// s.mu を持って呼ぶ。
func (s *Server) answerScene(plugin, messageType string, data json.RawMessage) (o object, errorID int, message string) {
	var d struct {
		ModelID  string `json:"modelID"`
		ItemFile string `json:"live2DItemFileName"`
		Hotkey   string `json:"hotkeyID"`
		ItemID   string `json:"itemInstanceID"`
		InScene  bool   `json:"includeItemInstancesInScene"`
	}
	json.Unmarshal(data, &d) // 読めない項目は、ないものとして扱う
	switch messageType {
	case "HotkeysInCurrentModelRequest":
		return s.hotkeys(d.ModelID, d.ItemFile)
	case "HotkeyTriggerRequest":
		return s.trigger(d.Hotkey, d.ItemID)
	case "AvailableModelsRequest":
		models := []object{}
		for _, m := range s.models {
			models = append(models, object{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID,
				"vtsModelName": "", "vtsModelIconName": ""})
		}
		return object{"numberOfModels": len(models), "availableModels": models}, 0, ""
	case "ItemListRequest":
		items := []object{}
		for _, it := range s.items {
			if d.InScene {
				items = append(items, object{"fileName": it.FileName, "instanceID": it.ID, "order": 0, "type": it.Type,
					"censored": false, "flipped": false, "locked": false, "smoothing": 0, "framerate": 0, "frameCount": -1,
					"currentFrame": -1, "pinnedToModel": false, "pinnedModelID": "", "pinnedArtMeshID": "",
					"groupName": "", "sceneName": "", "fromWorkshop": false})
			}
		}
		return object{"itemsInSceneCount": len(s.items), "totalItemsAllowedCount": 60, "canLoadItemsRightNow": true,
			"availableSpots": []int{}, "itemInstancesInScene": items, "availableItemFiles": []object{}}, 0, ""
	case "InjectParameterDataRequest":
		return s.inject(data)
	case "InputParameterListRequest":
		return s.listParameters()
	case "ParameterCreationRequest":
		return s.createParameter(plugin, data)
	case "ParameterDeletionRequest":
		return s.deleteParameter(data)
	case "CurrentModelRequest":
		return s.currentModel()
	case "ModelLoadRequest":
		return s.loadModel(data)
	case "MoveModelRequest":
		return s.moveModel(data)
	case "ExpressionStateRequest":
		return s.expressionState(data)
	case "ExpressionActivationRequest":
		return s.setExpression(data)
	case "ArtMeshListRequest":
		return s.artMeshes()
	case "ColorTintRequest":
		return s.tint(data)
	case "ParameterValueRequest":
		return s.parameterValue(data)
	case "Live2DParameterListRequest":
		return s.live2DParameters()
	case "FaceFoundRequest", "StatisticsRequest", "VTSFolderInfoRequest", "SceneColorOverlayInfoRequest":
		return fixed(messageType), 0, ""
	case "":
		return nil, 6, "messageType is missing."
	}
	return nil, 7, "Unknown messageType: " + messageType
}

func (s *Server) hotkeys(modelID, itemFile string) (object, int, string) {
	list := func(loaded bool, name, id string, hotkeys []Hotkey) (object, int, string) {
		available := []object{}
		for _, h := range hotkeys {
			available = append(available, object{"name": h.Name, "type": h.Type, "description": h.Description, "file": h.File,
				"hotkeyID": h.ID, "keyCombination": []string{}, "onScreenButtonID": cmp.Or(h.Button, -1)})
		}
		return object{"modelLoaded": loaded, "modelName": name, "modelID": id, "availableHotkeys": available}, 0, ""
	}
	i := -1
	switch {
	case modelID != "": // 両方あれば、公式ではこちらだけが使われる
		i = slices.IndexFunc(s.models, func(m Model) bool { return m.ID == modelID })
	case itemFile != "":
		if j := slices.IndexFunc(s.items, func(it Item) bool { return it.FileName == itemFile && it.Type == "Live2D" }); j >= 0 {
			// 実機では、画面にあるアイテムでも false になり、modelID にファイル名が入る。
			return list(false, itemFile, itemFile, s.items[j].Hotkeys)
		}
	default:
		if i = s.current(); i < 0 {
			return list(false, "", "", nil)
		}
	}
	if i < 0 {
		return nil, 150, "No model or item found." // 公式の一覧では152番だが、実機は150番
	}
	m := s.models[i]
	return list(m.Loaded, m.Name, m.ID, m.Hotkeys)
}

func (s *Server) trigger(hotkey, itemID string) (object, int, string) {
	var hotkeys []Hotkey
	if itemID != "" {
		i := slices.IndexFunc(s.items, func(it Item) bool { return it.ID == itemID && it.Type == "Live2D" })
		if i < 0 {
			return nil, 207, "Live2D item not found."
		}
		hotkeys = s.items[i].Hotkeys
	} else {
		i := s.current()
		if i < 0 {
			return nil, 201, "No model is loaded."
		}
		hotkeys = s.models[i].Hotkeys
	}
	name := strings.TrimLeft(hotkey, " ") // 実機は、名前の前の空白を無視する
	i := slices.IndexFunc(hotkeys, func(h Hotkey) bool {
		return hotkey != "" && h.ID == hotkey || name != "" && strings.EqualFold(h.Name, name)
	})
	if i < 0 {
		return nil, 202, "Hotkey not found."
	}
	s.triggered = append(s.triggered, Trigger{ItemID: itemID, HotkeyID: hotkeys[i].ID})
	return object{"hotkeyID": hotkeys[i].ID}, 0, ""
}

// current は、今のモデルの位置を返す。なければ負の値を返す。
func (s *Server) current() int {
	return slices.IndexFunc(s.models, func(m Model) bool { return m.Loaded })
}
