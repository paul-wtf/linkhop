package adapters

import "strings"

func NonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func StripQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, "")
}
