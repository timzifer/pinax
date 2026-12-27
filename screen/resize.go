package screen

import (
	"cmp"
	"slices"
)

// Resize changes the size, as in Ghostty. On the primary screen, lines that
// were wrapped are wrapped anew, unless the program has turned wrapping off.
// Rows that no longer fit go to the scrollback, and come back from there if the
// cursor is at the bottom.
func (s *Screen) Resize(cols, rows int) {
	cols, rows = clamp(cols, 1, MaxSize), clamp(rows, 1, MaxSize)
	s.modes.set(modeSync, false)
	if cols == s.cols && rows == s.rows {
		return
	}
	// Between the steps a cursor may be above the screen, in the scrollback.
	y := s.primary.y
	pull := y == s.rows-1
	if s.modes.has(modeWrap) {
		if cols >= s.cols {
			s.reflow(cols, y)
			s.setRows(&s.primary, rows, pull)
		} else {
			s.setRows(&s.primary, rows, pull)
			s.reflow(cols, y)
		}
	} else {
		s.setCols(&s.primary, cols)
		s.setRows(&s.primary, rows, pull)
	}
	s.setCols(&s.alternate, cols)
	s.setRows(&s.alternate, rows, false)
	for _, g := range []*grid{&s.primary, &s.alternate} {
		if g.y < 0 {
			g.x, g.y = 0, 0
		}
		if g.saved.y < 0 {
			g.saved.x, g.saved.y = 0, 0
			g.saved.pending = g.saved.pending && g == &s.alternate // as Ghostty
		}
		g.pending, g.x = settle(g.pending, g.x, cols)
		g.saved.pending, g.saved.x = settle(g.saved.pending, g.saved.x, cols)
	}
	if cols != s.cols {
		tabs := make([]bool, cols)
		for i := copy(tabs, s.tabs); i < cols; i++ {
			tabs[i] = i%8 == 0
		}
		s.tabs = tabs
	}
	s.cols, s.rows = cols, rows
	s.resetMargins()
	s.damageAll()
	if s.modes.has(modeInBandSize) {
		s.reportSize(48)
	}
}

// settle turns a pending wrap away from the last column into an ordinary
// position after the character.
func settle(pending bool, x, cols int) (bool, int) {
	if pending && x < cols-1 {
		return false, x + 1
	}
	return pending, min(x, cols-1)
}

// setCols cuts or pads the rows of g.
func (s *Screen) setCols(g *grid, cols int) {
	old := len(g.rows[0].cells)
	if cols == old {
		return
	}
	rows := makeRows(cols, len(g.rows))
	for i := range rows {
		cells := rows[i].cells
		copy(cells, g.rows[i].cells)
		rows[i].wrapped = g.rows[i].wrapped
		if cols < old && cells[cols-1].Wide() == WideHead {
			cells[cols-1] = Cell{}
		}
		if cols > old {
			s.shifted(&rows[i], old-1, old)
		}
	}
	g.rows = rows
	g.x, g.saved.x = min(g.x, cols-1), min(g.saved.x, cols-1)
}

// unseen reports whether nothing is to be seen of c.
func (s *Screen) unseen(c Cell) bool {
	return c.text == 0 && c.Wide() == Narrow && (c.style() == 0 || s.Style(c).Bg == (Style{}).Bg)
}

func hasText(cells []Cell) bool {
	for _, c := range cells {
		if !c.Empty() {
			return true
		}
	}
	return false
}

// setRows changes the number of rows of g. With pull, rows come back from the
// scrollback.
func (s *Screen) setRows(g *grid, n int, pullRows bool) {
	old := len(g.rows)
	if n == old {
		return
	}
	cols := len(g.rows[0].cells)
	rows := makeRows(cols, n)
	if n < old {
		// Empty rows at the bottom go first, then rows at the top.
		end := old
		for end > n && end-1 != g.y && !(g.saved.set && end-1 == g.saved.y) && !hasText(g.rows[end-1].cells) && !s.covered(g, end-1) {
			end--
		}
		top := end - n
		if g == &s.primary {
			s.save(top)
			s.marks = s.marks[:marksUpTo(s.marks, Pos{s.hist.end() + n - 1, MaxSize})]
		}
		for i := range rows {
			copy(rows[i].cells, g.rows[top+i].cells)
			rows[i].wrapped = g.rows[top+i].wrapped
		}
		g.move(-top)
		if g == &s.alternate && len(g.places) > 0 {
			for i := range g.places {
				p := &g.places[i]
				p.row -= top
				p.top = max(p.top, -p.row)
			}
			g.unplace(func(p *placement) bool { return !p.virtual && (p.top >= p.bottom || p.row+p.top >= n) })
		}
	} else {
		pull := 0
		if pullRows {
			pull = min(n-old, s.hist.len())
		}
		for i := pull - 1; i >= 0; i-- {
			rows[i].wrapped = s.hist.pop(rows[i].cells)
		}
		for i := range old {
			copy(rows[pull+i].cells, g.rows[i].cells)
			rows[pull+i].wrapped = g.rows[i].wrapped
		}
		g.move(pull)
	}
	g.rows = rows
}

