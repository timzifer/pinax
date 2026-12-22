package render

import (
	"image"
	"image/color"

	"github.com/timzifer/pinax/text"
	"github.com/timzifer/stilus"
)

// box draws the characters that have to meet their neighbours without a gap:
// lines, blocks, Braille and the arrows of status lines. Fonts rarely get this
// right for every cell size. It returns nil for any other character.
func box(c rune, m text.Metrics) *text.Image {
	b := &boxes{w: m.Width, h: m.Height, light: m.Line}
	b.pix = make([]uint8, b.w*b.h)
	switch {
	case c >= 0x2500 && c < 0x2580:
		b.lines(c)
	case c >= 0x2580 && c < 0x25A0:
		b.blocks(c)
	case c >= 0x2800 && c < 0x2900:
		b.braille(uint8(c))
	case c >= 0x1FB00 && c < 0x1FB3C:
		b.sextant(c)
	case c >= 0xE0B0 && c < 0xE0B8:
		b.arrow(c)
	default:
		return nil
	}
	return &text.Image{Rect: image.Rect(0, 0, b.w, b.h), Alpha: b.pix}
}

type boxes struct {
	w, h  int
	light int // thickness of a light line
	pix   []uint8
}

func (b *boxes) rect(x0, y0, x1, y1 int) { b.shade(x0, y0, x1, y1, 255) }

func (b *boxes) shade(x0, y0, x1, y1 int, a uint8) {
	for y := max(y0, 0); y < min(y1, b.h); y++ {
		for x := max(x0, 0); x < min(x1, b.w); x++ {
			b.pix[y*b.w+x] = a
		}
	}
}

// The values in boxArms.
const (
	none = iota
	light
	heavy
	double
)

func (b *boxes) lines(c rune) {
	switch {
	case c >= 0x2504 && c <= 0x250B:
		b.dashes(int(c-0x2504)&3, 3+int(c-0x2504)>>2)
		return
	case c >= 0x254C && c <= 0x254F:
		b.dashes(int(c-0x254C), 2)
		return
	case c >= 0x256D && c <= 0x2573:
		b.curve(c)
		return
	}
	a := boxArms[c-0x2500]
	up, right, down, left := int(a&3), int(a>>2&3), int(a>>4&3), int(a>>6)

	// The edges of light, heavy and double lines through the middle: across
	// (x) for the vertical ones, and down (y) for the horizontal ones.
	edges := func(size int) (l0, l1, h0, h1, d0, d1 int) {
		l0 = (size - b.light) / 2
		l1 = l0 + b.light
		h0 = (size - 2*b.light) / 2
		return l0, l1, h0, h0 + 2*b.light, l0 - b.light, l1 + b.light
	}
	xl0, xl1, xh0, xh1, xd0, xd1 := edges(b.w)
	yl0, yl1, yh0, yh1, yd0, yd1 := edges(b.h)

	// end returns where an arm stops: at the far edge of the lines it meets, or
	// at the near one if they pass and it does not go on behind them.
	end := func(own, opposite, a, b, lightFar, lightNear, heavyFar, doubleFar int) int {
		switch {
		case a == heavy || b == heavy:
			return heavyFar
		case a != b || own == opposite:
			if a == double || b == double {
				return doubleFar
			}
			return lightFar
		case a == none:
			return lightFar
		}
		return lightNear
	}
	upEnd := end(up, down, left, right, yl1, yl0, yh1, yd1)
	downEnd := end(down, up, left, right, yl0, yl1, yh0, yd0)
	leftEnd := end(left, right, up, down, xl1, xl0, xh1, xd1)
	rightEnd := end(right, left, up, down, xl0, xl1, xh0, xd0)
	pick := func(is bool, a, b int) int {
		if is {
			return a
		}
		return b
	}
	switch up {
	case light:
		b.rect(xl0, 0, xl1, upEnd)
	case heavy:
		b.rect(xh0, 0, xh1, upEnd)
	case double:
		b.rect(xd0, 0, xl0, pick(left == double, yl0, upEnd))
		b.rect(xl1, 0, xd1, pick(right == double, yl0, upEnd))
	}
	switch down {
	case light:
		b.rect(xl0, downEnd, xl1, b.h)
	case heavy:
		b.rect(xh0, downEnd, xh1, b.h)
	case double:
		b.rect(xd0, pick(left == double, yl1, downEnd), xl0, b.h)
		b.rect(xl1, pick(right == double, yl1, downEnd), xd1, b.h)
	}
	switch left {
	case light:
		b.rect(0, yl0, leftEnd, yl1)
	case heavy:
		b.rect(0, yh0, leftEnd, yh1)
	case double:
		b.rect(0, yd0, pick(up == double, xl0, leftEnd), yl0)
		b.rect(0, yl1, pick(down == double, xl0, leftEnd), yd1)
	}
	switch right {
	case light:
		b.rect(rightEnd, yl0, b.w, yl1)
	case heavy:
		b.rect(rightEnd, yh0, b.w, yh1)
	case double:
		b.rect(pick(up == double, xl1, rightEnd), yd0, b.w, yl0)
		b.rect(pick(down == double, xl1, rightEnd), yl1, b.w, yd1)
	}
}

// dashes draws n dashes; kind has bit 0 for heavy and bit 1 for vertical.
func (b *boxes) dashes(kind, n int) {
	line := b.light << (kind & 1)
	size := b.w
	if kind&2 != 0 {
		size = b.h
	}
	gap := max(size/(n*4), 1)
	for i := range n {
		from, to := size*i/n+gap/2, size*(i+1)/n-(gap+1)/2
		if kind&2 != 0 {
			x := (b.w - line) / 2
			b.rect(x, from, x+line, to)
		} else {
			y := (b.h - line) / 2
			b.rect(from, y, to, y+line)
		}
	}
}

