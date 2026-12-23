package text

import (
	"image"
	"image/color"
	"math"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/raster"
	"github.com/timzifer/forma/shaping"
	"github.com/timzifer/stilus"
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
	shaper  shaping.Shaper
	glyphs  []shaping.Glyph
	raster  *stilus.Rasterizer
	outline font.Outline
	path    stilus.Path
	colors  raster.Renderer
}

// NewRasterizer returns a rasterizer for fonts of size pixels per em. The line
// height is multiplied by spacing.
func NewRasterizer(f Family, size, spacing float64) *Rasterizer {
	r := &Rasterizer{family: f, size: size, raster: stilus.NewRasterizer(image.Rectangle{})}
	r.colors.ColorBytes = -1 // who asks for an emoji keeps it
	r.metrics = r.measure(f.Regular.font, spacing)
	return r
}

func (r *Rasterizer) measure(f *font.Font, spacing float64) Metrics {
	size := r.size
	scale := size / float64(f.UnitsPerEm())
	advance := size * 0.6
	if g := f.Glyph('0'); g != 0 {
		advance = float64(f.Advance(g)) * scale
	}
	ext := f.Metrics()
	up, down := float64(ext.Ascent)*scale, -float64(ext.Descent)*scale
	// Damaged fonts have any numbers. Real ones stay far below these.
	advance = min(max(advance, 1), 4*size+1)
	up, down = min(max(up, 0), 4*size), min(max(down, 0), 4*size)
	gap := min(max(float64(ext.LineGap)*scale, 0), 4*size)
	height := math.Round((up + down + gap) * spacing)
	m := Metrics{Width: max(int(math.Round(advance)), 1), Height: max(int(height), 1)}
	m.Baseline = int(math.Round((height-up-down)/2 + up))
	// A little more than the font says, as its lines are made for print.
	m.Line = max(int(math.Round(float64(ext.UnderlineThickness)*scale*1.25)), 1)
	m.Line = min(m.Line, max(int(size/10), 1))
	pos := func(y float32) int { return int(math.Round(float64(m.Baseline) - float64(y)*scale)) }
	m.Underline = min(max(pos(ext.UnderlinePosition), m.Baseline+1), m.Height-m.Line)
	m.Strike = min(max(pos(ext.StrikeoutPosition), 0), m.Height-m.Line)
	return m
}

// Metrics returns the measures of a cell.
func (r *Rasterizer) Metrics() Metrics { return r.metrics }

// Draw draws the text of a character that takes cells cells. It returns nil if
// there is nothing to see. Text without a font becomes a box.
func (r *Rasterizer) Draw(s string, st Style, cells int) *Image {
	f, imitate := r.family.find(s, st)
	if f == nil {
		return r.missing(cells)
	}
	advance := r.shape(f.font, s)
	if f.Color() {
		if img := r.picture(f.font, advance, cells); img != nil {
			return img
		}
	}

	width := float64(cells * r.metrics.Width)
	em, shift := r.size/float64(f.font.UnitsPerEm()), 0.0
	if f != r.family.Regular && f != r.family.Bold && f != r.family.Italic && f != r.family.BoldItalic {
		// Another font has other widths: shrink what is too wide, and put the
		// rest in the middle.
		if adv := float64(advance) * em; adv > width {
			em = width / float64(advance)
		} else if adv > 0 {
			shift = (width - adv) / 2
		}
	}
	r.path.Reset()
	x := 0
	for i := range r.glyphs {
		g := &r.glyphs[i]
		r.add(f.font, g, x, shift, em, imitate)
		x += int(g.XAdvance)
	}
	return r.fill(cells, 1)
}

// shape puts the glyphs for s into r.glyphs and returns their width.
func (r *Rasterizer) shape(f *font.Font, s string) (advance int) {
	r.glyphs = r.shaper.Shape(r.glyphs[:0], &shaping.Input{Font: f, Text: s, Script: shaping.ScriptOf(s), Language: "en", Size: float32(r.size)})
	for i := range r.glyphs {
		advance += int(r.glyphs[i].XAdvance)
	}
	return advance
}

