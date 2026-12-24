// Package pdf writes a terminal with its scrollback as a PDF document: real
// text in real fonts, to search and to copy from, with colours, links, and an
// entry in the outline for each command.
//
// It is a module of its own, so that programs that only need the terminal do
// not depend on a PDF library.
package pdf

import (
	"bytes"
	"cmp"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/timzifer/cera"
	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
	"github.com/timzifer/pinax/uni"
	"golang.org/x/text/unicode/norm"
)

// Options configure Write. All sizes are in points, 1/72 inch.
type Options struct {
	// Render tells the fonts and colours, as for a picture. Its sizes are not
	// used. To print, choose a white background.
	Render render.Options
	// Title is the title of the document.
	Title string
	// Width and Height are the size of a page. The default is A4.
	Width, Height float64
	// Margin is the space around the text. The default is 36.
	Margin float64
	// Size is the size of the font. The default is 10. If the rows are too wide
	// for the page it gets smaller, and the page turns if that helps.
	Size float64
	// Range is the part of the text to write. The default is all of it.
	Range screen.Range
}

// readable is the size of the font below which the page turns.
const readable = 7

// Write writes the text of s, or a part of it. The screen may be any, such as
// the one of a record.Player.
func Write(w io.Writer, s *screen.Screen, o Options) error {
	if o.Render.Fonts.Regular == nil {
		return errors.New("pdf: no font")
	}
	def := func(p *float64, v float64) {
		if !(*p > 0) {
			*p = v
		}
	}
	def(&o.Width, 595)
	def(&o.Height, 842)
	def(&o.Margin, 36)
	def(&o.Size, 10)

	d := &document{s: s, o: o, e: cera.NewEditor(), images: map[string]*cera.CanvasImage{}, shown: map[*screen.Image]*cera.CanvasImage{}}
	if err := d.fonts(); err != nil {
		return err
	}
	if err := d.layout(); err != nil {
		return err
	}
	d.styles = render.New(o.Render).Styles(s)
	for from := d.first; from <= d.last || from == d.first; from += d.rows {
		if err := d.page(from, min(from+d.rows, d.last+1)); err != nil {
			return err
		}
	}
	if err := d.outline(); err != nil {
		return err
	}
	if err := d.e.SetMetadata(cera.Metadata{Title: o.Title, Creator: "pinax"}); err != nil {
		return err
	}
	opt := cera.SaveOptions{ObjectStreams: cera.ObjectStreamsAlways, Compress: true}
	if len(d.links) == 0 {
		return d.e.SaveWith(w, opt)
	}
	// cera puts annotations only on pages of a document that it has read.
	var b bytes.Buffer
	if err := d.e.Save(&b); err != nil {
		return err
	}
	doc, err := cera.Open(b.Bytes())
	if err != nil {
		return err
	}
	e := doc.Edit()
	for _, l := range d.links {
		if _, err := e.AddAnnotation(l.page, l.link); err != nil {
			return err
		}
	}
	return e.SaveWith(w, opt)
}

// link is a link on a page.
type link struct {
	page int
	link cera.NewAnnotation
}

type document struct {
	s      *screen.Screen
	o      Options
	e      *cera.Editor
	styles func(screen.Style) render.Colors

	family [4][]face // by style: where to look for a character, in order
	color  bool      // there is a font with colour emoji
	raster *text.Rasterizer
	images map[string]*cera.CanvasImage
	shown  map[*screen.Image]*cera.CanvasImage
	links  []link

	size, cw, ch, ascent float64 // of the font and of a cell
	rows                 int     // on a page
	first, last          int     // rows of the text
	cols                 int
}

type face struct {
	font *text.Font
	pdf  *cera.CanvasFont
}

