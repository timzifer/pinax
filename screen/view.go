package screen

import "image"

// A Viewer shows a screen in another width, for someone who only looks at it:
// a phone can read a session of 200 columns in 50, while the program goes on
// with its own size. Lines are wrapped anew, also those that a program has
// placed itself.
//
// The zero value is ready to use. It keeps its memory from one call to the next.
type Viewer struct {
	out   *Screen
	from  []Pos // the place of each cell of out in the original, and row ends
	cols  int
	back  int
	lines []viewLine
}

// viewLine is a line of the original, and the rows it takes in the view.
type viewLine struct{ row, end, rows int }

// maxLine bounds the rows of the original that are looked at as one line, so
// that a scrollback without line ends does not take forever.
const maxLine = 1 << 10

// Show returns s wrapped to cols columns, as a screen of rows rows. It shows the
// end of the text, or what is back rows before it; Back tells how far that went.
//
// The result is for reading only: to draw it, or copy from it. It has no
// scrollback, uses parts of s, and is valid until s changes or Show is called
// again.
func (v *Viewer) Show(s *Screen, cols, rows, back int) *Screen {
	cols, rows = clamp(cols, 1, MaxSize), clamp(rows, 1, MaxSize)
	if v.out == nil || v.out.cols != cols || v.out.rows != rows {
		v.out = New(Options{Cols: cols, Rows: rows, Budgets: Budgets{Scrollback: -1}})
		v.from = make([]Pos, rows*(cols+1))
		v.cols = cols
	}
	o := v.out
	o.styles, o.clusters, o.links = s.styles, s.clusters, s.links
	o.colors, o.opt.Colors, o.modes = s.colors, s.opt.Colors, s.modes
	o.shape, o.blink, o.title = s.shape, s.blink, append(o.title[:0], s.title...)

	first, end := s.Rows()
	cursor := Pos{end - s.rows + s.g.y, s.g.x}
	last := end - 1
	for last > max(first, cursor.Row) {
		if cells, _ := s.Line(last); hasText(cells) {
			break
		}
		last--
	}

	// Go up line by line until there are enough rows.
	back = max(back, 0)
	v.lines = v.lines[:0]
	total := 0
	for row := last; row >= first && total < rows+back; {
		l := viewLine{row: row, end: row}
		for l.row > first && l.end-l.row < maxLine {
			if _, wrapped := s.Line(l.row - 1); !wrapped {
				break
			}
			l.row--
		}
		l.rows = v.wrap(s, l, cursor, -1<<30, nil)
		total += l.rows
		v.lines = append(v.lines, l)
		row = l.row - 1
	}
	v.back = min(back, max(total-rows, 0))

	for i := range o.g.rows {
		clear(o.g.rows[i].cells)
		o.g.rows[i].wrapped = false
	}
	for i := range v.from {
		v.from[i] = Pos{last, s.cols}
	}
	o.g.x, o.g.y, o.g.pending = 0, 0, false
	seen := false
	y := min(rows-total+v.back, 0)
	if total < rows {
		y = 0
	}
	for i := len(v.lines) - 1; i >= 0; i-- {
		l := v.lines[i]
		if y < rows && y+l.rows > 0 {
			v.wrap(s, l, cursor, y, &seen)
		}
		y += l.rows
	}
	if !seen {
		o.modes.set(modeCursorVisible, false)
	}
	v.images(s)
	return o
}

// images places the images of s in the view. They keep their rows, as the lines
// under them are mostly empty, but those wider than the view get smaller.
func (v *Viewer) images(s *Screen) {
	o := v.out
	o.g.places = o.g.places[:0]
	base := s.hist.end() - s.rowBase(s.g)
	for _, p := range s.g.places {
		if p.virtual {
			o.g.places = append(o.g.places, p)
			continue
		}
		row := base + p.row
		for y := range o.rows {
			from := v.from[y*(v.cols+1)]
			if from.Row < row+p.top || from.Row >= row+p.bottom {
				continue
			}
			p.row = o.rowBase(o.g) + y - (from.Row - row)
			if p.cols > v.cols {
				scale := func(n int) int { return int(int64(n) * int64(v.cols) / int64(p.cols)) }
				p.dst = image.Rect(scale(p.dst.Min.X), scale(p.dst.Min.Y), max(scale(p.dst.Max.X), 1), max(scale(p.dst.Max.Y), 1))
				p.cols, p.bottom = v.cols, min(p.bottom, ceilDiv(p.dst.Max.Y, p.cell.Y))
			}
			p.col = min(p.col, v.cols-p.cols)
			if p.top < p.bottom && !p.dst.Empty() {
				o.g.places = append(o.g.places, p)
			}
			break
		}
	}
}

