package access

import (
	"strings"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/screen"
)

// NewsKind is the type of a News.
type NewsKind uint8

const (
	// Printed is new text. It can be the prompt.
	Printed NewsKind = iota
	// Typed is a change of the line in which the user types a command. Screen
	// readers say what is typed by themselves, so a host may leave it out, but
	// not after a key such as Tab or an arrow, when the shell has changed it.
	Typed
	// Line is a line at the cursor that was written anew, such as a progress bar,
	// or that the cursor has moved to in a program that uses the whole screen.
	Line
	// Ended says that a command has ended, with Exit. Text is the command.
	Ended
	// Entered and Left say that a program has begun or stopped to use the whole
	// screen.
	Entered
	Left
)

// News is something to read out.
type News struct {
	Kind NewsKind
	// Text is as Plain returns it.
	Text string
	// Exit is the exit code, or -1 if it is not known.
	Exit int
	// Skipped is the number of rows before Text that are left out, as there were
	// too many.
	Skipped int
}

// A Reader finds out what is new. Its zero value is ready to use. The first call
// of Next only takes note of what is there.
//
// Call Next when the terminal has been quiet for a moment, about a tenth of a
// second, and now and then during long output. What was gone again by then is not
// reported.
type Reader struct {
	// Rows is the largest number of rows to read out at once, of which the newest
	// count. The default is 25.
	Rows int

	begun     bool
	alternate bool
	cols      int
	at        screen.Pos // up to where all is read
	line      string     // the line of the cursor up to there
	ended     screen.Pos // of the last command
}

// Next returns what is new since the last call, in order.
func (r *Reader) Next(s *screen.Screen) []News {
	if s.Held() {
		return nil // in the middle of an update
	}
	cols, rows := s.Size()
	_, end := s.Rows()
	c := s.Cursor()
	cursor := screen.Pos{Row: end - rows + c.Y, Col: c.X}
	if c.Pending {
		cursor.Col++
	}
	line := screen.Range{Start: lineStart(s, cursor.Row), End: screen.Pos{Row: lineEnd(s, cursor.Row), Col: cols}}
	whole := Plain(Read(s, line))
	defer func() {
		r.begun, r.alternate, r.cols, r.at, r.line = true, s.Alternate(), cols, cursor, whole
	}()

	if !r.begun {
		r.ended = lastEnd(s)
		return nil
	}
	if s.Alternate() || r.alternate {
		var news []News
		switch {
		case !r.alternate:
			news = append(news, News{Kind: Entered, Exit: -1})
		case !s.Alternate():
			news = append(news, News{Kind: Left, Exit: -1})
			news = append(news, r.commands(s)...)
		case whole == r.line:
			return nil
		}
		if whole != "" {
			news = append(news, News{Kind: Line, Text: whole, Exit: -1})
		}
		return news
	}
	if cols != r.cols {
		// All rows have other numbers now.
		r.ended = lastEnd(s)
		if whole == r.line || whole == "" {
			return nil
		}
		return []News{{Kind: Line, Text: whole, Exit: -1}}
	}

	from := r.at
	if from.Row < line.Start.Row {
		return r.printed(s, from, line.End)
	}
	// Still in the same line, or back in one above.
	news := r.commands(s)
	if whole == r.line || whole == "" {
		return news
	}
	kind, text := Line, whole
	if b, ok := blocks.Last(s); ok && b.State == blocks.Input && r.line != "" {
		kind = Typed
	} else if rest, ok := strings.CutPrefix(whole, r.line); ok && from.Row <= line.End.Row {
		kind, text = Printed, strings.TrimPrefix(rest, " ")
	}
	return append(news, News{Kind: kind, Text: text, Exit: -1})
}

// printed returns the text between two places, with the ends of commands in it.
func (r *Reader) printed(s *screen.Screen, from, to screen.Pos) (news []News) {
	most := r.rows()
	skipped := 0
	if first := to.Row - most + 1; from.Row < first {
		skipped = first - from.Row
		from = screen.Pos{Row: first}
	} else if start := lineStart(s, from.Row); Plain(Read(s, screen.Range{Start: start, End: from})) != r.line {
		from = start // the line was written anew before it ended
	}
	print := func(to screen.Pos) {
		if text := strings.Trim(Plain(Read(s, screen.Range{Start: from, End: to})), " \n"); text != "" || skipped > 0 {
			news = append(news, News{Kind: Printed, Text: text, Exit: -1, Skipped: skipped})
			skipped = 0
		}
		from = to
	}
	for _, b := range r.finished(s) {
		if from.Before(b.Range().End) {
			print(b.Range().End)
		}
		news = append(news, r.end(b))
	}
	print(to)
	return news
}

// commands returns the commands that have ended since.
func (r *Reader) commands(s *screen.Screen) (news []News) {
	for _, b := range r.finished(s) {
		news = append(news, r.end(b))
	}
	return news
}

// end returns the news that b has ended. A command can have many rows too.
func (r *Reader) end(b blocks.Block) News {
	lines := strings.Split(strings.Trim(Plain(b.Line), " \n"), "\n")
	skipped := max(0, len(lines)-r.rows())
	return News{Kind: Ended, Text: strings.Join(lines[skipped:], "\n"), Exit: b.Exit, Skipped: skipped}
}

// rows returns the largest number of rows to read out at once.
func (r *Reader) rows() int {
	if r.Rows <= 0 {
		return 25
	}
	return r.Rows
}

func (r *Reader) finished(s *screen.Screen) (done []blocks.Block) {
	last := lastEnd(s)
	if last == r.ended {
		return nil
	}
	if r.ended.Before(last) {
		for _, b := range blocks.All(s) {
			// Shells also mark the end of an empty line.
			if b.State == blocks.Done && b.Line != "" && r.ended.Before(b.Range().End) && !last.Before(b.Range().End) {
				done = append(done, b)
			}
		}
	}
	r.ended = last
	return done
}

// lastEnd returns where the newest command that has ended does so.
func lastEnd(s *screen.Screen) screen.Pos {
	marks := s.Marks()
	for i := len(marks) - 1; i >= 0; i-- {
		if marks[i].Kind == screen.CommandEnd {
			return marks[i].Pos
		}
	}
	return screen.Pos{}
}

// maxWrapped bounds the rows that are looked at as one line.
const maxWrapped = 100

func lineStart(s *screen.Screen, row int) screen.Pos {
	first, _ := s.Rows()
	for i := 0; i < maxWrapped && row > first; i++ {
		if _, wrapped := s.Line(row - 1); !wrapped {
			break
		}
		row--
	}
	return screen.Pos{Row: row}
}

func lineEnd(s *screen.Screen, row int) int {
	_, end := s.Rows()
	for i := 0; i < maxWrapped && row < end-1; i++ {
		if _, wrapped := s.Line(row); !wrapped {
			break
		}
		row++
	}
	return row
}
