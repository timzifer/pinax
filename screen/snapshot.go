package screen

import (
	"encoding/binary"
	"errors"
	"math"
	"unicode/utf8"

	"github.com/timzifer/pinax/uni"
)

// Errors of Restore.
var (
	ErrSnapshot = errors.New("screen: damaged snapshot")
	ErrVersion  = errors.New("screen: snapshot of another version")
	ErrBudgets  = errors.New("screen: snapshot made with other budgets")
)

// A snapshot starts with this and the version of Unicode. The number changes
// with the format; docs/formats.md describes it.
const snapshotMagic = "pinax snapshot 2\n"

// clusterCode is added to the index of a cluster, to tell it from a character.
const clusterCode = utf8.MaxRune + 1

// AppendSnapshot appends the whole state of the terminal to b, with the
// scrollback, both screens and any unfinished sequence. Restore makes a screen
// from it that goes on exactly like this one. Equal events give equal bytes.
//
// Damage, and the policy and other things of the host in Options, are not part
// of it.
func (s *Screen) AppendSnapshot(b []byte) []byte {
	e := encoder{b}
	e.b = append(e.b, snapshotMagic...)
	e.str(uni.Version)
	u := s.opt.Budgets
	e.num(s.cols, s.rows, u.String, u.Styles, u.Clusters, u.ClusterBytes, u.Links, u.LinkBytes, u.Scrollback, u.ImageBytes, u.Images, u.Placements)
	e.bytes(s.parser.AppendState(nil))

	e.num(len(s.links.vals))
	for _, l := range s.links.vals[1:] {
		e.str(l.id)
		e.str(l.uri)
	}
	e.num(len(s.clusters.vals))
	for _, c := range s.clusters.vals[1:] {
		e.str(c)
	}
	e.num(len(s.styles.vals), s.styles.wait)
	for _, st := range s.styles.vals[1:] {
		e.style(st)
	}
	e.flag(s.penOK)
	if s.penOK {
		e.num(int(s.penID), int(s.blankID))
	}

	e.num(s.hist.size, s.hist.base, len(s.hist.chunks))
	for _, c := range s.hist.chunks {
		e.num(len(c.ends))
		for i := range c.ends {
			e.row(c.row(i))
		}
	}
	for _, g := range []*grid{&s.primary, &s.alternate} {
		for i := range g.rows {
			cells := g.rows[i].cells
			for len(cells) > 0 && cells[len(cells)-1] == (Cell{}) {
				cells = cells[:len(cells)-1]
			}
			e.row(cells, g.rows[i].wrapped)
		}
		e.num(g.x, g.y)
		e.flag(g.pending)
		e.style(g.pen)
		e.sets(g.sets)
		e.flag(g.saved.set)
		e.num(g.saved.x, g.saved.y)
		e.flag(g.saved.pending)
		e.flag(g.saved.origin)
		e.style(g.saved.pen)
		e.sets(g.saved.sets)
		e.flag(g.iso)
		e.b = append(e.b, g.kitty[:]...)
		e.num(g.nkitty)
	}

	e.flag(s.Alternate())
	e.num(s.top, s.bottom, s.left, s.right)
	e.b = binary.AppendUvarint(e.b, uint64(s.modes))
	e.b = binary.AppendUvarint(e.b, uint64(s.savedModes))
	for _, t := range s.tabs {
		e.flag(t)
	}
	e.num(int(s.last), int(s.shape))
	e.flag(s.blink)
	e.num(int(s.modifyKeys))
	e.flag(s.rectExtent)
	e.num(len(s.titles))
	for _, t := range s.titles {
		e.bytes(t[0])
		e.bytes(t[1])
	}
	e.bytes(s.title)
	e.bytes(s.icon)
	e.bytes(s.dir)
	for _, c := range s.colors.val {
		e.num(int(c))
	}
	e.marks(s.marks)
	e.images(&s.primary)
	e.images(&s.alternate)
	e.upload(s.upload)
	e.uint32(s.imageID)
	return e.b
}

