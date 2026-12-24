package text

import (
	"image"
	"math"
)

// DrawLigatures shapes s, which is ASCII with a cell for each byte, as a whole.
// It returns the part of the picture in each cell that the font draws in
// another way than the character alone, and nil for all other cells. An empty
// Image is a cell with nothing in it. The result is nil if there is no
// ligature.
func (r *Rasterizer) DrawLigatures(s string, st Style) []*Image {
	f, imitate := r.family.find(s, st&^Emoji)
	if f == nil || f.Color() || !f.covers(s) {
		return nil
	}
	total := r.shape(f.font, s)
	// It only fits the cells if the font has one width, also for ligatures.
	n := len(s)
	em := r.size / float64(f.font.UnitsPerEm())
	advance := float64(total) * em / float64(n)
	alone := f.font.Glyph(rune(s[0]))
	if own := float64(f.font.Advance(alone)) * em; alone == 0 || advance <= 0 || math.Abs(own-advance) > r.size/50 {
		return nil
	}

	changed := make([]bool, n)
	any := false
	r.path.Reset()
	x := 0
	for i := range r.glyphs {
		g := &r.glyphs[i]
		// The characters and the glyphs that belong together.
		from, to := int(g.Cluster), n
		single := i == 0 || r.glyphs[i-1].Cluster != g.Cluster
		for j := i + 1; j < len(r.glyphs); j++ {
			if c := r.glyphs[j].Cluster; c != g.Cluster {
				to = int(c)
				break
			}
			single = false
		}
		if to-from > 1 || !single || g.GID != f.font.Glyph(rune(s[from])) || g.XOffset != 0 || g.YOffset != 0 {
			any = true
			for j := from; j < to; j++ {
				changed[j] = true
			}
			r.add(f.font, g, x, 0, em, imitate)
		}
		x += int(g.XAdvance)
	}
	if !any {
		return nil
	}

	w := r.metrics.Width
	all := r.fill(n, float64(w)/advance)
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
