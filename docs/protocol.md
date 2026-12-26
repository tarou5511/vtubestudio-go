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
- 実機: 応答は、送った順番に届くとは限らない
- **未確認(公式に記載なし):** メッセージの大きさの上限、要求全体の回数制限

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

## ホットキー

確認日: 2026-12-25(版は上と同じ)

- 一覧は `HotkeysInCurrentModelRequest`。`data` は省略でき、省略すると今のモデルの一覧が返る。`modelID` で他のモデル、`live2DItemFileName` でLive2Dアイテムの一覧も取れる
- 一覧の応答は `modelLoaded`、`modelName`、`modelID`、`availableHotkeys`。モデルが読み込まれていなければ、エラーではなく `modelLoaded: false` と空の一覧が返る
- 1件ごとに `name`、`type`、`description`、`file`、`hotkeyID`、`keyCombination`、`onScreenButtonID` が入る
- `type` は文字。一覧は確認元の `Files/HotkeyAction.cs`(24種類)で、後から増えることがある。知らない種類には `description` を見せるとよい
- `file` は、種類によってファイル名か背景の名前。他の種類では空の文字
- `keyCombination` は、安全のため今は**いつも空**
- `onScreenButtonID` は1〜8。割り当てがなければ -1
- 実行は `HotkeyTriggerRequest`。`hotkeyID` に、IDか名前(大文字と小文字を区別しない)を入れる。同じ名前が複数あると、画面の並びで最初の1つだけが動く。名前が空のホットキーはIDでしか動かせない
- 実行の応答の `hotkeyID` には、実行されたホットキーのIDが入る
- `itemInstanceID` に置いたアイテムのIDを入れると、そのアイテムで実行する。省略するか空なら、今のモデルで実行する。今のモデル以外のモデルは指定できない
- `modelID` と `live2DItemFileName` の両方を入れると、`modelID` だけが使われる。`modelID` を指定したときの `modelLoaded` は、そのモデルが今読み込まれているか。ないモデルは、`ErrorID.cs` では152番(`ModelIDNotFound`)だが、**実機では150番**(`ModelIDMissing`)。ないファイル名、大文字と小文字が違うファイル名、Live2D以外のアイテムのファイル名でも150番
- 実機: アイテムの一覧では、画面に置いてあっても `modelLoaded` は `false`。`modelID` にはアイテムのファイル名、`modelName` にはアイテムの中のモデルの名前が入る
- 実機: 読み込まれていないモデルの一覧も、`modelID` で取れる。ホットキーが1つもないモデルでは、空の一覧が返る
- 実機: 今のモデルの一覧の `modelName` は、他の命令と大文字と小文字が違うことがある(`akari` と `Akari`)。見分けるにはIDを使う
- 違うホットキーを続けて送ると、32個まで順番待ちに入り、5フレームに1つずつ実行される
- 実行のエラー: 200 順番待ちが満杯、201 モデルなし、202 見つからない、203 間隔が短すぎる、204 ホットキーの中身の誤り(ファイルがないなど)、205 今は実行できない状態(設定の画面が開いているなど)、206 原因不明、207と208 Live2Dアイテムに関するもの
- 同じホットキーを続けて実行できる間隔は、READMEでは5フレーム、`ErrorID.cs` では5秒と食い違う。**実機では、同じアニメーションを同時に2回送っても203番にならず**、約80ミリ秒(60fpsで5フレーム)ずつずれて実行された。0.1〜5秒の間隔でも失敗しなかった
- 実機: 応答は、順番待ちに入った時ではなく、実行の直後に届く。1つだけ送ると、送ってから2〜100ミリ秒ほど
- 実機: 見つからない名前でも順番待ちに入り、番が来てから202番が返る。33個目からは、すぐに200番が返る
- 実機: `hotkeyID` が空なら202番。名前の前の空白は無視される。アイテムにだけあるホットキーを今のモデルで(またはその逆で)実行しても202番
- 実機: 実行の応答は、後から送った他の要求の応答より遅く届くことがある
- **未確認:** 名前と、別のホットキーのIDが同じときにどちらが動くか。201、203、205、208番が返る場面。表情の種類での連続実行

## モデルとアイテムの一覧

確認日: 2026-12-25(版は上と同じ)

- モデルは `AvailableModelsRequest`(`data` なし)。応答は `numberOfModels` と `availableModels`。1件ごとに `modelLoaded`、`modelName`、`modelID`、`vtsModelName`、`vtsModelIconName`
- アイテムは `ItemListRequest`。`includeItemInstancesInScene` を `true` にしたときだけ、`itemInstancesInScene` に、置いたアイテムが入る
- 1件ごとに `fileName`、`instanceID`、`type` などが入る。同じファイルのアイテムを複数置けるので、`fileName` は重なるが、`instanceID` は重ならない
- `type` は `PNG`、`JPG`、`GIF`、`AnimationFolder`、`Live2D`。他に `Unknown` がありうる
- ファイル名は大文字と小文字を区別する
- `includeAvailableItemFiles` を `true` にすると、PCのファイルを読むので、VTube Studioが一瞬重くなることがある

