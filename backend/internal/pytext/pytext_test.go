package pytext

import (
	"regexp"
	"slices"
	"testing"
	"unicode/utf8"
)

// From CPython 3.14: [c for c in range(0x110000) if chr(c).isspace()], which equals re's \s.
var pythonSpaces = []rune{
	0x9, 0xa, 0xb, 0xc, 0xd, 0x1c, 0x1d, 0x1e, 0x1f, 0x20, 0x85, 0xa0, 0x1680,
	0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a,
	0x2028, 0x2029, 0x202f, 0x205f, 0x3000,
}

func TestIsSpaceAndSpaceCharsMatchPython(t *testing.T) {
	class := regexp.MustCompile(`^[` + SpaceChars + `]$`)
	var fromFunc, fromClass []rune
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if IsSpace(r) {
			fromFunc = append(fromFunc, r)
		}
		if utf8.ValidRune(r) && class.MatchString(string(r)) {
			fromClass = append(fromClass, r)
		}
	}
	if !slices.Equal(fromFunc, pythonSpaces) {
		t.Errorf("IsSpace = %U, want %U", fromFunc, pythonSpaces)
	}
	if !slices.Equal(fromClass, pythonSpaces) {
		t.Errorf("SpaceChars = %U, want %U", fromClass, pythonSpaces)
	}
}
