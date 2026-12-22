package text_test

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"os"
	"runtime"
	"testing"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/text"
)

var update = flag.Bool("update", false, "write the golden pictures")

func family(t testing.TB) text.Family {
	f := parse(t, "testdata/NotoColorEmoji-subset.ttf")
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

// testGlyphs are the characters of testdata/test_glyphs-glyf_colr_1.ttf from
// github.com/googlefonts/color-fonts, which try everything COLRv1 has.
func testGlyphs() (all []rune) {
	for _, r := range [][2]rune{
		{0xF0100, 0xF0103}, {0xF0200, 0xF0247}, {0xF0300, 0xF0305}, {0xF0500, 0xF0508}, {0xF0600, 0xF0603}, {0xF0700, 0xF0705},
		{0xF0800, 0xF0803}, {0xF0900, 0xF0906}, {0xF0A00, 0xF0A1B}, {0xF0B00, 0xF0B07}, {0xF0C00, 0xF0C0A}, {0xF0D00, 0xF0D00},
		{0xF0E00, 0xF0E01}, {0xF0F00, 0xF0F06}, {0xF1000, 0xF1000}, {0xF1100, 0xF1101}, {0xF1200, 0xF1200}, {0xF1300, 0xF1317}, {0xF1400, 0xF140F},
	} {
		for c := r[0]; c <= r[1]; c++ {
			all = append(all, c)
		}
	}
	return all
}

// TestPaint compares gradients, transforms and compositing with a picture that
// was checked against what Skia draws (through blackrenderer).
func TestPaint(t *testing.T) {
	fs := parse(t, "testdata/test_glyphs-glyf_colr_1.ttf")
	r := text.NewRasterizer(text.Family{Regular: fs[0]}, 40, 1)
	m := r.Metrics()
	w, h := 2*m.Width, m.Height
	all := testGlyphs()
	got := image.NewRGBA(image.Rect(0, 0, 20*w, (len(all)+19)/20*h))
	draw.Draw(got, got.Rect, image.White, image.Point{}, draw.Src)
	for i, c := range all {
		img := r.Draw(string(c), text.Emoji, 2)
		if img == nil || img.Pix == nil { // not a colour glyph
			continue
		}
		src := &image.RGBA{Pix: img.Pix, Stride: img.Rect.Dx() * 4, Rect: img.Rect}
		draw.Draw(got, img.Rect.Add(image.Pt(i%20*w, i/20*h)), src, img.Rect.Min, draw.Over)
	}
	if *update {
		var b bytes.Buffer
		if err := png.Encode(&b, got); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("testdata/paint.png", b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("testdata/paint.png")
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if want.Bounds() != got.Rect {
		t.Fatalf("size %v, want %v", got.Rect, want.Bounds())
	}
	bad := map[string]int{}
	for y := range got.Rect.Dy() {
		for x := range got.Rect.Dx() {
			r, g, b, _ := want.At(x, y).RGBA()
			p := got.RGBAAt(x, y)
			for _, d := range []int{int(r>>8) - int(p.R), int(g>>8) - int(p.G), int(b>>8) - int(p.B)} {
				if d < -2 || d > 2 {
					bad[fmt.Sprintf("%X", all[min(y/h*20+x/w, len(all)-1)])]++
				}
			}
		}
	}
	// Processors round differently, which can move single pixels at the hard
	// edges of a gradient.
	for c, n := range bad {
		if n > 6 {
			t.Errorf("%s: %d values differ", c, n)
		}
	}
}

func parse(t testing.TB, file string) []*text.Font {
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	fs, err := text.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

var damaged = []string{"testdata/NotoColorEmoji-subset.ttf", "testdata/test_glyphs-glyf_colr_1.ttf", "../fonts/JetBrainsMono-Regular.ttf"}

// TestDamaged reads fonts with some bytes changed. The font reader panics on
// some, which must not get out, and sizes must stay sane.
func TestDamaged(t *testing.T) {
	var files [3][]byte
	for i, name := range damaged {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = data
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const n = 6000
	defer func() {
		runtime.ReadMemStats(&after)
		if mean := (after.TotalAlloc - before.TotalAlloc) / n; mean > 4<<20 {
			t.Errorf("%d bytes for each font", mean)
		}
	}()
	for seed := range uint64(n) {
		data := files[seed%3]
		r := rand.New(rand.NewPCG(seed, 1))
		d := bytes.Clone(data)
		for range 1 + r.IntN(6) {
			at := r.IntN(len(d))
			if r.IntN(2) == 0 {
				at = r.IntN(3000)
			}
			d[at] = byte(r.Uint32())
		}
		try(t, d)
	}
}

func try(t *testing.T, data []byte) {
	fs, err := text.Parse(data)
	if err != nil {
		return
	}
	r := text.NewRasterizer(text.Family{Regular: fs[0]}, 16, 1)
	if m := r.Metrics(); m.Width < 1 || m.Height < 1 || m.Width > 100 || m.Height > 250 {
		t.Fatalf("metrics %+v", m)
	}
	r.Draw("😀", text.Emoji, 2)
	r.Draw("0", 0, 1)
	const joined = "-><=!=|>"
	if all := r.DrawLigatures(joined, text.Italic); all != nil && len(all) != len(joined) {
		t.Fatalf("%d cells for ligatures of %d", len(all), len(joined))
	}
	for i, c := range testGlyphs() {
		if i%10 == len(data)%10 && fs[0].Has(c) {
			r.Draw(string(c), text.Emoji, 2)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range damaged {
		data, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(try)
}
