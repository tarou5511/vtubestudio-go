package vts

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	apiName    = "VTubeStudioPublicAPI"
	apiVersion = "1.0"
)

type envelope struct {
	APIName     string `json:"apiName"`
	APIVersion  string `json:"apiVersion"`
	RequestID   string `json:"requestID"`
	MessageType string `json:"messageType"`
	Data        any    `json:"data,omitempty"`
}

type response struct {
	RequestID   string          `json:"requestID"`
	MessageType string          `json:"messageType"`
	Data        json.RawMessage `json:"data"`
}

// request は、要求を送って応答の data を返す。messageType は Request で終わる名前。
func (c *Client) request(ctx context.Context, messageType string, data any) (json.RawMessage, error) {
	name := strings.TrimSuffix(messageType, "Request")
	r, err := c.roundTrip(ctx, messageType, data)
	if err == nil {
		err = r.check(name+"Response", c.secrets.mask)
	}
	if err != nil {
		return nil, fmt.Errorf("vts: %s: %w", name, err)
	}
	return r.Data, nil
}

// invalidFields は、name の応答に、必要な項目がないか型が違うことを示す(R5.4)。
func invalidFields(name string) error {
	return fmt.Errorf("vts: %s: %w: missing or invalid fields", name, ErrUnexpectedResponse)
}

func (c *Client) roundTrip(ctx context.Context, messageType string, data any) (response, error) {
	if err := c.cause(); err != nil {
		return response{}, err
	}
	if err := ctx.Err(); err != nil {
		return response{}, err
	}
	id, ch := c.register()
	defer c.unregister(id)
	b, err := json.Marshal(envelope{apiName, apiVersion, id, messageType, data})
	if err != nil {
		return response{}, err
	}
	select {
	case c.out <- b:
	case <-c.done:
		return response{}, c.cause()
	case <-ctx.Done():
		return response{}, ctx.Err()
	}
	select {
	case r := <-ch:
		return r, nil
	case <-c.done:
	case <-ctx.Done():
	}
	// 同時に起きたときは、応答、接続の終わり、中断の順に優先する。
	select {
	case r := <-ch:
		return r, nil
	default:
	}
	if err := c.cause(); err != nil {
		return response{}, err
	}
	return response{}, ctx.Err()
}

func (c *Client) register() (string, <-chan response) {
	// 待つ側がいなくなっても読む係が止まらないように、1つ分の空きを持たせる。
	ch := make(chan response, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastID++
	id := strconv.FormatUint(c.lastID, 10)
	c.pending[id] = ch
	return id, ch
}

func (c *Client) unregister(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, id)
}

// deliver は、届いたメッセージを待っている要求に渡す。
// JSONとして読めなければ false を返す(R2.7)。
func (c *Client) deliver(b []byte) bool {
	var r response
	// 項目の型が違うだけなら、読めた項目で相手を探す。
	if err := json.Unmarshal(b, &r); err != nil && !json.Valid(b) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch, ok := c.pending[r.RequestID]; ok {
		delete(c.pending, r.RequestID)
		ch <- r
	}
	return true
}

// check は、応答が messageType の成功の応答かを確かめる。文は mask を通す。
func (r response) check(messageType string, mask func(string) string) error {
	switch r.MessageType {
	case messageType:
		return nil
	case "APIError":
		var data struct {
			ErrorID *int   `json:"errorID"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(r.Data, &data); err != nil || data.ErrorID == nil {
			return fmt.Errorf("%w: APIError without a valid errorID", ErrUnexpectedResponse)
		}
		return &APIError{ID: *data.ErrorID, Message: mask(data.Message)}
	}
	return fmt.Errorf("%w: messageType is %q, want %q", ErrUnexpectedResponse, mask(r.MessageType), messageType)
}
