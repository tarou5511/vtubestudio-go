package vts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// reservedTypes は、Client.Request で送れない要求。
var reservedTypes = []string{"AuthenticationTokenRequest", "AuthenticationRequest", subscribeType}

// Request は、専用の関数がない要求を、名前とJSONで送り、応答の data をそのまま返す。
//
//	b, err := c.Request(ctx, "ItemUnloadRequest", json.RawMessage(`{"unloadAllLoadedByThisPlugin":true}`))
//
// messageType は Request で終わる、公式の要求の種類。data はJSONのオブジェクトで、nil なら
// 送らない。エラーは専用の関数と同じで、項目の有無は確かめない。
//
// トークンの要求、認証、通知の登録は送れない。Client.RequestToken、Client.Authenticate、
// Client.SubscribeRaw を使う。
func (c *Client) Request(ctx context.Context, messageType string, data json.RawMessage) (json.RawMessage, error) {
	if name, ok := strings.CutSuffix(messageType, "Request"); !ok || name == "" {
		return nil, errors.New(`vts: Request: message type must end with "Request"`)
	}
	if slices.ContainsFunc(reservedTypes, func(t string) bool { return strings.EqualFold(t, messageType) }) {
		return nil, errors.New("vts: Request: use the dedicated method for " + messageType)
	}
	if data == nil {
		return c.request(ctx, messageType, nil)
	}
	if !isObject(data) {
		return nil, errors.New("vts: Request: data is not a JSON object")
	}
	return c.request(ctx, messageType, data)
}

// SubscribeRaw は、専用の関数がない通知を、名前とJSONの設定で登録し、内容をJSONのまま渡す。
//
//	sub, err := c.SubscribeRaw(ctx, "ItemEvent", json.RawMessage(`{"itemFileNames":["my_item"]}`))
//
// eventName は Event で終わる、公式の通知の種類。config はJSONのオブジェクトで、nil なら
// 送らない。
//
// 同じ種類は、専用の関数での登録も含めて、1つの接続で1つだけ登録できる。2つ目は
// ErrAlreadySubscribed になる。
func (c *Client) SubscribeRaw(ctx context.Context, eventName string, config json.RawMessage) (*Subscription[json.RawMessage], error) {
	if name, ok := strings.CutSuffix(eventName, "Event"); !ok || name == "" {
		return nil, subscribeError(errors.New(`event name must end with "Event"`))
	}
	if config != nil && !isObject(config) {
		return nil, subscribeError(errors.New("config is not a JSON object"))
	}
	return subscribeJSON(ctx, c, eventName, slices.Clone(config), func(b json.RawMessage) (json.RawMessage, bool) { return b, true })
}

// isObject は、JSONのオブジェクトかを返す。WebSocketは、不正なUTF-8を受けると接続を切る
// 決まりなので、json.Valid が見逃すその誤りも断る。
func isObject(b json.RawMessage) bool {
	return utf8.Valid(b) && json.Valid(b) && bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("{"))
}
