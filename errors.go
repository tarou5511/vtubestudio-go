package vts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// VTube Studio が返すエラーのうち、よく使うもの。errors.Is で見分ける。
// ほかの番号は、errors.As で *APIError を取り出して ID を見る。
var (
	// ErrAPIDisabled は、VTube Studio の設定でAPIが無効になっていることを示す(1番)。
	ErrAPIDisabled = errors.New("vts: API access is disabled in VTube Studio")
	// ErrNotAuthenticated は、認証の前に、認証が必要な要求を送ったことを示す(8番)。
	ErrNotAuthenticated = errors.New("vts: not authenticated")
	// ErrPermissionRequired は、要求に必要な許可がないことを示す(9番)。
	ErrPermissionRequired = errors.New("vts: permission required")
	// ErrTokenDenied は、VTube Studio の画面で利用を拒否されたことを示す(50番)。
	// 認証した後に許可を取り消されたときも、どの要求でもこれが返る。
	ErrTokenDenied = errors.New("vts: token request denied by the user")
	// ErrTokenPending は、別の許可の画面が開いたままであることを示す(51番)。
	ErrTokenPending = errors.New("vts: another token request is waiting for the user")
	// ErrModelNotFound は、指定したIDのモデルか、指定したファイル名のLive2Dアイテムが
	// ないことを示す(150番、152番)。アイテムの固定では、指定したモデルが、今読み込まれている
	// モデルではないことを示す(1052番)。
	ErrModelNotFound = errors.New("vts: model not found")
	// ErrHotkeyQueueFull は、実行を待つホットキーが多すぎることを示す(200番)。
	ErrHotkeyQueueFull = errors.New("vts: hotkey queue is full")
	// ErrNoModelLoaded は、モデルが読み込まれていないことを示す(201番、250番、300番、652番、
	// 700番、1000番)。
	ErrNoModelLoaded = errors.New("vts: no model is loaded")
	// ErrHotkeyNotFound は、指定したホットキーが対象にないことを示す(202番)。
	ErrHotkeyNotFound = errors.New("vts: hotkey not found")
	// ErrHotkeyCooldown は、同じホットキーを続けて実行する間隔が短すぎることを示す(203番)。
	ErrHotkeyCooldown = errors.New("vts: hotkey is on cooldown")
	// ErrHotkeyUnavailable は、設定の画面が開いているなどで、今は実行できないことを示す(205番)。
	ErrHotkeyUnavailable = errors.New("vts: hotkey cannot be triggered right now")
	// ErrItemNotFound は、指定したアイテムが画面にないことを示す(207番、850番、900番、1050番、
	// 1250番)。
	ErrItemNotFound = errors.New("vts: item not found")
	// ErrHotkeyUnsupported は、アイテムでは使えない種類のホットキーであることを示す(208番)。
	ErrHotkeyUnsupported = errors.New("vts: hotkey type is not supported by items")
	// ErrParameterNotFound は、指定したパラメータがないことを示す(401番、453番、500番)。
	// モデルのLive2Dパラメータを指定したときも、これになる。
	ErrParameterNotFound = errors.New("vts: parameter not found")
	// ErrParameterOwned は、ほかのプラグインが作ったパラメータなので、作ることも消すことも
	// できないことを示す(352番、402番)。
	ErrParameterOwned = errors.New("vts: parameter was created by another plugin")
	// ErrParameterInUse は、ほかのプラグインが操作しているパラメータであることを示す(454番)。
	ErrParameterInUse = errors.New("vts: parameter is controlled by another plugin")
	// ErrModelCooldown は、モデルを続けて切り替える間隔(2秒)が短すぎることを示す(153番)。
	ErrModelCooldown = errors.New("vts: model loading is on cooldown")
	// ErrModelUnavailable は、設定の画面が開いているか、別の読み込みの途中なので、今はモデルを
	// 切り替えられないことを示す(154番)。
	ErrModelUnavailable = errors.New("vts: model cannot be changed right now")
	// ErrExpressionNotFound は、指定した表情が今のモデルにないことを示す(601番、651番)。
	ErrExpressionNotFound = errors.New("vts: expression not found")
	// ErrItemFileNotFound は、置こうとしたアイテムのファイルが、PCにない(751番)。
	ErrItemFileNotFound = errors.New("vts: item file not found")
	// ErrTooManyItems は、置けるアイテムの数を超えている(754番)。
	ErrTooManyItems = errors.New("vts: too many items")
	// ErrItemOrderTaken は、指定した重なりの順番に、別のアイテムがある(756番、902番)。順番の値の誤りでも、
	// VTube Studio が同じ番号を返すことがある。
	ErrItemOrderTaken = errors.New("vts: item order is taken")
	// ErrItemRejected は、置いてよいかの確認で、利用者が画像を断ったか、時間切れになった(760番)。
	ErrItemRejected = errors.New("vts: item image rejected by the user")
	// ErrArtMeshNotFound は、指定したArtMeshが今のモデルにない(1002番、1053番)。
	ErrArtMeshNotFound = errors.New("vts: ArtMesh not found")
	// ErrUnavailable は、設定の画面が開いているなどで、今はできない(753番、800番、903番、
	// 1001番、1101番、1200番、1255番)。時間をおけばできることがある。
	ErrUnavailable = errors.New("vts: not available right now")
	// ErrNoPhysics は、今のモデルに、使える物理演算がない(701番)。
	ErrNoPhysics = errors.New("vts: model has no physics")
	// ErrPhysicsInUse は、ほかのプラグインが物理演算を上書きしている(702番)。その上書きの時間が
	// 過ぎれば、使えるようになる。
	ErrPhysicsInUse = errors.New("vts: physics is controlled by another plugin")
	// ErrPhysicsGroupNotFound は、指定した物理演算の組が、今のモデルにない(704番)。
	ErrPhysicsGroupNotFound = errors.New("vts: physics group not found")
	// ErrPresetNotFound は、指定した画面効果のプリセットがない(1203番)。
	ErrPresetNotFound = errors.New("vts: post-processing preset not found")
	// ErrEffectRestricted は、制限付きの画面効果を使う指定がないか、利用者が VTube Studio の設定で
	// 許していない(1206番)。
	ErrEffectRestricted = errors.New("vts: restricted effects are not allowed")
	// ErrNDICooldown は、NDIの設定を続けて変える間隔(3秒)が短すぎる(550番)。
	ErrNDICooldown = errors.New("vts: NDI configuration is on cooldown")
)

