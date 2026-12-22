package input

import (
	"strconv"
	"unicode/utf8"
)

// Button is a button of the mouse. The wheel is four of them, and they are only
// ever pressed.
type Button uint8

const (
	NoButton Button = iota
	Left
	Middle
	Right
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
	Button8 // often Back
	Button9 // often Forward
	Button10
	Button11
)

func (b Button) wheel() bool { return b >= WheelUp && b <= WheelRight }

// buttonCodes are the numbers of xterm.
var buttonCodes = [...]int{3, 0, 1, 2, 64, 65, 66, 67, 128, 129, 130, 131}

// Action is what happened to a key or a button.
type Action uint8

const (
	Press Action = iota
	// Repeat is a key that is held down. For the mouse, it is no event.
	Repeat
	Release
	// Move is a movement of the mouse.
	Move
)

// A MouseEvent is one change of the mouse.
type MouseEvent struct {
	Action Action
	// Button is the one pressed or released. A movement needs none.
	Button Button
	Mods   Mods
	// Col and Row are the cell, from 0. They may be outside of the terminal.
	Col, Row int
	// X and Y are the pixel, from 0 at the first cell, for mode 1016.
	X, Y int
}

// Mouse encodes the events of a mouse. It remembers which buttons are down and
// the last cell, because programs want a movement only once for each cell. The
// zero value is ready to use.
//
// A host that lets the user select text while a program tracks the mouse, by
// custom with Shift, must keep those events to itself.
type Mouse struct {
	down     uint16 // a bit for each Button
	reported bool
	col, row int
}

// Append appends e as the program wants it.
func (m *Mouse) Append(dst []byte, e MouseEvent, s State) []byte {
	if e.Button > Button11 || e.Action != Move && e.Button == NoButton {
		return dst
	}
	switch {
	case e.Action == Move:
		e.Button = NoButton
		for b := Left; b <= Button11; b++ {
			if m.down>>b&1 != 0 {
				e.Button = b
				break
			}
		}
	case e.Button.wheel():
		if e.Action != Press {
			return dst
		}
	case e.Action == Press:
		m.down |= 1 << e.Button
	case e.Action == Release:
		m.down &^= 1 << e.Button
	default:
		return dst
	}

	switch s.Tracking {
	case 9:
		if e.Action != Press || e.Button > Right {
			return dst
		}
	case 1000:
		if e.Action == Move {
			return dst
		}
	case 1002:
		if e.Button == NoButton {
			return dst
		}
	case 1003:
	default:
		if s.AltScroll && (e.Button == WheelUp || e.Button == WheelDown) {
			key := ArrowUp
			if e.Button == WheelDown {
				key = ArrowDown
			}
			return AppendKey(dst, KeyEvent{Key: key}, s)
		}
		return dst
	}

	// Outside of the terminal, only a drag that began inside goes on.
	if e.Col < 0 || e.Row < 0 || e.Col >= s.Cols || e.Row >= s.Rows {
		if e.Action != Release && (s.Tracking < 1002 || m.down == 0) {
			return dst
		}
	}
	e.Col, e.Row = max(min(e.Col, s.Cols-1), 0), max(min(e.Row, s.Rows-1), 0)
	if e.Action == Move && s.Format != 1016 && m.reported && e.Col == m.col && e.Row == m.row {
		return dst
	}
	m.reported, m.col, m.row = true, e.Col, e.Row

	code := buttonCodes[e.Button]
	if e.Action == Release && s.Format != 1006 && s.Format != 1016 {
		code = 3
	}
	if s.Tracking != 9 {
		code += int(e.Mods&Shift)*4 + int(e.Mods&Alt)*4 + int(e.Mods&Ctrl)*4
	}
	if e.Action == Move {
		code += 32
	}
	switch s.Format {
	case 1006, 1016:
		x, y := e.Col+1, e.Row+1
		if s.Format == 1016 {
			x, y = e.X, e.Y
		}
		dst = appendNums(append(dst, "\x1b[<"...), code, x, y)
		if e.Action == Release {
			return append(dst, 'm')
		}
		return append(dst, 'M')
	case 1015:
		return append(appendNums(append(dst, "\x1b["...), code+32, e.Col+1, e.Row+1), 'M')
	case 1005:
		if max(e.Col, e.Row) > 0x7ff-33 { // two bytes are the most xterm sends
			return dst
		}
		dst = utf8.AppendRune(append(dst, "\x1b[M"...), rune(code+32))
		return utf8.AppendRune(utf8.AppendRune(dst, rune(e.Col+33)), rune(e.Row+33))
	}
	if max(e.Col, e.Row) > 0xff-33 {
		return dst
	}
	return append(dst, '\x1b', '[', 'M', byte(code+32), byte(e.Col+33), byte(e.Row+33))
}

func appendNums(dst []byte, v ...int) []byte {
	for i, n := range v {
		if i > 0 {
			dst = append(dst, ';')
		}
		dst = strconv.AppendInt(dst, int64(n), 10)
	}
	return dst
}
