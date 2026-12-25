package vts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Plugin は、VTube Studio の許可の画面に出る、プラグインの情報。
// 認証には、トークンを求めたときと同じ名前を使う。
type Plugin struct {
	Name      string // 3〜32文字
	Developer string // 3〜32文字
	Icon      []byte // PNGかJPGの中身。128x128ピクセル。なくてもよい
}

type tokenRequest struct {
	Name      string `json:"pluginName"`
	Developer string `json:"pluginDeveloper"`
	Icon      []byte `json:"pluginIcon,omitempty"` // []byte は Base64 になる
}

type authRequest struct {
	Name      string `json:"pluginName"`
	Developer string `json:"pluginDeveloper"`
	Token     string `json:"authenticationToken"`
}

// RequestToken は、新しい認証トークンを求める。トークンは保存して使い回せる。
//
// VTube Studio に許可の画面が出て、人が答えるまで戻らない。ctx に期限を付ける
// なら、画面を読む時間を見込む。拒否されると ErrTokenDenied を含むエラーを返す。
//
// 続けて認証するなら Login が使える。
func (c *Client) RequestToken(ctx context.Context, p Plugin) (string, error) {
	b, err := c.request(ctx, "AuthenticationTokenRequest", tokenRequest{p.Name, p.Developer, p.Icon})
	if err != nil {
		return "", err
	}
	var data struct {
		Token string `json:"authenticationToken"`
	}
	if json.Unmarshal(b, &data) != nil || data.Token == "" {
		return "", invalidFields("AuthenticationToken")
	}
	c.secrets.add(data.Token)
	return data.Token, nil
}

// Authenticate は、トークンでこの接続を認証する。接続するたびに必要。
//
// トークンが無効なら *AuthError を返す。新しいトークンは求めず、接続も切らない。
//
// Options.Reconnect が真なら、つなぎ直したときに、最後に成功した認証をやり直す。
func (c *Client) Authenticate(ctx context.Context, p Plugin, token string) error {
	c.secrets.add(token)
	s, err := c.current()
	if err != nil {
		return fmt.Errorf("vts: Authentication: %w", err)
	}
	r := authRequest{p.Name, p.Developer, token}
	if err := s.authenticate(ctx, r); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.login = func(ctx context.Context, s *session) error { return s.authenticate(ctx, r) }
	return nil
}

func (s *session) authenticate(ctx context.Context, r authRequest) error {
	b, err := s.request(ctx, "AuthenticationRequest", r)
	if err != nil {
		return err
	}
	var data struct {
		Authenticated *bool  `json:"authenticated"`
		Reason        string `json:"reason"`
	}
	if json.Unmarshal(b, &data) != nil || data.Authenticated == nil {
		return invalidFields("Authentication")
	}
	if !*data.Authenticated {
		return fmt.Errorf("vts: Authentication: %w", &AuthError{Reason: s.c.secrets.mask(data.Reason)})
	}
	return nil
}

// Login は、保存済みのトークン saved で認証する。saved が空か無効なら、新しい
// トークンを1回だけ求めて認証する。そのときは許可の画面が出て、人が答えるまで
// 戻らない。
//
// 戻り値は、次に使うべきトークン。失敗しても、新しいトークンを受け取っていれば
// それを、いなければ saved を返す。エラーを見る前に保存する。
//
//	token, err := c.Login(ctx, plugin, saved)
//	if token != saved {
//		save(token)
//	}
//	if err != nil {
//		return err
//	}
func (c *Client) Login(ctx context.Context, p Plugin, saved string) (string, error) {
	if saved != "" {
		err := c.Authenticate(ctx, p, saved)
		// 無効と分かったときだけ取り直す。通信の失敗で許可の画面を出さない(R4.9)。
		if _, invalid := errors.AsType[*AuthError](err); !invalid {
			return saved, err
		}
	}
	token, err := c.RequestToken(ctx, p)
	if err != nil {
		return saved, err
	}
	return token, c.Authenticate(ctx, p, token)
}