// APIError は、VTube Studio が返したエラー。
type APIError struct {
	ID      int    // 公式の ErrorID
	Message string // VTube Studio の説明文。ItemMoveResult では空
}

func (e *APIError) Error() string {
	if e.Message == "" { // ItemMoveResult では、番号だけが届く
		return fmt.Sprintf("VTube Studio error %d", e.ID)
	}
	return fmt.Sprintf("VTube Studio error %d: %s", e.ID, e.Message)
}

var kinds = map[int]error{
	1:   ErrAPIDisabled,
	8:   ErrNotAuthenticated,
	9:   ErrPermissionRequired,
	50:  ErrTokenDenied,
	51:  ErrTokenPending,
	150: ErrModelNotFound, // 公式の一覧では152番だが、実機はこちらを返す
	152: ErrModelNotFound,
	153: ErrModelCooldown,
	154: ErrModelUnavailable,
	200: ErrHotkeyQueueFull,
	201: ErrNoModelLoaded,
	202: ErrHotkeyNotFound,
	203: ErrHotkeyCooldown,
	205: ErrHotkeyUnavailable,
	207: ErrItemNotFound,
	208: ErrHotkeyUnsupported,
	250: ErrNoModelLoaded,      // 色を付けるとき
	300: ErrNoModelLoaded,      // 動かすとき
	652: ErrNoModelLoaded,      // 表情を変えるとき
	601: ErrExpressionNotFound, // 調べるとき
	651: ErrExpressionNotFound, // 変えるとき
	352: ErrParameterOwned,     // 作るとき
	402: ErrParameterOwned,     // 消すとき
	401: ErrParameterNotFound,  // 消すとき
	453: ErrParameterNotFound,  // 値を送るとき
	500: ErrParameterNotFound,  // 1つだけ調べるとき
	454: ErrParameterInUse,

	850:  ErrItemNotFound,     // 見た目を変えるとき
	900:  ErrItemNotFound,     // 動かすとき
	1050: ErrItemNotFound,     // 固定するとき
	1250: ErrItemNotFound,     // 並べるとき
	1000: ErrNoModelLoaded,    // ArtMeshを選んでもらうとき
	1052: ErrModelNotFound,    // 固定するとき
	751:  ErrItemFileNotFound, // 置くとき
	754:  ErrTooManyItems,     // 置くとき
	756:  ErrItemOrderTaken,   // 置くとき
	902:  ErrItemOrderTaken,   // 動かすとき
	760:  ErrItemRejected,     // 置くとき
	1002: ErrArtMeshNotFound,  // 選んでもらうとき
	1053: ErrArtMeshNotFound,  // 固定するとき
	753:  ErrUnavailable,      // アイテムを置くとき
	800:  ErrUnavailable,      // アイテムを消すとき
	903:  ErrUnavailable,      // アイテムの順番を変えるとき
	1001: ErrUnavailable,      // ArtMeshを選んでもらうとき
	1101: ErrUnavailable,      // 許可を求めるとき
	1255: ErrUnavailable,      // アイテムを並べるとき

	550:  ErrNDICooldown,
	700:  ErrNoModelLoaded, // 物理演算を上書きするとき
	701:  ErrNoPhysics,
	702:  ErrPhysicsInUse,
	704:  ErrPhysicsGroupNotFound,
	1200: ErrUnavailable, // 画面効果を変えるとき
	1203: ErrPresetNotFound,
	1206: ErrEffectRestricted,
}