// move shifts the cursors by n rows. They may end up above the screen.
func (g *grid) move(n int) {
	g.y += n
	if g.saved.set {
		g.saved.y += n
	}
}

// A mark follows a position through a reflow.
type mark struct{ y, x int }

// flow writes cells into rows of a new width.
type flow struct {
	to    history
	cells []Cell
	x     int
	full  bool // the next cell starts a new row of the same line
	lines int  // line ends that are due before the next cell
}

func (f *flow) next(wrapped bool) {
	f.to.push(f.cells, wrapped)
	clear(f.cells)
	f.x, f.full = 0, false
}

func (f *flow) put(c Cell) {
	if f.full {
		f.next(true)
	}
	f.cells[f.x] = c
	if f.x++; f.x == len(f.cells) {
		f.x, f.full = f.x-1, true
	}
}

// copy is put for as many of the cells as fit into the row and need no care, and
// returns their number. It may be 0.
func (f *flow) copy(cells []Cell) int {
	if len(f.cells) == 1 || len(cells) == 0 || cells[0].Wide() == WideSpacer {
		return 0
	}
	if f.full {
		f.next(true)
	}
	to := f.cells[f.x:]
	n := min(len(cells), len(to))
	for i, c := range cells[:n] {
		if c.Wide() == WideSpacer {
			n = i
			break
		}
	}
	if n == len(to) && cells[n-1].Wide() == WideHead {
		n-- // its other half does not fit
	}
	copy(to, cells[:n])
	if f.x += n; f.x == len(f.cells) {
		f.x, f.full = f.x-1, true
	}
	return n
}

