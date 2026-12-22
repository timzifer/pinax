package input

import (
	"strconv"
	"unicode/utf8"
)

// A KeyEvent is one change of a key.
type KeyEvent struct {
	Key    Key
	Action Action
	// Mods are the modifiers that are down. On a Mac, a host that lets Option
	// type characters leaves out Alt.
	Mods Mods
	// Consumed are those of Mods that were used up to make Text, such as Shift
	// in "A".
	Consumed Mods
	// Text is what the key types with its modifiers, or what an input method
	// has put together. It may be empty.
	Text string
	// Rune is the character of the key without any modifier, in the layout of
	// the user, or 0.
	Rune rune
	// Composing is set while an input method uses the keys.
	Composing bool
}

// AppendKey appends e as the program wants it: in the kitty protocol, with
// xterm's modifyOtherKeys, or as terminals always have, where keys with Ctrl
// that have no such form are sent as CSI u.
func AppendKey(dst []byte, e KeyEvent, s State) []byte {
	if e.Key >= numKeys || e.Action > Release {
		return dst
	}
	mods := e.Mods // that Text does not already express
	if e.Text != "" {
		mods &^= e.Consumed
	}
	mods &^= locks
	if s.Kitty != 0 {
		return appendKitty(dst, e, mods, s.Kitty)
	}
	return appendLegacy(dst, e, mods&legacy, s)
}

func appendLegacy(dst []byte, e KeyEvent, mods Mods, s State) []byte {
	if e.Action == Release || e.Composing {
		return dst
	}
	if e.Text != "" && !isControl(e.Text) {
		switch e.Key {
		case Backspace:
			return dst // it changed the text of an input method
		case Enter, Escape:
			return appendText(dst, e, mods, s) // it finished that text
		}
	}
	if d, ok := appendFunction(dst, e.Key, e.Mods&legacy, s); ok {
		return d
	}
	return appendText(dst, e, mods, s)
}

func appendText(dst []byte, e KeyEvent, mods Mods, s State) []byte {
	all := e.Mods & legacy
	r, single := onlyRune(e.Text)
	if s.ModifyOtherKeys == 2 && single && all != 0 && (r >= 0x40 && r <= 0x7f || r == ' ' || all != Shift) {
		return append(appendNums(append(dst, "\x1b["...), 27, int(all)+1, int(r)), '~')
	}
	if all&Ctrl != 0 {
		if c, ok := control(e, all); ok {
			if mods&Alt != 0 {
				dst = append(dst, 0x1b)
			}
			return append(dst, c)
		}
		if single {
			m := all & (Shift | Alt | Ctrl)
			if r >= 'A' && r <= 'Z' && m&Shift != 0 {
				r += 'a' - 'A'
			}
			if e.Rune != r {
				m &^= Shift // it was needed to type the character
			}
			return append(appendNums(append(dst, "\x1b["...), int(r), int(m)+1), 'u')
		}
	}
	if mods&Alt != 0 && s.AltEscape {
		if e.Text != "" {
			dst = append(dst, 0x1b)
		} else if e.Rune > 0 && utf8.ValidRune(e.Rune) {
			return utf8.AppendRune(append(dst, 0x1b), e.Rune)
		}
	}
	return append(dst, e.Text...)
}

// controls are the bytes that Ctrl makes of ASCII characters, as in kitty. I, M
// and [ are missing: they would be Tab, Enter and Escape, so programs could not
// tell them apart.
const (
	controlKeys  = " /0123456789?@\\]^_abcdefghjklnopqrstuvwxyz~"
	controlBytes = "\x00\x1f01\x00\x1b\x1c\x1d\x1e\x1f\x7f9\x7f\x00\x1c\x1d\x1e\x1f" +
		"\x01\x02\x03\x04\x05\x06\x07\x08\x0a\x0b\x0c\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1e"
)

func control(e KeyEvent, mods Mods) (byte, bool) {
	mods &^= Alt
	c := keys[e.Key].base
	switch {
	case len(e.Text) == 1:
		c = e.Text[0]
	case c == 0 || mods != Ctrl:
		// For a layout such as the Russian one the place of the key decides,
		// but it does not tell what Shift would make of it.
		return 0, false
	}
	upper := c >= 'A' && c <= 'Z'
	if !upper && c != '@' {
		mods &^= Shift
	}
	if mods != Ctrl {
		return 0, false
	}
	if upper && e.Rune > 0 && e.Rune <= 0xff {
		c = byte(e.Rune) // CapsLock
	}
	for i := range len(controlKeys) {
		if controlKeys[i] == c {
			return controlBytes[i], true
		}
	}
	return 0, false
}

