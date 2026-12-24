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

const (
	defaultURL     = "ws://localhost:8001"
	maxMessageSize = 10 << 20         // R2.8
	pingInterval   = 20 * time.Second // R6.7
	pongTimeout    = 20 * time.Second // R6.7
	closeTimeout   = 3 * time.Second  // R6.4 の5秒に余裕を持たせる
)

// Options は、接続の設定。ゼロ値は初期設定を表す。
type Options struct {
	// URL は接続先。ws:// か wss:// で始まる。空なら ws://localhost:8001。
	URL string

	httpClient *http.Client // テストで通信を差し替える
}

func (o *Options) url() string {
	if o == nil || o.URL == "" {
		return defaultURL
	}
	return o.URL
}

// Client は、VTube Studio への1つの接続。複数のgoroutineから同時に使える。
// 使い終わったら Close を呼ぶ。
type Client struct {
	conn    *websocket.Conn
	raw     net.Conn // conn の下の接続。待たずに切るときに使う
	secrets secrets

	// life は接続の寿命。読み書きには、利用者の ctx ではなくこれを使う。
	// 読み書き中に ctx が中断されると、websocket は接続全体を閉じるため(R2.5)。
	life context.Context
	stop context.CancelFunc

	out       chan []byte   // 書く係に渡す要求
	done      chan struct{} // 切断か終了で閉じる
	wg        sync.WaitGroup
	closeOnce sync.Once

	mu      sync.Mutex
	err     error // 終わった原因。最初の1つだけを残す
	lastID  uint64
	pending map[string]chan response
}

// Dial は、VTube Studio に接続する。opts が nil なら初期設定を使う。
//
// ctx は接続するまでの間だけ使う。接続した後に中断しても、接続は切れない。
// 失敗しても再試行はしない。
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
	var dialOpts websocket.DialOptions
	if opts != nil {
		dialOpts.HTTPClient = opts.httpClient
	}
	var raw net.Conn
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { raw = info.Conn },
	})
	conn, resp, err := websocket.Dial(ctx, u.String(), &dialOpts)
	if err != nil {
		return nil, dialError(ctx, u, resp, err)
	}
	if t, ok := raw.(*tls.Conn); ok {
		raw = t.NetConn() // tls.Conn の Close は、相手が読まないと待つことがある
	}
	conn.SetReadLimit(maxMessageSize)
	c := &Client{
		conn:    conn,
		raw:     raw,
		secrets: newSecrets(),
		out:     make(chan []byte),
		done:    make(chan struct{}),
		pending: make(map[string]chan response),
	}
	c.life, c.stop = context.WithCancel(context.Background())
	c.wg.Go(c.readLoop)
	c.wg.Go(c.writeLoop)
	c.wg.Go(c.pingLoop)
	return c, nil
}

func dialError(ctx context.Context, u *url.URL, resp *http.Response, err error) error {
	if ctxErr := contextErr(ctx); ctxErr != nil {
		return fmt.Errorf("vts: dial %s: %w", u.Redacted(), ctxErr)
	}
	// 相手がいないときの失敗は、環境によって拒否、応答なし、つながった後の切断と違うので、
	// 返事を1つも受け取れなかった失敗すべてに、確かめる点を添える(R1.6)。
	if resp == nil {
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
		if !c.end(ErrClosed) {
			return // 先に切れている。片付けは気づいた係が行う
		}
		// websocket の Close には独自の5秒の待ちが複数あり、中断できない。
		// 下の接続を切ると、どの待ちもすぐに終わる。
		t := time.AfterFunc(closeTimeout, c.cut)
		defer t.Stop()
		c.conn.Close(websocket.StatusNormalClosure, "")
		c.stop()
	})
	c.wg.Wait()
	return nil
}

// Done は、接続が切れたか閉じられたときに閉じるチャネルを返す。
func (c *Client) Done() <-chan struct{} { return c.done }

// Err は、接続が終わった原因を返す。接続中は nil。
// 切れたときは ErrDisconnected、Close で閉じたときは ErrClosed を含む。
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

// end は、終わった原因を記録して done を閉じる。すでに終わっていれば false を返す。
func (c *Client) end(cause error) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return false
	}
	c.err = cause
	close(c.done)
	return true
}

// disconnect は、終了の手順なしで接続を終わらせる。
// 利用者のコードが websocket の型に頼らないように、原因は文だけを残す。
func (c *Client) disconnect(cause string) {
	if c.end(fmt.Errorf("%w: %s", ErrDisconnected, c.secrets.mask(cause))) {
		c.stop()
		c.cut()
		c.conn.CloseNow()
	}
}

// cut は、下の接続を直接切る。
func (c *Client) cut() {
	if c.raw != nil { // http.DefaultTransport が差し替えられていると、ないことがある
		c.raw.Close()
	}
}

func (c *Client) readLoop() {
	for {
		_, b, err := c.conn.Read(c.life)
		if err != nil {
			c.disconnect(err.Error())
			return
		}
		if !c.deliver(b) {
			c.disconnect("received invalid JSON")
			return
		}
	}
}

func (c *Client) writeLoop() {
	for {
		select {
		case b := <-c.out:
			if err := c.conn.Write(c.life, websocket.MessageText, b); err != nil {
				c.disconnect(err.Error())
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *Client) pingLoop() {
	t := time.NewTicker(pingInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			ctx, cancel := context.WithTimeout(c.life, pongTimeout)
			err := c.conn.Ping(ctx)
			cancel()
			if err != nil {
				c.disconnect(err.Error())
				return
			}
		case <-c.done:
			return
		}
	}
}
