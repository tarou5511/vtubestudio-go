# 設計: VTube Studio クライアント

- 版: 0.10
- 状態: 合意済み(2026-12-25)
- 対応する要件: 0.6

## 使う側のコード

```go
c, err := vts.Dial(ctx, nil) // ws://localhost:8001
if err != nil {
	return err
}
defer c.Close()

plugin := vts.Plugin{Name: "My Plugin", Developer: "My Name"}
token, err := c.Login(ctx, plugin, saved)
if token != saved {
	save(token) // 保存先は利用者が決める
}
if err != nil {
	return err
}
state, err := c.APIState(ctx)
```

`Login` は、失敗したときも「次に使うべきトークン」を返す。上の順番で書けば、新しいトークンを失わず、通信の失敗で保存済みのトークンを消すこともない。

ホットキー(段階2):

```go
// 今のモデル
list, err := c.Hotkeys(ctx)
for _, h := range list.Hotkeys {
	fmt.Println(h.Name, h.Type)
}
_, err = c.TriggerHotkey(ctx, "Smile") // IDでも名前でもよい

// 他のモデル(一覧だけ)
models, err := c.Models(ctx)
list, err = c.ModelHotkeys(ctx, models[0].ID)

// 画面に置いたLive2Dアイテム
items, err := c.Items(ctx)
for _, it := range items {
	if it.Type == "Live2D" {
		list, err = c.ItemHotkeys(ctx, it)
		_, err = c.TriggerItemHotkey(ctx, it, list.Hotkeys[0].ID)
	}
}
```

一覧はファイル名、実行は置いたアイテムのIDで指定する決まりなので、アイテムは `Item` のまま渡す。利用者が2つを取り違えることがない。

パラメータ(段階3):

```go
// 1回だけ送る。約1秒で元に戻る
err := c.InjectParameters(ctx, vts.Injection{Values: []vts.ParameterValue{
	{Name: "FaceAngleX", Value: 12.3},
	{Name: "MouthOpen", Value: 0.7, Weight: new(0.5)}, // 顔の追跡と半分ずつ混ぜる
}})

// やめるまで値を保つ
hold, err := c.HoldParameters(ctx, vts.Injection{Values: values})
if err != nil {
	return err
}
defer hold.Stop()
err = hold.Set(vts.Injection{Values: newValues}) // すぐに戻る。毎フレーム呼んでもよい

<-hold.Done() // やめたか、続けられなくなった
if err := hold.Err(); err != nil {
	log.Print(err) // 自分で Stop したときは nil
}

// 自分用のパラメータを作る。モデルへの割り当ては、利用者がVTube Studioで行う
err = c.CreateParameter(ctx, vts.CustomParameter{Name: "HeartRate", Min: 40, Max: 200, Default: 60})
```

## 公開する名前

### パッケージ `vts`

