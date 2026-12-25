# 決定事項(2026-12-24)

## 目的

- AIを使って開発した実績として、Web系の企業に見せる
- 見せる点: APIの対応率、テスト、使いやすさ。利用者の数は多くない見込み
- GoのVTube Studio用ライブラリは、GitHubとpkg.go.devの検索では見つからなかった。APIを直接使う小さなアプリは5つあった

## 技術スタック

| 項目 | 決定 | 理由 |
|---|---|---|
| 言語 | Go。`go.mod` は 1.26.0 | 使うライブラリの下限が1.26。サポート中の1.26と1.27の両方で試す |
| WebSocket | `github.com/coder/websocket` v1.8.17 | 標準ライブラリにない。`context` で中断でき、2026年12月も更新されている。`gorilla/websocket` は最後の公開版が2024年6月 |
| JSON | 標準の `encoding/json` | 知らない項目を無視する動きが、公式の求める互換性と合う |
| テスト | 標準の `testing` と `testing/synctest` | 1秒ごとの再送や再接続を、待たずに試せる |
| 偽のサーバー | 自作の `vtstest` パッケージとして公開 | 本体なしで試せる。利用者も自分のテストに使える |
| 検査 | `gofmt`、`go vet`、`-race`、`govulncheck` | 追加の設定がいらない |
| 自動テスト | GitHub Actions(Linux、Windows、macOS) | |
| 仕様駆動 | `.claude/skills/` の自作skillと `trace.go` | `obslogdiff` で使った実績がある。要件とテストの対応を機械で確かめられ、Node.jsもいらない |
| ライセンス | MIT | |

### 選ばなかったもの

- **OpenSpec:** Node.jsが必要で、要件番号とテストの照合もない
- **testify:** 標準の `testing` で足りる
- **JSONの型の自動生成:** 公式に機械で読める定義がなく、説明文と例しかない

### 試して確かめたこと

`coder/websocket` をメモリ上の接続(`net.Pipe`)と `synctest` で動かし、0.5秒ごとの送信1時間分(7,200回)が約0.2秒で終わった。`-race` でも問題なし。書き方は `.claude/skills/go-test/references/synctest.md`。

WSL(ミラーモード)から、Windowsの `127.0.0.1:8001` で待ち受けた一時的な受け口につながった(2026-12-25)。同じ日に、VTube Studio 1.35.10本体ともつながった。

同じ環境では、誰も待ち受けていない8001番への接続は、拒否ではなく応答なしになる。初期設定のままでは待ち時間が長いので、`Dial` には期限を付ける。

## 他の言語のSDKとの比較

公式ページに載っている5つについて、動きの違いと不具合報告を調べた(2026-12-24)。コードは写していない。

| SDK | 言語 | 確認した版 |
|---|---|---|
| [VTubeStudioJS](https://github.com/Hawkbat/VTubeStudioJS) | TypeScript | `7f964fd` |
| [VTS-Sharp](https://github.com/FomTarro/VTS-Sharp) | C# | `d3b2e70` |
| [vtubestudio-rs](https://github.com/walfie/vtubestudio-rs) | Rust | `ce34d5c` |
| [pyvts](https://github.com/Genteki/pyvts) | Python | `54263f4` |
| [coovts](https://github.com/lgc2333/coovts) | Python | `ff413f4` |

| 見つけたこと | 決定 | 要件 |
|---|---|---|
| APIがオフのままで、原因が分からなかった報告がある(pyvts #42) | 失敗の文で確かめる点を伝える | R1.6、R5.2 |
| `localhost` でつながらず、IPv4のアドレスならつながった報告がある(VTubeStudioJS #16) | IPv4とIPv6の両方を試す | R1.7 |
| VTS-Sharpの上限は10MB。`coder/websocket` の初期設定は32,768バイト | 10MiBまで受け取る | R2.8 |
| pyvts以外の4つは、保存済みトークンの確認から取り直しまでを自動で行う | 利用者が選んだときだけ行う | R4.7、R4.8 |
| 時間切れなど、トークンと関係ない失敗でも取り直すSDKがある(VTubeStudioJS、VTS-Sharp) | 無効と分かったときだけ取り直す | R4.9、R4.10 |
| pyvts以外の4つは、切断を利用者に知らせる | 知らせる | R6.8 |
| pingで接続を確かめるSDKがある | 20秒ごとに確かめる | R6.7 |
| 通信の内容を、トークンも含めて記録するSDKがある(vtubestudio-rsのdebugログ) | 記録しない | Q1 |
| 要求の時間切れを初めから持つSDKがある(1秒、30秒)。5秒では許可の画面に間に合わないという報告がある(VTubeStudioJS #4) | 持たない。利用者が `context` で決める | R2.6 |
| pyvts以外の4つは、自動で再接続する | 段階4で行う | なし |

## 段階

小さく作り、段階ごとに動く版を残す。

| 段階 | できること |
|---|---|
| 1 | 接続、状態の確認、トークンの取得と認証、エラーの判別 |
| 2 | ホットキーの一覧と実行(他のモデルとLive2Dアイテムを含む)、モデルの一覧、置いたアイテムの一覧 |
| 3 | パラメータの送信と、自動の再送 |
| 4 | 通知の受け取り、切れたときの再接続 |
| 5 | 残りの命令と通知(命令39種類、通知16種類) |
| 6 | 見本アプリ、公式ページの一覧への掲載依頼 |

`vtstest` は段階1から、その段階で必要な分だけ作る。段階2が終わったら v0.1.0 を公開する。

## 未確認

- 実機での長時間の接続(45秒までは確認済み)と、Windows以外の実機
- `apiVersion` が 1.0 以外になる時期