func (d *document) fonts() error {
	f := d.o.Render.Fonts
	known := map[*text.Font]*cera.CanvasFont{}
	add := func(list *[]face, f *text.Font) error {
		if f == nil || f.Color() || f.Data() == nil {
			return nil
		}
		c, ok := known[f]
		if !ok {
			var err error
			if c, err = cera.NewCanvasFont(f.Data()); err != nil {
				if f == d.o.Render.Fonts.Regular {
					return err
				}
				return nil // its characters become pictures
			}
			known[f] = c
		}
		*list = append(*list, face{f, c})
		return nil
	}
	// The built-in font comes last, as it has the lines and blocks.
	fallback := append(append([]*text.Font{f.Regular}, f.Fallback...), fonts.Default().Regular)
	for i, own := range []*text.Font{f.Regular, f.Bold, f.Italic, f.BoldItalic} {
		for _, f := range append([]*text.Font{own}, fallback...) {
			if err := add(&d.family[i], f); err != nil {
				return err
			}
			d.color = d.color || f != nil && f.Color()
		}
		if len(d.family[i]) == 0 {
			return errors.New("pdf: the font cannot be embedded, as it is part of a collection")
		}
	}
	const pixels = 64 // of the font, for pictures of text
	d.raster = text.NewRasterizer(f, pixels, 1)
	return nil
}

func (d *document) layout() error {
	d.cols, _ = d.s.Size()
	first, end := d.s.Rows()
	d.first, d.last = first, end-1
	if !d.o.Range.Empty() {
		d.first, d.last = max(first, d.o.Range.Start.Row), min(end-1, d.o.Range.End.Row)
	} else {
		d.o.Range = screen.Range{Start: screen.Pos{Row: first}, End: screen.Pos{Row: end - 1, Col: d.cols}}
	}
	for d.last > d.first && d.blank(d.last) {
		d.last--
	}
	d.last = max(d.last, d.first)

	base := d.family[0][0].pdf
	advance := base.Width("M", 1)
	ascent, descent := base.Metrics()
	if !(advance > 0) || !(ascent > descent) {
		return errors.New("pdf: the font has no size")
	}
	fits := func(width float64) float64 {
		return min(d.o.Size, (width-2*d.o.Margin)/(advance*float64(d.cols)))
	}
	d.size = fits(d.o.Width)
	if turned := fits(d.o.Height); d.size < readable && turned > d.size {
		d.size, d.o.Width, d.o.Height = turned, d.o.Height, d.o.Width
	}
	d.cw, d.ch, d.ascent = advance*d.size, (ascent-descent)*d.size, ascent*d.size
	d.rows = int((d.o.Height - 2*d.o.Margin) / d.ch * (1 + 1e-9))
	if !(d.size > 0) || d.rows < 1 {
		return errors.New("pdf: the page is too small")
	}
	return nil
}

func (d *document) blank(row int) bool {
	cells, _ := d.s.Line(row)
	for _, c := range cells {
		if !c.Empty() || !d.s.Style(c).Bg.IsDefault() {
			return false
		}
	}
	return true
}

// strip is a part of a row with one background.
type strip struct {
	from, to, top, rows int
	color               color.RGBA
}

func (d *document) page(from, to int) error {
	at := d.e.NumPages()
	if err := d.e.AddPage(at, d.o.Width, d.o.Height); err != nil {
		return err
	}
	return d.e.Draw(at, true, func(c *cera.Canvas) {
		paper := d.styles(screen.Style{}).Back
		if paper != (color.RGBA{255, 255, 255, 255}) {
			c.FillRect(cera.Rect{X1: d.o.Width, Y1: d.o.Height}, paper)
		}
		// Backgrounds first, and equal ones of several rows at once: viewers
		// show a thin line where two areas meet.
		var open []strip
		for row := from; row <= to; row++ {
			var now []strip
			if row < to {
				now = d.strips(row, row-from, paper)
			}
			for _, o := range open {
				found := false
				for i := range now {
					if now[i].from == o.from && now[i].to == o.to && now[i].color == o.color {
						now[i].top, now[i].rows, found = o.top, o.rows+1, true
					}
				}
				if !found {
					c.FillRect(d.rect(o.from, o.to, o.top, o.rows), o.color)
				}
			}
			open = now
		}
		images := d.pictures(from, to)
		d.draw(c, images, from, true)
		for row := from; row < to; row++ {
			d.row(c, row, row-from, at)
		}
		d.draw(c, images, from, false)
	})
}

func (d *document) rect(from, to, top, rows int) cera.Rect {
	x, y := d.o.Margin, d.o.Margin
	return cera.Rect{X0: x + float64(from)*d.cw, Y0: y + float64(top)*d.ch, X1: x + float64(to)*d.cw, Y1: y + float64(top+rows)*d.ch}
}

