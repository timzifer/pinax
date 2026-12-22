package text_test

import (
	"os"
	"testing"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/text"
)

func family(t testing.TB) text.Family {
	data, err := os.ReadFile("testdata/NotoColorEmoji-subset.ttf")
	if err != nil {
		t.Fatal(err)
	}
	f, err := text.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if !f[0].Color() || f[0].Has('a') {
		t.Error("the emoji font is not seen as one")
	}
	fam := fonts.Default()
	fam.Fallback = f
	return fam
}

func TestDraw(t *testing.T) {
	r := text.NewRasterizer(family(t), 20, 1)
	m := r.Metrics()
	if m.Width != 12 || m.Height < 24 || m.Height > 30 || m.Baseline <= m.Height/2 || m.Underline <= m.Baseline {
		t.Errorf("metrics %+v", m)
	}
	for _, c := range []struct {
		s     string
		st    text.Style
		cells int
		kind  string
	}{
		{"a", 0, 1, "text"}, {"é", 0, 1, "text"}, {"e\u0301", text.Bold | text.Italic, 1, "text"}, {" ", 0, 1, ""},
		{"😀", text.Emoji, 2, "color"}, {"😀", 0, 2, "color"}, {"👩\u200d👩\u200d👧", text.Emoji, 2, "color"},
		{"🇩🇪", text.Emoji, 2, "color"}, {"👍\U0001F3FD", text.Emoji, 2, "color"},
		{"\u4e16", 0, 2, "text"},  // a box, as no font has it
		{"a\u0f39", 0, 1, "text"}, // the mark is missing
	} {
		img := r.Draw(c.s, c.st, c.cells)
		kind := ""
		if img != nil {
			kind = "text"
			n := len(img.Alpha)
			if img.Pix != nil {
				kind, n = "color", len(img.Pix)/4
			}
			if n != img.Rect.Dx()*img.Rect.Dy() {
				t.Errorf("%q: %d pixels in %v", c.s, n, img.Rect)
			}
			if img.Rect.Min.Y < 0 || img.Rect.Max.Y > m.Height || img.Rect.Min.X < -m.Width || img.Rect.Max.X > (c.cells+1)*m.Width {
				t.Errorf("%q: outside of its cells: %v", c.s, img.Rect)
			}
		}
		if kind != c.kind {
			t.Errorf("%q: %q, want %q", c.s, kind, c.kind)
		}
	}
}

// Styles that a family lacks are made from the regular one.
func TestImitated(t *testing.T) {
	only := text.Family{Regular: fonts.Default().Regular}
	r := text.NewRasterizer(only, 40, 1)
	ink := func(st text.Style) (n int) {
		for _, a := range r.Draw("l", st, 1).Alpha {
			n += int(a)
		}
		return n
	}
	if plain, bold := ink(0), ink(text.Bold); bold <= plain {
		t.Errorf("bold has %d ink, regular %d", bold, plain)
	}
	if a, b := r.Draw("l", 0, 1).Rect, r.Draw("l", text.Italic, 1).Rect; a == b {
		t.Error("italic looks like regular")
	}
}

func FuzzParse(f *testing.F) {
	data, _ := os.ReadFile("testdata/NotoColorEmoji-subset.ttf")
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		fs, err := text.Parse(data)
		if err != nil {
			return
		}
		r := text.NewRasterizer(text.Family{Regular: fs[0]}, 16, 1)
		r.Draw("😀", text.Emoji, 2)
		r.Draw("0", 0, 1)
	})
}
