package parse

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// logger records events as text, with adjacent text runs joined.
type logger struct {
	b    strings.Builder
	text bool
}

func (l *logger) event(format string, a ...any) {
	if l.text {
		l.b.WriteString("\"\n")
		l.text = false
	}
	fmt.Fprintf(&l.b, format+"\n", a...)
}
func (l *logger) print(s string) {
	if !l.text {
		l.b.WriteString("\"")
		l.text = true
	}
	l.b.WriteString(s)
}
func (l *logger) Text(b []byte)            { l.print(string(b)) }
func (l *logger) Runes(r []rune)           { l.print(string(r)) }
func (l *logger) Control(c byte)           { l.event("ctl %02x", c) }
func (l *logger) Esc(inter []byte, f byte) { l.event("esc %s%c", inter, f) }
func (l *logger) CSI(s *Sequence)          { l.event("csi %q %v %b %c", s.Inter, s.Params, s.Colons, s.Final) }
func (l *logger) String(s *String) {
	h := ""
	if s.Kind == DCS {
		h = fmt.Sprintf(" %q %v %c", s.Header.Inter, s.Header.Params, s.Header.Final)
	}
	l.event("str %d%s %q trunc=%v bell=%v", s.Kind, h, s.Data, s.Truncated, s.Bell)
}
func (l *logger) done() string { l.event("."); return strings.TrimSuffix(l.b.String(), ".\n") }

func run(max int, chunks ...[]byte) string {
	var l logger
	p := New(&l, max)
	for _, c := range chunks {
		p.Write(c)
	}
	return l.done()
}

func TestParse(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"text", "hello, wide world", "\"hello, wide world\"\n"},
		{"utf8", "a\u00e9\u4e16\U0001F600b", "\"a\u00e9\u4e16\U0001F600b\"\n"},
		{"invalid", "a\xffb\xe4\xb8c\xc0\x80", "\"a\ufffdb\ufffdc\ufffd\ufffd\"\n"},
		{"surrogate", "\xed\xa0\x80", "\"\ufffd\ufffd\ufffd\"\n"},
		{"utf8 cut by esc", "\xe4\xb8\x1b[m", "\"\ufffd\"\ncsi \"\" [] 0 m\n"},
		{"utf8 c1", "a\u009bb", "\"ab\"\n"},
		{"del", "a\x7fb", "\"ab\"\n"},
		{"control", "a\r\nb", "\"a\"\nctl 0d\nctl 0a\n\"b\"\n"},
		{"csi", "\x1b[1;22H", "csi \"\" [1 22] 0 H\n"},
		{"csi omitted", "\x1b[;5H\x1b[1;m", "csi \"\" [0 5] 0 H\ncsi \"\" [1 0] 0 m\n"},
		{"csi private", "\x1b[?25l\x1b[>1;2c", "csi \"?\" [25] 0 l\ncsi \">\" [1 2] 0 c\n"},
		{"csi inter", "\x1b[2 q\x1b[?7$p", "csi \" \" [2] 0 q\ncsi \"?$\" [7] 0 p\n"},
		{"csi colon", "\x1b[4:3;38:2::1:2:3m", "csi \"\" [4 3 38 2 0 1 2 3] 1111101 m\n"},
		{"csi saturates", "\x1b[99999999999A", "csi \"\" [65535] 0 A\n"},
		{"csi with control", "\x1b[1\n2A", "ctl 0a\ncsi \"\" [12] 0 A\n"},
		{"csi ignore", "\x1b[1?2hx", "\"x\"\n"},
		{"csi cancel", "\x1b[1\x18x", "ctl 18\n\"x\"\n"},
		{"csi restart", "\x1b[1\x1b[2A", "csi \"\" [2] 0 A\n"},
		{"csi c1", "\x1b[1\x9b2A", "csi \"\" [2] 0 A\n"},
		{"inter overflow", "\x1b[     qx", "\"x\"\n"},
		{"esc", "\x1b7\x1b(0", "esc 7\nesc (0\n"},
		{"osc bel", "\x1b]0;t\u00eft\x07x", "str 0 \"0;t\u00eft\" trunc=false bell=true\n\"x\"\n"},
		{"osc st", "\x1b]0;t\x1b\\x", "str 0 \"0;t\" trunc=false bell=false\nesc \\\n\"x\"\n"},
		{"osc cancel", "\x1b]0;t\x18x", "ctl 18\n\"x\"\n"},
		{"osc budget", "\x1b]0;0123456789\x07", "str 0 \"0;012345\" trunc=true bell=true\n"},
		{"dcs", "\x1bP1$qm\x1b\\", "str 1 \"$\" [1] q \"m\" trunc=false bell=false\nesc \\\n"},
		{"dcs empty", "\x1bPq\x1b\\", "str 1 \"\" [] q \"\" trunc=false bell=false\nesc \\\n"},
		{"dcs ignore", "\x1bP1:2qabc\x1b\\x", "esc \\\n\"x\"\n"},
		{"apc", "\x1b_Ga\x1b\\", "str 2 \"Ga\" trunc=false bell=false\nesc \\\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(8, []byte(tc.in)); got != tc.want {
				t.Errorf("got\n%swant\n%s", got, tc.want)
			}
		})
	}
}