// cells returns the cells of a row that are in the range, and where they start.
func (d *document) cells(row int) (cells []screen.Cell, lo int) {
	cells, _ = d.s.Line(row)
	lo, hi := d.o.Range.Columns(row, d.cols)
	return cells[min(lo, len(cells)):min(hi, len(cells))], lo
}

func (d *document) strips(row, y int, paper color.RGBA) (all []strip) {
	cells, x := d.cells(row)
	for i := 0; i < len(cells); {
		from := i
		back := d.styles(d.s.Style(cells[i])).Back
		for i++; i < len(cells) && d.styles(d.s.Style(cells[i])).Back == back; i++ {
		}
		if back != paper {
			all = append(all, strip{x + from, x + i, y, 1, back})
		}
	}
	return all
}

// row draws the text of a row, and notes its links.
func (d *document) row(c *cera.Canvas, row, y, page int) {
	cells, x := d.cells(row)
	for i := 0; i < len(cells); {
		from := i
		st := d.s.Style(cells[i])
		for i++; i < len(cells) && d.s.Style(cells[i]) == st; i++ {
		}
		colors := d.styles(st)
		if st.Attr&screen.Invisible == 0 {
			d.text(c, cells[from:i], x+from, y, st, colors.Text)
		}
		d.lines(c, x+from, x+i, y, st, colors)
		if uri := d.s.Link(st); uri != "" {
			d.links = append(d.links, link{page, cera.NewAnnotation{
				Subtype: "Link", Link: &cera.LinkTarget{URI: uri, Page: -1}, Markup: cera.Markup{Bounds: d.rect(x+from, x+i, y, 1)},
			}})
		}
	}
}

// text draws cells of one style, as many as possible in one piece.
func (d *document) text(c *cera.Canvas, cells []screen.Cell, x, y int, st screen.Style, col color.RGBA) {
	style := 0
	if st.Attr&screen.Bold != 0 {
		style |= 1
	}
	if st.Attr&screen.Italic != 0 {
		style |= 2
	}
	faces := d.family[style]
	base := d.o.Margin + float64(y)*d.ch + d.ascent
	left := func(i int) float64 { return d.o.Margin + float64(x+i)*d.cw }

	run, start := []byte(nil), 0
	flush := func() {
		if t := strings.TrimRight(string(run), " "); t != "" {
			c.DrawText(t, left(start), base, faces[0].pdf, d.size, col)
		}
		run = run[:0]
	}
	var buf []byte
	for i, cell := range cells {
		buf = d.s.AppendText(buf[:0], cell)
		if w := cell.Wide(); w == screen.WideTail || w == screen.WideSpacer {
			continue
		}
		if len(buf) == 0 {
			buf = append(buf, ' ')
		}
		first, n := utf8.DecodeRune(buf)
		if first == screen.Placeholder {
			buf, first, n = append(buf[:0], ' '), ' ', 1
		}
		if len(run) == 0 {
			start = i
		}
		if n == len(buf) && cell.Wide() == screen.Narrow && faces[0].font.Has(first) &&
			math.Abs(faces[0].pdf.Width(string(buf), d.size)-d.cw) < d.cw/1000 {
			run = append(run, buf...)
			continue
		}
		flush()
		cw := 1
		if cell.Wide() == screen.WideHead {
			cw = 2
		}
		d.character(c, string(buf), cw, left(i), base, faces, style, col)
	}
	flush()
}

