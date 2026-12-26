# 設計: VTube Studio クライアント

- 版: 0.18
- 状態: 合意済み(2026-12-26)
- 対応する要件: 0.12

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

通知と自動の再接続(段階4):

```go
c, err := vts.Dial(ctx, &vts.Options{Reconnect: true})
// Login は、これまでと同じ。つなぎ直した後の認証は自動

hotkeys, err := c.SubscribeHotkeyTriggered(ctx, vts.HotkeyFilter{Type: "ToggleExpression"})
if err != nil {
	return err
}
models, err := c.SubscribeModelLoaded(ctx) // IDを渡すと、そのモデルだけになる

for {
	select {
	case e, ok := <-hotkeys.Events():
		if !ok { // 登録が終わった
			return hotkeys.Err()
		}
		fmt.Println(e.Name, e.ByAPI)
	case e, ok := <-models.Events():
		if !ok {
			return models.Err()
		}
		fmt.Println(e.ModelName, e.Loaded)
	case s := <-c.StateChanges(): // 読まなくてもよい
		if s.Connected {
			// 切れている間の通知は届かないので、今の状態を取り直す
		} else {
			log.Print("切れた: ", s.Err)
		}
	case <-c.Done(): // 閉じたか、つなぎ直しをやめた
		return c.Err()
	}
}
```

1種類だけなら `for e := range hotkeys.Events()` と書ける。

モデル、表情、色(段階5a):

```go
if _, err := c.LoadModel(ctx, modelID); err != nil { // Models で調べたID
	return err
}
// 0.5秒かけて、今の位置から右に動かす。ほかは変えない
err = c.MoveModel(ctx, vts.ModelMove{X: new(0.2), Duration: time.Second / 2, Relative: true})

err = c.SetExpression(ctx, vts.ExpressionChange{File: "EyesCry.exp3.json", Active: true})

// 名前に hair を含むArtMeshを赤くする。白にすると元に戻る
n, err := c.TintArtMeshes(ctx, vts.Tint{Color: color.NRGBA{255, 0, 0, 255}},
	vts.ArtMeshMatch{NamesContaining: []string{"hair"}})
```

専用の関数がない命令は、名前とJSONで送る:

```go
b, err := c.Request(ctx, "ItemUnloadRequest", json.RawMessage(`{"unloadAllLoadedByThisPlugin":true}`))
```

アイテム、追加の許可、ArtMeshの選択(段階5b):

```go
// 置く。接続が切れると消える。残すには KeepAfterDisconnect を指定する
item, err := c.LoadItem(ctx, "my_item.png", vts.ItemOptions{X: new(0.5), Size: new(0.3)})

// 手元の画像を置く。初めに許可が必要で、置く前に利用者へ確かめる画面が出る
if err := c.RequestPermission(ctx, vts.PermissionLoadImages); err != nil {
	return err // 断られたら ErrPermissionDenied
}
item, err = c.LoadItemImage(ctx, vts.ItemImage{FileName: "my-badge.png", Data: png}, vts.ItemOptions{})

// 1秒かけて動かす。変えない項目は書かない
_, err = c.MoveItems(ctx, vts.ItemMove{ID: item.ID, X: new(0.0), Duration: time.Second, Easing: vts.EaseOut})

// クリックした位置に固定する
clicks, err := c.SubscribeModelClicked(ctx, true)
for e := range clicks.Events() {
	if len(e.ArtMeshes) > 0 {
		err = c.PinItem(ctx, item.ID, vts.ItemPin{At: e.ArtMeshes[0].Position})
	}
}

// 自分が置いたものだけを消す
_, err = c.UnloadItems(ctx, vts.ItemMatch{Own: true})

// 利用者に3つ選んでもらう。取り消されたら ErrSelectionCanceled
choice, err := c.SelectArtMeshes(ctx, vts.ArtMeshSelection{Count: 3})
```

`LoadItem` は `Item` を返すので、そのまま `ItemHotkeys` や `TriggerItemHotkey` に渡せる。

物理演算、画面効果、NDI(段階5c):

```go
// 2秒だけ風を強くする。時間が過ぎると、利用者の設定に戻る
err := c.OverridePhysics(ctx, vts.PhysicsOverride{Wind: new(80)}, 2*time.Second)

// やめるまで、前髪の揺れを強くする。組のIDは Physics で調べる
hold, err := c.HoldPhysics(ctx, vts.PhysicsOverride{GroupStrength: map[string]float64{"PhysicsSetting1": 1.5}})
defer hold.Stop()

// 1秒かけてプリセットに変える
_, err = c.LoadPostProcessingPreset(ctx, "my_preset", vts.PresetOptions{Fade: time.Second})

// 設定を1つずつ変える。IDは Effects で調べる
_, err = c.ChangeEffects(ctx, vts.EffectChange{Values: map[string]string{"Bloom_Strength": "0.8"}})

// NDIを有効にする。ほかの設定は、今の値を渡す
ndi, err := c.NDI(ctx)
ndi.Active = true
ndi, err = c.SetNDI(ctx, ndi)
```

## 公開する名前

### パッケージ `vts`