// functionKeys are the keys that send a number, and those that send a letter.
var functionKeys = [numKeys]struct {
	num    byte // CSI num ~
	letter byte // CSI letter
	ss3    bool // always ESC O letter without modifiers
	pad    byte // ESC O pad if the keypad is in application mode
	typed  byte // what the keypad types else
}{
	ArrowUp: {letter: 'A'}, ArrowDown: {letter: 'B'}, ArrowRight: {letter: 'C'}, ArrowLeft: {letter: 'D'},
	Home: {letter: 'H'}, End: {letter: 'F'},
	NumpadUp: {letter: 'A'}, NumpadDown: {letter: 'B'}, NumpadRight: {letter: 'C'}, NumpadLeft: {letter: 'D'},
	NumpadHome: {letter: 'H'}, NumpadEnd: {letter: 'F'}, NumpadBegin: {letter: 'E'},
	Insert: {num: 2}, Delete: {num: 3}, PageUp: {num: 5}, PageDown: {num: 6},
	NumpadInsert: {num: 2}, NumpadDelete: {num: 3}, NumpadPageUp: {num: 5}, NumpadPageDown: {num: 6},
	Help: {num: 28}, ContextMenu: {num: 29},
	F1: {letter: 'P', ss3: true}, F2: {letter: 'Q', ss3: true}, F3: {num: 13, letter: 'R', ss3: true}, F4: {letter: 'S', ss3: true},
	F5: {num: 15}, F6: {num: 17}, F7: {num: 18}, F8: {num: 19}, F9: {num: 20}, F10: {num: 21}, F11: {num: 23}, F12: {num: 24},
	F13: {num: 25}, F14: {num: 26}, F15: {num: 28}, F16: {num: 29}, F17: {num: 31}, F18: {num: 32}, F19: {num: 33},
	F20: {num: 34}, F21: {num: 42}, F22: {num: 43}, F23: {num: 44}, F24: {num: 45}, F25: {num: 46},
	Numpad0: {pad: 'p', typed: '0'}, Numpad1: {pad: 'q', typed: '1'}, Numpad2: {pad: 'r', typed: '2'},
	Numpad3: {pad: 's', typed: '3'}, Numpad4: {pad: 't', typed: '4'}, Numpad5: {pad: 'u', typed: '5'},
	Numpad6: {pad: 'v', typed: '6'}, Numpad7: {pad: 'w', typed: '7'}, Numpad8: {pad: 'x', typed: '8'},
	Numpad9: {pad: 'y', typed: '9'}, NumpadDecimal: {pad: 'n', typed: '.'}, NumpadDivide: {pad: 'o', typed: '/'},
	NumpadMultiply: {pad: 'j', typed: '*'}, NumpadSubtract: {pad: 'm', typed: '-'}, NumpadAdd: {pad: 'k', typed: '+'},
	NumpadEnter: {pad: 'M', typed: '\r'},
}

// appendFunction appends a key that does not type text. It reports false for
// any other key.
func appendFunction(dst []byte, k Key, mods Mods, s State) ([]byte, bool) {
	param := int(mods) + 1
	other := func(code int) ([]byte, bool) {
		return append(appendNums(append(dst, "\x1b["...), 27, param, code), '~'), true
	}
	switch k {
	case Backspace:
		if s.ModifyOtherKeys == 2 && mods != 0 && mods != Ctrl {
			return other(0x7f)
		}
		c := byte(0x7f)
		if mods&Ctrl != 0 {
			c = 0x08
		}
		if s.Backarrow && mods&^Ctrl == 0 {
			c ^= 0x7f ^ 0x08
		}
		if mods&Alt != 0 {
			dst = append(dst, 0x1b)
		}
		return append(dst, c), true
	case Tab, Enter, Escape:
		c := byte(keys[k].code)
		switch {
		case mods == Alt && s.ModifyOtherKeys != 2:
			return append(dst, 0x1b, c), true
		case mods == Shift && k == Tab && s.ModifyOtherKeys != 2:
			return append(dst, "\x1b[Z"...), true
		case mods != 0:
			return other(int(c))
		}
		dst = append(dst, c)
		if k == Enter && s.Newline {
			dst = append(dst, '\n')
		}
		return dst, true
	}
	f := &functionKeys[k]
	switch {
	case f.pad != 0 && (!s.Keypad || s.NumLock):
		return append(dst, f.typed), true
	case f.pad != 0:
		dst = append(dst, "\x1bO"...)
		if mods != 0 {
			dst = strconv.AppendInt(dst, int64(param), 10)
		}
		return append(dst, f.pad), true
	case f.letter != 0 && mods == 0:
		if f.ss3 || s.CursorKeys {
			return append(dst, 0x1b, 'O', f.letter), true
		}
		return append(dst, 0x1b, '[', f.letter), true
	case f.num != 0 && mods == 0:
		return append(appendNums(append(dst, "\x1b["...), int(f.num)), '~'), true
	case f.num != 0:
		return append(appendNums(append(dst, "\x1b["...), int(f.num), param), '~'), true
	case f.letter != 0:
		return append(appendNums(append(dst, "\x1b["...), 1, param), f.letter), true
	}
	return dst, false
}

