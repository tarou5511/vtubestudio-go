package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	vts "github.com/tarou5511/vtubestudio-go"
)

// phase は、VTube Studio とのつながり具合。
type phase string

const (
	phaseOffline      phase = "offline"      // つながっていない
	phaseAsking       phase = "asking"       // 許可の画面の答えを待っている
	phaseRefused      phase = "refused"      // 許可がない。画面で求められるまで待つ
	phaseReady        phase = "ready"        // 操作できる
	phaseReconnecting phase = "reconnecting" // 使えるようになった後に切れて、つなぎ直している
)

// state は、画面に出すものすべて。トークンは入れない(R38.3)。
type state struct {
	Phase   phase  `json:"phase"`
	Message string `json:"message"` // つながらない原因など
	Notice  string `json:"notice"`  // 許可の保存の問題
	Stale   string `json:"stale"`   // 一覧を取り直せなかったこと
	Demo    bool   `json:"demo"`

	ModelLoaded bool         `json:"modelLoaded"`
	Model       string       `json:"model"`
	Hotkeys     []hotkey     `json:"hotkeys"`
	Expressions []expression `json:"expressions"`
	Color       string       `json:"color"` // 付けた色。なければ空
	Wind        wind         `json:"wind"`
	Log         []logEntry   `json:"log"` // 新しい順
}