| 名前 | 役割 | 要件 |
|---|---|---|
| `Dial(ctx, *Options) (*Client, error)` | 接続する。`nil` は初期設定 | R1 |
| `Options{URL string, Reconnect bool}` | 接続先。空なら `ws://localhost:8001`。`Reconnect` が真なら自動でつなぎ直す | R1.1, R1.2, R18.1 |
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
| `Item` に `Order int, Censored, Flipped, Locked bool, Smoothing, FrameRate float64, FrameCount, Frame int, Pinned bool, PinnedModelID, PinnedArtMesh, GroupName, SceneName string, FromWorkshop bool` を足す | 置いたアイテムの詳しい情報。動かない画像では、`FrameCount` と `Frame` は -1 で届く | R25.1 |
| `(*Client) ItemFiles(ctx) ([]ItemFile, error)`、`ItemFile{Name, Type string, Loaded int}` | PCにあるファイルの一覧。VTube Studioが一瞬重くなることがある | R25.2 |
| `(*Client) ItemSlots(ctx) (ItemSlots, error)`、`ItemSlots{CanLoad bool, Count, Max int, FreeOrders []int}` | 今置けるかと、空いている順番 | R25.3 |
| `(*Client) LoadItem(ctx, fileName string, ItemOptions) (Item, error)` | 置く。`Item` には `ID` と `FileName` だけが入る | R26.1 |
| `ItemOptions{X, Y, Size, Rotation, Smoothing *float64, Fade *time.Duration, Order *int, FailIfOrderTaken, Censored, Flipped, Locked, KeepAfterDisconnect bool}` | 置き方。`nil` の項目は送らない | R26.2, R26.3 |
| `(*Client) LoadItemImage(ctx, ItemImage, ItemOptions) (Item, error)` | 画像のデータを置く | R26.4 |
| `ItemImage{FileName string, Data []byte, SkipConfirm, AlwaysConfirm bool, ConfirmTimeout time.Duration}` | `SkipConfirm` が真なら確かめない。`AlwaysConfirm` が真なら、前に許した画像も確かめる。`ConfirmTimeout` が0なら時間切れなし | R26.4, R26.5 |
| `(*Client) UnloadItems(ctx, ItemMatch) ([]Item, error)`、`ItemMatch{Own bool, IDs, FileNames []string, IncludeOthers bool}` | 消して、消されたものを返す。`Own` は、このプラグインが置いたものすべて | R26.6, R26.7, R26.8 |
| `(*Client) UnloadAllItems(ctx) ([]Item, error)` | 画面のアイテムをすべて消す。利用者が置いたものも消える | R26.8 |
| `(*Client) MoveItems(ctx, ...ItemMove) ([]ItemMoveResult, error)` | まとめて動かす。1つでも失敗したら、結果とエラーの両方を返す | R27.1, R27.3, R27.4 |
| `ItemMove{ID string, X, Y, Size, Rotation *float64, Order *int, Flip *bool, Duration time.Duration, Easing Easing, UserCanStop bool}` | `nil` の項目は変えない | R27.1, R27.2 |
| `Easing`(文字の型)と `EaseLinear`、`EaseIn`、`EaseOut`、`EaseBoth`、`EaseOvershoot`、`EaseZip` | 動き方。空なら `EaseLinear` | R27.1 |
| `ItemMoveResult{ID string, Err error}` | `Err` は、成功なら `nil`、失敗なら `*APIError` | R27.3 |
| `(*Client) SortItem(ctx, itemID string, ItemSort) (ItemSortResult, error)` | モデルの部品の間に挟む | R27.5 |
| `ItemSort{Insert, InsertBack bool, Front, Back ItemLayer, SplitAt string}`、`ItemLayer{ArtMesh string, FullyInFront, FullyBehind bool}` | 挟み方。`ItemLayer` のゼロ値と、空の `SplitAt` は「変えない」 | R27.5 |
| `ItemSortResult{ModelLoaded bool, ModelID, ModelName string, FrontFound, BackFound bool}` | 挟む先が今のモデルにあったか | R27.5 |
| `(*Client) ControlItem(ctx, itemID string, ItemControl) (ItemAnimation, error)` | 見た目とアニメーションを変える | R28.1 |
| `ItemControl{Brightness, Opacity, FrameRate *float64, Frame *int, Play *bool, StopFrames []int}` | `nil` の項目は変えない。`StopFrames` は、`nil` でない空の一覧なら、すべて取り消す | R28.1, R28.2, R28.3 |
| `ItemAnimation{Frame int, Playing bool}` | 今のコマ。動かない画像では意味がない | R28.1 |
| `(*Client) PinItem(ctx, itemID string, ItemPin) error`、`(*Client) UnpinItem(ctx, itemID string) error` | 固定する、外す | R29.1, R29.5 |
| `ItemPin{At PinPosition, Angle float64, AngleFrom AngleBase, Size float64, AbsoluteSize bool}` | ゼロ値の角度と大きさは、今のまま | R29.4 |
| `PinPosition{ModelID, ArtMesh string, Random bool, Vertices [3]int, Weights [3]float64}` | `Weights` があればその位置、`Random` が真ならでたらめ、どちらもなければ中央。`ArtMesh` が空なら、VTube Studioがでたらめに選ぶ | R29.2, R29.3 |
| `AngleBase`(文字の型)と `AngleFromItem`、`AngleFromWindow`、`AngleFromModel`、`AngleFromPin` | 角度の基準。空なら `AngleFromItem` | R29.4 |
| `(*Client) RequestPermission(ctx, name string) error`、定数 `PermissionLoadImages`、`PermissionControlNDI` | 追加の許可を求める。許可されたら `nil` | R30.1, R30.2, R30.4 |
| `(*Client) Permissions(ctx) ([]Permission, error)`、`Permission{Name string, Granted bool}` | 許可の一覧。画面は出ない | R30.3 |
| `(*Client) SelectArtMeshes(ctx, ArtMeshSelection) (ArtMeshChoice, error)` | 利用者に選んでもらう | R31.1, R31.3 |
| `ArtMeshSelection{Count int, Selected []string, Text, Help string}`、`ArtMeshChoice{Selected, Rest []string}` | `Count` が0なら、1個以上の好きな数。空の文は送らない | R31.1, R31.2, R31.4 |
| `(*Client) InjectParameters(ctx, Injection) error` | 1回だけ送る | R12.1, R12.6 |
| `Injection{Values []ParameterValue, Add bool, FaceFound *bool}` | 送る内容。`Add` が真なら `add`、偽なら `set`。`FaceFound` が `nil` なら送らない | R12.1, R12.3, R12.4 |
| `ParameterValue{Name string, Value float64, Weight *float64}` | 1つの値。`Weight` が `nil` なら送らない | R12.1, R12.2 |
| `(*Client) HoldParameters(ctx, Injection) (*Hold[Injection], error)` | 値を保ち始める。`ctx` は最初の送信だけに使う | R13.1, R13.9 |
| `(*Hold[T]) Set(T) error` | 保つ内容を丸ごと入れ替える。`T` は `Injection` か `PhysicsOverride` | R13.3, R13.4, R13.10, R32.7 |
| `(*Hold[T]) Stop()` | やめる。何度呼んでもよい | R13.6, R32.8 |
| `(*Hold[T]) Done() <-chan struct{}`、`(*Hold[T]) Err() error` | やめたことと、その原因 | R13.7, R13.8 |
| `(*Client) Physics(ctx) (Physics, error)` | 今のモデルの物理演算の設定 | R32.1, R32.2 |
| `Physics{ModelLoaded bool, ModelName, ModelID string, Available, Enabled, Legacy bool, FPS, Strength, Wind int, OverriddenBy string, Groups []PhysicsGroup}`、`PhysicsGroup{ID, Name string, Strength, Wind float64}` | `FPS` が0なら、アプリと同じ。`OverriddenBy` が空なら、上書きしているプラグインはない。組の値は倍率 | R32.1 |
| `(*Client) OverridePhysics(ctx, PhysicsOverride, d time.Duration) error` | `d` の間だけ上書きする | R32.4, R32.6 |
| `PhysicsOverride{Strength, Wind *int, GroupStrength, GroupWind map[string]float64}` | `nil` の項目は送らない。組のIDと倍率は、`map` で指定する | R32.4, R32.5 |
| `(*Client) HoldPhysics(ctx, PhysicsOverride) (*Hold[PhysicsOverride], error)` | 上書きを保ち始める。`ctx` は最初の送信だけに使う | R32.7, R32.8 |
| `(*Client) PostProcessing(ctx) (PostProcessingStatus, error)` | 画面効果の状態 | R33.1 |
| `PostProcessingState{Active bool, Preset string, ActiveEffects int}`、`PostProcessingStatus{PostProcessingState, Supported, CanChange, RestrictedAllowed bool}` | `Preset` が空なら、使っているプリセットはない。`PostProcessingStatus` は、`PostProcessingState` を埋め込む | R33.1, R33.11 |
| `(*Client) PostProcessingPresets(ctx) ([]string, error)` | プリセットの一覧 | R33.2 |
| `(*Client) Effects(ctx, effectIDs ...string) ([]Effect, error)` | 効果の一覧。IDを渡すと、それだけ | R33.3 |
| `Effect{ID, Explanation string, Active, Restricted bool, Settings []EffectSetting}` | 1つの効果 | R33.3 |
| `EffectSetting{ID, Explanation, Type string, Activates bool, Value, Default string, Min, Max float64, HasAlpha bool}` | 1つの設定。`Activates` が真の設定のどれかが0より大きいと、効果が働く。`Value` は、そのまま `ChangeEffects` に渡せる | R33.4 |
| `(*Client) SetPostProcessing(ctx, on bool) (PostProcessingState, error)` | 有効か無効にする | R33.5, R33.11 |
| `(*Client) LoadPostProcessingPreset(ctx, name string, PresetOptions) (PostProcessingState, error)`、`PresetOptions{Fade time.Duration, KeepOff bool}` | プリセットを読み込む。`KeepOff` が真なら、画面効果を無効にする | R33.6, R33.8, R33.9 |
| `(*Client) ChangeEffects(ctx, EffectChange) (PostProcessingState, error)`、`EffectChange{Values map[string]string, ResetOthers bool, Fade time.Duration, KeepOff, UseRestricted bool}` | 設定を変える。`ResetOthers` が真なら、書かなかった設定を初期値に戻す | R33.7, R33.8, R33.9, R33.10 |
| `(*Client) NDI(ctx) (NDIConfig, error)`、`(*Client) SetNDI(ctx, NDIConfig) (NDIConfig, error)` | NDIの設定を調べる、変える。`SetNDI` は、変わった後の設定を返す | R34.1, R34.2 |
| `NDIConfig{Active, NDI5, CustomResolution bool, Width, Height int}` | `SetNDI` で幅と高さがどちらも0なら、解像度を変えない | R34.1, R34.2, R34.3 |
| `(*Client) CreateParameter(ctx, CustomParameter) error` | カスタムパラメータを作る | R14.1 |
| `CustomParameter{Name, Explanation string, Min, Max, Default float64}` | 作る内容。`Explanation` が空なら送らない | R14.1, R14.2 |
| `(*Client) DeleteParameter(ctx, name string) error` | カスタムパラメータを消す | R14.3 |
| `(*Client) Parameters(ctx) (ParameterList, error)` | パラメータの一覧 | R15.1 |
| `ParameterList{Default, Custom []Parameter}`、`Parameter{Name, AddedBy string, Value, Min, Max, Default float64}` | 一覧の結果 | R15.1 |
| `(*Client) SubscribeModelLoaded(ctx, modelIDs ...string) (*Subscription[ModelLoadedEvent], error)` | モデルの読み込みと取り外しの通知を登録する | R16.1, R17.1, R17.4 |
| `(*Client) SubscribeHotkeyTriggered(ctx, HotkeyFilter) (*Subscription[HotkeyTriggeredEvent], error)` | ホットキーの実行の通知を登録する | R16.1, R17.2, R17.4 |
| `HotkeyFilter{Type string, IgnoreAPI bool}` | 絞り込み。ゼロ値は、すべて受け取る | R17.4 |
| `(*Client) SubscribeTest(ctx, message string) (*Subscription[TestEvent], error)` | 試験用の通知を登録する。毎秒1回届く | R16.1, R17.3, R17.4 |
| `ModelLoadedEvent{Loaded bool, ModelID, ModelName string}` | 通知の内容 | R17.1 |
| `HotkeyTriggeredEvent{ID, Name, Type, File string, ByAPI bool, ModelID, ModelName string, IsItem bool}` | 通知の内容 | R17.2, R17.6 |
| `TestEvent{Message string, Counter int}` | 通知の内容 | R17.3 |
| `(*Subscription[E]) Events() <-chan E` | 届いた通知。登録が終わると閉じる | R16.1, R16.10 |
| `(*Subscription[E]) Err() error` | 終わった原因。続いている間と、`Unsubscribe` で終わったときは `nil` | R16.10 |
| `(*Subscription[E]) Dropped() int` | 受け取りが遅くて捨てた数 | R16.7 |
| `(*Subscription[E]) Unsubscribe(ctx) error` | 解除する。何度呼んでもよい | R16.5 |
| `(*Client) CurrentModel(ctx) (ModelInfo, error)` | 今のモデル | R19.1, R19.2 |
| `ModelInfo{Loaded bool, ID, Name, File, IconFile, Live2DFile string, LoadTime, SinceLoaded time.Duration, Parameters, ArtMeshes int, HasPhysics bool, Textures, TextureSize int, Position ModelPosition}` | `Loaded` が偽なら、ほかはゼロ値 | R19.1, R19.2 |
| `ModelPosition{X, Y, Rotation, Size float64}` | 画面の端が -1 と 1。角度は度、大きさは -100〜100 | R19.1, R17.10 |
| `(*Client) LoadModel(ctx, modelID string) (string, error)` | 切り替え、読み込まれたIDを返す | R19.4, R19.5, R19.7 |
| `(*Client) UnloadModel(ctx) error` | 今のモデルを取り外す | R19.6, R19.7 |
| `(*Client) MoveModel(ctx, ModelMove) error` | モデルを動かす | R20.1, R20.5 |
| `ModelMove{X, Y, Rotation, Size *float64, Duration time.Duration, Relative bool}` | `nil` の項目は変えない。`Duration` が0なら、すぐに動く | R20.1, R20.2, R20.3 |
| `(*Client) Expressions(ctx) (ExpressionList, error)`、`(*Client) ExpressionDetails(ctx) (ExpressionList, error)` | 表情の一覧。`ExpressionDetails` は、ホットキーとパラメータも返す | R21.1, R21.2, R21.4 |
| `(*Client) Expression(ctx, file string) (Expression, error)` | 1つの表情の、詳しい内容 | R21.3 |
| `ExpressionList{ModelLoaded bool, ModelName, ModelID string, Expressions []Expression}` | 一覧の結果 | R21.1, R21.4 |
| `Expression{Name, File string, Active, OffOnRelease, AutoOff bool, Remaining time.Duration, Hotkeys []ExpressionHotkey, Parameters []ExpressionParameter}`、`ExpressionHotkey{ID, Name string}`、`ExpressionParameter{Name string, Value float64}` | 1つの表情 | R21.1, R21.2 |
| `(*Client) SetExpression(ctx, ExpressionChange) error` | 表情を有効か無効にする | R21.6 |
| `ExpressionChange{File string, Active bool, Fade *time.Duration}` | `Fade` が `nil` なら送らない(公式の初期値0.25秒) | R21.6, R21.7 |
| `(*Client) ArtMeshes(ctx) (ArtMeshList, error)` | ArtMeshの一覧 | R22.1, R22.2 |
| `ArtMeshList{ModelLoaded bool, Names, Tags []string, Groups []ArtMeshGroup}`、`ArtMeshGroup{ID, Name string, ArtMeshes []string}` | 一覧の結果 | R22.1 |
| `(*Client) TintArtMeshes(ctx, Tint, ArtMeshMatch) (int, error)` | 色を付け、色が付いた数を返す | R22.4 |
| `Tint{Color color.NRGBA, MixWithLighting *float64}` | 色は標準の `image/color` の型。割合が `nil` なら送らない | R22.4, R22.7 |
| `ArtMeshMatch{All bool, Numbers []int, Names, NamesContaining, Tags, TagsContaining, GroupIDs []string}` | 対象。どれかに合えば選ばれる。ゼロ値は失敗になる | R22.5, R22.6 |
| `(*Client) Parameter(ctx, name string) (Parameter, error)` | パラメータ1つ | R23.1 |
| `(*Client) Live2DParameters(ctx) (Live2DParameterList, error)` | 今のモデルのLive2Dパラメータ | R23.2 |
| `Live2DParameterList{ModelLoaded bool, ModelName, ModelID string, Parameters []Parameter}` | `Parameter` の `AddedBy` は空 | R23.2 |
| `(*Client) FaceFound(ctx) (bool, error)` | 顔が見つかっているか | R23.3 |
| `(*Client) Statistics(ctx) (Statistics, error)` | 動作の情報 | R23.4 |
| `Statistics{Uptime time.Duration, FPS int, Version string, AllowedPlugins, ConnectedPlugins int, StartedWithSteam bool, WindowWidth, WindowHeight int, Fullscreen bool}` | 結果 | R23.4 |
| `(*Client) Folders(ctx) (Folders, error)`、`Folders{Models, Backgrounds, Items, Config, Logs, Backup string}` | フォルダの名前 | R23.5 |
| `(*Client) SceneLighting(ctx) (SceneLighting, error)` | 画面の光の色 | R23.6 |
| `SceneLighting{Active, ItemsIncluded, WindowCapture bool, Brightness, Boost, Smoothing int, Overlay, Average RGB, Left, Middle, Right LightingPart}`、`LightingPart{Active bool, Color RGB}`、`RGB{R, G, B int}` | 重ねる色は255を超えることがあるので、`image/color` を使わない | R23.6 |
| `(*Client) Request(ctx, messageType string, data json.RawMessage) (json.RawMessage, error)` | 名前とJSONで要求を送る。`data` が `nil` なら内容なし | R24.1, R24.2 |
| `(*Client) SubscribeRaw(ctx, eventName string, config json.RawMessage) (*Subscription[json.RawMessage], error)` | 名前とJSONで通知を登録する | R24.5 |
| `SubscribeTrackingStatus(ctx)`、`SubscribeBackgroundChanged(ctx)`、`SubscribeModelConfigChanged(ctx)`、`SubscribeModelMoved(ctx)`、`SubscribePostProcessing(ctx)`、`SubscribeCubismEditor(ctx)` | 設定のない通知の登録。どれも `*Client` のメソッドで、`*Subscription[下の型]` を返す | R17.7, R17.8, R17.9, R17.10, R17.13, R17.14 |
| `(*Client) SubscribeModelOutline(ctx, draw bool)` | 輪郭の通知。`draw` が真なら、画面にも描く | R17.11, R17.15 |
| `(*Client) SubscribeModelAnimation(ctx, AnimationFilter)`、`AnimationFilter{IgnoreItems, IgnoreIdle bool}` | アニメーションの通知 | R17.12, R17.15 |
| `TrackingStatusEvent{Face, LeftHand, RightHand bool}`、`BackgroundChangedEvent{Name string}`、`ModelConfigChangedEvent{ModelID, ModelName string, HotkeysChanged bool}`、`ModelMovedEvent{ModelID, ModelName string, Position ModelPosition}` | 通知の内容 | R17.7, R17.8, R17.9, R17.10 |
| `ModelOutlineEvent{ModelID, ModelName string, Points []Point, Center Point, WindowWidth, WindowHeight int}`、`Point{X, Y float64}` | 通知の内容 | R17.11 |
| `ModelAnimationEvent{Type string, Time time.Duration, Data, Name string, Length time.Duration, Idle bool, ModelID, ModelName string, IsItem bool}` | 通知の内容。`Type` は `Start`、`End`、`Custom` など | R17.12 |
| `PostProcessingEvent{Active bool, Preset string}`、`CubismEditorEvent{Connecting, Connected, SendingParameters bool}` | 通知の内容 | R17.13, R17.14 |
| `(*Client) SubscribeItem(ctx, ItemFilter)`、`ItemFilter{IDs, FileNames []string}` | アイテムの通知。ゼロ値なら、すべてのアイテム | R17.17, R17.19 |
| `ItemEvent{Type, ItemID, FileName string, Position Point}` | 通知の内容。`Type` は届いた文字のまま | R17.17 |
| `(*Client) SubscribeModelClicked(ctx, onlyModel bool)` | クリックの通知。`onlyModel` が真なら、モデルの上だけ | R17.18, R17.19 |
| `ModelClickedEvent{ModelLoaded bool, ModelID, ModelName string, OnModel bool, Button int, Position Point, WindowWidth, WindowHeight int, ArtMeshes []ArtMeshHit}`、`ArtMeshHit{Order int, Masked bool, Position PinPosition}` | 通知の内容。`Button` は0が左、1が右、2が中。`ArtMeshes` は、届いた順 | R17.18 |
| `(*Client) StateChanges() <-chan ConnState` | 切れたことと、つなぎ直したこと。閉じないので、終わりは `Done` で知る | R18.10 |
| `ConnState{Connected bool, Err error}` | `Err` は切れた原因。つながったときは `nil` | R18.10 |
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
| `ErrNoModelLoaded` に250、300、652、`ErrParameterNotFound` に500を足す | 今ある種類に番号を足す | R5.7 |
| `ErrModelCooldown`(153)、`ErrModelUnavailable`(154)、`ErrExpressionNotFound`(601、651) | 同じく `errors.Is` で見分ける | R5.8 |
| `ErrItemNotFound` に850、900、1050、1250、`ErrNoModelLoaded` に1000、`ErrModelNotFound` に1052を足す | 今ある種類に番号を足す | R5.9 |
| `ErrItemFileNotFound`(751)、`ErrTooManyItems`(754)、`ErrItemOrderTaken`(756、902)、`ErrItemRejected`(760)、`ErrArtMeshNotFound`(1002、1053) | 同じく `errors.Is` で見分ける | R5.10 |
| `ErrUnavailable`(753、800、903、1001、1101、1255) | 画面が開いているなどで、今はできない | R5.11 |
| `ErrNoPhysics`(701)、`ErrPhysicsInUse`(702)、`ErrPhysicsGroupNotFound`(704)、`ErrPresetNotFound`(1203)、`ErrEffectRestricted`(1206)、`ErrNDICooldown`(550) | 同じく `errors.Is` で見分ける | R5.12 |
| `ErrNoModelLoaded` に700、`ErrUnavailable` に1200を足す | 今ある種類に番号を足す | R5.12 |
| `ErrPermissionDenied` | 利用者が追加の許可を断った。`ErrPermissionRequired`(9番。許可がないのに使った)とは別 | R30.2 |
| `ErrSelectionCanceled` | 利用者がArtMeshの選択を取り消した | R31.3 |
| `*AuthError{Reason string}` | `authenticated: false` | R4.5 |
| `ErrUnexpectedResponse` | 応答の形が違う | R5.4 |
| `ErrDisconnected` | 接続が切れた。つなぎ直している間の要求も、これになる | R6.1, R6.2, R18.8, R18.9 |
| `ErrNoResponse` | ライブラリが自分で送った要求(値の送り直しと、通知の登録し直し)に応答がない | R13.11, R18.6 |
| `ErrAlreadySubscribed` | その種類の通知は、もう登録している | R16.4 |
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
| `(*Server) Emit(eventName string, data any)` | 登録している接続に通知を送る。`data` はJSONに変えられる値 | R7.19 |
| `(*Server) Refuse(bool)` | 真なら、新しい接続に返事をせずに切る。偽で元に戻る | R7.21 |
| `(*Server) RevokeTokens()` | 発行したトークンをすべて無効にする | R7.22 |
| `Model` に `Position ModelPosition`、`Expressions []Expression`、`ArtMeshes []ArtMesh`、`ArtMeshGroups []ArtMeshGroup`、`Parameters []Parameter` を足す | 今のモデルとして答える内容。項目の意味は `vts` と同じ。`ArtMesh{Name string, Tags []string}` | R7.23 |
| `(*Server) Respond(messageType string, data any)` | その種類の要求に、指定の内容で答える。`Reset` で戻る。R23.3〜R23.6の値もこれで変える | R7.23, R7.28 |
| `(*Server) Tints() []Tint`、`Tint{Color color.NRGBA, MixWithLighting *float64, Match ArtMeshMatch}` | 受け取った色と対象を、順にすべて返す。失敗したものは含まない | R7.25 |
| `Item` に、`vts.Item` と同じ詳しい項目を足す | 置いたアイテムの情報。`FrameCount` が0なら、動かない画像として -1 を返す | R7.30 |
| `(*Server) SetItemFiles(...ItemFile)`、`ItemFile{Name, Type string, FrameCount int}` | PCにあるファイルを入れ替える。初めはない | R7.29 |
| `(*Server) ItemRequests() []Request`、`Request{MessageType string, Data json.RawMessage}` | 受け付けた、アイテムを変える要求を、順にすべて返す | R7.31 |
| `(*Server) AnswerPermission(grant bool)` | 追加の許可を求められたときの答え。初めは許可する | R7.33 |
| `(*Server) AnswerSelection(names ...string)`、`(*Server) CancelSelection()` | ArtMeshの選択を求められたときの答え。初めは、先頭から必要な数を選ぶ。数が合わなければ、本物と同じく決定できないので、応答しない | R7.33 |
| `Model` に `Physics *Physics` を足す。`Physics{Enabled bool, Strength, Wind int, Groups []PhysicsGroup}`、`PhysicsGroup{ID, Name string, Strength, Wind float64}` | 今のモデルの物理演算。`nil` なら、使える物理演算がない | R7.35 |
| `(*Server) SetEffects(...Effect)`、`Effect{ID string, Restricted bool, Settings []EffectSetting}`、`EffectSetting{ID, Type string, Activates bool, Value, Default string, Min, Max float64}` | 効果を入れ替える。初めはない | R7.35 |
| `(*Server) SetPresets(names ...string)` | 画面効果のプリセットを入れ替える。初めはない | R7.35 |
| `(*Server) SetNDI(NDI)`、`NDI{Active, NDI5, CustomResolution bool, Width, Height int}` | NDIの設定を変える | R7.35 |
| `(*Server) SettingRequests() []Request` | 受け付けた、物理演算、画面効果、NDIを変える要求を、順にすべて返す | R7.37 |
| `(*Server) Disconnect()` | 今ある接続を切る。新しい接続は受ける | R7.5 |
| `(*Server) Close()` | 終わる | R7.1 |

