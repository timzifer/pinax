package text

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/go-text/typesetting/shaping"
	"github.com/timzifer/stilus"
)

// Limits for one emoji. A few bytes in a font can describe endless painting.
const (
	maxPaints     = 4096
	maxPaintDepth = 32
	maxComposites = 64
)

// painter draws the glyphs of a COLR table, version 0 and 1. Variations are
// left at their defaults.
type painter struct {
	face   *font.Face
	rect   image.Rectangle
	paints int
	groups int
}

// paintings draws glyphs that are made of coloured shapes, as large as the
// cells allow. It returns nil if there are none.
func (r *Rasterizer) paintings(face *font.Face, run *shaping.Output, cells int) *Image {
	type glyph struct {
		paint tables.PaintTable
		gid   font.GID
		x, y  float64
	}
	var glyphs []glyph
	unit := float64(face.Upem()) / (r.size * 64) // font units
	pen, top, bottom := 0.0, math.Inf(-1), math.Inf(1)
	for _, g := range run.Glyphs {
		x, y := (pen+float64(g.XOffset))*unit, float64(g.YOffset)*unit
		pen += float64(g.Advance)
		c, ok := face.GlyphDataColor(g.GlyphID)
		if !ok || len(glyphs) == 16 {
			continue
		}
		glyphs = append(glyphs, glyph{c.Paint, g.GlyphID, x, y})
		if _, y0, _, y1, ok := clipBox(face, g.GlyphID); ok {
			top, bottom = max(top, y+y1), min(bottom, y+y0)
		}
	}
	if len(glyphs) == 0 || pen <= 0 {
		return nil
	}
	if top <= bottom {
		ext, _ := face.FontHExtents()
		top, bottom = float64(ext.Ascender), float64(ext.Descender)
	}
	if top <= bottom {
		return nil
	}
	w, h := float64(cells*r.metrics.Width), float64(r.metrics.Height)
	scale := min(w/(pen*unit), h/(top-bottom))
	left, base := (w-pen*unit*scale)/2, (h-(top-bottom)*scale)/2+top*scale

	p := &painter{face: face, rect: image.Rect(0, 0, int(w), int(h))}
	img := image.NewRGBA(p.rect)
	cv := stilus.NewCanvas(img)
	for _, g := range glyphs {
		m := stilus.Matrix{scale, 0, 0, -scale, left + g.x*scale, base - g.y*scale}
		p.glyph(cv, g.paint, g.gid, m, 0)
	}
	return &Image{Rect: p.rect, Pix: img.Pix}
}

func clipBox(face *font.Face, g font.GID) (x0, y0, x1, y1 float64, ok bool) {
	box, ok := face.COLR.ClipList.Search(tables.GlyphID(g))
	if !ok {
		return 0, 0, 0, 0, false
	}
	switch b := box.(type) {
	case tables.ClipBoxFormat1:
		return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
	case tables.ClipBoxFormat2:
		return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
	}
	return 0, 0, 0, 0, false
}

// glyph paints a colour glyph within its box.
func (p *painter) glyph(cv *stilus.Canvas, paint tables.PaintTable, g font.GID, m stilus.Matrix, depth int) {
	if x0, y0, x1, y1, ok := clipBox(p.face, g); ok {
		var box stilus.Path
		box.Rect(float32(x0), float32(y0), float32(x1-x0), float32(y1-y0))
		cv.ClipPath(&box, m, stilus.NonZero)
		defer cv.PopClip()
	}
	p.paint(cv, paint, m, depth)
}

