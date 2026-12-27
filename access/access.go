// Package access tells what a terminal shows to those who do not see it: as a
// tree of commands, output, links and images for a screen reader to walk
// through, and as news to read out.
//
// It knows nothing about the interfaces of systems (NSAccessibility, UI
// Automation, AT-SPI, ARIA), and holds no sentences: how to say that a command
// has failed is up to the host and its language.
package access

import (
	"strings"
	"unicode/utf8"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/screen"
)

// Role is what a Node is.
type Role uint8

const (
	// Terminal is the root.
	Terminal Role = iota
	// Command is a command with all that belongs to it, a group. Its Name is the
	// command line.
	Command
	// Prompt, Input and Output are the parts of a Command.
	Prompt
	Input
	Output
	// Text is text that belongs to no command. In a terminal without marks of the
	// shell, and in programs that use the whole screen, it is all there is.
	Text
	// Link is a hyperlink. Its Name is the text, and URI the address.
	Link
	// Image is a picture. Nothing is known of it but its size.
	Image
)

// A Node is an element of the tree.
type Node struct {
	Role Role
	Name string
	// Range is where it is. It is valid as long as any screen.Pos.
	Range screen.Range
	// State and Exit belong to a Command. Exit is -1 if it is not known.
	State blocks.State
	Exit  int
	// URI is the address of a Link. It has passed the policy.
	URI string
	// Width and Height are the size of an Image in pixels.
	Width, Height int
	Children      []Node
}

// Options limit a tree, as a scrollback can be long.
type Options struct {
	// Commands is the largest number of commands, of which the newest count. The
	// default is 50.
	Commands int
	// Rows is the largest number of rows that are searched for links and images
	// in each part, from its end on. The default is 1000.
	Rows int
}

// Tree returns what the terminal holds. The text of a node is that of its Range,
// which Read returns.
func Tree(s *screen.Screen, o Options) Node {
	if o.Commands <= 0 {
		o.Commands = 50
	}
	if o.Rows <= 0 {
		o.Rows = 1000
	}
	first, end := s.Rows()
	cols, rows := s.Size()
	root := Node{Role: Terminal, Name: s.Title(), Exit: -1, Range: screen.Range{Start: screen.Pos{Row: first}, End: screen.Pos{Row: end - 1, Col: cols}}}
	add := func(to *Node, role Role, r screen.Range) {
		if r.Empty() {
			return
		}
		n := Node{Role: role, Exit: -1, Range: r}
		n.Children = inside(s, r, o.Rows)
		to.Children = append(to.Children, n)
	}
	if s.Alternate() {
		root.Range.Start.Row = end - rows
		add(&root, Text, root.Range)
		return root
	}

	all := blocks.All(s)
	at := root.Range.Start
	if skip := len(all) - o.Commands; skip > 0 {
		all = all[skip:]
		at = all[0].Range().Start
	}
	for _, b := range all {
		r := b.Range()
		if r.End.Before(at) {
			continue // its rows are gone
		}
		text(s, screen.Range{Start: at, End: r.Start}, add, &root)
		n := Node{Role: Command, Name: b.Line, Range: r, State: b.State, Exit: b.Exit}
		add(&n, Prompt, b.Prompt)
		add(&n, Input, b.Command)
		add(&n, Output, b.Output)
		root.Children = append(root.Children, n)
		at = r.End
	}
	text(s, screen.Range{Start: at, End: root.Range.End}, add, &root)
	return root
}

// text adds what is between commands, if there is anything.
func text(s *screen.Screen, r screen.Range, add func(*Node, Role, screen.Range), to *Node) {
	if !r.Empty() && strings.TrimSpace(s.Copy(r)) != "" {
		add(to, Text, r)
	}
}

// Read returns the text of a part of the terminal. Lines that were wrapped are
// whole again.
func Read(s *screen.Screen, r screen.Range) string {
	if r.Empty() {
		return ""
	}
	return strings.TrimRight(s.Copy(r), "\n")
}

// inside returns the links and images in a range, in the order of the text.
func inside(s *screen.Screen, r screen.Range, most int) (all []Node) {
	cols, _ := s.Size()
	first, end := s.Rows()
	from, to := max(r.Start.Row, first, r.End.Row-most+1), min(r.End.Row, end-1)
	var parts []screen.ImagePart
	var buf []byte
	open := -1 // the link that may go on in the next cell
	for row := from; row <= to; row++ {
		lo, hi := r.Columns(row, cols)
		parts = s.AppendImages(parts[:0], row)
		for _, p := range parts {
			// It starts in the row that has its upper edge.
			if p.Dst.Min.Y < 0 && row > from || p.From < lo || p.From >= hi {
				continue
			}
			w, h := p.Image.Size()
			all = append(all, Node{
				Role: Image, Exit: -1, Width: w, Height: h,
				Range: screen.Range{Start: screen.Pos{Row: row, Col: p.From}, End: screen.Pos{Row: row, Col: p.To}},
			})
			open = -1
		}
		cells, wrapped := s.Line(row)
		for x := lo; x < min(hi, len(cells)); x++ {
			uri := s.Link(s.Style(cells[x]))
			if uri == "" {
				open = -1
				continue
			}
			if open < 0 || all[open].URI != uri {
				all = append(all, Node{Role: Link, Exit: -1, URI: uri, Range: screen.Range{Start: screen.Pos{Row: row, Col: x}}})
				open = len(all) - 1
			}
			n := &all[open]
			n.Range.End = screen.Pos{Row: row, Col: x + 1}
			if len(n.Name) < maxName {
				if cells[x].Empty() && cells[x].Wide() == screen.Narrow {
					n.Name += " "
				}
				buf = s.AppendText(buf[:0], cells[x])
				n.Name += string(buf)
			}
		}
		if !wrapped {
			open = -1
		}
	}
	return all
}

// maxName is about the longest name of a link in bytes.
const maxName = 1 << 10

// Plain returns s without what is only there to be seen: lines, blocks, Braille
// patterns as programs draw with, private characters, and long rows of
// punctuation. What is left has one space where something was.
func Plain(s string) string {
	var out strings.Builder
	gap := false
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		same := n
		for strings.HasPrefix(s[same:], s[:n]) {
			same += n
		}
		switch {
		case r == '\n':
			out.WriteByte('\n')
			gap = false
			s = s[n:]
			continue
		case r == ' ', picture(r), same >= 4*n && strings.ContainsRune("-=_*#~.+", r):
			gap = out.Len() > 0
			s = s[same:]
			continue
		}
		if gap && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte(' ')
		}
		gap = false
		out.WriteString(s[:n])
		s = s[n:]
	}
	return out.String()
}

func picture(r rune) bool {
	return r >= 0x2500 && r <= 0x259F || r >= 0x2800 && r <= 0x28FF || r >= 0xE000 && r <= 0xF8FF ||
		r >= 0x1FB00 && r <= 0x1FBFF || r >= 0xF0000
}
