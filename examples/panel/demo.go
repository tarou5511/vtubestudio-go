package main

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"

	vts "github.com/tarou5511/vtubestudio-go"
	"github.com/tarou5511/vtubestudio-go/vtstest"
)

// startDemo は、VTube Studio の代わりのサーバーを始め、つなぐ先と、片付ける関数を返す。
func startDemo(ctx context.Context) (url string, stop func()) {
	server := vtstest.NewServer()
	d := &demo{server: server, models: demoModels()}
	server.SetModels(d.models...)
	var wg sync.WaitGroup
	wg.Go(func() { d.run(ctx) })
	return server.URL, func() { wg.Wait(); server.Close() }
}

func demoModels() []vtstest.Model {
	hotkeys := func(prefix, first, second string) []vtstest.Hotkey {
		return []vtstest.Hotkey{
			{ID: prefix + "1", Name: first, Type: "ToggleExpression", File: first + ".exp3.json"},
			{ID: prefix + "2", Name: second, Type: "ToggleExpression", File: second + ".exp3.json"},
			{ID: prefix + "3", Name: "手を振る", Type: "TriggerAnimation", File: "wave.motion3.json"},
			{ID: prefix + "4", Name: "モデルを切り替える", Type: "ChangeVTSModel"},
		}
	}
	model := func(id, name, first, second string) vtstest.Model {
		return vtstest.Model{ID: id, Name: name, Hotkeys: hotkeys(id, first, second),
			Expressions: []vtstest.Expression{{File: first + ".exp3.json"}, {File: second + ".exp3.json"}},
			ArtMeshes:   []vtstest.ArtMesh{{Name: "hair"}, {Name: "face"}},
			Physics:     &vtstest.Physics{Enabled: true, Strength: 50, Groups: []vtstest.PhysicsGroup{{ID: "hair", Name: "髪", Strength: 1, Wind: 1}}}}
	}
	models := []vtstest.Model{model("demo-a", "さくら", "笑顔", "泣き顔"), model("demo-b", "あおい", "ウインク", "怒り顔")}
	models[0].Loaded = true
	return models
}

// demo は、偽のサーバーが自動では行わない、ホットキーの結果と通知を補う。
type demo struct {
	server *vtstest.Server
	models []vtstest.Model
}

func (d *demo) run(ctx context.Context) {
	c, err := d.connect(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Print("お試しの準備に失敗しました: ", err)
		}
		return
	}
	defer c.Close()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for done := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, t := range d.server.Triggered()[done:] {
			done++
			d.apply(ctx, c, t.HotkeyID)
		}
	}
}

func (d *demo) connect(ctx context.Context) (*vts.Client, error) {
	c, err := vts.Dial(ctx, &vts.Options{URL: d.server.URL})
	if err != nil {
		return nil, err
	}
	if _, err := c.Login(ctx, vts.Plugin{Name: "panel demo", Developer: plugin.Developer}, ""); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// apply は、実行されたホットキーの結果を、モデルに反映して知らせる。
func (d *demo) apply(ctx context.Context, c *vts.Client, id string) {
	now := slices.IndexFunc(d.models, func(m vtstest.Model) bool { return m.Loaded })
	i := slices.IndexFunc(d.models[now].Hotkeys, func(h vtstest.Hotkey) bool { return h.ID == id })
	if i < 0 {
		return // 切り替わる前に押された
	}
	m, h := &d.models[now], d.models[now].Hotkeys[i]
	defer d.server.Emit("HotkeyTriggeredEvent", map[string]any{"hotkeyID": h.ID, "hotkeyName": h.Name, "hotkeyAction": h.Type, "hotkeyFile": h.File,
		"hotkeyTriggeredByAPI": true, "modelID": m.ID, "modelName": m.Name, "isLive2DItem": false})
	if h.Type != "ToggleExpression" && h.Type != "ChangeVTSModel" {
		return
	}
	// 表情は画面からも変わるので、SetModels で戻さないように、今の状態を写す。
	list, err := c.Expressions(ctx)
	if err != nil {
		return
	}
	for j, e := range list.Expressions {
		m.Expressions[j].Active = e.Active != (h.Type == "ToggleExpression" && e.File == h.File)
	}
	if h.Type == "ToggleExpression" {
		d.server.SetModels(d.models...)
		return
	}
	next := &d.models[(now+1)%len(d.models)]
	m.Loaded, next.Loaded = false, true
	d.server.SetModels(d.models...)
	for _, m := range []*vtstest.Model{m, next} {
		d.server.Emit("ModelLoadedEvent", map[string]any{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID})
	}
}
