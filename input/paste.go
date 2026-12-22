package input

import (
	"strings"
	"unicode/utf8"
)

const pasteEnd = "\x1b[201~"

// AppendPaste appends text as pasted input. Control characters that could act
// as keys, such as ESC or Ctrl+C, become spaces, as in xterm; so do those of the
// range 0x80 to 0x9f and invalid bytes. That way no text can end the paste
// early.
//
// Without mode 2004 each line break is an Enter, so a shell runs the text at
// once: see PasteRuns.
func AppendPaste(dst []byte, text string, s State) []byte {
	if s.Paste {
		dst = append(dst, "\x1b[200~"...)
	}
	for i := 0; i < len(text); {
		c := text[i]
		if c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(text[i:])
			if r == utf8.RuneError && n == 1 || r < 0xa0 {
				dst = append(dst, ' ')
			} else {
				dst = append(dst, text[i:i+n]...)
			}
			i += n
			continue
		}
		switch {
		case c == '\n' && !s.Paste:
			c = '\r'
		case c < ' ' && pasteStrip>>c&1 != 0, c == 0x7f:
			c = ' '
		}
		dst = append(dst, c)
		i++
	}
	if s.Paste {
		dst = append(dst, pasteEnd...)
	}
	return dst
}

// pasteStrip is the set of control characters xterm replaces: the keys that a
// terminal driver or an editor acts on.
const pasteStrip = 1<<0x00 | 1<<0x03 | 1<<0x04 | 1<<0x05 | 1<<0x08 | 1<<0x0f | 1<<0x11 | 1<<0x12 | 1<<0x13 |
	1<<0x15 | 1<<0x16 | 1<<0x17 | 1<<0x1a | 1<<0x1b | 1<<0x1c

// PasteRuns reports whether text looks as if it was made to run commands: it
// has line breaks that the program takes for Enter, or it tries to end the
// paste early. A host should show it to the user first.
func PasteRuns(text string, s State) bool {
	return strings.Contains(text, pasteEnd) || !s.Paste && strings.ContainsAny(text, "\r\n")
}
