package vtstest

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// eventNames は、公式の通知の種類。
var eventNames = []string{
	"TestEvent", "ModelLoadedEvent", "TrackingStatusChangedEvent", "BackgroundChangedEvent",
	"ModelConfigChangedEvent", "ModelMovedEvent", "ModelOutlineEvent", "HotkeyTriggeredEvent",
	"ExpressionToggledEvent", "ModelAnimationEvent", "ItemEvent", "ModelClickedEvent",
	"PostProcessingEvent", "Live2DCubismEditorConnectedEvent", "ArtMeshTrackingEvent", "ArtMeshOutlineEvent",
}

// Emit は、eventName の通知を、登録しているすべての接続に送る。data は、公式の
// 通知の data と同じ形で、JSONに変えられる値。変えられなければ panic する。
//
//	s.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": true, "modelName": "Akari", "modelID": "m1"})
//
// 登録のときの絞り込みは見ない。通知は、Emit を呼んだときだけ送る。毎秒の
// 試験用の通知も、ホットキーの実行による通知も、自動では送らない。
func (s *Server) Emit(eventName string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		panic("vtstest: Emit: " + err.Error())
	}
	s.mu.Lock()
	var conns []*websocket.Conn
	for c, names := range s.subscribed {
		if slices.Contains(names, eventName) {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range conns {
		send(c, eventName, rand.Text(), json.RawMessage(b)) // 切れていれば届かないだけ
	}
}

// Refuse は、真なら新しい接続を受け付けないようにし、偽なら元に戻す。
// 返事をせずに切るので、利用者には相手がいないのと同じ失敗になる。今ある接続は切れない。VTube Studio が動いていない状態は、Disconnect と
// 合わせて作る。
func (s *Server) Refuse(refuse bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusing = refuse
}

// RevokeTokens は、これまでに発行したトークンをすべて無効にする。
// 認証済みの接続には影響しない。
func (s *Server) RevokeTokens() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.tokens)
}

// subscribe は、通知の登録と解除を行う。s.mu を持って呼ぶ。
func (s *Server) subscribe(c *websocket.Conn, data json.RawMessage) (object, int, string) {
	var d struct {
		Name      string `json:"eventName"`
		Subscribe bool   `json:"subscribe"`
	}
	json.Unmarshal(data, &d)
	if i := slices.IndexFunc(eventNames, func(n string) bool { return strings.EqualFold(n, d.Name) }); i >= 0 {
		d.Name = eventNames[i] // 実機は、大文字と小文字を区別せず、公式の名前で登録する
	}
	names := s.subscribed[c]
	switch {
	case d.Name == "" && !d.Subscribe:
		names = nil // 公式の決まりで、すべて解除する
	case !slices.Contains(eventNames, d.Name):
		return nil, 950, "Unknown API event type: " + d.Name
	case !d.Subscribe:
		names = slices.DeleteFunc(names, func(n string) bool { return n == d.Name })
	case !slices.Contains(names, d.Name):
		names = append(names, d.Name)
	}
	s.subscribed[c] = names
	return object{"subscribedEventCount": len(names), "subscribedEvents": append([]string{}, names...)}, 0, ""
}

// send は、1通を送る。
func send(c *websocket.Conn, messageType, id string, data any) error {
	b, err := json.Marshal(object{
		"apiName":     apiName,
		"apiVersion":  apiVersion,
		"timestamp":   time.Now().UnixMilli(),
		"messageType": messageType,
		"requestID":   id,
		"data":        data,
	})
	if err != nil {
		return err
	}
	return c.Write(context.Background(), websocket.MessageText, b)
}
