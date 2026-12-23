package vec

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

// The definitions, as plainly as possible. Every build is held against them.

func slowScan(b []byte, stop func(c byte) bool) int {
	for i, c := range b {
		if stop(c) {
			return i
		}
	}
	return len(b)
}

func round255(v int) int { return (2*v + 255) / 510 }

func slowCover(dst []uint8, stride int, cov []uint8, covStride, w, h int, c uint32) {
	for y := range h {
		for x := range w {
			a := int(cov[y*covStride+x])
			for ch := range 4 {
				p := &dst[y*stride+x*4+ch]
				*p = uint8(round255(int(c>>(8*ch)&255)*a + int(*p)*(255-a)))
			}
		}
	}
}

func slowOver(dst, src []uint8) {
	for i := range src {
		dst[i] = uint8(min(int(src[i])+round255(int(dst[i])*(255-int(src[i|3]))), 255))
	}
}

func TestScan(t *testing.T) {
	unprintable := func(c byte) bool { return c < 0x20 || c > 0x7E }
	c0 := func(c byte) bool { return c < 0x20 }
	c0c1 := func(c byte) bool { return c < 0x20 || c >= 0x80 && c < 0xA0 }
	try := func(b []byte) {
		t.Helper()
		if got, want := Printable(b), slowScan(b, unprintable); got != want {
			t.Fatalf("Printable(%q) = %d, want %d", b, got, want)
		}
		if got, want := Uncontrolled(b, false), slowScan(b, c0); got != want {
			t.Fatalf("Uncontrolled(%q, false) = %d, want %d", b, got, want)
		}
		if got, want := Uncontrolled(b, true), slowScan(b, c0c1); got != want {
			t.Fatalf("Uncontrolled(%q, true) = %d, want %d", b, got, want)
		}
	}
	// Every byte at every place, alone and followed by one that stops too.
	for n := range 50 {
		b := bytes.Repeat([]byte{'~'}, n)
		try(b)
		for i := range n {
			for c := range 256 {
				b[i] = byte(c)
				try(b)
				if i+1 < n {
					b[i+1] = 0x1F
					try(b)
					b[i+1] = '~'
				}
			}
			b[i] = '~'
		}
	}
}

// Every coverage with every value of a channel and of the colour.
func TestCoverValues(t *testing.T) {
	cov := make([]uint8, 256)
	for i := range cov {
		cov[i] = uint8(i)
	}
	got, want := make([]uint8, 1024), make([]uint8, 1024)
	for d := range 256 {
		for c := range 256 {
			for i := range got {
				got[i] = uint8(d)
			}
			copy(want, got)
			color := uint32(c) * 0x01010101
			Cover(got, 1024, cov, 256, 256, 1, color)
			slowCover(want, 1024, cov, 256, 256, 1, color)
			if !bytes.Equal(got, want) {
				t.Fatalf("colour %d over %d differs", c, d)
			}
		}
	}
}

// coverage returns values as glyphs have them: many 0 and 255.
func coverage(r *rand.Rand, n int) []uint8 {
	b := make([]uint8, n)
	for i := range b {
		b[i] = uint8(min(max(r.IntN(768)-256, 0), 255))
	}
	return b
}

// Rectangles of every shape, with pixels around them that must stay.
func TestCoverShapes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		w, h := r.IntN(40), r.IntN(5)
		stride, covStride := w*4+r.IntN(9), w+r.IntN(4)
		got := make([]uint8, stride*h+7)
		for i := range got {
			got[i] = uint8(r.Uint32())
		}
		want := bytes.Clone(got)
		cov := coverage(r, covStride*h)
		// No byte more than needed: a kernel that reads too far must fail.
		if h > 0 {
			cov = cov[: covStride*(h-1)+w : covStride*(h-1)+w]
		}
		c := r.Uint32()
		Cover(got, stride, cov, covStride, w, h, c)
		slowCover(want, stride, cov, covStride, w, h, c)
		if !bytes.Equal(got, want) {
			t.Fatalf("%d by %d pixels differ", w, h)
		}
	}
}

func TestOver(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for i := range 50000 {
		n := r.IntN(40) * 4
		src, got := make([]uint8, n), make([]uint8, n+5)
		a := coverage(r, n)
		for j := range src {
			src[j] = a[j|3]
			if j%4 != 3 && i%4 != 0 { // now and then not premultiplied
				src[j] = uint8(r.IntN(int(src[j]) + 1))
			} else if j%4 != 3 {
				src[j] = uint8(r.Uint32())
			}
		}
		for j := range got {
			got[j] = uint8(r.Uint32())
		}
		want := bytes.Clone(got)
		Over(got, src)
		slowOver(want, src)
		if !bytes.Equal(got, want) {
			t.Fatalf("%d pixels differ", n/4)
		}
	}
}

func bench(b *testing.B, bytes int, plain, vector func()) {
	for _, v := range []struct {
		name string
		f    func()
	}{{"plain", plain}, {"vector", vector}} {
		if v.name == "vector" && !Enabled() {
			continue
		}
		b.Run(v.name, func(b *testing.B) {
			b.SetBytes(int64(bytes))
			for b.Loop() {
				v.f()
			}
		})
	}
}

func BenchmarkCover(b *testing.B) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, size := range [][2]int{{8, 12}, {10, 14}, {20, 28}, {64, 16}, {1024, 1}} {
		w, h := size[0], size[1]
		cov, dst := coverage(r, w*h), make([]uint8, 1920*4*h)
		b.Run(fmt.Sprintf("%dx%d", w, h), func(b *testing.B) {
			bench(b, w*h*4,
				func() { cover(dst, 1920*4, cov, w, w, h, 0xFF102030) },
				func() { Cover(dst, 1920*4, cov, w, w, h, 0xFF102030) })
		})
	}
}

func BenchmarkOver(b *testing.B) {
	r := rand.New(rand.NewPCG(7, 8))
	for _, w := range []int{16, 256} {
		src, dst := make([]uint8, w*4), make([]uint8, w*4)
		for i := range src {
			src[i] = uint8(r.IntN(128))
			if i%4 == 3 {
				src[i] = 128
			}
		}
		b.Run(fmt.Sprint(w), func(b *testing.B) {
			bench(b, w*4, func() { over(dst, src) }, func() { Over(dst, src) })
		})
	}
}

func BenchmarkScan(b *testing.B) {
	for _, n := range []int{8, 24, 80, 4096} {
		text := bytes.Repeat([]byte{'x'}, n)
		b.Run(fmt.Sprintf("printable/%d", n), func(b *testing.B) {
			bench(b, n, func() { printable(text, 0) }, func() { Printable(text) })
		})
		b.Run(fmt.Sprintf("uncontrolled/%d", n), func(b *testing.B) {
			bench(b, n, func() { uncontrolled(text, 0, 0xFF) }, func() { Uncontrolled(text, false) })
		})
	}
}