## 今のモデル、切り替え、移動

確認日: 2026-12-26(版は上と同じ)

- `CurrentModelRequest`(`data` なし)。読み込みの途中も `modelLoaded` は `false` で、他の項目は空か0になる。`modelLoadTime` と `timeSinceModelLoaded` はミリ秒
- `modelPosition` は `positionX`、`positionY`(画面の端が -1 と 1)、`rotation`(度。応答ではいつも正)、`size`(-100〜100)
- `ModelLoadRequest` は `modelID` で切り替える。**空の `modelID` は、今のモデルの取り外しになる**(読み込まれていなければ何もしない)。2秒の間隔が必要で、設定の画面が開いているときと読み込みの途中は失敗する
- `MoveModelRequest` の必須は `timeInSeconds`(0〜2秒)と `valuesAreRelativeToModel`。省略した `positionX`、`positionY`、`rotation`、`size` は変わらない。位置は -1000〜1000、角度は -360〜360。移動の途中に次を送ると、置き換わる
- 番号: 150 IDなし、151 IDの形の誤り、152 見つからない、153 間隔が短い、154 今は変えられない、300 モデルなし、301 必須の項目なし、302 範囲外
- 実機(2026-12-26): 切り替えと取り外しの応答は、**終わる前に**届く(6〜26ミリ秒)。読み込みは、その後の0.3〜0.5秒で終わり、`ModelLoadedEvent` が届く。それまで `CurrentModelRequest` は `modelLoaded: false` を返す
- 実機: 取り外しの応答の直後(約0.1秒まで)は、`CurrentModelRequest` が `modelLoaded: false` でも、Live2Dパラメータと表情の一覧は、前のモデルの内容を返した
- 実機: 切り替えで、形の正しい(16進数32文字)ないIDは152番、形の誤ったIDは151番。ホットキーの一覧(150番)とは違う。取り外しにも2秒の間隔があり、短いと153番。失敗した要求は間隔に数えられなかった
- 実機: 移動の応答は、移動が終わる前に届く。動かす項目が1つもない要求も成功した。`timeInSeconds` がなければ301番、2秒を超える時間と範囲外の位置は302番。`rotation` は `360.0` で届くことがある
- 未確認: 154番が返る場面

## 表情

確認日: 2026-12-26(版は上と同じ)

- `ExpressionStateRequest` は `details`(真偽)と `expressionFile`。ファイル名を省略するか空にすると、すべて返す。`details` が `false` だと `usedInHotkeys` と `parameters` は空
- `ExpressionActivationRequest` は `expressionFile`、`active`、`fadeTime`(0〜2秒に収められる。省略すると0.25)。無効にするときの時間は、有効にしたときと同じになる
- 公式は、ホットキーのない表情を利用者が戻せなくなるので、ホットキーでの切り替えを勧めている
- 番号: 600と650 ファイル名の形の誤り(`.exp3.json` で終わらない)、601と651 見つからない、652 モデルなし
- 実機(2026-12-26): モデルがないとき、ファイル名を指定した状態の要求は、601番ではなく、成功(`modelLoaded: false`、空の一覧)になる。ファイル名は大文字と小文字を区別する。文書にない項目 `secondsSinceLastActive` が届く

## ArtMeshの一覧と色

確認日: 2026-12-26(版は上と同じ)

- `ArtMeshListRequest`(`data` なし)。`artMeshNames`、`artMeshTags`、`artMeshGroups`(`groupID`、`groupName`、`artMeshNames`)。組のIDは重ならないが、名前は重なることがある
- `ColorTintRequest` は `colorTint`(`colorR`、`colorG`、`colorB`、`colorA`。どれも必須で0〜255。`mixWithSceneLightingColor` は0〜1で、省略すると1)と `artMeshMatcher`(`tintAll`、`artMeshNumber`、`nameExact`、`nameContains`、`tagExact`、`tagContains`、`artMeshGroupIDExact`。どれも省略でき、どれかに合えば対象になる。大文字と小文字は区別しない)
- 白(4つとも255)にすると元に戻る。元より明るくはできない。**接続が切れると、その接続で付けた色はすべて元に戻る**
- 番号: 250 モデルなし、251 色か対象の指定なし、252 色の範囲外
- 実機(2026-12-26): 対象の指定が空か、`artMeshMatcher` がない要求は、251番ではなく、0個で成功した。`artMeshNumber` は0から数える(0で1個に合った)
- 実機: モデルがないとき、ArtMeshの一覧の応答には `artMeshGroups` がない
- 実機(2026-12-26): 色を付けた接続を切ると、元の色に戻った(画面で確認)

## 今の値と状態

確認日: 2026-12-26(版は上と同じ)