| 名前 | 役割 | 要件 |
|---|---|---|
| `Dial(ctx, *Options) (*Client, error)` | 接続する。`nil` は初期設定 | R1 |
| `Options{URL string}` | 接続先。空なら `ws://localhost:8001` | R1.1, R1.2 |
| `(*Client) APIState(ctx) (APIState, error)` | 状態を確認する | R3 |
| `APIState{Active bool, Version string, Authenticated bool}` | 確認の結果 | R3.1 |
| `Plugin{Name, Developer string, Icon []byte}` | プラグインの名前とアイコン(PNGかJPGの中身) | R4.1, R4.2, R4.3 |
| `(*Client) RequestToken(ctx, Plugin) (string, error)` | トークンを求める | R4.1 |
| `(*Client) Authenticate(ctx, Plugin, token string) error` | 認証だけを行う | R4.4, R4.5, R4.6 |
| `(*Client) Login(ctx, Plugin, saved string) (string, error)` | まとめて認証 | R4.7, R4.8, R4.9, R4.10 |
| `(*Client) Hotkeys(ctx) (HotkeyList, error)` | 今のモデルのホットキー | R8.1, R8.3 |
| `(*Client) ModelHotkeys(ctx, modelID string) (HotkeyList, error)` | 指定したモデルのホットキー | R8.8 |
| `(*Client) ItemHotkeys(ctx, Item) (HotkeyList, error)` | Live2Dアイテムのホットキー。`FileName` を使う | R8.9 |
| `HotkeyList{ModelLoaded bool, ModelName, ModelID string, Hotkeys []Hotkey}` | 一覧の結果 | R8.2, R8.3 |
| `Hotkey{ID, Name, Type, Description, File string, Button int}` | `Button` は1〜8。割り当てがなければ0 | R8.2, R8.4, R8.5 |
| `(*Client) TriggerHotkey(ctx, hotkey string) (string, error)` | 今のモデルで実行する。IDか名前を渡し、実行されたIDを受け取る | R9.1, R9.2 |
| `(*Client) TriggerItemHotkey(ctx, Item, hotkey string) (string, error)` | アイテムで実行する。`Item` の `ID` を使う | R9.5 |
| `(*Client) Models(ctx) ([]Model, error)` | 使えるモデルの一覧 | R10.1, R10.2 |
| `Model{ID, Name string, Loaded bool}` | モデル | R10.1 |
| `(*Client) Items(ctx) ([]Item, error)` | 画面に置いたアイテムの一覧 | R11.1, R11.2 |
| `Item{ID, FileName, Type string}` | 置いたアイテム。種類は `Live2D`、`PNG` など | R11.1, R11.3 |
| `(*Client) InjectParameters(ctx, Injection) error` | 1回だけ送る | R12.1, R12.6 |
| `Injection{Values []ParameterValue, Add bool, FaceFound *bool}` | 送る内容。`Add` が真なら `add`、偽なら `set`。`FaceFound` が `nil` なら送らない | R12.1, R12.3, R12.4 |
| `ParameterValue{Name string, Value float64, Weight *float64}` | 1つの値。`Weight` が `nil` なら送らない | R12.1, R12.2 |
| `(*Client) HoldParameters(ctx, Injection) (*Hold, error)` | 値を保ち始める。`ctx` は最初の送信だけに使う | R13.1, R13.9 |
| `(*Hold) Set(Injection) error` | 保つ内容を丸ごと入れ替える | R13.3, R13.4, R13.10 |
| `(*Hold) Stop()` | やめる。何度呼んでもよい | R13.6 |
| `(*Hold) Done() <-chan struct{}`、`(*Hold) Err() error` | やめたことと、その原因 | R13.7, R13.8 |
| `(*Client) CreateParameter(ctx, CustomParameter) error` | カスタムパラメータを作る | R14.1 |
| `CustomParameter{Name, Explanation string, Min, Max, Default float64}` | 作る内容。`Explanation` が空なら送らない | R14.1, R14.2 |
| `(*Client) DeleteParameter(ctx, name string) error` | カスタムパラメータを消す | R14.3 |
| `(*Client) Parameters(ctx) (ParameterList, error)` | パラメータの一覧 | R15.1 |
| `ParameterList{Default, Custom []Parameter}`、`Parameter{Name, AddedBy string, Value, Min, Max, Default float64}` | 一覧の結果 | R15.1 |
| `(*Client) Close() error` | 閉じる。いつも `nil` を返す | R6.3, R6.4, R6.5 |
| `(*Client) Done() <-chan struct{}` | 切断か終了で閉じるチャネル | R6.8 |
| `(*Client) Err() error` | 切断か終了の原因。接続中は `nil` | R6.8 |

### 失敗の種類

