package vts

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
)

// paths は、JSONの値の中にある、すべての項目の場所を返す。
func paths(v any) (list [][]string) {
	add := func(key string, child any) {
		if _, ok := v.(object); ok {
			list = append(list, []string{key})
		}
		for _, p := range paths(child) {
			list = append(list, append([]string{key}, p...))
		}
	}
	switch v := v.(type) {
	case object:
		for k, child := range v {
			add(k, child)
		}
	case []any:
		for i, child := range v {
			add(strconv.Itoa(i), child)
		}
	}
	return list
}

func remove(v any, path []string) {
	for ; len(path) > 1; path = path[1:] {
		if list, ok := v.([]any); ok {
			i, _ := strconv.Atoi(path[0])
			v = list[i]
		} else {
			v = v.(object)[path[0]]
		}
	}
	delete(v.(object), path[0])
}

// eachField は、example の項目を1つずつ抜いて call に渡す。required にある場所
// (parameters.name のように書く)の項目を抜くと ErrUnexpectedResponse になり、
// ほかでは成功することを確かめる。
func eachField(t *testing.T, example string, required []string, call func(data string) error) {
	t.Helper()
	parse := func() (v any) {
		if err := json.Unmarshal([]byte(example), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	seen := map[string]bool{}
	for _, p := range paths(parse()) {
		v := parse()
		remove(v, p)
		b, _ := json.Marshal(v)
		keys := slices.DeleteFunc(slices.Clone(p), func(k string) bool { _, err := strconv.Atoi(k); return err == nil })
		name := strings.Join(keys, ".")
		seen[name] = true
		err := call(string(b))
		if want := slices.Contains(required, name); errors.Is(err, ErrUnexpectedResponse) != want || !want && err != nil {
			t.Errorf("%s がない: err = %v", name, err)
		}
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("例に %s がない", name)
		}
	}
	for _, data := range []string{`{}`, `null`, `[]`} {
		if err := call(data); !errors.Is(err, ErrUnexpectedResponse) {
			t.Errorf("%s: err = %v", data, err)
		}
	}
}

// eachResponseField は、要求の応答で eachField を行う。
func eachResponseField(t *testing.T, messageType, example string, required []string, call func(*Client) error) {
	t.Helper()
	var data atomic.Value
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) {
			reply(c, m.id(), messageType, data.Load().(string))
		}
	}))
	eachField(t, example, required, func(d string) error {
		data.Store(d)
		return call(c)
	})
}

// wantRequest は、call が送った最初の要求の種類と data を確かめる。
func wantRequest(t *testing.T, messageType, response string, data any, call func(*Client) error) {
	t.Helper()
	m := exchange(t, strings.TrimSuffix(messageType, "Request")+"Response", response, func(c *Client) {
		if err := call(c); err != nil {
			t.Error(err)
		}
	})
	if m["messageType"] != messageType || !reflect.DeepEqual(m["data"], data) {
		t.Errorf("送った要求: %v\ndata は %v のはず", m, data)
	}
}

// notSent は、call が何も送らずに失敗することを確かめる。
func notSent(t *testing.T, call func(*Client) error) {
	t.Helper()
	state := `{"active":true,"vTubeStudioVersion":"1","currentSessionAuthenticated":true}`
	first := exchange(t, "APIStateResponse", state, func(c *Client) {
		if call(c) == nil {
			t.Error("失敗しなかった")
		}
		c.APIState(t.Context())
	})
	if first["messageType"] != "APIStateRequest" {
		t.Errorf("送った: %v", first)
	}
}
