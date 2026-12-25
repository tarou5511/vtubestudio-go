package vts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	reconnectFirst   = time.Second      // 切れてから、つなぎ直すまで(R18.3)
	reconnectRetry   = 5 * time.Second  // 失敗してから、もう一度試すまで(R18.3)
	reconnectTimeout = 10 * time.Second // 1回の、接続から認証まで(R18.4)
	resumeTimeout    = 10 * time.Second // 通知の登録し直しの応答(R18.6)
	stateBuffer      = 16
)

// ConnState は、接続の変化。
type ConnState struct {
	Connected bool
	Err       error // 切れた原因。つながったときは nil
}

// StateChanges は、切れたことと、つなぎ直したことを渡すチャネルを返す。
// Options.Reconnect が真のときだけ使う。最初の接続は入らない。
//
// つながったことは、認証と、通知の登録し直しの後に入る。切れている間の通知は
// 届かないので、ここで今の状態を取り直すとよい。
//
// 読まなくてもよい。16件までためて、それより古いものから捨てる。チャネルは
// 閉じないので、終わりは Done で知る。
func (c *Client) StateChanges() <-chan ConnState { return c.states }

// announce は、変化を StateChanges に入れる。同じ状態は続けて入れない。
// c.mu を持って呼ぶ。
func (c *Client) announce(connected bool, err error) {
	if c.announced == connected {
		return
	}
	c.announced = connected
	// 入れるのはここだけ(c.mu の中)なので、1つ抜けば必ず入る。
	if len(c.states) == cap(c.states) {
		select {
		case <-c.states:
		default:
		}
	}
	c.states <- ConnState{connected, err}
}

// keepConnected は、s が切れるたびにつなぎ直す。Client が終わると戻る。
func (c *Client) keepConnected(s *session) {
	for s != nil {
		// 前の接続の通知が後から混ざらないように、係が終わるのを待つ。
		<-s.gone
		s = c.reconnect()
		if s != nil {
			c.resume(s)
		}
	}
}

// reconnect は、つながるまで試す。Client が終わったら nil を返す。
func (c *Client) reconnect() *session {
	t := time.NewTimer(reconnectFirst)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-c.done:
			return nil
		}
		if s := c.tryConnect(); s != nil {
			return s
		}
		t.Reset(reconnectRetry)
	}
}

// tryConnect は、1回だけつないで認証し、今の接続にする。失敗したら nil を返す。
func (c *Client) tryConnect() *session {
	ctx, cancel := context.WithTimeout(c.life, reconnectTimeout)
	defer cancel()
	s, err := c.open(ctx)
	if err != nil {
		return nil
	}
	c.wg.Go(s.run)

	c.mu.Lock()
	login := c.login
	c.mu.Unlock()
	if login != nil {
		err = login(ctx, s)
	}

	c.mu.Lock()
	if e, ok := errors.AsType[*AuthError](err); ok {
		// 新しいトークンは求めない(R18.5)。以後の要求は「切断」でもある(R6.2)。
		c.finish(fmt.Errorf("%w: %w", ErrDisconnected, e))
	}
	ok := err == nil && c.err == nil && s.err == nil
	if ok {
		c.session = s
		close(c.connected)
		c.connected = make(chan struct{})
	}
	c.mu.Unlock()
	if !ok {
		s.disconnect("reconnection failed")
		<-s.gone
		return nil
	}
	return s
}

// resume は、続いている通知を s に登録し直し、つながったことを知らせる。
func (c *Client) resume(s *session) {
	c.mu.Lock()
	var list []*registration
	for _, r := range c.registrations {
		// 登録がまだ受け付けられていないものは、登録している側に任せる。
		if r.session != nil && r.session != s {
			list = append(list, r)
		}
	}
	c.mu.Unlock()

	var wg sync.WaitGroup
	for _, r := range list {
		wg.Go(func() { r.resume(s) })
	}
	wg.Wait()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == s && c.err == nil {
		c.announce(true, nil)
	}
}

// resume は、登録を s でやり直す。途中で切れたら、次の接続でやり直す。
func (r *registration) resume(s *session) {
	ctx, cancel := context.WithTimeout(context.Background(), resumeTimeout)
	defer cancel()
	select {
	case r.busy <- struct{}{}:
	case <-ctx.Done(): // 解除に応答がない。登録はもう終わっている
		return
	case <-s.done:
		return
	}
	err := r.resend(ctx, s)

	c := r.c
	c.mu.Lock()
	defer c.mu.Unlock()
	<-r.busy
	switch {
	case r.abandoned:
		r.release()
	case err != nil && s.err == nil && !r.ended:
		r.end(err, false)
		r.release()
	}
}

func (r *registration) resend(ctx context.Context, s *session) error {
	r.c.mu.Lock()
	ended := r.ended
	r.c.mu.Unlock()
	if ended {
		return nil
	}
	_, err := s.request(ctx, subscribeType, subscribeRequest{r.name, true, r.config})
	if errors.Is(err, context.DeadlineExceeded) {
		return subscribeError(ErrNoResponse)
	}
	return err
}

// awaitSession は、今の接続ができるまで待つ。
func (c *Client) awaitSession(ctx context.Context) error {
	for {
		c.mu.Lock()
		s, err, connected := c.session, c.err, c.connected
		c.mu.Unlock()
		switch {
		case err != nil:
			return err
		case s != nil:
			return nil
		}
		select {
		case <-connected:
		case <-c.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// lost は、s が切れたことを記録する。すでに終わっていれば false を返す。
//
// 要求の失敗と Client.Err が食い違わないように、つなぎ直さないなら、Client も
// 同じロックの中で終わらせる。
func (c *Client) lost(s *session, cause error) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.err != nil {
		return false
	}
	s.end(cause)
	if c.session != s { // つなぎ直しの途中
		return true
	}
	c.session = nil
	if !c.reconnects {
		c.finish(cause)
		return true
	}
	c.lastLoss = cause
	c.announce(false, fmt.Errorf("vts: %w", cause))
	return true
}
