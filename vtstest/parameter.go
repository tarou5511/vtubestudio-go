package vtstest

import (
	"encoding/json"
	"slices"
)

// Parameter は、最初からあるパラメータ。
type Parameter struct {
	Name     string // FaceAngleX など
	Value    float64
	Min, Max float64
	Default  float64
}

// Injection は、受け取ったパラメータの値の送信。
type Injection struct {
	Values    []ParameterValue
	Add       bool  // 真なら足す、偽なら置き換える
	FaceFound *bool // 指定がなければ nil
}

// ParameterValue は、受け取ったパラメータの値。
type ParameterValue struct {
	Name   string
	Value  float64
	Weight *float64 // 指定がなければ nil
}

// custom は、プラグインが作ったパラメータ。
type custom struct {
	Parameter
	addedBy string
}

// SetParameters は、最初からあるパラメータを入れ替える。初めは1つもない。
// 要求で作られたカスタムパラメータは残る。
func (s *Server) SetParameters(parameters ...Parameter) {
	parameters = slices.Clone(parameters)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parameters = parameters
}

// Injected は、これまでに受け取った値の送信を、受け取った順にすべて返す。
// 失敗した要求は含まない。
func (s *Server) Injected() []Injection {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Injection
	for _, data := range s.injected {
		list = append(list, decodeInjection(data)) // 毎回読むので、返した値を変えても記録は変わらない
	}
	return list
}

func decodeInjection(data json.RawMessage) Injection {
	var d struct {
		FaceFound *bool  `json:"faceFound"`
		Mode      string `json:"mode"`
		Values    []struct {
			ID     string   `json:"id"`
			Value  float64  `json:"value"`
			Weight *float64 `json:"weight"`
		} `json:"parameterValues"`
	}
	json.Unmarshal(data, &d) // 読めない項目は、ないものとして扱う
	in := Injection{Add: d.Mode == "add", FaceFound: d.FaceFound}
	for _, v := range d.Values {
		in.Values = append(in.Values, ParameterValue{v.ID, v.Value, v.Weight})
	}
	return in
}

func (s *Server) inject(data json.RawMessage) (object, int, string) {
	in := decodeInjection(data)
	if len(in.Values) == 0 {
		return nil, 450, "No parameter values."
	}
	for _, v := range in.Values {
		if s.findDefault(v.Name) < 0 && s.findCustom(v.Name) < 0 {
			return nil, 453, "Parameter not found: " + v.Name
		}
	}
	s.injected = append(s.injected, data)
	return object{}, 0, ""
}

func (s *Server) listParameters() (object, int, string) {
	defaults, customs := []object{}, []object{}
	for _, p := range s.parameters {
		defaults = append(defaults, parameterEntry(p, "VTube Studio"))
	}
	for _, p := range s.customs {
		customs = append(customs, parameterEntry(p.Parameter, p.addedBy))
	}
	var m Model
	if i := s.current(); i >= 0 {
		m = s.models[i]
	}
	return object{"modelLoaded": m.Loaded, "modelName": m.Name, "modelID": m.ID,
		"defaultParameters": defaults, "customParameters": customs}, 0, ""
}

func parameterEntry(p Parameter, addedBy string) object {
	return object{"name": p.Name, "addedBy": addedBy, "value": p.Value, "min": p.Min, "max": p.Max, "defaultValue": p.Default}
}

func (s *Server) createParameter(plugin string, data json.RawMessage) (object, int, string) {
	var d struct {
		Name    string  `json:"parameterName"`
		Min     float64 `json:"min"`
		Max     float64 `json:"max"`
		Default float64 `json:"defaultValue"`
	}
	json.Unmarshal(data, &d)
	if s.findDefault(d.Name) >= 0 {
		return nil, 354, "A default parameter has this name."
	}
	p := custom{Parameter{Name: d.Name, Value: d.Default, Min: d.Min, Max: d.Max, Default: d.Default}, plugin}
	if i := s.findCustom(d.Name); i >= 0 {
		s.customs[i] = p
	} else {
		s.customs = append(s.customs, p)
	}
	return object{"parameterName": d.Name}, 0, ""
}

func (s *Server) deleteParameter(data json.RawMessage) (object, int, string) {
	var d struct {
		Name string `json:"parameterName"`
	}
	json.Unmarshal(data, &d)
	if s.findDefault(d.Name) >= 0 {
		return nil, 403, "Default parameters cannot be deleted."
	}
	i := s.findCustom(d.Name)
	if i < 0 {
		return nil, 401, "Custom parameter not found."
	}
	s.customs = slices.Delete(s.customs, i, i+1)
	return object{"parameterName": d.Name}, 0, ""
}

func (s *Server) findDefault(name string) int {
	return slices.IndexFunc(s.parameters, func(p Parameter) bool { return p.Name == name })
}

func (s *Server) findCustom(name string) int {
	return slices.IndexFunc(s.customs, func(p custom) bool { return p.Name == name })
}