許可の結果は、初めは「許可」。拒否は `Fail("AuthenticationTokenRequest", 50)`、返事をしない場合は `Silence("AuthenticationTokenRequest")` で指定する(R7.2)。

発行したトークンはサーバーごとに覚え、それ以外には `authenticated: false` を返す(R7.3)。`apiName` と `apiVersion` の誤りには3番と4番を返す。`messageType` がないか知らない種類なら、認証前は8番、認証後は6番と7番を返す。認証の要求にトークン、名前、開発者名がないか空なら、100、101、102番を返す。名前の長さの検査や、名前とトークンの組の照合は、公式の動きが未確認なので作らない。

段階2の要求は、認証していなければ8番を返す(R7.10)。`Fail` と `Silence` の指定は、認証の確認より優先する(R7.4, R7.6)。`Disconnect` が戻った後は、切った接続の要求を実行しない。ホットキーは、IDか名前(大文字と小文字を区別しない)が合う最初の1つを実行し、なければ202番を返す(R7.9)。名前が空のものはIDでだけ選べる。順番待ちや間隔の制限は再現せず、`Fail` で指定する。指定にないモデルのIDかファイル名での一覧には150番、置いていないアイテムでの実行には207番を返す(R7.12, R7.13)。アイテムのホットキーは、種類が `Live2D` のものだけで使える。アイテムの一覧では、実機と同じく `modelLoaded` を `false`、`modelID` をファイル名にする。

