//go:build goexperiment.simd && (amd64 || arm64 || wasm)

package vec

import (
	"encoding/binary"
	"math/bits"
	"simd/archsimd"
)

// The kernels keep to 128 bits. Most runs are short: a glyph is about ten
// pixels wide. And without the upper halves of the AVX registers, amd64 needs
// no VZEROUPPER, which the compiler does not emit by itself.
//
// Operations that archsimd names differently on each processor are in
// simd_amd64.go, simd_arm64.go and simd_wasm.go.

// dupIdx repeats each of the first four bytes four times.
var dupIdx = [16]int8{0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3}

// firstSet returns the index of the first byte of v that is not zero, or 16.
func firstSet(v archsimd.Uint8x16) int {
	w := v.ReshapeToUint64s()
	if lo := w.GetElem(0); lo != 0 {
		return bits.TrailingZeros64(lo) / 8
	}
	return 8 + bits.TrailingZeros64(w.GetElem(1))/8
}

func printableVec(b []byte) int {
	first, span := archsimd.BroadcastUint8x16(0x20), archsimd.BroadcastUint8x16(0x5E)
	i := 0
	for ; i+16 <= len(b); i += 16 {
		v := archsimd.LoadUint8x16(b[i:])
		if n := firstSet(v.Sub(first).SubSaturated(span)); n < 16 {
			return i + n
		}
	}
	return printable(b, i)
}

func uncontrolledVec(b []byte, mask byte) int {
	m, first := archsimd.BroadcastUint8x16(mask), archsimd.BroadcastUint8x16(0x20)
	i := 0
	for ; i+16 <= len(b); i += 16 {
		v := archsimd.LoadUint8x16(b[i:])
		if n := firstSet(first.SubSaturated(v.And(m))); n < 16 {
			return i + n
		}
	}
	return uncontrolled(b, i, mask)
}

func coverVec(dst []uint8, stride int, cov []uint8, covStride, w, h int, c uint32) {
	color := archsimd.BroadcastUint32x4(c).ReshapeToUint8s()
	c16 := color.ExtendLo8ToUint16()
	k255 := archsimd.BroadcastUint16x8(255)
	idx := archsimd.LoadInt8x16(dupIdx[:])
	half, by, low := constants()
	n := w &^ 3
	for y := range h {
		line, a := dst[y*stride:][:n*4], cov[y*covStride:][:n]
		for i := 0; i+4 <= len(a); i += 4 {
			t := binary.LittleEndian.Uint32(a[i : i+4])
			if t == 0 {
				continue
			}
			p := line[i*4 : i*4+16]
			if t == 0xFFFFFFFF {
				color.Store(p)
				continue
			}
			tlo, thi := widen(lookup(archsimd.BroadcastUint32x4(t).ReshapeToUint8s(), idx))
			dlo, dhi := widen(archsimd.LoadUint8x16(p))
			lo := div255v(c16.Mul(tlo).Add(dlo.Mul(k255.Sub(tlo))), half, by)
			hi := div255v(c16.Mul(thi).Add(dhi.Mul(k255.Sub(thi))), half, by)
			narrow(lo, hi, low).Store(p)
		}
	}
	// A last block that reached back over pixels just written would have to wait
	// for them, so the columns that are left are drawn one by one.
	if n < w {
		cover(dst[n*4:], stride, cov[n:], covStride, w-n, h, c)
	}
}

// overVec draws all pixels but the last few and returns the bytes done.
func overVec(dst, src []uint8) int {
	dst = dst[:len(src)]
	idx := archsimd.LoadInt8x16(alphaIdx[:])
	k255 := archsimd.BroadcastUint8x16(255)
	half, by, low := constants()
	i := 0
	for ; i+16 <= len(src); i += 16 {
		s, p := archsimd.LoadUint8x16(src[i:]), dst[i:][:16]
		rlo, rhi := widen(k255.Sub(lookup(s, idx)))
		dlo, dhi := widen(archsimd.LoadUint8x16(p))
		narrow(div255v(dlo.Mul(rlo), half, by), div255v(dhi.Mul(rhi), half, by), low).AddSaturated(s).Store(p)
	}
	return i
}

// alphaIdx repeats the alpha of each pixel four times.
var alphaIdx = [16]int8{3, 3, 3, 3, 7, 7, 7, 7, 11, 11, 11, 11, 15, 15, 15, 15}
