package models

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
)

func Marshal(v any, opts ...json.Options) ([]byte, error) {
	return json.Marshal(v, append([]json.Options{jsontext.AllowInvalidUTF8(true)}, opts...)...)
}

func Unmarshal(b []byte, v any) error {
	return json.Unmarshal(b, v)
}