| 名前 | 意味 | 要件 |
|---|---|---|
| `*APIError{ID int, Message string}` | VTube Studioが返したエラー | R5.1, R5.3 |
| `ErrAPIDisabled`(1)、`ErrNotAuthenticated`(8)、`ErrPermissionRequired`(9)、`ErrTokenDenied`(50)、`ErrTokenPending`(51) | `errors.Is` で見分ける。`*APIError` の `Is` が番号と対応付ける | R5.2 |
| `ErrModelNotFound`(150、152)、`ErrHotkeyQueueFull`(200)、`ErrNoModelLoaded`(201)、`ErrHotkeyNotFound`(202)、`ErrHotkeyCooldown`(203)、`ErrHotkeyUnavailable`(205)、`ErrItemNotFound`(207)、`ErrHotkeyUnsupported`(208) | 同じく `errors.Is` で見分ける。公式の一覧では152番だが、実機は150番を返すので、両方を対応付ける | R5.5 |
| `ErrParameterNotFound`(401、453)、`ErrParameterOwned`(352、402)、`ErrParameterInUse`(454) | 同じく `errors.Is` で見分ける | R5.6 |
| `*AuthError{Reason string}` | `authenticated: false` | R4.5 |
| `ErrUnexpectedResponse` | 応答の形が違う | R5.4 |
| `ErrDisconnected` | 接続が切れた | R6.1, R6.2 |
| `ErrClosed` | 利用者が閉じた | R6.3, R6.6 |
| `context.Canceled`、`context.DeadlineExceeded` | 中断、期限切れ。`%w` で包む | R1.5, R2.5 |

### パッケージ `vtstest`

| 名前 | 役割 | 要件 |
|---|---|---|
| `NewServer() *Server` | 空いているポートで始める。`httptest` と同じ使い方 | R7.1 |
| `Server.URL` | `Options.URL` に渡す接続先 | R7.1 |
| `(*Server) Fail(messageType string, id int)` | その種類の要求に `APIError` を返す | R7.2, R7.4 |
| `(*Server) Silence(messageType string)` | その種類の要求に応答しない | R7.2, R7.6 |
| `(*Server) Reset(messageType string)` | 普通の応答に戻す | R7.2 |
| `(*Server) SetModels(...Model)` | モデルを入れ替える。`Loaded` の最初の1つが今のモデル。なければ「読み込まれていない」 | R7.7, R7.8, R7.12 |
| `(*Server) SetItems(...Item)` | 置いたアイテムを入れ替える | R7.7, R7.13 |
| `Model{ID, Name string, Loaded bool, Hotkeys []Hotkey}`、`Item{ID, FileName, Type string, Hotkeys []Hotkey}`、`Hotkey{ID, Name, Type, Description, File string, Button int}` | 指定する中身。項目の意味は `vts` と同じ | R7.7 |
| `(*Server) Triggered() []Trigger` | 実行したホットキーを、順にすべて返す | R7.11 |
| `Trigger{ItemID, HotkeyID string}` | `ItemID` が空なら、今のモデル | R7.11 |
| `(*Server) SetParameters(...Parameter)` | 最初からあるパラメータを入れ替える。初めはない | R7.14 |
| `Parameter{Name string, Value, Min, Max, Default float64}` | 最初からあるパラメータ | R7.14 |
| `(*Server) Injected() []Injection` | 受け取った送信を、順にすべて返す。失敗したものは含まない | R7.15, R7.16 |
| `Injection{Values []ParameterValue, Add bool, FaceFound *bool}`、`ParameterValue{Name string, Value float64, Weight *float64}` | 受け取った内容。項目の意味は `vts` と同じ | R7.16 |
| `(*Server) Disconnect()` | 今ある接続を切る。新しい接続は受ける | R7.5 |
| `(*Server) Close()` | 終わる | R7.1 |

許可の結果は、初めは「許可」。拒否は `Fail("AuthenticationTokenRequest", 50)`、返事をしない場合は `Silence("AuthenticationTokenRequest")` で指定する(R7.2)。

発行したトークンはサーバーごとに覚え、それ以外には `authenticated: false` を返す(R7.3)。`apiName` と `apiVersion` の誤りには3番と4番を返す。`messageType` がないか知らない種類なら、認証前は8番、認証後は6番と7番を返す。認証の要求にトークン、名前、開発者名がないか空なら、100、101、102番を返す。名前の長さの検査や、名前とトークンの組の照合は、公式の動きが未確認なので作らない。

段階2の要求は、認証していなければ8番を返す(R7.10)。`Fail` と `Silence` の指定は、認証の確認より優先する(R7.4, R7.6)。`Disconnect` が戻った後は、切った接続の要求を実行しない。ホットキーは、IDか名前(大文字と小文字を区別しない)が合う最初の1つを実行し、なければ202番を返す(R7.9)。名前が空のものはIDでだけ選べる。順番待ちや間隔の制限は再現せず、`Fail` で指定する。指定にないモデルのIDかファイル名での一覧には150番、置いていないアイテムでの実行には207番を返す(R7.12, R7.13)。アイテムのホットキーは、種類が `Live2D` のものだけで使える。アイテムの一覧では、実機と同じく `modelLoaded` を `false`、`modelID` をファイル名にする。

