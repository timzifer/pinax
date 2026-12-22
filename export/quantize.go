package export

import (
	"cmp"
	"slices"
)

// maxColors is what a palette holds beside the transparent index.
const maxColors = 255

// exactColors is how many of the most frequent colours stay as they are even if
// there are too many: backgrounds and the insides of letters.
const exactColors = 128

// quantizer finds a palette. Its result depends only on the colours and how
// often they were added.
type quantizer struct {
	count map[uint32]int
	at    map[uint32]uint8
	last  uint32
	run   int
	all   []weighted
}

type weighted struct {
	c uint32
	n int
}

func (q *quantizer) reset() {
	if q.count == nil {
		q.count, q.at = map[uint32]int{}, map[uint32]uint8{}
	}
	clear(q.count)
	clear(q.at)
	q.run = 0
}

func (q *quantizer) add(c uint32) {
	if q.run > 0 && c != q.last {
		q.count[q.last] += q.run
		q.run = 0
	}
	q.last = c
	q.run++
}

// index returns the index of a colour that was added, from 1.
func (q *quantizer) index(c uint32) uint8 { return q.at[c] }

func (q *quantizer) palette() []uint32 {
	if q.run > 0 {
		q.count[q.last] += q.run
		q.run = 0
	}
	q.all = q.all[:0]
	for c, n := range q.count {
		q.all = append(q.all, weighted{c, n})
	}
	slices.SortFunc(q.all, func(a, b weighted) int { return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.c, b.c)) })
	exact := len(q.all)
	if exact > maxColors {
		exact = exactColors
	}
	out := make([]uint32, 0, maxColors)
	for _, w := range q.all[:exact] {
		out = append(out, w.c)
		q.at[w.c] = uint8(len(out))
	}
	if exact < len(q.all) {
		for _, box := range split(q.all[exact:], maxColors-exactColors) {
			var sum [3]int
			n := 0
			for _, w := range box {
				for i := range sum {
					sum[i] += channel(w.c, i) * w.n
				}
				n += w.n
			}
			var c uint32
			for i := range sum {
				c |= uint32((sum[i]+n/2)/n) << (8 * i)
			}
			out = append(out, c)
			for _, w := range box {
				q.at[w.c] = uint8(len(out))
			}
		}
	}
	return out
}

func channel(c uint32, i int) int { return int(c >> (8 * i) & 255) }

// split divides the colours into at most n boxes, by median cut: the box that
// is off the most is cut in the middle of its longest side.
func split(all []weighted, n int) [][]weighted {
	type box struct {
		w    []weighted
		side int
		cost int
	}
	measure := func(w []weighted) box {
		b := box{w: w}
		long, count := 0, 0
		for i := range 3 {
			lo, hi := 255, 0
			for _, c := range w {
				lo, hi = min(lo, channel(c.c, i)), max(hi, channel(c.c, i))
			}
			if hi-lo > long {
				long, b.side = hi-lo, i
			}
		}
		for _, c := range w {
			count += c.n
		}
		b.cost = long * long * count
		return b
	}
	boxes := []box{measure(all)}
	for len(boxes) < n {
		worst := 0
		for i := range boxes {
			if boxes[i].cost > boxes[worst].cost {
				worst = i
			}
		}
		b := boxes[worst]
		if b.cost == 0 {
			break
		}
		slices.SortFunc(b.w, func(x, y weighted) int {
			return cmp.Or(cmp.Compare(channel(x.c, b.side), channel(y.c, b.side)), cmp.Compare(x.c, y.c))
		})
		half := len(b.w) / 2
		boxes[worst] = measure(b.w[:half])
		boxes = append(boxes, measure(b.w[half:]))
	}
	out := make([][]weighted, len(boxes))
	for i := range boxes {
		out[i] = boxes[i].w
	}
	return out
}
