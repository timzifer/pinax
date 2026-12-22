// Package export writes a recorded session as an animation. For a document, see
// its subdirectory pdf, which is a module of its own.
package export

import (
	"bufio"
	"compress/lzw"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"time"

	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
)

// GIFOptions configure GIF.
type GIFOptions struct {
	// Interval is the least time between two pictures. The default is 50 ms;
	// viewers show less than 20 ms much slower.
	Interval time.Duration
	// Pause is the longest time without a change; longer ones are cut. The
	// default is 2 s, and a negative value keeps them.
	Pause time.Duration
	// Speed is how much faster than the session the animation runs. The
	// default is 1.
	Speed float64
	// End is how long the last picture stays. The default is 2 s.
	End time.Duration
	// Once plays the animation only once.
	Once bool
	// Cols and Rows show the session in another width, as a screen.Viewer does.
	// If Rows is 0 they are those of the session at its start.
	Cols, Rows int
}

// maxPixels bounds the size of the pictures.
const maxPixels = 1 << 26

var errTooLarge = errors.New("export: the screen is too large for a GIF")

// GIF writes an animation of a recording, as r draws it. It holds only one
// picture in memory, whatever the length of the session.
//
// A picture has at most 255 new colours. If there are more, which takes a lot of
// smoothed text in many colours, similar ones become one.
func GIF(w io.Writer, p *record.Player, r *render.Renderer, o GIFOptions) error {
	if o.Interval <= 0 {
		o.Interval = 50 * time.Millisecond
	}
	o.Interval = max(o.Interval, 20*time.Millisecond)
	if o.Pause == 0 {
		o.Pause = 2 * time.Second
	}
	if o.Speed <= 0 {
		o.Speed = 1
	}
	if o.End <= 0 {
		o.End = 2 * time.Second
	}

	// The picture has to hold the largest screen of the session.
	if err := p.Seek(-1); err != nil {
		return err
	}
	show := p.Screen
	if o.Cols > 0 {
		if o.Rows <= 0 {
			_, o.Rows = p.Screen().Size()
		}
		if o.Cols > screen.MaxSize || o.Rows > screen.MaxSize {
			return errTooLarge
		}
		var v screen.Viewer
		show = func() *screen.Screen { return v.Show(p.Screen(), o.Cols, o.Rows, 0) }
	}
	size := r.Bounds(show().Size())
	for {
		e, err := p.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if e.Kind == record.Resize && o.Cols <= 0 {
			size = size.Union(r.Bounds(e.Cols, e.Rows))
		}
	}
	if size.Dx() > 0xffff || size.Dy() > 0xffff || size.Dx()*size.Dy() > maxPixels {
		return errTooLarge
	}
	if err := p.Seek(-1); err != nil {
		return err
	}

	g := newWriter(w, size, !o.Once)
	img := image.NewRGBA(size)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	r.Invalidate()
	cols, rows := show().Size()

	var now, last time.Duration // in the animation: of the event, and of the last picture
	before := p.Time()
	first := true
	for {
		step := func(to time.Duration) time.Duration {
			d := to - before
			if o.Pause > 0 {
				d = min(d, o.Pause)
			}
			return time.Duration(float64(d) / o.Speed)
		}
		next, more := p.NextTime()
		late := !more || now+step(next) >= last+o.Interval
		if late && (!p.Screen().Held() || !more) {
			s := show()
			if c, r1 := s.Size(); c != cols || r1 != rows {
				cols, rows = c, r1
				for i := range img.Pix {
					if i%4 != 3 {
						img.Pix[i] = 0
					}
				}
				r.Invalidate()
			}
			changed := r.Draw(img, s, render.View{})
			if r.Bounds(cols, rows) == changed {
				changed = size
			}
			at := now
			if !first {
				at = max(now, last+o.Interval)
			}
			if g.frame(img, changed, at) {
				last = at
			}
			first = false
		}
		if !more {
			break
		}
		now += step(next)
		before = next
		if _, err := p.Next(); err != nil && err != io.EOF {
			return err
		}
		before = p.Time()
	}
	return g.close(max(now, last) + o.End)
}

// writer writes the blocks of a GIF.
type writer struct {
	w      *bufio.Writer
	size   image.Rectangle
	shown  []uint32 // the pixels a viewer sees
	begun  bool
	frames []byte // the last frame, which waits for its duration
	at     int    // its time in hundredths of a second
	quant  quantizer
	index  []uint8
}