段階3の要求も、認証していなければ8番を返す(R7.17)。送信は、値が1つもなければ450番、ないパラメータが1つでもあれば453番を返す(R7.15)。作成と削除では、最初からあるものに354番と403番、ないものの削除に401番を返す。名前や値の範囲の検査、他のプラグインとの取り合い、1秒で元に戻る動きは再現せず、一覧の値は送信で変わらない。必要なら `Fail` で指定する。

`vtstest` は `vts` を使わず、JSONを直接書く。同じ誤りを両方に入れないためで、`vts` のテストからも循環なしで使える。

## ファイル

| ファイル | 中身 |
|---|---|
| `client.go` | `Options`、`Dial`、`Client`、終了の処理、3つのgoroutine |
| `request.go` | 要求と応答の形、応答の対応付け |
| `state.go` | `APIState` |
| `auth.go` | `Plugin`、`RequestToken`、`Authenticate`、`Login` |
| `hotkey.go` | ホットキーの一覧と実行 |
| `model.go`、`item.go` | モデルの一覧、置いたアイテムの一覧 |
| `parameter.go` | パラメータの送信、一覧、作成と削除 |
| `hold.go` | `Hold` |
| `errors.go` | 失敗の種類、トークンを伏せる処理 |
| `vtstest/server.go` | 偽のサーバーの接続、認証、失敗の指定 |
| `vtstest/scene.go` | 偽のサーバーのモデル、アイテム、ホットキー |
| `vtstest/parameter.go` | 偽のサーバーのパラメータ |

## 接続(R1)

1. URLを読み、`ws` か `wss` でホストがあることを確かめる。違えば通信しない(R1.3)。失敗の文に、受け取ったURLを載せない(パスワードが入りうるため)
2. `websocket.Dial` に利用者の `ctx` を渡す。再試行はしない(R1.4)
3. 失敗したら、`ctx` が終わっていれば中断か期限切れとして返す(R1.5)。それ以外は、パスワードを伏せた接続先と原因を添える
4. 相手から返事を1つも受け取れなかったときは、期限切れも含めて、起動、ポート、「Allow Plugin API access」を確かめるよう文に足す(R1.6)。相手がいないときの失敗は、拒否、応答なし、つながった後の切断と、環境によって違うため。利用者が中断したときは足さない
5. 成功したら受信の上限を10MiBにし(R2.8)、goroutineを始める

IPv4とIPv6の両方を試す動き(R1.7)は、標準の `net.Dialer` が持つ。自分では作らない。

## goroutine(Q2、Q3)

| 名前 | 始める所 | 仕事 | 終わる条件 |
|---|---|---|---|
| 読む係 | `Dial` | 応答を読み、待っている要求に渡す | 読み取りの失敗。必ず接続の終了処理を呼ぶ |
| 書く係 | `Dial` | 要求を1つずつ書く | `Done` が閉じる、書き込みの失敗 |
| ping係 | `Dial` | 20秒ごとにpingを送る(R6.7) | `Done` が閉じる、pingの失敗 |
| 保つ係 | `HoldParameters`(1回につき1つ) | 値を送り直す(R13.2) | `Stop`、送信の失敗、`Done` が閉じる |

- 上の3つは、接続の寿命を表す `context`(以下「寿命」)を使う。**利用者の `ctx` は渡さない。** `coder/websocket` は、読み書き中に `context` が中断されると接続全体を閉じるため(R2.5)
- 応答の受け渡しには、要求ごとに容量1のチャネルを使う。待つ側がいなくなっても、読む係は止まらない

## 1つの要求の流れ(R2)

