//go:build goexperiment.simd

package vec

import "simd/archsimd"

var enabled = archsimd.X86.AVX2()

// lookup returns the bytes of table at the places in idx.
func lookup(table archsimd.Uint8x16, idx archsimd.Int8x16) archsimd.Uint8x16 {
	return table.PermuteOrZero(idx)
}

func widen(v archsimd.Uint8x16) (lo, hi archsimd.Uint16x8) {
	w := v.ReshapeToUint64s()
	return v.ExtendLo8ToUint16(), w.InterleaveHi(w).ReshapeToUint8s().ExtendLo8ToUint16()
}

// div255v divides lanes of at most 255*255 by 255 and rounds. The shift by a
// count that others use would become a legacy SSE instruction here.
func div255v(v, half, by archsimd.Uint16x8) archsimd.Uint16x8 {
	return v.Add(half).MulHigh(by)
}

var lowIdx = [16]int8{0, 2, 4, 6, 8, 10, 12, 14, -1, -1, -1, -1, -1, -1, -1, -1}

// narrow joins the low bytes of all lanes.
func narrow(lo, hi archsimd.Uint16x8, low archsimd.Int8x16) archsimd.Uint8x16 {
	a, b := lookup(lo.ReshapeToUint8s(), low), lookup(hi.ReshapeToUint8s(), low)
	return a.ReshapeToUint64s().InterleaveLo(b.ReshapeToUint64s()).ReshapeToUint8s()
}

// constants returns what div255v and narrow need, to be loaded once before a
// loop. They are plain values because vectors in a struct are copied slowly.
func constants() (half, by archsimd.Uint16x8, low archsimd.Int8x16) {
	return archsimd.BroadcastUint16x8(128), archsimd.BroadcastUint16x8(257), archsimd.LoadInt8x16(lowIdx[:])
}