段階3の要求も、認証していなければ8番を返す(R7.17)。送信は、値が1つもなければ450番、ないパラメータが1つでもあれば453番を返す(R7.15)。作成と削除では、最初からあるものに354番と403番、ないものの削除に401番を返す。名前や値の範囲の検査、他のプラグインとの取り合い、1秒で元に戻る動きは再現せず、一覧の値は送信で変わらない。必要なら `Fail` で指定する。

通知の登録と解除には、その接続で登録している種類の数と一覧を返し、公式の16種類にない名前には950番を返す(R7.18)。実機と同じく、名前の大文字と小文字は区別しない。登録は接続ごとに持ち、切れると消える(R7.20)。`Emit` は、登録の絞り込みを見ずに送り、毎秒の試験用の通知も、ホットキーの実行による通知も、自動では送らない。設定の誤り(100000番台)は `Fail` で指定する。

段階5aの要求も、認証していなければ8番を返す(R7.27)。`Fail`、`Silence`、`Respond` は、最後に指定したものが効き、認証の確認より優先する。モデルの切り替えは、ないIDなら152番、そのうち16進数32文字でないものは151番(どちらも実機で確かめた)、空のIDなら取り外しとし、2秒の間隔は再現しない。移動は、すぐに終わったものとして位置を変え、角度は0以上360以下に直す(360は、実機と同じく360のまま)。範囲の検査はしない。必須の項目がなければ301番を返す。表情は、ファイル名の形が違えば600番と650番、なければ601番と651番を返す。色は、公式の決まりどおりに対象を数え、色がないか欠けていれば251番、範囲外なら252番を返す。対象の指定が空なら、実機と同じく0個で成功とする(R7.24, R7.25, R7.26)。動作の情報、フォルダ、光の色、顔は、公式の例と同じ形の決まった値を返す。

段階5bの要求も、認証していなければ8番を返す(R7.34)。置くファイルがなければ751番を返す。順番は、指定がないか埋まっていれば、空いている次の順番にする(`failIfOrderTaken` が真なら756番)。順番は -30〜30 で、公式の例に合わせて0は使わない。空いている順番がなければ754番を返す。大きさ、位置、画像の形式の検査は再現しない。画像のデータは、許可がなければ9番を返し(R7.33)、許可があれば、確認の画面には「置く」と答えたことにする。断る場合は `Fail("ItemLoadRequest", 760)` を使う。「切れたら消す」指定のものは、置いた接続が切れたら消す(R7.30)。「このプラグインが置いたもの」は、認証したプラグインの名前で見分ける。移動、見た目、並べ方は、一覧に出る項目(順番、反転、コマ数、コマ、固定)だけを反映し、残りは記録だけにする。置いていないIDには、850番、900番、1050番、1250番を返す(R7.32)。

段階5cの要求も、認証していなければ8番を返す(R7.39)。物理演算の上書きは、モデルがなければ700番、物理演算がなければ701番、指定がなければ703番、ない組なら704番、同じ組の重複なら706番を返す(R7.38)。受け付けた上書きは記録だけにし、時間が過ぎて戻る動きと、他のプラグインとの取り合い(702番)は再現しない。画面効果は、有効か、使っているプリセットの名前、設定の値を反映する(R7.36)。プリセットを読み込んでも、設定の値は変えない(中身を指定できないため)。設定のIDは、公式の決まりどおり、大文字と小文字、`_`、`-` を区別しない。1201〜1206番は公式の決まりどおりに返し、範囲の外の値は端の値にする。NDIは、解像度の誤りに551番を返し、3秒の間隔(550番)と許可(9番)は再現しない。必要なら `Fail` で指定する。

`vtstest` は `vts` を使わず、JSONを直接書く。同じ誤りを両方に入れないためで、`vts` のテストからも循環なしで使える。

## ファイル

| ファイル | 中身 |
|---|---|
| `client.go` | `Options`、`Dial`、`Client`、終了の処理 |
| `session.go` | 1本の接続と、その3つのgoroutine |
| `reconnect.go` | つなぎ直し、`ConnState` |
| `request.go` | 要求と応答の形、応答の対応付け |
| `event.go` | `Subscription`、通知の種類、登録と解除 |
| `state.go` | `APIState` |
| `auth.go` | `Plugin`、`RequestToken`、`Authenticate`、`Login` |
| `hotkey.go` | ホットキーの一覧と実行 |
| `model.go`、`item.go` | モデルの一覧、今のモデル、切り替え、移動。アイテムの一覧、ファイル、置く、消す |
| `item_change.go` | アイテムの移動、並べ方、見た目、固定 |
| `permission.go` | 追加の許可 |
| `expression.go`、`artmesh.go`、`status.go` | 表情、ArtMeshの一覧、色、選択、R23.3〜R23.6の値 |
| `raw.go` | 名前を指定した要求と通知 |
| `parameter.go` | パラメータの送信、一覧、作成と削除 |
| `hold.go` | `Hold` |
| `physics.go` | 物理演算の設定と上書き |
| `effect.go` | 画面効果 |
| `ndi.go` | NDIの設定 |
| `errors.go` | 失敗の種類、トークンを伏せる処理 |
| `vtstest/server.go` | 偽のサーバーの接続、認証、失敗の指定 |
| `vtstest/scene.go` | 偽のサーバーのモデル、アイテム、ホットキー |
| `vtstest/parameter.go` | 偽のサーバーのパラメータ |
| `vtstest/model.go` | 偽のサーバーの、段階5aの要求 |
| `vtstest/item.go` | 偽のサーバーの、段階5bの要求 |
| `vtstest/setting.go` | 偽のサーバーの、段階5cの要求 |
| `vtstest/event.go` | 偽のサーバーの通知 |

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
| 読む係 | 接続ごと | 応答を、待っている要求に渡す。通知を、登録に渡す | 読み取りの失敗。必ず接続の終了処理を呼ぶ |
| 書く係 | 接続ごと | 要求を1つずつ書く | その接続が終わる、書き込みの失敗 |
| ping係 | 接続ごと | 20秒ごとにpingを送る(R6.7) | その接続が終わる、pingの失敗 |
| つなぎ直す係 | `Dial`(`Reconnect` が真のときだけ) | 切れたらつなぎ直し、認証と登録をやり直す(R18) | `Done` が閉じる |
| 登録し直す係 | つなぎ直す係(登録1つにつき1つ) | 1回だけ登録し直す(R18.6) | 応答、10秒、接続の終わり。つなぎ直す係が終わりを待つ |
| 保つ係 | `HoldParameters`、`HoldPhysics`(1回につき1つ) | 値を送り直す(R13.2, R32.7) | `Stop`、送信の失敗、`Done` が閉じる |