// reflow wraps the lines of the primary screen and the scrollback to a new
// width. As in Ghostty, as many rows stay free below the cursor as there would
// be if it was in row y.
func (s *Screen) reflow(cols, y int) {
	g := &s.primary
	if cols == len(g.rows[0].cells) {
		return
	}
	rows, held := len(g.rows), s.hist.len()
	// The new screen is taken from the end of the new scrollback, so there has
	// to be room for both.
	f := flow{cells: make([]Cell, cols)}
	f.to.init(s.opt.Budgets.Scrollback, cols)
	max0 := f.to.max
	f.to.max += (rows*cols+f.to.size-1)/f.to.size + rows*rowShare/f.to.size + 2

	marks := [2]mark{{max(held+g.y, 0), g.x}, {max(held+g.saved.y, 0), g.saved.x}}
	if !g.saved.set {
		marks[1].y = -1
	}
	remaining := max(rows-1-y, 0)
	wraps := 0 // rows from the top of the screen to the cursor that continue a line
	before := false
	shell, base := s.markImages(), s.hist.base
	followed := shell
	shell = follow(shell, base-1, MaxSize, Pos{})
	for y := range held + rows {
		var cells []Cell
		var wrapped bool
		if y < held {
			cells, wrapped = s.hist.row(y)
		} else {
			cells, wrapped = g.rows[y-held].cells, g.rows[y-held].wrapped
		}
		n := len(cells)
		if wrapped {
			n = max(n, len(g.rows[0].cells)) // the scrollback leaves out empty cells
		} else {
			for n > 0 && s.unseen(cells[n-1]) {
				n--
			}
		}
		text := n
		for i := range marks {
			if marks[i].y != y {
				continue
			}
			n = max(n, marks[i].x+1)
		}
		for _, m := range shell {
			if m.Pos.Row > base+y {
				break
			}
			if m.Kind == imageMark {
				n = max(n, m.Pos.Col+1)
			}
		}
		if n == 0 {
			// Even if the row before is marked as going on: this one was moved
			// or cleared since.
			shell = follow(shell, base+y, MaxSize, Pos{f.to.end() + f.lines, 0})
			f.lines++
			before = wrapped
			continue
		}
		if before && text > 0 && y >= held && y <= marks[0].y {
			wraps++
		}
		before = wrapped
		for ; f.lines > 0; f.lines-- {
			f.next(false)
		}
		for x := 0; x < n; x++ {
			// Up to the next position to follow, cells go together.
			stop := min(n, len(cells))
			if len(shell) > 0 && shell[0].Pos.Row == base+y {
				stop = min(stop, shell[0].Pos.Col)
			}
			for _, m := range marks {
				if m.y == y && m.x >= x {
					stop = min(stop, m.x)
				}
			}
			for x < stop {
				k := f.copy(cells[x:stop])
				if k == 0 {
					break
				}
				x += k
			}
			if x == n {
				break
			}
			var c Cell
			if x < len(cells) {
				c = cells[x]
			}
			w := c.Wide()
			if w == WideHead && cols > 1 {
				if f.x == cols-1 && !f.full {
					f.put(makeCell(0, WideSpacer, 0))
				}
			} else if w == WideHead {
				c = Cell{}
			}
			if w == WideSpacer && f.full {
				f.next(true) // what follows starts a row, and so does a cursor here
			}
			skip := w == WideSpacer || w == WideTail && cols == 1
			if !skip {
				f.put(c)
			}
			if len(shell) > 0 && shell[0].Pos.Row == base+y && shell[0].Pos.Col <= x {
				to := Pos{f.to.end(), f.x}
				if !f.full && !skip {
					to.Col--
				}
				shell = follow(shell, base+y, x, to)
			}
			for i := range marks {
				if marks[i].y == y && marks[i].x == x {
					// Marks are done once they are negative.
					marks[i] = mark{^f.to.end(), f.x}
					if !f.full && !skip {
						marks[i].x--
					}
				}
			}
		}
		if f.full {
			shell = follow(shell, base+y, MaxSize, Pos{f.to.end(), cols})
		} else {
			shell = follow(shell, base+y, MaxSize, Pos{f.to.end(), f.x})
		}
		if !wrapped {
			f.lines++
		}
	}
	f.next(false)

	// Keep as many rows below the cursor as there were.
	total := f.to.end()
	add := max(rows-(total-f.to.base), 0)
	cursor := ^marks[0].y
	if top := total + add - rows; cursor >= top {
		now := 0
		for y := top; y <= cursor; y++ {
			if y > f.to.base {
				if _, w := f.to.row(y - 1 - f.to.base); w {
					now++
				}
			}
		}
		add += max(remaining-max(now-wraps, 0)-(total+add-1-cursor), 0)
	}
	clear(f.cells)
	for range add {
		f.to.push(f.cells, false)
	}

	g.rows = makeRows(cols, rows)
	for i := rows - 1; i >= 0; i-- {
		g.rows[i].wrapped = f.to.pop(g.rows[i].cells)
	}
	top := f.to.end()
	g.x, g.y = marks[0].x, ^marks[0].y
	if g.saved.set {
		g.saved.x, g.saved.y = marks[1].x, ^marks[1].y
	}
	g.move(-top)
	f.to.max = max0
	if extra := len(f.to.chunks) - max0; extra > 0 {
		f.to.chunks = append([]*chunk(nil), f.to.chunks[extra:]...)
		if len(f.to.chunks) > 0 {
			f.to.base = f.to.chunks[0].first
		} else {
			f.to.base = top
		}
	}
	f.to.spare = nil
	s.hist = f.to
	s.moveImages(followed)
}

// imageMark is the Kind of a mark for the place of an image, with its index in
// Exit. Such marks exist only during a reflow.
const imageMark = CommandEnd + 1

// markImages returns the marks of the shell and those of images on the primary
// screen, in order. Images whose first row the scrollback has dropped go, as
// there is nothing left to tell where they belong.
func (s *Screen) markImages() []Mark {
	g := &s.primary
	g.unplace(func(p *placement) bool { return !p.virtual && p.row < s.hist.base })
	marks := s.marks
	for i, p := range g.places {
		if !p.virtual {
			if len(marks) == len(s.marks) {
				marks = slices.Clone(marks)
			}
			marks = append(marks, Mark{Kind: imageMark, Pos: Pos{p.row, p.col}, Exit: i})
		}
	}
	if len(marks) > len(s.marks) {
		slices.SortStableFunc(marks, func(a, b Mark) int {
			return cmp.Or(cmp.Compare(a.Pos.Row, b.Pos.Row), cmp.Compare(a.Pos.Col, b.Pos.Col))
		})
	}
	return marks
}

// moveImages takes the places after the reflow from the marks.
func (s *Screen) moveImages(marks []Mark) {
	if len(marks) == len(s.marks) {
		return
	}
	s.marks = s.marks[:0]
	for _, m := range marks {
		if m.Kind == imageMark {
			p := &s.primary.places[m.Exit]
			p.row, p.col = m.Pos.Row, m.Pos.Col
		} else {
			s.marks = append(s.marks, m)
		}
	}
	end := s.hist.end() + len(s.primary.rows)
	s.primary.unplace(func(p *placement) bool { return !p.virtual && p.row >= end })
	s.pruned = -1
	s.pruneImages()
}
