package screen

import (
	"slices"

	"github.com/timzifer/pinax/uni"
)

// blank is the cell that erasing leaves: no text, on the pen's background.
func (s *Screen) blank() Cell {
	s.setPen()
	return makeCell(0, Narrow, s.blankID)
}

// split clears a wide character that lies on both sides of column x, so that
// the cells from x on can change without leaving half of it.
func (s *Screen) split(r *row, x int) {
	if x <= 0 || x >= s.cols || r.cells[x].Wide() != WideTail {
		return
	}
	r.cells[x-1], r.cells[x] = s.blank(), s.blank()
	r.damage(x-1, x+1)
}

// cut is split for moving rows: the halves keep their style.
func (s *Screen) cut(r *row, x int) {
	if x <= 0 || x >= s.cols || r.cells[x].Wide() != WideTail {
		return
	}
	for i := x - 1; i <= x; i++ {
		r.cells[i] = makeCell(0, Narrow, r.cells[i].style())
	}
	r.damage(x-1, x+1)
}

// fill writes c to columns lo to hi-1.
func (s *Screen) fill(r *row, lo, hi int, c Cell) {
	s.split(r, lo)
	s.split(r, hi)
	paint(r.cells[lo:hi], c)
	r.damage(lo, hi)
}

// paint sets all cells to c.
func paint(cells []Cell, c Cell) {
	if c == (Cell{}) {
		clear(cells)
		return
	}
	for i := range cells {
		cells[i] = c
	}
}

// erase clears columns lo to hi-1 of row y. With selective set, or after SPA,
// protected cells stay.
func (s *Screen) erase(y, lo, hi int, selective bool) {
	r := &s.g.rows[y]
	if r.cells[lo].Wide() == WideTail {
		lo--
	}
	if hi < s.cols && r.cells[hi].Wide() == WideTail {
		hi++
	}
	if !selective && !s.g.iso {
		s.fill(r, lo, hi, s.blank())
		return
	}
	b := s.blank()
	for x := lo; x < hi; x++ {
		if s.Style(r.cells[x]).Attr&Protected == 0 {
			r.cells[x] = b
		}
	}
	r.damage(lo, hi)
}

func (s *Screen) limit() int {
	if s.g.x > s.right {
		return s.cols
	}
	return s.right + 1
}

// wrap moves to the start of the next line and marks the line as going on.
func (s *Screen) wrap() {
	if s.g.x == s.cols-1 {
		s.g.rows[s.g.y].wrapped = true
	}
	s.index()
	s.g.x = s.left
}

// advance moves the cursor right by n cells just written.
func (s *Screen) advance(n, limit int) {
	s.g.x += n
	if s.g.x >= limit {
		s.g.x = limit - 1
		s.g.pending = true
	}
}

// text prints a run of ASCII.
func (s *Screen) text(run []byte) {
	g := s.g
	if g.sets.single != 0 || g.sets.g[g.sets.gl] != ascii || s.modes.has(modeInsert) {
		for _, c := range run {
			s.print(rune(c))
		}
		return
	}
	s.setPen()
	meta := s.penID
	s.last = rune(run[len(run)-1])
	wraps := s.modes.has(modeWrap)
	for len(run) > 0 {
		if g.pending {
			g.pending = false
			if wraps {
				s.wrap()
			}
		}
		limit := s.limit()
		n := min(len(run), limit-g.x)
		r := &g.rows[g.y]
		s.split(r, g.x)
		s.split(r, g.x+n)
		cells := r.cells[g.x : g.x+n]
		for i, c := range run[:n] {
			cells[i] = Cell{uint32(c), meta}
		}
		r.damage(g.x, g.x+n)
		run = run[n:]
		s.advance(n, limit)
	}
}

// unwrap ends the logical line in row y.
func (s *Screen) unwrap(y int) {
	r := &s.g.rows[y]
	r.wrapped = false
	last := &r.cells[s.cols-1]
	if last.Wide() != WideSpacer {
		return
	}
	if y+1 < s.rows && s.g.rows[y+1].cells[0].Wide() == WideHead {
		s.fill(r, s.cols-1, s.cols, s.blank())
		return
	}
	// The wide character is gone, so this has been an ordinary cell for long.
	*last = makeCell(0, Narrow, last.style())
	r.damage(s.cols-1, s.cols)
}