- 上の3つは、接続の寿命を表す `context`(以下「寿命」)を使う。**利用者の `ctx` は渡さない。** `coder/websocket` は、読み書き中に `context` が中断されると接続全体を閉じるため(R2.5)
- 応答の受け渡しには、要求ごとに容量1のチャネルを使う。待つ側がいなくなっても、読む係は止まらない

### `Client` と1本の接続

`Client` は利用者から見た接続で、中に「今の接続」(内部の型 `session`)を1つ持つ。通信、応答の対応付け、3つの係は `session` に、原因、トークン、登録、認証のやり直し方は `Client` に置く。つなぎ直すときは `session` だけを新しくする。

- 切れたことの記録は、`Client` のロックの中で1回に済ませる。`Reconnect` が偽なら、同じロックの中で `Client` も終わらせる。要求の失敗と `Err` が食い違う瞬間を作らないため
- 要求は、始めたときの `session` だけを使う。途中で入れ替わっても、新しい接続には送らない(R18.8)
- 前の `session` の3つの係が終わるのを待ってから、次につなぐ。古い接続の通知が、つなぎ直した後に混ざらないようにするため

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
| `messageType` が `Event` で終わる | 通知として扱う。`requestID` は見ない。登録がなければ捨てる | R16.11, R16.12 |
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

- 今のモデル: `modelLoaded`。読み込まれていれば `modelID` と `modelPosition` の4つの項目も(R19.3)
- モデルの切り替え: `modelID`。取り外しと移動、表情の切り替え: なし
- 表情: `modelLoaded`、`expressions`、1件ごとの `file` と `active`(R21.5)
- ArtMeshの一覧: `modelLoaded`、`artMeshNames`(R22.3)。色: `matchedArtMeshes`
- 段階5aの今の値と通知: R23.7とR17.16のとおり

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

## モデル、表情、色、今の値(R19〜R23)

どれも「1つの要求の流れ」をそのまま使い、goroutineも状態も増やさない。自動の送り直しも、間隔の調整もしない(R19.7, R20.5)。

| 関数 | 送る `messageType` | 送る `data` |
|---|---|---|
| `CurrentModel` | `CurrentModelRequest` | なし |
| `LoadModel` | `ModelLoadRequest` | `modelID` |
| `UnloadModel` | 同上 | `modelID` を空にする |
| `MoveModel` | `MoveModelRequest` | `timeInSeconds`、`valuesAreRelativeToModel`(どちらも、いつも送る)と、`nil` でない `positionX`、`positionY`、`rotation`、`size` |
| `Expressions` | `ExpressionStateRequest` | `details` を `false` |
| `ExpressionDetails` | 同上 | `details` を `true` |
| `Expression` | 同上 | `details` を `true`、`expressionFile` |
| `SetExpression` | `ExpressionActivationRequest` | `expressionFile`、`active`、`nil` でない `fadeTime` |
| `ArtMeshes` | `ArtMeshListRequest` | なし |
| `TintArtMeshes` | `ColorTintRequest` | `colorTint` と、指定された対象だけを入れた `artMeshMatcher` |
| `Parameter` | `ParameterValueRequest` | `name` |
| `Live2DParameters` | `Live2DParameterListRequest` | なし |
| `FaceFound`、`Statistics`、`Folders`、`SceneLighting` | `FaceFoundRequest`、`StatisticsRequest`、`VTSFolderInfoRequest`、`SceneColorOverlayInfoRequest` | なし |

- 空のIDを `LoadModel` に渡すと、送る前に失敗にする(R19.5)。`Expression` の空のファイル名も同じ(R21.3)。公式では、それぞれ「取り外し」と「すべて」の意味になるため
- `MoveModel` は、4つがすべて `nil` なら、送る前に失敗にする(R20.4)。NaNと無限大は、JSONに変えるときに失敗する。時間は `time.Duration` なので、NaNにも無限大にもならない(R20.4, R21.7)
- `Expression` は、モデルが読み込まれていなければ `ErrNoModelLoaded` を返す。応答にその表情がなければ `ErrUnexpectedResponse` にする
- `TintArtMeshes` は、対象のゼロ値を、送る前に失敗にする(R22.6)。空の一覧(`[]string{}`)も「指定なし」とみなす
- `Tint` のゼロ値は、白ではなく、透明な黒になる。このことと、元に戻すには白を指定することを、説明に書く
- 色は接続に付くので、つなぎ直した後は消えている。`Reconnect` が真でも付け直さない(R22.8)。`StateChanges` を使った付け直し方を説明に書く
- `ModelMovedEvent` は毎フレーム届くので、受け取りが遅いと256件(約4秒分)で古いものから捨てる。今ある決まり(R16.7)のまま使える

## アイテム、追加の許可、ArtMeshの選択(R25〜R31)

これも「1つの要求の流れ」をそのまま使い、goroutineも状態も増やさない。置いたアイテムをライブラリは覚えないので、つなぎ直した後に置き直さない(R26.9)。

| 関数 | 送る `messageType` | 送る `data` |
|---|---|---|
| `Items`、`ItemFiles`、`ItemSlots` | `ItemListRequest` | `include〜` の3つのうち、必要な1つだけを `true` にする(R11.5) |
| `LoadItem` | `ItemLoadRequest` | `fileName`、`nil` でない `positionX`、`positionY`、`size`、`rotation`、`fadeTime`、`order`、`smoothing` と、いつも送る `failIfOrderTaken`、`censored`、`flipped`、`locked`、`unloadWhenPluginDisconnects` |
| `LoadItemImage` | 同上 | 上に加えて `customDataBase64`、`customDataAskUserFirst`、`customDataSkipAskingUserIfWhitelisted`、`customDataAskTimer` |
| `UnloadItems` | `ItemUnloadRequest` | `unloadAllInScene`(いつも `false`)、`unloadAllLoadedByThisPlugin`、`allowUnloadingItemsLoadedByUserOrOtherPlugins`、`instanceIDs`、`fileNames` |
| `UnloadAllItems` | 同上 | `unloadAllInScene` を `true` |
| `MoveItems` | `ItemMoveRequest` | `itemsToMove` |
| `SortItem` | `ItemSortRequest` | 公式の8項目すべて |
| `ControlItem` | `ItemAnimationControlRequest` | 公式の9項目すべて |
| `PinItem`、`UnpinItem` | `ItemPinRequest` | 固定では公式の全項目(中央とでたらめでは、頂点と割合を除く)。外すときは `pin` と `itemInstanceID` だけ |
| `RequestPermission`、`Permissions` | `PermissionRequest` | `requestedPermission`。一覧では空 |
| `SelectArtMeshes` | `ArtMeshSelectionRequest` | `requestedArtMeshCount` と、空でない `activeArtMeshes`、`textOverride`、`helpOverride` |

- **消える、残る(R26.3):** `KeepAfterDisconnect` のゼロ値は「切れたら消す」。`unloadWhenPluginDisconnects` は、省略したときの動きが書かれていないので、いつも送る
- **確認の画面(R26.5):** `SkipConfirm` のゼロ値は「確かめる」。`ConfirmTimeout` は、公式が秒数で受け取るので、1秒未満を切り上げた整数で送る。0以下なら -1(時間切れなし)
- **送る前の失敗:** 対象のない `ItemMatch`(R26.8)、空の画像(R26.4)、0個か65個以上の移動、変える項目のない移動、同じIDの繰り返し、-1000以下の値(R27.4)、変える項目のない `ItemControl` と負の値(R28.3)、空の許可の名前(R30.4)、負の `Count`(R31.4)。`ItemLayer` で2つ以上を指定したときと、後ろ側に `FullyInFront` を指定したときも失敗にする(R27.5)。NaNと無限大は、JSONに変えるときに失敗する(R26.10)
- **変えない値(R27.2, R28.2):** 移動では -1000、見た目では -1 を送る。省略したときの動きは、移動では書かれていないため
- **移動の結果(R27.3):** 応答の `errorID` を `*APIError` に変えて `ItemMoveResult.Err` に入れる(説明文は届かないので、`Message` は空)。全体のエラーは、失敗したものをまとめたもの(`errors.Join`)で、`errors.Is(err, ErrItemNotFound)` のように、どれかの種類に当たるかを調べられる
- **必要な項目(R25.4, R26.1, R26.6, R27.6, R29.6, R30.5, R31.5):** `ItemFiles` は一覧と `fileName`。`ItemSlots` は `canLoadItemsRightNow` と `availableSpots`。`LoadItem` は `instanceID` と `fileName`。`UnloadItems` は `unloadedItems`。`MoveItems` は `movedItems` と、その `itemInstanceID`、`success`。`SortItem` は `modelLoaded`。`PinItem` は `isPinned` が `true`、`UnpinItem` は `false`。`RequestPermission` は `grantSuccess`、`Permissions` は `permissions` と `name`。`SelectArtMeshes` は `success` と、成功なら `activeArtMeshes`
- **利用者の答えを待つ3つ**(`LoadItemImage`、`RequestPermission`、`SelectArtMeshes`)は、`ctx` を中断するとすぐに戻るが、VTube Studioの画面は残る。その後に利用者が答えると、許可や画像の配置は実行されうる。このことを説明に書く。待つ間も、同じ接続の他の要求は止まらない(R2.2)
- **許可(R30.6):** 9番(許可なし)が返っても、自動で許可を求めない。断られると `grantSuccess: false` が届くので(T52の実機)、`ErrPermissionDenied` にする
- **画像の大きさ:** 5MBの画像は、Base64で約6.7MBになる。書く係は1本なので、送り終わるまで他の要求は待つ。手元のパソコンの中の通信なので、分けて送ることはしない。送る間はpingも書けず、5秒待つと失敗するので、遅い回線では切断になりうる(毎秒300KBで約5MBを送ると切れた)。このことを説明に書く
- **クリックから固定(R29.3):** 通知の `hitInfo` を `PinPosition` に変えるので、そのまま `ItemPin.At` に渡せる。`hitInfo` の `angle` と `size` は、公式が「今は意味がない」としているので渡さない
- **必要な項目が欠けた通知(R17.20)** は、今までの種類と同じ流れで、その登録だけを終わらせる

