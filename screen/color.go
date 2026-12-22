package screen

import (
	"bytes"
	"fmt"
	"strconv"
)

// colors are the changes a program has made to the palette and the default
// colours. Entries 256 to 258 are the foreground, background and cursor.
type colors struct {
	val [259]Color
}

// Names of the default colours for ColorOverride.
const (
	Foreground = 256 + iota
	Background
	CursorColor
)

// ColorOverride returns the RGB colour that the program has set for palette
// entry i, or for Foreground, Background or CursorColor. ok is false if the
// host's own colour applies.
func (s *Screen) ColorOverride(i int) (r, g, b uint8, ok bool) {
	return s.colors.val[i].RGB()
}

// colorCommand is OSC 4, 10, 11, 12 and their resets.
func (s *Screen) colorCommand(n int, arg []byte, bell bool) {
	set := func(i int, spec []byte) {
		if string(spec) == "?" {
			r, g, b, ok := s.colors.val[i].RGB()
			if !ok {
				return // the host knows its colours; see issue tracker
			}
			name := strconv.Itoa(i - Foreground + 10)
			if i < 256 {
				name = "4;" + strconv.Itoa(i)
			}
			end := "\x1b\\"
			if bell {
				end = "\a"
			}
			s.query(fmt.Sprintf("\x1b]%s;rgb:%02x%02x/%02x%02x/%02x%02x%s", name, r, r, g, g, b, b, end))
			return
		}
		if c, ok := parseColor(spec); ok {
			s.colors.val[i] = c
			s.damageAll()
		}
	}
	switch {
	case n == 4:
		for len(arg) > 0 {
			var num, spec []byte
			num, arg, _ = bytes.Cut(arg, []byte{';'})
			spec, arg, _ = bytes.Cut(arg, []byte{';'})
			if i, err := strconv.ParseUint(string(num), 10, 8); err == nil {
				set(int(i), spec)
			}
		}
	case n <= 12:
		// Further values are for the colours that follow.
		for i := Foreground + n - 10; i <= CursorColor && len(arg) > 0; i++ {
			var spec []byte
			spec, arg, _ = bytes.Cut(arg, []byte{';'})
			set(i, spec)
		}
	case n == 104:
		if len(arg) == 0 {
			clear(s.colors.val[:256])
		}
		for num := range bytes.SplitSeq(arg, []byte{';'}) {
			if i, err := strconv.ParseUint(string(num), 10, 8); err == nil {
				s.colors.val[i] = 0
			}
		}
		s.damageAll()
	default:
		s.colors.val[Foreground+n-110] = 0
		s.damageAll()
	}
}

// parseColor reads #rgb, #rrggbb and longer forms, and rgb:r/g/b with one to
// four digits each.
func parseColor(b []byte) (Color, bool) {
	var parts [3][]byte
	scale := false
	if hex, ok := bytes.CutPrefix(b, []byte{'#'}); ok {
		n := len(hex) / 3
		if n < 1 || n > 4 || len(hex)%3 != 0 {
			return 0, false
		}
		parts = [3][]byte{hex[:n], hex[n : 2*n], hex[2*n:]}
	} else if rest, ok := bytes.CutPrefix(b, []byte("rgb:")); ok {
		scale = true
		if bytes.Count(rest, []byte{'/'}) != 2 {
			return 0, false
		}
		for i := range parts {
			parts[i], rest, _ = bytes.Cut(rest, []byte{'/'})
		}
	} else {
		return 0, false
	}
	var v [3]uint8
	for i, p := range parts {
		n, err := strconv.ParseUint(string(p), 16, 16)
		if err != nil || len(p) > 4 {
			return 0, false
		}
		if bits := 4 * len(p); scale {
			v[i] = uint8(n * 255 / (1<<bits - 1))
		} else {
			v[i] = uint8(n << 16 >> bits >> 8) // the digits are the high ones
		}
	}
	return RGB(v[0], v[1], v[2]), true
}
