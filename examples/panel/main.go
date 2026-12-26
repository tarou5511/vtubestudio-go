// panel は、VTube Studio のモデルを、ブラウザの画面から操作する見本アプリ。
//
//	go run ./examples/panel        # 本物につなぐ
//	go run ./examples/panel -demo  # VTube Studio なしで試す
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// quitLimit は、終わるのを待つ長さ。返事をしない相手とは、閉じるのに5秒近くかかる(R35.9)。
const quitLimit = 4500 * time.Millisecond

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "panel:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("panel", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // 失敗の文は、main が出す
	port := flags.Int("port", 8787, "画面のポート番号")
	url := flags.String("vts", "", "VTube Studioの接続先(初めは ws://localhost:8001)")
	demo := flags.Bool("demo", false, "VTube Studioなしで試す")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		flags.SetOutput(out)
		flags.PrintDefaults()
		return nil
	case err != nil:
		return err
	case flags.NArg() > 0:
		return fmt.Errorf("知らない指定です: %s", flags.Arg(0))
	case *port < 0 || *port > 65535:
		return errors.New("-port は0〜65535です")
	case *demo && *url != "":
		return errors.New("-demo と -vts は、一緒に使えません")
	case *url != "" && !strings.HasPrefix(*url, "ws://") && !strings.HasPrefix(*url, "wss://"):
		return errors.New("-vts は、ws:// か wss:// で始めてください")
	}

	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port)) // 同じPCからだけ使える(R38.1)
	if err != nil {
		return fmt.Errorf("画面を開けません。-port で、ほかのポートを指定してください: %w", err)
	}
	defer listener.Close()

	var store tokenStore
	notice := ""
	if !*demo {
		if store, err = userTokenStore(); err != nil {
			notice = "許可を保存できません。次に起動したとき、もう一度許可が必要です: " + err.Error()
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopDemo := func() {}
	if *demo {
		*url, stopDemo = startDemo(ctx)
	}
	a := newApp(*url, store)
	a.state.Demo, a.state.Notice = *demo, notice

	actual := listener.Addr().(*net.TCPAddr).Port
	server := &http.Server{
		Handler:           a.handler(actual),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // 終わるとき、/events も終える
	}
	var wg sync.WaitGroup
	wg.Go(func() { a.run(ctx); stopDemo() })
	failed := make(chan error, 1)
	wg.Go(func() { failed <- server.Serve(listener) })
	fmt.Fprintf(out, "ブラウザで http://127.0.0.1:%d を開いてください。Ctrl+C で終わります。\n", actual)

	select {
	case err = <-failed:
	case <-ctx.Done():
		err = nil
	}
	cancel()
	wg.Go(func() { server.Shutdown(context.Background()) })
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(quitLimit): // 残りは、プログラムと一緒に終わる
	}
	return err
}