## 物理演算、画面効果、NDI(R32〜R34)

`HoldPhysics` のほかは「1つの要求の流れ」をそのまま使い、goroutineも状態も増やさない。変えた画面効果をライブラリは覚えないので、つなぎ直しても閉じても、送り直しも戻しもしない(R33.14)。

| 関数 | 送る `messageType` | 送る `data` |
|---|---|---|
| `Physics` | `GetCurrentModelPhysicsRequest` | なし |
| `OverridePhysics`、`HoldPhysics` | `SetCurrentModelPhysicsRequest` | `strengthOverrides` と `windOverrides`。1つにつき、公式の4項目(`id`、`value`、`setBaseValue`、`overrideSeconds`)すべて |
| `PostProcessing` | `PostProcessingListRequest` | `fillPostProcessingPresetsArray` と `fillPostProcessingEffectsArray` を、どちらも `false` |
| `PostProcessingPresets`、`Effects` | 同上 | 必要な1つだけを `true`。`Effects` でIDがあれば `effectIDFilter` |
| `SetPostProcessing`、`LoadPostProcessingPreset`、`ChangeEffects` | `PostProcessingUpdateRequest` | 下の表 |
| `NDI` | `NDIConfigRequest` | `setNewConfig` を `false` だけ |
| `SetNDI` | 同上 | 公式の6項目すべて。幅と高さがどちらも0なら、どちらも -1 |

| 項目 | `SetPostProcessing` | `LoadPostProcessingPreset` | `ChangeEffects` |
|---|---|---|---|
| `postProcessingOn` | 引数のまま | `KeepOff` の逆 | `KeepOff` の逆 |
| `setPostProcessingPreset`、`presetToSet` | `false`、送らない | `true`、名前 | `false`、送らない |
| `setPostProcessingValues`、`postProcessingValues` | `false`、送らない | `false`、送らない | `true`、`Values`(なければ空の一覧) |
| `postProcessingFadeTime` | 0 | `Fade` の秒数 | `Fade` の秒数 |
| `setAllOtherValuesToDefault`、`usingRestrictedEffects` | `false` | `false` | `ResetOthers`、`UseRestricted` |
| `randomizeAll` | `false` | `false` | `false` |

- **`map` で受け取る:** 組も効果の設定も、同じIDを2回書けない。IDの順に並べて送るので、同じ指定なら同じJSONになる。表記だけが違う重複(`Bloom_Strength` と `bloom-strength`)は、VTube Studioの1205番をそのまま返す
- **送る前の失敗:** 上書きの指定がない、時間が0.5秒より短いか5秒より長い(R32.6)、プリセットの名前が空、`Values` も `ResetOthers` もない、設定のIDが空(R33.12)、幅と高さの片方だけか負の値(R34.3)。NaNと無限大は、JSONに変えるときに失敗する
- **上書きを保つ(R32.7):** 下の「値を保つ」と同じ係を使う。1回の時間を2秒にするのは、送り直しが3回続けて遅れても切れず、やめた後に長く残らないため。`Set` で外した組は、前の上書きの残りの時間(長くて2秒)だけ続く。モデルを切り替えると、組がない(704番)か、モデルがない(700番)失敗で終わることがあるので、説明に書く
- **効果の値(R33.4):** 種類ごとの `〜Value` と `〜Default` を文字にする。小数は、指数を使わない、いちばん短い形。真偽値は `true` と `false`。種類に合う値の項目が応答になければ `ErrUnexpectedResponse`
- **必要な項目(R32.3, R33.13, R34.4):** `Physics` は `modelLoaded` と、読み込まれていれば `modelHasPhysics`、`physicsSwitchedOn`、`baseStrength`、`baseWind`、`physicsGroups`、組の `groupID`。`PostProcessing` は `postProcessingActive` と `canSendPostProcessingUpdateRequestRightNow`。`PostProcessingPresets` は `postProcessingPresets`。`Effects` は `postProcessingEffects`、効果の `enumID` と `effectIsActive`、`configEntries`、設定の `enumID` と `type`。変える3つは `postProcessingActive`。`NDI` と `SetNDI` は、`setNewConfig` を除く5つ
- **応答の大きさ:** 効果の一覧は、設定258個で200KBほど。受信の上限(10MiB)に収まる
- **NDIの解像度(R34.2):** `SetNDI` で幅と高さの指定がなければ、応答の値に関係なく、どちらも0にして返す。実機は、-1 で変更を求めると、応答でも -1 を返す(T65)
- **NDI(R34.5):** 550番も9番も、そのまま返す。公式の説明では、公開ベータ版で許可が必要になったので、必要なら `RequestPermission(ctx, PermissionControlNDI)` を先に呼ぶよう、説明に書く

## 名前を指定した要求と通知(R24)

- `Request` は、名前が `Request` で終わり、前に1文字以上あることを確かめてから、同じ流れで送る。`data` は、JSONとして読め、`{` で始まることを確かめる(R24.3)。送るときに空白が詰められることはあるが、値は変わらない(R24.1)
- `AuthenticationTokenRequest`、`AuthenticationRequest`、`EventSubscriptionRequest` は、大文字と小文字を区別せずに断る(R24.4)
- 応答は `data` をそのまま返す。応答の種類の確認と `APIError` の扱いは、他の要求と同じ(R24.2)
- `SubscribeRaw` は、名前が `Event` で終わることと、設定がJSONのオブジェクトであることを確かめ、他の種類と同じ登録を作る(R24.5, R24.6)。設定が `nil` なら `config` を送らない。同じ種類を、専用の関数と両方では登録できない(R16.4)。VTube Studioは名前の大文字と小文字を区別せずに登録し、公式の名前で通知するので、種類は小文字にそろえて見分ける
- 通知の内容はJSONのまま渡すので、R16.8の「必要な項目」はない。どの内容でも登録は終わらない
- 利用者の `ctx` の扱い、切断、つなぎ直しも、他の要求と通知と同じ

## 値を保つ(R13、R32.7)

`HoldParameters` と `HoldPhysics` は、同じ係を使う。違うのは、送る要求の種類と、内容をJSONに変える関数だけで、`Hold[T]` がこの2つを持つ。失敗の文には、送る要求の種類を入れる。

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
- 応答は5秒まで待つ。届かなければ `ErrNoResponse` で終わる(R13.11)。最初の送信には使わず、利用者の `ctx` に従う
- `Set` は、JSONに変えた内容を1つだけ置き、合図を送って戻る(R13.4)。合図のチャネルは容量1で、たまらない。係が送る前に何度も `Set` されれば、最後のものだけが残る(R13.5)
- `Set` は、渡された値をその場でJSONにするので、後から利用者が値を変えても影響しない。変えられなければ失敗を返し、前の内容を残す(R13.10)
- `Hold` は、送信に接続の `ctx` も利用者の `ctx` も使わず、自分のものを使う。`Stop` で中断するため

**終わるとき:** 原因は最初の1つだけを記録し、`Done` を閉じる。同時に起きたときは、届いた失敗、接続の終わり、`Stop` の順に優先する。

| 終わり方 | `Err` | その後の `Set` |
|---|---|---|
| `Stop` | `nil` | 失敗を返す |
| 送信の失敗 | `*APIError` など、その失敗(R13.7) | 同じ失敗を返す |
| 切断、`Close` | `ErrDisconnected`、`ErrClosed`(R13.8) | 同じ失敗を返す |

`Reconnect` が真のとき、切断では終わらない。つながるまで待ち、つながったら0.5秒を待たずに今の内容を送る。その間の `Set` は成功し、最後の内容だけが残る(R18.7)。

- `Stop` は、保つ係が終わるのを待って戻る。応答は待たない。`Stop` の直前に書く係へ渡した1件は、VTube Studioに届くことがある(R13.6)
- 保つ組ごとに係と要求を分ける(R13.9)。1つの組の失敗は、他の組を止めない
- 作ったカスタムパラメータは、`Close` でも消さない(R14.4)。説明に書く

## 通知(R16、R17)

登録は、種類の名前ごとに `Client` が1つ持つ。

**登録するとき:**

1. ロックの中で、同じ種類の登録がないことを確かめ、先に場所を取る。あれば、送らずに `ErrAlreadySubscribed` を返す(R16.4)。先に取るので、応答より前に届いた通知も受け取れる(R16.2)
2. `EventSubscriptionRequest` を送る。`config` には、指定された項目だけを入れる(R17.4)
3. 失敗したら場所を空けて、その失敗を返す(R16.3)。待つ間に中断したときは、VTube Studio側に登録が残ることがある。届いた通知は捨て、もう一度登録すれば上書きされる

**通知が届いたとき:** 読む係が、種類ごとの型に変えて、容量256のチャネルに入れる。いっぱいなら、いちばん古い1つを抜き、捨てた数を1つ増やしてから入れる(R16.7)。入れるのは読む係だけなので、待つことはない(R16.6)。届いた順は変わらない(R16.1)。

