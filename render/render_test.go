package render

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
)

var update = flag.Bool("update", false, "write the golden pictures")

func options(t testing.TB) Options {
	data, err := os.ReadFile("../text/testdata/NotoColorEmoji-subset.ttf")
	if err != nil {
		t.Fatal(err)
	}
	emoji, err := text.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	f := fonts.Default()
	f.Fallback = emoji
	return Options{Fonts: f, Padding: 4}
}

func draw(r *Renderer, s *screen.Screen, v View) *image.RGBA {
	img := image.NewRGBA(r.Bounds(s.Size()))
	r.Invalidate()
	r.Draw(img, s, v)
	return img
}

// TestGolden compares with pictures that somebody has looked at.
func TestGolden(t *testing.T) {
	sel := func(r0, c0, r1, c1 int) screen.Range {
		return screen.Range{Start: screen.Pos{Row: r0, Col: c0}, End: screen.Pos{Row: r1, Col: c1}}
	}
	for _, c := range []struct {
		name       string
		cols, rows int
		size       float64
		in         string
		view       View
	}{
		{"styles", 44, 5, 20, "\x1b[1mbold\x1b[0m \x1b[3mitalic\x1b[0m \x1b[1;3mboth\x1b[0m \x1b[2mfaint\x1b[0m \x1b[7m inverse \x1b[0m \x1b[8mhidden\x1b[0m\r\n" +
			"\x1b[4msingle\x1b[0m \x1b[21mdouble\x1b[0m \x1b[4:3;58:2::255:80:80mcurly\x1b[0m \x1b[4:4mdotted\x1b[0m \x1b[4:5mdashed\x1b[0m\r\n" +
			"\x1b[9mstrike\x1b[0m \x1b[53mover\x1b[0m \x1b[31mred\x1b[92mgreen\x1b[38;5;214morange\x1b[48;2;0;60;90mblue\x1b[0m\r\n" +
			"e\u0301 \u00c4\u00df \u0416 \u03bb \u4e16 \x1b[?2027h😀👩\u200d👩\u200d👧🇩🇪\u2764\ufe0f👍\U0001F3FD", View{}},
		{"boxes", 64, 4, 20, "┌─┬─┐ ╔═╦═╗ ┏━┳━┓ ╭───╮ ╒═╤═╕ ╓─╥─╖ ┍━┑ ▁▂▃▄▅▆▇█ ░▒▓\r\n│a│b│ ║a║b║ ┃a┃b┃ │╱╲╳│ │ │ │ ║ ║ ║ │ │ ▏▎▍▌▋▊▉█ ▖▗▘▙▚▛▜▝▞▟\r\n" +
			"├─┼─┤ ╠═╬═╣ ┣━╋━┫ │   │ ╞═╪═╡ ╟─╫─╢ ┝━┥ ┄┄┅┅┈┈╌╌ ⣀⣤⣶⣿⡇⢸⠉\r\n└─┴─┘ ╚═╩═╝ ┗━┻━┛ ╰───╯ ╘═╧═╛ ╙─╨─╜ ┕━┙ ┆┇┊┋╎╏╼╿ \ue0b0\ue0b1\ue0b2\ue0b3\ue0b4\ue0b6\U0001fb00\U0001fb1e\U0001fb3b", View{}},
		{"selection", 24, 3, 20, "some text to select\r\nand to find\x1b[5 q", View{Selection: sel(0, 5, 1, 3), Marks: []screen.Range{sel(1, 7, 1, 11)}}},
		{"unfocused", 8, 2, 20, "\x1b[?5hab👍\b", View{Unfocused: true}},
		{"reverse", 8, 2, 20, "\x1b[?5hab", View{}},
		{"scrolled", 8, 2, 20, "one\r\ntwo\r\nthree\r\nfour", View{Back: 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			opt := options(t)
			opt.Size = c.size
			s := screen.New(screen.Options{Cols: c.cols, Rows: c.rows})
			s.Write([]byte(c.in))
			compare(t, c.name, draw(New(opt), s, c.view))
		})
	}
	t.Run("ligatures", func(t *testing.T) {
		opt := options(t)
		opt.Size, opt.Ligatures = 20, true
		s := screen.New(screen.Options{Cols: 40, Rows: 4})
		s.Write([]byte("a -> b => c != d <= e === f |> g :: h\r\n\x1b[1m-> => != <=\x1b[22;3m -> => != <=\x1b[0m <!-- --> //\r\n" +
			"-\x1b[31m>\x1b[0m two colours, \x1b[42m->\x1b[0m one (->) [!=]\r\nwww ... ======== ->\b"))
		compare(t, "ligatures", draw(New(opt), s, View{}))
	})
	files, _ := filepath.Glob("../conformance/corpus/testdata/*.vt")
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".vt")
		if strings.HasPrefix(name, "vttest") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			s := screen.New(screen.Options{Cols: 80, Rows: 24})
			s.Write(in[:len(in)*3/4])
			compare(t, name, draw(New(options(t)), s, View{}))
		})
	}
}

