package render

import (
	"encoding/binary"
	"image"
	"math"
	"slices"

	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
	"github.com/timzifer/pinax/vec"
)

// hline fills pixels x0 to x1-1 of a line.
func hline(line []uint8, x0, x1 int, c uint32) {
	x0, x1 = max(x0, 0), min(x1, len(line)/4)
	if x0 >= x1 {
		return
	}
	p := line[x0*4 : x1*4]
	binary.LittleEndian.PutUint32(p, c)
	for n := 4; n < len(p); n *= 2 {
		copy(p[n:], p[:n])
	}
}

// line returns the pixels of the area of dst in one line.
func (r *Renderer) line(dst *image.RGBA, area image.Rectangle, y int) []uint8 {
	o := dst.PixOffset(dst.Rect.Min.X+area.Min.X, dst.Rect.Min.Y+area.Min.Y+y)
	return dst.Pix[o : o+area.Dx()*4 : o+area.Dx()*4]
}

func (r *Renderer) fillMargin(dst *image.RGBA, all image.Rectangle) {
	pad := r.opt.Padding
	if pad == 0 {
		return
	}
	for y := range all.Dy() {
		line := r.line(dst, all, y)
		if y < pad || y >= all.Dy()-pad {
			hline(line, 0, all.Dx(), r.margin)
			continue
		}
		hline(line, 0, pad, r.margin)
		hline(line, all.Dx()-pad, all.Dx(), r.margin)
	}
}

// drawRows draws every n-th of the rows that changed, from the w-th on.
func (r *Renderer) drawRows(dst *image.RGBA, w, n int) {
	i := 0
	for y, dirty := range r.dirty {
		if !dirty {
			continue
		}
		if i%n == w {
			r.drawRow(dst, y)
		}
		i++
	}
}

func (r *Renderer) drawRow(dst *image.RGBA, y int) {
	row := r.now[y*r.cols : (y+1)*r.cols]
	cw, ch, pad := r.m.Width, r.m.Height, r.opt.Padding
	area := image.Rect(pad, pad+y*ch, pad+r.cols*cw, pad+(y+1)*ch)
	images := r.nowImages[y]
	if len(images) > 0 && slices.ContainsFunc(images, func(p part) bool { return p.z < screen.DeepImage }) {
		// These are behind all backgrounds but the default one.
		for i := range ch {
			hline(r.line(dst, area, i), 0, len(row)*cw, r.margin)
		}
		r.drawImages(dst, area, images, math.MinInt32, screen.DeepImage-1)
		for x := range row {
			if row[x].bg != r.margin {
				r.fill(dst, area, x*cw, 0, (x+1)*cw, ch, row[x].bg)
			}
		}
	} else {
		top := r.line(dst, area, 0)
		for x := 0; x < len(row); {
			from := x
			for x++; x < len(row) && row[x].bg == row[from].bg; x++ {
			}
			hline(top, from*cw, x*cw, row[from].bg)
		}
		for i := 1; i < ch; i++ {
			copy(r.line(dst, area, i), top)
		}
	}
	r.drawImages(dst, area, images, screen.DeepImage, -1)
	for x := range row {
		if l := &row[x]; l.deco&decoUnderline != 0 {
			r.underline(dst, area, x, l)
		}
	}
	for x := range row {
		if l := &row[x]; l.glyph != nil {
			r.blend(dst, area, x*cw, l.glyph, l.fg)
		}
	}
	for x := range row {
		if l := &row[x]; l.deco&^decoUnderline != 0 {
			r.decorate(dst, area, x, l)
		}
	}
	r.drawImages(dst, area, images, 0, math.MaxInt32)
}

// blend draws g with its cell at x.
func (r *Renderer) blend(dst *image.RGBA, area image.Rectangle, x int, g *text.Image, fg uint32) {
	rect := g.Rect.Add(image.Pt(x, 0))
	in := rect.Intersect(image.Rect(0, 0, area.Dx(), area.Dy()))
	if in.Empty() {
		return
	}
	w := rect.Dx()
	at := (in.Min.Y-rect.Min.Y)*w + in.Min.X - rect.Min.X
	if g.Pix == nil {
		o := dst.PixOffset(dst.Rect.Min.X+area.Min.X+in.Min.X, dst.Rect.Min.Y+area.Min.Y+in.Min.Y)
		vec.Cover(dst.Pix[o:], dst.Stride, g.Alpha[at:], w, in.Dx(), in.Dy(), fg)
		return
	}
	for y := in.Min.Y; y < in.Max.Y; y++ {
		vec.Over(r.line(dst, area, y)[in.Min.X*4:in.Max.X*4], g.Pix[at*4:(at+in.Dx())*4])
		at += w
	}
}