// unspace clears the spacer at the end of row y-1 if the wide character that
// did not fit there is about to go at column x of row y. It stays a spacer, so
// that a reflow does not put a space into the text.
func (s *Screen) unspace(y, x int) {
	if y == 0 || x > 1 || s.g.rows[y].cells[0].Wide() != WideHead {
		return
	}
	r := &s.g.rows[y-1]
	if r.cells[s.cols-1].Wide() == WideSpacer {
		s.fill(r, s.cols-1, s.cols, makeCell(0, WideSpacer, s.blank().style()))
	}
}

// simpleWidth returns the width of characters that never join the one before them,
// unless that is a prepended mark, and are neither pictures nor consonants of a
// script with conjuncts. It returns 0 for characters it does not know as such.
func simpleWidth(c rune) int {
	switch {
	case c >= 0x4E00 && c <= 0x9FFF, c >= 0x3041 && c <= 0x3096, c >= 0x30A1 && c <= 0x30FF,
		c >= 0x3000 && c <= 0x3029, c >= 0x3400 && c <= 0x4DBF, c >= 0xFF01 && c <= 0xFF60:
		return 2
	case c >= 0x2500 && c <= 0x259F, c >= 0x2800 && c <= 0x28FF, c >= 0xC0 && c <= 0x2FF, c >= 0x400 && c <= 0x482:
		return 1
	}
	return 0
}

// runes prints characters from U+00A0 up. It does the same as print for each of
// them, but writes simple ones of one width together.
func (s *Screen) runes(run []rune) {
	g := s.g
	clusters, wraps, insert := s.modes.has(modeClusters), s.modes.has(modeWrap), s.modes.has(modeInsert)
	joins := clusters // whether the next character may belong to the one before
	for len(run) > 0 {
		width := simpleWidth(run[0])
		limit := s.limit()
		if width == 0 || joins || insert || g.pending || g.sets.single != 0 || limit-g.x < width {
			printed := s.print(run[0])
			// Without wrapping, join may look at what is under the cursor.
			joins = clusters && (width == 0 || !printed || !wraps)
			run = run[1:]
			continue
		}
		n, most := 1, min(len(run), (limit-g.x)/width)
		for n < most && simpleWidth(run[n]) == width {
			n++
		}
		s.setPen()
		r := &g.rows[g.y]
		end := g.x + n*width
		s.split(r, g.x)
		s.split(r, end)
		cells := r.cells[g.x:end]
		if width == 2 {
			tail := makeCell(0, WideTail, s.penID)
			for i, c := range run[:n] {
				pair := cells[2*i : 2*i+2]
				pair[0], pair[1] = makeCell(uint32(c), WideHead, s.penID), tail
			}
		} else {
			for i, c := range run[:n] {
				cells[i] = makeCell(uint32(c), Narrow, s.penID)
			}
		}
		r.damage(g.x, end)
		s.last = run[n-1]
		run = run[n:]
		s.advance(n*width, limit)
	}
}

// print writes one character at the cursor. It reports whether the character got
// a cell of its own, and not a part in the one before or none at all.
func (s *Screen) print(c rune) bool {
	g := s.g
	set := g.sets.g[g.sets.gl]
	if g.sets.single != 0 {
		set = g.sets.g[g.sets.single]
		g.sets.single = 0
	}
	width := 1
	if c > 0xFF {
		clusters := s.modes.has(modeClusters)
		if clusters && s.join(c) {
			return false
		}
		width = uni.Width(c)
		if width == 0 {
			if !clusters {
				s.combine(c)
			}
			return false
		}
	}
	s.last = c
	if g.pending {
		g.pending = false
		if s.modes.has(modeWrap) {
			s.wrap()
		}
	}
	if s.modes.has(modeInsert) && g.x+width < s.cols {
		s.insertBlanks(width)
	}
	limit := s.limit()
	if width == 2 {
		if limit-s.left < 2 {
			s.setPen()
			s.fill(&g.rows[g.y], g.x, g.x+1, makeCell(0, Narrow, s.penID))
			s.advance(1, limit)
			return false
		}
		if g.x == limit-1 {
			if !s.modes.has(modeWrap) {
				return false
			}
			s.setPen()
			w := Narrow
			if limit == s.cols {
				w = WideSpacer
			}
			s.fill(&g.rows[g.y], g.x, g.x+1, makeCell(0, w, s.penID))
			s.wrap()
			limit = s.limit()
		}
	}
	s.setPen()
	r := &g.rows[g.y]
	s.split(r, g.x)
	s.split(r, g.x+width)
	r.damage(g.x, g.x+width)
	if width == 2 {
		r.cells[g.x] = makeCell(uint32(c), WideHead, s.penID)
		r.cells[g.x+1] = makeCell(0, WideTail, s.penID)
	} else {
		r.cells[g.x] = makeCell(uint32(set.translate(c)), Narrow, s.penID)
	}
	s.advance(width, limit)
	return true
}