func TestManyParams(t *testing.T) {
	var l logger
	New(&l, 0).Write([]byte("\x1b[" + strings.Repeat("1;", 100) + "2m"))
	if n := strings.Count(l.done(), "1"); n != MaxParams {
		t.Errorf("kept %d parameters, want %d", n, MaxParams)
	}
}

// Text and the content of strings are scanned many bytes at once. Every byte at
// every place must have the effect it has when it arrives alone.
func TestScans(t *testing.T) {
	for _, start := range []string{"", "\x1b]", "\x1bPq", "\x1b_"} {
		for c := range 256 {
			for pos := range 40 {
				b := append([]byte(start), strings.Repeat("~ ", 20)...)
				b[len(start)+pos] = byte(c)
				b = append(b, "\x1b\\"...)
				var alone [][]byte
				for i := range b {
					alone = append(alone, b[i:i+1])
				}
				if got, want := run(64, b), run(64, alone...); got != want {
					t.Fatalf("byte %02x at %d after %q:\n%swant:\n%s", c, pos, start, got, want)
				}
			}
		}
	}
}

func FuzzChunks(f *testing.F) {
	for _, s := range []string{
		"plain \u4e16\u754c \xe4\xb8 \xf0\x9f\x98", "\x1b[4:3;1m\x1b]8;;x\x07\x1bP+q\x1b\\",
		"\x1b_G\x9b1A\x1bX\x9d0;\x07", "\x1b[1\x90q\x80\x9c\xff",
	} {
		f.Add([]byte(s), uint64(1))
	}
	f.Fuzz(func(t *testing.T, in []byte, seed uint64) {
		whole := run(16, in)
		r := rand.New(rand.NewPCG(seed, 0))
		var chunks [][]byte
		for rest := in; len(rest) > 0; {
			n := min(1+r.IntN(5), len(rest))
			chunks = append(chunks, rest[:n])
			rest = rest[n:]
		}
		if cut := run(16, chunks...); cut != whole {
			t.Errorf("chunking changed the result\nwhole:\n%scut:\n%s", whole, cut)
		}
	})
}

type discard struct{ n int }

func (d *discard) Text(b []byte)    { d.n += len(b) }
func (d *discard) Runes(r []rune)   { d.n += len(r) }
func (d *discard) Control(byte)     { d.n++ }
func (d *discard) Esc([]byte, byte) { d.n++ }
func (d *discard) CSI(s *Sequence)  { d.n++ }
func (d *discard) String(s *String) { d.n++ }

var benchInputs = []struct{ name, unit string }{
	{"plain", "The quick brown fox jumps over the lazy dog and runs off to the end of line.\r\n"},
	{"sgr", "\x1b[38;2;10;20;30mab\x1b[1;4mcd\x1b[0m "},
	{"cursor", "\x1b[12;40Hx\x1b[K\x1b[3A"},
	{"utf8", "\u4e16\u754c\u3053\u3093\u306b\u3061\u306f "},
	{"osc", "\x1b]8;;https://example.com/a/b/c\x1b\\link\x1b]8;;\x1b\\"},
	{"clipboard", "\x1b]52;c;" + strings.Repeat("cGluYXgg", 512) + "\x1b\\"},
}

// Once the buffer for strings has grown, parsing must not allocate.
func TestNoAllocs(t *testing.T) {
	for _, c := range benchInputs {
		in := bytes.Repeat([]byte(c.unit), 8<<10/len(c.unit))
		p := New(&discard{}, 0)
		p.Write(in)
		// One run of many writes, as AllocsPerRun rounds its mean down. It
		// counts the whole process, so the runtime may add one of its own now
		// and then. What the parser allocates is there every time.
		n := 1.0
		for try := 0; try < 3 && n != 0; try++ {
			n = testing.AllocsPerRun(1, func() {
				for range 100 {
					p.Write(in)
				}
			})
		}
		if n != 0 {
			t.Errorf("%s: %v allocations in 100 writes", c.name, n)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	for _, bc := range benchInputs {
		b.Run(bc.name, func(b *testing.B) {
			in := bytes.Repeat([]byte(bc.unit), 64<<10/len(bc.unit))
			p := New(&discard{}, 0)
			p.Write(in)
			b.SetBytes(int64(len(in)))
			b.ReportAllocs()
			for b.Loop() {
				p.Write(in)
			}
		})
	}
}
