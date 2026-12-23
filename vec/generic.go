//go:build !goexperiment.simd || !(amd64 || arm64 || wasm)

package vec

const enabled = false

func printableVec([]byte) int                               { panic("vec: no vectors") }
func uncontrolledVec([]byte, byte) int                      { panic("vec: no vectors") }
func coverVec([]uint8, int, []uint8, int, int, int, uint32) { panic("vec: no vectors") }
func overVec(dst, src []uint8) int                          { panic("vec: no vectors") }
