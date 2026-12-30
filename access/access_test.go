package access

import (
	"fmt"
	"strings"
	"testing"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
)

func terminal(cols, rows int, in string) *screen.Screen {
	p := policy.Default()
	p[policy.Image] = policy.Allow
	s := screen.New(screen.Options{Cols: cols, Rows: rows, CellWidth: 10, CellHeight: 20, Policy: p})
	s.Write([]byte(in))
	return s
}

const (
	prompt = "\x1b]133;A\a$ \x1b]133;B\a"
	run    = "\r\n\x1b]133;C\a"
)

func ends(code int) string { return fmt.Sprintf("\x1b]133;D;%d\a", code) }

var roles = map[Role]string{Terminal: "terminal", Command: "command", Prompt: "prompt", Input: "input", Output: "output", Text: "text", Link: "link", Image: "image"}

// show writes a tree in one line.
func show(s *screen.Screen, n Node) string {
	out := roles[n.Role]
	switch n.Role {
	case Command:
		out += fmt.Sprintf("(%s: %d)", n.Name, n.Exit)
	case Link:
		out += fmt.Sprintf("(%s to %s)", n.Name, n.URI)
	case Image:
		out += fmt.Sprintf("(%dx%d)", n.Width, n.Height)
	case Prompt, Input, Output, Text:
		out += fmt.Sprintf("%q", Read(s, n.Range))
	}
	var in []string
	for _, c := range n.Children {
		in = append(in, show(s, c))
	}
	if in != nil {
		out += "[" + strings.Join(in, " ") + "]"
	}
	return out
}

func TestTree(t *testing.T) {
	const image = "\x1b_Ga=T,i=1,f=24,s=2,v=1,c=2,r=2;AAAAAAAA\x1b\\"
	for _, c := range []struct {
		name, in string
		o        Options
		want     string
	}{
		{"no marks", "some text\r\nmore", Options{}, `terminal[text"some text\nmore"]`},
		{"empty", "", Options{}, `terminal`},
		{"commands", "hello\r\n" + prompt + "ls" + run + "a b\r\n" + ends(0) + prompt + "false" + run + ends(1) + prompt, Options{},
			`terminal[text"hello" command(ls: 0)[prompt"$" input"ls" output"a b"] command(false: 1)[prompt"$" input"false"] command(: -1)[prompt"$" input""]]`},
		{"the newest", prompt + "a" + run + "1\r\n" + ends(0) + prompt + "b" + run + "2\r\n" + ends(0), Options{Commands: 1},
			`terminal[command(b: 0)[prompt"$" input"b" output"2"]]`},
		{"links", "see \x1b]8;;http://a\x1b\\this page\x1b]8;;http://b\x1b\\that\x1b]8;;\x1b\\.", Options{},
			`terminal[text"see this pagethat."[link(this page to http://a) link(that to http://b)]]`},
		{"a link over two rows", "\x1b[1;17H\x1b]8;;http://a\x1b\\abcdef\x1b]8;;\x1b\\", Options{}, `terminal[text"                abcdef"[link(abcdef to http://a)]]`},
		{"an image", "x\r\n" + image + "y", Options{}, `terminal[text"x\n\n  y"[image(2x1)]]`},
		{"whole screen", "before\x1b[?1049h\x1b[Heditor", Options{}, `terminal[text"editor"]`},
	} {
		s := terminal(20, 12, c.in)
		if got := show(s, Tree(s, c.o)); got != c.want {
			t.Errorf("%s:\n%s, want\n%s", c.name, got, c.want)
		}
	}
}

var kinds = map[NewsKind]string{Printed: "printed", Typed: "typed", Line: "line", Ended: "ended", Entered: "entered", Left: "left"}

