// Package blocks divides the text of a terminal into commands: the prompt, what
// the user typed, the output and the exit code.
//
// The shell has to mark them with OSC 133. fish does that by itself; for bash
// and zsh, see the scripts for shell integration of any modern terminal.
// Without marks there are no blocks.
package blocks

import (
	"strings"

	"github.com/timzifer/pinax/screen"
)

// State is how far a command has come.
type State uint8

const (
	// Prompt means that the shell draws its prompt.
	Prompt State = iota
	// Input means that the shell waits for a command.
	Input
	// Running means that the command runs.
	Running
	// Done means that the command has ended, or that there was none.
	Done
)

// A Block is a prompt and all that belongs to it. Its ranges may be empty. They
// are places on the primary screen, and valid as long as any screen.Pos. Some
// shells, such as fish, do not mark where the prompt ends: then Prompt holds
// the command too.
type Block struct {
	State                   State
	Prompt, Command, Output screen.Range
	// Line is the command as the shell has sent it, or as it is on the screen.
	Line string
	// Exit is the exit code, or -1 if it is not known.
	Exit int
}

// Range returns all of the block.
func (b Block) Range() screen.Range {
	r := screen.Range{Start: b.Prompt.Start, End: b.Prompt.End}
	for _, p := range []screen.Range{b.Command, b.Output} {
		if r.End.Before(p.End) {
			r.End = p.End
		}
	}
	return r
}

// All returns the blocks of a terminal, the oldest first.
func All(s *screen.Screen) []Block {
	marks := s.Marks()
	var all []Block
	for len(marks) > 0 {
		n := 1
		for n < len(marks) && marks[n].Kind != screen.PromptStart {
			n++
		}
		end, last := textEnd(s, marks[len(marks)-1].Pos), true
		if n < len(marks) {
			end, last = marks[n].Pos, false
		}
		all = append(all, block(s, marks[:n], end, last))
		marks = marks[n:]
	}
	return all
}

// Last returns the newest block, which tells what the shell does now.
func Last(s *screen.Screen) (Block, bool) {
	marks := s.Marks()
	for i := len(marks) - 1; i >= 0; i-- {
		if marks[i].Kind == screen.PromptStart || i == 0 {
			return block(s, marks[i:], textEnd(s, marks[len(marks)-1].Pos), true), true
		}
	}
	return Block{}, false
}

// LastDone returns the newest command that has ended.
func LastDone(s *screen.Screen) (Block, bool) {
	all := All(s)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].State == Done && all[i].Line != "" {
			return all[i], true
		}
	}
	return Block{}, false
}

// Text returns the text of a part of a block, without the end of its last line.
func Text(s *screen.Screen, r screen.Range) string {
	if r.Empty() || s.Alternate() {
		return ""
	}
	return strings.TrimSuffix(s.Copy(r), "\n")
}

// block makes a block of the marks up to the next prompt, which is at end.
func block(s *screen.Screen, marks []screen.Mark, end screen.Pos, last bool) (b Block) {
	b.Exit = -1
	defer func() {
		if b.Line == "" {
			b.Line = Text(s, b.Command)
		}
	}()
	part := &b.Prompt
	part.Start = marks[0].Pos
	begin := func(p *screen.Range, at screen.Pos) {
		part.End = at
		part = p
		part.Start, part.End = at, at
	}
	for _, m := range marks {
		switch m.Kind {
		case screen.InputStart:
			b.State = Input
			begin(&b.Command, m.Pos)
		case screen.OutputStart:
			b.State = Running
			b.Line = m.Command
			begin(&b.Output, m.Pos)
		case screen.CommandEnd:
			b.State, b.Exit = Done, m.Exit
			part.End = m.Pos
			return b // what follows is part of no command
		}
	}
	part.End = end
	if !last {
		b.State = Done
	} else if b.State == Prompt && s.Mode(2004) {
		// A shell that does not mark the end of its prompt turns on bracketed
		// paste when it is ready to read a line.
		b.State = Input
	}
	return b
}

// textEnd returns the end of the text up to the cursor.
func textEnd(s *screen.Screen, atLeast screen.Pos) screen.Pos {
	if s.Alternate() {
		return atLeast // the text is not to be seen
	}
	_, end := s.Rows()
	cols, rows := s.Size()
	p := screen.Pos{Row: end - rows + s.Cursor().Y, Col: cols}
	if p.Before(atLeast) {
		return atLeast
	}
	return p
}
