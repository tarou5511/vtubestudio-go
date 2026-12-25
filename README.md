# vtubestudio-go

[VTube Studio](https://denchisoft.com/) の公開APIをGoから使うためのライブラリ(非公式)。

**開発中です。** 今できるのは、接続と認証、ホットキーの一覧と実行、モデルと置いたアイテムの一覧です。接続と認証は、VTube Studio 1.35.10で動くことを確かめました。予定は [docs/decisions.md](docs/decisions.md) にあります。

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

| したいこと | 関数 |
|---|---|
| 今のモデルのホットキーを調べる、実行する | `Hotkeys`、`TriggerHotkey` |
| 他のモデルのホットキーを調べる(実行はできない) | `Models`、`ModelHotkeys` |
| 画面に置いたLive2Dアイテムのホットキーを調べる、実行する | `Items`、`ItemHotkeys`、`TriggerItemHotkey` |

VTube Studioがなくても、`vtstest` パッケージの偽のサーバーでテストできます。動く例は [example_test.go](example_test.go) にあります。

## ライセンス

[MIT](LICENSE)
