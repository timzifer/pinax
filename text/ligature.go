package text

import (
	"image"
	"math"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// DrawLigatures shapes s, which is ASCII with a cell for each byte, as a whole.
// It returns the part of the picture in each cell that the font draws in
// another way than the character alone, and nil for all other cells. An empty
// Image is a cell with nothing in it. The result is nil if there is no
// ligature.
func (r *Rasterizer) DrawLigatures(s string, st Style) []*Image {
	f, imitate := r.family.find(s, st&^Emoji)
	if f == nil || f.color || !f.covers(s) {
		return nil
	}
	var out []*Image
	if !guard(func() { out = r.ligatures(f, []rune(s), imitate) }) {
		r.shaper = shaping.HarfbuzzShaper{}
		delete(r.faces, f)
		return nil
	}
	return out
}

func (r *Rasterizer) ligatures(f *Font, runes []rune, imitate Style) []*Image {
	face := r.face(f)
	face.SetPpem(0, 0)
	run := r.shaper.Shape(shaping.Input{
		Text: runes, RunEnd: len(runes), Face: face, Size: fixed.Int26_6(math.Round(r.size * 64)),
		Direction: di.DirectionLTR, Script: script(runes), Language: "en",
	})
	// It only fits the cells if the font has one width, also for ligatures.
	n := len(runes)
	advance := float64(run.Advance) / 64 / float64(n)
	alone, ok := face.NominalGlyph(runes[0])
	em := r.size / float64(face.Upem())
	if own := float64(face.HorizontalAdvance(alone)) * em; !ok || advance <= 0 || math.Abs(own-advance) > r.size/50 {
		return nil
	}

	changed := make([]bool, n)
	any := false
	r.path.Reset()
	x := 0.0
	for _, g := range run.Glyphs {
		i, count := g.TextIndex(), g.RunesCount()
		if i < 0 || count < 1 || i+count > n {
			return nil
		}
		own, _ := face.NominalGlyph(runes[i])
		if count > 1 || g.GlyphsCount() != 1 || g.GlyphID != own || g.XOffset != 0 || g.YOffset != 0 {
			any = true
			for j := range count {
				changed[i+j] = true
			}
			if o, ok := face.GlyphDataOutline(g.GlyphID); ok {
				slant := 0.0
				if imitate&Italic != 0 {
					slant = 0.2
				}
				r.outline(o, x+float64(g.XOffset)/64, float64(r.metrics.Baseline)-float64(g.YOffset)/64, em, slant)
			}
		}
		x += float64(g.Advance) / 64
	}
	if !any {
		return nil
	}

	w := r.metrics.Width
	all := r.fill(n, float64(w)/advance, imitate&Bold != 0)
	out := make([]*Image, n)
	for i := range out {
		if !changed[i] {
			continue
		}
		out[i] = &Image{}
		if all == nil {
			continue
		}
		cell := image.Rect(i*w, all.Rect.Min.Y, (i+1)*w, all.Rect.Max.Y)
		// At its ends a ligature may stick out like any character.
		if i == 0 || !changed[i-1] {
			cell.Min.X -= (w + 1) / 2
		}
		if i == n-1 || !changed[i+1] {
			cell.Max.X += (w + 1) / 2
		}
		if cell = cell.Intersect(all.Rect); cell.Empty() {
			continue
		}
		out[i].Rect = cell.Sub(image.Pt(i*w, 0))
		for y := cell.Min.Y; y < cell.Max.Y; y++ {
			at := (y-all.Rect.Min.Y)*all.Rect.Dx() - all.Rect.Min.X
			out[i].Alpha = append(out[i].Alpha, all.Alpha[at+cell.Min.X:at+cell.Max.X]...)
		}
	}
	return out
}