func (c charset) translate(r rune) rune {
	switch {
	case c == drawing && r >= 0x5F && r <= 0x7E:
		return drawingSet[r-0x5F]
	case c == british && r == '#':
		return '£'
	}
	return r
}

// drawingSet is DEC Special Graphics from 0x5F to 0x7E.
var drawingSet = [32]rune{
	' ', '◆', '▒', '␉', '␌', '␍', '␊', '°', '±', '␤', '␋', '┘', '┐', '┌', '└', '┼',
	'⎺', '⎻', '─', '⎼', '⎽', '├', '┤', '┴', '┬', '│', '≤', '≥', 'π', '≠', '£', '·',
}

// scroll moves rows top to bottom up by n, or down by -n, between the left and
// right margins, and blanks the rows that become free. Moved lines keep their
// wrap marks only if keep is set, that is, if text flows on at the bottom.
func (s *Screen) scroll(top, bottom, n int, keep bool) {
	height := bottom - top + 1
	n = clamp(n, -height, height)
	if n == 0 {
		return
	}
	if len(s.g.places) > 0 {
		s.scrollImages(top, bottom, n, n > 0 && keep && top == 0 && s.g == &s.primary && s.left == 0 && s.right == s.cols-1)
	}
	s.scrollRows(top, bottom, n, keep)
}

// scrollRows is scroll without the images, which stay when lines are inserted or
// deleted, as in kitty and Ghostty.
func (s *Screen) scrollRows(top, bottom, n int, keep bool) {
	height := bottom - top + 1
	n = clamp(n, -height, height)
	if n == 0 {
		return
	}
	if len(s.g.places) > 0 {
		s.damageAll()
	}
	b := s.blank()
	rows := s.g.rows[top : bottom+1]
	if s.left == 0 && s.right == s.cols-1 {
		if n > 0 && keep && top == 0 && s.g == &s.primary {
			s.save(n)
		}
		if n > 0 && keep && height == s.rows {
			for range n {
				r := s.g.turn()
				paint(r.cells, b)
				r.wrapped = false
			}
			s.g.moved = true
			return
		}
		k := n
		if n < 0 {
			k += height
		}
		if n == 1 {
			first := rows[0]
			copy(rows, rows[1:])
			rows[height-1] = first
		} else if n == -1 {
			last := rows[height-1]
			copy(rows[1:], rows)
			rows[0] = last
		} else if k != height {
			// Rotate by reversing, which needs no memory.
			slices.Reverse(rows[:k])
			slices.Reverse(rows[k:])
			slices.Reverse(rows)
		}
		free := rows[height-max(n, 0):]
		if n < 0 {
			free = rows[:-n]
		}
		for i := range free {
			paint(free[i].cells, b)
			free[i].wrapped = false
		}
		for i := range rows {
			r := &rows[i]
			r.lo, r.hi = 0, s.cols
			if !keep {
				r.wrapped = false
				s.shifted(r, s.cols-1, s.cols)
			}
		}
		return
	}
	lo, hi := s.left, s.right+1
	for i := range rows {
		s.cut(&rows[i], lo)
		s.cut(&rows[i], hi)
		rows[i].damage(lo, hi)
		if lo < 2 || hi == s.cols {
			s.shifted(&rows[i], s.cols-1, s.cols)
		}
	}
	if n > 0 {
		for i := range height - n {
			copy(rows[i].cells[lo:hi], rows[i+n].cells[lo:hi])
		}
	} else {
		for i := height - 1; i >= -n; i-- {
			copy(rows[i].cells[lo:hi], rows[i+n].cells[lo:hi])
		}
	}
	free := rows[height-max(n, 0):]
	if n < 0 {
		free = rows[:-n]
	}
	for i := range free {
		s.fill(&free[i], lo, hi, b)
	}
}

// turn makes the first row the last one, and returns it.
func (g *grid) turn() *row {
	n := len(g.rows)
	if cap(g.rows) == n {
		if len(g.ring) < 2*n {
			g.ring = make([]row, n+max(n, 64))
		}
		copy(g.ring, g.rows)
		g.rows = g.ring[:n]
	}
	g.rows = append(g.rows, g.rows[0])[1:]
	return &g.rows[n-1]
}

