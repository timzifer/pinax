// Package text turns the text of a terminal cell into pixels: it finds a font,
// shapes the text and rasterizes the glyphs. It knows nothing about terminals
// and imports nothing else from pinax.
package text

import (
	"bytes"
	"encoding/binary"
	"errors"
	"unicode"

	"github.com/go-text/typesetting/font"
)

// A Font is one font program. It does not change and may be shared.
type Font struct {
	font  *font.Font
	color bool
	data  []byte
}

// Parse reads a TrueType or OpenType file, which may be a collection of several
// fonts.
func Parse(data []byte) (fonts []*Font, err error) {
	if !guard(func() { fonts, err = parse(data) }) {
		return nil, errors.New("text: the font is damaged")
	}
	return fonts, err
}

// guard calls read, which reads a font, and reports whether it came back. The
// font reader panics on some damaged fonts, and those come from anywhere.
func guard(read func()) (ok bool) {
	defer func() {
		if !ok {
			recover()
		}
	}()
	read()
	return true
}

// maxFonts bounds the fonts in a collection.
const maxFonts = 256

// check looks at the table directory. The font reader makes room for tables of
// the length given there, and that can be 4 GB in a damaged font.
func check(data []byte) error {
	errDamaged := errors.New("text: the table directory of the font is damaged")
	num := func(at uint64) uint64 {
		if at+4 > uint64(len(data)) {
			return 0
		}
		return uint64(binary.BigEndian.Uint32(data[at:]))
	}
	if len(data) < 12 {
		return errDamaged
	}
	starts := []uint64{0}
	if string(data[:4]) == "ttcf" {
		n := num(8)
		if n > maxFonts || 12+4*n > uint64(len(data)) {
			return errDamaged
		}
		starts = starts[:0]
		for i := range n {
			starts = append(starts, num(12+4*i))
		}
	}
	for _, start := range starts {
		switch num(start) {
		case 0x00010000, 0x4F54544F, 0x74727565: // 1.0, OTTO, true
		default:
			return errors.New("text: not a TrueType or OpenType font")
		}
		tables := num(start+4) >> 16
		if start+12+16*tables > uint64(len(data)) {
			return errDamaged
		}
		sum := uint64(0)
		for i := range tables {
			entry := start + 12 + 16*i
			offset, length := num(entry+8), num(entry+12)
			if sum += length; offset+length > uint64(len(data)) || sum > 2*uint64(len(data)) {
				return errDamaged
			}
		}
	}
	return nil
}

func parse(data []byte) ([]*Font, error) {
	if err := check(data); err != nil {
		return nil, err
	}
	faces, err := font.ParseTTC(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(faces) == 0 {
		return nil, errors.New("text: no font in the file")
	}
	out := make([]*Font, len(faces))
	for i, f := range faces {
		out[i] = &Font{font: f.Font, color: f.COLR != nil}
		if len(faces) == 1 && string(data[:4]) != "ttcf" {
			out[i].data = data
		}
		for _, r := range "😀❤🏠" {
			if g, ok := f.NominalGlyph(r); ok {
				_, bitmap := f.GlyphDataBitmap(g)
				_, paint := f.GlyphDataColor(g)
				out[i].color = out[i].color || bitmap || paint
			}
		}
	}
	return out, nil
}

// Data returns the file the font was read from, to embed it in a document, or
// nil if it is one of a collection. It must not be changed.
func (f *Font) Data() []byte { return f.data }

// Name returns the name of the font's family.
func (f *Font) Name() string { return f.font.Describe().Family }

// Color reports whether the font has colour emoji.
func (f *Font) Color() bool { return f.color }

// Has reports whether the font has a glyph for r.
func (f *Font) Has(r rune) (has bool) {
	return guard(func() { _, has = f.font.NominalGlyph(r) }) && has
}

// covers reports whether the font has all of s that is visible.
func (f *Font) covers(s string) bool {
	for _, r := range s {
		if !f.Has(r) && r != 0x200D && !unicode.Is(unicode.Variation_Selector, r) {
			return false
		}
	}
	return true
}

// A Family is a font in up to four styles and the fonts to look in for what it
// lacks, in order. Only Regular is needed; the other styles are made from it.
type Family struct {
	Regular, Bold, Italic, BoldItalic *Font
	Fallback                          []*Font
}

// Style is how text is drawn.
type Style uint8

const (
	Bold Style = 1 << iota
	Italic
	// Emoji asks for colour if there is a font for it.
	Emoji
)

// find returns the font for s, and the styles to imitate because the font does
// not have them. It returns nil if no font has s.
func (f *Family) find(s string, st Style) (*Font, Style) {
	if st&Emoji != 0 {
		for _, fb := range f.Fallback {
			if fb.color && fb.covers(s) {
				return fb, 0
			}
		}
	}
	own, rest := f.Regular, st&(Bold|Italic)
	switch {
	case rest == Bold|Italic && f.BoldItalic != nil:
		own, rest = f.BoldItalic, 0
	case rest&Bold != 0 && f.Bold != nil:
		own, rest = f.Bold, rest&^Bold
	case rest&Italic != 0 && f.Italic != nil:
		own, rest = f.Italic, rest&^Italic
	}
	if own.covers(s) {
		return own, rest
	}
	for _, color := range []bool{false, true} {
		for _, fb := range f.Fallback {
			if fb.color == color && fb.covers(s) {
				return fb, st & Bold
			}
		}
	}
	// Rather the base character without its marks than nothing.
	first := s
	for i := range s {
		if i > 0 {
			first = s[:i]
			break
		}
	}
	if first != s {
		return f.find(first, st)
	}
	return nil, 0
}
