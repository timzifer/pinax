package input_test

import (
	"testing"

	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/screen"
)

func state(setup string) input.State {
	s := screen.New(screen.Options{Cols: 300, Rows: 300})
	s.Write([]byte(setup))
	return input.StateOf(s)
}

// The conformance tests compare far more with Ghostty. These are the cases to
// read, and those where pinax goes its own way.
func TestKeys(t *testing.T) {
	type e = input.KeyEvent
	for _, c := range []struct {
		setup string
		event e
		want  string
	}{
		{"", e{Key: input.KeyA, Text: "a", Rune: 'a'}, "a"},
		{"", e{Key: input.KeyA, Text: "a", Rune: 'a', Action: input.Release}, ""},
		{"", e{Text: "世界"}, "世界"},
		{"", e{Key: input.KeyC, Rune: 'c', Mods: input.Ctrl}, "\x03"},
		{"", e{Key: input.KeyC, Rune: 'с', Mods: input.Ctrl}, "\x03"}, // a Russian layout
		{"", e{Key: input.KeyC, Rune: 'c', Mods: input.Ctrl | input.Alt}, "\x1b\x03"},
		{"", e{Key: input.KeyI, Text: "i", Rune: 'i', Mods: input.Ctrl}, "\x1b[105;5u"},
		{"", e{Key: input.KeyX, Text: "x", Rune: 'x', Mods: input.Alt}, "\x1bx"},
		{"\x1b[?1036l", e{Key: input.KeyX, Text: "x", Rune: 'x', Mods: input.Alt}, "x"},
		{"", e{Key: input.ArrowUp}, "\x1b[A"},
		{"\x1b[?1h", e{Key: input.ArrowUp}, "\x1bOA"},
		{"\x1b[?1h", e{Key: input.ArrowUp, Mods: input.Shift}, "\x1b[1;2A"},
		{"", e{Key: input.F3}, "\x1bOR"},
		{"", e{Key: input.F5, Mods: input.Ctrl}, "\x1b[15;5~"},
		{"", e{Key: input.Tab, Mods: input.Shift}, "\x1b[Z"},
		{"", e{Key: input.Enter}, "\r"},
		{"\x1b[20h", e{Key: input.Enter}, "\r\n"}, // as xterm; Ghostty leaves it out
		{"", e{Key: input.Backspace}, "\x7f"},
		{"\x1b[?67h", e{Key: input.Backspace}, "\x08"},
		{"\x1b=", e{Key: input.Numpad5}, "5"},
		{"\x1b=\x1b[?1035l", e{Key: input.Numpad5}, "\x1bOu"},
		{"\x1b[>4;2m", e{Key: input.KeyC, Text: "c", Rune: 'c', Mods: input.Ctrl}, "\x1b[27;5;99~"},
		{"\x1b[>1u", e{Key: input.Escape}, "\x1b[27u"},
		{"\x1b[>1u", e{Key: input.Enter}, "\r"},
		{"\x1b[>1u", e{Key: input.Enter, Mods: input.Shift}, "\x1b[13;2u"},
		{"\x1b[>3u", e{Key: input.ArrowUp, Action: input.Release}, "\x1b[1;1:3A"},
		{"\x1b[>31u", e{Key: input.KeyA, Text: "A", Rune: 'a', Mods: input.Shift, Consumed: input.Shift}, "\x1b[97:65;2;65u"},
		{"\x1b[>9u", e{Key: input.ContextMenu}, "\x1b[57363u"}, // Ghostty leaves these out
		{"\x1b[>9u", e{Key: input.AudioVolumeMute}, "\x1b[57440u"},
		{"\x1b[>9u", e{Key: input.KeyA, Rune: 'a', Mods: input.Hyper}, "\x1b[97;17u"},
		{"\x1b[>1u\x1b[<u", e{Key: input.Escape}, "\x1b"},
		{"", e{Key: 255, Text: "a"}, ""},
	} {
		if got := string(input.AppendKey(nil, c.event, state(c.setup))); got != c.want {
			t.Errorf("%q %+v: %q, want %q", c.setup, c.event, got, c.want)
		}
	}
}

func TestNames(t *testing.T) {
	for k := input.NoKey + 1; k.String() != ""; k++ {
		if got := input.KeyByName(k.String()); got != k {
			t.Errorf("%v is the name of %d and %d", k, k, got)
		}
	}
	if input.KeyByName("NumLock") != input.NumLockKey || input.KeyByName("") != input.NoKey || input.KeyByName("x") != input.NoKey {
		t.Error("names")
	}
}