- `ParameterValueRequest` は `name`。応答は一覧の1件と同じ項目。なければ500番
- `Live2DParameterListRequest`(`data` なし)。公式の文は、モデルがないとき「エラーを返す」と「`modelLoaded` が `false` で一覧は空」の両方を書いている。実機(2026-12-26)では、エラーではなく後の方になる
- `FaceFoundRequest` は `found`、`StatisticsRequest` は `uptime`(ミリ秒)など、`VTSFolderInfoRequest` は6つのフォルダの名前。どれも `data` なし
- `SceneColorOverlayInfoRequest`(`data` なし)。重ねる色は0〜459で、255を超えることがある

## アイテムの操作

確認日: 2026-12-26(版は上と同じ)

- 一覧(`ItemListRequest`)の応答には、置けるか(`canLoadItemsRightNow`)、置ける数の上限、空いている順番(`includeAvailableSpots` が `true` のとき。-30〜30)、PCのファイル(`includeAvailableItemFiles` が `true` のとき。`fileName`、`type`、`loadedCount`)も入る。置いたアイテムの位置と大きさは入らない
- `ItemLoadRequest` は `fileName` で置き、`instanceID` と `fileName` を返す。`positionX`、`positionY` は -1000〜1000、`size` は0〜1(手で置くと約0.32)、`rotation`、`fadeTime` は0〜2秒、`smoothing` は0〜1。範囲外は757番。`order` が埋まっていると、空いている順番に置かれる。`failIfOrderTaken` が `true` なら756番
- `unloadWhenPluginDisconnects` を `true` にすると、接続が切れたときに消える。公式は、プラグインが自分のアイテムを片付けるよう求めている
- 画像のデータは `customDataBase64` で渡す。許可 `LoadCustomImagesAsItems` が必要で、なければ9番。PNG、JPG、GIFで、縦横64〜2048ピクセル、5MB未満、GIFは1024コマまで。`fileName` は英数字とハイフンの8〜32文字で、`.jpg`、`.png`、`.gif` で終わる。応答の `fileName` はVTube Studioが付けた別の名前で、VTube Studioを起動し直すまで使える
- `customDataAskUserFirst` が `true` なら、利用者に確認の画面を出し、答えるまで応答が来ない。断ると760番。同時に6つまでで、超えると759番。`customDataAskTimer` は秒数で、0以下なら時間切れなし、時間切れは断ったことになる。一度許した画像は、`customDataSkipAskingUserIfWhitelisted` が `true` なら確認しない
- `ItemUnloadRequest` は `unloadAllInScene`、`unloadAllLoadedByThisPlugin`、`instanceIDs`、`fileNames` で消す。`allowUnloadingItemsLoadedByUserOrOtherPlugins` が `false` なら、利用者や他のプラグインが置いたものは消さない。`unloadAllInScene` が `true` だと、他の項目はすべて無視される。見つからなくても失敗せず、消した一覧が空になる
- `ItemMoveRequest` は `itemsToMove` に64個まで(超えた分は無視される)。時間は0〜30秒に収められる。`positionX`、`positionY`、`size`、`rotation`、`order` は、-1000以下なら変えない。`setFlip` が `true` のときだけ `flip` が効く。`fadeMode` は `linear`、`easeIn`、`easeOut`、`easeBoth`、`overshoot`、`zip`。応答の `movedItems` に、アイテムごとの `success` と `errorID`(成功なら-1)が入る。一部が失敗しても、`APIError` にはならない
- `ItemAnimationControlRequest` は、明るさ、不透明度、1秒あたりのコマ数、コマの番号を変える。-1なら変えない。`setAnimationPlayState` が `true` のときだけ `animationPlayState` が、`setAutoStopFrames` が `true` のときだけ `autoStopFrames`(1024個まで。空なら取り消し)が効く。Live2Dのアイテムには使えない(851番)。動かない画像では、明るさと不透明度だけを変えられる(854番)
- `ItemSortRequest` は、アイテムをモデルの部品の間に挟む。`frontOn`、`backOn`、`setSplitPoint`、`setFrontOrder`、`setBackOrder`(`Unchanged`、`UseArtMeshID`、`UseSpecialID`)と、それぞれの値。後ろ側と分ける位置は、Live2Dのアイテムだけに効く。挟む先のArtMeshがなくても成功し、応答の `loadedModelHadRequestedFrontLayer` と `loadedModelHadRequestedBackLayer` で分かる
- `ItemPinRequest` は、アイテムを今のモデルに固定する。`pin` が `false` なら外す。`vertexPinType` は `Center`、`Random`、`Provided`(頂点3つと、合わせて1になる割合3つ)。`angleRelativeTo` は `RelativeToWorld`、`RelativeToCurrentItemRotation`、`RelativeToModel`、`RelativeToPinPosition`。`sizeRelativeTo` は `RelativeToWorld`(0〜1)、`RelativeToCurrentItemSize`(-1〜1を足す)。`artMeshID` が空なら、部品はでたらめに選ばれる
- 番号: 750 ファイル名なし、751 ファイルが見つからない、753 今は置けない、754 満杯、755 順番の誤り、756 順番が埋まっている、757 値の誤り、758 画像の誤り、759 確認の画面が多すぎる、760 利用者が断った、800 今は消せない、850〜854 見た目とアニメーション(850 見つからない)、900 見つからない、901 動き方の誤り、902 順番が埋まっているか誤り、903 今は順番を変えられない、1050 見つからない、1051 角度か大きさの種類の誤り、1052 モデルが違う、1053 ArtMeshがない、1054 位置の誤り、1250 見つからない、1251〜1254 挟み方の誤り、1255 今は変えられない
- 空いている順番は、公式の例では -30〜30 から、埋まっているものと0を除いたもの。`order` が埋まっていると、上の順番から先に、空いている所を探す
- 実機(2026-12-26、T52): 画像を、ファイル名とデータだけを指定して置くと、位置は中央(0, 0)、順番は空いていた1、反転、隠す効果、動かせない設定はなし、なめらかさは0になった。`unloadWhenPluginDisconnects` を省略すると、切れても残った
- 実機: `unloadWhenPluginDisconnects` が `true` のアイテムは、切れてから0.1〜0.2秒で消えた。`false` のものは残った
- 実機: 別のプラグインが置いたアイテムを、`allowUnloadingItemsLoadedByUserOrOtherPlugins` が `false` のままIDで指定すると、失敗にならず、消した一覧が空になった
- 実機: 置いた画像の `fileName` は `api_temp_item_77a75832_vts-survey.png` の形。同じ画像を同じ名前で3回置くと、3回とも同じ名前になった。種類は `PNG` で、`framerate`、`frameCount`、`currentFrame` はどれも -1
- 実機: ないIDの番号は、見た目 850、移動 900、固定を外す 1050、挟む 1250。移動では、残りのアイテムは動いた
- 実機: ArtMeshを選ぶ画面が開いている間は、アイテムを消す要求が800番になった
- 実機(2026-12-26、T64): `setFrontOrder` を `UseSpecialID` にすると、`FullyInFront` でも `FullyInBack` でも `loadedModelHadRequestedFrontLayer` は `true`。`setBackOrder` を `UseSpecialID`(`FullyInBack`)にすると、`loadedModelHadRequestedBackLayer` は `false`(1回だけ、後ろの側だけを変えて確認)
- 実機(T64): クリックの通知の位置をそのまま `ItemPinRequest` に渡すと、その部品に固定できた。残すように置いたアイテムは、つなぎ直した後も、自分のものとして消せた
- 未確認: `size` を省略したときの大きさ(一覧に入らない)。後ろの側に、あるArtMeshを指定したときの `loadedModelHadRequestedBackLayer`。動くアイテムの再生と停止。明るさと不透明度の範囲

