package text

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/timzifer/stilus"
	"golang.org/x/image/math/fixed"
)

// Metrics are the measures of a cell in pixels.
type Metrics struct {
	Width, Height int
	// Baseline is the distance of the baseline from the top.
	Baseline int
	// Underline and Strike are the tops of these lines.
	Underline, Strike int
	// Line is the thickness of lines.
	Line int
}

// An Image is drawn text. Its position is relative to the top left of the cell.
type Image struct {
	Rect image.Rectangle
	// Alpha is the coverage of each pixel, for text drawn in one colour.
	Alpha []uint8
	// Pix is the premultiplied RGBA of each pixel, for colour emoji. Only one
	// of the two is set.
	Pix []uint8
}

// A Rasterizer draws text in one family and size. It must not be used by
// several goroutines at once.
type Rasterizer struct {
	family  Family
	size    float64
	metrics Metrics
	faces   map[*Font]*font.Face
	shaper  shaping.HarfbuzzShaper
	raster  *stilus.Rasterizer
	path    stilus.Path
}

// maxGlyph bounds the size of a bitmap in a font, in pixels each way.
const maxGlyph = 1024

// NewRasterizer returns a rasterizer for fonts of size pixels per em. The line
// height is multiplied by spacing.
func NewRasterizer(f Family, size, spacing float64) *Rasterizer {
	r := &Rasterizer{family: f, size: size, faces: map[*Font]*font.Face{}, raster: stilus.NewRasterizer(image.Rectangle{})}
	// What these are for a font that cannot be read.
	r.metrics = Metrics{Width: max(int(size*0.6), 1), Height: max(int(size*1.2), 1), Baseline: int(size), Underline: int(size), Strike: int(size * 0.7), Line: 1}
	guard(func() { r.metrics = r.measure(r.face(f.Regular), spacing) })
	return r
}

func (r *Rasterizer) measure(face *font.Face, spacing float64) Metrics {
	size := r.size
	scale := size / float64(face.Upem())
	advance := size * 0.6
	if g, ok := face.NominalGlyph('0'); ok {
		advance = float64(face.HorizontalAdvance(g)) * scale
	}
	ext, ok := face.FontHExtents()
	if !ok {
		ext = font.FontExtents{Ascender: 0.8 * float32(face.Upem()), Descender: -0.2 * float32(face.Upem())}
	}
	up, down := float64(ext.Ascender)*scale, -float64(ext.Descender)*scale
	// Damaged fonts have any numbers. Real ones stay far below these.
	advance = min(max(advance, 1), 4*size+1)
	up, down = min(max(up, 0), 4*size), min(max(down, 0), 4*size)
	ext.LineGap = min(max(ext.LineGap, 0), 4*float32(face.Upem()))
	height := math.Round((up + down + float64(ext.LineGap)*scale) * spacing)
	m := Metrics{Width: max(int(math.Round(advance)), 1), Height: max(int(height), 1)}
	m.Baseline = int(math.Round((height-up-down)/2 + up))
	// A little more than the font says, as its lines are made for print.
	m.Line = max(int(math.Round(float64(face.LineMetric(font.UnderlineThickness))*scale*1.25)), 1)
	m.Line = min(m.Line, max(int(size/10), 1))
	pos := func(y float32) int { return int(math.Round(float64(m.Baseline) - float64(y)*scale)) }
	m.Underline = min(max(pos(face.LineMetric(font.UnderlinePosition)), m.Baseline+1), m.Height-m.Line)
	m.Strike = min(max(pos(face.LineMetric(font.StrikethroughPosition)), 0), m.Height-m.Line)
	return m
}

// Metrics returns the measures of a cell.
func (r *Rasterizer) Metrics() Metrics { return r.metrics }

func (r *Rasterizer) face(f *Font) *font.Face {
	face := r.faces[f]
	if face == nil {
		face = font.NewFace(f.font)
		r.faces[f] = face
	}
	return face
}

// Draw draws the text of a character that takes cells cells. It returns nil if
// there is nothing to see. Text without a font becomes a box.
func (r *Rasterizer) Draw(s string, st Style, cells int) *Image {
	f, imitate := r.family.find(s, st)
	if f == nil {
		return r.missing(cells)
	}
	var img *Image
	if !guard(func() { img = r.draw(f, []rune(s), imitate, cells) }) {
		// They may be left in any state.
		r.shaper = shaping.HarfbuzzShaper{}
		delete(r.faces, f)
		return r.missing(cells)
	}
	return img
}

