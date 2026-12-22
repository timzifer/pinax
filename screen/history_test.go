package screen

import (
	"fmt"
	"strings"
	"testing"
)

// lines returns the scrollback and the screen, with wrapped rows joined.
func lines(s *Screen) []string {
	var out []string
	var b strings.Builder
	add := func(cells []Cell, wrapped bool) {
		for _, c := range cells {
			switch {
			case c.Wide() == WideTail || c.Wide() == WideSpacer:
			case c.Empty():
				b.WriteByte(' ')
			default:
				b.Write(s.AppendText(nil, c))
			}
		}
		if !wrapped {
			out = append(out, strings.TrimRight(b.String(), " "))
			b.Reset()
		}
	}
	for y := range s.History() {
		add(s.HistoryRow(y))
	}
	for y := range s.rows {
		add(s.Row(y), s.Wrapped(y))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func TestReflowKeepsLines(t *testing.T) {
	var want []string
	s := New(Options{Cols: 40, Rows: 10})
	for i := range 200 {
		l := fmt.Sprintf("%d ", i) + strings.Repeat("ab世c😀 ", i%17) + "."
		want = append(want, l)
		s.Write([]byte(l + "\r\n"))
	}
	for _, size := range [][2]int{{13, 4}, {80, 30}, {2, 7}, {41, 1}, {200, 60}, {40, 10}} {
		s.Resize(size[0], size[1])
		check(t, s)
		got := lines(s)
		if len(got) != len(want) {
			t.Fatalf("%v: %d lines, want %d", size, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%v: line %d is %q, want %q", size, i, got[i], want[i])
			}
		}
	}
}

func TestScrollbackBudget(t *testing.T) {
	const budget = 64 << 10
	s := New(Options{Cols: 80, Rows: 5, Budgets: Budgets{Scrollback: budget}})
	for i := range 20000 {
		fmt.Fprintf(writer{s}, "%d\r\n", i)
	}
	used := 0
	for _, c := range s.hist.chunks {
		used += cap(c.cells)*cellBytes + cap(c.ends)*4
	}
	if used > budget {
		t.Errorf("%d bytes in use", used)
	}
	n := s.History()
	if n < 500 {
		t.Errorf("only %d rows", n)
	}
	// The rows are numbered on, whatever was dropped.
	cells, _ := s.HistoryRow(n - 1)
	text := ""
	for _, c := range cells {
		text += string(s.AppendText(nil, c))
	}
	first, _ := s.Rows()
	if want := fmt.Sprint(first + n - 1); text != want {
		t.Errorf("last row is %q, want %q", text, want)
	}

	s = New(Options{Cols: 80, Rows: 5, Budgets: Budgets{Scrollback: -1}})
	s.Write([]byte(strings.Repeat("x\r\n", 50)))
	s.Resize(20, 3)
	if s.History() != 0 {
		t.Error("scrollback although it is off")
	}
}

func TestScrollback(t *testing.T) {
	for _, c := range []struct {
		name, in string
		rows     int
	}{
		{"line feeds", "a\r\nb\r\nc\r\nd\r\ne", 2},
		{"region from the top", "\x1b[1;2ra\r\nb\r\nc", 1},
		{"region below the top", "\x1b[2;3r\x1b[2Ha\r\nb\r\nc", 0},
		{"alternate screen", "\x1b[?1049ha\r\nb\r\nc\r\nd\x1b[?1049l", 0},
		{"ED 3", "a\r\nb\r\nc\r\nd\x1b[3J", 0},
		{"ED 2", "a\r\nb\x1b[2J", 0},
		{"ED 22", "a\r\nb\x1b[22J", 2},
		{"RIS", "a\r\nb\r\nc\r\nd\x1bc", 0},
	} {
		if n := write(10, 3, c.in).History(); n != c.rows {
			t.Errorf("%s: %d rows, want %d", c.name, n, c.rows)
		}
	}
}

// A program on the alternate screen must not cost the text on the primary one.
func TestResizeBehindAlternate(t *testing.T) {
	s := write(10, 4, "one two three\r\n$ \x1b[?1049hvim")
	s.Resize(5, 3)
	s.Resize(20, 4)
	s.Write([]byte("\x1b[?1049lx"))
	if got := strings.Join(lines(s), "|"); got != "one two three|$ x" {
		t.Errorf("%q", got)
	}
}

func BenchmarkReflow(b *testing.B) {
	s := New(Options{Cols: 120, Rows: 40})
	for i := range 20000 {
		fmt.Fprintf(writer{s}, "%d %s\r\n", i, strings.Repeat("text ", i%40))
	}
	b.ReportMetric(float64(s.History()), "rows")
	for i := 0; b.Loop(); i++ {
		s.Resize(80+i%2*40, 40)
	}
}
