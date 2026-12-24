// Package vts は、VTube Studio の公開APIをGoから使うための非公式ライブラリ。
//
// Dial でつなぎ、Client.Login で認証する。開発中のため、今できるのは接続、
// 状態の確認、認証だけ。公開する名前は変わることがある。
//
// # エラー
//
// VTube Studio が返したエラーは *APIError で、よく使うものは errors.Is で
// ErrTokenDenied などと比べられる。トークンが無効なときは *AuthError になる。
// 接続が終わった後は、どの操作も ErrDisconnected か ErrClosed を返す。
//
// # 期限
//
// ライブラリは時間切れを決めない。期限のない ctx では、応答か切断まで待つ。
// 相手が黙って消えたときは、最長で約40秒後に切断とみなす。
//
// # トークン
//
// トークンはファイルに書かず、エラーの文にも出さない。保存は利用者が行う。
//
// テストには、VTube Studio の代わりになる vtstest パッケージが使える。
package vts
