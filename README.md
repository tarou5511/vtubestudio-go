# vtubestudio-go

Unofficial Go client library for the [VTube Studio](https://denchisoft.com/) API. [English summary](#english)

[VTube Studio](https://denchisoft.com/) の公開APIをGoから使うためのライブラリ(非公式)。

できるのは、接続と認証、ホットキーの一覧と実行、モデルと置いたアイテムの一覧、モデルの切り替えと移動、表情、ArtMeshの色と選択、アイテムを置く・動かす・モデルに固定する操作、物理演算の上書き、画面効果、NDIの設定、パラメータの操作、通知の受け取り、切れたときの自動の再接続です。VTube Studio 1.35.10で動くことを確かめました。ただし、動くアイテムの再生と停止、アイテムをすべて消す操作は、まだ偽のサーバーでしか試していません。追跡、背景、モデルの設定の通知は、登録できることだけを確かめ、届く所までは試していません。目的と設計の判断は [docs/decisions.md](docs/decisions.md) にあります。

版の番号が0で始まる間は、公開する名前や動きが変わることがあります。

## 使い方

Go 1.26以降が必要です。VTube Studioの設定で「Allow Plugin API access」をオンにしておきます。

```
go get github.com/tarou5511/vtubestudio-go
```

パッケージの名前は `vts` です。

```go
import vts "github.com/tarou5511/vtubestudio-go"
```

```go
c, err := vts.Dial(ctx, nil) // ws://localhost:8001
if err != nil {
	return err
}
defer c.Close()

// 初回は、VTube Studioに許可を求める画面が出る
plugin := vts.Plugin{Name: "My Plugin", Developer: "My Name"}
token, err := c.Login(ctx, plugin, saved)
if token != saved {
	save(token) // 保存先は自分で決める
}
if err != nil {
	return err
}

// 今のモデルのホットキーを、名前かIDで実行する
_, err = c.TriggerHotkey(ctx, "Smile")
```

値を送るだけだと約1秒で元に戻るので、続けるには `HoldParameters` で保ちます。

```go
hold, err := c.HoldParameters(ctx, vts.Injection{Values: []vts.ParameterValue{
	{Name: "FaceAngleX", Value: 12.3},
}})
if err != nil {
	return err
}
defer hold.Stop()

// 値を変える。すぐに戻るので、毎フレーム呼んでもよい
err = hold.Set(vts.Injection{Values: []vts.ParameterValue{
	{Name: "FaceAngleX", Value: -5},
}})
```

通知は、チャネルで受け取ります。

```go
hotkeys, err := c.SubscribeHotkeyTriggered(ctx, vts.HotkeyFilter{})
if err != nil {
	return err
}
for e := range hotkeys.Events() { // 登録が終わるとループも終わる
	fmt.Println(e.Name)
}
return hotkeys.Err()
```

アイテムは、置いて、動かして、消せます。

```go
item, err := c.LoadItem(ctx, "hat.png", vts.ItemOptions{X: new(0.5), Size: new(0.3)})
if err != nil {
	return err
}
// 1秒かけて動かす。書かない項目は変わらない
_, err = c.MoveItems(ctx, vts.ItemMove{ID: item.ID, X: new(-0.5), Duration: time.Second})
```

接続するときに `Reconnect` を選ぶと、VTube Studioを起動し直しても、認証、通知、保っている値が自動で続きます。

```go
c, err := vts.Dial(ctx, &vts.Options{Reconnect: true})
```

切れたときに待っていた要求は失敗し、自動では送り直しません。つなぎ直しは、`Close` を呼ぶまで続きます。ただし、次の2つは自動では続きません。

- トークンが無効になっていたら、つなぎ直しをやめます。`Done` が閉じ、`Err` で原因が分かります
- 通信が途切れるなどして5秒応答がないと、値を保つことだけが終わります。`Hold` の `Done` と `Err` で分かります

| したいこと | 関数 |
|---|---|
| 今のモデルのホットキーを調べる、実行する | `Hotkeys`、`TriggerHotkey` |
| 他のモデルのホットキーを調べる(実行はできない) | `Models`、`ModelHotkeys` |
| 画面に置いたLive2Dアイテムのホットキーを調べる、実行する | `Items`、`ItemHotkeys`、`TriggerItemHotkey` |
| 今のモデルを調べる、切り替える、取り外す、動かす | `CurrentModel`、`LoadModel`、`UnloadModel`、`MoveModel` |
| 表情を調べる、切り替える | `Expressions`、`ExpressionDetails`、`Expression`、`SetExpression` |
| ArtMeshを調べる、色を付ける、利用者に選んでもらう | `ArtMeshes`、`TintArtMeshes`、`SelectArtMeshes` |
| アイテムを調べる(置いたもの、PCのファイル、置けるか) | `Items`、`ItemFiles`、`ItemSlots` |
| アイテムを置く、消す | `LoadItem`、`LoadItemImage`、`UnloadItems`、`UnloadAllItems` |
| アイテムを動かす、モデルの部品の間に挟む、見た目を変える | `MoveItems`、`SortItem`、`ControlItem` |
| アイテムをモデルに固定する、外す | `PinItem`、`UnpinItem` |
| 追加の許可を求める、調べる | `RequestPermission`、`Permissions` |
| 物理演算を調べる、しばらく上書きする、上書きし続ける | `Physics`、`OverridePhysics`、`HoldPhysics` |
| 画面効果とプリセットを調べる | `PostProcessing`、`Effects`、`PostProcessingPresets` |
| 画面効果を有効か無効にする、変える、プリセットを読み込む | `SetPostProcessing`、`ChangeEffects`、`LoadPostProcessingPreset` |
| NDIの設定を調べる、変える | `NDI`、`SetNDI` |
| パラメータの値を1回送る、保つ | `InjectParameters`、`HoldParameters` |
| パラメータと今の値を調べる | `Parameters`、`Parameter`、`Live2DParameters` |
| 顔が見つかっているか、動作の情報、フォルダ、光の色を調べる | `FaceFound`、`Statistics`、`Folders`、`SceneLighting` |
| 自分用のパラメータを作る、消す | `CreateParameter`、`DeleteParameter` |
| 通知を受け取る: モデル | `SubscribeModelLoaded`、`SubscribeModelMoved`、`SubscribeModelOutline`、`SubscribeModelAnimation`、`SubscribeModelConfigChanged` |
| 通知を受け取る: そのほか | `SubscribeHotkeyTriggered`、`SubscribeTrackingStatus`、`SubscribeBackgroundChanged`、`SubscribePostProcessing`、`SubscribeCubismEditor`、`SubscribeItem`、`SubscribeModelClicked`、`SubscribeTest` |
| 専用の関数がない要求と通知を、名前とJSONで使う | `Request`、`SubscribeRaw` |
| 切れたことと、つなぎ直したことを知る | `StateChanges` |

`LoadModel` は、読み込みが終わる前に戻ります。終わったことは `SubscribeModelLoaded` で分かります。続けて切り替えるには、2秒空ける必要があります。

ArtMeshに付けた色は、接続が切れると元に戻ります。`Reconnect` を選んでも、付け直しません。

`LoadItem` と `LoadItemImage` で置いたアイテムも、接続が切れると消え、置き直しません。残すには `ItemOptions` の `KeepAfterDisconnect` を真にします。`LoadItemImage` は、先に `RequestPermission` で許可をもらう必要があり、初めは画像ごとに利用者に確かめる画面が出ます。

`ChangeEffects` と `LoadPostProcessingPreset` は、画面効果が無効なら有効にします。無効のままにするには `KeepOff` を真にします。変えた画面効果とNDIの設定は、接続を閉じても残り、ライブラリは元に戻しません。戻すには、変える前の値を調べておきます。

物理演算は、`HoldPhysics` をやめるか、つなぎ直さずに接続が終わると、長くて2秒で利用者の設定に戻ります。`OverridePhysics` の上書きは、接続が切れても、指定した時間だけ続きます。

モデルのLive2Dパラメータ(`ParamAngleX` など)には、直接送れません。最初からあるパラメータか自分で作ったパラメータに送り、VTube Studioの画面でモデルに割り当てます。

## 見本アプリ

ブラウザから今のモデルを操作する、手元の操作盤です。VTube Studioがなくても、`-demo` で試せます。

```
go run github.com/tarou5511/vtubestudio-go/examples/panel@latest -demo
```

このリポジトリを取得しているなら、`go run ./examples/panel -demo` でも動きます。

![操作盤の画面。ホットキー、表情、色、風の操作と、実行されたホットキーの記録が並ぶ](docs/panel.png)

`http://127.0.0.1:8787` を開くと使えます。`-demo` を外すと、本物のVTube Studioにつながり、初回は許可を求める画面が出ます。もらったトークンは、利用者ごとの設定のフォルダに、暗号化せずに保存します。

| 指定 | 意味 |
|---|---|
| `-demo` | VTube Studioの代わりに、偽のサーバーで動かす |
| `-port 9000` | 画面のポートを変える(初めは8787) |
| `-vts ws://localhost:8001` | VTube Studioの接続先を変える |

[examples/panel](examples/panel) には、認証とトークンの保存、通知、値を保つこと、つなぎ直しを、1つのアプリで組み合わせる書き方があります。画面は同じPCからだけ使え、ほかのWebサイトからの操作は断ります。画面はいくつ開いても同じ状態を示しますが、1つのブラウザで開くのは5つまでにしてください。ブラウザの同時接続の上限(多くは6)に達すると、操作が送られません。

## テスト

VTube Studioがなくても、`vtstest` パッケージの偽のサーバーでテストできます。動く例は [example_test.go](example_test.go) にあります。

## English

`vtubestudio-go` is an unofficial Go library for the VTube Studio public API. It covers hotkeys, models, expressions, ArtMesh tinting, items, physics, post-processing effects, NDI, tracking parameters and events. It can reconnect automatically and resume your event subscriptions and held values.

Requires Go 1.26 or later. Turn on "Allow Plugin API access" in the VTube Studio settings first.

```
go get github.com/tarou5511/vtubestudio-go
```

```go
package main

import (
	"context"
	"log"

	vts "github.com/tarou5511/vtubestudio-go"
)

func main() {
	ctx := context.Background()
	c, err := vts.Dial(ctx, nil) // ws://localhost:8001
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	// The first login asks the user for permission in VTube Studio.
	// Save the returned token and pass it instead of "" next time.
	plugin := vts.Plugin{Name: "My Plugin", Developer: "My Name"}
	if _, err := c.Login(ctx, plugin, ""); err != nil {
		log.Print(err)
		return
	}
	if _, err := c.TriggerHotkey(ctx, "Smile"); err != nil { // name or ID
		log.Print(err)
	}
}
```

To try the sample control panel without VTube Studio, run this and open `http://127.0.0.1:8787`:

```
go run github.com/tarou5511/vtubestudio-go/examples/panel@latest -demo
```

The `vtstest` package provides a fake server for testing your plugin without VTube Studio. The library was tested with VTube Studio 1.35.10; a few features (playing and stopping animated items, unloading all items, and the tracking, background and model config events) have not been fully verified against the real app. The API may change while the version is 0.x. The rest of the documentation and the sample panel are in Japanese.

## ライセンス

[MIT](LICENSE)
