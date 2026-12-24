# 0003: Fonts are read and shaped by go-text/typesetting

- Status: replaced by [0005](0005-forma.md) as to go-text; the rest still holds
- Date: 2026-12-22

## Context

The plan was to read fonts with go-opentype, which cera uses too, if it is at least as fast as go-text/typesetting.
Measured on an Apple M5, shaping one cell and a line of 80 characters:

| | go-opentype | go-text/typesetting |
|---|---|---|
| one letter | 8.3 µs | 0.36 µs |
| letter with a combining accent | 9.6 µs | 0.41 µs |
| a line | 101 µs | 11 µs |
| Noto Color Emoji (CBDT) | does not open: the font has no `loca` table | a family of three becomes one glyph in 5 µs |

## Decision

`text` uses go-text/typesetting for reading and shaping, and stilus for rasterizing. Every cluster is shaped; drawn
glyphs are kept, so shaping costs nothing in steady state.

Colour emoji are drawn from CBDT and sbix bitmaps and from COLR shapes, versions 0 and 1. The COLRv1 painter is our
own (`text/colr.go`). It was compared with Skia on the 213 glyphs of the COLRv1 test font; the picture in
`text/testdata/paint.png` is the result.

Box drawing, blocks, Braille, sextants and Powerline separators do not come from a font. They are drawn to the
pixel grid (`render/box.go`), so that they meet at any size.

## Consequences

- go-text panics on some damaged fonts, and trusts the lengths in the table directory: a damaged font of 66 KB made it
  ask for 4 GB. `text` checks the directory first and turns panics into errors. Fonts are still meant to come from the
  host and not from what runs in the terminal.
- The built-in font is JetBrains Mono (OFL), without emoji and CJK. Hosts pass more fonts as fallbacks. A colour emoji
  font would add 5 to 10 MB to every program.
- Where contours of opposite direction meet inside of a pixel, stilus leaves a faint line (timzifer/stilus#84). Only the
  test font does this.