type encoder struct{ b []byte }

func (e *encoder) num(vs ...int) {
	for _, v := range vs {
		e.b = binary.AppendUvarint(e.b, uint64(v))
	}
}

func (e *encoder) flag(v bool) {
	if v {
		e.b = append(e.b, 1)
	} else {
		e.b = append(e.b, 0)
	}
}

func (e *encoder) str(v string)   { e.num(len(v)); e.b = append(e.b, v...) }
func (e *encoder) bytes(v []byte) { e.num(len(v)); e.b = append(e.b, v...) }

func (e *encoder) style(st Style) {
	e.num(int(st.Fg), int(st.Bg), int(st.UnderlineColor), int(st.Attr), int(st.Underline), int(st.link))
}

func (e *encoder) sets(c charsets) {
	e.b = append(e.b, byte(c.g[0]), byte(c.g[1]), byte(c.g[2]), byte(c.g[3]), c.gl, c.single)
}

// row writes the number of cells, then runs of equal style and width, and then
// the text of the cells that can have one.
func (e *encoder) row(cells []Cell, wrapped bool) {
	n := len(cells) << 1
	if wrapped {
		n |= 1
	}
	e.num(n)
	for i := 0; i < len(cells); {
		from := i
		for i++; i < len(cells) && cells[i].meta == cells[from].meta; i++ {
		}
		e.num(i-from, int(cells[from].style())<<2|int(cells[from].Wide()))
	}
	for _, c := range cells {
		switch {
		case c.Wide() > WideHead:
		case c.text&clusterBit != 0:
			e.num(clusterCode + int(c.text&^clusterBit))
		default:
			e.num(int(c.text))
		}
	}
}

// SnapshotSize returns the size of the screen in a snapshot, so that a caller
// can refuse one that is too large before Restore makes room for it.
func SnapshotSize(b []byte) (cols, rows int, err error) {
	d := decoder{b: b}
	cols, rows = d.head()
	return cols, rows, d.err
}

// Restore makes a screen from a snapshot. o must have the budgets the snapshot
// was made with; its size is not used. A damaged snapshot gives an error or, if
// the damage makes sense, another screen, but never one that misbehaves.
func Restore(snapshot []byte, o Options) (*Screen, error) {
	d := decoder{b: snapshot}
	o.Cols, o.Rows = d.head()
	o.Budgets.defaults()
	u := o.Budgets
	for _, want := range []int{u.String, u.Styles, u.Clusters, u.ClusterBytes, u.Links, u.LinkBytes, u.Scrollback, u.ImageBytes, u.Images, u.Placements} {
		if d.num(math.MaxInt) != want && d.err == nil {
			return nil, ErrBudgets
		}
	}
	if d.err != nil {
		return nil, d.err
	}
	s := New(o)
	d.screen(s)
	if d.err == nil && len(d.b) > 0 {
		d.fail()
	}
	if d.err != nil {
		return nil, d.err
	}
	return s, nil
}

// decoder reads a snapshot. After an error it returns zero values.
type decoder struct {
	b   []byte
	err error
}

func (d *decoder) fail() {
	if d.err == nil {
		d.err = ErrSnapshot
	}
	d.b = nil
}

func (d *decoder) must(ok bool) {
	if !ok {
		d.fail()
	}
}

// num reads a number from 0 to limit.
func (d *decoder) num(limit int) int {
	v, n := binary.Uvarint(d.b)
	if n <= 0 || v > uint64(limit) {
		d.fail()
		return 0
	}
	d.b = d.b[n:]
	return int(v)
}

func (d *decoder) flag() bool { return d.num(1) == 1 }

func (d *decoder) bytes(limit int) []byte {
	n := d.num(limit)
	if n > len(d.b) {
		d.fail()
		return nil
	}
	v := d.b[:n:n]
	d.b = d.b[n:]
	return v
}

