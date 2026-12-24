package screen

import (
	"bytes"
	"math"
	"net/url"
	"slices"
	"strconv"
)

// MarkKind says what starts at a Mark.
type MarkKind uint8

const (
	// PromptStart is where the prompt of a shell starts (OSC 133;A).
	PromptStart MarkKind = iota
	// InputStart is where the prompt ends and the user types (OSC 133;B).
	InputStart
	// OutputStart is where the command runs and its output starts (OSC 133;C).
	OutputStart
	// CommandEnd is where the output ends (OSC 133;D).
	CommandEnd
)

// A Mark is a place that a shell has marked. OSC 133 of FinalTerm does that,
// which most shells can be set up to send, and OSC 633 of VS Code.
type Mark struct {
	Kind MarkKind
	Pos  Pos
	// Exit is the exit code at a CommandEnd, or -1 if it is not known.
	Exit int
	// Command is the command at an OutputStart, if the shell has sent it, as
	// fish does. It is no more than a claim of the program.
	Command string
}

// maxCommand is the longest Command kept, in bytes.
const maxCommand = 1 << 10

// maxMarks bounds the marks kept. If there are more, the oldest quarter goes.
const maxMarks = 1 << 13

// Marks returns the marks of the primary screen and its scrollback in the order
// of the text. The first ones may be in rows that are already gone, if they
// belong to a command whose output is still there. The marks are valid until
// the next change.
func (s *Screen) Marks() []Mark { return s.marks }

// shellMark is OSC 133 and OSC 633.
func (s *Screen) shellMark(arg []byte, code int) {
	if s.Alternate() {
		return
	}
	name, rest, _ := bytes.Cut(arg, []byte{';'})
	if len(name) != 1 {
		return
	}
	m := Mark{Pos: Pos{s.hist.end() + s.g.y, s.g.x}, Exit: -1}
	if s.g.pending {
		m.Pos.Col++
	}
	switch name[0] {
	case 'P', 'A', 'N':
		if name[0] == 'P' && code != 133 {
			return // a property of VS Code
		}
		for opt := range bytes.SplitSeq(rest, []byte{';'}) {
			if k, ok := bytes.CutPrefix(opt, []byte("k=")); ok && string(k) != "i" {
				return // the prompt of a further line, or one at the right
			}
		}
	case 'B', 'I':
		m.Kind = InputStart
	case 'C':
		m.Kind = OutputStart
		for opt := range bytes.SplitSeq(rest, []byte{';'}) {
			if v, ok := bytes.CutPrefix(opt, []byte("cmdline_url=")); ok && len(v) <= 3*maxCommand {
				if line, err := url.PathUnescape(string(v)); err == nil && len(line) <= maxCommand {
					m.Command = string(plain([]byte(line)))
				}
			}
		}
	case 'D':
		m.Kind = CommandEnd
		v, _, _ := bytes.Cut(rest, []byte{';'})
		if n, err := strconv.ParseInt(string(v), 10, 32); err == nil && n >= 0 && n < math.MaxInt32 {
			m.Exit = int(n)
		}
	default:
		return
	}

	// Shells draw their prompt again and again. What was marked from here on
	// is about to be overwritten.
	n := len(s.marks)
	for n > 0 {
		last := s.marks[n-1]
		if last.Pos.Before(m.Pos) || last.Pos == m.Pos && (last.Kind < m.Kind || last.Kind == CommandEnd && m.Kind != CommandEnd) {
			break
		}
		n--
	}
	s.marks = s.marks[:n]
	if n == maxMarks {
		s.marks = s.marks[:copy(s.marks, s.marks[maxMarks/4:])]
	}
	s.marks = append(s.marks, m)
	s.forgetMarks()
	s.effect(&Effect{Kind: Marked, Data: marked[m.Kind : m.Kind+1]})
}

var marked = []byte("ABCD")

// forgetMarks drops the marks of commands of which no row is left.
func (s *Screen) forgetMarks() {
	gone := 0
	for i, m := range s.marks {
		if m.Pos.Row > s.hist.base {
			break
		}
		if m.Kind == PromptStart && i > 0 && s.marks[i-1].Pos.Row < s.hist.base {
			gone = i
		}
	}
	if gone > 0 {
		s.marks = s.marks[:copy(s.marks, s.marks[gone:])]
	}
}

// eraseMarks drops the marks after a place on the primary screen.
func (s *Screen) eraseMarks(y, x int) {
	if s.Alternate() {
		return
	}
	s.marks = s.marks[:marksUpTo(s.marks, Pos{s.hist.end() + y, x})]
}

// marksUpTo returns the number of marks that are not after p.
func marksUpTo(marks []Mark, p Pos) int {
	n := len(marks)
	for n > 0 && p.Before(marks[n-1].Pos) {
		n--
	}
	return n
}

// follow moves the marks of a row through a reflow. Those up to column x are now
// at to.
func follow(marks []Mark, row, x int, to Pos) []Mark {
	for len(marks) > 0 && (marks[0].Pos.Row < row || marks[0].Pos.Row == row && marks[0].Pos.Col <= x) {
		marks[0].Pos = to
		marks = marks[1:]
	}
	return marks
}

func (e *encoder) marks(marks []Mark) {
	e.num(len(marks))
	for _, m := range marks {
		e.num(int(m.Kind), m.Pos.Row, m.Pos.Col, m.Exit+1)
		e.str(m.Command)
	}
}

func (d *decoder) marks(s *Screen) {
	n := d.num(maxMarks)
	for i := 0; i < n && d.err == nil; i++ {
		m := Mark{Kind: MarkKind(d.num(int(CommandEnd))), Pos: Pos{d.num(s.hist.end() + s.rows - 1), d.num(MaxSize)}, Exit: d.num(math.MaxInt32) - 1, Command: string(d.bytes(maxCommand))}
		d.must(len(s.marks) == 0 || !m.Pos.Before(s.marks[len(s.marks)-1].Pos))
		s.marks = append(s.marks, m)
	}
	s.marks = slices.Clip(s.marks)
}