func newWriter(w io.Writer, size image.Rectangle, loop bool) *writer {
	g := &writer{w: bufio.NewWriter(w), size: size, shown: make([]uint32, size.Dx()*size.Dy())}
	b := []byte("GIF89a")
	b = binary.LittleEndian.AppendUint16(b, uint16(size.Dx()))
	b = binary.LittleEndian.AppendUint16(b, uint16(size.Dy()))
	b = append(b, 0x70, 0, 0) // no global colours
	if loop {
		b = append(b, "\x21\xff\x0bNETSCAPE2.0\x03\x01\x00\x00\x00"...)
	}
	g.w.Write(b) // the error stays in the buffer until close
	return g
}

// frame adds the pixels of img in area that differ from what is shown. It
// reports whether there are any.
func (g *writer) frame(img *image.RGBA, area image.Rectangle, at time.Duration) bool {
	area = area.Intersect(g.size)
	box := image.Rectangle{Min: area.Max, Max: area.Min}
	width := g.size.Dx()
	g.quant.reset()
	for y := area.Min.Y; y < area.Max.Y; y++ {
		line := img.Pix[img.PixOffset(area.Min.X, y):]
		old := g.shown[y*width : (y+1)*width]
		for x := area.Min.X; x < area.Max.X; x++ {
			p := binary.BigEndian.Uint32(line[(x-area.Min.X)*4:]) >> 8
			if g.begun && p == old[x] {
				continue
			}
			g.quant.add(p)
			box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
			box.Max.X, box.Max.Y = max(box.Max.X, x+1), max(box.Max.Y, y+1)
		}
	}
	if box.Empty() {
		return false
	}
	palette := g.quant.palette()

	// Index 0 is transparent: a pixel that stays as it is.
	g.index = g.index[:0]
	for y := box.Min.Y; y < box.Max.Y; y++ {
		line := img.Pix[img.PixOffset(box.Min.X, y):]
		old := g.shown[y*width : (y+1)*width]
		for x := box.Min.X; x < box.Max.X; x++ {
			p := binary.BigEndian.Uint32(line[(x-box.Min.X)*4:]) >> 8
			i := uint8(0)
			if !g.begun || p != old[x] {
				i = g.quant.index(p)
				old[x] = p // or similar, which is as good as it gets
			}
			g.index = append(g.index, i)
		}
	}

	hundredths := int(at / (10 * time.Millisecond))
	g.flush(hundredths)
	g.at, g.begun = hundredths, true

	bits := 1 // so many bits for an index
	for 1<<bits < len(palette)+1 {
		bits++
	}
	b := append(g.frames[:0], 0x2c)
	for _, v := range []int{box.Min.X, box.Min.Y, box.Dx(), box.Dy()} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	b = append(b, 0x80|byte(bits-1), 0, 0, 0)
	for _, c := range palette {
		b = append(b, byte(c>>16), byte(c>>8), byte(c))
	}
	for range 1<<bits - 1 - len(palette) {
		b = append(b, 0, 0, 0)
	}
	size := max(bits, 2)
	b = append(b, byte(size))
	out := blocks{b: b}
	z := lzw.NewWriter(&out, lzw.LSB, size)
	z.Write(g.index)
	z.Close()
	g.frames = append(out.end(), 0)
	return true
}

// flush writes the waiting frame, which ends at a time.
func (g *writer) flush(until int) {
	if !g.begun {
		return
	}
	delay := min(max(until-g.at, 0), 0xffff)
	g.w.Write([]byte{0x21, 0xf9, 4, 1<<2 | 1, byte(delay), byte(delay >> 8), 0, 0})
	g.w.Write(g.frames)
}

func (g *writer) close(end time.Duration) error {
	g.flush(int(end / (10 * time.Millisecond)))
	g.w.WriteByte(0x3b)
	return g.w.Flush()
}

// blocks cuts data into blocks of up to 255 bytes with their length in front.
type blocks struct {
	b    []byte
	from int // of the open block
	open bool
}

func (w *blocks) Write(p []byte) (int, error) {
	for _, c := range p {
		if !w.open || len(w.b)-w.from == 256 {
			w.end()
			w.from, w.open = len(w.b), true
			w.b = append(w.b, 0)
		}
		w.b = append(w.b, c)
	}
	return len(p), nil
}

func (w *blocks) end() []byte {
	if w.open {
		w.b[w.from] = byte(len(w.b) - w.from - 1)
	}
	return w.b
}
