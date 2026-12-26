package vtstest

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand/v2"
	"path"
	"slices"
	"strings"

	"github.com/coder/websocket"
)

// ItemFile は、PCにあるアイテムのファイル。
type ItemFile struct {
	Name string
	Type string // Live2D、PNG、JPG、GIF、AnimationFolder など

	FrameCount int // 置いたときのコマの数。GIFとAnimationFolderで使う
}

// Request は、受け付けた要求。
type Request struct {
	MessageType string          // ItemLoadRequest など
	Data        json.RawMessage // 届いたままの data
}

// placed は、画面に置いたアイテム。
type placed struct {
	Item
	owner   string          // 置いたプラグインの名前。SetItems で置いたものは空
	conn    *websocket.Conn // この接続が切れたら消す。残すなら nil
	stopped bool            // アニメーションを止めているか
}

const (
	maxItems     = 60
	maxOrder     = 30 // 順番は -30〜30 で、0は使わない
	maxItemMoves = 64
)

var permissionNames = []string{"LoadCustomImagesAsItems", "ControlNDISettings"}

// SetItemFiles は、PCにあるアイテムのファイルを入れ替える。初めはファイルがない。
// 置いたアイテムは変わらない。
func (s *Server) SetItemFiles(files ...ItemFile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.itemFiles = slices.Clone(files)
}

// ItemRequests は、これまでに受け付けた、アイテムを置く、消す、動かす、見た目を変える、
// 固定する、挟む要求を、受け取った順にすべて返す。失敗した要求と、Respond で答えた要求は
// 含まない。一部のアイテムだけを動かせなかった移動は含む。
func (s *Server) ItemRequests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRequests(s.itemRequests)
}

func cloneRequests(list []Request) []Request {
	list = slices.Clone(list)
	for i := range list {
		list[i].Data = bytes.Clone(list[i].Data)
	}
	return list
}

// AnswerPermission は、追加の許可を求められたときの答えを決める。真なら許可し、偽なら断る。
// 初めは許可する。もう許可したものは、変わらない。
func (s *Server) AnswerPermission(grant bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.denying = !grant
}

// AnswerSelection は、ArtMeshの選択を求められたときに選ぶ名前を決める。今のモデルにない名前は
// 選ばれない。何も渡さなければ、初めと同じく、モデルの先頭から必要な数を選ぶ。
//
// 選んだ数が、求められた数(0以下なら1個以上)と合わなければ、応答しない。本物では、合うまで
// 決定できないため。
func (s *Server) AnswerSelection(names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selection, s.canceling = slices.Clone(names), false
}

// CancelSelection は、ArtMeshの選択を求められたら、取り消すようにする。AnswerSelection で戻る。
func (s *Server) CancelSelection() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canceling = true
}

// forget は、切れた接続の登録と、切れたら消すアイテムを消す。s.mu を持って呼ぶ。
func (s *Server) forget(c *websocket.Conn) {
	delete(s.subscribed, c)
	s.items = slices.DeleteFunc(s.items, func(it placed) bool { return it.conn == c })
}

// item は、id のアイテムを返す。なければ nil を返す。
func (s *Server) item(id string) *placed {
	if i := slices.IndexFunc(s.items, func(it placed) bool { return it.ID == id }); i >= 0 {
		return &s.items[i]
	}
	return nil
}

func (it placed) animated() bool { return it.Type == "GIF" || it.Type == "AnimationFolder" }

func (s *Server) orderTaken(order int) bool {
	return slices.ContainsFunc(s.items, func(it placed) bool { return it.Order == order })
}

func validOrder(order int) bool { return order != 0 && -maxOrder <= order && order <= maxOrder }

