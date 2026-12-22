package uni

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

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

func TestGraphemeBreaks(t *testing.T) {
	data, err := os.ReadFile("testdata/GraphemeBreakTest.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := 0
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if line[0] == '#' {
			continue
		}
		cases++
		var b Boundary
		for i := 1; i+2 < len(f); i += 2 {
			x, _ := strconv.ParseInt(f[i], 16, 32)
			y, _ := strconv.ParseInt(f[i+2], 16, 32)
			prev, next := rune(x), rune(y)
			got := b.Joins(prev, next)
			if prev < 32 || next < 32 {
				continue // controls
			}
			want := f[i+1] == "×"
			if c := prop(next) & classMask; c == modifier && prop(prev)&classMask != modifierBase {
				want = prop(prev)&classMask == prepend
			}
			if got != want {
				t.Errorf("%s: between %U and %U: %v", strings.TrimSpace(line), prev, next, got)
			}
		}
	}
	if cases < 500 {
		t.Errorf("only %d cases", cases)
	}
}
