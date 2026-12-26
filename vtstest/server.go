// Package vtstest は、VTube Studio の代わりになるテスト用のサーバーを提供する。
//
// 使い方は net/http/httptest と同じ。
//
//	s := vtstest.NewServer()
//	defer s.Close()
//	c, err := vts.Dial(ctx, &vts.Options{URL: s.URL})
//
// 許可の画面には、初めは「許可」と答える。拒否や返事なしは、次のように指定する。
//
//	s.Fail("AuthenticationTokenRequest", 50) // 拒否
//	s.Silence("AuthenticationTokenRequest")  // 返事をしない
//
// モデルとアイテムは SetModels と SetItems で置き、実行されたホットキーは
// Triggered で調べる。モデルの位置、表情、ArtMeshは Model で決め、付けられた色は
// Tints で調べる。最初からあるパラメータは SetParameters で決め、受け取った値の
// 送信は Injected で調べる。通知は Emit で送る。
//
// PCにあるアイテムのファイルは SetItemFiles で決め、受け付けた、置く、動かすなどの要求は
// ItemRequests で調べる。追加の許可と、ArtMeshの選択の答えは、AnswerPermission、
// AnswerSelection、CancelSelection で決める。
//
// モデルの物理演算は Model で、画面効果とNDIの設定は SetEffects、SetPresets、SetNDI で決め、
// 受け付けた、それらを変える要求は SettingRequests で調べる。
//
// 動作の情報、フォルダ、光の色、顔には、決まった値を返す。変えるときと、このサーバーが
// 知らない要求に答えるときは、Respond を使う。
//
// つなぎ直しは、Disconnect で切り、Refuse と RevokeTokens を合わせて試す。
//
// 公式文書か本物で確かめた動きだけを持つ。次のことは再現しない。
//   - ホットキーの順番待ち
//   - モデルの読み込みにかかる時間と、切り替えの2秒の間隔。すぐに切り替わる。必要なら
//     Fail で153番を返させる
//   - 移動にかかる時間と、範囲の検査。すぐに動き終わる
//   - 切り替えたときの、位置と表情の変化。前のまま残る
//   - 名前の長さと文字の検査。本物では作れない名前のパラメータも作れる
//   - パラメータの値、割合、mode の検査
//   - トークンと名前の組の照合
//   - 送った値が約1秒で元に戻ること。一覧の値は、送信で変わらない
//   - 通知の設定の検査と絞り込み。ホットキーの実行などで、自動で通知を送ること
//   - 置いた画像の確認の画面と、画像の検査。確認では、置くと答えたことにする。断る場合は
//     Fail で ItemLoadRequest に760番を返させる
//   - アイテムの位置、大きさ、角度、明るさ、動き方、なめらかさ、コマの番号、固定の位置の検査。
//     本物では失敗するか範囲に収められる値も、受け付ける。位置と大きさは、一覧の応答に
//     入らないので、ItemRequests で調べる
//   - 一覧の、IDとファイル名での絞り込み
//   - Live2D以外のアイテムで、後ろ側にArtMeshを指定したときの、挟む先があったか。本物が返す値は
//     未確認で、このサーバーは、そのArtMeshがモデルにあれば、あったと答える
//   - モデルを変えたときに、固定したアイテムが外れること
//   - 物理演算の上書きの時間と、上書き中かどうか。物理演算の設定は、上書きしても変わらない
//   - 画面効果のプリセットの中身。読み込んでも、設定の値は変わらず、名前だけが変わる。
//     プリセットを読み込んだ後に、値を変えたときと無効にしたときの名前は、本物では未確認で、
//     このサーバーは空にする
//   - 画面効果をでたらめに変える指定(randomizeAll)。無視する
//   - 画面効果の、変わるのにかかる時間と、色とアイテムのファイル名の検査
//   - 制限付きの画面効果を、利用者が許していないこと。必要なら Fail で1206番を返させる
//   - NDIの設定を変える3秒の間隔と、許可。必要なら Fail で550番か9番を返させる
//   - ほかのプラグインとの取り合い。必要なら Fail で352番、402番、454番、702番を返させる
package vtstest

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

const (
	apiName    = "VTubeStudioPublicAPI"
	apiVersion = "1.0"
)

