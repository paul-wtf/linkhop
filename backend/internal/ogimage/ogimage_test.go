package ogimage

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
)

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return img
}

func samePixels(t *testing.T, got, want image.Image) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("bounds = %v, want %v", got.Bounds(), want.Bounds())
	}
	g, gok := got.(*image.RGBA)
	w, wok := want.(*image.RGBA)
	if gok && wok && g.Stride == w.Stride && bytes.Equal(g.Pix, w.Pix) {
		return
	}
	b := want.Bounds()
	diff := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			gr, gg, gb, ga := got.At(x, y).RGBA()
			wr, wg, wb, wa := want.At(x, y).RGBA()
			if gr != wr || gg != wg || gb != wb || ga != wa {
				if diff == 0 {
					t.Errorf("first difference at (%d,%d): got %v, want %v", x, y, got.At(x, y), want.At(x, y))
				}
				diff++
			}
		}
	}
	if diff > 0 {
		t.Errorf("%d pixels differ", diff)
	}
}

func golden(t *testing.T, name string) image.Image {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, data)
}

func render(t *testing.T, title, subtitle string, services ...string) image.Image {
	t.Helper()
	return decode(t, Render(title, subtitle, services))
}

func TestRenderMatchesPythonPixels(t *testing.T) {
	got := render(t, "Nightcall", "Kavinsky", "Spotify", "Deezer", "Apple Music")
	samePixels(t, got, golden(t, "og_nightcall.png"))
}

func TestRenderMatchesPythonPixelsForLongAndNonASCIIInput(t *testing.T) {
	got := render(t,
		"  Straße ﬁnal: Ünïcode & (Co.) 0123456789 - A Very Long Title Indeed  ",
		"Ça va? Beyoncé, Sigur Rós, Mötley Crüe, Björk, and many many others",
		"Spotify", "  ", "YouTube Music Premium Edition", "Deezer", "Apple Music", "SoundCloud", "Qobuz",
	)
	samePixels(t, got, golden(t, "og_stress.png"))
}

func TestRenderEncodesA1200x630RGBPNG(t *testing.T) {
	data := Render("Nightcall", "Kavinsky", nil)
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("not a PNG: %q", data[:8])
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 1200 || cfg.Height != 630 {
		t.Errorf("size = %dx%d", cfg.Width, cfg.Height)
	}
	if data[25] != 2 {
		t.Errorf("colour type = %d, want 2 (RGB)", data[25])
	}
}

func TestRenderShowsAtMostFiveBadgesOfFourteenCharacters(t *testing.T) {
	samePixels(t, render(t, "t", "", "A", "B", "C", "D", "E", "F"), render(t, "t", "", "A", "B", "C", "D", "E"))
	samePixels(t, render(t, "t", "", "ABCDEFGHIJKLMNOPQRST"), render(t, "t", "", "ABCDEFGHIJKLMN"))
}

func TestRenderAdvancesOneCellPerCodePoint(t *testing.T) {
	samePixels(t, render(t, "AéB", ""), render(t, "A B", ""))
	samePixels(t, render(t, "A😀B", ""), render(t, "A B", ""))
}

func TestRenderUppercasesAsPythonDoes(t *testing.T) {
	samePixels(t, render(t, "ß", ""), render(t, "SS", ""))
	samePixels(t, render(t, "ﬃ", ""), render(t, "FFI", ""))
	samePixels(t, render(t, "ŉ", ""), render(t, "éN", ""))
	samePixels(t, render(t, "ǰA", ""), render(t, "JéA", ""))
	samePixels(t, render(t, "ᾀB", ""), render(t, "ééB", ""))
	samePixels(t, render(t, "ı", ""), render(t, "I", ""))
	samePixels(t, render(t, "abc", ""), render(t, "ABC", ""))
}

func TestRenderTrimsWhitespaceAsPythonDoes(t *testing.T) {
	samePixels(t, render(t, " \u001fAB ", ""), render(t, "AB", ""))
	samePixels(t, render(t, "t", " "), render(t, "t", ""))
}