func (s *Server) listItems(data json.RawMessage) (object, int, string) {
	var d struct {
		Spots   bool `json:"includeAvailableSpots"`
		InScene bool `json:"includeItemInstancesInScene"`
		Files   bool `json:"includeAvailableItemFiles"`
	}
	json.Unmarshal(data, &d)
	spots, items, files := []int{}, []object{}, []object{}
	for order := -maxOrder; d.Spots && order <= maxOrder; order++ {
		if validOrder(order) && !s.orderTaken(order) {
			spots = append(spots, order)
		}
	}
	for _, it := range s.items {
		if !d.InScene {
			break
		}
		if !it.animated() { // 実機の値
			it.FrameCount, it.Frame = -1, -1
			if it.Type != "Live2D" {
				it.FrameRate = -1
			}
		}
		items = append(items, object{"fileName": it.FileName, "instanceID": it.ID, "order": it.Order, "type": it.Type,
			"censored": it.Censored, "flipped": it.Flipped, "locked": it.Locked, "smoothing": it.Smoothing,
			"framerate": it.FrameRate, "frameCount": it.FrameCount, "currentFrame": it.Frame,
			"pinnedToModel": it.Pinned, "pinnedModelID": it.PinnedModelID, "pinnedArtMeshID": it.PinnedArtMesh,
			"groupName": it.GroupName, "sceneName": it.SceneName, "fromWorkshop": it.FromWorkshop})
	}
	for _, f := range s.itemFiles {
		if !d.Files {
			break
		}
		n := 0
		for _, it := range s.items {
			if it.FileName == f.Name {
				n++
			}
		}
		files = append(files, object{"fileName": f.Name, "type": f.Type, "loadedCount": n})
	}
	return object{"itemsInSceneCount": len(s.items), "totalItemsAllowedCount": maxItems, "canLoadItemsRightNow": true,
		"availableSpots": spots, "itemInstancesInScene": items, "availableItemFiles": files}, 0, ""
}

// changeItems は、アイテムを変える要求を行い、成功したら記録する。
func (s *Server) changeItems(c *websocket.Conn, plugin, messageType string, data json.RawMessage) (o object, errorID int, message string) {
	switch messageType {
	case "ItemLoadRequest":
		o, errorID, message = s.loadItem(c, plugin, data)
	case "ItemUnloadRequest":
		o = s.unloadItems(plugin, data)
	case "ItemMoveRequest":
		o = s.moveItems(data)
	case "ItemAnimationControlRequest":
		o, errorID, message = s.controlItem(data)
	case "ItemPinRequest":
		o, errorID, message = s.pinItem(data)
	case "ItemSortRequest":
		o, errorID, message = s.sortItem(data)
	}
	if errorID == 0 {
		s.itemRequests = append(s.itemRequests, Request{messageType, data})
	}
	return o, errorID, message
}

func (s *Server) loadItem(c *websocket.Conn, plugin string, data json.RawMessage) (object, int, string) {
	var d struct {
		FileName  string  `json:"fileName"`
		Image     string  `json:"customDataBase64"`
		Order     *int    `json:"order"`
		Fail      bool    `json:"failIfOrderTaken"`
		Smoothing float64 `json:"smoothing"`
		Censored  bool    `json:"censored"`
		Flipped   bool    `json:"flipped"`
		Locked    bool    `json:"locked"`
		Unload    bool    `json:"unloadWhenPluginDisconnects"`
	}
	json.Unmarshal(data, &d)
	if d.FileName == "" {
		return nil, 750, "fileName is missing."
	}
	var file ItemFile
	if d.Image != "" {
		if !s.granted[plugin+"\x00"+permissionNames[0]] {
			return nil, 9, "Your plugin does not have the permission to load custom images."
		}
		// 実機は、同じ画像と名前なら同じ名前を付ける。その名前で、もう一度置ける。
		sum := sha256.Sum256([]byte(d.Image))
		file.Name = "api_temp_item_" + hex.EncodeToString(sum[:4]) + "_" + d.FileName
		file.Type = strings.ToUpper(strings.TrimPrefix(path.Ext(d.FileName), "."))
		s.imageFiles = append(s.imageFiles, file)
	} else {
		all := slices.Concat(s.itemFiles, s.imageFiles)
		i := slices.IndexFunc(all, func(f ItemFile) bool { return f.Name == d.FileName })
		if i < 0 {
			return nil, 751, "Item file not found: " + d.FileName
		}
		file = all[i]
	}
	order := 1
	if d.Order != nil {
		if order = *d.Order; !validOrder(order) {
			return nil, 755, "Invalid order."
		}
	}
	if s.orderTaken(order) {
		if d.Fail && d.Order != nil { // 順番の指定がないときの、本物の動きは未確認
			return nil, 756, "Order is already taken."
		}
		if order = s.nextOrder(order); order == 0 {
			return nil, 754, "Scene is full."
		}
	}
	it := placed{owner: plugin, Item: Item{ID: newItemID(), FileName: file.Name, Type: file.Type, FrameCount: file.FrameCount, Order: order,
		Smoothing: d.Smoothing, Censored: d.Censored, Flipped: d.Flipped, Locked: d.Locked}}
	if d.Unload {
		it.conn = c
	}
	s.items = append(s.items, it)
	return object{"instanceID": it.ID, "fileName": it.FileName}, 0, ""
}

