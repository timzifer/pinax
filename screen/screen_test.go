package screen

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/uni"
)

func write(cols, rows int, in string) *Screen {
	s := New(Options{Cols: cols, Rows: rows})
	s.Write([]byte(in))
	return s
}

func TestText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"wrap", "abcdefgh", "abcde\nfgh\n\n"},
		{"scroll", "1\r\n2\r\n3\r\n4", "2\n3\n4\n"},
		{"wide wrap", "abcd世x", "abcd\n世x\n\n"},
		{"overwrite half", "世\b\bx", "x\n\n\n"},
		{"combining", "e\u0301x", "e\u0301x\n\n\n"},
		{"region", "1\r\n2\r\n3\x1b[2;3r\x1b[3H\n", "1\n3\n\n"},
		{"insert", "abc\r\x1b[2@", "  abc\n\n\n"},
		{"drawing", "\x1b(0qx\x1b(B", "─│\n\n\n"},
		{"protected", "\x1b[1\"qa\x1b[0\"qb\x1b[?2K", "a\n\n\n"},
		{"alternate", "a\x1b[?1049hb\x1b[?1049l", "a\n\n\n"},
		{"repeat", "a\x1b[2b", "aaa\n\n\n"},
	} {
		if got := write(5, 3, tc.in).Text(); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestReplies(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[5n":                           "\x1b[0n",
		"ab\x1b[6n":                         "\x1b[1;3R",
		"\x1b[?2026$p":                      "\x1b[?2026;2$y",
		"\x1b[?9999$p":                      "\x1b[?9999;0$y",
		"\x1b[4$p":                          "\x1b[4;2$y",
		"\x1b[>5u\x1b[?u":                   "\x1b[?5u",
		"\x1b[1;4:3;38;5;99m\x1bP$qm\x1b\\": "\x1bP1$r0;1;4:3;38:5:99m\x1b\\",
		"\x1bP$qevil\x1b\\":                 "\x1bP0$r\x1b\\",
		"\x1b]2;evil\a\x1b[21t":             "",
		"\x1b]52;c;?\a":                     "",
		"\x1b[18t":                          "\x1b[8;3;5t",
		"\x1b]4;1;#102030\a\x1b]4;1;?\a":    "\x1b]4;1;rgb:1010/2020/3030\a",
	} {
		var got []byte
		s := New(Options{Cols: 5, Rows: 3, Effect: func(e *Effect) {
			if e.Kind == Reply {
				got = append(got, e.Data...)
			}
		}})
		s.Write([]byte(in))
		if string(got) != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestClipboardPolicy(t *testing.T) {
	for d, want := range map[policy.Decision]string{policy.Drop: "", policy.Allow: "hi false", policy.Ask: "hi true"} {
		got := ""
		s := New(Options{Cols: 5, Rows: 3, Policy: &policy.Table{policy.ClipboardWrite: d}, Effect: func(e *Effect) {
			got = fmt.Sprintf("%s %v", e.Data, e.Ask)
		}})
		s.Write([]byte("\x1b]52;c;aGk=\a"))
		if got != want {
			t.Errorf("decision %d: got %q, want %q", d, got, want)
		}
	}
}

// TestBudgets feeds more distinct styles, clusters and links than fit.
func TestBudgets(t *testing.T) {
	b := Budgets{Styles: 64, Clusters: 32, Links: 16}
	s := New(Options{Cols: 40, Rows: 10, Budgets: b})
	for i := range 20000 {
		fmt.Fprintf(writer{s}, "\x1b[38;2;%d;%d;1m\x1b]8;;http://%d\a%c%c", i>>8&255, i&255, i, 'a'+i%26, 0x300+i%64)
		if i%7 == 0 {
			s.Write([]byte("\r\n"))
		}
	}
	if n := len(s.styles.vals); n > b.Styles {
		t.Errorf("%d styles", n)
	}
	if n := len(s.clusters.vals); n > b.Clusters {
		t.Errorf("%d clusters", n)
	}
	if n := len(s.links.vals); n > b.Links {
		t.Errorf("%d links", n)
	}
	check(t, s)

	// Once the pressure is gone, styles work again.
	s.Write([]byte("\x1b[0m\x1b[2J\x1b[H\x1b]8;;\a"))
	for i := range 3000 {
		fmt.Fprintf(writer{s}, "\x1b[H\x1b[38;2;9;9;%dmx", i&255)
	}
	if st := s.Style(s.Row(0)[0]); st.Fg == 0 {
		t.Error("styles did not recover")
	}
}

type writer struct{ s *Screen }

func (w writer) Write(b []byte) (int, error) { w.s.Write(b); return len(b), nil }

// check tests what must hold for every state.
func check(t *testing.T, s *Screen) {
	t.Helper()
	g := s.g
	if g.x < 0 || g.x >= s.cols || g.y < 0 || g.y >= s.rows {
		t.Fatalf("cursor at %d,%d", g.y, g.x)
	}
	for _, g := range []*grid{&s.primary, &s.alternate} {
		if len(g.rows) != s.rows {
			t.Fatalf("%d rows", len(g.rows))
		}
		for y := range g.rows {
			cells := g.rows[y].cells
			if len(cells) != s.cols {
				t.Fatalf("row %d has %d cells", y, len(cells))
			}
			for x, c := range cells {
				if int(c.style()) >= len(s.styles.vals) || c.text&clusterBit != 0 && int(c.text&^clusterBit) >= len(s.clusters.vals) {
					t.Fatalf("cell %d,%d refers to nothing", y, x)
				}
				head := x+1 < s.cols && cells[x+1].Wide() == WideTail
				if (c.Wide() == WideHead) != head {
					t.Fatalf("half a wide character at %d,%d", y, x)
				}
				if c.Wide() == WideSpacer && x != s.cols-1 {
					t.Fatalf("spacer at %d,%d", y, x)
				}
			}
		}
	}
}

// checkHistory tests the scrollback. It is slower than check.
func checkHistory(t *testing.T, s *Screen) {
	t.Helper()
	n := 0
	for _, c := range s.hist.chunks {
		if c.first != s.hist.base+n || len(c.ends) == 0 || cap(c.cells) != s.hist.size {
			t.Fatal("bad chunk")
		}
		n += len(c.ends)
		for _, c := range c.cells {
			if int(c.style()) >= len(s.styles.vals) || c.text&clusterBit != 0 && int(c.text&^clusterBit) >= len(s.clusters.vals) {
				t.Fatal("the scrollback refers to nothing")
			}
		}
	}
	if len(s.hist.chunks) > s.hist.max || n != s.hist.len() {
		t.Fatalf("%d chunks of %d, %d rows of %d", len(s.hist.chunks), s.hist.max, n, s.hist.len())
	}
	for y := range s.History() {
		cells, _ := s.HistoryRow(y)
		for x, c := range cells {
			if (c.Wide() == WideHead) != (x+1 < len(cells) && cells[x+1].Wide() == WideTail) {
				t.Fatalf("half a wide character in the scrollback at %d,%d", y, x)
			}
		}
	}
}

// selectAll calls everything that takes positions.
func selectAll(t *testing.T, s *Screen, x, y int) {
	first, end := s.Rows()
	for u := range Block + 1 {
		r := s.Select(Pos{first + y%7, x % 9}, Pos{first + x%11, y % 13}, u)
		if r.Start.Row < first || r.End.Row >= end || r.Start.Col < 0 || r.End.Col > s.cols || r.End.Before(r.Start) {
			t.Fatalf("range %v of rows %d to %d", r, first, end)
		}
		s.Copy(r)
	}
	last := Pos{-1, 0}
	for _, m := range s.Marks() {
		if m.Pos.Before(last) || m.Pos.Row >= s.hist.end()+s.rows {
			t.Fatalf("marks %v", s.Marks())
		}
		last = m.Pos
	}
	var v Viewer
	out := v.Show(s, x+1, y+1, x%3)
	check(t, out)
	for i := range v.from[1:] {
		if v.from[i+1].Before(v.from[i]) {
			t.Fatalf("places in the view: %v", v.from)
		}
	}
	n := 0
	for r := range s.Find("e", FindOptions{}) {
		if r.Empty() || !strings.ContainsAny(s.Copy(r), "eE") {
			t.Fatalf("found %q at %v", s.Copy(r), r)
		}
		n++
	}
	for range s.Find("E", FindOptions{Backward: true}) {
		n--
	}
	if n != 0 {
		t.Fatal("other matches backward")
	}
}

func FuzzScreen(f *testing.F) {
	for _, in := range []string{
		"hello\r\n世界\x1b[2;4r\x1b[3S\x1b[31mx\x1b[J", "\x1b[?69h\x1b[2;5s世世世\x1b[2L\x1b[P\x1b[@",
		"\x1b[?1049he\u0301\x1b[?1049l\x1b7\x1b8\x1bc", "\x1b[?45h\x1b[?1045h\x1b[99D\x1b[99b\x1b#8",
		"\x1b]133;A\a$ \x1b]133;B\als 世\r\n\x1b]133;C\aout\r\n\x1b]133;D;1\a\x1b]133;A\a$ ",
		"\x1b]8;id=a;http://x\x1b\\y\x1b]4;1;rgb:1/2/3\a\x1b[4hzz",
		"\x1b[?2027h👩\u200d👧\u2764\ufe0f\u2764\ufe0e🇩🇪🇩\x1b[6Gx\u2764\ufe0f\u0915\u094d\u0937\u1100\u1161\u11a8",
	} {
		f.Add([]byte(in), uint8(8), uint8(4))
	}
	f.Fuzz(func(t *testing.T, in []byte, cols, rows uint8) {
		var a, b *Screen
		opt := Options{Cols: int(cols%20) + 1, Rows: int(rows%10) + 1, Budgets: Budgets{Styles: 8, Clusters: 8, Links: 4, String: 64, Scrollback: 2048}}
		a, b = New(opt), New(opt)
		half := len(in) / 2
		a.Write(in)
		check(t, a)
		b.Write(in[:half])
		b.Write(in[half:])
		if !bytes.Equal(a.AppendSnapshot(nil), b.AppendSnapshot(nil)) {
			t.Fatal("chunking changed the result")
		}
		b = restore(t, a, opt)
		a.Resize(int(rows%30)+1, int(cols%12)+1)
		check(t, a)
		checkHistory(t, a)
		a.Write(in)
		check(t, a)
		checkHistory(t, a)
		b.Resize(int(rows%30)+1, int(cols%12)+1)
		b.Write(in[:half])
		b = restore(t, b, opt) // perhaps within a sequence
		b.Write(in[half:])
		if !bytes.Equal(a.AppendSnapshot(nil), b.AppendSnapshot(nil)) || a.Digest() != b.Digest() {
			t.Fatal("a restored screen goes on in another way")
		}
		selectAll(t, a, int(cols), int(rows))
		a.Resize(int(cols%20)+1, int(rows%10)+1)
		check(t, a)
		checkHistory(t, a)
	})
}

// BenchmarkWrite starts with an almost empty scrollback, so its B/op includes the
// growth of the scrollback. See BenchmarkSteady for warm caches.
func BenchmarkWrite(b *testing.B) {
	for _, bc := range []struct{ name, unit string }{
		{"plain", strings.Repeat("The quick brown fox jumps over the lazy dog. ", 2) + "\r\n"},
		{"sgr", "\x1b[38;2;10;20;30mab\x1b[1;4mcd\x1b[0m "},
		{"cursor", "\x1b[12;40Hx\x1b[K\x1b[3A"},
		{"wide", "世界こんにちは "},
		{"clusters", "\x1b[?2027h👩\u200d👧 世界こんにちは \u2764\ufe0f "},
	} {
		b.Run(bc.name, func(b *testing.B) {
			in := bytes.Repeat([]byte(bc.unit), 64<<10/len(bc.unit))
			s := New(Options{Cols: 120, Rows: 40})
			s.Write(in)
			b.SetBytes(int64(len(in)))
			b.ReportAllocs()
			for b.Loop() {
				s.Write(in)
			}
		})
	}
}

func TestClusters(t *testing.T) {
	for _, c := range []struct {
		in    string
		on, x int // column of the cursor after it with and without mode 2027
	}{
		{"👩\u200d👩\u200d👧", 2, 6}, {"🇩🇪", 2, 4}, {"🇩🇪🇫", 4, 6}, {"👍\U0001F3FD", 2, 4}, {"a\U0001F3FD", 3, 3},
		{"\u2764\ufe0f", 2, 1}, {"⌚\ufe0e", 1, 2}, {"a\ufe0f", 1, 1}, {"\u0915\u094d\u0937", 2, 2}, {"e\u0301x", 2, 2},
	} {
		if x := write(20, 2, "\x1b[?2027h"+c.in).Cursor().X; x != c.on {
			t.Errorf("%q: column %d, want %d", c.in, x, c.on)
		}
		if x := write(20, 2, c.in).Cursor().X; x != c.x {
			t.Errorf("%q without the mode: column %d, want %d", c.in, x, c.x)
		}
	}
	// A cluster that gets too wide for its place moves to the next row whole.
	s := write(4, 2, "\x1b[?2027habc\u2764\ufe0f")
	if got := string(s.AppendText(nil, s.Row(1)[0])); got != "\u2764\ufe0f" || s.Row(0)[3].Wide() != WideSpacer || !s.Wrapped(0) {
		t.Errorf("%q in row 1, %v at the end of row 0", got, s.Row(0)[3].Wide())
	}
}

// Deleting must not colour the cell before a wrapped wide character that is gone.
func TestLostSpacer(t *testing.T) {
	s := write(4, 3, "abc世\r\x1b[44mx\x1b[A\r\x1b[P")
	if st := s.Style(s.Row(0)[2]); st != (Style{}) || s.Row(0)[2].Wide() != Narrow {
		t.Errorf("%+v", st)
	}
	s = write(4, 3, "abc世\x1b[44m\x1b[A\r\x1b[P")
	if st := s.Style(s.Row(0)[2]); st.Bg != Palette(4) {
		t.Errorf("with the character: %+v", st)
	}
}

// Once the tables are filled, output must not allocate.
func TestNoAllocs(t *testing.T) {
	in := []byte(strings.Repeat("\x1b[31mtext\x1b[0m 世界 e\u0301 \x1b[?2027h👩\u200d👧\u2764\ufe0f\x1b[?2027l\r\n", 100))
	s := New(Options{Cols: 40, Rows: 10, Budgets: Budgets{Scrollback: 64 << 10}})
	for range 20 {
		s.Write(in)
	}
	if n := testing.AllocsPerRun(20, func() { s.Write(in) }); n > 0 {
		t.Errorf("%v allocations", n)
	}
}

// Outside the margins, DCH does nothing at all, and so keeps a pending wrap.
func TestDeleteOutsideMargins(t *testing.T) {
	s := write(12, 3, "\x1b[?69h\x1b[4;7s\x1b[10Gabc\x1b[Px")
	if x, y := s.Cursor().X, s.Cursor().Y; x != 4 || y != 1 {
		t.Errorf("cursor at %d,%d", x, y)
	}
}

// Simple characters are printed without a look at what is before them.
func TestSimpleWidth(t *testing.T) {
	n := 0
	for c := rune(0); c <= utf8.MaxRune; c++ {
		w := simpleWidth(c)
		if w == 0 {
			continue
		}
		n++
		if w != uni.Width(c) {
			t.Errorf("%U has the width %d, not %d", c, uni.Width(c), w)
		}
		// Clusters that wait for something to come after them.
		for _, before := range []string{"a", "世", string(c), "👩\u200d", "🇩", "\u0915\u094d", "\u1100", "\u1161", "각"} {
			var b uni.Boundary
			rs := []rune(before)
			for i := range rs[1:] {
				b.Joins(rs[i], rs[i+1])
			}
			if b.Joins(rs[len(rs)-1], c) {
				t.Errorf("%U joins %q", c, before)
			}
		}
	}
	if n < 20000 {
		t.Error("only", n)
	}
}

// Runs of characters give the same as single ones, which do not take the short
// ways of the parser and of runes.
func TestRunsAsSingle(t *testing.T) {
	parts := []string{
		"世", "界", "─", "│", "é", "ж", "a", "bc", " ", "\u0301", "\u0600", "👩\u200d👧", "\ufe0f", "\u3099", "각", "\u0085", "\xe4\xb8", "\xff",
		"\r\n", "\x1b[3G", "\x1b[2;3H", "\x1b[1;31m", "\x1b[m", "\x1b[48:5:3m", "\x1b[4h", "\x1b[4l", "\x1b[?7l", "\x1b[?7h", "\x1b[?2027h", "\x1b[?2027l",
		"\x1b[?69h", "\x1b[2;6s", "\x1b[s", "\x1b[2;3r", "\x1b[r", "\x1b[S", "\x1b[T", "\x1b[2S", "\x1bM", "\x1b[L", "\x1b[M", "\x1bN", "\x1b(0", "\x1b(B", "\x1b[2b",
		"\x1b[?1049h", "\x1b[?1049l", "\x1b[2 q", "\x1b[1\n;2H", "\x1b[>4;2m", "\x1b[K", "\x1b[2J",
	}
	same := func(opt Options, in []byte) {
		t.Helper()
		a, b := New(opt), New(opt)
		a.Write(in)
		for i := range in {
			b.Write(in[i : i+1])
		}
		if !bytes.Equal(a.AppendSnapshot(nil), b.AppendSnapshot(nil)) {
			t.Fatalf("%dx%d: %q", opt.Cols, opt.Rows, in)
		}
	}
	// The cluster takes in all that follows, but has no room for it.
	same(Options{Cols: 9, Rows: 2, Budgets: Budgets{Clusters: 1}}, []byte("\x1b[?2027h\u0600世世世"))
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var in []byte
		for range 1 + r.IntN(40) {
			in = append(in, strings.Repeat(parts[r.IntN(len(parts))], 1+r.IntN(4))...)
		}
		same(Options{Cols: 1 + r.IntN(12), Rows: 1 + r.IntN(5), Budgets: Budgets{Styles: 8, Clusters: 8, Scrollback: 2048}}, in)
	}
}

// What Damage leaves out must be as it was.
func TestDamageOfScrolling(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	parts := []string{"abc", "\r\n", "\n", "世界", "\x1b[2;4r", "\x1b[r", "\x1b[S", "\x1b[3S", "\x1b[2T", "\x1bM", "\x1b[L", "\x1b[2M", "\x1b[H", "\x1b[5H", "\x1b[44m", "\x1b[K"}
	s := New(Options{Cols: 7, Rows: 5})
	for range 20000 {
		var old [5][]Cell
		for y := range old {
			old[y] = append(old[y], s.Row(y)...)
		}
		s.ClearDamage()
		for range 1 + r.IntN(3) {
			s.Write([]byte(parts[r.IntN(len(parts))]))
		}
		for y := range old {
			lo, hi := s.Damage(y)
			for x, c := range s.Row(y) {
				if c != old[y][x] && (x < lo || x >= hi) {
					t.Fatalf("%d,%d changed outside of %d to %d", y, x, lo, hi)
				}
			}
		}
	}
}
