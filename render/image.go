package render

import (
	"image"

	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/vec"
)

// part is a part of an image in a row. Two rows with equal parts, and equal
// cells, look the same.
type part struct {
	img    *screen.Image
	src    image.Rectangle
	dst    image.Rectangle // in pixels from the top left of the row
	x0, x1 int             // where it may show
	z      int32
}

// parts converts the images of a row to the size of the cells here.
func (r *Renderer) parts(s *screen.Screen, row int, out []part) []part {
	r.images = s.AppendImages(r.images[:0], row)
	for _, p := range r.images {
		scale := func(v, to, from int) int {
			n, d := int64(v)*int64(to), int64(from)
			if n < 0 {
				n -= d - 1
			}
			return int(n / d)
		}
		dst := image.Rectangle{
			Min: image.Pt(scale(p.Dst.Min.X, r.m.Width, p.Cell.X), scale(p.Dst.Min.Y, r.m.Height, p.Cell.Y)),
			Max: image.Pt(scale(p.Dst.Max.X, r.m.Width, p.Cell.X), scale(p.Dst.Max.Y, r.m.Height, p.Cell.Y)),
		}
		dst.Max.X, dst.Max.Y = max(dst.Max.X, dst.Min.X+1), max(dst.Max.Y, dst.Min.Y+1)
		out = append(out, part{p.Image, p.Src, dst, p.From * r.m.Width, min(p.To, r.cols) * r.m.Width, p.Z})
	}
	clear(r.images) // it must not keep images in memory
	return out
}

// drawImages draws the parts with a z from lo to hi.
func (r *Renderer) drawImages(dst *image.RGBA, area image.Rectangle, parts []part, lo, hi int32) {
	for i := range parts {
		if p := &parts[i]; p.z >= lo && p.z <= hi {
			r.drawPart(dst, area, p)
		}
	}
}

func (r *Renderer) drawPart(dst *image.RGBA, area image.Rectangle, p *part) {
	in := p.dst.Intersect(image.Rect(p.x0, 0, p.x1, area.Dy()))
	if in.Empty() {
		return
	}
	pix := p.img.RGBA()
	if p.src.Size() == p.dst.Size() {
		for y := in.Min.Y; y < in.Max.Y; y++ {
			at := pix.PixOffset(p.src.Min.X+in.Min.X-p.dst.Min.X, p.src.Min.Y+y-p.dst.Min.Y)
			vec.Over(r.line(dst, area, y)[in.Min.X*4:in.Max.X*4], pix.Pix[at:at+in.Dx()*4])
		}
		return
	}

	// Each line of the image is scaled across once, and then added to the lines
	// here that it is a part of. Integers give the same pixels everywhere.
	across := weights(p.src.Dx(), p.dst.Dx(), in.Min.X-p.dst.Min.X, in.Max.X-p.dst.Min.X)
	down := weights(p.src.Dy(), p.dst.Dy(), in.Min.Y-p.dst.Min.Y, in.Max.Y-p.dst.Min.Y)
	width := 4 * in.Dx()
	sums := make([]uint32, width*in.Dy())
	line := make([]uint32, width)
	last := down[len(down)-1]
	for y, first := down[0].at, 0; y < last.at+len(last.w); y++ {
		from := pix.Pix[pix.PixOffset(p.src.Min.X, p.src.Min.Y+y):]
		for x := range across {
			var c0, c1, c2, c3 uint32
			q := from[4*across[x].at:]
			for i, w := range across[x].w {
				v := q[4*i : 4*i+4]
				c0 += w * uint32(v[0])
				c1 += w * uint32(v[1])
				c2 += w * uint32(v[2])
				c3 += w * uint32(v[3])
			}
			o := line[4*x : 4*x+4]
			o[0], o[1], o[2], o[3] = (c0+128)>>8, (c1+128)>>8, (c2+128)>>8, (c3+128)>>8
		}
		for first < len(down) && down[first].at+len(down[first].w) <= y {
			first++
		}
		for i := first; i < len(down) && down[i].at <= y; i++ {
			if y >= down[i].at+len(down[i].w) {
				continue
			}
			w := down[i].w[y-down[i].at]
			sum := sums[i*width : (i+1)*width]
			for j, v := range line {
				sum[j] += w * v
			}
		}
	}
	out := make([]byte, width)
	for y := range in.Dy() {
		for i, v := range sums[y*width : (y+1)*width] {
			out[i] = uint8((v + 1<<23) >> 24)
		}
		vec.Over(r.line(dst, area, in.Min.Y+y)[in.Min.X*4:in.Max.X*4], out)
	}
}

// weight tells which pixels, from at on, make up a new one, and with which share
// of 1<<16.
type weight struct {
	at int
	w  []uint32
}

// weights returns how the pixels from to to-1 are made if n pixels become m. It
// is linear between pixels, and the mean of all that fall together.
func weights(n, m, from, to int) []weight {
	out := make([]weight, to-from)
	// In units of half a new pixel, as seen from the old ones.
	reach, step := 2*int64(max(n, m)), 2*int64(m)
	for i := range out {
		mid := (2*int64(from+i)+1)*int64(n) - int64(m)
		lo := max((mid-reach)/step, 0)
		for lo*step <= mid-reach {
			lo++
		}
		hi := min((mid+reach-1)/step, int64(n-1))
		w := make([]uint32, hi-lo+1)
		total := int64(0)
		for j := range w {
			total += reach - abs((lo+int64(j))*step-mid)
		}
		left, most := uint32(1<<16), 0
		for j := range w {
			w[j] = uint32((reach - abs((lo+int64(j))*step-mid)) * (1 << 16) / total)
			left -= w[j]
			if w[j] > w[most] {
				most = j
			}
		}
		w[most] += left
		out[i] = weight{int(lo), w}
	}
	return out
}

func abs(v int64) int64 { return max(v, -v) }