// Server は、偽の VTube Studio。複数のgoroutineから同時に使える。
type Server struct {
	URL string // vts.Options.URL に渡す接続先

	http *httptest.Server

	mu     sync.Mutex
	conns  map[*websocket.Conn]bool
	tokens map[string]bool
	rules  map[string]rule // 普通と違う応答をする要求

	models    []Model
	items     []placed
	triggered []Trigger
	tints     []json.RawMessage // 成功した、色を付ける要求の data

	itemFiles    []ItemFile      // PCにあるもの
	imageFiles   []ItemFile      // 画像のデータから作ったもの。一覧には出さない
	itemRequests []Request       // 成功した、アイテムを変える要求
	granted      map[string]bool // 与えた追加の許可。プラグインと許可の名前を \x00 でつなぐ
	denying      bool            // 追加の許可を断るか
	selection    []string        // ArtMeshの選択で選ぶもの。空なら、先頭から選ぶ
	canceling    bool            // ArtMeshの選択を取り消すか

	effects         []Effect
	effectsOn       bool
	presets         []string
	preset          string // 使っている画面効果のプリセット。なければ空
	ndi             NDI
	settingRequests []Request // 成功した、物理演算、画面効果、NDIを変える要求

	parameters []Parameter // 最初からあるもの
	customs    []custom
	injected   []json.RawMessage // 成功した送信の data

	subscribed map[*websocket.Conn][]string // 接続ごとの、登録している通知
	refusing   bool                         // 新しい接続を受け付けないか
}

type rule struct {
	silent  bool
	errorID int
	data    json.RawMessage // あれば、これを応答にする
}

// NewServer は、空いているポートでサーバーを始める。使い終わったら Close を呼ぶ。
func NewServer() *Server {
	s := &Server{
		conns:      map[*websocket.Conn]bool{},
		tokens:     map[string]bool{},
		rules:      map[string]rule{},
		subscribed: map[*websocket.Conn][]string{},
		granted:    map[string]bool{},
		ndi:        NDI{Width: 1024, Height: 576},
	}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = "ws" + strings.TrimPrefix(s.http.URL, "http")
	return s
}

// Fail は、messageType の要求に、番号が id の APIError を返すようにする。
// 認証していない接続でも、8番ではなく id を返す。
func (s *Server) Fail(messageType string, id int) { s.set(messageType, rule{errorID: id}) }

// Silence は、接続を保ったまま、messageType の要求に応答しないようにする。
func (s *Server) Silence(messageType string) { s.set(messageType, rule{silent: true}) }

// Respond は、messageType の要求に、data をJSONに変えた内容で応答するようにする。
// 応答の種類は、messageType の Request を Response に変えたもの。このサーバーが知らない
// 種類でもよい。data をJSONに変えられなければ panic する。
//
//	s.Respond("FaceFoundRequest", map[string]any{"found": false})
//
// 認証していない接続にも応答し、要求は実行しない。Fail と Silence とは、最後に
// 指定したものが効く。
func (s *Server) Respond(messageType string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		panic("vtstest: Respond: " + err.Error())
	}
	s.set(messageType, rule{data: b})
}

// Reset は、messageType の要求への応答を元に戻す。
func (s *Server) Reset(messageType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rules, messageType)
}

func (s *Server) set(messageType string, r rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules[messageType] = r
}

// Disconnect は、今ある接続をすべて切る。新しい接続は受け付ける。
// 発行したトークンは残る。
func (s *Server) Disconnect() {
	s.mu.Lock()
	conns := s.conns
	s.conns = map[*websocket.Conn]bool{}
	for c := range conns {
		s.forget(c)
	}
	s.mu.Unlock()
	for c := range conns {
		c.CloseNow()
	}
}

// Close は、接続をすべて切り、サーバーを終える。
func (s *Server) Close() {
	s.http.Close()
	s.Disconnect()
}

type request struct {
	APIName     string          `json:"apiName"`
	APIVersion  string          `json:"apiVersion"`
	RequestID   string          `json:"requestID"`
	MessageType string          `json:"messageType"`
	Data        json.RawMessage `json:"data"`
}

