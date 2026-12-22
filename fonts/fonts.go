// Package fonts holds the font that pinax draws with if the host has no other:
// JetBrains Mono, under the SIL Open Font License (OFL.txt).
package fonts

import (
	_ "embed"

	"github.com/timzifer/pinax/text"
)

var (
	//go:embed JetBrainsMono-Regular.ttf
	regular []byte
	//go:embed JetBrainsMono-Bold.ttf
	bold []byte
	//go:embed JetBrainsMono-Italic.ttf
	italic []byte
	//go:embed JetBrainsMono-BoldItalic.ttf
	boldItalic []byte
)

// Default returns JetBrains Mono in its four styles, without fallback fonts.
func Default() text.Family {
	load := func(data []byte) *text.Font {
		f, err := text.Parse(data)
		if err != nil {
			panic(err) // the fonts are part of the program
		}
		return f[0]
	}
	return text.Family{Regular: load(regular), Bold: load(bold), Italic: load(italic), BoldItalic: load(boldItalic)}
}