必要な項目がなければ、その登録だけを `ErrUnexpectedResponse` で終わらせる(R16.8, R17.5)。VTube Studioへの解除は送らず、以後の通知は捨てる。読む係の中で応答を待つと、受け取りが止まるため。

**終わるとき:** 原因を記録してからチャネルを閉じる(R16.10)。

| 終わり方 | `Err` | 残っている通知 |
|---|---|---|
| `Unsubscribe` | `nil` | 捨てる(R16.5) |
| 切断(`Reconnect` が偽)、`Close`、つなぎ直しをやめた | `Client.Err` と同じ(R16.9) | 読める |
| 項目がない、登録し直せない | その失敗(R16.8, R18.6) | 読める |

- `Unsubscribe` は、先に手元の登録を終わらせ、その後で解除を送る。送れなくても、通知はもう渡さない。つながっていなければ送らずに `nil` を返す
- 同じ登録への「登録し直し」と「解除」は、1つずつ行う。順番が入れ替わって、解除した登録が残るのを防ぐため。解除の応答が届くまで、同じ種類は登録できない。登録し直しの途中で解除を中断したら、登録し直しが終わるまで(最長10秒)登録できない

## つなぎ直し(R18)

つなぎ直す係は、次の順に動く。どの段階でも、`Close` で中断する(R18.11)。最初の接続は `Dial` が行い、失敗しても係を始めない(R18.2)。

1. 切れるのを待つ。切れたら `StateChanges` に原因を入れる(R18.10)
2. 1秒待つ。2回目からは、前の失敗から5秒待つ(R18.3)
3. `Dial` と同じ設定でつなぐ。ここから認証までを10秒で打ち切る(R18.4)
4. 認証していたなら、最後に成功した認証をやり直す(R18.4)。`*AuthError` なら、`ErrDisconnected` と `*AuthError` の両方を含む原因で `Client` を終わらせる(R6.2, R18.5)。他の失敗なら、接続を捨てて2に戻る
5. 今の接続を入れ替える。ここから、要求と `Hold` が使える(R18.7, R18.9)
6. 登録し直す(R18.6)。すべて同時に送り、それぞれ10秒まで待つ。`*APIError`、応答なし、形の違う応答なら、その登録だけを終わらせる。途中で切れた登録は残し、次につないだときにやり直す
7. `StateChanges` につながったことを入れ、1に戻る。登録の後に知らせるので、利用者がここで状態を取り直せば、取りこぼしの隙間ができない

- 認証のやり直し方は、関数に閉じ込めて覚える。構造体に置くと、表示したときにトークンが出るため(Q1)
- `StateChanges` のチャネルは容量16。いっぱいなら古いものから捨てる。閉じると、`select` で空の値を「切れた」と読み違えるので、閉じない。利用者が読まなくても、つなぎ直しは止まらない
- つなぎ直しの失敗は、`StateChanges` に入れない。同じ内容が5秒ごとに続くため
- `Reconnect` が偽なら、つなぎ直す係を始めず、`StateChanges` には何も入れない(R18.1)

| 重なり | 結果 |
|---|---|
| つなぎ直している間に `Close` | `Err` は `ErrClosed`。作りかけの接続は、終了の手順なしで閉じる |
| 認証や登録のやり直し中に、また切れた | 2に戻る。つながったと知らせていなければ、切れたことも重ねて知らせない |
| 切れるのと同時に登録や解除 | 登録は `ErrDisconnected` になり、やり直さない。解除は手元だけで終わる |
| つなぎ直しの間に `Err` を呼ぶ | `nil`。`Client` は終わっていない |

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

**切れたとき:** 書く係とping係が「接続はもう閉じている」という失敗に気づいた場合は、記録せずに終わり、読む係に任せる。相手が示した理由を失わないため(R6.8)。それ以外は、気づいた係が、原因を `ErrDisconnected` にして `Done` を閉じ、寿命を終わらせ、終了手順なしで接続を閉じる(R6.1)。利用者が `Close` を呼ばなくても、3つの係は終わる(Q3)。`Reconnect` が真のときは、`Close` を呼ぶまでつなぎ直す係が残る。このことを説明に書く。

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

## 見本アプリ(R35〜R39)

`examples/panel` に置く、`package main` のプログラム。`vts` と標準ライブラリだけを使い、`vts` からは使われない。公開する名前はない。

```
go run ./examples/panel              # 本物につなぐ
go run ./examples/panel -demo        # VTube Studioなしで試す
go run ./examples/panel -port 9000 -vts ws://192.168.1.5:8001
```

### ファイル

| ファイル | 中身 |
|---|---|
| `main.go` | 起動の指定、画面のポートを開く、Ctrl+Cで終わる |
| `app.go` | 接続、認証、通知、つなぎ直し。状態を持つ `app` |
| `action.go` | ホットキー、表情、色、風の操作 |
| `web.go` | 画面とブラウザへの配信、要求の受け付け、R38の検査 |
| `token.go` | トークンの読み書き |
| `demo.go` | 偽のサーバーの用意と、その通知を補う係 |
| `web/index.html`、`web/app.js`、`web/style.css`、`web/icon.svg` | 画面。`go:embed` で実行ファイルに入れる |

### 状態と配信(R36.1、R37.3、R37.4)

`app` は、画面に出すものをすべて1つの `state` に持ち、`sync.Mutex` で守る。変わるたびに、開いている画面ごとの係に「変わった」とだけ知らせる(大きさ1のチャネル。もう知らせてあれば何もしない)。係は、そのときの最新の `state` 全体をJSONで送る。

- 遅い画面があっても、たまるのは「変わった」の1つだけで、途中の状態は飛ばす
- 差分ではなく全体を送るので、つながった直後の1通で、画面は正しくなる。複数の画面も、つなぎ直しも、同じしくみで済む
- 配信は、ブラウザの `EventSource`(`GET /events`)で受ける。切れると、ブラウザが自動でつなぎ直す。切れている間、画面は操作できない表示にする。つなぎ直しの間隔は、初めに1秒と伝える

`state` は、段階(つながっていない、許可待ち、許可がない、使える、つなぎ直し中)と説明の文、モデルの名前、ホットキー、表情、色、風(有効か、強さ、使えない理由、終わった理由)、一覧を取り直せなかったこと、記録50件、お試し中か。トークンは `state` に入れない(R38.3)。

### 接続の流れ(R35.4〜R35.8)

1つの係 `run` が、終わるまで次を繰り返す。

1. `Dial`(`Reconnect` は真、期限5秒)。失敗したら、原因を示し、5秒待って1に戻る(R35.4)
2. トークンがあれば `Authenticate`。`*AuthError` なら、トークンを捨てて4へ
3. トークンがなければ、許可待ちと示して `RequestToken`。期限は付けない。もらえたら保存し(R35.7)、認証して5へ
4. 断られたか、無効だった: 「許可がない」と示し、画面のボタンが押されるまで待って3へ(R35.6)。ほかの失敗(ほかの許可待ちの51番など)も、原因を示して同じように待つ
5. 通知(モデルの読み込み、ホットキーの実行)を登録し、一覧と状態を取る
6. 通知、`StateChanges`、`Done` を待つ

- 一覧と状態は、`run` の係だけが、すべてそろってから1度に変える。前のモデルのものと混ざらないようにするため。画面からの操作は、変わったことを `run` に知らせるだけにする
- モデルがなければ、表情は空にする。実機では、取り外した直後に、前のモデルの表情が返ることがあるため
- 使っている間に許可を取り消されると、接続は切れず、どの要求にも50番が返る。50番を見たら、接続を作り直し、無効なトークンと同じように4で待つ
- `Login` は使わない。無効なトークンのときに、続けて許可を求めるため(R35.6と合わない)
- 使えるようになる前(1〜5)に切れたら、閉じて1からやり直す。許可を断られていたことは覚えておき、押されるまで求めない
- 使えるようになった後に切れたら、ライブラリのつなぎ直しに任せる。つながったら、一覧と状態を取り直す。色は、VTube Studioが元に戻すので「なし」にする
- `Done` が閉じたら(トークンが無効になった)、トークンを捨てて1に戻り、許可は4の決まりで待つ
- `Done` を待つのは、認証の後のすべての待ちで同じ。終わらない待ちを作らない

トークンは、`os.UserConfigDir()` の下の `vtubestudio-go-panel/token` に置く。同じフォルダに一時ファイルを0600で作り、名前を変えて置き換える。途中で落ちても、壊れたファイルが残らないようにするため。フォルダは0700。Windowsでは、フォルダの権限に従う。

### 操作(R36)

画面は、次の要求を `POST` で送る。中身はJSONで、4KBまで。どれも5秒の期限を付け、失敗なら、何に失敗したかの文をJSONで返す(R36.8)。

| 要求 | 中身 | 呼ぶ関数 |
|---|---|---|
| `/api/hotkey` | `id` | `TriggerHotkey` |
| `/api/expression` | `file`、`active` | `SetExpression`。成功したら `run` に取り直しを頼む |
| `/api/tint` | `color`(`#rrggbb`。空なら元に戻す) | `TintArtMeshes`(`All`)。元に戻すときは白 |
| `/api/wind` | `on`、`strength` | `HoldPhysics`、`Hold.Set`、`Hold.Stop` |
| `/api/permission` | なし | 4で待っている `run` を進める |

