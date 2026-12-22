package screen

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestSelect(t *testing.T) {
	// Ten columns; the second line wraps, with a spacer before 世.
	s := write(10, 6, "ls ~/a/b.c\r\nseen http世x (y)  \r\n\r\nlast")
	for _, c := range []struct {
		name string
		a, b Pos
		u    Unit
		want string
	}{
		{"characters", Pos{0, 1}, Pos{0, 4}, Chars, "s ~"},
		{"in reverse", Pos{0, 4}, Pos{0, 1}, Chars, "s ~"},
		{"nothing", Pos{0, 4}, Pos{0, 4}, Chars, ""},
		{"path", Pos{0, 6}, Pos{0, 6}, Words, "~/a/b.c"},
		{"blank", Pos{0, 2}, Pos{0, 2}, Words, ""},
		{"two words", Pos{0, 1}, Pos{0, 4}, Words, "ls ~/a/b.c"},
		{"word over rows", Pos{1, 5}, Pos{1, 5}, Words, "http世x"},
		{"word from its second row", Pos{2, 1}, Pos{2, 1}, Words, "http世x"},
		{"word break", Pos{2, 4}, Pos{2, 4}, Words, "("},
		{"half a wide character", Pos{2, 1}, Pos{2, 2}, Chars, "世"},
		{"up to half a wide character", Pos{1, 9}, Pos{2, 1}, Chars, "世"},
		{"line", Pos{2, 3}, Pos{2, 3}, Lines, "seen http世x (y)"},
		{"lines", Pos{0, 3}, Pos{1, 1}, Lines, "ls ~/a/b.c\nseen http世x (y)"},
		{"lines up to a line's start", Pos{0, 3}, Pos{1, 0}, Lines, "ls ~/a/b.c"},
		{"everything", Pos{-5, 0}, Pos{99, 0}, Chars, "ls ~/a/b.c\nseen http世x (y)\n\nlast\n"},
		{"block", Pos{4, 2}, Pos{0, 0}, Block, "ls\nse\n世\n\nla"},
		{"block through a wide character", Pos{1, 1}, Pos{2, 3}, Block, "ee\n x"},
	} {
		// Nothing has scrolled, so row 0 is the top.
		if got := s.Copy(s.Select(c.a, c.b, c.u)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFind(t *testing.T) {
	s := write(10, 3, "Alpha beta alpha\r\nalphabet ÄRGER 世界e\u0301\r\nx")
	find := func(q string, opt FindOptions) string {
		var out []string
		for r := range s.Find(q, opt) {
			out = append(out, fmt.Sprintf("%d,%d-%d,%d %s", r.Start.Row, r.Start.Col, r.End.Row, r.End.Col, s.Copy(r)))
		}
		return strings.Join(out, "|")
	}
	for _, c := range []struct {
		q    string
		opt  FindOptions
		want string
	}{
		{"alpha", FindOptions{}, "0,0-0,5 Alpha|1,1-1,6 alpha|2,0-2,5 alpha"},
		{"alpha", FindOptions{MatchCase: true}, "1,1-1,6 alpha|2,0-2,5 alpha"},
		{"alpha", FindOptions{WholeWord: true}, "0,0-0,5 Alpha|1,1-1,6 alpha"},
		{"alpha", FindOptions{Backward: true}, "2,0-2,5 alpha|1,1-1,6 alpha|0,0-0,5 Alpha"},
		{"beta", FindOptions{}, "0,6-0,10 beta"},
		{"beta a", FindOptions{}, "0,6-1,2 beta a"},
		{"ärger", FindOptions{}, "2,9-3,4 ÄRGER"},
		{"世", FindOptions{}, "3,5-3,7 世"},
		{"界E", FindOptions{}, "3,7-3,10 界e\u0301"},
		{"", FindOptions{}, ""},
		{"alpha\nalpha", FindOptions{}, ""},
	} {
		if got := find(c.q, c.opt); got != c.want {
			t.Errorf("%q %+v: %s, want %s", c.q, c.opt, got, c.want)
		}
	}
}

// A position stays with its text while output scrolls the screen.
func TestPosStays(t *testing.T) {
	s := New(Options{Cols: 20, Rows: 4, Budgets: Budgets{Scrollback: 8 << 10}})
	s.Write([]byte("some\r\nmarked text\r\n"))
	r := slices.Collect(s.Find("marked", FindOptions{}))[0]
	for i := range 50 {
		fmt.Fprintf(writer{s}, "line %d\r\n", i)
		s.Resize(20, 3+i%4)
	}
	if got := s.Copy(r); got != "marked" {
		t.Errorf("%q", got)
	}
	s.Write([]byte(strings.Repeat("more\r\n", 5000)))
	if got := s.Copy(r); got != "" {
		t.Errorf("%q, though it has left the scrollback", got)
	}
}

func TestHeld(t *testing.T) {
	s := write(10, 3, "\x1b[?2026ha")
	if !s.Held() {
		t.Error("not held during an update")
	}
	if s.Write([]byte("\x1b[?2026l")); s.Held() {
		t.Error("held after the update")
	}
	s.Write([]byte("\x1b[?2026h"))
	if s.Resize(11, 3); s.Held() {
		t.Error("held after a change of the size")
	}
}

func BenchmarkFind(b *testing.B) {
	s := New(Options{Cols: 120, Rows: 40})
	for i := range 100000 {
		fmt.Fprintf(writer{s}, "%d some text of a usual line\r\n", i)
	}
	first, end := s.Rows()
	b.ReportMetric(float64(end-first), "rows")
	for b.Loop() {
		for range s.Find("no such text", FindOptions{}) {
		}
	}
}