// The flags of the kitty protocol. The first, to tell keys apart, is what all
// of it does.
const (
	reportEvents     = 2
	reportAlternates = 4
	reportAll        = 8
	reportText       = 16
)

func appendKitty(dst []byte, e KeyEvent, mods Mods, flags int) []byte {
	all := flags&reportAll != 0
	plainKey := e.Key == Enter || e.Key == Tab || e.Key == Backspace
	if e.Action == Release && (flags&reportEvents == 0 || !all && plainKey) {
		return dst
	}
	code, final := rune(keys[e.Key].code), keys[e.Key].final
	if code == 0 && e.Rune > 0 {
		code, final = e.Rune, 'u'
	}
	switch {
	case e.Composing:
		if !e.Key.modifier() {
			return dst
		}
	case e.Text != "" && !isControl(e.Text) && e.Key == Backspace:
		return dst // see appendLegacy
	case e.Text != "" && !isControl(e.Text) && e.Key == Enter:
		return append(dst, e.Text...)
	case !all && mods == 0 && plainKey:
		// So that a shell stays usable if a program ends without a reset.
		return append(dst, byte(code))
	case !all && mods == 0 && e.Action != Release && printable(e.Text):
		return append(dst, e.Text...)
	}
	if code == 0 {
		if e.Action != Release {
			dst = append(dst, e.Text...)
		}
		return dst
	}
	if e.Key.modifier() && !all {
		return dst
	}

	event := 0
	if flags&reportEvents != 0 {
		event = int(e.Action) + 1
	}
	param := int(e.Mods) + 1
	if final != 'u' && final != '~' {
		dst = append(dst, "\x1b["...)
		if event != 0 || param > 1 {
			dst = appendNums(dst, 1, param)
		}
		if event != 0 {
			dst = strconv.AppendInt(append(dst, ':'), int64(event), 10)
		}
		return append(dst, final)
	}

	dst = appendNums(append(dst, "\x1b["...), int(code))
	if flags&reportAlternates != 0 && code >= ' ' && code != 0x7f {
		first, single := onlyRune(e.Text)
		if !single && utf8.ValidString(e.Text) {
			first, _ = utf8.DecodeRuneInString(e.Text)
		}
		valid := e.Text == "" || utf8.ValidString(e.Text)
		shifted := e.Text != "" && valid && first != code && e.Mods&Shift != 0
		if shifted {
			dst = strconv.AppendInt(append(dst, ':'), int64(first), 10)
		}
		// The key in the US layout, for shortcuts in others.
		if base := rune(keys[e.Key].base); valid && base != 0 && base != code && (e.Text == "" || single && first != base) {
			if !shifted {
				dst = append(dst, ':')
			}
			dst = strconv.AppendInt(append(dst, ':'), int64(base), 10)
		}
	}
	sections := 1
	if event > 1 || param > 1 {
		dst = appendNums(append(dst, ';'), param)
		if event > 1 {
			dst = strconv.AppendInt(append(dst, ':'), int64(event), 10)
		}
		sections = 2
	}
	if flags&reportText != 0 && e.Action != Release && e.Mods&^(Shift|locks) == 0 && utf8.ValidString(e.Text) {
		for _, r := range e.Text {
			if r < ' ' || r == 0x7f {
				continue
			}
			for ; sections < 3; sections++ {
				dst = append(dst, ';')
			}
			if dst[len(dst)-1] != ';' {
				dst = append(dst, ':')
			}
			dst = strconv.AppendInt(dst, int64(r), 10)
		}
	}
	return append(dst, final)
}

// isControl reports whether text is one control character. Some systems send
// those for keys such as Enter.
func isControl(text string) bool { return len(text) == 1 && (text[0] < ' ' || text[0] == 0x7f) }

func printable(text string) bool {
	for i := range len(text) {
		if text[i] < ' ' || text[i] == 0x7f {
			return false
		}
	}
	return text != "" && utf8.ValidString(text)
}

// onlyRune returns the character of a text that has only one.
func onlyRune(text string) (rune, bool) {
	r, n := utf8.DecodeRuneInString(text)
	return r, n > 0 && n == len(text) && (r != utf8.RuneError || n > 1)
}