type object = map[string]any

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	// 相手は、Accept の途中でつながったと知る。Disconnect が切り損ねないように、
	// 登録するまでロックを離さない。
	s.mu.Lock()
	if s.refusing {
		s.mu.Unlock()
		panic(http.ErrAbortHandler) // 動いていないときと同じく、返事をせずに切る
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.mu.Unlock()
		return
	}
	s.conns[c] = true
	s.mu.Unlock()
	defer c.CloseNow()
	c.SetReadLimit(-1) // 大きいアイコンも受け取る。公式に上限の記載はない
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.forget(c)
		s.mu.Unlock()
	}()

	plugin := "" // 認証したプラグインの名前
	for {
		_, b, err := c.Read(context.Background())
		if err != nil {
			return
		}
		messageType, id, data := s.answer(c, b, &plugin)
		if messageType == "" {
			continue
		}
		if send(c, messageType, id, data) != nil {
			return
		}
	}
}

// answer は、要求への応答を作る。応答しないときは、messageType を空にする。
// plugin は、この接続で認証したプラグインの名前。認証していなければ空。
func (s *Server) answer(c *websocket.Conn, b []byte, plugin *string) (messageType, id string, data any) {
	var r request
	invalid := json.Unmarshal(b, &r) != nil
	if r.RequestID == "" {
		r.RequestID = rand.Text() // 公式も、省略されると適当なIDを付ける
	}
	fail := func(errorID int, message string) (string, string, any) {
		return "APIError", r.RequestID, object{"errorID": errorID, "message": message}
	}
	switch {
	case invalid:
		return fail(2, "Invalid JSON.")
	case r.APIName != apiName:
		return fail(3, "Invalid apiName.")
	case r.APIVersion != apiVersion:
		return fail(4, "Invalid apiVersion.")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.conns[c] { // Disconnect の直前に読んだ要求は、実行しない
		return "", "", nil
	}
	if rule, ok := s.rules[r.MessageType]; ok {
		switch {
		case rule.silent:
			return "", "", nil
		case rule.data != nil:
			return strings.TrimSuffix(r.MessageType, "Request") + "Response", r.RequestID, rule.data
		}
		return fail(rule.errorID, "Error requested by the test.")
	}
	switch r.MessageType {
	case "APIStateRequest":
		return "APIStateResponse", r.RequestID, object{
			"active":                      true,
			"vTubeStudioVersion":          "1.9.0",
			"currentSessionAuthenticated": *plugin != "",
		}
	case "AuthenticationTokenRequest":
		token := rand.Text()
		s.tokens[token] = true
		return "AuthenticationTokenResponse", r.RequestID, object{"authenticationToken": token}
	case "AuthenticationRequest":
		var d struct {
			Token     string `json:"authenticationToken"`
			Name      string `json:"pluginName"`
			Developer string `json:"pluginDeveloper"`
		}
		json.Unmarshal(r.Data, &d) // 読めない項目は、ないものとして扱う
		switch {                   // 本物も、空の文字を「ない」と同じに扱う
		case d.Token == "":
			return fail(100, "authenticationToken is missing.")
		case d.Name == "":
			return fail(101, "pluginName is missing.")
		case d.Developer == "":
			return fail(102, "pluginDeveloper is missing.")
		}
		*plugin = d.Name
		reason := "Token valid. The plugin is authenticated for the duration of this session."
		if !s.tokens[d.Token] {
			*plugin = ""
			reason = "Authentication request failed because token is invalid or has been revoked by the user."
		}
		return "AuthenticationResponse", r.RequestID, object{"authenticated": *plugin != "", "reason": reason}
	}
	if *plugin == "" { // 種類の誤りより先に見る
		return fail(8, "Current session is not authenticated.")
	}
	if r.MessageType == "EventSubscriptionRequest" {
		data, errorID, message := s.subscribe(c, r.Data)
		if errorID != 0 {
			return fail(errorID, message)
		}
		return "EventSubscriptionResponse", r.RequestID, data
	}
	o, errorID, message := s.answerScene(c, *plugin, r.MessageType, r.Data)
	if errorID != 0 {
		return fail(errorID, message)
	}
	if o == nil { // data は any なので、入れてからでは nil と比べられない
		return "", "", nil
	}
	return strings.TrimSuffix(r.MessageType, "Request") + "Response", r.RequestID, o
}
