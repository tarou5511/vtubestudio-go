package vts

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const defaultURL = "ws://localhost:8001"

// Options は、接続の設定。ゼロ値は初期設定を表す。
type Options struct {
	// URL は接続先。ws:// か wss:// で始まる。空なら ws://localhost:8001。
	URL string

	// Reconnect が真なら、接続が切れたとき、1秒後に、その後は失敗から5秒ごとに、
	// 回数の上限なくつなぎ直す。Close を呼ぶか、トークンが無効になっていたときに
	// やめる。詳しくはパッケージの説明を見る。
	Reconnect bool

	httpClient *http.Client // テストで通信を差し替える
}

func (o *Options) url() string {
	if o == nil || o.URL == "" {
		return defaultURL
	}
	return o.URL
}

// Client は、VTube Studio への接続。複数のgoroutineから同時に使える。
// 使い終わったら Close を呼ぶ。Options.Reconnect が真なら、切れてもつなぎ直す。
type Client struct {
	secrets secrets
	open    func(context.Context) (*session, error) // 新しい接続を作る

	reconnects bool            // 自動でつなぎ直すか
	life       context.Context // つなぎ直しを Close で中断する
	stop       context.CancelFunc
	states     chan ConnState

	done      chan struct{} // 切断か終了で閉じる
	wg        sync.WaitGroup
	closeOnce sync.Once

	mu      sync.Mutex
	err     error    // 終わった原因。最初の1つだけを残す
	session *session // 今の接続。切れていれば nil

	registrations map[string]*registration // 通知の登録。eventKey ごとに1つ

	// 以下は、つなぎ直しに使う。
	login     func(context.Context, *session) error // 最後に成功した認証。トークンを表示から隠すため、関数にする
	lastLoss  error                                 // 最後に切れた原因
	connected chan struct{}                         // 次につながると閉じる
	announced bool                                  // StateChanges で最後に知らせた状態
}

// Dial は、VTube Studio に接続する。opts が nil なら初期設定を使う。
//
// ctx は接続するまでの間だけ使う。接続した後に中断しても、接続は切れない。
// 失敗しても再試行はしない。Options.Reconnect が真でも、最初の接続は同じ。
func Dial(ctx context.Context, opts *Options) (*Client, error) {
	u, err := url.Parse(opts.url())
	if err != nil {
		// err には入力がそのまま入り、パスワードが出ることがあるので添えない。
		return nil, errors.New("vts: dial: invalid URL")
	}
	if (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		// 形の違うURLでは、パスワードがどこに入るか分からないので、文に載せない。
		return nil, errors.New("vts: dial: URL must start with ws:// or wss:// and have a host")
	}
	c := &Client{
		secrets:    newSecrets(),
		done:       make(chan struct{}),
		reconnects: opts != nil && opts.Reconnect,
		states:     make(chan ConnState, stateBuffer),
		connected:  make(chan struct{}),
		announced:  true,
	}
	c.life, c.stop = context.WithCancel(context.Background())
	// 関数に閉じ込める。構造体に置くと、表示したときにURLのパスワードが出る。
	c.open = func(ctx context.Context) (*session, error) { return c.dial(ctx, u, opts) }
	s, err := c.open(ctx)
	if err != nil {
		c.stop()
		return nil, err
	}
	c.session = s
	c.wg.Go(s.run)
	if c.reconnects {
		c.wg.Go(func() { c.keepConnected(s) })
	}
	return c, nil
}

func (c *Client) dial(ctx context.Context, u *url.URL, opts *Options) (*session, error) {
	// http.DefaultTransport は差し替えられることがあるので使わない。
	// 下の接続を受け取れないと、Close を時間内に打ち切れない(R6.4)。
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	if opts != nil && opts.httpClient != nil {
		client = opts.httpClient
	}
	var raw net.Conn
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { raw = info.Conn },
	})
	conn, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, dialError(ctx, u, resp, err)
	}
	if t, ok := raw.(*tls.Conn); ok {
		raw = t.NetConn() // tls.Conn の Close は、相手が読まないと待つことがある
	}
	conn.SetReadLimit(maxMessageSize)
	return newSession(c, conn, raw), nil
}

func dialError(ctx context.Context, u *url.URL, resp *http.Response, err error) error {
	if ctxErr := contextErr(ctx); ctxErr != nil {
		err = ctxErr
	}
	// 相手がいないときの失敗は、環境によって拒否、応答なし、つながった後の切断と違うので、
	// 返事を1つも受け取れなかった失敗すべてに、確かめる点を添える。利用者の中断は除く(R1.6)。
	if resp == nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("vts: dial %s: %w (check that VTube Studio is running, the port is correct, "+
			"and \"Allow Plugin API access\" is on in its settings)", u.Redacted(), err)
	}
	return fmt.Errorf("vts: dial %s: %w", u.Redacted(), err)
}

// contextErr は、ctx が終わった理由を返す。期限の直前に、通信の側が先に
// 時間切れになることがあるので、期限そのものも見る。
func contextErr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
		return context.DeadlineExceeded
	}
	return nil
}

// Close は、接続を閉じる。待っている要求は ErrClosed で終わる。
// 相手の返事がなくても5秒以内に戻る。何度呼んでもよく、いつも nil を返す。
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		s := c.session
		if s != nil {
			s.end(ErrClosed)
		}
		c.finish(ErrClosed)
		c.mu.Unlock()
		c.stop()
		if s != nil { // なければ先に切れている。片付けは気づいた係が行う
			s.close()
		}
	})
	c.wg.Wait()
	return nil
}

// Done は、接続が切れたか閉じられたときに閉じるチャネルを返す。
// Options.Reconnect が真なら、切れただけでは閉じず、Close を呼ぶか、つなぎ直しを
// やめたときに閉じる。
func (c *Client) Done() <-chan struct{} { return c.done }

// Err は、接続が終わった原因を返す。接続中は nil。
// 切れたときは ErrDisconnected、Close で閉じたときは ErrClosed を含む。
// つなぎ直しの間は nil。トークンが無効でつなぎ直しをやめたときは、
// ErrDisconnected と *AuthError の両方を含む。
func (c *Client) Err() error {
	if err := c.cause(); err != nil {
		return fmt.Errorf("vts: %w", err)
	}
	return nil
}

func (c *Client) cause() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// current は、今の接続を返す。なければ、その原因を返す。
func (c *Client) current() (*session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	if c.session == nil { // つなぎ直している
		return nil, c.lastLoss
	}
	return c.session, nil
}

// finish は、終わった原因を記録し、done を閉じ、通知の登録を終わらせる。c.mu を持って呼ぶ。
func (c *Client) finish(cause error) {
	if c.err == nil {
		c.err = cause
		close(c.done)
		for _, r := range c.registrations {
			r.end(fmt.Errorf("vts: %w", cause), false)
		}
	}
}
