// Package uni holds the Unicode properties a terminal needs.
package uni

//go:generate go run ./gen

// Width returns the number of cells r takes on its own: 0 for combining and
// invisible characters, 2 for wide ones, and 1 for the rest, which includes
// characters of ambiguous width and control characters.
func Width(r rune) int {
	if uint32(r) >= 0x110000 {
		return 1
	}
	b := widthBlocks[widthIndex[r>>8]][r>>2&63]
	return int(b >> (r & 3 * 2) & 3)
}
