package vtstest

import (
	"reflect"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const (
	injectType     = "InjectParameterDataRequest"
	parametersType = "InputParameterListRequest"
	createType     = "ParameterCreationRequest"
	deleteType     = "ParameterDeletionRequest"

	angleX = `{"name":"FaceAngleX","addedBy":"VTube Studio","value":1.5,"min":-30,"max":30,"defaultValue":0}`
	mouth  = `{"name":"MouthOpen","addedBy":"VTube Studio","value":0,"min":0,"max":1,"defaultValue":0.5}`
)

func parameters(t *testing.T) (*Server, *websocket.Conn) {
	t.Helper()
	s, c := scene(t)
	s.SetParameters(Parameter{Name: "FaceAngleX", Value: 1.5, Min: -30, Max: 30}, Parameter{Name: "MouthOpen", Max: 1, Default: 0.5})
	return s, c
}

func wantList(t *testing.T, c *websocket.Conn, model, defaults, custom string) {
	t.Helper()
	wantData(t, ask(t, c, parametersType, ""), "InputParameterListResponse",
		`{`+model+`,"defaultParameters":[`+defaults+`],"customParameters":[`+custom+`]}`)
}

func TestR7_14_Parameters(t *testing.T) {
	s, c := parameters(t)
	const akari = `"modelLoaded":true,"modelName":"Akari","modelID":"m1"`
	wantList(t, c, akari, angleX+","+mouth, "")

	create := func(data, name string) {
		t.Helper()
		wantData(t, ask(t, c, createType, data), "ParameterCreationResponse", `{"parameterName":"`+name+`"}`)
	}
	create(`"parameterName":"HeartRate","explanation":"e","min":40,"max":200,"defaultValue":60`, "HeartRate")
	create(`"parameterName":"Second","min":0,"max":1,"defaultValue":0`, "Second")
	second := `{"name":"Second","addedBy":"My Cool Plugin","value":0,"min":0,"max":1,"defaultValue":0}`
	wantList(t, c, akari, angleX+","+mouth,
		`{"name":"HeartRate","addedBy":"My Cool Plugin","value":60,"min":40,"max":200,"defaultValue":60},`+second)

	// 同じ名前なら、範囲と初期値を上書きする。
	create(`"parameterName":"HeartRate","min":1,"max":2,"defaultValue":3`, "HeartRate")
	wantList(t, c, akari, angleX+","+mouth,
		`{"name":"HeartRate","addedBy":"My Cool Plugin","value":3,"min":1,"max":2,"defaultValue":3},`+second)

	// 先頭でなくても、指定したものだけが消える。
	create(`"parameterName":"Third","min":0,"max":1,"defaultValue":0`, "Third")
	wantData(t, ask(t, c, deleteType, `"parameterName":"Third"`), "ParameterDeletionResponse", `{"parameterName":"Third"}`)
	wantList(t, c, akari, angleX+","+mouth,
		`{"name":"HeartRate","addedBy":"My Cool Plugin","value":3,"min":1,"max":2,"defaultValue":3},`+second)

	wantError(t, ask(t, c, createType, `"parameterName":"FaceAngleX","min":0,"max":1,"defaultValue":0`), 354)
	wantError(t, ask(t, c, deleteType, `"parameterName":"FaceAngleX"`), 403)
	wantError(t, ask(t, c, deleteType, `"parameterName":"Nothing"`), 401)
	wantData(t, ask(t, c, deleteType, `"parameterName":"HeartRate"`), "ParameterDeletionResponse", `{"parameterName":"HeartRate"}`)
	wantError(t, ask(t, c, deleteType, `"parameterName":"HeartRate"`), 401)

	// 入れ替えても、作ったものは残る。モデルがなくても一覧は返る。
	s.SetParameters()
	s.SetModels()
	wantList(t, c, `"modelLoaded":false,"modelName":"","modelID":""`, "", second)
}

func TestR7_14_StartsEmpty(t *testing.T) {
	s, c := start(t)
	if !auth(t, c, getToken(t, c)) {
		t.Fatal("認証できない")
	}
	wantList(t, c, `"modelLoaded":false,"modelName":"","modelID":""`, "", "")
	if got := s.Injected(); len(got) != 0 {
		t.Errorf("初めから記録がある: %v", got)
	}
}

// 渡した値を後から変えても、サーバーの中身は変わらない。
func TestR7_14_SetCopies(t *testing.T) {
	s, c := scene(t)
	p := []Parameter{{Name: "a"}}
	s.SetParameters(p...)
	p[0].Name = "b"
	wantData(t, ask(t, c, injectType, `"parameterValues":[{"id":"a","value":1}]`), "InjectParameterDataResponse", `{}`)
}

func TestR7_15_R7_16_Inject(t *testing.T) {
	s, c := parameters(t)
	ask(t, c, createType, `"parameterName":"Custom","min":0,"max":1,"defaultValue":0`)
	for _, data := range []string{
		`"faceFound":false,"mode":"set","parameterValues":[{"id":"FaceAngleX","value":12.31},{"id":"Custom","weight":0.8,"value":0.7}]`,
		`"faceFound":true,"mode":"add","parameterValues":[{"id":"MouthOpen","value":0,"weight":0}]`,
		`"parameterValues":[{"id":"FaceAngleX","value":100}]`, // mode がなければ set。範囲の外も受け取る
	} {
		wantData(t, ask(t, c, injectType, data), "InjectParameterDataResponse", `{}`)
	}
	for _, tt := range []struct {
		data string
		id   float64
	}{
		{`"parameterValues":[{"id":"Nothing","value":1}]`, 453},
		{`"parameterValues":[{"id":"FaceAngleX","value":1},{"id":"Nothing","value":1}]`, 453},
		{`"parameterValues":[{"value":1}]`, 453},
		{`"parameterValues":[]`, 450},
		{``, 450},
	} {
		wantError(t, ask(t, c, injectType, tt.data), tt.id)
	}
	s.Fail(injectType, 454)
	wantError(t, ask(t, c, injectType, `"parameterValues":[{"id":"FaceAngleX","value":1}]`), 454)
	s.Reset(injectType)
	ask(t, c, deleteType, `"parameterName":"Custom"`)
	wantError(t, ask(t, c, injectType, `"parameterValues":[{"id":"Custom","value":1}]`), 453)

	// 失敗したものは入らず、消した後も記録は残る。
	want := []Injection{
		{FaceFound: new(false), Values: []ParameterValue{{Name: "FaceAngleX", Value: 12.31}, {Name: "Custom", Value: 0.7, Weight: new(0.8)}}},
		{FaceFound: new(true), Add: true, Values: []ParameterValue{{Name: "MouthOpen", Weight: new(0.0)}}},
		{Values: []ParameterValue{{Name: "FaceAngleX", Value: 100}}},
	}
	got := s.Injected()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	*got[0].FaceFound = true
	*got[0].Values[1].Weight = 0
	got[1].Values[0].Name = "changed"
	if !reflect.DeepEqual(s.Injected(), want) {
		t.Error("返した値を変えると、記録も変わる")
	}
	// 一覧の値は、送信で変わらない。
	wantList(t, c, `"modelLoaded":true,"modelName":"Akari","modelID":"m1"`, angleX+","+mouth, "")
}

func TestR7_17_ParametersNeedAuth(t *testing.T) {
	s, authed := parameters(t)
	c := dial(t, s)
	for typ, data := range map[string]string{
		parametersType: "", createType: `"parameterName":"New1","min":0,"max":1,"defaultValue":0`,
		deleteType: `"parameterName":"Nothing"`, injectType: `"parameterValues":[{"id":"FaceAngleX","value":1}]`,
	} {
		wantError(t, ask(t, c, typ, data), 8)
	}
	if got := s.Injected(); len(got) != 0 {
		t.Errorf("認証していないのに記録した: %v", got)
	}
	wantList(t, authed, `"modelLoaded":true,"modelName":"Akari","modelID":"m1"`, angleX+","+mouth, "")
}

func TestQ2_ConcurrentParameters(t *testing.T) {
	s, c := parameters(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { s.SetParameters(Parameter{Name: "FaceAngleX"}) },
		func() { s.Injected() },
	} {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					f()
				}
			}
		})
	}
	for range 100 {
		ask(t, c, createType, `"parameterName":"Test"`)
		ask(t, c, injectType, `"parameterValues":[{"id":"FaceAngleX","value":1}]`)
		ask(t, c, parametersType, "")
		ask(t, c, deleteType, `"parameterName":"Test"`)
	}
	close(stop)
	wg.Wait()
}
