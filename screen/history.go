package screen

import "sort"

// history holds the rows that scrolled off the top, up to a budget of bytes.
//
// Rows are packed into chunks of equal size. When the budget is used up, the
// oldest chunk is emptied and used again, so a full history takes no further
// memory. Empty cells at the end of a row are not stored.
type history struct {
	chunks []*chunk // the oldest first
	spare  *chunk
	max    int // number of chunks
	size   int // cells in a chunk
	base   int // number of rows dropped so far
}

type chunk struct {
	cells []Cell
	ends  []int32 // end of each row in cells; negative (^end) if it wraps
	first int     // number of the first row, counted from the start
}

const (
	cellBytes = 8
	// rowShare is the number of cells of a chunk for each row header.
	rowShare = 8
)

// init sets the budget, with chunks that hold at least one row of cols cells.
func (h *history) init(budget, cols int) {
	const small = 8 // chunks; with fewer, too much goes at a time
	h.size = max(clamp(budget/cellBytes/small, 64, 8192), cols)
	h.max = budget / (h.size*cellBytes + h.size/rowShare*4)
}

func (h *history) clear() {
	h.base = h.end()
	h.chunks, h.spare = nil, nil
}

// end returns the number that the next row gets.
func (h *history) end() int {
	if len(h.chunks) == 0 {
		return h.base
	}
	c := h.chunks[len(h.chunks)-1]
	return c.first + len(c.ends)
}

func (h *history) len() int { return h.end() - h.base }

// push adds a row, and drops the oldest rows if there is no room.
func (h *history) push(cells []Cell, wrapped bool) {
	n := len(cells)
	for n > 0 && cells[n-1] == (Cell{}) {
		n--
	}
	if h.max == 0 || n > h.size {
		h.clear()
		h.base++
		return
	}
	var c *chunk
	if len(h.chunks) > 0 {
		c = h.chunks[len(h.chunks)-1]
	}
	if c == nil || len(c.cells)+n > h.size || len(c.ends) == h.size/rowShare {
		end := h.end()
		if len(h.chunks) == h.max {
			c = h.chunks[0]
			copy(h.chunks, h.chunks[1:])
			h.chunks = h.chunks[:h.max-1]
			c.cells, c.ends = c.cells[:0], c.ends[:0]
		} else if c, h.spare = h.spare, nil; c == nil {
			c = &chunk{cells: make([]Cell, 0, h.size), ends: make([]int32, 0, h.size/rowShare)}
		}
		c.first = end
		h.chunks = append(h.chunks, c)
		h.base = h.chunks[0].first
	}
	c.cells = append(c.cells, cells[:n]...)
	end := int32(len(c.cells))
	if wrapped {
		end = ^end
	}
	c.ends = append(c.ends, end)
}

// row returns row i, counted from the oldest one held.
func (h *history) row(i int) (cells []Cell, wrapped bool) {
	i += h.base
	k := sort.Search(len(h.chunks), func(k int) bool { return h.chunks[k].first > i }) - 1
	return h.chunks[k].row(i - h.chunks[k].first)
}

func (c *chunk) row(i int) (cells []Cell, wrapped bool) {
	start, end := int32(0), c.ends[i]
	if i > 0 {
		start = max(c.ends[i-1], ^c.ends[i-1])
	}
	if end < 0 {
		end, wrapped = ^end, true
	}
	return c.cells[start:end], wrapped
}

// pop removes the newest row and copies it to dst, padded with empty cells.
func (h *history) pop(dst []Cell) (wrapped bool) {
	c := h.chunks[len(h.chunks)-1]
	last := len(c.ends) - 1
	cells, wrapped := c.row(last)
	clear(dst[copy(dst, cut(cells, len(dst))):])
	c.cells = c.cells[:len(c.cells)-len(cells)]
	c.ends = c.ends[:last]
	if last == 0 {
		h.chunks = h.chunks[:len(h.chunks)-1]
		h.spare = c
	}
	return wrapped
}

// drop gives up the older half of the rows.
func (h *history) drop() {
	n := (len(h.chunks) + 1) / 2
	end := h.end()
	h.chunks = append([]*chunk(nil), h.chunks[n:]...)
	h.base = end
	if len(h.chunks) > 0 {
		h.base = h.chunks[0].first
	}
}

// History returns the number of rows in the scrollback. The alternate screen
// has none.
func (s *Screen) History() int {
	if s.Alternate() {
		return 0
	}
	return s.hist.len()
}

// HistoryRow returns row i of the scrollback, 0 being the oldest, and whether
// its line goes on in the next row. Empty cells at its end are left out. The
// cells are valid until the next change.
func (s *Screen) HistoryRow(i int) (cells []Cell, wrapped bool) {
	cells, wrapped = s.hist.row(i)
	return cut(cells, s.cols), wrapped
}

// cut returns the cells that fit into cols columns. Without a reflow, rows of
// the scrollback keep their old width.
func cut(cells []Cell, cols int) []Cell {
	if len(cells) <= cols {
		return cells
	}
	if cells[cols-1].Wide() == WideHead {
		cols--
	}
	return cells[:cols]
}

// Dropped returns the number of rows that have left the scrollback for good
// since the last change of the width. Dropped()+i is thus a number for row i
// that stays the same while the screen scrolls.
func (s *Screen) Dropped() int { return s.hist.base }

// save puts the first n rows of the primary screen into the scrollback.
func (s *Screen) save(n int) {
	for i := range n {
		r := &s.primary.rows[i]
		s.hist.push(r.cells, r.wrapped)
	}
}
