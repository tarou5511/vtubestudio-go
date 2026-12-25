# vtubestudio-go

[VTube Studio](https://denchisoft.com/) の公開APIをGoから使うためのライブラリ(非公式)。

**開発中です。** 今できるのは、接続と認証、ホットキーの一覧と実行、モデルと置いたアイテムの一覧、パラメータの操作、通知の受け取り、切れたときの自動の再接続です。通知と再接続のほかは、VTube Studio 1.35.10で動くことを確かめました。予定は [docs/decisions.md](docs/decisions.md) にあります。

## 使い方

Go 1.26以降が必要です。VTube Studioの設定で「Allow Plugin API access」をオンにしておきます。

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
| パラメータの値を1回送る、保つ | `InjectParameters`、`HoldParameters` |
| パラメータと今の値を調べる | `Parameters` |
| 自分用のパラメータを作る、消す | `CreateParameter`、`DeleteParameter` |
| 通知を受け取る(モデルの読み込み、ホットキーの実行、試験用) | `SubscribeModelLoaded`、`SubscribeHotkeyTriggered`、`SubscribeTest` |
| 切れたことと、つなぎ直したことを知る | `StateChanges` |

モデルのLive2Dパラメータ(`ParamAngleX` など)には、直接送れません。最初からあるパラメータか自分で作ったパラメータに送り、VTube Studioの画面でモデルに割り当てます。

VTube Studioがなくても、`vtstest` パッケージの偽のサーバーでテストできます。動く例は [example_test.go](example_test.go) にあります。

## ライセンス

[MIT](LICENSE)