1. すでに `Done` が閉じているか `ctx` が終わっていれば、送らずに失敗を返す(R6.2, R6.6)
2. `requestID` を決める。接続ごとの連番を10進の文字にする(R2.1)。待ち行列に登録する
3. JSONを書く係に渡す。渡す前に `ctx` が終わるか `Done` が閉じれば、送らずに抜ける。渡した後に中断した要求は、VTube Studioに届くことがある
4. 応答、`Done`、`ctx` のどれかを待つ。同時に起きたら、応答、`Done`、`ctx` の順に優先する
5. どの抜け方でも、待ち行列から消す。遅れて届いた応答は捨てられる(R2.4)

期限のない `ctx` では、応答か切断まで待つ(R2.6)。このことと、許可の画面には人が答えることを、`RequestToken` と `Login` の説明に書く。

### 受け取ったメッセージ

| 受け取ったもの | 動き | 要件 |
|---|---|---|
| JSONとして読めない | 切断として終了 | R2.7 |
| 10MiBを超えた | 切断として終了 | R2.8 |
| 待っていない `requestID`、`requestID` がない | 捨てる | R2.4 |
| `messageType` が `APIError` で `errorID` がある | `*APIError` を返す | R5.1, R5.3 |
| `messageType` が、要求名の `Request` を `Response` に変えたもの | `data` を読んで返す | R2.2 |
| それ以外 | `ErrUnexpectedResponse` | R5.4 |

`data` は、必要な項目をポインタで受け、`nil` なら `ErrUnexpectedResponse` にする(R5.4)。必要な項目は次のとおり。知らない項目は無視する(R2.3)。

- 状態: `active`、`vTubeStudioVersion`、`currentSessionAuthenticated`
- トークン: `authenticationToken`(空の文字も「ない」とみなす)
- 認証: `authenticated`。`reason` はなくてもよい
- エラー: `errorID`。`message` はなくてもよい
- ホットキーの一覧: `modelLoaded`、`availableHotkeys`、1件ごとの `hotkeyID`(R8.6)。他はなければ空か0(R8.7)
- ホットキーの実行: `hotkeyID`
- モデルの一覧: `availableModels`、1件ごとの `modelID` と `modelLoaded`(R10.3)
- アイテムの一覧: `itemInstancesInScene`、1件ごとの `instanceID` と `fileName`(R11.4)

- パラメータの一覧: `defaultParameters`、`customParameters`、1件ごとの `name` と `value`(R15.2)。他はなければ空か0
- パラメータの送信、作成、削除: なし。成功の応答の種類だけを確かめる

一覧の項目は「ない」ときだけ失敗にし、空の文字は通す。1件のために一覧全体を使えなくしないため。

## ホットキー(R8〜R11)

どれも、上の「1つの要求の流れ」をそのまま使う。goroutineや状態は増えない。

| 関数 | 送る `messageType` | 送る `data` |
|---|---|---|
| `Hotkeys` | `HotkeysInCurrentModelRequest` | なし |
| `ModelHotkeys` | 同上 | `modelID` だけ |
| `ItemHotkeys` | 同上 | `live2DItemFileName` だけ |
| `TriggerHotkey` | `HotkeyTriggerRequest` | `hotkeyID` だけ |
| `TriggerItemHotkey` | 同上 | `hotkeyID` と `itemInstanceID` |
| `Models` | `AvailableModelsRequest` | なし |
| `Items` | `ItemListRequest` | `includeItemInstancesInScene` だけ `true`。`includeAvailableItemFiles` と `includeAvailableSpots` は `false`(R11.5) |

- 対象ごとに関数を分けたので、モデルとアイテムの両方は指定できない(R8.10)
- 対象のIDかファイル名が空なら、送る前に失敗を返す(R8.11, R9.6)。公式では、空は「今のモデル」の意味になるため
- `hotkey` は、空でもそのまま送る(R9.2)
- 送り直しも、間隔の調整もしない(R9.3, R9.4)。送った後に中断した場合は、実行されることがある。このことを `TriggerHotkey` の説明に書く
- `onScreenButtonID` が -1 か、ないときは、`Button` を0にする(R8.4)

## 値を保つ(R13)

**始めるとき:**