func (s *Screen) inMargins() bool { return s.g.x >= s.left && s.g.x <= s.right }

// index moves down one line and scrolls at the bottom margin.
func (s *Screen) index() {
	g := s.g
	g.pending = false
	switch {
	case g.y == s.bottom:
		if s.inMargins() {
			s.scroll(s.top, s.bottom, 1, s.left == 0 && s.right == s.cols-1)
		}
	case g.y < s.rows-1:
		g.y++
	}
}

func (s *Screen) reverseIndex() {
	if s.g.y == s.top && s.inMargins() {
		s.scroll(s.top, s.bottom, -1, false)
		return
	}
	s.up(1)
}

func (s *Screen) lineFeed() {
	s.index()
	if s.modes.has(modeNewline) {
		s.carriageReturn()
	}
}

func (s *Screen) carriageReturn() {
	s.g.pending = false
	if s.modes.has(modeOrigin) || s.g.x >= s.left {
		s.g.x = s.left
	} else {
		s.g.x = 0
	}
}

func (s *Screen) up(n int) {
	top := 0
	if s.g.y >= s.top {
		top = s.top
	}
	s.g.y = max(s.g.y-n, top)
	s.g.pending = false
}

func (s *Screen) down(n int) {
	bottom := s.rows - 1
	if s.g.y <= s.bottom {
		bottom = s.bottom
	}
	s.g.y = min(s.g.y+n, bottom)
	s.g.pending = false
}

func (s *Screen) forward(n int) {
	right := s.cols - 1
	if s.g.x <= s.right {
		right = s.right
	}
	s.g.x = min(s.g.x+n, right)
	s.g.pending = false
}

func (s *Screen) backward(n int) {
	g := s.g
	left := 0
	if g.x >= s.left {
		left = s.left
	}
	ext := s.modes.has(modeReverseWrapExt)
	if !s.modes.has(modeWrap) || (!ext && !s.modes.has(modeReverseWrap)) {
		g.x = max(g.x-n, left)
		g.pending = false
		return
	}
	if g.pending {
		g.pending = false
		n--
	}
	if g.x == left && !ext && g.y <= s.top {
		g.y = s.top
		return
	}
	// A count beyond the whole screen ends where it would after full rounds.
	if size, round := s.cols*s.rows, (s.right-left+1)*(s.bottom-s.top+1); n > 2*size {
		n = size + (n-size)%round
	}
	for n > 0 {
		k := min(n, g.x-left)
		g.x -= k
		n -= k
		if n == 0 {
			return
		}
		switch {
		case g.y == s.top:
			if !ext {
				return
			}
			g.y = s.bottom
		case g.y == 0:
			return
		default:
			if !ext && !g.rows[g.y-1].wrapped {
				return
			}
			g.y--
		}
		g.x = s.right
		n--
	}
}

// moveTo is CUP: row and column count from 1, from the margins in origin mode.
func (s *Screen) moveTo(y, x int) {
	y, x = max(y, 1)-1, max(x, 1)-1
	if s.modes.has(modeOrigin) {
		y, x = min(y+s.top, s.bottom), min(x+s.left, s.right)
	}
	s.g.y, s.g.x = min(y, s.rows-1), min(x, s.cols-1)
	s.g.pending = false
}

// position returns the cursor as moveTo takes it.
func (s *Screen) position() (y, x int) {
	if s.modes.has(modeOrigin) {
		return max(s.g.y-s.top, 0) + 1, max(s.g.x-s.left, 0) + 1
	}
	return s.g.y + 1, s.g.x + 1
}

func (s *Screen) tab(n int) {
	for ; n > 0 && s.g.x < s.right; n-- {
		s.g.x++
		for s.g.x < s.right && !s.tabs[s.g.x] {
			s.g.x++
		}
	}
}

func (s *Screen) backTab(n int) {
	left := 0
	if s.modes.has(modeOrigin) {
		left = s.left
	}
	for ; n > 0 && s.g.x > left; n-- {
		s.g.x--
		for s.g.x > left && !s.tabs[s.g.x] {
			s.g.x--
		}
	}
}

