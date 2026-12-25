package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// eventBuffer は、利用者がまだ受け取っていない通知をためる数(R16.7)。
const eventBuffer = 256

const subscribeType = "EventSubscriptionRequest"

type subscribeRequest struct {
	Name      string          `json:"eventName"`
	Subscribe bool            `json:"subscribe"`
	Config    json.RawMessage `json:"config,omitempty"`
}

// ModelLoadedEvent は、モデルの読み込みか取り外しの通知。
// モデルを切り替えると、前のモデルの取り外しと、次のモデルの読み込みの2件が届く。
type ModelLoadedEvent struct {
	Loaded    bool // 読み込みなら真、取り外しなら偽
	ModelID   string
	ModelName string // 大文字と小文字が、ほかの応答と違うことがある。見分けるには ModelID を使う
}

// HotkeyTriggeredEvent は、ホットキーの実行の通知。
type HotkeyTriggeredEvent struct {
	ID        string
	Name      string
	Type      string // ToggleExpression など
	File      string
	ByAPI     bool // このプラグインを含む、APIからの実行か
	ModelID   string
	ModelName string
	IsItem    bool // Live2Dアイテムのホットキーか。どのアイテムかは分からない
}

// TestEvent は、試験用の通知。
type TestEvent struct {
	Message string // 登録のときに指定した文字
	Counter int    // VTube Studio が起動してからの秒数
}

// HotkeyFilter は、受け取るホットキーの通知の絞り込み。ゼロ値なら、すべて受け取る。
type HotkeyFilter struct {
	Type      string // ToggleExpression など。この種類だけを受け取る
	IgnoreAPI bool   // APIからの実行を除く
}

// Subscription は、1種類の通知の登録。複数のgoroutineから同時に使える。
//
//	for e := range sub.Events() {
//		// ...
//	}
//	if err := sub.Err(); err != nil {
//		// 接続が終わったか、続けられなくなった
//	}
type Subscription[E any] struct {
	r      *registration
	events chan E
}

// registration は、種類によらない登録の状態。
type registration struct {
	c       *Client
	name    string
	config  json.RawMessage
	deliver func(data json.RawMessage) bool // 通知を渡す。必要な項目がなければ false
	finish  func(discard bool)              // チャネルを閉じる

	busy chan struct{} // この登録の要求を1つずつ行う(容量1)

	// 以下は c.mu で守る。deliver と finish も、c.mu を持って呼ぶ。
	session   *session // 最初に登録が受け付けられた接続。まだなら nil
	ended     bool
	abandoned bool  // 登録し直しの途中で、解除を中断したか
	err       error // 終わった原因。Unsubscribe なら nil
	dropped   int
}

// SubscribeModelLoaded は、モデルの読み込みと取り外しの通知を登録する。
// modelIDs を渡すと、そのモデルの通知だけが届く。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeModelLoaded(ctx context.Context, modelIDs ...string) (*Subscription[ModelLoadedEvent], error) {
	config := struct {
		IDs []string `json:"modelID,omitempty"`
	}{modelIDs}
	return subscribe(ctx, c, "ModelLoadedEvent", config, func(b json.RawMessage) (e ModelLoadedEvent, ok bool) {
		var d struct {
			Loaded *bool   `json:"modelLoaded"`
			ID     *string `json:"modelID"`
			Name   string  `json:"modelName"`
		}
		if json.Unmarshal(b, &d) != nil || d.Loaded == nil || d.ID == nil {
			return e, false
		}
		return ModelLoadedEvent{*d.Loaded, *d.ID, d.Name}, true
	})
}

