// Package render draws a terminal into an image.
//
// Every row is drawn on its own and nothing sticks out of it. So a frame is the
// same, byte for byte, whether all of it was drawn or only what has changed,
// and by how many goroutines.
package render

import (
	"image"
	"image/color"
	"runtime"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
	"github.com/timzifer/pinax/uni"
)

// Options configure a Renderer.
type Options struct {
	Fonts text.Family
	// Size is the size of the font in pixels per em. The default is 16.
	Size float64
	// Spacing multiplies the height of a line. The default is 1.
	Spacing float64
	// Padding is the space around the text in pixels.
	Padding int
	// Colors are the palette, foreground, background and cursor, as in
	// screen.Options. The default is screen.DefaultColors.
	Colors *screen.Colors
	// Selection and Mark are the backgrounds of selected and of found text.
	Selection, Mark screen.Color
	// BoldIsBright shows bold text in the first eight colours in the bright ones.
	BoldIsBright bool
	// Ligatures draws characters such as -> and != as the font joins them. This
	// is for punctuation of one style only; the cells stay what they are.
	Ligatures bool
	// Workers is the largest number of goroutines that draw at once. The
	// default is the number of processors.
	Workers int
}

// View is what a viewer sees of a screen.
type View struct {
	// Back is the number of rows the view is scrolled back.
	Back int
	// Selection is the selected text.
	Selection screen.Range
	// Marks are places to highlight, such as those of a search, in order.
	Marks []screen.Range
	// Unfocused draws the cursor as an outline.
	Unfocused bool
	// Off is set in the dark half of blinking.
	Off bool
}

// A Renderer draws one view of a terminal. It remembers what it drew last, and
// draws only the rows that look different. It must not be used by several
// goroutines at once.
type Renderer struct {
	opt    Options
	raster *text.Rasterizer
	m      text.Metrics

	glyphs map[key]*text.Image
	joined map[key][]*text.Image // ligatures, by cell
	ascii  [4][128]*text.Image
	known  [4][128]bool
	bytes  int

	colors     [259]uint32
	cols, rows int
	now, last  []look
	nowImages  [][]part // by row; nil if there are none at all
	lastImages [][]part
	images     []screen.ImagePart
	drawn      bool // last holds a frame
	margin     uint32
	dirty      []bool
	buf        []byte
}

type key struct {
	text  string
	style text.Style
	cells uint8
}

// maxGlyphs is the memory for drawn text. When it is full, all of it goes.
const maxGlyphs = 32 << 20

// look is how a cell looks.
type look struct {
	glyph        *text.Image
	fg, bg, line uint32
	cursor       uint32 // its colour, if it is not a block
	deco         deco
}

type deco uint16

const (
	decoUnderline deco = 7 // a screen.Underline
	decoStrike    deco = 1 << (iota + 2)
	decoOver
	decoBar     // cursor
	decoBelow   // cursor
	decoOutline // cursor
	decoOpen    // the outline goes on in the next cell
	decoClose   // it came from the one before
)

// New returns a renderer.
func New(opt Options) *Renderer {
	if opt.Size <= 0 {
		opt.Size = 16
	}
	if opt.Spacing <= 0 {
		opt.Spacing = 1
	}
	if opt.Colors == nil {
		opt.Colors = screen.DefaultColors()
	}
	if opt.Selection.IsDefault() {
		opt.Selection = screen.RGB(0x3A, 0x55, 0x80)
	}
	if opt.Mark.IsDefault() {
		opt.Mark = screen.RGB(0x7A, 0x5C, 0x00)
	}
	if opt.Workers <= 0 {
		opt.Workers = runtime.GOMAXPROCS(0)
	}
	r := &Renderer{opt: opt, raster: text.NewRasterizer(opt.Fonts, opt.Size, opt.Spacing), glyphs: map[key]*text.Image{}, joined: map[key][]*text.Image{}}
	r.m = r.raster.Metrics()
	return r
}

// Cell returns the size of a cell in pixels.
func (r *Renderer) Cell() (w, h int) { return r.m.Width, r.m.Height }

