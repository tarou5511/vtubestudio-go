package vts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// VTube Studio が返すエラーのうち、よく使うもの。errors.Is で見分ける。
// ほかの番号は、errors.As で *APIError を取り出して ID を見る。
var (
	// ErrAPIDisabled は、VTube Studio の設定でAPIが無効になっていることを示す(1番)。
	ErrAPIDisabled = errors.New("vts: API access is disabled in VTube Studio")
	// ErrNotAuthenticated は、認証の前に、認証が必要な要求を送ったことを示す(8番)。
	ErrNotAuthenticated = errors.New("vts: not authenticated")
	// ErrPermissionRequired は、要求に必要な許可がないことを示す(9番)。
	ErrPermissionRequired = errors.New("vts: permission required")
	// ErrTokenDenied は、VTube Studio の画面で利用を拒否されたことを示す(50番)。
	// 認証した後に許可を取り消されたときも、どの要求でもこれが返る。
	ErrTokenDenied = errors.New("vts: token request denied by the user")
	// ErrTokenPending は、別の許可の画面が開いたままであることを示す(51番)。
	ErrTokenPending = errors.New("vts: another token request is waiting for the user")
)

// APIError は、VTube Studio が返したエラー。
type APIError struct {
	ID      int    // 公式の ErrorID
	Message string // VTube Studio の説明文
}

func (e *APIError) Error() string {
	return fmt.Sprintf("VTube Studio error %d: %s", e.ID, e.Message)
}

// Is は、番号に対応する ErrAPIDisabled などと一致するかを返す(R5.2)。
func (e *APIError) Is(target error) bool {
	switch e.ID {
	case 1:
		return target == ErrAPIDisabled
	case 8:
		return target == ErrNotAuthenticated
	case 9:
		return target == ErrPermissionRequired
	case 50:
		return target == ErrTokenDenied
	case 51:
		return target == ErrTokenPending
	}
	return false
}

var (
	// ErrUnexpectedResponse は、応答の種類や項目が、公式の決まりと違うことを示す。
	ErrUnexpectedResponse = errors.New("unexpected response")
	// ErrDisconnected は、接続が切れたことを示す。使い続けるには Dial からやり直す。
	ErrDisconnected = errors.New("disconnected")
	// ErrClosed は、Client.Close で閉じた後であることを示す。
	ErrClosed = errors.New("client closed")
)

// AuthError は、トークンが無効で認証できなかったことを示す。
type AuthError struct {
	Reason string // VTube Studio が示した理由
}

func (e *AuthError) Error() string { return "not authenticated: " + e.Reason }

// secrets は、接続で使ったトークンを覚え、文から取り除く(Q1)。
//
// トークンは関数の中に閉じ込める。フィールドに置くと、利用者が Client を %s などで
// 表示したときに、ポインタの先でも出てしまう。
type secrets struct {
	add  func(token string)
	mask func(text string) string
}

func newSecrets() secrets {
	var mu sync.Mutex
	var tokens []string
	return secrets{
		add: func(token string) {
			mu.Lock()
			defer mu.Unlock()
			if token != "" && !slices.Contains(tokens, token) {
				tokens = append(tokens, token)
				// 一方が他方の一部でも残りが出ないように、長いものから置き換える。
				slices.SortFunc(tokens, func(a, b string) int { return len(b) - len(a) })
			}
		},
		mask: func(text string) string {
			mu.Lock()
			defer mu.Unlock()
			for _, t := range tokens {
				text = strings.ReplaceAll(text, t, "[token]")
			}
			return text
		},
	}
}
