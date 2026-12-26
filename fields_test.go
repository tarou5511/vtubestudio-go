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

// holder は、path の項目を持つオブジェクトを返す。
func holder(v any, path []string) object {
	for ; len(path) > 1; path = path[1:] {
		if list, ok := v.([]any); ok {
			i, _ := strconv.Atoi(path[0])
			v = list[i]
		} else {
			v = v.(object)[path[0]]
		}
	}
	return v.(object)
}

// eachField は、example の項目を1つずつ抜いて call に渡す。required にある場所
// (parameters.name のように書く)の項目を抜くと ErrUnexpectedResponse になり、
// ほかでは成功することを確かめる。required の項目は、型を変えても同じ失敗になることも確かめる。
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
		key := p[len(p)-1]
		delete(holder(v, p), key)
		b, _ := json.Marshal(v)
		keys := slices.DeleteFunc(slices.Clone(p), func(k string) bool { _, err := strconv.Atoi(k); return err == nil })
		name := strings.Join(keys, ".")
		seen[name] = true
		err := call(string(b))
		if want := slices.Contains(required, name); errors.Is(err, ErrUnexpectedResponse) != want || !want && err != nil {
			t.Errorf("%s がない: err = %v", name, err)
		}
		if !slices.Contains(required, name) {
			continue
		}
		v = parse()
		if o := holder(v, p); reflect.TypeOf(o[key]) == reflect.TypeFor[string]() {
			o[key] = 5
		} else {
			o[key] = "x"
		}
		b, _ = json.Marshal(v)
		if err := call(string(b)); !errors.Is(err, ErrUnexpectedResponse) {
			t.Errorf("%s の型が違う: err = %v", name, err)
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

// eachBool は、example の真偽を1つずつ反転して call に渡し、結果の対応する項目だけが
// 反転することを確かめる。fields は、場所(expressions.active のように書く)と、結果の項目
// (Expressions.active のように、一覧の添字を除いて書く)の対応。want は、example の結果。
func eachBool(t *testing.T, example string, fields map[string]string, want any, call func(data string) (any, error)) {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(example), &v); err != nil {
		t.Fatal(err)
	}
	result := reflect.New(reflect.TypeOf(want)).Elem()
	result.Set(reflect.ValueOf(want))
	seen := map[string]bool{}
	for _, p := range paths(v) {
		parent := v
		for _, k := range p[:len(p)-1] {
			if list, ok := parent.([]any); ok {
				i, _ := strconv.Atoi(k)
				parent = list[i]
			} else {
				parent = parent.(object)[k]
			}
		}
		last := p[len(p)-1]
		on, ok := parent.(object)[last].(bool)
		if !ok {
			continue
		}
		var keys, indexes []string
		for _, k := range p {
			if _, err := strconv.Atoi(k); err == nil {
				indexes = append(indexes, k)
			} else {
				keys = append(keys, k)
			}
		}
		name := strings.Join(keys, ".")
		field, ok := fields[name]
		if !ok {
			t.Errorf("%s に対応する項目が書かれていない", name)
			continue
		}
		seen[name] = true
		if field == "" { // ほかの項目にも影響するので、別のテストで確かめる
			continue
		}
		target := result
		for _, f := range strings.Split(field, ".") {
			if target = target.FieldByName(f); target.Kind() == reflect.Slice {
				i, _ := strconv.Atoi(indexes[0])
				target, indexes = target.Index(i), indexes[1:]
			}
		}
		parent.(object)[last] = !on
		target.SetBool(!on)
		b, _ := json.Marshal(v)
		if got, err := call(string(b)); err != nil || !reflect.DeepEqual(got, result.Interface()) {
			t.Errorf("%s を %v にした: got %+v, %v\nwant %+v", strings.Join(p, "."), !on, got, err, result)
		}
		parent.(object)[last] = on
		target.SetBool(on)
	}
	if len(seen) != len(fields) {
		t.Errorf("例にある真偽 = %v、%v のはず", seen, fields)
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
	const state = `{"active":true,"vTubeStudioVersion":"1","currentSessionAuthenticated":true}`
	first := make(chan any, 1)
	c := mustDial(t, pipeServer(t, nil, func(c *websocket.Conn) {
		for m := read(c); m != nil; m = read(c) { // 送ってしまっても、待たずに失敗させる
			select {
			case first <- m["messageType"]:
			default:
			}
			reply(c, m.id(), "APIStateResponse", state)
		}
	}))
	if call(c) == nil {
		t.Error("失敗しなかった")
	}
	if _, err := c.APIState(t.Context()); err != nil {
		t.Fatal(err)
	}
	if kind := await(t, first); kind != "APIStateRequest" {
		t.Errorf("送った: %v", kind)
	}
}
