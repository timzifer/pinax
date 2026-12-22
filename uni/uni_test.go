package uni

import "testing"

func TestWidth(t *testing.T) {
	for r, want := range map[rune]int{
		'a': 1, 0xAD: 1, 0xE9: 1, 0x301: 0, 0x200B: 0, 0x200D: 0, 0xFE0F: 0, 0x4E16: 2, 0xAC00: 2, 0x1100: 2,
		0x1161: 0, 0xFF21: 2, 0x1F600: 2, 0x2764: 1, 0x2500: 1, 0xE0B0: 1, 0x10FFFF: 1, -1: 1, 0x110000: 1,
	} {
		if got := Width(r); got != want {
			t.Errorf("Width(%U) = %d, want %d", r, got, want)
		}
	}
}