func TestReader(t *testing.T) {
	type step struct{ in, want string }
	for _, c := range []struct {
		name  string
		steps []step
	}{
		{"output", []step{{"one\r\n", `printed"one"`}, {"two\r\nthr", `printed"two\nthr"`}, {"ee", `printed"ee"`}, {"", ``}}},
		{"commands", []step{
			{prompt, `printed"$"`}, {"l", `typed"$ l"`}, {"s", `typed"$ ls"`}, {"\b\x1b[K", `typed"$ l"`},
			{run + "a.go\r\n" + ends(0) + prompt, `printed"a.go" ended"l"0 printed"$"`},
			{"x" + run + ends(127) + prompt, `printed"x" ended"x"127 printed"$"`},
		}},
		{"a command of many rows", []step{
			{prompt + "cat <<E\r\na\r\nb\r\nc\r\nE" + run + ends(0), `printed"c\nE"+3 ended"b\nc\nE"0+2`},
		}},
		{"a command with empty rows", []step{
			{prompt + "ls" + strings.Repeat("\r\n", 4) + "\x1b]133;C\a" + ends(0), `printed+2 ended"ls"0`},
		}},
		{"a command with pictures", []step{{prompt + "ls ── x" + run + ends(0), `printed"$ ls x" ended"ls x"0`}}},
		{"progress", []step{{"10%", `printed"10%"`}, {"\r20%", `line"20%"`}, {"\r100% done\r\nnext", `printed"100% done\nnext"`}}},
		{"much", []step{{strings.Repeat("x\r\n", 9) + "end", `printed"x\nx\nend"+7`}}},
		{"cleared", []step{{"a\r\nb\r\n", `printed"a\nb"`}, {"\x1b[2J\x1b[H$ ", `line"$"`}, {"c\r\n", `printed"c"`}}},
		{"whole screen", []step{{"$ vi\r\n", `printed"$ vi"`}, {"\x1b[?1049h\x1b[Hfirst\r\nsecond\x1b[H", `entered line"first"`}, {"\x1b[2H", `line"second"`}, {"\x1b[3H", ``}, {"\x1b[?1049l$ ", `left line"$"`}}},
		{"in an update", []step{{"\x1b[?2026ha", ``}, {"b\x1b[?2026l", `printed"ab"`}}},
		{"pictures", []step{{"┌────┐ ok ▓▓░░ 5\r\n", `printed"ok 5"`}}},
	} {
		s := terminal(20, 6, "")
		r := Reader{Rows: 3}
		r.Next(s)
		for i, st := range c.steps {
			s.Write([]byte(st.in))
			var got []string
			for _, n := range r.Next(s) {
				g := kinds[n.Kind]
				if n.Text != "" {
					g += fmt.Sprintf("%q", n.Text)
				}
				if n.Kind == Ended {
					g += fmt.Sprint(n.Exit)
				}
				if n.Skipped > 0 {
					g += fmt.Sprintf("+%d", n.Skipped)
				}
				got = append(got, g)
			}
			if g := strings.Join(got, " "); g != st.want {
				t.Errorf("%s, step %d: %s, want %s", c.name, i, g, st.want)
			}
		}
	}
}

func TestReaderResize(t *testing.T) {
	s := terminal(20, 6, "a long line of text here\r\n$ ")
	var r Reader
	r.Next(s)
	s.Resize(10, 6)
	if n := r.Next(s); len(n) != 0 {
		t.Errorf("a new size is no news: %+v", n)
	}
	s.Write([]byte("x\r\n"))
	if n := r.Next(s); len(n) != 1 || n[0].Text != "x" {
		t.Errorf("%+v", n)
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"│ a │ b │":           "a b",
		"--- x ---":           "--- x ---",
		"======== T ========": "T",
		"a.b... c":            "a.b... c",
		"⣿⣿ 40%\n──\nz":       "40%\n\nz",
		"\ue0b0 main \ue0b0":  "main",
		"世界  e\u0301":         "世界 e\u0301",
	} {
		if got := Plain(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func FuzzReader(f *testing.F) {
	f.Add([]byte(prompt+"ls"+run+"a\r\n"+ends(0)+prompt), uint8(9), uint8(4))
	f.Add([]byte("\x1b[?1049hx\x1b[?1049l\x1b[2J\x1b[3J\x1bc\x1b]8;;http://a\x1b\\link"), uint8(3), uint8(2))
	f.Add([]byte(prompt+"ls\n\n\n\n\n\n\n\x1b]133;C\a"+ends(0)), uint8(9), uint8(8))
	f.Fuzz(func(t *testing.T, in []byte, cols, rows uint8) {
		s := terminal(int(cols%30)+1, int(rows%9)+1, "")
		r := Reader{Rows: 3}
		for len(in) > 0 {
			n := min(len(in), 1+int(in[0]%16))
			s.Write(in[:n])
			in = in[n:]
			for _, news := range r.Next(s) {
				if strings.Count(news.Text, "\n") > 3 {
					t.Errorf("too much at once: %q", news.Text)
				}
			}
			if n == 5 {
				s.Resize(int(rows%30)+1, int(cols%9)+1)
			}
			show(s, Tree(s, Options{Commands: 3}))
		}
	})
}

// BenchmarkAccess reads a terminal with a full scrollback after each line.
func BenchmarkAccess(b *testing.B) {
	s := terminal(120, 40, strings.Repeat(prompt+"ls"+run+strings.Repeat("some output of a command\r\n", 50)+ends(0), 1000))
	b.Run("news", func(b *testing.B) {
		var r Reader
		r.Next(s)
		for b.Loop() {
			s.Write([]byte("another line\r\n"))
			r.Next(s)
		}
	})
	b.Run("tree", func(b *testing.B) {
		for b.Loop() {
			Tree(s, Options{})
		}
	})
}
