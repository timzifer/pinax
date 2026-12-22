package screen

import (
	"crypto/sha256"
	"encoding/binary"
)

const digestMagic = "pinax screen 1\n"

// Digest returns the SHA-256 hash of AppendVisible: a name for what the screen
// shows. Two screens that look the same have the same digest, whatever led to
// them.
func (s *Screen) Digest() [sha256.Size]byte {
	s.buf = s.AppendVisible(s.buf[:0])
	return sha256.Sum256(s.buf)
}

// AppendVisible appends a canonical encoding of what the screen shows to b: its
// size, text, styles, links, changed colours and the cursor. An empty cell and
// a blank are the same. Scrollback, modes, titles and the colours of the host
// are not part of it. docs/formats.md describes the bytes.
func (s *Screen) AppendVisible(b []byte) []byte {
	e := encoder{append(b, digestMagic...)}
	e.num(s.cols, s.rows)
	e.flag(s.modes.has(modeReverse))
	c := s.Cursor()
	e.flag(c.Visible)
	if c.Visible {
		e.num(c.X, c.Y, int(c.Shape))
		e.flag(c.Blink)
	}
	for _, v := range s.colors.val {
		e.b = binary.BigEndian.AppendUint32(e.b, uint32(v))
	}
	var last Style // without what cannot be seen
	uri := ""
	for y := range s.rows {
		for _, c := range s.Row(y) {
			kind := byte(c.Wide())
			st := s.styles.vals[c.style()]
			to := s.links.vals[st.link].uri
			st.link = 0
			st.Attr &^= Protected
			if st != last || to != uri {
				last, uri = st, to
				kind |= 4
			}
			e.b = append(e.b, kind)
			if kind&4 != 0 {
				for _, v := range []Color{st.Fg, st.Bg, st.UnderlineColor} {
					e.b = binary.BigEndian.AppendUint32(e.b, uint32(v))
				}
				e.num(int(st.Attr), int(st.Underline))
				e.str(uri)
			}
			if c.text == ' ' {
				c.text = 0
			}
			switch {
			case c.text == 0:
				e.num(0)
			case c.text&clusterBit != 0:
				e.str(s.clusters.vals[c.text&^clusterBit])
			default:
				at := len(e.b)
				e.b = s.AppendText(append(e.b, 0), c)
				e.b[at] = byte(len(e.b) - at - 1)
			}
		}
	}
	return e.b
}
