package screen

import (
	"unicode/utf8"

	"github.com/timzifer/pinax/uni"
)

const (
	textStyle  = 0xFE0E // variation selector for text
	emojiStyle = 0xFE0F
)

// combine adds a zero-width character to the one before the cursor. This is
// what happens without mode 2027.
func (s *Screen) combine(c rune) {
	g := s.g
	x := g.x
	if !g.pending || !s.modes.has(modeWrap) {
		x--
	}
	if x < 0 {
		return
	}
	if g.rows[g.y].cells[x].Wide() == WideTail {
		x--
	}
	if g.rows[g.y].cells[x].Empty() {
		return
	}
	if c == textStyle || c == emojiStyle {
		s.buf = s.AppendText(s.buf[:0], g.rows[g.y].cells[x])
		if first, _ := utf8.DecodeRune(s.buf); !uni.Emoji(first) {
			return
		}
	}
	s.extend(x, c)
}

// extend adds c to the text of the cell at column x of the cursor's row.
func (s *Screen) extend(x int, c rune) {
	if s.clusters.full(1) {
		s.collect()
	}
	r := &s.g.rows[s.g.y]
	cell := &r.cells[x]
	s.buf = s.AppendText(s.buf[:0], *cell)
	s.buf = utf8.AppendRune(s.buf, c)
	if len(s.buf) > s.opt.Budgets.ClusterBytes {
		return
	}
	i, ok := s.clusters.index[string(s.buf)] // does not allocate, unlike put
	if !ok {
		i = s.clusters.put(string(s.buf))
	}
	if i != 0 {
		cell.text = clusterBit | i
		r.damage(x, x+1)
	}
}

// join adds c to the cluster before the cursor if it belongs there by the rules
// of Unicode, for mode 2027. The cluster may become wide or narrow by that.
func (s *Screen) join(c rune) bool {
	g := s.g
	if g.x == 0 {
		return false
	}
	limit, wraps := s.limit(), s.modes.has(modeWrap)
	cells := g.rows[g.y].cells
	x := g.x - 1
	if wraps && g.pending || !wraps && g.x == limit-1 && !cells[g.x].Empty() {
		x = g.x
	}
	if cells[x].Wide() == WideTail {
		x--
	}
	if cells[x].Empty() {
		return false
	}

	s.buf = s.AppendText(s.buf[:0], cells[x])
	prev, n := utf8.DecodeRune(s.buf)
	var b uni.Boundary
	for rest := s.buf[n:]; len(rest) > 0; rest = rest[n:] {
		var next rune
		next, n = utf8.DecodeRune(rest)
		b.Joins(prev, next)
		prev = next
	}
	if !b.Joins(prev, c) {
		return false
	}

	wide := cells[x].Wide() == WideHead
	switch {
	case (c == emojiStyle || c == textStyle) && !uni.HasStyles(prev):
		return true // it means nothing here
	case c == textStyle:
		if wide {
			cells[x] = makeCell(cells[x].text, Narrow, cells[x].style())
			cells[x+1] = makeCell(0, Narrow, cells[x+1].style())
			g.rows[g.y].damage(x, x+2)
			g.x, g.pending = min(x+1, limit-1), false
		}
	case !wide && (c == emojiStyle || !uni.ZeroInCluster(c)) && limit-s.left > 1:
		if x == limit-1 && !wraps {
			return true
		}
		x = s.widen(x, limit)
	}
	s.extend(x, c)
	return true
}

// widen makes the character at column x wide and puts the cursor after it. If
// there is no room for it, it moves to the next line. It returns its column.
func (s *Screen) widen(x, limit int) int {
	s.setPen()
	g := s.g
	g.x, g.pending = x, false
	r := &g.rows[g.y]
	head := makeCell(r.cells[x].text, WideHead, r.cells[x].style())
	if x == limit-1 {
		w := Narrow
		if limit == s.cols {
			w = WideSpacer
		}
		s.fill(r, x, x+1, makeCell(0, w, s.penID))
		s.wrap()
		limit, x = s.limit(), g.x
		r = &g.rows[g.y]
		head = makeCell(head.text, WideHead, s.penID)
	}
	s.split(r, x)
	s.split(r, x+2)
	r.cells[x], r.cells[x+1] = head, makeCell(0, WideTail, s.penID)
	r.damage(x, x+2)
	s.advance(2, limit)
	return x
}
