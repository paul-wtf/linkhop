package models

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"iter"
)

type TargetMap struct {
	keys   []string
	values map[string]TargetResult
}

func (m *TargetMap) Set(id string, r TargetResult) {
	if m.values == nil {
		m.values = make(map[string]TargetResult)
	}
	if _, ok := m.values[id]; !ok {
		m.keys = append(m.keys, id)
	}
	m.values[id] = r
}

func (m TargetMap) Get(id string) (TargetResult, bool) {
	r, ok := m.values[id]
	return r, ok
}

func (m TargetMap) Keys() []string {
	return append([]string(nil), m.keys...)
}

func (m TargetMap) Len() int {
	return len(m.keys)
}

func (m TargetMap) All() iter.Seq2[string, TargetResult] {
	return func(yield func(string, TargetResult) bool) {
		for _, k := range m.keys {
			if !yield(k, m.values[k]) {
				return
			}
		}
	}
}

func (m TargetMap) Filter(keep func(string) bool) TargetMap {
	var out TargetMap
	for k, r := range m.All() {
		if keep(k) {
			out.Set(k, r)
		}
	}
	return out
}

func (m TargetMap) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for k, r := range m.All() {
		if err := enc.WriteToken(jsontext.String(k)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, r); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

func (m *TargetMap) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch kind := dec.PeekKind(); kind {
	case 'n':
		_, err := dec.ReadToken()
		return err
	case '{':
	default:
		return fmt.Errorf("models: targets must be a JSON object, got %v", kind)
	}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	var out TargetMap
	for dec.PeekKind() != '}' {
		keyTok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		key := keyTok.String()
		var r TargetResult
		if err := json.UnmarshalDecode(dec, &r); err != nil {
			return err
		}
		out.Set(key, r)
	}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	*m = out
	return nil
}

func (m TargetMap) MarshalJSON() ([]byte, error) {
	return json.Marshal(m)
}

func (m *TargetMap) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, m)
}
