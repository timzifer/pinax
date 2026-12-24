package text

import (
	"encoding/binary"
	"os"
	"testing"
	"time"
)

// withTable returns a font that has one table replaced.
func withTable(t *testing.T, tag string, table []byte) []byte {
	t.Helper()
	font, err := os.ReadFile("testdata/test_glyphs-glyf_colr_1.ttf")
	if err != nil {
		t.Fatal(err)
	}
	for i := range int(binary.BigEndian.Uint16(font[4:])) {
		entry := font[12+16*i:]
		if string(entry[:4]) == tag || tag == "kern" && string(entry[:4]) == "post" {
			copy(entry, tag)
			binary.BigEndian.PutUint32(entry[8:], uint32(len(font)))
			binary.BigEndian.PutUint32(entry[12:], uint32(len(table)))
			return append(font, table...)
		}
	}
	t.Fatal("no table ", tag)
	return nil
}

// colr returns a table with one glyph, whose paint is the given one.
func colr(paint []byte) []byte {
	b := make([]byte, 34)
	b[1] = 1
	b[17] = 34
	b = append(b, 0, 0, 0, 1, 0, 1, 0, 0, 0, 10)
	return append(b, paint...)
}

// TestHostile reads fonts whose tables describe endless work.
func TestHostile(t *testing.T) {
	solid := []byte{2, 0, 0, 0x40, 0}
	nested := func(n int, node []byte) (b []byte) {
		for range n {
			b = append(b, node...)
		}
		return append(b, solid...)
	}
	twice := []byte{32, 0, 0, 8, 3, 0, 0, 8} // both sides are the next table
	scale := []byte{20, 0, 0, 8, 0, 0, 0, 0}
	for _, c := range []struct {
		name  string
		tag   string
		table []byte
	}{
		{"plain", "COLR", colr(solid)},
		{"shared", "COLR", colr(nested(8, twice))},
		{"doubling", "COLR", colr(nested(40, twice))},
		{"deep", "COLR", colr(nested(100_000, scale))},
		{"many glyphs", "COLR", append(colr(nil)[:34], 0xff, 0xff, 0xff, 0xff)},
		{"kern", "kern", []byte{0, 1, 0, 0, 0xff, 0xff, 0xff, 0xff}},
	} {
		start := time.Now()
		if f, err := Parse(withTable(t, c.tag, c.table)); err == nil {
			r := NewRasterizer(Family{Regular: f[0]}, 40, 1)
			for _, s := range []string{"A", "\U000F0100", "\U000F0200"} {
				r.Draw(s, Emoji, 2)
			}
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s took %v", c.name, d)
		}
	}
}
