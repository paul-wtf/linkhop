package models

import (
	"bytes"
	"encoding/json"
	"errors"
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

func (m TargetMap) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		val, err := json.Marshal(m.values[k])
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (m *TargetMap) UnmarshalJSON(data []byte) error {
	if string(bytes.TrimSpace(data)) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("models: targets must be a JSON object")
	}
	var out TargetMap
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyTok.(string)
		if !ok {
			return errors.New("models: targets key is not a string")
		}
		var r TargetResult
		if err := dec.Decode(&r); err != nil {
			return err
		}
		out.Set(key, r)
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	*m = out
	return nil
}