// Back returns the number of rows the view is before the end of the text.
func (v *Viewer) Back() int { return v.back }

// wrap counts the rows of a line, and writes them to the view from row y on if
// seen is not nil.
func (v *Viewer) wrap(s *Screen, l viewLine, cursor Pos, y int, seen *bool) int {
	cols, x := v.cols, 0
	start := y
	write := seen != nil
	inside := func() bool { return write && y >= 0 && y < v.out.rows }
	next := func(wrapped bool) {
		if inside() {
			v.out.g.rows[y].wrapped = wrapped
		}
		y++
		x = 0
	}
	for row := l.row; row <= l.end; row++ {
		cells, _ := s.Line(row)
		n := len(cells)
		var rest Cell
		if row == l.end {
			// Blanks at the end would only make empty rows. Their background
			// goes on to the end of the last one.
			for n > 0 && (cells[n-1].Empty() || cells[n-1].text == ' ') && cells[n-1].Wide() == Narrow {
				n--
			}
			if n < len(cells) {
				rest = makeCell(0, Narrow, cells[n].style())
			}
		} else {
			n = max(n, s.cols) // the scrollback leaves out empty cells
		}
		if cursor.Row == row {
			n = max(n, cursor.Col+1)
		}
		for i := range n {
			var c Cell
			if i < len(cells) {
				c = cells[i]
			}
			w := c.Wide()
			if w == WideSpacer || w == WideTail && cols == 1 {
				continue
			}
			if w == WideHead && cols == 1 {
				c = makeCell(0, Narrow, c.style())
			}
			if x == cols {
				next(true)
			}
			if w == WideHead && x == cols-1 && cols > 1 {
				if inside() {
					v.out.g.rows[y].cells[x] = makeCell(0, WideSpacer, 0)
					v.from[y*(cols+1)+x], v.from[y*(cols+1)+cols] = Pos{row, i}, Pos{row, i}
				}
				next(true)
			}
			if inside() {
				v.out.g.rows[y].cells[x] = c
				v.from[y*(cols+1)+x] = Pos{row, i}
				if cursor == (Pos{row, i}) {
					v.out.g.x, v.out.g.y, *seen = x, y, true
				}
			}
			x++
			if inside() {
				v.from[y*(cols+1)+x] = Pos{row, i + 1}
			}
		}
		if row == l.end && inside() {
			for i := x; i < cols; i++ {
				v.out.g.rows[y].cells[i] = rest
			}
			at := y * (cols + 1)
			to := Pos{row, n}
			for i := x; i <= cols; i++ {
				v.from[at+i] = to
			}
		}
	}
	return y + 1 - start
}

// Source returns the place in the original of a place in the view, for the
// selection of a viewer.
func (v *Viewer) Source(p Pos) Pos {
	p.Row -= v.top()
	p.Row, p.Col = clamp(p.Row, 0, v.out.rows-1), clamp(p.Col, 0, v.cols)
	return v.from[p.Row*(v.cols+1)+p.Col]
}

// top is the number of the first row of the view.
func (v *Viewer) top() int {
	_, end := v.out.Rows()
	return end - v.out.rows
}

// Place returns the place in the view of a place in the original, such as the
// ends of a selection or of something Find found. A place above the view becomes
// its start, and one below it its end.
func (v *Viewer) Place(p Pos) Pos {
	lo, hi := 0, len(v.from) // the first cell at or after p
	for lo < hi {
		if m := (lo + hi) / 2; v.from[m].Before(p) {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo == len(v.from) {
		return Pos{v.top() + v.out.rows - 1, v.cols}
	}
	y, x := lo/(v.cols+1), lo%(v.cols+1)
	return Pos{v.top() + y, x}
}
