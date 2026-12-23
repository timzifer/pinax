// Package vec holds the few loops that touch every byte of text or every
// pixel, written so that a processor's vector unit can run them.
//
// Built with GOEXPERIMENT=simd, they use 128-bit vectors on amd64 (with AVX2),
// arm64 and WebAssembly. Every other build uses plain Go that handles eight
// bytes or one pixel at a time. The results are the same to the last bit.
//
// The package imports only the standard library and nothing from pinax, so
// other libraries can use it. Pixels are in the layout of image.RGBA: four
// bytes R, G, B, A, premultiplied. Colours are such a pixel read as a
// little-endian uint32, so R is in the lowest byte.
package vec

import (
	"encoding/binary"
	"math/bits"
)

const (
	ones  = 0x0101010101010101
	highs = 0x8080808080808080
	lanes = 0x00FF00FF00FF00FF
)

// Enabled reports whether the vector unit is in use.
func Enabled() bool { return enabled }

// Printable returns the length of the prefix of b that is printable ASCII,
// 0x20 to 0x7E.
func Printable(b []byte) int {
	if enabled && len(b) >= 16 {
		return printableVec(b)
	}
	return printable(b, 0)
}

// Uncontrolled returns the length of the prefix of b without C0 control
// characters, 0x00 to 0x1F, and, if c1 is set, without bytes from 0x80 to 0x9F.
func Uncontrolled(b []byte, c1 bool) int {
	mask := byte(0xFF)
	if c1 {
		mask = 0x7F // C1 looks like C0 without the top bit
	}
	if enabled && len(b) >= 16 {
		return uncontrolledVec(b, mask)
	}
	return uncontrolled(b, 0, mask)
}

// Cover blends the opaque colour c into a rectangle of w by h pixels, as much
// as the coverage says: 0 leaves a pixel as it is, 255 replaces it. dst and cov
// start at the first pixel of the rectangle; stride and covStride are the bytes
// from one row to the next.
func Cover(dst []uint8, stride int, cov []uint8, covStride, w, h int, c uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	if enabled && w >= 4 {
		coverVec(dst, stride, cov, covStride, w, h, c)
		return
	}
	cover(dst, stride, cov, covStride, w, h, c)
}

// Over draws the premultiplied pixels src over dst, which has at least the same
// length. Sums above 255, which only pixels that are not premultiplied can
// reach, are cut off.
func Over(dst, src []uint8) {
	n := 0
	if enabled {
		n = overVec(dst, src)
	}
	over(dst[n:], src[n:])
}

func printable(b []byte, i int) int {
	for ; i+8 <= len(b); i += 8 {
		w := binary.LittleEndian.Uint64(b[i:])
		// The top bit is set in any byte above 0x7E or below 0x20. A carry or
		// borrow only spoils bytes after the first such byte.
		if bad := (w | (w + ones) | ((w - ones*0x20) &^ w)) & highs; bad != 0 {
			return i + bits.TrailingZeros64(bad)/8
		}
	}
	for i < len(b) && b[i]-0x20 < 0x5F {
		i++
	}
	return i
}

func uncontrolled(b []byte, i int, mask byte) int {
	m := uint64(mask) * ones
	for ; i+8 <= len(b); i += 8 {
		w := binary.LittleEndian.Uint64(b[i:]) & m
		if bad := (w - ones*0x20) &^ w & highs; bad != 0 {
			return i + bits.TrailingZeros64(bad)/8
		}
	}
	for i < len(b) && b[i]&mask >= 0x20 {
		i++
	}
	return i
}

// spread puts the channels of a pixel into lanes of 16 bits, in the order
// R, B, G, A, and join is the inverse. So one multiplication does all four.
func spread(p uint32) uint64 {
	v := uint64(p)
	return (v | v<<24) & lanes
}

func join(v uint64) uint32 { return uint32(v) | uint32(v>>24) }

// div255 divides every lane by 255 and rounds. Lanes are at most 255*255.
func div255(v uint64) uint64 {
	v += 128 * (ones & lanes)
	return (v + v>>8&lanes) >> 8 & lanes
}

func cover(dst []uint8, stride int, cov []uint8, covStride, w, h int, c uint32) {
	cc := spread(c)
	for y := range h {
		line := dst[y*stride:][:w*4]
		for i, a := range cov[y*covStride:][:w] {
			if a == 0 {
				continue
			}
			p := line[i*4:][:4]
			if a == 255 {
				binary.LittleEndian.PutUint32(p, c)
				continue
			}
			d := spread(binary.LittleEndian.Uint32(p))
			binary.LittleEndian.PutUint32(p, join(div255(cc*uint64(a)+d*uint64(255-a))))
		}
	}
}

func over(dst, src []uint8) {
	dst = dst[:len(src)]
	for i := 0; i+4 <= len(src) && i+4 <= len(dst); i += 4 {
		s := binary.LittleEndian.Uint32(src[i:])
		switch s >> 24 {
		case 0:
			if s == 0 {
				continue
			}
		case 255:
			binary.LittleEndian.PutUint32(dst[i:], s)
			continue
		}
		d := spread(binary.LittleEndian.Uint32(dst[i:]))
		v := spread(s) + div255(d*uint64(255-s>>24))
		v |= v >> 8 & (ones & lanes) * 255 // lanes above 255 become 255
		binary.LittleEndian.PutUint32(dst[i:], join(v&lanes))
	}
}
