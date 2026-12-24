package screen

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func all(s *Screen) Range {
	first, end := s.Rows()
	return Range{Start: Pos{first, 0}, End: Pos{end - 1, s.cols}}
}

// randomText is text with colours, wide characters, long and empty lines.
func randomText(r *rand.Rand, lines int) string {
	var b strings.Builder
	for range lines {
		for range r.IntN(12) {
			b.WriteString([]string{"word ", "世界", "\x1b[31mred\x1b[m ", "e\u0301", "a-very-long-word", "  "}[r.IntN(6)])
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

// TestMarksReflow checks that marks stay with their text.
func TestMarksReflow(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		s := New(Options{Cols: 5 + r.IntN(30), Rows: 3 + r.IntN(8)})
		n := 0
		for range 6 {
			for _, k := range "ABCD" {
				// A letter that is nowhere else tells where the mark belongs.
				s.Write([]byte(fmt.Sprintf("\x1b]133;%c\a%c", k, 'P'+n%10) + strings.TrimSuffix(randomText(r, 1+r.IntN(3)), "\r\n")))
				if r.IntN(2) == 0 {
					s.Write([]byte("\r\n"))
				}
				n++
			}
		}
		for range 5 {
			if len(s.Marks()) != n {
				t.Fatalf("seed %d: %d marks of %d", seed, len(s.Marks()), n)
			}
			for i, m := range s.Marks() {
				to := m.Pos
				if to.Col == s.cols { // it was made while a wrap was pending
					to = Pos{to.Row + 1, 0}
				}
				if got := s.Copy(Range{Start: to, End: Pos{to.Row, to.Col + 1}}); got != string(rune('P'+i%10)) || m.Kind != MarkKind(i%4) {
					t.Fatalf("seed %d: mark %d at %v is at %q", seed, i, m, got)
				}
			}
			s.Resize(3+r.IntN(40), 2+r.IntN(12))
		}
	}
}

func TestMarks(t *testing.T) {
	const a, b, c, d = "\x1b]133;A\a", "\x1b]133;B\a", "\x1b]133;C\a", "\x1b]133;D;3\a"
	for _, tc := range []struct{ in, want string }{
		{a + "$ " + b + "x\r\n" + c + "y\r\n" + d + a + "$ " + b, "A0,0 B0,2 C1,0 D2,0=3 A2,0 B2,2"},
		{a + "$ " + b + "\r" + a + "> " + b, "A0,0 B0,2"},                                  // drawn again
		{a + b + a + b, "A0,0 B0,0"},                                                       // an empty prompt
		{a + "$ " + b + "x\r\n" + d + "\r\x1b[J" + a, "A0,0 B0,2 D1,0=3 A1,0"},             // erased below
		{a + "$ " + b + "x\r\n" + c + "\x1b[H\x1b[2J" + d + a, "D0,0=3 A0,0"},              // clear
		{a + "\x1b]133;A;k=s\a\x1b]133;P;k=r\a\x1b]133;D;x\a\x1b]133;Z\a", "A0,0 D0,0=-1"}, // other prompts
		{"\x1b[?1049h" + a, ""},
		{a + "\x1bc", ""},
		{a + strings.Repeat("x\r\n", 9) + b, "A0,0 B9,0"},
		{a + b + strings.Repeat("x\r\n", 9) + a + "\x1b[3J" + b, "A0,0 B0,0 A9,0 B9,0"}, // some of its output is left
		{a + b + strings.Repeat("x\r\n", 9) + a + b + strings.Repeat("x\r\n", 9) + "\x1b[3J" + a, "A9,0 B9,0 A18,0"},
	} {
		s := New(Options{Cols: 10, Rows: 4})
		s.Write([]byte(tc.in))
		var got []string
		for _, m := range s.Marks() {
			g := fmt.Sprintf("%c%d,%d", 'A'+m.Kind, m.Pos.Row, m.Pos.Col)
			if m.Kind == CommandEnd {
				g += fmt.Sprintf("=%d", m.Exit)
			}
			got = append(got, g)
		}
		if g := strings.Join(got, " "); g != tc.want {
			t.Errorf("%q: %s, want %s", tc.in, g, tc.want)
		}
	}
	s := New(Options{Cols: 10, Rows: 4})
	s.Write([]byte(strings.Repeat(a+"\r\n", 5*maxMarks)))
	if n := len(s.Marks()); n > maxMarks || n < maxMarks/2 {
		t.Errorf("%d marks", n)
	}
}

// TestViewer checks that a view of any width has the same text, that places can
// be translated, and that a real resize gives the same.
func TestViewer(t *testing.T) {
	var v Viewer
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 2))
		s := New(Options{Cols: 10 + r.IntN(60), Rows: 3 + r.IntN(8)})
		s.Write([]byte(randomText(r, r.IntN(20)) + "end"))
		cols := 1 + r.IntN(70)
		out := v.Show(s, cols, 2000, 0)
		check(t, out)
		if cols > 1 {
			if got, want := strings.TrimRight(out.Copy(all(out)), "\n"), strings.TrimRight(s.Copy(all(s)), "\n"); got != want {
				t.Fatalf("seed %d: %q, want %q", seed, got, want)
			}
		}
		if c := out.Cursor(); cols > 3 && string(out.AppendText(nil, out.Row(c.Y)[max(c.X-1, 0)])) != "d" && c.X > 0 {
			t.Fatalf("seed %d: cursor at %v", seed, c)
		}
		for m := range s.Find("word", FindOptions{}) {
			if got := out.Copy(Range{Start: v.Place(m.Start), End: v.Place(m.End)}); got != "word" && cols > 1 {
				t.Fatalf("seed %d: %v is %q in the view", seed, m, got)
			}
		}
		for m := range out.Find("long", FindOptions{}) {
			if got := s.Copy(Range{Start: v.Source(m.Start), End: v.Source(m.End)}); got != "long" {
				t.Fatalf("seed %d: %v is %q in the original", seed, m, got)
			}
		}
		// Scrolling back moves the same rows down.
		rows := 1 + r.IntN(6)
		end := v.Show(s, cols, rows+1, 0).Text()
		back := v.Show(s, cols, rows, 1).Text()
		if v.Back() == 1 && strings.TrimRight(strings.Join(strings.Split(end, "\n")[:rows], "\n"), "\n") != strings.TrimRight(back, "\n") {
			t.Fatalf("seed %d: scrolled back\n%s\nof\n%s", seed, back, end)
		}
	}
}

