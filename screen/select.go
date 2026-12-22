package screen

import (
	"iter"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A Pos is a place in the text: the boundary before column Col of a row. Rows
// are numbered from the first one the terminal ever had, so a position stays
// with its text while the screen scrolls. A change of the width or of the
// screen in use makes positions meaningless.
type Pos struct{ Row, Col int }

// Before reports whether p comes before q.
func (p Pos) Before(q Pos) bool { return p.Row < q.Row || p.Row == q.Row && p.Col < q.Col }

// A Range is the text from Start up to End.
type Range struct {
	Start, End Pos
	// Block is set for a rectangle, with Start at its top left and End at its
	// bottom right.
	Block bool
}

// Empty reports whether r holds no cell.
func (r Range) Empty() bool {
	return !r.Start.Before(r.End) || r.Block && r.End.Col <= r.Start.Col
}

// Columns returns the columns lo to hi-1 of a row that are in r, on a screen of
// cols columns. They are equal if there are none.
func (r Range) Columns(row, cols int) (lo, hi int) {
	if row < r.Start.Row || row > r.End.Row {
		return 0, 0
	}
	hi = cols
	if r.Block || row == r.Start.Row {
		lo = r.Start.Col
	}
	if r.Block || row == r.End.Row {
		hi = r.End.Col
	}
	return lo, max(lo, hi)
}

// Unit is what a selection grows by.
type Unit uint8

const (
	// Chars are single characters: a drag.
	Chars Unit = iota
	// Words are runs of characters without blanks and most punctuation, so
	// that a path is one: a double click.
	Words
	// Lines are whole lines, over all the rows they wrap to: a triple click.
	Lines
	// Block selects a rectangle.
	Block
)

// wordBreaks are the characters that end a word, as in Ghostty.
const wordBreaks = " \t'\"│`|:;,()[]{}<>$"

// Rows returns the numbers of the rows there are: those of the scrollback, and
// from end-rows on those of the screen.
func (s *Screen) Rows() (first, end int) {
	end = s.hist.end()
	return end - s.History(), end + s.rows
}

// Line returns the cells of a row by its number, and whether its line goes on
// in the next one. Empty cells at the end may be missing. The cells are valid
// until the next change. A row that is not there has none.
func (s *Screen) Line(row int) (cells []Cell, wrapped bool) {
	first, end := s.Rows()
	switch y := row - (end - s.rows); {
	case row < first || row >= end:
		return nil, false
	case y >= 0:
		return s.Row(y), s.Wrapped(y) && y < s.rows-1
	}
	return s.HistoryRow(row - first)
}

// Select returns the range between two positions in either order, grown to
// whole units and never to half a wide character.
func (s *Screen) Select(a, b Pos, u Unit) Range {
	a, b = s.clampPos(a), s.clampPos(b)
	if u == Block {
		r := Range{Pos{min(a.Row, b.Row), min(a.Col, b.Col)}, Pos{max(a.Row, b.Row), max(a.Col, b.Col)}, true}
		return r
	}
	if b.Before(a) {
		a, b = b, a
	}
	switch u {
	case Words:
		last := b
		if a != b && b.Col > 0 {
			last.Col--
		}
		a, _ = s.word(a)
		if _, end := s.word(last); b.Before(end) {
			b = end
		}
	case Lines:
		if a != b && b.Col == 0 {
			b.Row--
		}
		a, b = Pos{s.lineStart(a.Row), 0}, Pos{s.lineEnd(b.Row), s.cols}
	}
	if s.at(a).Wide() == WideTail {
		a.Col--
	}
	if s.at(b).Wide() == WideTail {
		b.Col++
	}
	return Range{Start: a, End: b}
}

func (s *Screen) clampPos(p Pos) Pos {
	first, end := s.Rows()
	if p.Row < first {
		return Pos{first, 0}
	}
	if p.Row >= end {
		return Pos{end - 1, s.cols}
	}
	return Pos{p.Row, clamp(p.Col, 0, s.cols)}
}

// at returns the cell after p, or an empty one.
func (s *Screen) at(p Pos) Cell {
	if cells, _ := s.Line(p.Row); p.Col < len(cells) {
		return cells[p.Col]
	}
	return Cell{}
}

// lineStart returns the first row of the line that row is part of.
func (s *Screen) lineStart(row int) int {
	for {
		if _, wrapped := s.Line(row - 1); !wrapped {
			return row
		}
		row--
	}
}

// lineEnd returns the last row of the line that row is part of.
func (s *Screen) lineEnd(row int) int {
	for {
		if _, wrapped := s.Line(row); !wrapped {
			return row
		}
		row++
	}
}

// kind tells blanks (0), word breaks (1) and the rest (2) apart. Of a wide
// character it takes the head.
func (s *Screen) kind(p Pos) int {
	c := s.at(p)
	if c.Wide() == WideTail {
		p.Col--
		c = s.at(p)
	}
	switch {
	case c.Empty() || c.text == ' ':
		return 0
	case c.text&clusterBit == 0 && strings.ContainsRune(wordBreaks, rune(c.text)):
		return 1
	}
	return 2
}

// word returns the run of characters of one kind around the cell after p. It
// follows a line over its rows.
func (s *Screen) word(p Pos) (start, end Pos) {
	if p.Col == s.cols {
		p.Col--
	}
	k := s.kind(p)
	start, end = p, p
	for {
		q := Pos{start.Row, start.Col - 1}
		if q.Col < 0 {
			cells, wrapped := s.Line(start.Row - 1)
			if !wrapped {
				break
			}
			q = Pos{start.Row - 1, s.cols - 1}
			if len(cells) == s.cols && cells[q.Col].Wide() == WideSpacer {
				q.Col--
			}
		}
		if q.Col < 0 || s.kind(q) != k {
			break
		}
		start = q
	}
	for {
		end.Col++
		q := end
		if q.Col == s.cols || s.at(q).Wide() == WideSpacer {
			if _, wrapped := s.Line(q.Row); !wrapped {
				break
			}
			q = Pos{q.Row + 1, 0}
		}
		if s.kind(q) != k {
			break
		}
		end = q
	}
	return start, end
}

// Copy returns the text of r. The rows of a line are joined, and blanks at the
// ends of lines left out.
func (s *Screen) Copy(r Range) string {
	first, end := s.Rows()
	var b []byte
	line := 0 // where the current line starts in b
	for row := max(r.Start.Row, first); row <= min(r.End.Row, end-1); row++ {
		cells, wrapped := s.Line(row)
		lo, hi := r.Columns(row, s.cols)
		for x := lo; x < hi; x++ {
			c := Cell{}
			if x < len(cells) {
				c = cells[x]
			} else if !wrapped || r.Block {
				break
			}
			switch w := c.Wide(); {
			case w == WideTail && x == lo && x > 0 && r.Block:
				b = append(b, ' ') // a rectangle through a wide character
			case w == WideTail || w == WideSpacer:
			case c.Empty() || w == WideHead && x == hi-1 && r.Block:
				b = append(b, ' ')
			default:
				b = s.AppendText(b, c)
			}
		}
		if row == r.End.Row || wrapped && !r.Block {
			continue
		}
		b = append(trimBlanks(b, line), '\n')
		line = len(b)
	}
	return string(trimBlanks(b, line))
}

// trimBlanks cuts spaces at the end of b, but nothing before from.
func trimBlanks(b []byte, from int) []byte {
	n := len(b)
	for n > from && b[n-1] == ' ' {
		n--
	}
	return b[:n]
}

// FindOptions control Find.
type FindOptions struct {
	// MatchCase tells upper and lower case apart.
	MatchCase bool
	// WholeWord finds the query only where no letter, digit or underscore
	// continues it.
	WholeWord bool
	// Backward starts at the end.
	Backward bool
}

// Find returns the places of query in the scrollback and on the screen. They do
// not overlap. A place may go over the rows of a line, but not over its end.
// The screen must not change during the iteration.
func (s *Screen) Find(query string, opt FindOptions) iter.Seq[Range] {
	return func(yield func(Range) bool) {
		if !opt.MatchCase {
			query = strings.Map(fold, query)
		}
		if query == "" {
			return
		}
		var l foundLine
		first, end := s.Rows()
		for first < end {
			from, to := first, 0
			if opt.Backward {
				from = s.lineStart(end - 1)
				to = end
				end = from
			} else {
				to = s.lineEnd(from) + 1
				first = to
			}
			l.read(s, from, to, !opt.MatchCase)
			l.find(query, opt.WholeWord)
			if opt.Backward {
				slices.Reverse(l.found)
			}
			for _, m := range l.found {
				if !yield(m) {
					return
				}
			}
		}
	}
}

// foundLine is the text of a line. It is used again for the next one.
type foundLine struct {
	row, cols int
	text      []byte
	cell      []int32 // for each byte the cell it comes from, counted from row
	wide      []bool
	found     []Range
}

func (l *foundLine) read(s *Screen, from, to int, folded bool) {
	l.row, l.cols = from, s.cols
	l.text, l.cell, l.wide = l.text[:0], l.cell[:0], l.wide[:0]
	for row := from; row < to; row++ {
		cells, wrapped := s.Line(row)
		n := len(cells)
		if wrapped {
			n = s.cols
		}
		for x := range n {
			c := Cell{}
			if x < len(cells) {
				c = cells[x]
			}
			w, start := c.Wide(), len(l.text)
			switch {
			case w == WideTail || w == WideSpacer:
				continue
			case c.Empty():
				l.text = append(l.text, ' ')
			case !folded:
				l.text = s.AppendText(l.text, c)
			case c.text&clusterBit == 0:
				l.text = utf8.AppendRune(l.text, fold(rune(c.text)))
			default:
				for _, r := range s.clusters.vals[c.text&^clusterBit] {
					l.text = utf8.AppendRune(l.text, fold(r))
				}
			}
			for range len(l.text) - start {
				l.cell = append(l.cell, int32((row-from)*s.cols+x))
				l.wide = append(l.wide, w == WideHead)
			}
		}
	}
	l.text = trimBlanks(l.text, 0)
}

func (l *foundLine) find(query string, wholeWord bool) {
	l.found = l.found[:0]
	text := string(l.text)
	last := int32(-1)
	for at := 0; ; {
		i := strings.Index(text[at:], query)
		if i < 0 {
			return
		}
		i += at
		j := i + len(query)
		if wholeWord && inWord(text, i) || wholeWord && inWord(text, j) || l.cell[i] <= last {
			_, n := utf8.DecodeRuneInString(text[i:])
			at = i + n
			continue
		}
		at = j
		last = l.cell[j-1]
		end := int(last) + 1
		if l.wide[j-1] {
			end++
		}
		// The end belongs to the row of the last cell, not to the next.
		row := int(last) / l.cols
		l.found = append(l.found, Range{
			Start: Pos{l.row + int(l.cell[i])/l.cols, int(l.cell[i]) % l.cols},
			End:   Pos{l.row + row, end - row*l.cols},
		})
	}
}

// inWord reports whether a word goes on over byte i of s.
func inWord(s string, i int) bool {
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	after, _ := utf8.DecodeRuneInString(s[i:])
	return i > 0 && i < len(s) && wordRune(before) && wordRune(after)
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

// fold returns the smallest of the characters that differ from r only in case.
func fold(r rune) rune {
	if r < 0x80 {
		if 'a' <= r && r <= 'z' {
			r -= 'a' - 'A'
		}
		return r
	}
	m := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		m = min(m, f)
	}
	return m
}