1. 送る内容をJSONに変える。NaNか無限大があれば、ここで失敗を返す(R12.5)
2. 利用者の `ctx` で1回送る。失敗したら、保つ係を作らずにその失敗を返す(R13.1)
3. 接続が終わっていないことを `Client` のロックの中で確かめ、同じロックの中で保つ係を始める。`Close` が待ち始めた後に、係が増えるのを防ぐため(Q3)

**保つ係の繰り返し:** 次のどれかを待つ。

| 起きたこと | 動き |
|---|---|
| 前の送信を始めてから0.5秒たった | 今の内容を送る(R13.2) |
| `Set` で内容が変わった | すぐに今の内容を送る。0.5秒は、ここから数え直す(R13.3) |
| `Stop`、接続の終わり | 終わる(R13.6, R13.8) |

- 送ったら、応答を待ってから次を待つ(R13.5)。応答に0.5秒より長くかかったら、届いたらすぐに送る
- `Set` は、JSONに変えた内容を1つだけ置き、合図を送って戻る(R13.4)。合図のチャネルは容量1で、たまらない。係が送る前に何度も `Set` されれば、最後のものだけが残る(R13.5)
- `Set` は、渡された値をその場でJSONにするので、後から利用者が値を変えても影響しない。変えられなければ失敗を返し、前の内容を残す(R13.10)
- `Hold` は、送信に接続の `ctx` も利用者の `ctx` も使わず、自分のものを使う。`Stop` で中断するため

**終わるとき:** 原因は最初の1つだけを記録し、`Done` を閉じる。同時に起きたときは、届いた失敗、接続の終わり、`Stop` の順に優先する。

| 終わり方 | `Err` | その後の `Set` |
|---|---|---|
| `Stop` | `nil` | 失敗を返す |
| 送信の失敗 | `*APIError` など、その失敗(R13.7) | 同じ失敗を返す |
| 切断、`Close` | `ErrDisconnected`、`ErrClosed`(R13.8) | 同じ失敗を返す |

- `Stop` は、保つ係が終わるのを待って戻る。応答は待たない。`Stop` の直前に書く係へ渡した1件は、VTube Studioに届くことがある(R13.6)
- 保つ組ごとに係と要求を分ける(R13.9)。1つの組の失敗は、他の組を止めない
- 作ったカスタムパラメータは、`Close` でも消さない(R14.4)。説明に書く

## まとめて認証(R4)

| 起きたこと | 返すトークン | 返す失敗 | 要件 |
|---|---|---|---|
| 保存済みのトークンで成功 | 保存済みのもの | なし | R4.7 |
| 保存済みのトークンで `AuthError` 以外の失敗 | 保存済みのもの | その失敗 | R4.9 |
| `saved` が空か `AuthError`。その後、新しいトークンを受け取れない | `saved` のまま | その失敗 | R4.8 |
| 新しいトークンで成功 | 新しいもの | なし | R4.8 |
| 新しいトークンで失敗 | 新しいもの | その失敗。もう一度は求めない | R4.8, R4.10 |

## 終了(R6)

終了の原因は、最初の1つだけを記録する。切れた後に `Close` しても `Err` は `ErrDisconnected` のままで、その後の要求も同じ失敗を返す。

**利用者が閉じたとき:**

1. 原因を `ErrClosed` にして `Done` を閉じる。待っている要求は、ここですぐに終わる(R6.3)
2. WebSocketの終了手順を行う。3秒たっても終わらなければ、下のTCP接続を直接閉じて打ち切る(R6.4)。`coder/websocket` の `Close` には独自の5秒の待ちが複数あり、`context` では中断できないため。下の接続は、標準の `httptrace` で `Dial` のときに受け取る。差し替えられうる `http.DefaultTransport` は使わず、接続ごとに自前の `http.Transport` を作る
3. すべてのgoroutineが終わるのを待って戻る(Q3)。同時に呼ばれた2つ目の `Close` も、終わるまで待って `nil` を返す(R6.5)

**切れたとき:** 書く係とping係が「接続はもう閉じている」という失敗に気づいた場合は、記録せずに終わり、読む係に任せる。相手が示した理由を失わないため(R6.8)。それ以外は、気づいた係が、原因を `ErrDisconnected` にして `Done` を閉じ、寿命を終わらせ、終了手順なしで接続を閉じる(R6.1)。利用者が `Close` を呼ばなくても、3つの係は終わる(Q3)。

