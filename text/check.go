package text

import (
	"errors"
)

// The font reader trusts some numbers in a font. These checks turn away fonts
// that would make it use gigabytes, or never end. Panics are caught by guard.
//
// All of this is reported in issue #7 and can go once go-text checks it.

const (
	// maxFonts bounds the fonts in a collection.
	maxFonts = 256
	// maxStored bounds the paint tables of colour glyphs, counting a shared one
	// each time it is used, because the reader copies it each time.
	maxStored = 1 << 20
	// maxNested bounds how deep paint tables are nested.
	maxNested = 64
)

var errDamaged = errors.New("text: the font is damaged")

// at returns the size bytes of data at off as a number, or 0 outside of it.
func at(data []byte, off uint64, size int) (n uint64) {
	if off > uint64(len(data)) || uint64(len(data))-off < uint64(size) {
		return 0
	}
	for _, b := range data[off:][:size] {
		n = n<<8 | uint64(b)
	}
	return n
}

// check looks at the table directory, where tables can have any length, and at
// the tables that need it.
func check(data []byte) error {
	if len(data) < 12 {
		return errDamaged
	}
	starts := []uint64{0}
	if string(data[:4]) == "ttcf" {
		n := at(data, 8, 4)
		if n > maxFonts || 12+4*n > uint64(len(data)) {
			return errDamaged
		}
		starts = starts[:0]
		for i := range n {
			starts = append(starts, at(data, 12+4*i, 4))
		}
	}
	for _, start := range starts {
		switch at(data, start, 4) {
		case 0x00010000, 0x4F54544F, 0x74727565: // 1.0, OTTO, true
		default:
			return errors.New("text: not a TrueType or OpenType font")
		}
		tables := at(data, start+4, 2)
		if start+12+16*tables > uint64(len(data)) {
			return errDamaged
		}
		sum := uint64(0)
		for i := range tables {
			entry := start + 12 + 16*i
			offset, length := at(data, entry+8, 4), at(data, entry+12, 4)
			if sum += length; offset+length > uint64(len(data)) || sum > 2*uint64(len(data)) {
				return errDamaged
			}
			table := data[offset : offset+length]
			switch string(data[entry : entry+4]) {
			case "kern":
				// Only version 1.0 has 32 bits for the number of subtables.
				if at(table, 0, 4) == 1<<16 && at(table, 4, 4) > length/8 {
					return errDamaged
				}
			case "COLR":
				if !checkPaints(table) {
					return errDamaged
				}
			}
		}
	}
	return nil
}

// checkPaints reports whether the paint tables of a COLR table are few enough.
// They only point forward, but many can point to the same one.
func checkPaints(colr []byte) bool {
	if at(colr, 0, 2) == 0 {
		return true
	}
	known := map[uint64]int{}
	var count func(paint uint64, depth int) int
	count = func(paint uint64, depth int) int {
		if n, ok := known[paint]; ok {
			return n
		}
		if depth > maxNested {
			return maxStored + 1
		}
		n := 1
		child := func(field uint64) {
			if off := at(colr, paint+field, 3); off != 0 && n <= maxStored {
				n += count(paint+off, depth+1)
			}
		}
		switch format := at(colr, paint, 1); {
		case format == 32:
			child(1)
			child(5)
		case format == 10 || format >= 12 && format < 32:
			child(1)
		}
		known[paint] = n
		return n
	}
	total := 0
	// The lists of base glyphs and of layers: the offset of each, the size of
	// its records and where the offset is in them.
	for _, l := range [][3]uint64{{14, 6, 2}, {18, 4, 0}} {
		list := at(colr, l[0], 4)
		if list == 0 {
			continue
		}
		n := at(colr, list, 4)
		if n > uint64(len(colr))/l[1] {
			return false
		}
		for i := range n {
			if total += count(list+at(colr, list+4+i*l[1]+l[2], 4), 0); total > maxStored {
				return false
			}
		}
	}
	return true
}