func (p *painter) paint(cv *stilus.Canvas, paint tables.PaintTable, m stilus.Matrix, depth int) {
	if p.paints++; p.paints > maxPaints || depth > maxPaintDepth {
		return
	}
	depth++
	if child, t, ok := transform(paint); ok {
		p.paint(cv, child, t.Mul(m), depth)
		return
	}
	switch t := paint.(type) {
	case tables.PaintColrLayers:
		layers, err := p.face.COLR.LayerList.Resolve(t)
		if err != nil {
			return
		}
		for _, l := range layers {
			p.paint(cv, l, m, depth)
		}
	case tables.PaintColrLayersResolved:
		for _, l := range t {
			path := p.outline(font.GID(l.GlyphID))
			cv.Fill(path, m, stilus.NonZero, &stilus.Paint{Color: p.color(l.PaletteIndex, 1).rgba()})
		}
	case tables.PaintColrGlyph:
		if c, ok := p.face.GlyphDataColor(font.GID(t.GlyphID)); ok {
			p.glyph(cv, c.Paint, font.GID(t.GlyphID), m, depth)
		}
	case tables.PaintGlyph:
		path := p.outline(font.GID(t.GlyphID))
		if fill, ok := p.source(t.Paint, m); ok {
			if fill != nil {
				cv.Fill(path, m, stilus.NonZero, fill)
			}
			return
		}
		cv.ClipPath(path, m, stilus.NonZero)
		p.paint(cv, t.Paint, m, depth)
		cv.PopClip()
	case tables.PaintComposite:
		if p.groups++; p.groups > maxComposites {
			return
		}
		src, back := image.NewRGBA(p.rect), image.NewRGBA(p.rect)
		p.paint(stilus.NewCanvas(back), t.BackdropPaint, m, depth)
		p.paint(stilus.NewCanvas(src), t.SourcePaint, m, depth)
		composite(back, src, t.CompositeMode)
		p.fill(cv, &stilus.Paint{Shader: layer{back}})
	default:
		if fill, ok := p.source(paint, m); ok && fill != nil {
			p.fill(cv, fill)
		}
	}
}

// fill paints everything inside of the clip.
func (p *painter) fill(cv *stilus.Canvas, paint *stilus.Paint) {
	var all stilus.Path
	all.Rect(0, 0, float32(p.rect.Dx()), float32(p.rect.Dy()))
	cv.Fill(&all, stilus.Identity, stilus.NonZero, paint)
}

func (p *painter) outline(g font.GID) *stilus.Path {
	r := Rasterizer{}
	if o, ok := p.face.GlyphDataOutline(g); ok {
		r.outline(o, 0, 0, 1, 0)
	}
	// The path is upside down now, and the matrix expects it the right way up.
	for i := range r.path.Points {
		r.path.Points[i].Y = -r.path.Points[i].Y
	}
	return &r.path
}

// transform returns the matrix of a paint that only moves another one.
func transform(paint tables.PaintTable) (tables.PaintTable, stilus.Matrix, bool) {
	scale := func(x, y tables.Coord) stilus.Matrix { return stilus.Scale(unit(x), unit(y)) }
	rotate := func(a tables.Coord) stilus.Matrix { return stilus.Rotate(unit(a) * math.Pi) }
	skew := func(x, y tables.Coord) stilus.Matrix {
		return stilus.Matrix{1, math.Tan(unit(y) * math.Pi), -math.Tan(unit(x) * math.Pi), 1, 0, 0}
	}
	around := func(m stilus.Matrix, x, y int16) stilus.Matrix {
		return stilus.Translate(-float64(x), -float64(y)).Mul(m).Mul(stilus.Translate(float64(x), float64(y)))
	}
	switch t := paint.(type) {
	case tables.PaintTransform:
		a := t.Transform
		return t.Paint, stilus.Matrix{float64(a.Xx), float64(a.Yx), float64(a.Xy), float64(a.Yy), float64(a.Dx), float64(a.Dy)}, true
	case tables.PaintVarTransform:
		a := t.Transform
		return t.Paint, stilus.Matrix{float64(a.Xx), float64(a.Yx), float64(a.Xy), float64(a.Yy), float64(a.Dx), float64(a.Dy)}, true
	case tables.PaintTranslate:
		return t.Paint, stilus.Translate(float64(t.Dx), float64(t.Dy)), true
	case tables.PaintVarTranslate:
		return t.Paint, stilus.Translate(float64(t.Dx), float64(t.Dy)), true
	case tables.PaintScale:
		return t.Paint, scale(t.ScaleX, t.ScaleY), true
	case tables.PaintVarScale:
		return t.Paint, scale(t.ScaleX, t.ScaleY), true
	case tables.PaintScaleAroundCenter:
		return t.Paint, around(scale(t.ScaleX, t.ScaleY), t.CenterX, t.CenterY), true
	case tables.PaintVarScaleAroundCenter:
		return t.Paint, around(scale(t.ScaleX, t.ScaleY), t.CenterX, t.CenterY), true
	case tables.PaintScaleUniform:
		return t.Paint, scale(t.Scale, t.Scale), true
	case tables.PaintVarScaleUniform:
		return t.Paint, scale(t.Scale, t.Scale), true
	case tables.PaintScaleUniformAroundCenter:
		return t.Paint, around(scale(t.Scale, t.Scale), t.CenterX, t.CenterY), true
	case tables.PaintVarScaleUniformAroundCenter:
		return t.Paint, around(scale(t.Scale, t.Scale), t.CenterX, t.CenterY), true
	case tables.PaintRotate:
		return t.Paint, rotate(t.Angle), true
	case tables.PaintVarRotate:
		return t.Paint, rotate(t.Angle), true
	case tables.PaintRotateAroundCenter:
		return t.Paint, around(rotate(t.Angle), t.CenterX, t.CenterY), true
	case tables.PaintVarRotateAroundCenter:
		return t.Paint, around(rotate(t.Angle), t.CenterX, t.CenterY), true
	case tables.PaintSkew:
		return t.Paint, skew(t.XSkewAngle, t.YSkewAngle), true
	case tables.PaintVarSkew:
		return t.Paint, skew(t.XSkewAngle, t.YSkewAngle), true
	case tables.PaintSkewAroundCenter:
		return t.Paint, around(skew(t.XSkewAngle, t.YSkewAngle), t.CenterX, t.CenterY), true
	case tables.PaintVarSkewAroundCenter:
		return t.Paint, around(skew(t.XSkewAngle, t.YSkewAngle), t.CenterX, t.CenterY), true
	}
	return nil, stilus.Identity, false
}