// nextOrder は、from より上から先に、空いている順番を探す。なければ0を返す。
func (s *Server) nextOrder(from int) int {
	for order := from + 1; order <= maxOrder; order++ {
		if validOrder(order) && !s.orderTaken(order) {
			return order
		}
	}
	for order := from - 1; order >= -maxOrder; order-- {
		if validOrder(order) && !s.orderTaken(order) {
			return order
		}
	}
	return 0
}

// newItemID は、実機と同じく、16進数32文字を返す。
func newItemID() string {
	b := make([]byte, 16)
	for i := range b {
		b[i] = byte(rand.Int())
	}
	return hex.EncodeToString(b)
}

func (s *Server) unloadItems(plugin string, data json.RawMessage) object {
	var d struct {
		All       bool     `json:"unloadAllInScene"`
		Own       bool     `json:"unloadAllLoadedByThisPlugin"`
		Others    bool     `json:"allowUnloadingItemsLoadedByUserOrOtherPlugins"`
		IDs       []string `json:"instanceIDs"`
		FileNames []string `json:"fileNames"`
	}
	json.Unmarshal(data, &d)
	unloaded := []object{}
	s.items = slices.DeleteFunc(s.items, func(it placed) bool {
		own := it.owner == plugin
		named := slices.Contains(d.IDs, it.ID) || slices.Contains(d.FileNames, it.FileName)
		if !d.All && !(d.Own && own) && !(named && (own || d.Others)) {
			return false
		}
		unloaded = append(unloaded, object{"instanceID": it.ID, "fileName": it.FileName})
		return true
	})
	return object{"unloadedItems": unloaded}
}

func (s *Server) moveItems(data json.RawMessage) object {
	var d struct {
		Items []struct {
			ID      string `json:"itemInstanceID"`
			Order   *int   `json:"order"`
			SetFlip bool   `json:"setFlip"`
			Flip    bool   `json:"flip"`
		} `json:"itemsToMove"`
	}
	json.Unmarshal(data, &d)
	moved := []object{}
	for _, m := range d.Items[:min(len(d.Items), maxItemMoves)] { // 公式の決まりで、残りは無視する
		it, errorID := s.item(m.ID), -1
		switch {
		case it == nil:
			errorID = 900
		case m.Order != nil && *m.Order > -1000 && *m.Order != it.Order:
			if !validOrder(*m.Order) || s.orderTaken(*m.Order) {
				errorID = 902
			} else {
				it.Order = *m.Order
			}
		}
		if errorID == -1 && m.SetFlip {
			it.Flipped = m.Flip
		}
		moved = append(moved, object{"itemInstanceID": m.ID, "success": errorID == -1, "errorID": errorID})
	}
	return object{"movedItems": moved}
}

func (s *Server) controlItem(data json.RawMessage) (object, int, string) {
	d := struct {
		ID        string  `json:"itemInstanceID"`
		FrameRate float64 `json:"framerate"`
		Frame     int     `json:"frame"`
		SetStops  bool    `json:"setAutoStopFrames"`
		SetPlay   bool    `json:"setAnimationPlayState"`
		Play      bool    `json:"animationPlayState"`
	}{FrameRate: -1, Frame: -1}
	json.Unmarshal(data, &d)
	it := s.item(d.ID)
	switch {
	case it == nil:
		return nil, 850, "Item not found."
	case it.Type == "Live2D":
		return nil, 851, "Live2D items are not supported."
	case !it.animated():
		if d.FrameRate >= 0 || d.Frame >= 0 || d.SetStops || d.SetPlay {
			return nil, 854, "Images do not support animations."
		}
		return object{"frame": -1, "animationPlaying": false}, 0, ""
	}
	if d.FrameRate >= 0 {
		it.FrameRate = d.FrameRate
	}
	if d.Frame >= 0 {
		it.Frame = d.Frame
	}
	if d.SetPlay {
		it.stopped = !d.Play
	}
	return object{"frame": it.Frame, "animationPlaying": !it.stopped}, 0, ""
}

func (s *Server) pinItem(data json.RawMessage) (object, int, string) {
	var d struct {
		Pin  bool   `json:"pin"`
		ID   string `json:"itemInstanceID"`
		Info struct {
			ModelID string `json:"modelID"`
			ArtMesh string `json:"artMeshID"`
		} `json:"pinInfo"`
	}
	json.Unmarshal(data, &d)
	it := s.item(d.ID)
	if it == nil {
		return nil, 1050, "Item not found."
	}
	it2 := it.Item
	it2.Pinned, it2.PinnedModelID, it2.PinnedArtMesh = d.Pin, "", ""
	if d.Pin {
		i := s.current()
		if i < 0 || d.Info.ModelID != "" && d.Info.ModelID != s.models[i].ID {
			return nil, 1052, "Model is not loaded."
		}
		meshes := s.models[i].ArtMeshes
		j := slices.IndexFunc(meshes, func(a ArtMesh) bool { return d.Info.ArtMesh == "" || a.Name == d.Info.ArtMesh })
		if j < 0 {
			return nil, 1053, "ArtMesh not found."
		}
		it2.PinnedModelID, it2.PinnedArtMesh = s.models[i].ID, meshes[j].Name
	}
	it.Item = it2
	return object{"isPinned": d.Pin, "itemInstanceID": it.ID, "itemFileName": it.FileName}, 0, ""
}

