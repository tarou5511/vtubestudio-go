package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// holdInterval は、値を送り直す間隔(R13.2)。1秒送らないと、元の値に戻る。
const holdInterval = 500 * time.Millisecond

// holdTimeout は、送り直した値への応答を待つ長さ(R13.11)。
const holdTimeout = 5 * time.Second

var errHoldStopped = errors.New("vts: hold is stopped")

// Hold は、VTube Studio で保っている値。Client.HoldParameters で始める。
// 複数のgoroutineから同時に使える。
type Hold struct {
	c       *Client
	ctx     context.Context // Stop で終わる
	cancel  context.CancelFunc
	changed chan struct{} // data が変わった合図
	done    chan struct{}

	mu   sync.Mutex
	data json.RawMessage
	err  error // Set が返す失敗。続いている間は nil
}

// HoldParameters は、値を送り、Hold.Stop を呼ぶまで0.5秒ごとに送り直して保つ。
// ctx は最初の送信だけに使う。その後に期限が来ても、保つことは続く。
//
// 送り直しに失敗したときと、接続が終わったときは、保つことをやめる。Hold.Done と
// Hold.Err で分かる。ほかの Hold は続く。
//
// 応答を待つ間は送り直さない。応答が5秒届かなければ、ErrNoResponse でやめる。
//
// Injection.Add も保てる。送り直しても、足した値は積み重ならない。
//
// 1つの接続で、いくつでも同時に保てる。ただし、同じパラメータを置き換える値を
// 重ねて保つと、後に送ったほうになるので、値が定まらない。
func (c *Client) HoldParameters(ctx context.Context, in Injection) (*Hold, error) {
	data, err := in.encode()
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(holdInterval)
	if _, err := c.request(ctx, injectType, data); err != nil {
		timer.Stop()
		return nil, err
	}
	return c.keep(data, timer)
}

// keep は、data を送り直す係を始める。timer は、最初の送信から数えたもの。
func (c *Client) keep(data json.RawMessage, timer *time.Timer) (*Hold, error) {
	h := &Hold{c: c, changed: make(chan struct{}, 1), done: make(chan struct{}), data: data}
	h.ctx, h.cancel = context.WithCancel(context.Background())

	// Close が待ち始めた後に係を増やさないように、終わっていないことを同じロックの中で
	// 確かめる(Q3)。
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		timer.Stop()
		h.cancel()
		return nil, fmt.Errorf("vts: InjectParameterData: %w", c.err)
	}
	c.wg.Go(func() { h.run(timer) })
	return h, nil
}

func (h *Hold) run(timer *time.Timer) {
	defer close(h.done)
	defer h.cancel()
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-h.changed:
		case <-h.ctx.Done():
		case <-h.c.done:
		}
		// 同時に起きたときは、接続の終わりを Stop より優先する。
		if err := h.c.cause(); err != nil {
			h.end(fmt.Errorf("vts: InjectParameterData: %w", err))
			return
		}
		if h.ctx.Err() != nil {
			h.end(errHoldStopped)
			return
		}
		timer.Reset(holdInterval)
		// 応答を待ってから次に進むので、要求がたまらない(R13.5)。
		err := h.send()
		for errors.Is(err, ErrDisconnected) { // つなぎ直すなら、待って続ける(R18.7)
			if err = h.await(); err != nil {
				break
			}
			timer.Reset(holdInterval)
			err = h.send()
		}
		if err != nil {
			h.end(err)
			return
		}
	}
}

// send は、今の data を送る。
func (h *Hold) send() error {
	ctx, cancel := context.WithTimeout(h.ctx, holdTimeout)
	defer cancel()
	_, err := h.c.request(ctx, injectType, h.latest())
	switch { // 同時に起きても、届いた失敗と接続の終わりは消さない
	case errors.Is(err, context.Canceled):
		return errHoldStopped
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("vts: InjectParameterData: %w", ErrNoResponse)
	}
	return err
}

// await は、つなぎ直しを待つ。つなぎ直さないなら、終わった原因を返す。
func (h *Hold) await() error {
	err := h.c.awaitSession(h.ctx)
	switch {
	case errors.Is(err, context.Canceled):
		return errHoldStopped
	case err != nil:
		return fmt.Errorf("vts: InjectParameterData: %w", err)
	}
	return nil
}

// latest は、今の data を返し、それまでの合図を消す。
func (h *Hold) latest() json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.changed:
	default:
	}
	return h.data
}

func (h *Hold) end(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = err
}

// Set は、保つ内容を丸ごと入れ替え、すぐに送らせる。送り終わるのを待たずに戻るので、
// 毎フレーム呼んでもよい。応答より速く何度も変えると、最後の内容だけが送られる。
//
// NaNか無限大があれば失敗し、前の内容を保ち続ける。終わった後は失敗を返す。
// 送った結果の失敗は、Done と Err で分かる。
func (h *Hold) Set(in Injection) error {
	data, err := in.encode()
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return h.err
	}
	h.data = data
	select {
	case h.changed <- struct{}{}:
	default:
	}
	return nil
}

// Stop は、保つことをやめる。約1秒で、VTube Studio が元の値に戻す。
// 何度呼んでもよい。直前に送り始めていた1件は、届くことがある。
func (h *Hold) Stop() {
	h.cancel()
	<-h.done
}

// Done は、保つことが終わったときに閉じるチャネルを返す。
func (h *Hold) Done() <-chan struct{} { return h.done }

// Err は、保つことが終わった原因を返す。続いている間と、Stop で終わったときは nil。
// 接続が終わったときは ErrDisconnected か ErrClosed、応答が5秒ないときは ErrNoResponse を含む。
func (h *Hold) Err() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err == errHoldStopped {
		return nil
	}
	return h.err
}
