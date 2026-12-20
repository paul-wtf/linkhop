package pytext

import "unicode"

// SpaceChars is Python's \s as the inside of an RE2 character class; RE2's \s is ASCII-only.
const SpaceChars = `\t-\r\x1c-\x20\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func IsSpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}