// SubscribeHotkeyTriggered は、ホットキーの実行の通知を登録する。画面での実行、
// キーでの実行、Client.TriggerHotkey などAPIからの実行のどれでも届く。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeHotkeyTriggered(ctx context.Context, f HotkeyFilter) (*Subscription[HotkeyTriggeredEvent], error) {
	config := struct {
		Type      string `json:"onlyForAction,omitempty"`
		IgnoreAPI bool   `json:"ignoreHotkeysTriggeredByAPI,omitempty"`
	}(f)
	return subscribe(ctx, c, "HotkeyTriggeredEvent", config, func(b json.RawMessage) (e HotkeyTriggeredEvent, ok bool) {
		var d struct {
			ID        *string `json:"hotkeyID"`
			Name      string  `json:"hotkeyName"`
			Type      string  `json:"hotkeyAction"`
			File      string  `json:"hotkeyFile"`
			ByAPI     *bool   `json:"hotkeyTriggeredByAPI"`
			ModelID   string  `json:"modelID"`
			ModelName string  `json:"modelName"`
			IsItem    bool    `json:"isLive2DItem"`
		}
		if json.Unmarshal(b, &d) != nil || d.ID == nil || d.ByAPI == nil {
			return e, false
		}
		return HotkeyTriggeredEvent{*d.ID, d.Name, d.Type, d.File, *d.ByAPI, d.ModelID, d.ModelName, d.IsItem}, true
	})
}

// SubscribeTest は、毎秒1回届く試験用の通知を登録する。message は、通知に
// そのまま入る文字で、32文字まで。空でもよい。
//
// 同じ種類は、1つの接続で1つだけ登録できる。2つ目は ErrAlreadySubscribed になる。
func (c *Client) SubscribeTest(ctx context.Context, message string) (*Subscription[TestEvent], error) {
	config := struct {
		Message string `json:"testMessageForEvent,omitempty"`
	}{message}
	return subscribe(ctx, c, "TestEvent", config, func(b json.RawMessage) (e TestEvent, ok bool) {
		var d struct {
			Message string `json:"yourTestMessage"`
			Counter *int   `json:"counter"`
		}
		if json.Unmarshal(b, &d) != nil || d.Counter == nil {
			return e, false
		}
		return TestEvent{d.Message, *d.Counter}, true
	})
}

func subscribe[E any](ctx context.Context, c *Client, name string, config any, decode func(json.RawMessage) (E, bool)) (*Subscription[E], error) {
	b, err := json.Marshal(config)
	if err != nil {
		return nil, subscribeError(err)
	}
	return subscribeJSON(ctx, c, name, b, decode)
}

func subscribeJSON[E any](ctx context.Context, c *Client, name string, config json.RawMessage, decode func(json.RawMessage) (E, bool)) (*Subscription[E], error) {
	r := &registration{c: c, name: name, config: config, busy: make(chan struct{}, 1)}
	events := make(chan E, eventBuffer)
	r.deliver = func(data json.RawMessage) bool {
		e, ok := decode(data)
		if !ok {
			return false
		}
		// 入れるのはここだけ(c.mu の中)なので、1つ抜けば必ず入る。
		if len(events) == cap(events) {
			select {
			case <-events:
				r.dropped++
			default: // 利用者がちょうど受け取った
			}
		}
		events <- e
		return true
	}
	r.finish = func(discard bool) {
		for discard {
			select {
			case <-events:
			default:
				discard = false
			}
		}
		close(events)
	}
	if err := r.start(ctx); err != nil {
		return nil, err
	}
	return &Subscription[E]{r, events}, nil
}

func subscribeError(err error) error { return fmt.Errorf("vts: EventSubscription: %w", err) }

// start は、場所を取ってから登録を求める。応答より先に届いた通知も受け取るため(R16.2)。
func (r *registration) start(ctx context.Context) error {
	s, err := r.c.current()
	if err != nil {
		return subscribeError(err)
	}
	if !r.c.reserve(r) {
		return subscribeError(ErrAlreadySubscribed)
	}
	_, err = s.request(ctx, subscribeType, subscribeRequest{r.name, true, r.config})

	c := r.c
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case err != nil:
	case r.ended: // 応答を待つ間に、形の違う通知が届いたか、接続が終わった
		err = r.err
	case c.session != s: // 応答の直後に切れた。登録も消えたので、成功と伝えない
		err = subscribeError(s.err)
	}
	if err != nil {
		r.end(nil, true)
		r.release()
		return err
	}
	r.session = s
	return nil
}

