package screen

import (
	"fmt"

	"github.com/timzifer/pinax/parse"
	"github.com/timzifer/pinax/policy"
)

// rect is a rectangle of cells; bottom and right are not part of it.
type rect struct{ top, left, bottom, right int }

// rect reads four parameters from i on. In origin mode they count from the
// margins. What is outside is moved to the edge, as in xterm. ok is false if the
// corners are in the wrong order.
func (s *Screen) rect(q *parse.Sequence, i int) (r rect, ok bool) {
	top, left, bottom, right := 0, 0, s.rows, s.cols
	if s.modes.has(modeOrigin) {
		top, left, bottom, right = s.top, s.left, s.bottom+1, s.right+1
	}
	r.top = top + q.Param(i, 1) - 1
	r.left = left + q.Param(i+1, 1) - 1
	r.bottom = min(top+q.Param(i+2, MaxSize), bottom)
	r.right = min(left+q.Param(i+3, MaxSize), right)
	ok = q.Param(i, 1) <= q.Param(i+2, MaxSize) && q.Param(i+1, 1) <= q.Param(i+3, MaxSize)
	r.top, r.left = min(r.top, r.bottom-1), min(r.left, r.right-1)
	return r, ok
}

// after returns the parameters from i on as a sequence of their own.
func after(q *parse.Sequence, i int) *parse.Sequence {
	return &parse.Sequence{Params: q.Params[min(i, len(q.Params)):]}
}

func (s *Screen) eraseRect(q *parse.Sequence, selective bool) {
	r, ok := s.rect(q, 0)
	if !ok {
		return
	}
	for y := r.top; y < r.bottom; y++ {
		if selective && !s.g.iso { // it knows only the protection of DECSCA
			s.erase(y, r.left, r.right, true)
		} else {
			s.fill(&s.g.rows[y], r.left, r.right, s.blank())
		}
	}
}

func (s *Screen) fillRect(q *parse.Sequence) {
	c := q.Param(0, ' ')
	r, ok := s.rect(after(q, 1), 0)
	if !ok || c < 0x20 || (c >= 0x7F && c < 0xA0) || c > 0xFF {
		return
	}
	s.setPen()
	ch := s.g.sets.g[s.g.sets.gl].translate(rune(c))
	for y := r.top; y < r.bottom; y++ {
		s.fill(&s.g.rows[y], r.left, r.right, makeCell(uint32(ch), Narrow, s.penID))
	}
}

// copyRect is DECCRA.
func (s *Screen) copyRect(q *parse.Sequence) {
	from, ok := s.rect(q, 0)
	to, ok2 := s.rect(&parse.Sequence{Params: []uint16{uint16(q.Param(5, 1)), uint16(q.Param(6, 1))}}, 0)
	if !ok || !ok2 {
		return
	}
	h := min(from.bottom-from.top, to.bottom-to.top)
	w := min(from.right-from.left, to.right-to.left)
	b := s.blank()
	for i := range h {
		if to.top > from.top {
			i = h - 1 - i // rows that overlap are read before they change
		}
		src, dst := &s.g.rows[from.top+i], &s.g.rows[to.top+i]
		s.split(dst, to.left)
		s.split(dst, to.left+w)
		cells := dst.cells[to.left : to.left+w]
		copy(cells, src.cells[from.left:from.left+w])
		// A wide character that is only half inside is not copied.
		if cells[0].Wide() == WideTail {
			cells[0] = b
		}
		if last := &cells[w-1]; last.Wide() == WideHead {
			*last = b
		}
		s.shifted(dst, to.left, to.left+w)
	}
}