func (d *decoder) head() (cols, rows int) {
	if len(d.b) < len(snapshotMagic) || string(d.b[:len(snapshotMagic)]) != snapshotMagic {
		d.err = ErrVersion
		return 0, 0
	}
	d.b = d.b[len(snapshotMagic):]
	if string(d.bytes(32)) != uni.Version && d.err == nil {
		d.err = ErrVersion
		return 0, 0
	}
	cols, rows = d.num(MaxSize), d.num(MaxSize)
	d.must(cols > 0 && rows > 0)
	return cols, rows
}

func (d *decoder) color() Color {
	c := Color(d.num(math.MaxInt32))
	d.must(c == 0 || c>>8 == colorPalette>>8 || c>>24 == colorRGB>>24)
	return c
}

func (d *decoder) style(s *Screen) Style {
	return Style{
		Fg: d.color(), Bg: d.color(), UnderlineColor: d.color(),
		Attr: Attr(d.num(int(Protected)<<1 - 1)), Underline: Underline(d.num(int(UnderlineDashed))),
		link: uint32(d.num(len(s.links.vals) - 1)),
	}
}

func (d *decoder) sets() (c charsets) {
	for i := range c.g {
		c.g[i] = charset(d.num(int(british)))
	}
	c.gl, c.single = uint8(d.num(3)), uint8(d.num(3))
	d.must(c.single != 1)
	return c
}

// row appends the cells of a row, at most limit, to cells.
func (d *decoder) row(s *Screen, cells []Cell, limit int) ([]Cell, bool) {
	n := d.num(limit<<1 | 1)
	wrapped := n&1 != 0
	n >>= 1
	from := len(cells)
	for left := n; left > 0 && d.err == nil; {
		k := d.num(left)
		meta := d.num((len(s.styles.vals)-1)<<2 | 3)
		d.must(k > 0)
		for range k {
			cells = append(cells, makeCell(0, Wide(meta&3), uint32(meta>>2)))
		}
		left -= k
	}
	row := cells[from:]
	for i, c := range row {
		wide := c.Wide()
		d.must((wide == WideHead) == (i+1 < len(row) && row[i+1].Wide() == WideTail))
		if wide > WideHead {
			d.must(wide == WideSpacer || i > 0 && row[i-1].Wide() == WideHead)
			continue
		}
		t := d.num(clusterCode + len(s.clusters.vals) - 1)
		switch {
		case t > clusterCode:
			row[i].text = clusterBit | uint32(t-clusterCode)
		case t == clusterCode || t != 0 && !utf8.ValidRune(rune(t)):
			d.fail()
		default:
			row[i].text = uint32(t)
		}
	}
	// Empty cells at the end are left out, in the scrollback too.
	d.must(n == 0 || d.err != nil || row[n-1] != (Cell{}))
	return cells, wrapped
}

func fillTable[T comparable](d *decoder, t *table[T], read func() T) {
	n := d.num(t.max)
	d.must(n > 0)
	for i := 1; i < n && d.err == nil; i++ {
		v := read()
		_, twice := t.index[v]
		d.must(!twice)
		t.index[v] = uint32(i)
		t.vals = append(t.vals, v)
	}
}

