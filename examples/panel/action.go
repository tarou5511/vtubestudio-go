package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"image/color"

	vts "github.com/tarou5511/vtubestudio-go"
)

// ここにある操作は、画面から頼まれたときに1回だけ行う。失敗しても、やり直さない(R36.8)。

var errNotReady = errors.New("VTube Studioにつながっていません")

// use は、操作できる間なら、期限を付けて f を呼ぶ。what は、失敗の文に入れる。
func (a *app) use(ctx context.Context, what string, f func(context.Context, *vts.Client) error) error {
	a.mu.Lock()
	c, phase := a.client, a.state.Phase
	a.mu.Unlock()
	err := errNotReady
	if c != nil && phase == phaseReady {
		err = a.within(ctx, func(ctx context.Context) error { return f(ctx, c) })
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, vts.ErrDisconnected), errors.Is(err, vts.ErrNoResponse):
		// 返事がないだけで、実行されたかもしれない。押し直すと2回になることがある。
		return fmt.Errorf("%s: %s。届いていることもあるので、モデルを確かめてください", what, describe(err))
	}
	return fmt.Errorf("%s: %s", what, describe(err))
}

func (a *app) askPermission() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Phase != phaseRefused {
		return errors.New("今は、許可を求められません")
	}
	notify(a.ask)
	return nil
}

func (a *app) triggerHotkey(ctx context.Context, id string) error {
	return a.use(ctx, "ホットキーを実行できませんでした", func(ctx context.Context, c *vts.Client) error {
		_, err := c.TriggerHotkey(ctx, id)
		return err
	})
}

// setExpression は、表情を使うか、やめるかを決める。
//
// TriggerHotkey は切り替えるだけなので、画面に出ている状態と逆になりうる。決まった状態にするため、
// SetExpression を使う。ただし、ホットキーのない表情を使うと、利用者は VTube Studio の画面で
// 戻せないことがある。この操作盤では、もう一度押せば戻せる。
func (a *app) setExpression(ctx context.Context, file string, on bool) error {
	return a.use(ctx, "表情を切り替えられませんでした", func(ctx context.Context, c *vts.Client) error {
		err := c.SetExpression(ctx, vts.ExpressionChange{File: file, Active: on})
		notify(a.changed) // 返事がなくても、変わったかもしれない
		return err
	})
}

// tint は、モデル全体に #rrggbb の色を付ける。空なら、白を付けて元に戻す。
func (a *app) tint(ctx context.Context, code string) error {
	rgb := []byte{255, 255, 255}
	if code != "" {
		var err error
		if rgb, err = hex.DecodeString(code[1:]); err != nil || len(rgb) != 3 || code[0] != '#' {
			return errors.New("色を変えられませんでした: #rrggbb の形で指定してください")
		}
	}
	return a.use(ctx, "色を変えられませんでした", func(ctx context.Context, c *vts.Client) error {
		_, err := c.TintArtMeshes(ctx, vts.Tint{Color: color.NRGBA{rgb[0], rgb[1], rgb[2], 255}}, vts.ArtMeshMatch{All: true})
		if err == nil {
			a.update(func(s *state) { s.Color = code })
		}
		return err
	})
}

// setWind は、風を保ち始めるか、強さを変えるか、やめる。
func (a *app) setWind(ctx context.Context, on bool, strength int) error {
	if on && (strength < 0 || strength > 100) {
		return errors.New("風を変えられませんでした: 強さは0〜100です")
	}
	ctx, cancel := context.WithTimeout(ctx, a.limit)
	defer cancel()
	select {
	case a.windLock <- struct{}{}:
		defer func() { <-a.windLock }()
	case <-ctx.Done():
		return errors.New("風を変えられませんでした: " + describe(ctx.Err()))
	}
	if !on {
		if a.hold != nil {
			a.hold.Stop()
			a.hold = nil
		}
		a.update(func(s *state) { s.Wind.On, s.Wind.Stopped = false, "" })
		return nil
	}
	return a.use(ctx, "風を変えられませんでした", func(ctx context.Context, c *vts.Client) error {
		o := vts.PhysicsOverride{Wind: &strength}
		if a.hold != nil {
			if err := a.hold.Set(o); err != nil {
				return err
			}
		} else {
			// 利用者が物理演算を無効にしても、通知はなく、上書きも失敗しない。始める前に確かめる。
			physics, err := c.Physics(ctx)
			if err != nil {
				return err
			}
			reason := windUnavailable(physics)
			a.update(func(s *state) { s.Wind.Unavailable = reason })
			if reason != "" {
				return errors.New(reason)
			}
			if a.hold, err = c.HoldPhysics(ctx, o); err != nil {
				a.hold = nil
				return err
			}
			hold := a.hold
			a.watchers.Go(func() { a.watchWind(hold) })
		}
		a.update(func(s *state) { s.Wind.On, s.Wind.Strength, s.Wind.Stopped = true, strength, "" })
		return nil
	})
}

// watchWind は、頼まれていないのに風が終わったら、理由を示す(R36.7)。
func (a *app) watchWind(hold *vts.Hold[vts.PhysicsOverride]) {
	<-hold.Done()
	a.windLock <- struct{}{}
	defer func() { <-a.windLock }()
	if a.hold != hold {
		return
	}
	a.hold = nil
	if errors.Is(hold.Err(), vts.ErrTokenDenied) {
		notify(a.revoked)
	}
	a.update(func(s *state) { s.Wind.On, s.Wind.Stopped = false, "風が止まりました: "+describe(hold.Err()) })
}

// windUnavailable は、風を使えない理由を返す。使えるなら空。
func windUnavailable(p vts.Physics) string {
	switch {
	case !p.ModelLoaded:
		return "モデルが読み込まれていません"
	case !p.Available:
		return "このモデルには、使える物理演算がありません"
	case !p.Enabled:
		return "VTube Studioで、このモデルの物理演算が無効になっています"
	}
	return ""
}