func TestMouse(t *testing.T) {
	type e = input.MouseEvent
	const sgr = "\x1b[?1006h"
	for _, c := range []struct {
		setup  string
		events []e
		want   string
	}{
		{"", []e{{Button: input.Left}}, ""},
		{"\x1b[?1000h" + sgr, []e{{Button: input.Left, Col: 4, Row: 2}, {Action: input.Release, Button: input.Left, Col: 4, Row: 2}}, "\x1b[<0;5;3M\x1b[<0;5;3m"},
		{"\x1b[?1002h" + sgr, []e{{Action: input.Move}, {Button: input.Right}, {Action: input.Move}, {Action: input.Move, Col: 1}, {Action: input.Move, Col: 999}}, "\x1b[<2;1;1M\x1b[<34;2;1M\x1b[<34;300;1M"},
		{"\x1b[?1003h" + sgr, []e{{Action: input.Move, Mods: input.Ctrl}}, "\x1b[<51;1;1M"},
		{"\x1b[?1000h" + sgr, []e{{Button: input.WheelUp}, {Button: input.WheelUp, Action: input.Release}}, "\x1b[<64;1;1M"},
		{"\x1b[?1000h" + sgr, []e{{Button: input.Button11}}, "\x1b[<131;1;1M"}, // Ghostty leaves these out
		{"\x1b[?1000h", []e{{Button: input.Left, Col: 222}, {Button: input.Left, Col: 223}}, "\x1b[M \xff!"},
		{"\x1b[?1000h\x1b[?1005h", []e{{Button: input.Left, Col: 223}}, "\x1b[M \u0100!"},
		{"\x1b[?1003h\x1b[?1000l", []e{{Button: input.Left}}, ""},
		{"\x1b[?1000h", []e{{}, {Button: 200}, {Action: 9, Button: input.Left}}, ""},
		// The wheel scrolls a pager that does not know the mouse.
		{"\x1b[?1049h", []e{{Button: input.WheelDown}, {Button: input.Left}}, "\x1b[B"},
		{"\x1b[?1049h\x1b[?1h", []e{{Button: input.WheelUp}}, "\x1bOA"},
		{"\x1b[?1049h\x1b[?1007l", []e{{Button: input.WheelUp}}, ""},
	} {
		var m input.Mouse
		var got []byte
		for _, ev := range c.events {
			got = m.Append(got, ev, state(c.setup))
		}
		if string(got) != c.want {
			t.Errorf("%q %+v: %q, want %q", c.setup, c.events, got, c.want)
		}
	}
}

func TestPasteAndFocus(t *testing.T) {
	plain, framed := state(""), state("\x1b[?2004h\x1b[?1004h")
	for _, c := range []struct {
		text string
		s    input.State
		want string
		runs bool
	}{
		{"a\nb\tc", plain, "a\rb\tc", true},
		{"a\nb", framed, "\x1b[200~a\nb\x1b[201~", false},
		{"a\x1b[201~b", framed, "\x1b[200~a [201~b\x1b[201~", true},
		{"é\x03\u009b\xffb", plain, "é   b", false},
	} {
		if got := string(input.AppendPaste(nil, c.text, c.s)); got != c.want {
			t.Errorf("%q: %q, want %q", c.text, got, c.want)
		}
		if got := input.PasteRuns(c.text, c.s); got != c.runs {
			t.Errorf("%q runs: %v", c.text, got)
		}
	}
	if got := string(input.AppendFocus(input.AppendFocus(input.AppendFocus(nil, true, framed), false, framed), true, plain)); got != "\x1b[I\x1b[O" {
		t.Errorf("%q", got)
	}
}

// Input must not allocate either.
func TestAllocs(t *testing.T) {
	buf := make([]byte, 0, 256)
	var m input.Mouse
	for _, st := range []input.State{state(""), state("\x1b[>4;2m"), state("\x1b[>31u\x1b[?1003h\x1b[?1006h\x1b[?2004h")} {
		if n := testing.AllocsPerRun(100, func() {
			for k := input.KeyA; k <= input.MetaRight; k++ {
				buf = input.AppendKey(buf[:0], input.KeyEvent{Key: k, Text: "a", Rune: 'a', Mods: input.Ctrl | input.Shift}, st)
			}
			buf = m.Append(buf[:0], input.MouseEvent{Button: input.Left}, st)
			buf = input.AppendPaste(buf[:0], "a\nb世", st)
		}); n != 0 {
			t.Errorf("%v allocations", n)
		}
	}
}
