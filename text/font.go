// Package text turns the text of a terminal cell into pixels: it finds a font,
// shapes the text and rasterizes the glyphs. It knows nothing about terminals
// and imports nothing else from pinax.
package text

import (
	"unicode"

	"github.com/timzifer/forma/font"
)

// A Font is one font program. It does not change and may be shared.
type Font struct{ font *font.Font }

// Parse reads a TrueType or OpenType file, which may be a collection of several
// fonts. Damaged fonts have wrong glyphs or none.
func Parse(data []byte) ([]*Font, error) {
	fonts, err := font.ParseCollection(data)
	if err != nil {
		return nil, err
	}
	out := make([]*Font, len(fonts))
	for i, f := range fonts {
		out[i] = &Font{f}
	}
	return out, nil
}

// Data returns the file the font was read from, to embed it in a document, or
// nil if it is one of a collection. It must not be changed.
func (f *Font) Data() []byte { return f.font.Data() }

// Name returns the name of the font's family.
func (f *Font) Name() string { return f.font.Family() }

// Color reports whether the font has colour emoji.
func (f *Font) Color() bool { return f.font.HasColor() }

// Has reports whether the font has a glyph for r.
func (f *Font) Has(r rune) bool { return f.font.Glyph(r) != 0 }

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
			if fb.Color() && fb.covers(s) {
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
			if fb.Color() == color && fb.covers(s) {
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
