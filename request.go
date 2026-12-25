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

// request は、今の接続に要求を送って応答の data を返す。messageType は Request で終わる名前。
func (c *Client) request(ctx context.Context, messageType string, data any) (json.RawMessage, error) {
	s, err := c.current()
	if err != nil {
		return nil, fmt.Errorf("vts: %s: %w", c.secrets.mask(strings.TrimSuffix(messageType, "Request")), err)
	}
	return s.request(ctx, messageType, data)
}

func (s *session) request(ctx context.Context, messageType string, data any) (json.RawMessage, error) {
	name := s.c.secrets.mask(strings.TrimSuffix(messageType, "Request")) // Client.Request では、利用者が渡した文字
	r, err := s.roundTrip(ctx, messageType, data)
	if err == nil {
		err = r.check(strings.TrimSuffix(messageType, "Request")+"Response", s.c.secrets.mask)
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

func (s *session) roundTrip(ctx context.Context, messageType string, data any) (response, error) {
	if err := s.cause(); err != nil {
		return response{}, err
	}
	if err := ctx.Err(); err != nil {
		return response{}, err
	}
	id, ch := s.register()
	defer s.unregister(id)
	b, err := json.Marshal(envelope{apiName, apiVersion, id, messageType, data})
	if err != nil {
		return response{}, err
	}
	select {
	case s.out <- b:
	case <-s.done:
		return response{}, s.cause()
	case <-ctx.Done():
		return response{}, ctx.Err()
	}
	select {
	case r := <-ch:
		return r, nil
	case <-s.done:
	case <-ctx.Done():
	}
	// 同時に起きたときは、応答、接続の終わり、中断の順に優先する。
	select {
	case r := <-ch:
		return r, nil
	default:
	}
	if err := s.cause(); err != nil {
		return response{}, err
	}
	return response{}, ctx.Err()
}

func (s *session) register() (string, <-chan response) {
	// 待つ側がいなくなっても読む係が止まらないように、1つ分の空きを持たせる。
	ch := make(chan response, 1)
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	s.lastID++
	id := strconv.FormatUint(s.lastID, 10)
	s.pending[id] = ch
	return id, ch
}

func (s *session) unregister(id string) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	delete(s.pending, id)
}

// deliver は、届いた応答を待っている要求に、通知を登録に渡す。
// JSONとして読めなければ false を返す(R2.7)。
func (s *session) deliver(b []byte) bool {
	var r response
	// 項目の型が違うだけなら、読めた項目で相手を探す。
	if err := json.Unmarshal(b, &r); err != nil && !json.Valid(b) {
		return false
	}
	if strings.HasSuffix(r.MessageType, "Event") { // requestID は、応答との対応に使わない(R16.12)
		s.c.notify(r.MessageType, r.Data)
		return true
	}
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	if ch, ok := s.pending[r.RequestID]; ok {
		delete(s.pending, r.RequestID)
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
	return fmt.Errorf("%w: messageType is %q, want %q", ErrUnexpectedResponse, mask(r.MessageType), mask(messageType))
}