| 切断の時期 | 要求への結果 |
|---|---|
| 要求の前 | 送らずに `ErrDisconnected`(R6.2) |
| 書いている間 | 書く係が失敗に気づき、`ErrDisconnected`(R6.1) |
| 応答を待つ間 | 読む係が気づき、`ErrDisconnected`(R6.1) |
| 相手が黙って消えた | ping係が、最長で約40秒後に気づく(R6.7) |

pingそのものを5秒以内に書けないときも、切断になる。`coder/websocket` が固定で持つ上限で、変えられない。

通信ライブラリの失敗は、文だけを `ErrDisconnected` に添え、型は包まない。利用者のコードが `coder/websocket` に依存するのを防ぐため。

## トークンを守る(Q1)

- `Authenticate` に渡されたものと `RequestToken` で受け取ったトークンを、接続ごとに覚える。`APIError`、`AuthError`、切断の原因、応答の種類の文では、同じ文字を `[token]` に置き換える。空の文字は覚えない
- 覚えたトークンは、関数の中に閉じ込める。構造体に置くと、`%s` で表示したとき、ポインタの先でも出てしまうことを試作で確かめた
- `ErrUnexpectedResponse` には、応答の中身を載せない
- ライブラリはログを書かない

## 依存(Q4)

`vts` と `vtstest` が使う外部ライブラリは `github.com/coder/websocket` v1.8.17 だけ。

## 試作で確かめたこと

`coder/websocket` v1.8.17、Go 1.27.5、`-race`(2026-12-25)。

| 確かめたこと | 結果 |
|---|---|
| 接続の後で、接続用の `ctx` を中断する | 1時間後も使えた |
| 返事をしない相手との終了を、寿命の `context` で打ち切る | 何も届かなければ3秒。途中でメッセージが届くと5秒以上かかったので、使わない |
| pongを返さない相手 | 40秒で気づいた |
| 受信の上限 | 10,485,760バイトは読め、1バイト超えると失敗した |
| 関数に閉じ込めたトークンの表示 | `%v`、`%+v`、`%#v`、`%s`、`%d`、`%q`、`%x`、`slog`、JSONのどれにも出ない |

## 選ばなかった案

| 案 | 理由 |
|---|---|
| `Dial(ctx, url)` のように、文字で接続先を受け取る | 段階4の再接続などで設定が増えると、利用者のコードが壊れる |
| 要求を、利用者のgoroutineから直接書く | 書き込みが詰まったとき、中断してもすぐに戻れない |
| `Login` が失敗のとき空の文字を返す | 失敗を確かめる前に保存すると、使えるトークンを消してしまう |
| 新しいトークンを関数の引数で知らせる | 戻り値で足りる |
| 切断をコールバックで知らせる | どのgoroutineで動くかを利用者が考える必要がある。チャネルなら `select` で待てる |
| 通信の部分を `interface` にする | 実装が1つしかない |
| `Hotkeys(ctx, 対象)` のように、1つの関数で対象を選ぶ | いちばん多い「今のモデル」でも、対象を書く必要がある。空の指定と省略の区別も要る |
| アイテムの関数に、IDやファイル名を文字で渡す | 文字の引数が並び、取り違えてもビルドが通る |
| ホットキーとアイテムの種類の定数を作る | 24種類あり、後から増える。今の要件では文字で足りる |
| 名前から、一覧を取ってIDを探す | 要求が1つ増える。公式が名前を受け付ける |
| 値を保つ間、利用者の `ctx` を使い続ける | 最初の送信に期限を付けると、期限が来たときに保つことも終わってしまう |
| 送信が失敗しても、保つことを続ける | 失敗に気づきにくく、他のプラグインとの取り合いになる |
| 接続ごとに1つだけ保ち、値を混ぜる | 1つの誤りで、関係のない値も止まる |
| `Set` で、変えた値だけを渡す | やめたい値を消す方法が別に必要になる |
| `Weight` を `float64` にし、0を「指定なし」とする | 0を送れない |
| `vtstest` に許可の結果専用の関数を作る | `Fail` と `Silence` で表せる |