// Bounds returns the size of the image for a screen of cols by rows cells.
func (r *Renderer) Bounds(cols, rows int) image.Rectangle {
	return image.Rect(0, 0, cols*r.m.Width+2*r.opt.Padding, rows*r.m.Height+2*r.opt.Padding)
}

// Invalidate makes the next Draw draw everything, as it is needed for another
// image.
func (r *Renderer) Invalidate() { r.drawn = false }

// Draw brings dst up to date and returns the part that changed. dst holds the
// frame drawn last, or anything after Invalidate, and is at least as large as
// Bounds.
func (r *Renderer) Draw(dst *image.RGBA, s *screen.Screen, v View) image.Rectangle {
	cols, rows := s.Size()
	if cols != r.cols || rows != r.rows {
		r.cols, r.rows, r.drawn = cols, rows, false
		r.now, r.last = make([]look, cols*rows), make([]look, cols*rows)
		r.dirty = make([]bool, rows)
		r.nowImages, r.lastImages = make([][]part, rows), make([][]part, rows)
	}
	if r.bytes > maxGlyphs {
		r.glyphs, r.joined, r.bytes = map[key]*text.Image{}, map[key][]*text.Image{}, 0
		r.known = [4][128]bool{}
	}
	r.look(s, v)

	changed := image.Rectangle{}
	margin := r.background(s)
	if !r.drawn || margin != r.margin {
		r.margin, r.drawn = margin, false
		changed = r.Bounds(cols, rows)
		r.fillMargin(dst, changed)
	}
	pad, first := r.opt.Padding, dst.Rect.Min
	n := 0
	for y := range rows {
		r.dirty[y] = !r.drawn || !equal(r.now[y*cols:(y+1)*cols], r.last[y*cols:(y+1)*cols]) || !slices.Equal(r.nowImages[y], r.lastImages[y])
		if r.dirty[y] {
			n++
			changed = changed.Union(image.Rect(pad, pad+y*r.m.Height, pad+cols*r.m.Width, pad+(y+1)*r.m.Height))
		}
	}
	workers := min(r.opt.Workers, n/4)
	if workers <= 1 {
		r.drawRows(dst, 0, 1)
	} else {
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() { r.drawRows(dst, w, workers) })
		}
		wg.Wait()
	}
	r.now, r.last = r.last, r.now
	r.nowImages, r.lastImages = r.lastImages, r.nowImages
	r.drawn = true
	return changed.Add(first)
}

func equal(a, b []look) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func pack(c screen.Color) uint32 {
	r, g, b, _ := c.RGB()
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16 | 255<<24
}

// mix returns a share of t/256 of a and the rest of b.
func mix(a, b uint32, t uint32) uint32 {
	const even = 0x00FF00FF
	lo := ((a&even)*t + (b&even)*(256-t)) >> 8 & even
	hi := ((a>>8&even)*t + (b>>8&even)*(256-t)) & (even << 8)
	return lo | hi
}

func (r *Renderer) background(s *screen.Screen) uint32 {
	if s.Mode(5) {
		return r.colors[screen.Foreground]
	}
	return r.colors[screen.Background]
}

// load takes the colours of the host and those the program has changed.
func (r *Renderer) load(s *screen.Screen) {
	for i := range r.colors {
		if cr, cg, cb, ok := s.ColorOverride(i); ok {
			r.colors[i] = pack(screen.RGB(cr, cg, cb))
		} else {
			r.colors[i] = pack(r.opt.Colors[i])
		}
	}
}

// Colors are what a style looks like: its text, what is behind it, and its
// underline.
type Colors struct{ Text, Back, Underline color.RGBA }

// Styles returns a function that tells the colours of the styles of s, for
// something other than Draw that shows a terminal. It is valid until the next
// use of the Renderer.
func (r *Renderer) Styles(s *screen.Screen) func(screen.Style) Colors {
	r.load(s)
	reverse := s.Mode(5)
	rgba := func(c uint32) color.RGBA { return color.RGBA{uint8(c), uint8(c >> 8), uint8(c >> 16), 255} }
	return func(st screen.Style) Colors {
		l := r.style(st, reverse)
		return Colors{rgba(l.fg), rgba(l.bg), rgba(l.line)}
	}
}