// unit returns the value of a number with 14 bits after the point.
func unit(c tables.Coord) float64 { return float64(c) / (1 << 14) }

// source returns the paint for solid colours and gradients, and false for
// anything else. The paint is nil if there is nothing to paint.
func (p *painter) source(paint tables.PaintTable, m stilus.Matrix) (*stilus.Paint, bool) {
	inv, regular := m.Invert()
	g := &gradient{inv: inv}
	ok := false
	switch t := paint.(type) {
	case tables.PaintSolid:
		return &stilus.Paint{Color: p.color(t.PaletteIndex, unit(t.Alpha)).rgba()}, true
	case tables.PaintVarSolid:
		return &stilus.Paint{Color: p.color(t.PaletteIndex, unit(t.Alpha)).rgba()}, true
	case tables.PaintLinearGradient:
		ok = g.line(p, t.ColorLine) && g.linear(t.X0, t.Y0, t.X1, t.Y1, t.X2, t.Y2)
	case tables.PaintVarLinearGradient:
		ok = g.line(p, plain(t.ColorLine)) && g.linear(t.X0, t.Y0, t.X1, t.Y1, t.X2, t.Y2)
	case tables.PaintRadialGradient:
		ok = g.line(p, t.ColorLine) && g.radial(t.X0, t.Y0, t.Radius0, t.X1, t.Y1, t.Radius1)
	case tables.PaintVarRadialGradient:
		ok = g.line(p, plain(t.ColorLine)) && g.radial(t.X0, t.Y0, t.Radius0, t.X1, t.Y1, t.Radius1)
	case tables.PaintSweepGradient:
		ok = g.line(p, t.ColorLine) && g.sweep(t.CenterX, t.CenterY, t.StartAngle, t.EndAngle)
	case tables.PaintVarSweepGradient:
		ok = g.line(p, plain(t.ColorLine)) && g.sweep(t.CenterX, t.CenterY, t.StartAngle, t.EndAngle)
	default:
		return nil, false
	}
	if !ok || !regular {
		return nil, true
	}
	return &stilus.Paint{Shader: g}, true
}

func plain(l tables.VarColorLine) tables.ColorLine {
	out := tables.ColorLine{Extend: l.Extend}
	for _, s := range l.ColorStops {
		out.ColorStops = append(out.ColorStops, tables.ColorStop{StopOffset: s.StopOffset, PaletteIndex: s.PaletteIndex, Alpha: s.Alpha})
	}
	return out
}

// ink is a premultiplied colour, from 0 to 1.
type ink [4]float64

func (c ink) rgba() color.RGBA {
	b := func(v float64) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }
	return color.RGBA{b(c[0]), b(c[1]), b(c[2]), b(c[3])}
}