- 使える段階でなければ、送らずに失敗を返す
- 応答がないか、途中で切れたときは、実行されたかもしれないことも伝える。表情は、失敗しても取り直す
- 頼んだ画面が閉じても、操作は途中でやめない。VTube Studioには届いていて、ほかの画面に結果を示すため
- 風の操作は、専用のロックで1つずつ行う。順番を待つ時間も、5秒に含める。2つの画面から同時に有効にしても、`Hold` は1つだけになる
- 風を始めたら、`Hold.Done` を待つ係を1つ作る。自分で `Stop` したときを除き、`Err` の文を示して無効にする(R36.7)
- 全体の風(`Wind`)だけを上書きする。組の倍率を使わないので、モデルを切り替えても続く。切り替えの間や、物理演算のないモデルでは終わることがあり、そのときはR36.7で示す
- つまみと色は、動かしている間、画面が前の応答を待ってから最新の値だけを送る。古い値をためない。送っている間は、届いた状態でつまみを上書きせず、終わってから合わせる
- 「元に戻す」と風のスイッチは、使える段階なら、いつでも押せる。期限の後に色が付いたことや、物理演算が有効に戻ったことに、気づけない場合があるため

### 通知(R37.1、R37.2)

- モデルの通知が届いたら、一覧と状態を取り直し、色を「なし」にする。切り替えでは取り外しと読み込みの2件が届くので、2回取り直す
- ホットキーの通知が届いたら、記録に足し、0.1秒後に一覧と状態を取り直す。実機では、通知のすぐ後でも新しい状態が返るので(T74)、待つのは、続けて届いた通知をまとめるため。待つ間に次の通知が届いたら、待ち直す

### 安全(R38)

| 守ること | 方法 |
|---|---|
| 画面のファイルの種類 | `.js` などの種類を、自分で決めて返す。Windowsでは、PCの設定で変わることがあるため |
| ほかの機器から使えない | `127.0.0.1` だけで待ち受ける |
| ほかのサイトからの操作を断る | 標準の `http.CrossOriginProtection`。`Sec-Fetch-Site` と `Origin` を見る |
| 名前の付け替え(DNSリバインディング)で、ほかのサイトが同じサイトのふりをする | `Host` が `127.0.0.1` か `localhost` で、ポートが同じ要求だけを受ける。`/events` を含むすべての要求で見る |
| ほかのサイトが、この画面を埋め込んで重ね、利用者に押させる | `Content-Security-Policy` の `frame-ancestors 'none'`。押した要求は同じサイトからに見えるので、上の2つでは防げない |
| 名前に入ったHTML | 画面は `textContent` だけで文字を入れる。加えて `Content-Security-Policy: default-src 'self'` で、埋め込みのスクリプトを動かさない |
| トークン | `state` と失敗の文に入れない。ライブラリの失敗の文では伏せられている(Q1) |

操作は `POST` だけで受ける。`CrossOriginProtection` は `GET` を通すため。

### 試すための指定(R39)

`-demo` なら、`vtstest.NewServer` を始め、そのURLにつなぐ。トークンは読み書きしない。`-vts` と一緒なら、起動せずに失敗とする。

用意するものは、モデル2つ、表情2つ、ホットキー4つ(表情の切り替え、アニメーション、モデルの切り替え)。偽のサーバーは自動で通知を送らないので、1つの係が0.1秒ごとに `Triggered` を見て、次を補う。

- `HotkeyTriggeredEvent` を `Emit` で送る
- 表情のホットキーなら表情を、モデルの切り替えならモデルを、`SetModels` で変え、`ModelLoadedEvent` を送る

表情の状態は、画面からも変わる。この係は、変える前の状態を、偽のサーバーにつないだ専用の `vts.Client` で調べる。

### goroutineと終わり方(R35.9、Q3)

| 係 | 数 | 終わるとき |
|---|---|---|
| `run` | 1 | 全体の `ctx` が終わる |
| 風の終わりを待つ | 風が有効なら1 | `Hold.Done` |
| `http.Server` と、`/events` の応答 | 1と、画面の数 | `Shutdown`。`/events` は全体の `ctx` で終わる |
| お試しの通知を補う | `-demo` なら1 | 全体の `ctx` が終わる |

Ctrl+Cで全体の `ctx` を終え、`Client.Close`(風を保つことも終わる)と `Shutdown` を同時に行う。4.5秒で終わらなければ、待たずに終わる。`Client.Close` は、相手の返事がないと5秒近くかかるため。

### 試し方

- Goの部分は、偽のサーバーと `httptest` で試す。待つ長さ(5秒、0.1秒)は `app` の項目にし、テストでは短くする
- 画面の部分は、`-demo` で動かし、手元のブラウザで確かめる(名前にHTMLを入れたモデル、アプリの停止と再開、2つの画面)。JavaScriptのテストの道具は足さない。自動テストでは、画面のファイルが配られることと、HTMLを組み立てる書き方(`innerHTML` など)がないことだけを見る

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
| 物理演算に、`Hold` とは別の型を作る | 同じ5つの操作と、同じ説明が2組になる。`Subscription[E]` と同じく、型引数で足りる |
| 物理演算の組の指定を、IDと値の組の一覧で受け取る | 同じ組を2回書けて、VTube Studioの失敗になる |
| 上書きの時間を、範囲の端の値に直して送る | 10秒を頼んだ人が、5秒で戻ることに気づけない |
| `ChangeEffects` で、画面効果の今の有効か無効かを調べてから送る | 要求が増え、調べた後に利用者が変えると、それを戻してしまう |
| 効果の設定の値を、種類ごとの型で受け取る | 種類が6つあり、公式も文字で受け取る。一覧の値を、そのまま渡して戻せるほうが使いやすい |
| 画面効果の3つの操作を、1つの関数にする | プリセットと値は同時に指定できない。分ければ、誤った組み合わせを書けない |
| `SetNDI` で、指定のない項目を今の値で埋める | 要求が増え、3秒の間隔に当たることがある |
| 値を保つ間、利用者の `ctx` を使い続ける | 最初の送信に期限を付けると、期限が来たときに保つことも終わってしまう |
| 送信が失敗しても、保つことを続ける | 失敗に気づきにくく、他のプラグインとの取り合いになる |
| 接続ごとに1つだけ保ち、値を混ぜる | 1つの誤りで、関係のない値も止まる |
| `Set` で、変えた値だけを渡す | やめたい値を消す方法が別に必要になる |
| `Weight` を `float64` にし、0を「指定なし」とする | 0を送れない |
| 通知をコールバックで渡す | 遅い関数が読む係を止めるか、際限なくたまる。チャネルなら `select` で他と一緒に待てる |
| `Subscribe(ctx, 種類の名前)` で、中身をJSONのまま渡す | 項目名の誤りに、ビルドで気づけない |
| 通知を、すべての種類で1つのチャネルにする | 毎フレーム届く種類(段階5)が、他の種類を押し出す |
| 受け取りが遅いとき、登録を終わらせる | 一瞬の遅れで、配信中の動きが止まる |
| つなぎ直すたびに新しい `Client` を渡す | 利用者が、使っている場所すべてを入れ替える必要がある |
| 切れている間の要求をためて、後で送る | 古い操作が、数分後にまとめて実行される |
| `Done` を、切れるたびに閉じる | 1度しか閉じられない。`Done` の意味が設定で変わる |
| 残りの命令すべてを `Request` だけで使えるようにする | 項目名の誤りに、ビルドで気づけない。よく使うものには専用の関数を作る |
| `Request` で、受け取る型を利用者が渡す(`any` に読み込む) | 必要な項目がないことに気づけない。JSONのまま渡せば、確かめ方を利用者が選べる |
| `LoadModel` の空のIDを、公式と同じく取り外しにする | IDの取り忘れで、配信中のモデルが消える |
| `MoveModel(ctx, x, y, 角度, 大きさ, 時間)` のように数を並べる | 取り違えてもビルドが通る。「変えない」を表せない |
| `Expressions(ctx, details bool)` | 呼ぶ所を読んでも、`true` の意味が分からない |
| 時間を秒の `float64` で受け取る | `time.Duration` なら単位を間違えず、NaNにもならない |
| つなぎ直した後に、色を付け直す | どの色が今も必要かを、ライブラリは判断できない |
| 置いたアイテムを、初めは残す(公式の項目名のとおり) | プラグインが落ちると、画面に残る。公式は片付けるよう求めている |
| つなぎ直した後に、アイテムを置き直す | 利用者が消したものまで戻る。どれが今も必要かを、ライブラリは判断できない |
| `LoadItem` で、許可がなければ自動で許可を求める | 予告なしに画面が出る |
| `MoveItems` が、一部の失敗を結果の中だけで伝える | 結果を見ないコードが、失敗に気づけない |
| `MoveItem` と `MoveItems` を分ける | 可変長の引数で、どちらも同じ書き方になる |
| `UnloadItems` の `ItemMatch{}` を「すべて」とする | 指定を忘れると、利用者のアイテムまで消える |
| 中央、でたらめ、指定の位置を、別々の型か関数にする | クリックの通知の位置を、そのまま渡せなくなる |
| 許可の拒否と選択の取り消しを、成功の結果の中で伝える | トークンの拒否(`ErrTokenDenied`)と扱いが違ってしまう |
| `vtstest` で、アイテムの要求を種類ごとの型にして返す | 5種類あり、型が増える。JSONなら公式文書とそのまま比べられる |
| `vtstest` に、顔や動作の情報の専用の型を作る | `Respond` で表せる |
| `vtstest` に許可の結果専用の関数を作る | `Fail` と `Silence` で表せる |
| 見本アプリを、コマンドで操作する道具にする | 通知と、値を保つ機能を、1つの画面で見せられない |
| 見本アプリを、別のモジュールにする | 手元のライブラリと合わせて試せず、版の管理も増える。外部のライブラリを足さないので、分ける理由がない |
| 画面への配信にWebSocketを使う | 送るのは片方向だけ。`EventSource` なら、つなぎ直しもブラウザが行う |
| 画面へ、変わった所だけを送る | 遅い画面と、つなぎ直した画面で、抜けを埋めるしくみが要る。全体でも数KBほど |
| 画面にReactなどを使う | 外部のライブラリと、Node.jsでの組み立てが要る(Q4) |
| 画面のほかのサイトからの操作を、秘密の文字列で防ぐ | 標準の `CrossOriginProtection` で足りる |