// look finds out how every cell looks, into r.now.
func (r *Renderer) look(s *screen.Screen, v View) {
	r.load(s)
	first, end := s.Rows()
	top := max(end-r.rows-max(v.Back, 0), first)
	reverse := s.Mode(5)
	selection, mark := r.resolve(r.opt.Selection, 0), r.resolve(r.opt.Mark, 0)
	marks := v.Marks

	for y := range r.rows {
		clear(r.nowImages[y])
		r.nowImages[y] = r.parts(s, top+y, r.nowImages[y][:0])
		cells, _ := s.Line(top + y)
		out := r.now[y*r.cols : (y+1)*r.cols]
		selLo, selHi := v.Selection.Columns(top+y, r.cols)
		for len(marks) > 0 && marks[0].End.Row < top+y {
			marks = marks[1:]
		}
		var style screen.Style
		base := r.style(style, reverse)
		for x := range out {
			l := base
			if x < len(cells) {
				c := cells[x]
				if st := s.Style(c); st != style {
					style, base = st, r.style(st, reverse)
				}
				l = base
				if !c.Empty() && style.Attr&screen.Invisible == 0 && (style.Attr&screen.Blink == 0 || !v.Off) {
					l.glyph = r.glyph(s, c, style.Attr)
				}
			} else if style != (screen.Style{}) {
				style = screen.Style{}
				base = r.style(style, reverse)
				l = base
			}
			for _, m := range marks {
				if m.Start.Row > top+y {
					break
				}
				if lo, hi := m.Columns(top+y, r.cols); x >= lo && x < hi {
					l.bg = mark
				}
			}
			if x >= selLo && x < selHi {
				l.bg = selection
			}
			out[x] = l
		}
		if r.opt.Ligatures {
			r.join(s, cells[:min(len(cells), len(out))], out)
		}
	}

	c := s.Cursor()
	y := end - r.rows + c.Y - top
	if !c.Visible || y >= r.rows || c.Blink && v.Off && !v.Unfocused {
		return
	}
	row := r.now[y*r.cols : (y+1)*r.cols]
	cells := s.Row(c.Y)
	x, n := c.X, 1
	if cells[x].Wide() == screen.WideTail {
		x--
	}
	if cells[x].Wide() == screen.WideHead {
		n = 2
	}
	color := r.colors[screen.CursorColor]
	for i := range n {
		l := &row[x+i]
		color := color
		if color == l.bg { // it would not be seen
			color = l.fg
		}
		switch {
		case v.Unfocused:
			l.deco |= decoOutline
			if i > 0 {
				l.deco |= decoClose
			}
			if i < n-1 {
				l.deco |= decoOpen
			}
		case c.Shape == screen.CursorBar:
			if i > 0 {
				continue
			}
			l.deco |= decoBar
		case c.Shape == screen.CursorUnderline:
			l.deco |= decoBelow
		default:
			l.fg, l.bg = l.bg, color
			if l.deco&decoUnderline != 0 {
				l.line = l.fg
			}
			continue
		}
		l.cursor = color
	}
}

// maxJoin bounds the characters that are shaped at once.
const maxJoin = 32

// join replaces the glyphs of ligatures in a row.
func (r *Renderer) join(s *screen.Screen, cells []screen.Cell, out []look) {
	for x := 0; x < len(cells); {
		// A run of punctuation in one style.
		from := x
		var style screen.Style
		r.buf = r.buf[:0]
		for ; x < len(cells) && x-from < maxJoin && out[x].glyph != nil; x++ {
			r.buf = s.AppendText(r.buf, cells[x])
			if len(r.buf) != x-from+1 || !punctuation(r.buf[x-from]) {
				break
			}
			if st := s.Style(cells[x]); x == from {
				style = st
			} else if st != style {
				break
			}
		}
		if x-from < 2 {
			x = max(x, from+1)
			continue
		}
		for i, g := range r.ligatures(r.buf[:x-from], style.Attr) {
			if g != nil {
				out[from+i].glyph = g
			}
		}
	}
}