func TestViewerNarrow(t *testing.T) {
	s := New(Options{Cols: 200, Rows: 50})
	s.Write([]byte("\x1b[44m\x1b[K status\x1b[m\r\n" + strings.Repeat("x", 120) + "\r\n\x1b[?25h$ "))
	var v Viewer
	out := v.Show(s, 50, 6, 0)
	if got, want := out.Text(), " status\n"+strings.Repeat("x", 50)+"\n"+strings.Repeat("x", 50)+"\n"+strings.Repeat("x", 20)+"\n$"; strings.TrimRight(got, "\n ") != want {
		t.Errorf("%q", got)
	}
	if bg := out.Style(out.Row(0)[49]).Bg; bg != Palette(4) {
		t.Error("the bar ends early")
	}
	if c := out.Cursor(); c.X != 2 || c.Y != 4 || !c.Visible {
		t.Errorf("cursor %v", c)
	}
	if n := testing.AllocsPerRun(10, func() { v.Show(s, 50, 6, 0) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
	if v.Show(s, 50, 2, 99); v.Back() != 3 || v.Show(s, 50, 2, 3).Cursor().Visible {
		t.Error("scrolled back", v.Back())
	}
}

func BenchmarkViewer(b *testing.B) {
	s := New(Options{Cols: 200, Rows: 50})
	r := rand.New(rand.NewPCG(1, 1))
	s.Write([]byte(randomText(r, 5000)))
	var v Viewer
	b.ReportAllocs()
	for b.Loop() {
		v.Show(s, 50, 80, 0)
	}
}

// Empty rows that go when the screen gets lower take their marks along.
func TestMarksOfLostRows(t *testing.T) {
	for _, alternate := range []string{"", "\x1b[?1049h"} {
		opt := Options{Cols: 8, Rows: 6}
		s := New(opt)
		s.Write([]byte("\x1b]133;C\ax\r\n\r\n\x1b]133;D\a\x1b[H" + alternate))
		s.Resize(8, 1)
		if m := s.Marks(); len(m) != 1 || m[0].Kind != OutputStart {
			t.Errorf("marks %v", m)
		}
		if _, err := Restore(s.AppendSnapshot(nil), opt); err != nil {
			t.Error(err)
		}
	}
}
