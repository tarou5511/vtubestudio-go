package vts_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	vts "github.com/tarou5511/vtubestudio-go"
	"github.com/tarou5511/vtubestudio-go/vtstest"
)

func Example() {
	// 本物につなぐときは、サーバーを作らず、Dial の2つ目の引数を nil にする。
	server := vtstest.NewServer()
	defer server.Close()

	// 許可の画面に人が答える時間を見込む。
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	saved := "" // 前に保存したトークン
	plugin := vts.Plugin{Name: "My Plugin", Developer: "My Name"}
	token, err := c.Login(ctx, plugin, saved)
	if token != saved {
		fmt.Println("新しいトークンを保存する")
	}
	if err != nil {
		log.Fatal(err)
	}

	state, err := c.APIState(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("認証済み:", state.Authenticated)
	// Output:
	// 新しいトークンを保存する
	// 認証済み: true
}

func ExampleClient_Login_denied() {
	server := vtstest.NewServer()
	defer server.Close()
	server.Fail("AuthenticationTokenRequest", 50) // 利用者が拒否した

	ctx := context.Background()
	c, err := vts.Dial(ctx, &vts.Options{URL: server.URL})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	_, err = c.Login(ctx, vts.Plugin{Name: "My Plugin", Developer: "My Name"}, "")
	fmt.Println(errors.Is(err, vts.ErrTokenDenied))
	// Output: true
}