## 追加の許可

確認元の `Permissions/README.md`(`master` の版、確認日: 2026-12-26)。

- `PermissionRequest` の `requestedPermission` に名前を入れると、許可の画面が出る。すでに許可されていれば、画面を出さずにすぐ応答する。空なら、一覧だけを返す
- 許可は `LoadCustomImagesAsItems`(画像のデータをアイテムとして置く)と `ControlNDISettings`(NDIの設定を変える)の2種類。実機の1.35.10の一覧には、`LoadCustomImagesAsItems` だけがあった
- 応答は `grantSuccess`、`requestedPermission`、`permissions`(すべての許可の `name` と `granted`)
- 番号: 1100 知らない許可、1101 今は求められない(設定の画面が開いている)、1102 許可のファイルの問題
- 実機(2026-12-26、T52): 利用者が断ると、`APIError` ではなく `grantSuccess: false` が返る。断った後でも、もう一度求めると画面が出る。一覧だけを求めたときの `grantSuccess` は、いつも `false`

## ArtMeshを選んでもらう画面

確認日: 2026-12-26(版は上と同じ)

- `ArtMeshSelectionRequest` は `requestedArtMeshCount`(0以下なら1個以上の好きな数)、`activeArtMeshes`(初めから選んでおくもの)、`textOverride` と `helpOverride`(4〜1024文字。外れると、失敗せずに初めの文になる)。利用者が答えるまで応答が来ない
- 応答は `success`(取り消すと `false`)、`activeArtMeshes`(選んだもの)、`inactiveArtMeshes`(残り)
- 番号: 1000 モデルなし、1001 ほかの画面が開いている、1002 初めから選んでおくArtMeshがない、1003 初めから選んでおくものが多すぎる
- 画面をAPIから閉じる方法は書かれていない
- 実機(2026-12-26、T52): 取り消すと `success: false` で、`activeArtMeshes` は空、`inactiveArtMeshes` はすべてのArtMeshになった。画面が開いている間の2つ目の要求は、すぐに1001番になった

## 物理演算

確認元の `README.md`(版は上と同じ、確認日: 2026-12-26)。

