// Package vts は、VTube Studio の公開APIをGoから使うための非公式ライブラリ。
//
// Dial でつなぎ、Client.Login で認証する。その後、ホットキーの一覧と実行、
// モデルとアイテムの一覧ができる。開発中のため、公開する名前は変わることがある。
//
// # ホットキー
//
// 今のモデルでは Client.Hotkeys で調べ、Client.TriggerHotkey で実行する。
// 画面に置いたLive2Dアイテムでは、Client.Items で得た Item を
// Client.ItemHotkeys と Client.TriggerItemHotkey に渡す。ほかのモデルは、
// Client.ModelHotkeys で調べられるが、実行はできない。
//
// # エラー
//
// VTube Studio が返したエラーは *APIError で、よく使うものは errors.Is で
// ErrTokenDenied や ErrHotkeyNotFound などと比べられる。トークンが無効なときは *AuthError になる。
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
