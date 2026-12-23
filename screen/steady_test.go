package screen

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// steady holds the output for which the README promises no allocations once the
// caches are warm. The test and the benchmark share it, so that every published
// number is also checked.
var steady = []struct {
	name, unit string
	scrolls    bool
}{
	{"plain", strings.Repeat("The quick brown fox jumps over the lazy dog. ", 2) + "\r\n", true},
	{"sgr", "\x1b[38;2;10;20;30mab\x1b[1;4mcd\x1b[0m ", true},
	{"wide", "世界こんにちは ", true},
	{"combining", "e\u0301 ", true},
	{"clusters", "\x1b[?2027h👩\u200d👧 世界こんにちは \u2764\ufe0f ", true},
	{"links", "\x1b]8;;https://example.com/a/long/path/to/a/file.txt\x1b\\file\x1b]8;id=1;http://a.b\x1b\\b\x1b]8;;\x1b\\ ", true},
	{"titles", "\x1b]0;a title of more than 32 bytes, as shells set it\a\x1b[22t\x1b]2;vim\a\x1b[23t", false},
	{"bell", "\a", false},
	{"effects", "\x1b]7;file://h/a/b\a\x1b]9;done\a\x1b]52;c;aGVsbG8=\a", false},
	{"marks", "\x1b]133;A\a$ \x1b]133;B\als\x1b]133;C\a\r\nfile\r\n\x1b]133;D;0\a", true},
	{"cursor", "\x1b[12;40Hx\x1b[K\x1b[3A", false},
	{"edit", "\x1b[2;10r\x1b[5;1Hab\x1bM\x1b[2L\x1b[M\x1b[@\x1b[P\x1b[r", false},
	{"redraw", "\x1b[?1049h\x1b[2J\x1b[H\x1b[7mstatus\x1b[m\x1b[?1049l", false},
}

// warm returns a screen in steady state for in: the tables know its styles and
// clusters, and the scrollback has used up its budget and goes around.
func warm(tb testing.TB, in []byte, scrolls bool) *Screen {
	s := New(Options{Cols: 120, Rows: 40, Budgets: Budgets{Scrollback: 1 << 20}, Effect: func(*Effect) {}})
	for range 2 {
		s.Write(in)
	}
	if !scrolls {
		return s
	}
	for i := 0; len(s.hist.chunks) < s.hist.max; i++ {
		if i == 10000 {
			tb.Fatal("the scrollback does not fill up")
		}
		s.Write(in)
	}
	for first := s.hist.chunks[len(s.hist.chunks)-1]; s.hist.chunks[0] != first; {
		s.Write(in) // until every chunk has been used again
	}
	return s
}

func TestSteady(t *testing.T) {
	for _, c := range steady {
		t.Run(c.name, func(t *testing.T) {
			in := bytes.Repeat([]byte(c.unit), 8<<10/len(c.unit))
			s := warm(t, in, c.scrolls)
			// One run of many writes: AllocsPerRun rounds its mean down, which
			// would hide an allocation now and then.
			if n := testing.AllocsPerRun(1, func() {
				for range 100 {
					s.Write(in)
				}
			}); n != 0 {
				t.Errorf("%v allocations in 100 writes", n)
			}
		})
	}
}

// Saved titles share no memory, though that of old ones is used again.
func TestTitleStack(t *testing.T) {
	var got []string
	s := New(Options{Cols: 10, Rows: 2, Effect: func(e *Effect) { got = append(got, string(e.Data)) }})
	for range 2 { // the second time with used memory
		for i := range maxTitles + 3 {
			s.Write(fmt.Appendf(nil, "\x1b]2;title %d\a\x1b[22t", i))
		}
		s.Write([]byte("\x1b]2;a much longer title than the others\a"))
		got = nil
		for i := maxTitles + 2; i >= 3; i-- {
			s.Write([]byte("\x1b[23t"))
			if want := fmt.Sprint("title ", i); s.Title() != want || got[len(got)-1] != want {
				t.Errorf("%q and the effects %q, want %q", s.Title(), got, want)
			}
		}
		if s.Write([]byte("\x1b[23t")); len(got) != maxTitles {
			t.Errorf("%d titles, want %d", len(got), maxTitles)
		}
	}
}

// BenchmarkSteady measures output with warm caches. BenchmarkWrite also counts
// the memory of a scrollback that is still filling up.
func BenchmarkSteady(b *testing.B) {
	for _, c := range steady {
		b.Run(c.name, func(b *testing.B) {
			in := bytes.Repeat([]byte(c.unit), 64<<10/len(c.unit))
			s := warm(b, in, c.scrolls)
			b.SetBytes(int64(len(in)))
			b.ReportAllocs()
			for b.Loop() {
				s.Write(in)
			}
		})
	}
}