- `GetCurrentModelPhysicsRequest` は、`modelLoaded`、`modelName`、`modelID`、`modelHasPhysics`、`physicsSwitchedOn`、`usingLegacyPhysics`、`physicsFPSSetting`(30、60、120。-1 はアプリと同じ)、`baseStrength`、`baseWind`(0〜100の整数)、`apiPhysicsOverrideActive`、`apiPhysicsOverridePluginName`、`physicsGroups`(`groupID`、`groupName`、`strengthMultiplier`、`windMultiplier`)を返す。APIで上書きした値は、ここに入らない
- `SetCurrentModelPhysicsRequest` は、`strengthOverrides` と `windOverrides` に、`id`、`value`、`setBaseValue`(真なら全体の値で、`id` は空でよい)、`overrideSeconds`(0.5〜5)を並べる。値も時間も、範囲の外は端の値に変えられる。応答は空
- 上書きは、時間が過ぎると元に戻る。続けるには送り直す。途中でやめる命令はない
- 一度に操作できるプラグインは1つ。すべての上書きの時間が過ぎると、ほかのプラグインが使える。利用者が物理演算を無効にしていると、APIから有効にはできない
- 番号: 700 モデルなし、701 物理演算がない、702 ほかのプラグインが操作中、703 上書きの指定がない、704 組がない、705 値がない、706 組の重複
- 実機(2026-12-26、T65): 上書きの時間は、1つずつ別に数える。組の5秒の上書きの後に、風だけを0.5秒上書きしても、上書き中の表示は、組の5秒が終わるまで続いた
- 実機: 接続が切れても、上書きは残りの時間だけ続いた。上書き中かを示す項目は、時間が過ぎると0.1〜0.2秒で消えた
- 実機: `strengthOverrides` か `windOverrides` の片方が空の一覧でもよい。両方とも空なら703番。ない組が1つでもあれば704番で、正しい指定も使われない
- 実機: 利用者が物理演算を無効にしていても、上書きの要求は成功し、上書き中の表示になる。無効の間、`baseStrength` は、設定した値(50)ではなく0になる

## 画面効果

確認元の `README.md` と `Files/EffectConfigs.cs`(確認日: 2026-12-26)。

- `PostProcessingListRequest` は、`fillPostProcessingPresetsArray`、`fillPostProcessingEffectsArray`、`effectIDFilter`(512個まで)を取る。プリセットの一覧はファイルを読むので、よく送るなら求めない。効果の一覧は大きい(公式の例では、効果29個、設定258個)
- 応答は `postProcessingSupported`、`postProcessingActive`、`canSendPostProcessingUpdateRequestRightNow`、`restrictedEffectsAllowed`、`presetIsActive`、`activePreset`、`activeEffectCount`、各種の数、`postProcessingEffects`、`postProcessingPresets`
- 効果は `internalID`、`enumID`、`explanation`、`effectIsActive`、`effectIsRestricted`、`configEntries`。設定は `internalID`、`enumID`、`explanation`、`type`(`Float`、`Int`、`Bool`、`String`、`Color`、`SceneItem`。公式の例には小文字の `color` もある)、`activationConfig` と、種類ごとの値(`〜Value`、`〜Default`、小数と整数は `〜Min` と `〜Max`、色は `colorHasAlpha`)。種類に合わない項目は無視する
- `activationConfig` が真の設定のどれかが0より大きいと、その効果が働く
- `PostProcessingUpdateRequest` は、`postProcessingOn`、`setPostProcessingPreset` と `presetToSet`、`setPostProcessingValues` と `postProcessingValues`(`configID` と文字の `configValue`)、`postProcessingFadeTime`(0〜2秒)、`setAllOtherValuesToDefault`、`usingRestrictedEffects`、`randomizeAll`、`randomizeAllChaosLevel` を取る。プリセットと値は同時に指定できず、どちらもなしにはできる。有効と無効を「変えない」とする指定は書かれていない
- 応答は `postProcessingActive`、`presetIsActive`、`activePreset`、`activeEffectCount`
- IDは、大文字と小文字、`_`、`-` を区別しない。小数と整数の値は、範囲の外なら端の値に変えられる。色は `77CCAAFF` の形
- 短い間隔で送り続けない。なめらかに変えるには、変わる時間を使う
- 番号: 1150 効果の指定が多すぎる、1200 画面が開いていて今は変えられない、1201 時間の誤り、1202 プリセットと値の両方、1203 プリセットがない、1204 IDか値の誤り、1205 IDの重複、1206 制限付きの効果が許可されていない
- 実機(2026-12-26、T65): 切れてつなぎ直しても、変えた効果と有効か無効かは残った
- 実機: 値の一覧が空で `setAllOtherValuesToDefault` が真なら、成功し、すべての設定が初期値に戻った
- 実機: 無効にしても、設定の値と `activeEffectCount` は残る。1つでもないIDがあると1204番になり、正しい値も使われない。`Bloom_Strength` と `bloom-strength` は重複(1205番)
- 実機: 効果の一覧は、効果29個、設定258個で約120KB。`type` は `Color` を含めて大文字で始まり、`String` の設定はなかった。`explanation` は日本語で届いた(公式の例は英語)
- 実機: APIで有効か無効を変えても、`PostProcessingEvent` が届く
- 実機(2026-12-26、T73): プリセットを読み込むと、`activePreset` にその名前が入る。その後に値を変えるか、無効にすると、空になった。無効から有効に戻しても、空のまま
- 実機: 小数の値は32ビットの精度で返る。0.8を送ると0.800000011920929になった
- 実機: 有効のまま、プリセットを使わずに値だけを変えると、2秒待っても通知は届かなかった。間を空けずに続けて変えると、途中の状態の通知が届かないことがあった(プリセットを読み込んですぐに無効にすると、無効の通知だけが届いた)

