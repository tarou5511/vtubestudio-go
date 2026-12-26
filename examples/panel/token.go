package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// tokenStore は、トークンを1つ保存するファイル。path が空なら、何も保存しない。
type tokenStore struct {
	path string
	err  error // 保存する場所が分からない理由
}

// userTokenStore は、利用者ごとの設定のフォルダに保存する。
func userTokenStore() tokenStore {
	dir, err := os.UserConfigDir()
	if err != nil {
		return tokenStore{err: err}
	}
	return tokenStore{path: filepath.Join(dir, "vtubestudio-go-panel", "token")}
}

// load は、保存していなければ空を返す。
func (s tokenStore) load() (string, error) {
	if s.path == "" {
		return "", s.err
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// save は、一時ファイルに書いてから置き換える。途中で落ちても、壊れたファイルを残さない。
func (s tokenStore) save(token string) error {
	if s.path == "" {
		return s.err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "token-*") // 権限は0600になる
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // 置き換えた後は、もうない
	_, err = f.WriteString(token + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
