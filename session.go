package vts

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxMessageSize = 10 << 20         // R2.8
	pingInterval   = 20 * time.Second // R6.7
	pongTimeout    = 20 * time.Second // R6.7
	closeTimeout   = 3 * time.Second  // R6.4 の5秒に余裕を持たせる
)

// session は、1本の接続。切れたら使い終わりで、つなぎ直すときは新しく作る。
type session struct {
	c    *Client
	conn *websocket.Conn
	raw  net.Conn // conn の下の接続。待たずに切るときに使う

	// life は接続の寿命。読み書きには、利用者の ctx ではなくこれを使う。
	// 読み書き中に ctx が中断されると、websocket は接続全体を閉じるため(R2.5)。
	life context.Context
	stop context.CancelFunc

	out  chan []byte   // 書く係に渡す要求
	done chan struct{} // 切断か終了で閉じる
	gone chan struct{} // 3つの係がすべて終わると閉じる

	// 以下は c.mu で守る。
	err     error // 終わった原因。最初の1つだけを残す
	lastID  uint64
	pending map[string]chan response
}

func newSession(c *Client, conn *websocket.Conn, raw net.Conn) *session {
	s := &session{
		c:       c,
		conn:    conn,
		raw:     raw,
		out:     make(chan []byte),
		done:    make(chan struct{}),
		gone:    make(chan struct{}),
		pending: make(map[string]chan response),
	}
	s.life, s.stop = context.WithCancel(context.Background())
	return s
}

// run は、接続の3つの係を動かし、すべて終わるまで待つ。
func (s *session) run() {
	defer close(s.gone)
	var wg sync.WaitGroup
	wg.Go(s.readLoop)
	wg.Go(s.writeLoop)
	wg.Go(s.pingLoop)
	wg.Wait()
}

// end は、終わった原因を記録して done を閉じる。c.mu を持って呼ぶ。
func (s *session) end(cause error) {
	if s.err == nil {
		s.err = cause
		close(s.done)
	}
}

func (s *session) cause() error {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	return s.err
}

// close は、終了の手順を行う。先に end を呼ぶ。
func (s *session) close() {
	// websocket の Close には独自の5秒の待ちが複数あり、中断できない。
	// 下の接続を切ると、どの待ちもすぐに終わる。
	t := time.AfterFunc(closeTimeout, func() { s.raw.Close() })
	defer t.Stop()
	s.conn.Close(websocket.StatusNormalClosure, "")
	s.stop()
}

// disconnect は、終了の手順なしで接続を終わらせる。
// 利用者のコードが websocket の型に頼らないように、原因は文だけを残す。
func (s *session) disconnect(cause string) {
	if s.c.lost(s, fmt.Errorf("%w: %s", ErrDisconnected, s.c.secrets.mask(cause))) {
		s.stop()
		s.raw.Close()
		s.conn.CloseNow()
	}
}

func (s *session) readLoop() {
	for {
		_, b, err := s.conn.Read(s.life)
		if err != nil {
			s.disconnect(err.Error())
			return
		}
		if !s.deliver(b) {
			s.disconnect("received invalid JSON")
			return
		}
	}
}

// sendFailed は、書き込みかpingの失敗を切断として扱う。
// 接続がもう閉じているだけなら、本当の原因は読む係が知っているので任せる(R6.8)。
func (s *session) sendFailed(err error) {
	if !errors.Is(err, net.ErrClosed) {
		s.disconnect(err.Error())
	}
}

func (s *session) writeLoop() {
	for {
		select {
		case b := <-s.out:
			if err := s.conn.Write(s.life, websocket.MessageText, b); err != nil {
				s.sendFailed(err)
				return
			}
		case <-s.done:
			return
		}
	}
}

func (s *session) pingLoop() {
	t := time.NewTicker(pingInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			ctx, cancel := context.WithTimeout(s.life, pongTimeout)
			err := s.conn.Ping(ctx)
			cancel()
			if err != nil {
				s.sendFailed(err)
				return
			}
		case <-s.done:
			return
		}
	}
}