// character draws what does not fit the grid by itself: wide characters, those
// of other fonts, combined ones and emoji.
func (d *document) character(c *cera.Canvas, s string, cells int, x, base float64, faces []face, style int, col color.RGBA) {
	if c := norm.NFC.String(s); c != s && faces[0].font.Has([]rune(c)[0]) {
		s = c // letters with accents of their own look best
	}
	first, n := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	emoji := d.color && cells == 2 && last != 0xFE0E && (uni.Emoji(first) || first >= 0x1F000 && first < 0x1F200)
	if !emoji {
		for _, f := range faces {
			if !covers(f.font, s) {
				continue
			}
			// The middle of the cells, no larger than they are.
			size, width := d.size, float64(cells)*d.cw
			own := f.pdf.Width(s[:n], size)
			if own > width {
				size, own = size*width/own, width
			}
			x += (width - own) / 2
			c.DrawText(s[:n], x, base, f.pdf, size, col)
			above := 0.0
			if c, _ := utf8.DecodeRuneInString(norm.NFD.String(s[:n])); c != first {
				above = 1 // the letter has an accent already
			}
			for _, mark := range s[n:] {
				if unicode.In(mark, unicode.Mn, unicode.Me) && !unicode.Is(unicode.Variation_Selector, mark) {
					// Fonts place marks on the character before the pen.
					at := x
					if f.pdf.Width(string(mark), size) == 0 {
						at += own
					}
					y := base
					if norm.NFD.PropertiesString(string(mark)).CCC() == 230 {
						y -= above * 0.13 * size
						above++
					}
					c.DrawText(string(mark), at, y, f.pdf, size, col)
				}
			}
			return
		}
	}
	st := text.Style(0)
	if style&1 != 0 {
		st |= text.Bold
	}
	if style&2 != 0 {
		st |= text.Italic
	}
	if emoji {
		st |= text.Emoji
	}
	g := d.raster.Draw(s, st, cells)
	if g == nil || g.Rect.Empty() {
		return
	}
	key := s + string([]byte{byte(st), byte(cells)})
	if g.Pix == nil {
		key += string([]byte{col.R, col.G, col.B})
	}
	img, ok := d.images[key]
	if !ok {
		img = cera.NewCanvasImage(picture(g, col))
		d.images[key] = img
	}
	m := d.raster.Metrics()
	sx, sy, top := d.cw/float64(m.Width), d.ch/float64(m.Height), base-d.ascent
	c.DrawImage(img, cera.Rect{
		X0: x + float64(g.Rect.Min.X)*sx, Y0: top + float64(g.Rect.Min.Y)*sy,
		X1: x + float64(g.Rect.Max.X)*sx, Y1: top + float64(g.Rect.Max.Y)*sy,
	})
}

// covers reports whether a font can draw s without shaping it.
func covers(f *text.Font, s string) bool {
	for i, r := range s {
		if unicode.Is(unicode.Variation_Selector, r) {
			continue
		}
		if !f.Has(r) || i > 0 && !unicode.In(r, unicode.Mn, unicode.Me) {
			return false
		}
	}
	return true
}

func picture(g *text.Image, col color.RGBA) image.Image {
	size := image.Rect(0, 0, g.Rect.Dx(), g.Rect.Dy())
	if g.Pix != nil {
		return &image.RGBA{Pix: g.Pix, Stride: 4 * size.Dx(), Rect: size}
	}
	img := image.NewNRGBA(size)
	for i, a := range g.Alpha {
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = col.R, col.G, col.B, a
	}
	return img
}

// lines draws lines under, through and over the text.
func (d *document) lines(c *cera.Canvas, from, to, y int, st screen.Style, colors render.Colors) {
	r := d.rect(from, to, y, 1)
	thick := d.size / 14
	line := func(top float64, col color.RGBA) {
		c.FillRect(cera.Rect{X0: r.X0, Y0: top, X1: r.X1, Y1: top + thick}, col)
	}
	base := r.Y0 + d.ascent
	if st.Attr&screen.Strikethrough != 0 {
		line(base-0.3*d.size, colors.Text)
	}
	if st.Attr&screen.Overline != 0 {
		line(r.Y0, colors.Text)
	}
	under := base + 1.5*thick
	switch st.Underline {
	case screen.UnderlineSingle:
		line(under, colors.Underline)
	case screen.UnderlineDouble:
		line(under-thick/2, colors.Underline)
		line(under+1.5*thick, colors.Underline)
	case screen.UnderlineDotted, screen.UnderlineDashed:
		n := 4.0 // dots in a cell
		if st.Underline == screen.UnderlineDashed {
			n = 1.5
		}
		step := d.cw / n
		for x := r.X0; x < r.X1-step/4; x += step {
			c.FillRect(cera.Rect{X0: x, Y0: under, X1: min(x+step*0.55, r.X1), Y1: under + thick}, colors.Underline)
		}
	case screen.UnderlineCurly:
		p := &cera.Path{}
		half := d.cw / 4
		mid := under + thick
		p.MoveTo(float32(r.X0), float32(mid))
		for i := range 2 * (to - from) {
			x, amp := r.X0+float64(i)*2*half, 2.2*thick
			if i%2 == 1 {
				amp = -amp
			}
			p.CubicTo(float32(x+half*0.7), float32(mid+amp), float32(x+half*1.3), float32(mid+amp), float32(x+2*half), float32(mid))
		}
		c.Stroke(p, cera.StrokeStyle{Width: thick}, colors.Underline)
	}
}

