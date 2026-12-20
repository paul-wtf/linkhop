package ogimage

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"unicode"
)

const (
	width  = 1200
	height = 630
)

var (
	crust    = color.RGBA{17, 17, 27, 255}
	base     = color.RGBA{30, 30, 46, 255}
	surface0 = color.RGBA{49, 50, 68, 255}
	text     = color.RGBA{205, 214, 244, 255}
	subtext  = color.RGBA{166, 173, 200, 255}
	teal     = color.RGBA{148, 226, 213, 255}
)

// Each row is a 5-bit mask, most significant bit leftmost.
var font = map[rune][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'!': {4, 4, 4, 4, 4, 0, 4},
	'&': {12, 18, 20, 8, 21, 18, 13},

	'\'': {4, 4, 0, 0, 0, 0, 0},

	'(': {2, 4, 8, 8, 8, 4, 2},
	')': {8, 4, 2, 2, 2, 4, 8},
	',': {0, 0, 0, 0, 4, 4, 8},
	'-': {0, 0, 0, 14, 0, 0, 0},
	'.': {0, 0, 0, 0, 0, 12, 12},
	'/': {1, 2, 2, 4, 8, 8, 16},
	':': {0, 4, 0, 0, 0, 4, 0},
	'?': {14, 17, 2, 4, 4, 0, 4},
	'0': {14, 17, 19, 21, 25, 17, 14},
	'1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 6, 8, 16, 31},
	'3': {14, 17, 1, 6, 1, 17, 14},
	'4': {2, 6, 10, 18, 31, 2, 2},
	'5': {31, 16, 30, 1, 1, 17, 14},
	'6': {6, 8, 16, 30, 17, 17, 14},
	'7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 2, 12},
	'A': {14, 17, 17, 31, 17, 17, 17},
	'B': {30, 17, 17, 30, 17, 17, 30},
	'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {28, 18, 17, 17, 17, 18, 28},
	'E': {31, 16, 16, 30, 16, 16, 31},
	'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15},
	'H': {17, 17, 17, 31, 17, 17, 17},
	'I': {14, 4, 4, 4, 4, 4, 14},
	'J': {7, 2, 2, 2, 18, 18, 12},
	'K': {17, 18, 20, 24, 20, 18, 17},
	'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 21, 17, 17, 17},
	'N': {17, 25, 21, 19, 17, 17, 17},
	'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16},
	'Q': {14, 17, 17, 17, 21, 18, 13},
	'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30},
	'T': {31, 4, 4, 4, 4, 4, 4},
	'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4},
	'W': {17, 17, 17, 21, 21, 27, 17},
	'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4},
	'Z': {31, 1, 2, 4, 8, 16, 31},
}

// Python's str.upper uses full case mapping, which can turn one character into several cells. A blank stands for any
// result without a glyph; the runes in twoCells and threeCells expand to that many blanks.
var fullUpper = map[rune]string{
	'ß': "SS", 'ŉ': " N", 'ǰ': "J ", 'ẖ': "H ", 'ẗ': "T ", 'ẘ': "W ", 'ẙ': "Y ", 'ẚ': "A ",
	'ﬀ': "FF", 'ﬁ': "FI", 'ﬂ': "FL", 'ﬃ': "FFI", 'ﬄ': "FFL", 'ﬅ': "ST", 'ﬆ': "ST",
}

const (
	twoCells   = "ևὐᾀᾁᾂᾃᾄᾅᾆᾇᾈᾉᾊᾋᾌᾍᾎᾏᾐᾑᾒᾓᾔᾕᾖᾗᾘᾙᾚᾛᾜᾝᾞᾟᾠᾡᾢᾣᾤᾥᾦᾧᾨᾩᾪᾫᾬᾭᾮᾯᾲᾳᾴᾶᾼῂῃῄῆῌῖῤῦῲῳῴῶῼﬓﬔﬕﬖﬗ"
	threeCells = "ΐΰὒὔὖᾷῇῒΐῗῢΰῧῷ"
)

func isSpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}

func upper(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case fullUpper[r] != "":
			out = append(out, []rune(fullUpper[r])...)
		case strings.ContainsRune(twoCells, r):
			out = append(out, ' ', ' ')
		case strings.ContainsRune(threeCells, r):
			out = append(out, ' ', ' ', ' ')
		default:
			out = append(out, unicode.ToUpper(r))
		}
	}
	return out
}

func clip(s string, max int) string {
	s = strings.TrimFunc(s, isSpace)
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	x0, x1 = max(0, min(width, x0)), max(0, min(width, x1))
	y0, y1 = max(0, min(height, y0)), max(0, min(height, y1))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func drawText(img *image.RGBA, s string, x, y, scale int, c color.RGBA, maxWidth int) {
	cx := x
	for _, r := range upper(s) {
		if cx+5*scale > x+maxWidth {
			break
		}
		for row, mask := range font[r] {
			for col := range 5 {
				if mask&(1<<(4-col)) != 0 {
					px, py := cx+col*scale, y+row*scale
					fillRect(img, px, py, px+scale, py+scale, c)
				}
			}
		}
		cx += 6 * scale
	}
}

func Render(title, subtitle string, services []string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fillRect(img, 0, 0, width, height, crust)
	fillRect(img, 56, 56, width-56, height-56, base)
	fillRect(img, 56, 56, 72, height-56, teal)

	drawText(img, "LINKHOP.", 116, 108, 4, teal, 400)
	drawText(img, clip(title, 38), 116, 210, 6, text, width-220)
	if sub := clip(subtitle, 48); sub != "" {
		drawText(img, sub, 116, 290, 4, subtext, width-220)
	}

	px, py := 116, 450
	for _, svc := range services[:min(5, len(services))] {
		label := clip(svc, 14)
		if label == "" {
			continue
		}
		pillWidth := len([]rune(label))*18 + 36
		if px+pillWidth > width-100 {
			break
		}
		fillRect(img, px, py, px+pillWidth, py+52, surface0)
		drawText(img, label, px+18, py+15, 3, text, pillWidth-24)
		px += pillWidth + 18
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
