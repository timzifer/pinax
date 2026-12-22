package screen

// modeSet is a set of modes, by their index in modeList.
type modeSet uint64

type mode uint8

const (
	modeKeyboardLock mode = iota
	modeInsert
	modeSendReceive
	modeNewline
	modeCursorKeys
	mode132
	modeSlowScroll
	modeReverse
	modeOrigin
	modeWrap
	modeRepeatKeys
	modeMouseX10
	modeCursorBlink
	modeCursorVisible
	modeAllow132
	modeReverseWrap
	modeAlt47
	modeKeypad
	modeBackarrow
	modeMargins
	modeMouse
	modeMouseButton
	modeMouseAny
	modeFocus
	modeMouseUTF8
	modeMouseSGR
	modeAltScroll
	modeMouseURXVT
	modeMousePixels
	modeReverseWrapExt
	modeAlt1047
	modeSaveCursor
	modeAlt1049
	modePaste
	modeSync
	modeClusters
	modeInBandSize
	modeNumLock
	modeAltEscape
	numModes
)

// modeList gives the number of each mode; ANSI modes are negative.
var modeList = [numModes]int{
	-2, -4, -12, -20,
	1, 3, 4, 5, 6, 7, 8, 9, 12, 25, 40, 45, 47, 66, 67, 69,
	1000, 1002, 1003, 1004, 1005, 1006, 1007, 1015, 1016, 1045, 1047, 1048, 1049,
	2004, 2026, 2027, 2048, 1035, 1036,
}

const defaultModes = 1<<modeSendReceive | 1<<modeWrap | 1<<modeCursorVisible | 1<<modeRepeatKeys | 1<<modeAltScroll |
	1<<modeNumLock | 1<<modeAltEscape

func (m modeSet) has(i mode) bool { return m>>i&1 != 0 }

func (m *modeSet) set(i mode, on bool) {
	*m &^= 1 << i
	if on {
		*m |= 1 << i
	}
}

func findMode(n int, ansi bool) (mode, bool) {
	if ansi {
		n = -n
	}
	for i, v := range modeList {
		if v == n && n != 0 {
			return mode(i), true
		}
	}
	return 0, false
}

// Mode reports whether the DEC private mode n is on.
func (s *Screen) Mode(n int) bool {
	m, ok := findMode(n, false)
	return ok && s.modes.has(m)
}

// ANSIMode reports whether the ANSI mode n is on.
func (s *Screen) ANSIMode(n int) bool {
	m, ok := findMode(n, true)
	return ok && s.modes.has(m)
}

func (s *Screen) setMode(m mode, on bool) {
	s.modes.set(m, on)
	switch m {
	case modeOrigin:
		s.moveTo(1, 1)
	case modeMargins:
		if !on {
			s.left, s.right = 0, s.cols-1
		}
	case modeReverse:
		s.damageAll()
	case modeCursorBlink:
		s.blink = on
	case mode132:
		if !s.modes.has(modeAllow132) {
			s.modes.set(mode132, false)
			return
		}
		// The host owns the size, so only the side effects take place.
		s.resetMargins()
		s.eraseDisplay(2, false)
		s.moveTo(1, 1)
	case modeAlt47:
		s.switchTo(on, false)
	case modeAlt1047:
		if !on && s.Alternate() {
			s.eraseDisplay(2, false)
		}
		s.switchTo(on, false)
	case modeSaveCursor:
		if on {
			s.saveCursor()
		} else {
			s.restoreCursor()
		}
	case modeAlt1049:
		if on {
			s.saveCursor()
			s.switchTo(true, true)
		} else {
			s.switchTo(false, false)
			s.restoreCursor()
		}
	case modeMouseX10, modeMouse, modeMouseButton, modeMouseAny:
		// Turning off any of them turns off all, as in xterm; for the formats
		// below only the one that is on counts.
		for _, o := range []mode{modeMouseX10, modeMouse, modeMouseButton, modeMouseAny} {
			s.modes.set(o, on && o == m)
		}
	case modeMouseUTF8, modeMouseSGR, modeMouseURXVT, modeMousePixels:
		s.exclusive(m, on, modeMouseUTF8, modeMouseSGR, modeMouseURXVT, modeMousePixels)
	case modeInBandSize:
		if on {
			s.reportSize(48)
		}
	}
}

// exclusive turns off the other modes of a group when one is turned on.
func (s *Screen) exclusive(m mode, on bool, group ...mode) {
	for _, o := range group {
		if on && o != m {
			s.modes.set(o, false)
		}
	}
}

// switchTo selects a screen, and clears it if erase is set. The cursor and pen
// move along first, so that the screen is cleared in the current background, as
// in xterm.
func (s *Screen) switchTo(alt, erase bool) {
	to := &s.primary
	if alt {
		to = &s.alternate
	}
	from := s.g
	if from != to {
		to.x, to.y, to.pending = from.x, from.y, from.pending
		to.pen, to.sets = from.pen, from.sets
		from.pen.link, to.pen.link = 0, 0
		s.g = to
		s.penOK = false
		s.damageAll()
	}
	if erase {
		pending := to.pending && from != to
		s.eraseDisplay(2, false)
		to.pending = pending
	}
}

func (s *Screen) saveCursor() {
	g := s.g
	g.saved = savedCursor{true, g.x, g.y, g.pending, s.modes.has(modeOrigin), g.pen, g.sets}
}

func (s *Screen) restoreCursor() {
	g := s.g
	v := g.saved
	g.x, g.y, g.pending = min(v.x, s.cols-1), min(v.y, s.rows-1), v.pending
	link := g.pen.link // not part of what DECSC saves, as in Ghostty
	g.pen, g.sets = v.pen, v.sets
	g.pen.link = link
	s.modes.set(modeOrigin, v.origin)
	s.penOK = false
}

// softReset is DECSTR.
func (s *Screen) softReset() {
	for _, m := range []mode{
		modeCursorVisible, modeInsert, modeOrigin, modeWrap, modeReverseWrap, modeReverseWrapExt,
		modeKeyboardLock, modeCursorKeys, modeKeypad, modeMargins,
	} {
		s.modes.set(m, modeSet(defaultModes).has(m))
	}
	s.resetMargins()
	s.g.pen = Style{link: s.g.pen.link}
	s.g.iso = false
	s.g.sets = charsets{}
	s.g.saved = savedCursor{}
	s.penOK = false
	s.modifyKeys = 0
	s.rectExtent = false
	s.shape, s.blink = CursorDefault, false
}
