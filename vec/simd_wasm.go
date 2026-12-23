//go:build goexperiment.simd

package vec

import "simd/archsimd"

const enabled = true // the module does not load without simd128

// lookup returns the bytes of table at the places in idx.
func lookup(table archsimd.Uint8x16, idx archsimd.Int8x16) archsimd.Uint8x16 {
	return table.BitsToInt8().LookupOrZero(idx).ToBits()
}

func widen(v archsimd.Uint8x16) (lo, hi archsimd.Uint16x8) {
	return v.ExtendLo8ToUint16(), v.ExtendHi8ToUint16()
}

var lowIdx = [16]int8{0, 2, 4, 6, 8, 10, 12, 14, -1, -1, -1, -1, -1, -1, -1, -1}

// narrow joins the low bytes of all lanes.
func narrow(lo, hi archsimd.Uint16x8, low archsimd.Int8x16) archsimd.Uint8x16 {
	a, b := lookup(lo.ReshapeToUint8s(), low), lookup(hi.ReshapeToUint8s(), low)
	return a.ReshapeToUint64s().SetElem(1, b.ReshapeToUint64s().GetElem(0)).ReshapeToUint8s()
}

// div255v divides lanes of at most 255*255 by 255 and rounds.
func div255v(v, half, _ archsimd.Uint16x8) archsimd.Uint16x8 {
	v = v.Add(half)
	return v.Add(v.ShiftAllRight(8)).ShiftAllRight(8)
}

// constants returns what div255v and narrow need, to be loaded once before a
// loop. They are plain values because vectors in a struct are copied slowly.
func constants() (half, by archsimd.Uint16x8, low archsimd.Int8x16) {
	half = archsimd.BroadcastUint16x8(128)
	return half, half, archsimd.LoadInt8x16(lowIdx[:])
}
