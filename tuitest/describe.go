package tuitest

import (
	"fmt"
	"strings"

	"github.com/timzifer/pinax/screen"
)

const line = "────────"

// Describe returns all that is visible on a screen as text: size, cursor and
// title, then the characters, then the styles of each row that has any. Columns
// and rows count from 0. What cannot be seen is left out, such as the colour of
// the letters in blank cells, since it may depend on the way the program took.
func Describe(s *screen.Screen) string {
	var b strings.Builder
	cols, rows := s.Size()
	fmt.Fprintf(&b, "%dx%d", cols, rows)
	if s.Alternate() {
		b.WriteString(", alternate screen")
	}
	if c := s.Cursor(); c.Visible {
		shape := map[screen.CursorShape]string{screen.CursorBlock: " block", screen.CursorUnderline: " underline", screen.CursorBar: " bar"}[c.Shape]
		if c.Blink {
			shape += " blinking"
		}
		fmt.Fprintf(&b, ", cursor%s in row %d column %d", shape, c.Y, c.X)
	} else {
		b.WriteString(", no cursor")
	}
	if s.Mode(5) {
		b.WriteString(", reverse")
	}
	if t := s.Title(); t != "" {
		fmt.Fprintf(&b, ", title %q", t)
	}
	fmt.Fprintf(&b, "\n%s\n%s%s\n", line, s.Text(), line)
	for i := range 259 {
		if r, g, bl, ok := s.ColorOverride(i); ok {
			name := fmt.Sprint("color ", i)
			switch i {
			case screen.Foreground:
				name = "foreground"
			case screen.Background:
				name = "background"
			case screen.CursorColor:
				name = "cursor color"
			}
			fmt.Fprintf(&b, "%s #%02x%02x%02x\n", name, r, g, bl)
		}
	}
	for y := range rows {
		cells := s.Row(y)
		var runs []string
		for x := 0; x < len(cells); {
			d, end := describe(s, cells[x]), x+1
			for end < len(cells) && (cells[end].Wide() == screen.WideTail || describe(s, cells[end]) == d) {
				end++
			}
			if d != "" {
				at := fmt.Sprint(x)
				if end > x+1 {
					at += fmt.Sprint("-", end-1)
				}
				runs = append(runs, at+d)
			}
			x = end
		}
		if len(runs) > 0 {
			fmt.Fprintf(&b, "%d: %s\n", y, strings.Join(runs, "; "))
		}
	}
	return b.String()
}

// describe returns the visible style of a cell, "" if it has none.
func describe(s *screen.Screen, c screen.Cell) string {
	st := s.Style(c)
	link := s.Link(st)
	if st == (screen.Style{}) && link == "" {
		return ""
	}
	blank := c.Empty() || string(s.AppendText(nil, c)) == " "
	if blank {
		st.Attr &= screen.Inverse | screen.Strikethrough | screen.Overline | screen.Invisible | screen.Faint
		if st.Attr&(screen.Inverse|screen.Strikethrough|screen.Overline) == 0 && st.Underline == screen.UnderlineNone {
			st.Fg = screen.Color(0)
			st.Attr = 0
		}
	}
	var b strings.Builder
	for i, name := range []string{"bold", "faint", "italic", "blink", "inverse", "invisible", "strikethrough", "overline"} {
		if st.Attr>>i&1 != 0 {
			b.WriteString(" " + name)
		}
	}
	if st.Underline != screen.UnderlineNone {
		b.WriteString([...]string{"", " underline", " double-underline", " curly-underline", " dotted-underline", " dashed-underline"}[st.Underline])
		color(&b, "underline-color", st.UnderlineColor)
	}
	color(&b, "fg", st.Fg)
	color(&b, "bg", st.Bg)
	if link != "" {
		b.WriteString(" link=" + link)
	}
	return b.String()
}

func color(b *strings.Builder, name string, c screen.Color) {
	if i, ok := c.Palette(); ok {
		fmt.Fprintf(b, " %s=%d", name, i)
	} else if r, g, bl, ok := c.RGB(); ok {
		fmt.Fprintf(b, " %s=#%02x%02x%02x", name, r, g, bl)
	}
}