// color returns a colour of the first palette. The text colour is not known
// here, as emoji are kept for all of them; a grey is seen on any background.
func (p *painter) color(i uint16, alpha float64) ink {
	c := tables.ColorRecord{Red: 128, Green: 128, Blue: 128, Alpha: 255}
	if i != 0xFFFF {
		if len(p.face.CPAL) == 0 || int(i) >= len(p.face.CPAL[0]) {
			return ink{}
		}
		c = p.face.CPAL[0][i]
	}
	a := float64(c.Alpha) / 255 * min(max(alpha, 0), 1)
	return ink{float64(c.Red) / 255 * a, float64(c.Green) / 255 * a, float64(c.Blue) / 255 * a, a}
}

// gradient is a shader for the three kinds of gradients.
type gradient struct {
	inv    stilus.Matrix // pixels to font units
	at     func(x, y float64) (t float64, ok bool)
	extend tables.Extend
	stops  []stop
}

type stop struct {
	at  float64
	ink ink
}

func (g *gradient) line(p *painter, l tables.ColorLine) bool {
	g.extend = l.Extend
	for _, s := range l.ColorStops {
		g.stops = append(g.stops, stop{unit(s.StopOffset), p.color(s.PaletteIndex, unit(s.Alpha))})
	}
	slices.SortStableFunc(g.stops, func(a, b stop) int {
		switch {
		case a.at < b.at:
			return -1
		case a.at > b.at:
			return 1
		}
		return 0
	})
	n := len(g.stops)
	// Nothing can be repeated if all stops are in the same place.
	return n > 0 && (g.extend == tables.ExtendPad || g.stops[0].at < g.stops[n-1].at)
}

func (g *gradient) linear(ax, ay, bx, by, cx, cy int16) bool {
	x0, y0 := float64(ax), float64(ay)
	dx, dy := float64(bx)-x0, float64(by)-y0
	rx, ry := float64(cx)-x0, float64(cy)-y0
	// The colours change at a right angle to the line to the third point.
	nx, ny := -ry, rx
	along := dx*nx + dy*ny
	if along == 0 {
		return false
	}
	g.at = func(x, y float64) (float64, bool) { return ((x-x0)*nx + (y-y0)*ny) / along, true }
	return true
}

func (g *gradient) radial(ax, ay int16, ar uint16, bx, by int16, br uint16) bool {
	x0, y0, r0 := float64(ax), float64(ay), float64(ar)
	dx, dy, dr := float64(bx)-x0, float64(by)-y0, float64(br)-r0
	if dx == 0 && dy == 0 && dr == 0 {
		return false
	}
	a := dx*dx + dy*dy - dr*dr
	// The largest t whose circle, with a radius of at least 0, meets x, y.
	g.at = func(x, y float64) (float64, bool) {
		x, y = x-x0, y-y0
		b, c := x*dx+y*dy+r0*dr, x*x+y*y-r0*r0
		if a == 0 {
			t := c / (2 * b)
			return t, b != 0 && r0+t*dr >= 0
		}
		d := b*b - a*c
		if d < 0 {
			return 0, false
		}
		d = math.Sqrt(d)
		t, other := (b+d)/a, (b-d)/a
		if t < other {
			t, other = other, t
		}
		if r0+t*dr >= 0 {
			return t, true
		}
		return other, r0+other*dr >= 0
	}
	return true
}

func (g *gradient) sweep(cx, cy int16, from, to tables.Coord) bool {
	x0, y0, start, end := float64(cx), float64(cy), (unit(from)+1)/2, (unit(to)+1)/2
	if start == end && g.extend != tables.ExtendPad {
		return false
	}
	g.at = func(x, y float64) (float64, bool) {
		turn := math.Atan2(y-y0, x-x0) / (2 * math.Pi)
		if turn < 0 {
			turn++
		}
		if start == end {
			return math.Copysign(math.Inf(1), turn-start), true
		}
		return (turn - start) / (end - start), true
	}
	return true
}