func (s *Server) sortItem(data json.RawMessage) (object, int, string) {
	var d struct {
		ID       string `json:"itemInstanceID"`
		SetSplit string `json:"setSplitPoint"`
		SetFront string `json:"setFrontOrder"`
		SetBack  string `json:"setBackOrder"`
		Front    string `json:"withinModelOrderFront"`
		Back     string `json:"withinModelOrderBack"`
	}
	json.Unmarshal(data, &d)
	if s.item(d.ID) == nil {
		return nil, 1250, "Item not found."
	}
	for _, kind := range []string{d.SetSplit, d.SetFront, d.SetBack} {
		if !slices.Contains([]string{"", "Unchanged", "UseArtMeshID", "UseSpecialID"}, kind) {
			return nil, 1251, "Invalid value set type."
		}
	}
	const special = "UseSpecialID"
	if d.SetFront == special && d.Front != "FullyInFront" && d.Front != "FullyInBack" {
		return nil, 1252, "Invalid front order."
	}
	if d.SetBack == special && d.Back != "FullyInBack" {
		return nil, 1253, "Invalid back order."
	}
	var m Model
	if i := s.current(); i >= 0 {
		m = s.models[i]
	}
	// 実機の1.35.10は、UseSpecialID のとき、前の側は真、後ろの側は偽を返した。
	found := func(kind, name string) bool {
		return kind == "UseArtMeshID" && slices.ContainsFunc(m.ArtMeshes, func(a ArtMesh) bool { return a.Name == name })
	}
	return object{"itemInstanceID": d.ID, "modelLoaded": m.Loaded, "modelID": m.ID, "modelName": m.Name,
		"loadedModelHadRequestedFrontLayer": d.SetFront == special && m.Loaded || found(d.SetFront, d.Front),
		"loadedModelHadRequestedBackLayer":  found(d.SetBack, d.Back)}, 0, ""
}

func (s *Server) permission(plugin string, data json.RawMessage) (object, int, string) {
	var d struct {
		Name string `json:"requestedPermission"`
	}
	json.Unmarshal(data, &d)
	if d.Name != "" {
		if !slices.Contains(permissionNames, d.Name) {
			return nil, 1100, "Unknown permission."
		}
		if !s.denying {
			s.granted[plugin+"\x00"+d.Name] = true
		}
	}
	list := []object{}
	for _, name := range permissionNames {
		list = append(list, object{"name": name, "granted": s.granted[plugin+"\x00"+name]})
	}
	return object{"grantSuccess": s.granted[plugin+"\x00"+d.Name], "requestedPermission": d.Name, "permissions": list}, 0, ""
}

// selectArtMeshes は、利用者が決定できない答えなら、nil を返す。
func (s *Server) selectArtMeshes(data json.RawMessage) (object, int, string) {
	var d struct {
		Count    int      `json:"requestedArtMeshCount"`
		Selected []string `json:"activeArtMeshes"`
	}
	json.Unmarshal(data, &d)
	i := s.current()
	if i < 0 {
		return nil, 1000, "No model is loaded."
	}
	var names []string
	for _, a := range s.models[i].ArtMeshes {
		names = append(names, a.Name)
	}
	for _, name := range d.Selected {
		if !slices.Contains(names, name) {
			return nil, 1002, "ArtMesh not found: " + name
		}
	}
	choice := s.selection
	if len(choice) == 0 {
		choice = names[:min(len(names), cmp.Or(max(d.Count, 0), 1))]
	}
	active, inactive := []string{}, []string{}
	for _, name := range names {
		if !s.canceling && slices.Contains(choice, name) {
			active = append(active, name)
		} else {
			inactive = append(inactive, name)
		}
	}
	if !s.canceling && (len(active) == 0 || d.Count > 0 && len(active) != d.Count) {
		return nil, 0, "" // 決定できないまま、画面が開いている
	}
	return object{"success": !s.canceling, "activeArtMeshes": active, "inactiveArtMeshes": inactive}, 0, ""
}
