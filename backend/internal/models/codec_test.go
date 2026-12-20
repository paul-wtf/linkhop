package models

import (
	"encoding/json/jsontext"
	"testing"
	"unicode/utf8"
)

const replacement = string(utf8.RuneError)

func TestMarshalReplacesInvalidUTF8(t *testing.T) {
	got, err := Marshal(ErrorBody{Code: "x", Message: "host: \xff.example"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"code":"x","message":"host: ` + replacement + `.example"}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestMarshalKeepsCallerOptions(t *testing.T) {
	lineSeparator := string(rune(0x2028))
	got, err := Marshal(map[string]string{"k": lineSeparator + "\xff"}, jsontext.EscapeForJS(true))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"k":"` + `\` + `u2028` + replacement + `"}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
