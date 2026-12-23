# 0005: Fonts are read, shaped and drawn by forma

- Status: accepted, replaces the choice of go-text in [0003](0003-fonts.md)
- Date: 2026-12-23

## Context

go-text/typesetting panics on some damaged fonts and trusts sizes in them, so `text` had to check fonts before it read
them and catch panics. The painter for COLR was our own, as go-text has none. cera, figure and lux each have a font
stack of their own.

[forma](https://github.com/timzifer/forma) is a library for all of them. It reads damaged fonts without panics and with
bounded work, shapes like HarfBuzz, and draws coloured glyphs like Chromium. It has no dependencies; its package
`raster` draws with stilus.

## Decision

`text` uses `forma/font` and `forma/shaping`, and `forma/raster` for emoji. What is left in `text` is what a terminal
needs: the size of a cell, glyphs that fit their cells, and ligatures cut into cells. Its API stays the same.

One call of `Draw` or `DrawLigatures`, on the same machine, with a font of 20 pixels:

| | go-text | forma |
|---|---|---|
| letter | 8.7 µs, 13 allocations | 5.7 µs, 4 |
| letter with an accent | 10.2 µs, 21 | 6.4 µs, 4 |
| family of three (COLR) | 420 µs, 113 | 13 µs, 11 |
| ligatures in 16 characters | 48 µs, 76 | 40 µs, 41 |

## Consequences

- The checks of fonts and the painter are gone from `text`, and go-text and golang.org/x/image from the dependencies.
- Text looks the same to the pixel. Emoji are placed at fractions of a pixel, and gradients mix straight colours, as
  browsers do. The golden pictures with emoji and `text/testdata/paint.png` were made again; all 213 glyphs of the COLRv1
  test font agree with Chromium (`TestGlyphPixels` in forma).
- Where a family has no bold font, the outlines are made thicker instead of drawn twice.
- forma is private for now. Go needs `GOPRIVATE=github.com/timzifer/*` and access to it to build pinax.