// compare allows for tiny differences, as processors round floats differently.
func compare(t *testing.T, name string, got *image.RGBA) {
	t.Helper()
	file := "testdata/" + name + ".png"
	if *update {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, got); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if want.Bounds() != got.Bounds() {
		t.Fatalf("size %v, want %v", got.Bounds(), want.Bounds())
	}
	bad, worst := 0, 0
	for y := range got.Rect.Dy() {
		for x := range got.Rect.Dx() {
			r, g, b, _ := want.At(x, y).RGBA()
			p := got.Pix[got.PixOffset(x, y):]
			d := 0
			for i, w := range []uint32{r, g, b} {
				e := int(w>>8) - int(p[i])
				d = max(d, e, -e)
			}
			if d > 2 {
				bad++
			}
			worst = max(worst, d)
		}
	}
	if bad > 0 {
		out := filepath.Join(os.TempDir(), "pinax-"+name+".png")
		if f, err := os.Create(out); err == nil {
			png.Encode(f, got)
			f.Close()
		}
		t.Errorf("%d pixels differ by up to %d, see %s", bad, worst, out)
	}
}

// TestIncremental checks that drawing only what changed, with any number of
// workers and in a view of any kind, gives the same bytes as drawing it all.
func TestIncremental(t *testing.T) {
	t.Run("cells", func(t *testing.T) { testIncremental(t, false) })
	t.Run("ligatures", func(t *testing.T) { testIncremental(t, true) })
}

func testIncremental(t *testing.T, ligatures bool) {
	opt := options(t)
	opt.Workers, opt.Ligatures = 4, ligatures
	one := opt
	one.Workers = 1
	inc, full := New(opt), New(one)
	r := rand.New(rand.NewPCG(1, 2))
	parts := []string{"hello ", "\x1b[31;4:3m", "\x1b[0m", "\r\n", "\x1b[5;3H", "世界", "😀", "\x1b[7m", "\x1b[3m W", "│━╬", "->", "=", "!=", "\x1b[K", "\x1b[2J",
		"\x1b[4 q", "\x1b[6 q", "\x1b[2 q", "\x1b[?5h", "\x1b[?5l", "\x1b]11;#223344\a", "\x1b]111\a", "\x1b[S", "\x1b[L", "\x1b[?25l", "\x1b[?25h", "\x1b[5mb"}
	s := screen.New(screen.Options{Cols: 30, Rows: 12})
	img := image.NewRGBA(inc.Bounds(30, 12))
	for i := range 400 {
		before := bytes.Clone(img.Pix)
		for range 1 + r.IntN(4) {
			s.Write([]byte(parts[r.IntN(len(parts))]))
		}
		v := View{Back: r.IntN(3), Unfocused: r.IntN(4) == 0, Off: r.IntN(2) == 0}
		if r.IntN(3) == 0 {
			first, _ := s.Rows()
			v.Selection = s.Select(screen.Pos{Row: first + r.IntN(12), Col: r.IntN(30)}, screen.Pos{Row: first + r.IntN(12), Col: r.IntN(30)}, screen.Unit(r.IntN(4)))
		}
		changed := inc.Draw(img, s, v)
		if want := draw(full, s, v); !bytes.Equal(img.Pix, want.Pix) {
			t.Fatalf("step %d: the incremental frame differs", i)
		}
		for j := range img.Pix {
			if at := image.Pt(j%img.Stride/4, j/img.Stride); img.Pix[j] != before[j] && !at.In(changed) {
				t.Fatalf("step %d: %v changed outside of %v", i, at, changed)
			}
		}
	}
	if c := inc.Draw(img, s, View{}); !inc.Draw(img, s, View{}).Empty() {
		t.Errorf("a frame without changes draws something, after %v", c)
	}
}

// Every character must stay inside the image, at any size.
func TestSizes(t *testing.T) {
	opt := options(t)
	for _, size := range []float64{1, 2, 3.5, 7, 13, 31, 90} {
		opt.Size, opt.Spacing = size, 0.8+size/50
		r := New(opt)
		s := screen.New(screen.Options{Cols: 32, Rows: 14})
		for c := rune(0x2500); c < 0x25A0; c++ {
			s.Write([]byte(string(c)))
		}
		s.Write([]byte("\x1b[4:3mcurly\x1b[21mdouble\x1b[4:4mdots\x1b[0m\ue0b0\ue0b5\ue0b7⣿😀Wj\U0001fb10世"))
		draw(r, s, View{Unfocused: true})
	}
}

func BenchmarkDraw(b *testing.B) {
	for _, workers := range []int{1, 0} {
		opt := options(b)
		opt.Workers, opt.Padding = workers, 0
		r := New(opt)
		w, h := r.Cell()
		s := screen.New(screen.Options{Cols: 1920 / w, Rows: 1080 / h})
		for i := range 200 {
			s.Write(fmt.Appendf(nil, "\x1b[3%dmfunc\x1b[0m draw%d(\x1b[1mdst\x1b[0m *image.RGBA) { return 世界 │ \x1b[48;5;%dmsome more text to fill the line\x1b[0m until its very end, or almost // %d\r\n", i%8, i, i, i))
		}
		img := image.NewRGBA(r.Bounds(s.Size()))
		joined := opt
		joined.Ligatures = true
		withLigatures := New(joined)
		name := map[int]string{1: "/one", 0: "/all"}[workers]
		b.Run("full"+name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r.Invalidate()
				r.Draw(img, s, View{})
			}
		})
		b.Run("ligatures"+name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				withLigatures.Invalidate()
				withLigatures.Draw(img, s, View{})
			}
		})
		b.Run("scroll"+name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				r.Draw(img, s, View{Back: i & 1})
			}
		})
		b.Run("line"+name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				s.Write([]byte{'\r', 'a' + byte(i&1)})
				r.Draw(img, s, View{})
			}
		})
		b.Run("none"+name, func(b *testing.B) {
			for b.Loop() {
				r.Draw(img, s, View{})
			}
		})
	}
}
