package models

import json "encoding/json/v2"

func Marshal(v any, opts ...json.Options) ([]byte, error) {
	return json.Marshal(v, opts...)
}

func Unmarshal(b []byte, v any) error {
	return json.Unmarshal(b, v)
}