// reserve は、r の場所を取る。同じ種類の登録があれば false を返す。
func (c *Client) reserve(r *registration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.registrations[eventKey(r.name)] != nil {
		return false
	}
	if c.registrations == nil {
		c.registrations = make(map[string]*registration)
	}
	c.registrations[eventKey(r.name)] = r
	return true
}

// release は、同じ種類をまた登録できるようにする。c.mu を持って呼ぶ。
func (r *registration) release() {
	if r.c.registrations[eventKey(r.name)] == r {
		delete(r.c.registrations, eventKey(r.name))
	}
}

// end は、登録を終わらせる。すでに終わっていれば何もしない。c.mu を持って呼ぶ。
func (r *registration) end(cause error, discard bool) {
	if !r.ended {
		r.ended = true
		r.err = cause
		r.finish(discard)
	}
}

// eventKey は、登録を種類ごとに分けるための名前を返す。VTube Studio は、大文字と小文字が違う
// 名前でも登録を受け付け、通知は公式の名前で送る(R24.5)。
func eventKey(name string) string { return strings.ToLower(name) }

// notify は、届いた通知を登録に渡す。登録がなければ捨てる(R16.11)。
func (c *Client) notify(name string, data json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.registrations[eventKey(name)]
	if r == nil || r.ended || r.deliver(data) {
		return
	}
	// ここは読む係なので、解除の応答を待てない。以後の通知は捨てる。
	r.end(invalidFields(name), false)
	r.release()
}

// Events は、届いた通知を渡すチャネルを返す。届いた順に入り、登録が終わると閉じる。
//
// 受け取りが遅いと、256件までためて、それより古いものから捨てる。捨てた数は
// Dropped で分かる。
func (s *Subscription[E]) Events() <-chan E { return s.events }

// Dropped は、受け取りが遅くて捨てた通知の数を返す。
func (s *Subscription[E]) Dropped() int {
	s.r.c.mu.Lock()
	defer s.r.c.mu.Unlock()
	return s.r.dropped
}

// Err は、登録が終わった原因を返す。続いている間と、Unsubscribe で終わったときは nil。
// 接続が終わったときは、Client.Err と同じ原因になる。
func (s *Subscription[E]) Err() error {
	s.r.c.mu.Lock()
	defer s.r.c.mu.Unlock()
	return s.r.err
}

// Unsubscribe は、登録を解除する。まだ受け取っていない通知は捨て、Events の
// チャネルを閉じる。失敗を返したときも、通知はもう届かない。
//
// すでに終わっていれば、何もせずに nil を返す。
func (s *Subscription[E]) Unsubscribe(ctx context.Context) error { return s.r.unsubscribe(ctx) }

func (r *registration) unsubscribe(ctx context.Context) error {
	c := r.c
	c.mu.Lock()
	ended := r.ended
	r.end(nil, true)
	c.mu.Unlock()
	if ended {
		return nil
	}
	select {
	case r.busy <- struct{}{}:
	case <-ctx.Done():
		r.abandon()
		return subscribeError(ctx.Err())
	}
	_, err := c.request(ctx, subscribeType, subscribeRequest{Name: r.name})
	c.mu.Lock()
	<-r.busy
	r.release()
	c.mu.Unlock()
	if errors.Is(err, ErrDisconnected) || errors.Is(err, ErrClosed) {
		return nil // 切れれば、VTube Studio の側の登録も消える
	}
	return err
}

// abandon は、登録し直しを待たずに解除をやめる。登録し直しが続いていれば、
// 古い設定が後から届かないように、その終わりに場所を空ける。
func (r *registration) abandon() {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	if len(r.busy) > 0 {
		r.abandoned = true
	} else {
		r.release()
	}
}
