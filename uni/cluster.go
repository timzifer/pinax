package uni

// The classes of characters for cluster boundaries. They are those of UAX #29
// with the extra ones that emoji and Indic conjuncts need, one per character.
const (
	other = iota
	prepend
	spacingMark
	hangulL
	hangulV
	hangulT
	hangulLV
	hangulLVT
	regional
	pictographic
	modifierBase // an emoji that takes a skin tone
	modifier     // a skin tone
	extend
	linkerExtend // a virama
	linkerOther
	consonant
	zwnj
	zwj

	classMask = 1<<5 - 1
	zeroBit   = 1 << 5
	baseBit   = 1 << 6
)

func prop(r rune) uint8 {
	if uint32(r) >= 0x110000 {
		return zeroBit
	}
	return propBlocks[propIndex[r>>8]][r&255]
}

// Emoji reports whether r is a pictographic character.
func Emoji(r rune) bool {
	c := prop(r) & classMask
	return c == pictographic || c == modifierBase
}

// HasStyles reports whether r can be shown as text and as emoji, depending on
// a variation selector after it.
func HasStyles(r rune) bool { return prop(r)&baseBit != 0 }

// ZeroInCluster reports whether r takes no space of its own if it is in a
// cluster but not its first character. Any other makes the cluster wide.
func ZeroInCluster(r rune) bool { return prop(r)&zeroBit != 0 }

// A Boundary finds the boundaries of grapheme clusters by UAX #29. The zero
// value is for the start of a text.
//
// There are two differences. A skin tone after something that takes none starts
// a cluster of its own, as in UTS #51. And controls are not treated specially,
// because a terminal does not print them.
type Boundary struct {
	linker   bool // a virama came, and only extending characters since
	emoji    bool // in an emoji and what extends it
	regional bool // the last one was the second half of a flag, or is about to be
}

func extends(c uint8) bool { return c == extend || c == linkerExtend || c == zwnj }

// Joins reports whether next belongs to the same cluster as prev, the character
// directly before it. It has to be called for each pair of a text in order.
func (b *Boundary) Joins(prev, next rune) bool {
	p, n := prop(prev)&classMask, prop(next)&classMask
	linker := p == linkerExtend || p == linkerOther || b.linker && (p == extend || p == zwj)
	b.linker = linker && (n == extend || n == zwj)

	wasEmoji := b.emoji || p == pictographic || p == modifierBase
	b.emoji = false
	paired := b.regional
	b.regional = false

	switch {
	case n == regional && p == regional:
		b.regional = !paired
		return !paired
	case p == hangulL && (n == hangulL || n == hangulV || n == hangulLV || n == hangulLVT),
		(p == hangulLV || p == hangulV) && (n == hangulV || n == hangulT),
		(p == hangulLVT || p == hangulT) && n == hangulT,
		n == spacingMark, p == prepend,
		linker && n == consonant:
		return true
	case extends(n) || n == zwj:
		b.emoji = wasEmoji
		return true
	case p == modifierBase && n == modifier:
		b.emoji = true
		return true
	}
	return wasEmoji && p == zwj && (n == pictographic || n == modifierBase)
}