// outline adds an entry for each command.
func (d *document) outline() error {
	var items []cera.OutlineItem
	if d.s.Alternate() {
		return nil
	}
	for _, b := range blocks.All(d.s) {
		row := b.Prompt.Start.Row
		if b.Line == "" || row < d.first || row > d.last {
			continue
		}
		page, y := (row-d.first)/d.rows, (row-d.first)%d.rows
		item := cera.OutlineItem{
			Title:  b.Line,
			Target: &cera.LinkTarget{Page: page, Fit: "XYZ", Params: []float64{0, d.o.Height - d.o.Margin - float64(y)*d.ch, 0}},
		}
		if b.Exit > 0 {
			item.Color = color.RGBA{0xB0, 0, 0, 255} // it failed
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil
	}
	return d.e.SetOutline(items)
}

// shot is an image on a page, or as much of it as its rows there show.
type shot struct {
	screen.ImagePart
	row, rows int
}

// pictures returns the images in the rows from to to-1, in the order to draw
// them. A page draws each only once, so that no lines show between the rows.
func (d *document) pictures(from, to int) (all []shot) {
	var parts []screen.ImagePart
	for row := from; row < to; row++ {
		parts = d.s.AppendImages(parts[:0], row)
		for _, p := range parts {
			lo, hi := d.o.Range.Columns(row, d.cols)
			p.From, p.To = max(p.From, lo), min(p.To, hi)
			if p.From >= p.To {
				continue
			}
			found := false
			for i := range all {
				o := &all[i]
				next := o.ImagePart
				next.Dst = next.Dst.Sub(image.Pt(0, o.rows*p.Cell.Y))
				if o.row+o.rows == row && next == p {
					o.rows++
					found = true
					break
				}
			}
			if !found {
				all = append(all, shot{p, row, 1})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b shot) int { return cmp.Compare(a.Z, b.Z) })
	return all
}

// draw draws the images behind the text, or those in front of it.
func (d *document) draw(c *cera.Canvas, all []shot, first int, behind bool) {
	for _, p := range all {
		if p.Z < 0 != behind {
			continue
		}
		img, ok := d.shown[p.Image]
		if !ok {
			img = cera.NewCanvasImage(p.Image.RGBA())
			d.shown[p.Image] = img
		}
		// The whole image is drawn, and what should not show is clipped.
		area := d.rect(p.From, p.To, p.row-first, p.rows)
		sx, sy := d.cw/float64(p.Cell.X), d.ch/float64(p.Cell.Y)
		x, y := d.o.Margin, area.Y0
		dst := cera.Rect{X0: x + float64(p.Dst.Min.X)*sx, Y0: y + float64(p.Dst.Min.Y)*sy, X1: x + float64(p.Dst.Max.X)*sx, Y1: y + float64(p.Dst.Max.Y)*sy}
		area = cera.Rect{X0: max(area.X0, dst.X0), Y0: max(area.Y0, dst.Y0), X1: min(area.X1, dst.X1), Y1: min(area.Y1, dst.Y1)}
		w, h := p.Image.Size()
		px, py := (dst.X1-dst.X0)/float64(p.Src.Dx()), (dst.Y1-dst.Y0)/float64(p.Src.Dy())
		all := cera.Rect{X0: dst.X0 - float64(p.Src.Min.X)*px, Y0: dst.Y0 - float64(p.Src.Min.Y)*py}
		all.X1, all.Y1 = all.X0+float64(w)*px, all.Y0+float64(h)*py
		clip := &cera.Path{}
		clip.MoveTo(float32(area.X0), float32(area.Y0))
		clip.LineTo(float32(area.X1), float32(area.Y0))
		clip.LineTo(float32(area.X1), float32(area.Y1))
		clip.LineTo(float32(area.X0), float32(area.Y1))
		clip.Close()
		c.Save()
		c.Clip(clip, cera.NonZero)
		c.DrawImage(img, all)
		c.Restore()
	}
}