func (r *Renderer) fill(dst *image.RGBA, area image.Rectangle, x0, y0, x1, y1 int, c uint32) {
	for y := max(y0, 0); y < min(y1, area.Dy()); y++ {
		hline(r.line(dst, area, y), x0, x1, c)
	}
}

func (r *Renderer) underline(dst *image.RGBA, area image.Rectangle, x int, l *look) {
	x0, w, y, n := x*r.m.Width, r.m.Width, r.m.Underline, r.m.Line
	switch screen.Underline(l.deco & decoUnderline) {
	case screen.UnderlineSingle:
		r.fill(dst, area, x0, y, x0+w, y+n, l.line)
	case screen.UnderlineDouble:
		y = min(y, r.m.Height-3*n)
		r.fill(dst, area, x0, y, x0+w, y+n, l.line)
		r.fill(dst, area, x0, y+2*n, x0+w, y+3*n, l.line)
	case screen.UnderlineDotted:
		// Dots of n pixels, counted from the left so that cells meet.
		for i := x0; i < x0+w; i++ {
			if i/n%2 == 0 {
				r.fill(dst, area, i, y, i+1, y+n, l.line)
			}
		}
	case screen.UnderlineDashed:
		r.fill(dst, area, x0, y, x0+w/4+1, y+n, l.line)
		r.fill(dst, area, x0+w-w/4, y, x0+w, y+n, l.line)
	case screen.UnderlineCurly:
		// One wave for each cell. The coverage falls off with the distance.
		high := float64(max(min(r.m.Height-y, 3*n+1), 2*n))
		mid := float64(r.m.Height) - high/2
		amp := (high - float64(n)) / 2
		for i := range w {
			t := 2 * math.Pi * (float64(i) + 0.5) / float64(w)
			at := mid - amp*math.Sin(t)
			slope := amp * 2 * math.Pi / float64(w) * math.Cos(t)
			half := float64(n) / 2 * math.Sqrt(1+slope*slope)
			for j := int(at - half - 1); j <= int(at+half+1); j++ {
				if j < 0 || j >= r.m.Height {
					continue
				}
				cover := min(at+half, float64(j+1)) - max(at-half, float64(j))
				if cover <= 0 {
					continue
				}
				p := r.line(dst, area, j)[(x0+i)*4:]
				binary.LittleEndian.PutUint32(p, mix(l.line, binary.LittleEndian.Uint32(p), uint32(cover*256))|255<<24)
			}
		}
	}
}

// decorate draws lines over the text, and the cursor.
func (r *Renderer) decorate(dst *image.RGBA, area image.Rectangle, x int, l *look) {
	x0, x1, h, n := x*r.m.Width, (x+1)*r.m.Width, r.m.Height, r.m.Line
	if l.deco&decoStrike != 0 {
		r.fill(dst, area, x0, r.m.Strike, x1, r.m.Strike+n, l.fg)
	}
	if l.deco&decoOver != 0 {
		r.fill(dst, area, x0, 0, x1, n, l.fg)
	}
	c := l.cursor
	switch {
	case l.deco&decoBar != 0:
		r.fill(dst, area, x0, 0, x0+max(2*n, 2), h, c)
	case l.deco&decoBelow != 0:
		r.fill(dst, area, x0, h-max(2*n, 2), x1, h, c)
	case l.deco&decoOutline != 0:
		r.fill(dst, area, x0, 0, x1, n, c)
		r.fill(dst, area, x0, h-n, x1, h, c)
		if l.deco&decoClose == 0 {
			r.fill(dst, area, x0, 0, x0+n, h, c)
		}
		if l.deco&decoOpen == 0 {
			r.fill(dst, area, x1-n, 0, x1, h, c)
		}
	}
}
