package screen

// A Color is the default colour, an entry of the palette, or an RGB value.
// The zero value is the default colour.
type Color uint32

const (
	colorPalette Color = 1 << 24
	colorRGB     Color = 2 << 24
)

// Palette returns the colour of palette entry i.
func Palette(i uint8) Color { return colorPalette | Color(i) }

// RGB returns a direct colour.
func RGB(r, g, b uint8) Color {
	return colorRGB | Color(r)<<16 | Color(g)<<8 | Color(b)
}

// IsDefault reports whether c is the default colour.
func (c Color) IsDefault() bool { return c == 0 }

// Palette returns the palette index, if c is a palette colour.
func (c Color) Palette() (i uint8, ok bool) { return uint8(c), c>>24 == 1 }

// RGB returns the components, if c is a direct colour.
func (c Color) RGB() (r, g, b uint8, ok bool) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c), c>>24 == 2
}

// Attr is a set of text attributes.
type Attr uint16

// The text attributes.
const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Blink
	Inverse
	Invisible
	Strikethrough
	Overline
	// Protected marks cells that selective erase leaves alone (DECSCA, SPA).
	Protected
)

// Underline is the style of an underline.
type Underline uint8

// The underline styles, numbered as in SGR 4:n.
const (
	UnderlineNone Underline = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// A Style is everything about a cell but its text.
type Style struct {
	Fg, Bg, UnderlineColor Color
	Attr                   Attr
	Underline              Underline
	link                   uint32
}

// Wide tells how a cell takes part in a wide character.
type Wide uint8

const (
	// Narrow is an ordinary cell.
	Narrow Wide = iota
	// WideHead is the first cell of a wide character and holds its text.
	WideHead
	// WideTail is the second cell of a wide character.
	WideTail
	// WideSpacer is an empty last cell of a row, left over because a wide
	// character did not fit and wrapped.
	WideSpacer
)

// A Cell is one position of the grid. It refers to tables of its Screen, so
// it has a meaning only together with it, and only until the next change.
type Cell struct {
	text uint32 // 0, a code point, or clusterBit and an index
	meta uint32 // Wide in the top two bits, then the style index
}

const (
	clusterBit = 1 << 31
	wideShift  = 30
	styleMask  = 1<<wideShift - 1
)

func makeCell(text uint32, w Wide, style uint32) Cell {
	return Cell{text, uint32(w)<<wideShift | style}
}

// Wide returns the cell's part in a wide character.
func (c Cell) Wide() Wide { return Wide(c.meta >> wideShift) }

// Empty reports whether the cell has no text.
func (c Cell) Empty() bool { return c.text == 0 }

func (c Cell) style() uint32 { return c.meta & styleMask }

// link is an interned hyperlink.
type link struct{ id, uri string }

// A table interns values. Entry 0 is the zero value and always present.
type table[T comparable] struct {
	vals  []T
	index map[T]uint32
	max   int
	// wait is the number of values refused before the next collection. It
	// keeps a table that is full of live values from collecting all the time.
	wait int
}

func newTable[T comparable](max int) table[T] {
	var zero T
	return table[T]{vals: []T{zero}, index: map[T]uint32{zero: 0}, max: max}
}

func (t *table[T]) full(n int) bool { return len(t.vals)+n > t.max }

// put interns v. If the table is full it returns 0.
func (t *table[T]) put(v T) uint32 {
	if i, ok := t.index[v]; ok {
		return i
	}
	if t.full(1) {
		return 0
	}
	i := uint32(len(t.vals))
	t.vals = append(t.vals, v)
	t.index[v] = i
	return i
}

// keep drops all values that are not marked and rewrites marks to the new
// index of each value.
func (t *table[T]) keep(marks []uint32) {
	n := uint32(1)
	marks[0] = 0
	clear(t.index)
	t.index[t.vals[0]] = 0
	for i := 1; i < len(t.vals); i++ {
		if marks[i] == 0 {
			continue
		}
		t.vals[n] = t.vals[i]
		t.index[t.vals[n]] = n
		marks[i] = n
		n++
	}
	clear(t.vals[n:])
	t.vals = t.vals[:n]
}