// paint lets draw paint on a canvas and takes over its coverage.
func (b *boxes) paint(draw func(c *stilus.Canvas, white *stilus.Paint)) {
	img := image.NewRGBA(image.Rect(0, 0, b.w, b.h))
	draw(stilus.NewCanvas(img), &stilus.Paint{Color: color.RGBA{255, 255, 255, 255}})
	for i := range b.pix {
		b.pix[i] = max(b.pix[i], img.Pix[i*4+3])
	}
}

// curve draws the rounded corners and the diagonals.
func (b *boxes) curve(c rune) {
	w, h, line := float32(b.w), float32(b.h), float32(b.light)
	var p stilus.Path
	if c >= 0x2571 {
		if c != 0x2572 {
			p.MoveTo(w, 0)
			p.LineTo(0, h)
		}
		if c != 0x2571 {
			p.MoveTo(0, 0)
			p.LineTo(w, h)
		}
	} else {
		// The middle of the light lines that the corner continues.
		x, y := float32((b.w-b.light)/2)+line/2, float32((b.h-b.light)/2)+line/2
		toX, toY := w, h // ╭
		if c == 0x256E || c == 0x256F {
			toX = 0
		}
		if c == 0x256F || c == 0x2570 {
			toY = 0
		}
		r := min(w-x, x, h-y, y)
		dx, dy := r, r
		if toX == 0 {
			dx = -r
		}
		if toY == 0 {
			dy = -r
		}
		const k = 0.4477 // 1 - the length of a quarter circle's handles
		p.MoveTo(x, toY)
		p.LineTo(x, y+dy)
		p.CubicTo(x, y+dy*k, x+dx*k, y, x+dx, y)
		p.LineTo(toX, y)
	}
	style := &stilus.StrokeStyle{Width: float64(b.light), Cap: stilus.ButtCap}
	if c >= 0x2571 {
		style.Cap = stilus.SquareCap
	}
	b.paint(func(cv *stilus.Canvas, white *stilus.Paint) { cv.Stroke(&p, stilus.Identity, style, white) })
}

func (b *boxes) blocks(c rune) {
	eighth := func(size, n int) int { return (size*n + 4) / 8 }
	switch n := int(c - 0x2580); {
	case n == 0:
		b.rect(0, 0, b.w, eighth(b.h, 4))
	case n <= 8:
		b.rect(0, b.h-eighth(b.h, n), b.w, b.h)
	case n < 0x10:
		b.rect(0, 0, eighth(b.w, 16-n), b.h)
	case n == 0x10:
		b.rect(eighth(b.w, 4), 0, b.w, b.h)
	case n < 0x14:
		b.shade(0, 0, b.w, b.h, uint8((n-0x10)*64))
	case n == 0x14:
		b.rect(0, 0, b.w, max(eighth(b.h, 1), 1))
	case n == 0x15:
		b.rect(b.w-max(eighth(b.w, 1), 1), 0, b.w, b.h)
	default:
		// Quadrants: upper left, upper right, lower left, lower right.
		q := [...]uint8{4, 8, 1, 13, 9, 7, 11, 2, 6, 14}[n-0x16]
		b.grid(q, 2)
	}
}

// grid fills parts of two columns and rows, from the top left by bits.
func (b *boxes) grid(bits uint8, rows int) {
	for i := range 2 * rows {
		if bits>>i&1 != 0 {
			x, y := i%2, i/2
			b.rect((b.w*x+1)/2, (b.h*y+rows/2)/rows, (b.w*(x+1)+1)/2, (b.h*(y+1)+rows/2)/rows)
		}
	}
}

func (b *boxes) sextant(c rune) {
	bits := int(c-0x1FB00) + 1
	if bits >= 21 { // the left half is a block already
		bits++
	}
	if bits >= 42 { // and the right half
		bits++
	}
	b.grid(uint8(bits), 3)
}

func (b *boxes) braille(dots uint8) {
	size := max(min(b.w/4, b.h/8), 1)
	for i := range 8 {
		if dots>>i&1 == 0 {
			continue
		}
		x, y := i/3, i%3
		if i >= 6 {
			x, y = i-6, 3
		}
		cx, cy := b.w*(2*x+1)/4, b.h*(2*y+1)/8
		b.rect(cx-size/2, cy-size/2, cx-size/2+size, cy-size/2+size)
	}
}

// arrow draws the Powerline separators, solid and as lines.
func (b *boxes) arrow(c rune) {
	w, h := float32(b.w), float32(b.h)
	n := int(c - 0xE0B0)
	from, to := float32(0), w
	if n%4 >= 2 { // to the left
		from, to = w, 0
	}
	var p stilus.Path
	p.MoveTo(from, 0)
	if n < 4 {
		p.LineTo(to, h/2)
		p.LineTo(from, h)
	} else {
		const k = 0.5523
		x := from + (to-from)*k
		p.CubicTo(x, 0, to, h/2-h/2*k, to, h/2)
		p.CubicTo(to, h/2+h/2*k, x, h, from, h)
	}
	b.paint(func(cv *stilus.Canvas, white *stilus.Paint) {
		if n%2 == 0 {
			cv.Fill(&p, stilus.Identity, stilus.NonZero, white)
		} else {
			cv.Stroke(&p, stilus.Identity, &stilus.StrokeStyle{Width: float64(b.light), Cap: stilus.SquareCap}, white)
		}
	})
}
