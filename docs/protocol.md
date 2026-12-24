# 公式APIで確認した決まり

- 確認元: [DenchiSoft/VTubeStudio](https://github.com/DenchiSoft/VTubeStudio)(MIT)
- 確認した版: `edc695a39ebc99b740c5898b519bb529a7cff6eb`(2026-11-09)
- 確認日: 2026-12-24

ここにない動きは未確認。実装の前に確認元で確かめ、この文書に足す。

## 接続

- 初期設定は `ws://localhost:8001`。利用者がポートを変えられるので、接続先は変更できるようにする
- 応答は必ずテキスト。送る側もテキストを勧めている
- つながらない主な理由: ポートの違い、ファイアウォール、VTube Studioの「Allow Plugin API access」がオフ
- UDPの47779番に、2秒ごとに状態が送られる(APIがオフでも)

## 要求と応答

- 要求には `apiName`(`VTubeStudioPublicAPI`)、`apiVersion`(`1.0`)、`messageType` を入れる
- `requestID` は省略できる。ASCIIで1〜64文字。応答に同じ値が入る
- 応答には `timestamp`(ミリ秒)と `data` が入る
- 版を上げずに項目が増えることがある。**知らない項目で失敗してはいけない**
- 失敗は `messageType` が `APIError` で、`data` に `errorID` と `message` が入る。番号の一覧は確認元の `Files/ErrorID.cs`

## 認証

- `AuthenticationTokenRequest` でトークンをもらう。VTube Studioに許可を求める画面が出る
- `pluginName` と `pluginDeveloper` は3〜32文字。`pluginIcon` は省略でき、128x128のPNGかJPGをBase64にしたもの
- 拒否されると `APIError` の50番。別の許可待ちがあると51番
- トークンは最大64文字のASCII。保存して使い回せる
- 接続のたびに `AuthenticationRequest` を送る。名前は、トークンをもらったときと同じにする
- トークンが無効なら、エラーではなく `authenticated: false` が返る
- 認証が必要な要求を先に送ると8番、許可が足りないと9番

## パラメータの送信

- `InjectParameterDataRequest`。同じ値でも**1秒に1回以上**送らないと、元の値に戻る
- 値は -1000000〜1000000、`weight` は 0〜1。範囲外の値や、ないパラメータはエラー
- 1つのパラメータに書けるプラグインは同時に1つ

## 通知

- `EventSubscriptionRequest` で種類ごとに登録と解除をする
- 同じ種類を2回登録すると、新しい設定で上書きされる
- 切断すると、登録はすべて消える。再接続したら登録し直す必要がある
