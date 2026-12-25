# 公式APIで確認した決まり

- 確認元: [DenchiSoft/VTubeStudio](https://github.com/DenchiSoft/VTubeStudio)(MIT)
- 確認した版: `edc695a39ebc99b740c5898b519bb529a7cff6eb`(2026-11-09)
- 確認日: 2026-12-24

「実機」と書いた動きは、VTube Studio 1.35.10(Windows、WSLから接続)で2026-12-25に確かめた。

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
- 成功の応答の `messageType` は、要求の名前の `Request` を `Response` に変えたもの(README にある命令で確認)
- 失敗は `messageType` が `APIError` で、`data` に `errorID` と `message` が入る。番号の一覧は確認元の `Files/ErrorID.cs`
- 共通の番号: 0 内部エラー、1 APIが無効、2 JSONの誤り、3 `apiName` の誤り、4 `apiVersion` の誤り、5 `requestID` の誤り、6 種類がない、7 知らない種類、8 未認証、9 許可不足
- 実機: 認証前は、種類がないか知らない種類でも、6番や7番ではなく8番が返る
- 実機: `requestID` が65文字だと5番が返り、応答には別の `requestID` が付く。64文字は使える
- **未確認(公式に記載なし):** 応答の順番、メッセージの大きさの上限、要求全体の回数制限

## 状態の確認

- `APIStateRequest`(`data` なし)の応答は `active`、`vTubeStudioVersion`、`currentSessionAuthenticated`
- 公式は、つないだ後に最初に試す要求として紹介している
- 実機: 認証前でも使える。8番のエラー文にも、認証前に送れるのは状態の確認、トークンの要求、認証の3つだけとある
- **未確認(公式に記載なし):** `active` の正確な意味

## 認証

- `AuthenticationTokenRequest` でトークンをもらう。VTube Studioに許可を求める画面が出る
- `pluginName` と `pluginDeveloper` は3〜32文字。`pluginIcon` は省略でき、128x128のPNGかJPGをBase64にしたもの
- 拒否されると `APIError` の50番。利用者が後から許可を取り消したときも、どの要求にも50番が返り、認証し直してよい。別の許可待ちがあると51番
- トークンは最大64文字のASCII。保存して使い回せる
- 接続のたびに `AuthenticationRequest` を送る。名前は、トークンをもらったときと同じにする
- トークンが無効なら、エラーではなく `authenticated: false` が返る
- 名前、開発者名、アイコンの誤りは52、53、54番。認証の要求でトークン、名前、開発者名がないと100、101、102番。実機: 空の文字でも同じ番号が返る
- `AuthenticationResponse` には `authenticated` と `reason`(理由の文)が入る
- 実機: 許可すると、許可した後に応答でトークンが届く。同じトークンは、つなぎ直しても使える
- 実機: 拒否すると50番が返り、接続は保たれる。前に許可したのと同じ名前でも、トークンを求めるたびに許可の画面が出る
- 実機: 許可の画面が出ている間に、別の接続からトークンを求めると51番が返る
- 実機: 許可を待つ接続を閉じても、許可の画面は残る。後から許可もできる
- 実機: 名前が2文字(日本語でも)なら52番。33文字の英字は、公式の上限を超えるのに52番にならず、許可の画面が出た
- **未確認:** 許可の画面の時間切れ、33文字の名前でトークンが届くか、日本語の名前の上限
- 認証が必要な要求を先に送ると8番、許可が足りないと9番

## パラメータの送信

- `InjectParameterDataRequest`。同じ値でも**1秒に1回以上**送らないと、元の値に戻る
- 値は -1000000〜1000000、`weight` は 0〜1。範囲外の値や、ないパラメータはエラー
- 1つのパラメータに書けるプラグインは同時に1つ

## 通知

- `EventSubscriptionRequest` で種類ごとに登録と解除をする
- 同じ種類を2回登録すると、新しい設定で上書きされる
- 切断すると、登録はすべて消える。再接続したら登録し直す必要がある

## 他のSDKから分かったこと

公式の記載はなく、「実機」と書いたもの以外は、**このプロジェクトの実機では未確認**。確認日: 2026-12-24。

- トークンの要求には、利用者が許可の画面に答えた後で応答が届く(実機でも同じ。[VTubeStudioJS #19](https://github.com/Hawkbat/VTubeStudioJS/issues/19) の通信記録)
- 別のPCからつなぐと、最初の応答に約5秒かかった例がある(同上)
- 認証が `false` になった後、同じ接続でトークンを取り直して認証する作りのSDKが複数ある(VTubeStudioJS、VTS-Sharp、vtubestudio-rs)
- 省略できる項目を `null` で送ると、0として扱われた例がある([vtubestudio-rs #34](https://github.com/walfie/vtubestudio-rs/pull/34))。指定のない項目は、項目ごと送らない
- 1時間以上つないだ後に切れた報告がある([VTS-Sharp #3](https://github.com/FomTarro/VTS-Sharp/issues/3)、原因は不明)
- coovtsは、20秒ごとにpingを送る通信ライブラリを初期設定のまま使い、VTube Studio 1.35.10で確かめたと書いている。実機: 20秒ごとのpingを送り、45秒間何も要求しなくても切れなかった