func (r *Rasterizer) draw(f *Font, runes []rune, imitate Style, cells int) *Image {
	face := r.face(f)
	face.SetPpem(0, 0)
	run := r.shaper.Shape(shaping.Input{
		Text: runes, RunEnd: len(runes), Face: face, Size: fixed.Int26_6(math.Round(r.size * 64)),
		Direction: di.DirectionLTR, Script: script(runes), Language: "en",
	})
	if f.color {
		if img := r.pictures(face, &run, cells); img != nil {
			return img
		}
		if img := r.paintings(face, &run, cells); img != nil {
			return img
		}
	}

	width := float64(cells * r.metrics.Width)
	scale, shift := 1.0, 0.0
	if f != r.family.Regular && f != r.family.Bold && f != r.family.Italic && f != r.family.BoldItalic {
		// Another font has other widths: shrink what is too wide, and put the
		// rest in the middle.
		if adv := float64(run.Advance) / 64; adv > width {
			scale = width / adv
		} else if adv > 0 {
			shift = (width - adv) / 2
		}
	}
	r.path.Reset()
	em := r.size * scale / float64(face.Upem())
	x := shift
	for _, g := range run.Glyphs {
		o, ok := face.GlyphDataOutline(g.GlyphID)
		if ok {
			slant := 0.0
			if imitate&Italic != 0 {
				slant = 0.2
			}
			r.outline(o, x+float64(g.XOffset)/64*scale, float64(r.metrics.Baseline)-float64(g.YOffset)/64*scale, em, slant)
		}
		x += float64(g.Advance) / 64 * scale
	}
	return r.fill(cells, 1, imitate&Bold != 0)
}

// script returns the script of the first rune that has one.
func script(s []rune) language.Script {
	for _, r := range s {
		if sc := language.LookupScript(r); sc != language.Common && sc != language.Inherited {
			return sc
		}
	}
	return language.Latin
}

// outline adds a glyph with its origin at x, y to the path.
func (r *Rasterizer) outline(o font.GlyphOutline, x, y, scale, slant float64) {
	at := func(p opentype.SegmentPoint) (float32, float32) {
		return float32(x + (float64(p.X)+slant*float64(p.Y))*scale), float32(y - float64(p.Y)*scale)
	}
	for _, s := range o.Segments {
		x0, y0 := at(s.Args[0])
		switch s.Op {
		case opentype.SegmentOpMoveTo:
			r.path.MoveTo(x0, y0)
		case opentype.SegmentOpLineTo:
			r.path.LineTo(x0, y0)
		case opentype.SegmentOpQuadTo:
			x1, y1 := at(s.Args[1])
			r.path.QuadTo(x0, y0, x1, y1)
		case opentype.SegmentOpCubeTo:
			x1, y1 := at(s.Args[1])
			x2, y2 := at(s.Args[2])
			r.path.CubicTo(x0, y0, x1, y1, x2, y2)
		}
	}
}

// fill rasterizes the path. Text may stick out half a cell on both sides, but
// not into other rows. The path is stretched across by stretch.
func (r *Rasterizer) fill(cells int, stretch float64, bold bool) *Image {
	if r.path.Empty() {
		return nil
	}
	w := r.metrics.Width
	m := &mask{rect: image.Rect(-(w+1)/2, 0, cells*w+(w+1)/2, r.metrics.Height)}
	m.pix = make([]uint8, m.rect.Dx()*m.rect.Dy())
	r.raster.SetClip(m.rect)
	r.raster.Fill(&r.path, stilus.Matrix{stretch, 0, 0, 1, 0, 0}, stilus.NonZero, m)
	if bold {
		shift := stilus.Matrix{stretch, 0, 0, 1, max(r.size/28, 0.5), 0}
		r.raster.Fill(&r.path, shift, stilus.NonZero, m)
	}
	return m.image()
}

// missing draws an empty box for text that no font has.
func (r *Rasterizer) missing(cells int) *Image {
	m, w := r.metrics, float32(cells*r.metrics.Width)
	line := float32(m.Line)
	top, bottom := float32(m.Baseline)*0.3, float32(m.Baseline)
	r.path.Reset()
	r.path.Rect(line, top, w-2*line, line)
	r.path.Rect(line, bottom-line, w-2*line, line)
	r.path.Rect(line, top+line, line, bottom-top-2*line)
	r.path.Rect(w-2*line, top+line, line, bottom-top-2*line)
	return r.fill(cells, 1, false)
}

// mask collects coverage. What is drawn twice keeps the larger value.
type mask struct {
	rect image.Rectangle
	pix  []uint8
}

func (m *mask) BlitRun(y, x0, x1 int, alpha uint8) {
	for x := x0; x < x1; x++ {
		m.set(x, y, alpha)
	}
}

func (m *mask) BlitCoverage(y, x int, cov []uint8) {
	for i, a := range cov {
		m.set(x+i, y, a)
	}
}

func (m *mask) set(x, y int, a uint8) {
	p := &m.pix[(y-m.rect.Min.Y)*m.rect.Dx()+x-m.rect.Min.X]
	*p = max(*p, a)
}

