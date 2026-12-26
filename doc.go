// Package vts は、VTube Studio の公開APIをGoから使うための非公式ライブラリ。
//
// Dial でつなぎ、Client.Login で認証する。その後、ホットキーの一覧と実行、モデルの
// 切り替えと移動、表情、ArtMeshの色、アイテムの操作、物理演算の上書き、画面効果、
// NDIの設定、パラメータの操作、通知の受け取りができる。版の番号が0で始まる間は、公開する名前や動きが
// 変わることがある。
//
// # ホットキー
//
// 今のモデルでは Client.Hotkeys で調べ、Client.TriggerHotkey で実行する。
// 画面に置いたLive2Dアイテムでは、Client.Items で得た Item を
// Client.ItemHotkeys と Client.TriggerItemHotkey に渡す。ほかのモデルは、
// Client.ModelHotkeys で調べられるが、実行はできない。
//
// # モデル、表情、色
//
// Client.CurrentModel で今のモデルを調べ、Client.LoadModel で切り替え、Client.MoveModel で
// 動かす。切り替えと移動は、終わる前に戻る。読み込みが終わったことは
// Client.SubscribeModelLoaded で分かる。
//
// Client.SetExpression で表情を、Client.TintArtMeshes でArtMeshの色を変える。色は、接続が
// 切れると元に戻る。
//
// モデルの名前は、VTube Studio の返す場所によって大文字と小文字が違うことがある。
// 見分けるにはIDを使う。
//
// # アイテム
//
// [Client.LoadItem] でPCのファイルを、[Client.LoadItemImage] で画像のデータを置き、返された [Item] の
// ID を [Client.MoveItems] や [Client.PinItem] に渡す。置いたアイテムは、接続が切れると消える。
// [ItemOptions] の KeepAfterDisconnect を真にすると残る。[Client.UnloadItems] は、
// [ItemMatch] の IncludeOthers を真にしなければ、自分が置いたものだけを消す。
//
// 利用者が画面で答える [Client.LoadItemImage]、[Client.RequestPermission]、[Client.SelectArtMeshes] は、
// 答えるまで戻らない。ctx を中断しても、画面は残る。
//
// # 物理演算、画面効果、NDI
//
// [Client.OverridePhysics] は、今のモデルの揺れの強さと風を、5秒まで上書きする。続けるには
// [Client.HoldPhysics] を使う。どちらも、終わると利用者の設定に戻る。
//
// [Client.Effects] で画面効果の設定を調べ、[Client.ChangeEffects] で変える。画面効果が無効なら、
// 有効にする。[Client.SetNDI] は、NDIの設定を変える。変えた画面効果とNDIの設定は、
// 接続を閉じても残り、ライブラリは元に戻さない。
//
// # パラメータ
//
// Client.InjectParameters で値を1回送る。約1秒で元に戻るので、保つには
// Client.HoldParameters を使い、返された Hold で値を変え、やめる。
// Client.CreateParameter で自分用のパラメータを作れる。モデルのLive2Dパラメータには
// 直接送れないので、VTube Studio の画面で割り当てる。
//
// Injection.FaceFound や ModelMove.X のように、指定しないことと0を区別する項目はポインタで、
// nil は「指定しない」を示す。new(0.5) や new(false) と書ける。
//
// # 通知
//
// Client.SubscribeModelLoaded や Client.SubscribeHotkeyTriggered などで登録し、
// 返された Subscription の Events から受け取る。同じ種類は、1つの接続で
// 1つだけ登録できる。
//
// # 専用の関数がない機能
//
// Client.Request と Client.SubscribeRaw で、公式の要求と通知を、名前とJSONで使える。
//
// # つなぎ直し
//
// Options.Reconnect を真にすると、切れても、回数の上限なくつなぎ直す。
// つながると、次のことを自動で行う。
//   - 最後に成功した認証を、同じトークンでやり直す。トークンが無効なら、許可の画面を
//     出さずにやめる。Client.Done が閉じ、Client.Err は *AuthError を含む。使い続けるには
//     Dial と Client.Login からやり直す
//   - 続いている通知を、同じ設定で登録し直す
//   - Hold の値を、最後の内容から送り直す
//
// 切れたときに待っていた要求と、つながるまでの要求は、ErrDisconnected で失敗する。
// 二重に実行しないように、自動では送り直さない。切れている間の通知は届かない。
// Client.StateChanges でつながったことを知り、今の状態を取り直す。
//
// Hold は、つながったまま応答が5秒ないと、ErrNoResponse で終わる。通信が途切れて相手が
// 黙って消えたときは、切断と分かるより先にこうなるので、つなぎ直しても再開しない。
// Hold.Done で終わりを知り、Client.HoldParameters か Client.HoldPhysics からやり直す。
//
// Client.TintArtMeshes で付けた色は、付け直さない。変えた画面効果は、切れても残る。
//
// # エラー
//
// VTube Studio が返したエラーは *APIError で、よく使うものは errors.Is で
// ErrTokenDenied や ErrHotkeyNotFound などと比べられる。トークンが無効なときは *AuthError になる。
// 接続が終わった後は、どの操作も ErrDisconnected か ErrClosed を返す。
// ライブラリが自分で送った要求に応答がないときは ErrNoResponse になる。
//
// # 期限
//
// ctx を渡す関数では、ライブラリは時間切れを決めない。期限のない ctx では、応答か
// 切断まで待つ。
// 相手が黙って消えたときは、最長で約40秒後に切断とみなす。
//
// # トークン
//
// トークンはファイルに書かず、エラーの文にも出さない。保存は利用者が行う。
//
// テストには、VTube Studio の代わりになる vtstest パッケージが使える。
package vts