func (d *decoder) screen(s *Screen) {
	u := s.opt.Budgets
	rest, err := s.parser.SetState(d.bytes(math.MaxInt32))
	d.must(err == nil && len(rest) == 0)

	fillTable(d, &s.links, func() link { return link{string(d.bytes(u.LinkBytes)), string(d.bytes(u.LinkBytes))} })
	fillTable(d, &s.clusters, func() string { return string(d.bytes(u.ClusterBytes)) })
	n := d.num(s.styles.max)
	d.must(n > 0)
	s.styles.wait = d.num(1024)
	for i := 1; i < n && d.err == nil; i++ {
		st := d.style(s)
		_, twice := s.styles.index[st]
		d.must(!twice)
		s.styles.index[st] = uint32(i)
		s.styles.vals = append(s.styles.vals, st)
	}
	penOK := d.flag()
	if penOK {
		s.penID, s.blankID = uint32(d.num(len(s.styles.vals)-1)), uint32(d.num(len(s.styles.vals)-1))
	}

	size := d.num(max(s.hist.size, MaxSize))
	base := d.num(math.MaxInt >> 1)
	d.must(size >= s.hist.size || u.Scrollback == 0)
	s.hist.init(u.Scrollback, size)
	s.hist.base = base
	chunks := d.num(s.hist.max)
	for range chunks {
		if d.err != nil {
			return
		}
		c := &chunk{cells: make([]Cell, 0, s.hist.size), ends: make([]int32, 0, s.hist.size/rowShare), first: s.hist.end()}
		rows := d.num(s.hist.size / rowShare)
		d.must(rows > 0)
		for range rows {
			var wrapped bool
			c.cells, wrapped = d.row(s, c.cells, s.hist.size-len(c.cells))
			end := int32(len(c.cells))
			if wrapped {
				end = ^end
			}
			c.ends = append(c.ends, end)
			if d.err != nil {
				return
			}
		}
		s.hist.chunks = append(s.hist.chunks, c)
	}

	for _, g := range []*grid{&s.primary, &s.alternate} {
		for i := range g.rows {
			r := &g.rows[i]
			cells, wrapped := d.row(s, r.cells[:0], s.cols)
			if d.err != nil {
				return
			}
			for j, c := range cells {
				d.must(c.Wide() != WideSpacer || j == s.cols-1)
			}
			r.wrapped = wrapped
		}
		g.x, g.y, g.pending = d.num(s.cols-1), d.num(s.rows-1), d.flag()
		g.pen, g.sets = d.style(s), d.sets()
		g.saved = savedCursor{
			set: d.flag(), x: d.num(MaxSize), y: d.num(MaxSize), pending: d.flag(), origin: d.flag(),
			pen: d.style(s), sets: d.sets(),
		}
		g.iso = d.flag()
		for i := range g.kitty {
			g.kitty[i] = uint8(d.num(31))
		}
		g.nkitty = d.num(len(g.kitty) - 1)
	}

	if d.flag() {
		s.g = &s.alternate
	}
	s.penOK = penOK
	s.top, s.bottom, s.left, s.right = d.num(s.rows-1), d.num(s.rows-1), d.num(s.cols-1), d.num(s.cols-1)
	d.must(s.top <= s.bottom && s.left <= s.right)
	s.modes, s.savedModes = d.modes(), d.modes()
	for i := range s.tabs {
		s.tabs[i] = d.flag()
	}
	s.last = rune(d.num(utf8.MaxRune))
	d.must(utf8.ValidRune(s.last))
	s.shape, s.blink = CursorShape(d.num(int(CursorBar))), d.flag()
	s.modifyKeys, s.rectExtent = uint8(d.num(2)), d.flag()
	for range d.num(maxTitles) {
		s.titles = append(s.titles, [2][]byte{append([]byte{}, d.bytes(u.String)...), append([]byte{}, d.bytes(u.String)...)})
	}
	s.title = append(s.title, d.bytes(u.String)...)
	s.icon = append(s.icon, d.bytes(u.String)...)
	s.dir = append(s.dir, d.bytes(u.String)...)
	for i := range s.colors.val {
		c := d.color()
		d.must(c == 0 || c>>24 == colorRGB>>24)
		s.colors.val[i] = c
	}
	d.marks(s)
	used := 0
	d.images(s, &s.primary, &used)
	d.images(s, &s.alternate, &used)
	d.upload(s)
	s.imageID = d.uint32()
	d.must(s.imageID < firstImageID)
}

func (d *decoder) modes() modeSet {
	v, n := binary.Uvarint(d.b)
	if n <= 0 || v >= 1<<numModes {
		d.fail()
		return 0
	}
	d.b = d.b[n:]
	return modeSet(v)
}
