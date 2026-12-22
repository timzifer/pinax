// Package input turns keys, the mouse, pasted text and focus into the bytes a
// program in a terminal expects.
//
// The program chooses the encoding with control sequences, so everything here
// takes the State of the terminal. The functions append to a buffer and
// allocate nothing themselves. An event the program does not want appends
// nothing.
package input

// A Terminal says which encodings the program has asked for. *screen.Screen is
// one.
type Terminal interface {
	Mode(dec int) bool
	ANSIMode(n int) bool
	ModifyOtherKeys() int
	KittyFlags() int
	Alternate() bool
	Size() (cols, rows int)
}

// State is what the encodings depend on.
type State struct {
	// CursorKeys is mode 1, Keypad is mode 66 and Backarrow is mode 67.
	CursorKeys, Keypad, Backarrow bool
	// NumLock is mode 1035: the keypad types digits even if Keypad is set.
	NumLock bool
	// AltEscape is mode 1036: Alt puts an ESC before the text.
	AltEscape bool
	// Newline is the ANSI mode 20: Enter also sends a line feed.
	Newline bool
	// ModifyOtherKeys is the level of xterm's protocol, 0 to 2. Only 2 changes
	// anything.
	ModifyOtherKeys int
	// Kitty holds the flags of the kitty keyboard protocol.
	Kitty int

	// Tracking is the mode that chooses the events of the mouse: 0, 9, 1000,
	// 1002 or 1003.
	Tracking int
	// Format is the mode that chooses their encoding: 0, 1005, 1006, 1015 or
	// 1016.
	Format int
	// AltScroll is set if the wheel sends arrow keys: mode 1007 on the
	// alternate screen.
	AltScroll bool
	// Cols and Rows are the size of the terminal.
	Cols, Rows int

	// Paste is mode 2004 and Focus is mode 1004.
	Paste, Focus bool
}

// StateOf returns the current state of t. It changes with the output of the
// program, so take it anew for each event.
func StateOf(t Terminal) State {
	first := func(modes ...int) int {
		for _, m := range modes {
			if t.Mode(m) {
				return m
			}
		}
		return 0
	}
	s := State{
		CursorKeys: t.Mode(1), Keypad: t.Mode(66), Backarrow: t.Mode(67), NumLock: t.Mode(1035), AltEscape: t.Mode(1036),
		Newline: t.ANSIMode(20), ModifyOtherKeys: t.ModifyOtherKeys(), Kitty: t.KittyFlags(),
		Tracking: first(1003, 1002, 1000, 9), Format: first(1016, 1006, 1015, 1005),
		AltScroll: t.Mode(1007) && t.Alternate(),
		Paste:     t.Mode(2004), Focus: t.Mode(1004),
	}
	s.Cols, s.Rows = t.Size()
	return s
}

// Mods is a set of modifiers. The bits are those of the kitty protocol, of which
// xterm's are the first four.
type Mods uint8

const (
	Shift Mods = 1 << iota
	Alt
	Ctrl
	Super
	Hyper
	Meta
	CapsLock
	NumLock

	locks  = CapsLock | NumLock
	legacy = Shift | Alt | Ctrl | Super
)

// AppendFocus appends the message that the terminal gained or lost the focus.
func AppendFocus(dst []byte, gained bool, s State) []byte {
	switch {
	case !s.Focus:
		return dst
	case gained:
		return append(dst, "\x1b[I"...)
	}
	return append(dst, "\x1b[O"...)
}