func punctuation(b byte) bool {
	return b > ' ' && b < 0x7F && !(b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z')
}

// ligatures returns the glyph of each cell of s that is part of a ligature.
func (r *Renderer) ligatures(s []byte, attr screen.Attr) []*text.Image {
	st := textStyle(attr)
	if g, ok := r.joined[key{string(s), st, 0}]; ok {
		return g
	}
	g := r.raster.DrawLigatures(string(s), st)
	r.joined[key{string(s), st, 0}] = g
	r.bytes += 128 + len(s)
	for _, g := range g {
		if g != nil {
			r.bytes += 64 + len(g.Alpha)
		}
	}
	return g
}

func textStyle(attr screen.Attr) (st text.Style) {
	if attr&screen.Bold != 0 {
		st |= text.Bold
	}
	if attr&screen.Italic != 0 {
		st |= text.Italic
	}
	return st
}

// resolve returns the value of c, or the entry def of the colours.
func (r *Renderer) resolve(c screen.Color, def int) uint32 {
	if i, ok := c.Palette(); ok {
		return r.colors[i]
	}
	if c.IsDefault() {
		return r.colors[def]
	}
	return pack(c)
}

// style returns the look of an empty cell.
func (r *Renderer) style(st screen.Style, reverse bool) look {
	fg := st.Fg
	if i, ok := fg.Palette(); ok && i < 8 && r.opt.BoldIsBright && st.Attr&screen.Bold != 0 {
		fg = screen.Palette(i + 8)
	}
	def, back := screen.Foreground, screen.Background
	if reverse {
		def, back = back, def
	}
	l := look{fg: r.resolve(fg, def), bg: r.resolve(st.Bg, back)}
	if st.Attr&screen.Inverse != 0 {
		l.fg, l.bg = l.bg, l.fg
	}
	if st.Attr&screen.Faint != 0 {
		l.fg = mix(l.fg, l.bg, 140)
	}
	l.line = l.fg
	if st.Underline != screen.UnderlineNone {
		l.deco = deco(st.Underline)
		if !st.UnderlineColor.IsDefault() {
			l.line = r.resolve(st.UnderlineColor, 0)
		}
	}
	if st.Attr&screen.Strikethrough != 0 {
		l.deco |= decoStrike
	}
	if st.Attr&screen.Overline != 0 {
		l.deco |= decoOver
	}
	return l
}

// glyph returns the drawn text of a cell, or nil if there is nothing to see.
func (r *Renderer) glyph(s *screen.Screen, c screen.Cell, attr screen.Attr) *text.Image {
	st := textStyle(attr)
	r.buf = s.AppendText(r.buf[:0], c)
	if len(r.buf) == 1 {
		b := r.buf[0]
		if b == ' ' {
			return nil
		}
		if !r.known[st][b&127] {
			r.known[st][b&127] = true
			r.ascii[st][b&127] = r.raster.Draw(string(r.buf), st, 1)
		}
		return r.ascii[st][b&127]
	}
	cells := 1
	if c.Wide() == screen.WideHead {
		cells = 2
	}
	if g, ok := r.glyphs[key{string(r.buf), st, uint8(cells)}]; ok {
		return g
	}
	first, n := utf8.DecodeRune(r.buf)
	if first == screen.Placeholder {
		return nil
	}
	k := key{string(r.buf), st, uint8(cells)}
	var g *text.Image
	if n == len(r.buf) && cells == 1 {
		g = box(first, r.m)
	}
	if g == nil {
		last, _ := utf8.DecodeLastRune(r.buf)
		if last != 0xFE0E && uni.Emoji(first) && cells == 2 || uni.Width(first) == 2 && first >= 0x1F000 && first < 0x1F200 {
			st |= text.Emoji
		}
		g = r.raster.Draw(k.text, st, cells)
	}
	r.glyphs[k] = g
	r.bytes += 128 + len(k.text)
	if g != nil {
		r.bytes += len(g.Alpha) + len(g.Pix)
	}
	return g
}