// attrRect is DECCARA, or DECRARA if reverse is set.
func (s *Screen) attrRect(q *parse.Sequence, reverse bool) {
	r, ok := s.rect(q, 0)
	if !ok {
		return
	}
	codes := after(q, 4).Params
	if len(codes) == 0 {
		codes = []uint16{0}
	}
	change := func(st Style) Style {
		for _, n := range codes {
			switch {
			case !reverse:
				if n == 0 || n == 1 || n == 4 || n == 5 || n == 7 || n == 8 || n >= 22 && n <= 28 {
					st.apply(n)
					if n == 4 {
						st.Underline = UnderlineSingle
					}
				}
			case n == 0:
				st.Attr ^= Bold | Blink | Inverse
				st.toggleUnderline()
			case n == 1:
				st.Attr ^= Bold
			case n == 4:
				st.toggleUnderline()
			case n == 5:
				st.Attr ^= Blink
			case n == 7:
				st.Attr ^= Inverse
			case n == 8:
				st.Attr ^= Invisible
			}
		}
		return st
	}
	for y := r.top; y < r.bottom; y++ {
		lo, hi := r.left, r.right
		if !s.rectExtent { // the text from the first to the last corner
			if y > r.top {
				lo = 0
			}
			if y < r.bottom-1 {
				hi = s.cols
			}
		}
		row := &s.g.rows[y]
		for x := lo; x < hi; x++ {
			if s.styles.full(1) {
				s.collect()
			}
			c := row.cells[x]
			row.cells[x] = makeCell(c.text, c.Wide(), s.styles.put(change(s.Style(c))))
		}
		row.damage(lo, hi)
	}
}

func (p *Style) toggleUnderline() {
	if p.Underline == UnderlineNone {
		p.Underline = UnderlineSingle
	} else {
		p.Underline = UnderlineNone
	}
}

// shiftColumns inserts n blank columns at column x within the margins, or
// deletes -n.
func (s *Screen) shiftColumns(x, n int) {
	if !s.inMargins() || s.g.y < s.top || s.g.y > s.bottom {
		return
	}
	oldX, oldY, pending := s.g.x, s.g.y, s.g.pending
	s.g.x = x
	for y := s.top; y <= s.bottom; y++ {
		s.g.y = y
		if n > 0 {
			s.insertBlanks(n)
		} else {
			s.deleteChars(-n)
		}
	}
	s.g.x, s.g.y, s.g.pending = oldX, oldY, pending
}

func (s *Screen) backIndex() {
	if s.g.x == s.left {
		s.shiftColumns(s.left, 1)
	} else if s.g.x > 0 {
		s.g.x--
	}
	s.g.pending = false
}

func (s *Screen) forwardIndex() {
	if s.g.x == s.right {
		s.shiftColumns(s.left, -1)
	} else if s.g.x < s.cols-1 {
		s.g.x++
	}
	s.g.pending = false
}

// checksum is DECRQCRA. The sum is over characters only, with empty cells as
// blanks.
func (s *Screen) checksum(q *parse.Sequence) {
	r, ok := s.rect(q, 2)
	if !s.allow(policy.ScreenReport, nil) {
		return
	}
	var sum uint16
	if ok {
		for y := r.top; y < r.bottom; y++ {
			for _, c := range s.g.rows[y].cells[r.left:r.right] {
				if c.Empty() {
					sum += ' '
					continue
				}
				s.buf = s.AppendText(s.buf[:0], c)
				for _, ch := range string(s.buf) {
					sum += uint16(ch)
				}
			}
		}
	}
	s.effect(&Effect{Kind: Reply, Data: fmt.Appendf(nil, "\x1bP%d!~%04X\x1b\\", q.Param(0, 0), -sum)})
}

// reportStyle is XTREPORTSGR: the attributes that all cells of a rectangle
// have in common.
func (s *Screen) reportStyle(q *parse.Sequence) {
	r, ok := s.rect(q, 0)
	if !ok || !s.allow(policy.ScreenReport, nil) {
		return
	}
	common := s.Style(s.g.rows[r.top].cells[r.left])
	for y := r.top; y < r.bottom; y++ {
		for _, c := range s.g.rows[y].cells[r.left:r.right] {
			st := s.Style(c)
			common.Attr &= st.Attr
			if st.Underline != common.Underline {
				common.Underline = UnderlineNone
			}
			if st.Fg != common.Fg {
				common.Fg = 0
			}
			if st.Bg != common.Bg {
				common.Bg = 0
			}
			if st.UnderlineColor != common.UnderlineColor {
				common.UnderlineColor = 0
			}
		}
	}
	s.effect(&Effect{Kind: Reply, Data: []byte("\x1b[" + common.sgr() + "m")})
}
