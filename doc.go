// Package vts は、VTube Studio の公開APIをGoから使うための非公式ライブラリ。
//
// Dial でつなぎ、Client.Login で認証する。その後、ホットキーの一覧と実行、
// モデルとアイテムの一覧、パラメータの操作ができる。開発中のため、公開する名前は変わることがある。
//
// # ホットキー
//
// 今のモデルでは Client.Hotkeys で調べ、Client.TriggerHotkey で実行する。
// 画面に置いたLive2Dアイテムでは、Client.Items で得た Item を
// Client.ItemHotkeys と Client.TriggerItemHotkey に渡す。ほかのモデルは、
// Client.ModelHotkeys で調べられるが、実行はできない。
//
// # パラメータ
//
// Client.InjectParameters で値を1回送る。約1秒で元に戻るので、保つには
// Client.HoldParameters を使い、返された Hold で値を変え、やめる。
// Client.CreateParameter で自分用のパラメータを作れる。モデルのLive2Dパラメータには
// 直接送れないので、VTube Studio の画面で割り当てる。
//
// 値の Weight と FaceFound はポインタで、nil は「指定しない」を示す。
// Go 1.26からは new(0.5) や new(false) と書ける。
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