func (g *gradient) color(t float64) ink {
	lo, hi := g.stops[0].at, g.stops[len(g.stops)-1].at
	if g.extend != tables.ExtendPad {
		turn := (t - lo) / (hi - lo)
		n := math.Floor(turn)
		turn -= n
		if g.extend == tables.ExtendReflect && math.Mod(n, 2) != 0 {
			turn = 1 - turn
		}
		t = lo + turn*(hi-lo)
	}
	i := 0
	for i < len(g.stops) && g.stops[i].at <= t {
		i++
	}
	if i == 0 {
		return g.stops[0].ink
	}
	if i == len(g.stops) {
		return g.stops[i-1].ink
	}
	a, b := g.stops[i-1], g.stops[i]
	f := (t - a.at) / (b.at - a.at)
	for c := range a.ink {
		a.ink[c] += (b.ink[c] - a.ink[c]) * f
	}
	return a.ink
}

func (g *gradient) ShadeSpan(y, x int, dst []uint32) {
	for i := range dst {
		dst[i] = 0
		if t, ok := g.at(g.inv.Apply(float64(x+i)+0.5, float64(y)+0.5)); ok && !math.IsNaN(t) {
			dst[i] = stilus.PackRGBA(g.color(t).rgba())
		}
	}
}

// layer is a shader that shows a picture where it is.
type layer struct{ img *image.RGBA }

func (l layer) ShadeSpan(y, x int, dst []uint32) {
	for i := range dst {
		dst[i] = stilus.PackRGBA(l.img.RGBAAt(x+i, y))
	}
}

var blends = map[tables.CompositeMode]stilus.BlendMode{
	tables.CompositeScreen: stilus.BlendScreen, tables.CompositeOverlay: stilus.BlendOverlay,
	tables.CompositeDarken: stilus.BlendDarken, tables.CompositeLighten: stilus.BlendLighten,
	tables.CompositeColorDodge: stilus.BlendColorDodge, tables.CompositeColorBurn: stilus.BlendColorBurn,
	tables.CompositeHardLight: stilus.BlendHardLight, tables.CompositeSoftLight: stilus.BlendSoftLight,
	tables.CompositeDifference: stilus.BlendDifference, tables.CompositeExclusion: stilus.BlendExclusion,
	tables.CompositeMultiply: stilus.BlendMultiply, tables.CompositeHslHue: stilus.BlendHue,
	tables.CompositeHslSaturation: stilus.BlendSaturation, tables.CompositeHslColor: stilus.BlendColor,
	tables.CompositeHslLuminosity: stilus.BlendLuminosity,
}

// composite puts src on dst, which are of the same size, into dst.
func composite(dst, src *image.RGBA, mode tables.CompositeMode) {
	blend, blends := blends[mode]
	for i := 0; i < len(dst.Pix); i += 4 {
		var s, d ink
		for c := range 4 {
			s[c], d[c] = float64(src.Pix[i+c])/255, float64(dst.Pix[i+c])/255
		}
		var fs, fd float64 // the share of each
		switch mode {
		case tables.CompositeClear:
		case tables.CompositeSrc:
			fs = 1
		case tables.CompositeDest:
			fd = 1
		case tables.CompositeDestOver:
			fs, fd = 1-d[3], 1
		case tables.CompositeSrcIn:
			fs = d[3]
		case tables.CompositeDestIn:
			fd = s[3]
		case tables.CompositeSrcOut:
			fs = 1 - d[3]
		case tables.CompositeDestOut:
			fd = 1 - s[3]
		case tables.CompositeSrcAtop:
			fs, fd = d[3], 1-s[3]
		case tables.CompositeDestAtop:
			fs, fd = 1-d[3], s[3]
		case tables.CompositeXor:
			fs, fd = 1-d[3], 1-s[3]
		case tables.CompositePlus:
			fs, fd = 1, 1
		default:
			fs, fd = 1, 1-s[3]
		}
		var out ink
		for c := range 4 {
			out[c] = s[c]*fs + d[c]*fd
		}
		if blends && s[3] > 0 && d[3] > 0 {
			var cs, cd [3]float64
			for c := range 3 {
				cs[c], cd[c] = s[c]/s[3], d[c]/d[3]
			}
			for c, b := range stilus.Blend(blend, cd, cs) {
				out[c] = s[c]*(1-d[3]) + d[c]*(1-s[3]) + s[3]*d[3]*b
			}
		}
		px := out.rgba()
		dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = px.R, px.G, px.B, px.A
	}
}