## NDI

確認元の `README.md` と `Permissions/README.md`(確認日: 2026-12-26)。

- `NDIConfigRequest` は、`setNewConfig`(偽なら調べるだけ)、`ndiActive`、`useNDI5`、`useCustomResolution`、`customWidthNDI`、`customHeightNDI` を取り、今の設定を同じ形で返す。幅と高さは256〜8192で、幅は16、高さは8の倍数。両方とも -1 なら解像度を変えない
- 3秒より短い間隔で送ると550番になる。551番は解像度の誤り
- 公式には、公開ベータ版で `ControlNDISettings` の許可が必要になったと書かれている。実機の1.35.10の許可の一覧には、この許可がなかった(T52)
- 実機(2026-12-26、T65、1.35.10): 許可なしで、調べることも変えることもできた。`ControlNDISettings` は、許可の一覧にない
- 実機: 調べるだけの要求は、続けて送れた。変える要求を続けて送ると、550番になった
- 実機: 幅と高さを -1 にして変えると、応答の幅と高さも、今の値ではなく -1 になる。解像度は変わっていない
- 実機(2026-12-26、T73): 接続を閉じても、変えた設定は残った

## パラメータの送信

確認日: 2026-12-25(版は上と同じ)

- `InjectParameterDataRequest`。同じ値でも**1秒に1回以上**送らないと、元の値(他に操作するものがなければ初期値)に戻る
- `parameterValues` は、`id`(名前)、`value`、省略できる `weight` の組の配列。1回で複数を送れる
- 値は -1000000〜1000000、`weight` は 0〜1。範囲外の値や、ないパラメータはエラー
- `weight` は、顔の追跡の値と混ぜる割合。省略すると1
- `mode` は `set`(省略時)か `add`。`set` で書けるプラグインは、1つのパラメータに同時に1つ。`add` は今の値に足し、複数のプラグインが同時に使える。`add` では `weight` は使われない
- `faceFound` は省略できる。`true` にすると、顔が見つかっているとみなされる
- 応答の `data` は空
- 送れるのは、最初からあるトラッキング用のパラメータと、プラグインが作ったカスタムパラメータだけ。**モデルのLive2Dパラメータ(`ParamAngleX` など)には直接送れず、453番になる**(VTS-Sharp #51 の通信記録と開発者の回答)
- エラー: 450 値がない、451 値の誤り、452 `weight` の誤り、453 パラメータがない、454 他のプラグインが操作中、455 `mode` の誤り
- 実機: 送るのをやめると、最後の送信の約1秒後に元の値に戻った。0.5秒ごとに送り直した3秒間は、値が変わらなかった
- 実機: 複数のうち1つでも誤り(453番、451番)があると、残りも反映されない
- 実機: `add` は、送り直しても積み重ならない。同じプラグインが同じパラメータに `add` を2回送ると、後の値だけが足される。`set` した値の上には足される(20を `set` し、5と7を `add` すると27)
- 実機: 顔の追跡のないカスタムパラメータでは、`add` は初期値ではなく0に足され(初期値10に5で、5)、`weight` は0でも効かなかった
- 実機: `min` と `max` の外の値も、そのまま入る(最大100に150を送ると、150)
- **未確認:** `faceFound` の `true`、`false`、省略の違い(どれも受け付けられる)。顔の追跡があるパラメータでの `weight`。454番が返る場面

## パラメータの一覧と、カスタムパラメータ

確認日: 2026-12-25(版は上と同じ)

- 一覧は `InputParameterListRequest`(`data` なし)。応答は `modelLoaded`、`modelName`、`modelID`、`customParameters`、`defaultParameters`。1件ごとに `name`、`addedBy`(作ったプラグインの名前か `VTube Studio`)、`value`、`min`、`max`、`defaultValue`
- 一覧は大きくなりうるので、毎秒60回のような頻度では送らない
- 作るのは `ParameterCreationRequest`。`parameterName`、`explanation`(省略可、256文字未満)、`min`、`max`、`defaultValue`
- 名前は英数字だけで4〜32文字(実機: `_` や `-` を含むと350番)。値は -1000000〜1000000。`min` と `max` は送れる値の制限ではなく、割り当てを作るときの初期の範囲
- 同じプラグイン名で同じ名前を作ると成功し、範囲と初期値を上書きする(実機でも同じ)
- 上限は、全体で300個、1つのプラグインで100個
- 作ったものは、VTube Studioを終えても残る。プラグインの許可を取り消すと消える
- 消すのは `ParameterDeletionRequest`。他のプラグインのものと、最初からあるものは消せない
- 作るときのエラー: 350 名前の誤り、351 値の誤り、352 他のプラグインが作成済み、353 説明が長すぎる、354 最初からある名前、355と356 上限
- 実機: 最初からあるパラメータは127個。`addedBy` は `VTube Studio`
- 消すときのエラー: 400 名前の誤り、401 ない、402 他のプラグインのもの、403 最初からあるもの

## 通知

確認元の `Events/README.md`(上と同じ版、確認日: 2026-12-25)。

- `EventSubscriptionRequest` で種類ごとに登録と解除をする。`data` は `eventName`、`subscribe`(真偽)、`config`(設定。なければ省略できる)
- `subscribe` が `false` のとき、`eventName` を省略するか空にすると、すべて解除する
- 応答は `subscribedEventCount` と `subscribedEvents`(今登録されている種類の一覧)
- 同じ種類を2回登録すると、新しい設定で上書きされる。登録していない種類を解除しても、エラーにならない
- 切断すると、登録はすべて消える。再接続したら登録し直す必要がある
- エラー: 950 知らない種類。設定の誤りは100000番台(100000 試験用の文字が長すぎる、100050 モデルのIDの形の誤り、100100 ホットキーの種類の誤り)
- 通知は、`messageType` が種類の名前(`ModelLoadedEvent` など)で、`requestID` も付く
- 種類は16。`ModelOutlineEvent` は毎秒15回、`ModelMovedEvent` は動いている間、毎フレーム届く。`ExpressionToggledEvent` は公開ベータ版だけ
- 登録した直後に今の状態が届く種類がある(`ModelMovedEvent`、`Live2DCubismEditorConnectedEvent`)

段階4で扱う種類:

| 種類 | 設定(どれも省略できる) | 内容 |
|---|---|---|
| `ModelLoadedEvent` | `modelID`(配列。16進数32文字) | `modelLoaded`、`modelName`、`modelID` |
| `HotkeyTriggeredEvent` | `onlyForAction`、`ignoreHotkeysTriggeredByAPI` | `hotkeyID`、`hotkeyName`、`hotkeyAction`、`hotkeyFile`、`hotkeyTriggeredByAPI`、`modelID`、`modelName`、`isLive2DItem` |
| `TestEvent`(毎秒1回) | `testMessageForEvent`(32文字まで) | `yourTestMessage`、`counter`(VTube Studioが起動してからの秒数) |

段階5aで扱う種類(確認日: 2026-12-26):

| 種類 | 設定(どれも省略できる) | 内容 |
|---|---|---|
| `TrackingStatusChangedEvent` | なし | `faceFound`、`leftHandFound`、`rightHandFound` |
| `BackgroundChangedEvent` | なし | `backgroundName` |
| `ModelConfigChangedEvent` | なし | `modelID`、`modelName`、`hotkeyConfigChanged` |
| `ModelMovedEvent`(登録した直後と、動いている間は毎フレーム) | なし | `modelID`、`modelName`、`modelPosition` |
| `ModelOutlineEvent`(毎秒15回) | `draw` | `modelID`、`modelName`、`convexHull`(3点以上)、`convexHullCenter`、`windowSize` |
| `ModelAnimationEvent` | `ignoreLive2DItems`、`ignoreIdleAnimations` | `animationEventType`(`Start`、`End`、`Custom`)、`animationEventTime`、`animationEventData`、`animationName`、`animationLength`、`isIdleAnimation`、`modelID`、`modelName`、`isLive2DItem` |
| `PostProcessingEvent` | なし | `currentOnState`、`currentPreset` |
| `Live2DCubismEditorConnectedEvent`(登録した直後と、変わったとき) | なし | `tryingToConnect`、`connected`、`shouldSendParameters` |

段階5bで扱う種類(確認日: 2026-12-26):

| 種類 | 設定(どれも省略できる) | 内容 |
|---|---|---|
| `ItemEvent` | `itemInstanceIDs`、`itemFileNames`(一部を含めば一致。両方あれば、どちらかに合うもの) | `itemEventType`、`itemInstanceID`、`itemFileName`、`itemPosition` |
| `ModelClickedEvent` | `onlyClicksOnModel` | `modelLoaded`、`loadedModelID`、`loadedModelName`、`modelWasClicked`、`mouseButtonID`(0 左、1 右、2 中)、`clickPosition`、`windowSize`、`clickedArtMeshCount`、`artMeshHits`(`artMeshOrder`(0が一番手前)、`isMasked`、`hitInfo`) |

- `ItemEvent` の種類は、公式の説明では `Added`、`Removed`、`DroppedPinned`、`DroppedUnpinned`、`Clicked`、`Locked`、`Unlocked` だが、公式の例では `ItemClicked` になっている。実機(2026-12-26、T52)で届いたのは `Clicked`。`Added`、`Removed`、`DroppedPinned`、`DroppedUnpinned` も説明のとおりだった
- `hitInfo` は `ItemPinRequest` の `pinInfo` と同じ形で、そのまま固定する位置に使える。`angle` と `size` は、今は意味がない
- 実機: APIで置く、消す、固定する、外す、切れて消えるときも `ItemEvent` が届く。`Added` の位置は、指定した位置ではなく 0, 0 だった
- 実機: `onlyClicksOnModel` を省略すると、モデルの外のクリックも届いた。アイテムをクリックすると、`ModelClickedEvent`(アイテムの後ろがモデルでなければ `modelWasClicked: false`)と `ItemEvent` の両方が届いた
- 未確認: `Locked` と `Unlocked` が届く場面
- ホットキーの通知は、APIからの実行でも、Live2Dアイテムのホットキーでも届く。どのアイテムかを示すIDはない
- 実機: 認証前の登録は8番になる
- 実機(2026-12-26): `eventName` は大文字と小文字を区別しない(`testevent` で登録でき、応答と通知は `TestEvent` になる)。要求の `messageType` は区別し、違うと7番になる。`ParameterValueRequest` の `name` は区別しない
- `animationEventData` は、`Start` では `Anim_Start`、`End` では `Anim_End`(公式と実機)。`Custom` に付ける文字には、この2つを使えない
- 実機(2026-12-26): 段階5aの主な機能(今のモデル、切り替え、移動、表情、色、今の値、名前を指定した要求と通知)が、このライブラリから期待どおりに動いた(T51)
- 実機: 段階5aの8種類は、どれも空の設定で登録できた。届いて内容を確かめたのは、移動、輪郭、アニメーション(開始と終了)、Cubism Editorの4種類
- 実機: 通知の `requestID` は、登録の要求とは違う、毎回変わる32文字
- 実機: 登録の応答が、最初の通知より先に届いた。逆の順にならないかは未確認
- 実機: APIからホットキーを実行すると、`HotkeyTriggeredEvent` が、実行の応答より先に届いた
- 実機(2026-12-26、T74): 表情のホットキーの通知が届いたら、すぐに `ExpressionStateRequest` を送っても、新しい状態が返った(8回とも)。応答までは約45ミリ秒。`ExpressionActivationRequest` の応答のすぐ後でも同じ(4回とも)
- 実機: モデルを切り替えると、前のモデルの取り外し(`modelLoaded: false`)と、次のモデルの読み込みの2件が、0.3〜0.4秒空けて届く。どちらにも名前とIDが入る
- 実機(2026-12-26、T83): 名前のないホットキーがあり、`HotkeyTriggeredEvent` の `hotkeyName` も空だった
- 実機(T83): VTube Studioの側で操作したとき、2つのホットキーの通知が、ほぼ同時に続けて届いたことがある
- 実機: 同じモデルでも、`ModelLoadedEvent` では `akari`、`HotkeyTriggeredEvent` では `Akari` と、名前の大文字と小文字が違った。見分けるにはIDを使う
- 実機: 試験用の文字が33文字のときは、番号の一覧にある100000番ではなく100050番(モデルのIDの誤りと同じ番号)が返った
- 実機: VTube Studioを終えると、終了の手順(1001、理由は空)で切れる。起動し直して約26秒後につながり、同じトークンで認証できた。登録は消えていた
- 実機(WSL): 起動するまでの接続は、拒否ではなく応答なしになった
- 実機(2026-12-26): 自動の再接続で、起動し直した後(切れてから31秒)に、認証、3種類の通知の登録、カスタムパラメータの値を保つことが続いた。作ったカスタムパラメータは、起動し直しても残っていた。試験用の通知の `counter` は、起動し直すと小さい数に戻る

## 他のSDKから分かったこと

公式の記載はなく、「実機」と書いたもの以外は、**このプロジェクトの実機では未確認**。確認日: 2026-12-24。

- トークンの要求には、利用者が許可の画面に答えた後で応答が届く(実機でも同じ。[VTubeStudioJS #19](https://github.com/Hawkbat/VTubeStudioJS/issues/19) の通信記録)
- 別のPCからつなぐと、最初の応答に約5秒かかった例がある(同上)
- 認証が `false` になった後、同じ接続でトークンを取り直して認証する作りのSDKが複数ある(VTubeStudioJS、VTS-Sharp、vtubestudio-rs)
- 省略できる項目を `null` で送ると、0として扱われた例がある([vtubestudio-rs #34](https://github.com/walfie/vtubestudio-rs/pull/34))。指定のない項目は、項目ごと送らない
- 1時間以上つないだ後に切れた報告がある([VTS-Sharp #3](https://github.com/FomTarro/VTS-Sharp/issues/3)、原因は不明)
- coovtsは、20秒ごとにpingを送る通信ライブラリを初期設定のまま使い、VTube Studio 1.35.10で確かめたと書いている。実機: 20秒ごとのpingを送り、45秒間何も要求しなくても切れなかった