func (s *Screen) insertLines(n int) {
	if s.g.y < s.top || s.g.y > s.bottom || !s.inMargins() {
		return
	}
	s.scrollRows(s.g.y, s.bottom, -n, false)
	s.g.x, s.g.pending = s.left, false
}

func (s *Screen) deleteLines(n int) {
	if s.g.y < s.top || s.g.y > s.bottom || !s.inMargins() {
		return
	}
	s.scrollRows(s.g.y, s.bottom, n, false)
	s.g.x, s.g.pending = s.left, false
}

func (s *Screen) insertBlanks(n int) {
	s.g.pending = false
	if !s.inMargins() {
		return
	}
	r := &s.g.rows[s.g.y]
	lo, hi := s.g.x, s.right+1
	n = min(n, hi-lo)
	s.split(r, lo)
	s.split(r, hi)
	s.split(r, hi-n)
	copy(r.cells[lo+n:hi], r.cells[lo:hi-n])
	b := s.blank()
	for i := lo; i < lo+n; i++ {
		r.cells[i] = b
	}
	s.shifted(r, lo, hi)
}

func (s *Screen) deleteChars(n int) {
	if !s.inMargins() {
		return // a pending wrap stays, unlike with ICH
	}
	s.g.pending = false
	r := &s.g.rows[s.g.y]
	lo, hi := s.g.x, s.right+1
	n = min(n, hi-lo)
	s.unwrap(s.g.y)
	s.unspace(s.g.y, lo)
	s.split(r, lo)
	s.split(r, lo+n)
	s.split(r, hi)
	copy(r.cells[lo:hi-n], r.cells[lo+n:hi])
	b := s.blank()
	for i := hi - n; i < hi; i++ {
		r.cells[i] = b
	}
	s.shifted(r, lo, hi)
}

// shifted finishes a move of cells within a row. A spacer has no meaning away
// from the last column.
func (s *Screen) shifted(r *row, lo, hi int) {
	for i := lo; i < hi; i++ {
		if c := r.cells[i]; c.Wide() == WideSpacer {
			r.cells[i] = makeCell(0, Narrow, c.style())
		}
	}
	r.damage(lo, hi)
}

func (s *Screen) eraseChars(n int) {
	s.g.pending = false
	s.unwrap(s.g.y)
	r, hi := &s.g.rows[s.g.y], min(s.g.x+n, s.cols)
	s.unspace(s.g.y, s.g.x)
	if hi < s.cols && r.cells[hi].Wide() == WideTail {
		hi++
	}
	s.split(r, s.g.x) // even if it is protected
	s.split(r, hi)
	s.erase(s.g.y, s.g.x, hi, false)
}

func (s *Screen) eraseLine(how int, selective bool) {
	switch how {
	case 0:
		s.erase(s.g.y, s.g.x, s.cols, selective)
		s.unwrap(s.g.y)
	case 1:
		s.erase(s.g.y, 0, s.g.x+1, selective)
	case 2:
		s.erase(s.g.y, 0, s.cols, selective)
		s.unwrap(s.g.y)
	default:
		return
	}
	s.g.pending = false
}

func (s *Screen) eraseDisplay(how int, selective bool) {
	lo, hi := 0, s.rows
	switch how {
	case 0:
		s.eraseLine(0, selective)
		lo = s.g.y + 1
	case 1:
		s.eraseLine(1, selective)
		hi = s.g.y
	case 2:
	case 3:
		s.hist.clear()
		s.pruneImages()
		return
	case 22: // kitty: clear, but keep the text in the scrollback
		n := s.rows
		for n > 0 && !hasText(s.g.rows[n-1].cells) && !s.covered(s.g, n-1) {
			n--
		}
		if s.g == &s.primary {
			s.save(n)
		}
	default:
		return
	}
	if !selective {
		switch how {
		case 0:
			s.eraseMarks(s.g.y, s.g.x)
		case 2, 22:
			s.eraseMarks(0, -1)
			s.eraseImages()
		}
	}
	for y := lo; y < hi; y++ {
		s.erase(y, 0, s.cols, selective)
		if !selective && !s.g.iso {
			s.g.rows[y].wrapped = false
		}
	}
	s.g.pending = false
}

// align is DECALN.
func (s *Screen) align() {
	s.resetMargins()
	s.modes.set(modeOrigin, false)
	s.moveTo(1, 1)
	for y := range s.g.rows {
		s.fill(&s.g.rows[y], 0, s.cols, makeCell('E', Narrow, 0))
		s.g.rows[y].wrapped = false
	}
}