type hotkey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type expression struct {
	File   string `json:"file"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type wind struct {
	On          bool   `json:"on"`
	Strength    int    `json:"strength"`
	Unavailable string `json:"unavailable"` // 使えない理由。使えるなら空
	Stopped     string `json:"stopped"`     // 途中で終わった理由
}

type logEntry struct {
	Name string    `json:"name"`
	Time time.Time `json:"time"`
}

// app は、VTube Studio との接続と、画面に出す状態を持つ。
type app struct {
	url    string // 空なら初めの接続先
	tokens tokenStore

	limit  time.Duration // 1回の接続と操作の期限
	retry  time.Duration // つながらなかった後、次を試すまで
	settle time.Duration // ホットキーの通知から、表情を取り直すまで

	mu      sync.Mutex
	state   state
	client  *vts.Client // 使える間だけ
	viewers map[chan struct{}]bool

	// どれも大きさは1。notify で知らせる。
	ask     chan struct{} // 画面から、許可を求めるよう頼まれた
	changed chan struct{} // 画面からの操作で、モデルの状態が変わった
	revoked chan struct{} // 許可を取り消されたと分かった

	windLock chan struct{} // 風の操作を1つずつ行う。待つ時間も期限に入れるので、Mutex は使わない
	hold     *vts.Hold[vts.PhysicsOverride]
	watchers sync.WaitGroup
}

func newApp(url string, tokens tokenStore) *app {
	return &app{url: url, tokens: tokens, limit: 5 * time.Second, retry: 5 * time.Second, settle: 100 * time.Millisecond,
		state: state{Phase: phaseOffline, Wind: wind{Strength: 50}}, viewers: map[chan struct{}]bool{},
		ask: make(chan struct{}, 1), changed: make(chan struct{}, 1), revoked: make(chan struct{}, 1), windLock: make(chan struct{}, 1)}
}

// notify は、待たずに知らせる。もう知らせてあれば、何もしない。
func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// update は、状態を変えて、開いている画面に知らせる。
func (a *app) update(change func(*state)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change(&a.state)
	for v := range a.viewers {
		notify(v) // 画面は、読むときの最新の状態を受け取る
	}
}

// snapshot は、今の状態をJSONで返す。
func (a *app) snapshot() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, _ := json.Marshal(a.state) // 失敗する型は入っていない
	return b
}

// watch は、状態が変わるたびに知らせるチャネルを返す。
func (a *app) watch() (changed <-chan struct{}, stop func()) {
	v := make(chan struct{}, 1)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.viewers[v] = true
	return v, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.viewers, v)
	}
}

// account は、保存したトークンと、許可を求めない理由。run だけが使う。
type account struct {
	token   string
	refused string // 空でなければ、画面で求められるまで許可を求めない(R35.6)
}

// run は、ctx が終わるまで、VTube Studio とのつながりを保つ。
func (a *app) run(ctx context.Context) {
	defer func() {
		a.windLock <- struct{}{} // 途中の風の操作が、もう係を増やさないのを待つ
		<-a.windLock
		a.watchers.Wait()
	}()
	var acc account
	var err error
	if acc.token, err = a.tokens.load(); err != nil {
		a.update(func(s *state) { s.Notice = "保存した許可を読めませんでした: " + err.Error() })
	}
	for ctx.Err() == nil {
		c, err := a.dial(ctx)
		reason := "VTube Studioにつながりません。起動しているか、ポート番号、「Allow Plugin API access」の設定を確かめてください。"
		if err == nil {
			reason = "VTube Studioとのやり取りに失敗しました。つなぎ直します。"
			err = a.session(ctx, c, &acc)
			a.update(func(*state) { a.client = nil })
			c.Close() // 風も終わる
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errRevoked) { // 接続を作り直し、画面で求められるのを待つ
			acc.token, acc.refused = "", invalidToken
			a.update(func(s *state) { s.Phase, s.Color, s.Message = phaseReconnecting, "", invalidToken })
			continue
		}
		a.update(func(s *state) {
			s.Phase, s.Color = phaseOffline, ""
			s.Message = reason + "(" + describe(err) + ")"
		})
		select {
		case <-time.After(a.retry):
		case <-ctx.Done():
		}
	}
}

func (a *app) dial(ctx context.Context) (*vts.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, a.limit)
	defer cancel()
	return vts.Dial(ctx, &vts.Options{URL: a.url, Reconnect: true})
}

// session は、1つの Client を、使えなくなるまで使う。
func (a *app) session(ctx context.Context, c *vts.Client, acc *account) error {
	if err := a.authorize(ctx, c, acc); err != nil {
		return err
	}
	select {
	case <-a.revoked: // 前の許可のこと
	default:
	}
	models, hotkeys, err := a.subscribe(ctx, c)
	if err != nil {
		return err
	}
	a.refresh(ctx, c)
	a.update(func(s *state) { a.client, s.Phase, s.Message = c, phaseReady, "" })

	var settled <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.Done():
			err := c.Err()
			if _, ok := errors.AsType[*vts.AuthError](err); ok {
				return errRevoked
			}
			return err
		case <-a.revoked:
			return errRevoked
		case change := <-c.StateChanges():
			if !change.Connected {
				settled = nil
				a.update(func(s *state) { // 付けた色は、VTube Studio が元に戻す
					s.Phase, s.Color, s.Message = phaseReconnecting, "", "接続が切れました。つなぎ直しています。"
				})
				continue
			}
			a.refresh(ctx, c)
			a.update(func(s *state) { s.Phase, s.Message = phaseReady, "" })
		case _, ok := <-models.Events():
			if !ok {
				return ended(c, models.Err())
			}
			a.update(func(s *state) { s.Color = "" })
			a.refresh(ctx, c)
		case e, ok := <-hotkeys.Events():
			if !ok {
				return ended(c, hotkeys.Err())
			}
			entry := logEntry{cmp.Or(e.Name, e.ID), time.Now()}
			a.update(func(s *state) {
				s.Log = slices.Insert(s.Log, 0, entry)
				s.Log = s.Log[:min(len(s.Log), maxLog)]
			})
			settled = time.After(a.settle) // 続けて届いたら、最後の1回で取り直す
		case <-settled:
			settled = nil
			a.refresh(ctx, c)
		case <-a.changed:
			a.refresh(ctx, c)
		}
	}
}

const (
	maxLog       = 50
	invalidToken = "前にもらった許可が、使えなくなっています。"
)

var errRevoked = errors.New("許可を取り消されました")

var plugin = vts.Plugin{Name: "vtubestudio-go panel", Developer: "vtubestudio-go"}

// authorize は、認証できるまで待つ。許可を断られたら、画面で求められるまで、次を求めない。
func (a *app) authorize(ctx context.Context, c *vts.Client, acc *account) error {
	for {
		if acc.token != "" {
			err := a.within(ctx, func(ctx context.Context) error { return c.Authenticate(ctx, plugin, acc.token) })
			if _, ok := errors.AsType[*vts.AuthError](err); !ok {
				return err
			}
			acc.token, acc.refused = "", invalidToken
		}
		if acc.refused != "" {
			if err := a.waitAsk(ctx, c, acc.refused); err != nil {
				return err
			}
			acc.refused = ""
		}
		a.update(func(s *state) {
			s.Phase, s.Message = phaseAsking, "VTube Studioの画面で、「"+plugin.Name+"」を許可してください。"
		})
		token, err := c.RequestToken(ctx, plugin) // 人が答えるまで待つ
		switch {
		case ctx.Err() != nil || errors.Is(err, vts.ErrDisconnected) || errors.Is(err, vts.ErrClosed):
			return err
		case err != nil:
			acc.refused = describe(err)
			continue
		}
		acc.token = token
		notice := ""
		if err := a.tokens.save(token); err != nil {
			notice = "許可を保存できませんでした。次に起動したとき、もう一度許可が必要です: " + err.Error()
		}
		a.update(func(s *state) { s.Notice = notice })
	}
}

// waitAsk は、画面で許可を求められるまで待つ。
func (a *app) waitAsk(ctx context.Context, c *vts.Client, reason string) error {
	select {
	case <-a.ask: // 前に頼まれた分は、もう終わっている
	default:
	}
	a.update(func(s *state) { s.Phase, s.Message = phaseRefused, reason })
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.Done():
			return c.Err()
		case change := <-c.StateChanges():
			if !change.Connected {
				return change.Err
			}
		case <-a.ask:
			return nil
		}
	}
}

func (a *app) subscribe(ctx context.Context, c *vts.Client) (models *vts.Subscription[vts.ModelLoadedEvent], hotkeys *vts.Subscription[vts.HotkeyTriggeredEvent], err error) {
	err = a.within(ctx, func(ctx context.Context) (err error) {
		if models, err = c.SubscribeModelLoaded(ctx); err != nil {
			return err
		}
		hotkeys, err = c.SubscribeHotkeyTriggered(ctx, vts.HotkeyFilter{})
		return err
	})
	return models, hotkeys, err
}

// ended は、通知が終わった原因を返す。接続が終わったためなら、その原因を優先する。
func ended(c *vts.Client, err error) error {
	select {
	case <-c.Done():
		return c.Err()
	default:
		return err
	}
}

// refresh は、今のモデルの一覧と状態を取り直す。前のモデルのものと混ざらないように、
// そろってから1度に変える。同時に2つ動かないように、session だけが呼ぶ。
func (a *app) refresh(ctx context.Context, c *vts.Client) {
	err := a.within(ctx, func(ctx context.Context) error {
		list, err := c.Hotkeys(ctx)
		if err != nil {
			return err
		}
		physics, err := c.Physics(ctx)
		if err != nil {
			return err
		}
		active, err := c.Expressions(ctx)
		if err != nil {
			return err
		}
		if !list.ModelLoaded {
			active.Expressions = nil // 取り外した直後は、前のモデルのものが返ることがある
		}
		hotkeys := []hotkey{}
		for _, h := range list.Hotkeys {
			hotkeys = append(hotkeys, hotkey{h.ID, h.Name, h.Type})
		}
		expressions := []expression{}
		for _, e := range active.Expressions {
			expressions = append(expressions, expression{e.File, e.Name, e.Active})
		}
		a.update(func(s *state) {
			s.ModelLoaded, s.Model, s.Hotkeys, s.Expressions = list.ModelLoaded, list.ModelName, hotkeys, expressions
			s.Wind.Unavailable = windUnavailable(physics)
		})
		return nil
	})
	a.update(func(s *state) {
		s.Stale = ""
		if err != nil {
			s.Stale = "モデルの状態を取得できませんでした。表示が古いことがあります: " + describe(err)
		}
	})
}

// within は、期限を付けて f を呼ぶ。許可を取り消されていたら、session に知らせる。
func (a *app) within(ctx context.Context, f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, a.limit)
	defer cancel()
	err := f(ctx)
	if errors.Is(err, vts.ErrTokenDenied) {
		notify(a.revoked)
	}
	return err
}

// describe は、よくある失敗を日本語にする。
func describe(err error) string {
	for _, known := range []struct {
		err  error
		text string
	}{
		{context.DeadlineExceeded, "時間内に応答がありませんでした"},
		{vts.ErrDisconnected, "接続が切れました"},
		{vts.ErrNoResponse, "応答がなくなりました"},
		{vts.ErrTokenDenied, "許可が断られました"},
		{vts.ErrTokenPending, "VTube Studioで、ほかの許可の画面が開いています"},
		{vts.ErrAPIDisabled, "VTube Studioの設定で、「Allow Plugin API access」がオフになっています"},
		{vts.ErrNoModelLoaded, "モデルが読み込まれていません"},
		{vts.ErrHotkeyNotFound, "今のモデルに、このホットキーがありません"},
		{vts.ErrHotkeyQueueFull, "実行を待つホットキーが多すぎます"},
		{vts.ErrHotkeyCooldown, "続けて実行できません。少し待ってください"},
		{vts.ErrHotkeyUnavailable, "今は実行できません"},
		{vts.ErrExpressionNotFound, "今のモデルに、この表情がありません"},
		{vts.ErrNoPhysics, "このモデルには、使える物理演算がありません"},
		{vts.ErrPhysicsInUse, "ほかのプラグインが、物理演算を動かしています"},
	} {
		if errors.Is(err, known.err) {
			return known.text
		}
	}
	return err.Error()
}