// add adds a glyph to the path, with the pen at x units, of em pixels each,
// behind shift.
func (r *Rasterizer) add(f *font.Font, g *shaping.Glyph, x int, shift, em float64, imitate Style) {
	if !f.Outline(&r.outline, g.GID) {
		return
	}
	if imitate&Bold != 0 {
		r.outline.Embolden(float32(max(1.0/20, 0.7/r.size) * float64(f.UnitsPerEm())))
	}
	slant := 0.0
	if imitate&Italic != 0 {
		slant = 0.2
	}
	left, base := shift+float64(x+int(g.XOffset))*em, float64(r.metrics.Baseline)-float64(g.YOffset)*em
	from := len(r.path.Points)
	raster.Append(&r.path, &r.outline)
	for i := range r.path.Points[from:] {
		p := &r.path.Points[from+i]
		p.X, p.Y = float32(left+(float64(p.X)+slant*float64(p.Y))*em), float32(base-float64(p.Y)*em)
	}
}

// picture draws the glyphs of an emoji font, as large as the cells allow. It
// returns nil if they have no colours.
func (r *Rasterizer) picture(f *font.Font, advance, cells int) *Image {
	top, bottom, any := float32(math.Inf(-1)), float32(math.Inf(1)), false
	for i := range r.glyphs {
		g := &r.glyphs[i]
		if _, ok := f.Bitmap(g.GID, 64); !ok && !f.HasPaint(g.GID) {
			continue
		}
		any = true
		if b, ok := f.Extents(&r.outline, g.GID); ok && b.Y0 < b.Y1 {
			top, bottom = max(top, float32(g.YOffset)+b.Y1), min(bottom, float32(g.YOffset)+b.Y0)
		}
	}
	if !any || advance <= 0 {
		return nil
	}
	if top <= bottom {
		m := f.Metrics()
		top, bottom = m.Ascent, m.Descent
	}
	if top <= bottom {
		return nil
	}
	w, h := float64(cells*r.metrics.Width), float64(r.metrics.Height)
	scale := min(w/float64(advance), h/float64(top-bottom))
	left, base := (w-float64(advance)*scale)/2, (h-float64(top-bottom)*scale)/2+float64(top)*scale

	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	c := stilus.NewCanvas(img)
	// The text colour is not known here, as emoji are kept for all of them; a
	// grey is seen on any background.
	grey := &stilus.Paint{Color: color.RGBA{128, 128, 128, 255}}
	x := 0
	for i := range r.glyphs[:min(len(r.glyphs), 16)] {
		g := &r.glyphs[i]
		at := stilus.Translate(left+float64(x+int(g.XOffset))*scale, base-float64(g.YOffset)*scale)
		r.colors.DrawGlyph(c, f, g.GID, float32(scale*float64(f.UnitsPerEm())), 0, 0, at, grey)
		x += int(g.XAdvance)
	}
	return &Image{Rect: img.Rect, Pix: img.Pix}
}

// fill rasterizes the path. Text may stick out half a cell on both sides, but
// not into other rows. The path is stretched across by stretch.
func (r *Rasterizer) fill(cells int, stretch float64) *Image {
	if r.path.Empty() {
		return nil
	}
	w := r.metrics.Width
	m := &mask{rect: image.Rect(-(w+1)/2, 0, cells*w+(w+1)/2, r.metrics.Height)}
	m.pix = make([]uint8, m.rect.Dx()*m.rect.Dy())
	r.raster.SetClip(m.rect)
	r.raster.Fill(&r.path, stilus.Matrix{stretch, 0, 0, 1, 0, 0}, stilus.NonZero, m)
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
	return r.fill(cells, 1)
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