// Is は、番号に対応する ErrAPIDisabled などと一致するかを返す(R5.2、R5.5〜R5.12)。
func (e *APIError) Is(target error) bool {
	kind, ok := kinds[e.ID]
	return ok && target == kind
}

var (
	// ErrUnexpectedResponse は、応答の種類や項目が、公式の決まりと違うことを示す。
	ErrUnexpectedResponse = errors.New("unexpected response")
	// ErrDisconnected は、接続が切れたことを示す。使い続けるには Dial からやり直す。
	// Options.Reconnect が真なら、Client.Done が閉じるまでは、つながるのを待てばよい。
	ErrDisconnected = errors.New("disconnected")
	// ErrNoResponse は、ライブラリが自分で送った要求に、VTube Studio が応答しないことを示す。
	// 利用者が ctx を渡す要求では使わない。
	ErrNoResponse = errors.New("no response from VTube Studio")
	// ErrAlreadySubscribed は、その種類の通知を、この接続でもう登録していることを示す。
	ErrAlreadySubscribed = errors.New("already subscribed")
	// ErrPermissionDenied は、Client.RequestPermission で、利用者が追加の許可を断ったことを示す。
	// 許可がないのに使ったときは、ErrPermissionRequired になる。
	ErrPermissionDenied = errors.New("permission denied by the user")
	// ErrSelectionCanceled は、Client.SelectArtMeshes で、利用者が選ぶのを取り消したことを示す。
	ErrSelectionCanceled = errors.New("selection canceled by the user")
	// ErrClosed は、Client.Close で閉じた後であることを示す。
	ErrClosed = errors.New("client closed")
)

// AuthError は、トークンが無効で認証できなかったことを示す。
type AuthError struct {
	Reason string // VTube Studio が示した理由
}

func (e *AuthError) Error() string { return "not authenticated: " + e.Reason }

// secrets は、接続で使ったトークンを覚え、文から取り除く(Q1)。
//
// トークンは関数の中に閉じ込める。フィールドに置くと、利用者が Client を %s などで
// 表示したときに、ポインタの先でも出てしまう。
type secrets struct {
	add  func(token string)
	mask func(text string) string
}

func newSecrets() secrets {
	var mu sync.Mutex
	var tokens []string
	return secrets{
		add: func(token string) {
			mu.Lock()
			defer mu.Unlock()
			if token != "" && !slices.Contains(tokens, token) {
				tokens = append(tokens, token)
				// 一方が他方の一部でも残りが出ないように、長いものから置き換える。
				slices.SortFunc(tokens, func(a, b string) int { return len(b) - len(a) })
			}
		},
		mask: func(text string) string {
			mu.Lock()
			defer mu.Unlock()
			for _, t := range tokens {
				text = strings.ReplaceAll(text, t, "[token]")
			}
			return text
		},
	}
}