// image returns the mask cut to what is not empty.
func (m *mask) image() *Image {
	w := m.rect.Dx()
	ink := image.Rectangle{}
	for i, a := range m.pix {
		if a != 0 {
			x, y := i%w, i/w
			ink = ink.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	if ink.Empty() {
		return nil
	}
	out := make([]uint8, 0, ink.Dx()*ink.Dy())
	for y := ink.Min.Y; y < ink.Max.Y; y++ {
		out = append(out, m.pix[y*w+ink.Min.X:y*w+ink.Max.X]...)
	}
	return &Image{Rect: ink.Add(m.rect.Min), Alpha: out}
}

// picture returns a glyph that is a bitmap, or nil. Fonts do not have every
// glyph in every size, so it also looks in the larger ones.
func (r *Rasterizer) picture(face *font.Face, g font.GID) image.Image {
	for _, ppem := range [...]int{min(r.metrics.Height, maxGlyph), 64, 96, 136, 160, 256, 512} {
		if ppem < r.metrics.Height && ppem != maxGlyph {
			continue
		}
		face.SetPpem(uint16(ppem), uint16(ppem))
		b, ok := face.GlyphDataBitmap(g)
		if !ok || b.Format != font.PNG {
			continue
		}
		conf, err := png.DecodeConfig(bytes.NewReader(b.Data))
		if err != nil || conf.Width > maxGlyph || conf.Height > maxGlyph || conf.Width == 0 || conf.Height == 0 {
			continue
		}
		if img, err := png.Decode(bytes.NewReader(b.Data)); err == nil {
			return img
		}
	}
	return nil
}

// pictures draws glyphs that are bitmaps, as large as the cells allow. Some
// emoji are several pictures on top of each other. It returns nil if there are
// none.
func (r *Rasterizer) pictures(face *font.Face, run *shaping.Output, cells int) *Image {
	type layer struct {
		img image.Image
		at  float64 // in em
	}
	var layers []layer
	pen, lo, hi := 0.0, math.Inf(1), math.Inf(-1)
	for _, g := range run.Glyphs {
		at := (pen + float64(g.XOffset)) / (r.size * 64)
		pen += float64(g.Advance)
		if img := r.picture(face, g.GlyphID); img != nil && len(layers) < 16 {
			layers = append(layers, layer{img, at})
			lo, hi = min(lo, at), max(hi, at+1)
		}
	}
	var out *Image
	w, h := float64(cells*r.metrics.Width), float64(r.metrics.Height)
	for _, l := range layers {
		b := l.img.Bounds()
		// A picture is one em wide.
		scale := min(w/((hi-lo)*float64(b.Dx())), h/float64(b.Dy()))
		dw, dh := max(int(float64(b.Dx())*scale), 1), max(int(float64(b.Dy())*scale), 1)
		x := int((w-(hi-lo)*float64(dw))/2 + (l.at-lo)*float64(dw))
		next := &Image{Rect: image.Rect(0, 0, dw, dh).Add(image.Pt(x, (int(h)-dh)/2)), Pix: resize(l.img, dw, dh)}
		if out == nil {
			out = next
		} else {
			out = over(out, next)
		}
	}
	return out
}

// over puts b on top of a.
func over(a, b *Image) *Image {
	rect := a.Rect.Union(b.Rect)
	out := &Image{Rect: rect, Pix: make([]uint8, rect.Dx()*rect.Dy()*4)}
	for _, l := range []*Image{a, b} {
		w := l.Rect.Dx() * 4
		for y := range l.Rect.Dy() {
			from := l.Pix[y*w : (y+1)*w]
			at := ((y+l.Rect.Min.Y-rect.Min.Y)*rect.Dx() + l.Rect.Min.X - rect.Min.X) * 4
			to := out.Pix[at : at+w]
			for i := 0; i < w; i += 4 {
				rest := 255 - int(from[i+3])
				for c := range 4 {
					to[i+c] = uint8(min(int(from[i+c])+(int(to[i+c])*rest+127)/255, 255))
				}
			}
		}
	}
	return out
}

// resize scales src to w by h pixels, each the mean of the area it covers, and
// returns premultiplied RGBA.
func resize(src image.Image, w, h int) []uint8 {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	in := make([]float32, sw*sh*4)
	for y := range sh {
		for x := range sw {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			p := in[(y*sw+x)*4:]
			p[0], p[1], p[2], p[3] = float32(r), float32(g), float32(bl), float32(a)
		}
	}
	across := scaleLines(in, sw, sh, w)  // sh lines of w, turned: w lines of sh
	down := scaleLines(across, sh, w, h) // and back: h lines of w
	out := make([]uint8, w*h*4)
	for i, v := range down {
		out[i] = uint8(min(max(v/257+0.5, 0), 255))
	}
	return out
}

// scaleLines scales n lines of w pixels to to pixels and swaps the axes.
func scaleLines(in []float32, w, n, to int) []float32 {
	out := make([]float32, to*n*4)
	step := float64(w) / float64(to)
	for x := range to {
		lo, hi := float64(x)*step, float64(x+1)*step
		if step < 1 { // larger than the picture: take the nearest
			mid := math.Floor((lo + hi) / 2)
			lo, hi = mid, mid+1
		}
		for i := int(lo); i < w && float64(i) < hi; i++ {
			share := float32((min(hi, float64(i+1)) - max(lo, float64(i))) / (hi - lo))
			for y := range n {
				s, d := in[(y*w+i)*4:], out[(x*n+y)*4:]
				for c := range 4 {
					d[c] += s[c] * share
				}
			}
		}
	}
	return out
}
