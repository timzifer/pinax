// Package conformance compares pinax with other terminals.
package conformance

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/timzifer/pinax/screen"
)

// Image is the container with the libghostty-vt driver.
const Image = "pinax-oracle-ghostty:1.4.0"

// An Oracle is a running driver.
// It answers in order, so any number of goroutines can share it.
type Oracle struct {
	wait    func() error // for the end of the driver
	mu      sync.Mutex   // guards in and the order of waiting
	in      *bufio.Writer
	close   io.Closer
	waiting chan chan string
}

// Start runs the driver in a container.
func Start() (*Oracle, error) {
	cmd := exec.Command("docker", "run", "--rm", "-i", "--network=none", Image)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	o := &Oracle{wait: sync.OnceValue(cmd.Wait), in: bufio.NewWriter(in), close: in, waiting: make(chan chan string, 256)}
	go func() {
		r := bufio.NewReader(out)
		for c := range o.waiting {
			var n [4]byte
			if _, err := io.ReadFull(r, n[:]); err == nil {
				b := make([]byte, binary.LittleEndian.Uint32(n[:]))
				if _, err := io.ReadFull(r, b); err == nil {
					c <- string(b)
				}
			}
			close(c)
		}
	}()
	return o, nil
}

// Close ends the driver.
func (o *Oracle) Close() error {
	close(o.waiting)
	o.close.Close()
	return o.wait()
}

// Dump returns the state after in on a new terminal.
func (o *Oracle) Dump(cols, rows int, in []byte) (string, error) {
	req := binary.LittleEndian.AppendUint16(nil, uint16(cols))
	req = binary.LittleEndian.AppendUint16(req, uint16(rows))
	req = binary.LittleEndian.AppendUint32(req, uint32(len(in)))
	c := make(chan string, 1)
	o.mu.Lock()
	o.in.Write(append(req, in...))
	err := o.in.Flush()
	o.waiting <- c
	o.mu.Unlock()
	d, ok := <-c
	if !ok {
		return "", fmt.Errorf("the driver ended: %v", o.wait()) // 132 is an unknown instruction
	}
	if err != nil {
		return "", err
	}
	return d, nil
}

// Dump returns the state of pinax in the format of the driver.
func Dump(cols, rows int, in []byte) string {
	d, _ := dump(cols, rows, in)
	return d
}

// sizeMark is a change of the size in the input. It may be inside a sequence.
var sizeMark = regexp.MustCompile(`(?s)\x00\x01..`)

// leaves is a way from the alternate screen back to the primary one.
var leaves = regexp.MustCompile(`\x1b\[\?(47|1047|1049)l`)

var saves = regexp.MustCompile(`\x1b(7|\[s|\[\?104[89]h)`)

// play writes in to a new terminal and changes its size as driver.c does. It
// calls before ahead of each change, with the number of bytes read so far.
func play(cols, rows int, in []byte, effect func(*screen.Effect), before func(s *screen.Screen, n, cols int)) *screen.Screen {
	s := screen.New(screen.Options{Cols: cols, Rows: rows, Effect: effect})
	done := 0
	for {
		text, rest, ok := bytes.Cut(in[done:], []byte{0, 1})
		if !ok || len(rest) < 2 {
			s.Write(in[done:])
			return s
		}
		s.Write(text)
		done += len(text)
		if before != nil {
			before(s, done, int(rest[0]))
		}
		s.Resize(int(rest[0]), int(rest[1]))
		done += 4
	}
}

// quirk reports whether Ghostty reflows s in a way that pinax does not follow:
// it counts a spacer as text once the wide character after it is gone, and it
// moves a cursor on a wide character to a new spacer before it. Without a
// reflow, it cuts the scrollback, while pinax keeps the text.
func quirk(s *screen.Screen, cols int) bool {
	if s.Alternate() {
		return false // it is never reflowed
	}
	old, rows := s.Size()
	if c := s.Cursor(); s.Row(c.Y)[c.X].Wide() == screen.WideHead {
		return true
	}
	if cols != old && !s.Mode(7) && s.History() > 0 {
		return true
	}
	if cols > old && !s.Mode(7) {
		for y := range rows {
			if s.Wrapped(y) { // see noReflow
				return true
			}
		}
	}
	spacer := false
	row := func(cells []screen.Cell) bool {
		bad := spacer && (len(cells) == 0 || cells[0].Wide() != screen.WideHead)
		spacer = len(cells) == old && cells[old-1].Wide() == screen.WideSpacer
		return bad
	}
	for y := range s.History() {
		if cells, _ := s.HistoryRow(y); row(cells) {
			return true
		}
	}
	for y := range rows {
		if row(s.Row(y)) {
			return true
		}
	}
	return false
}

// dump also reports whether Ghostty can be expected to do the same.
func dump(cols, rows int, in []byte) (state string, same bool) {
	same = true
	hidden := false // the primary screen may have become different unseen
	var replies []byte
	s := play(cols, rows, in, func(e *screen.Effect) {
		if e.Kind == screen.Reply {
			replies = append(replies, e.Data...)
		}
	}, func(s *screen.Screen, n, to int) {
		same = same && !quirk(s, to)
		old, _ := s.Size()
		hidden = hidden || to != old && !s.Mode(7) && s.Alternate()
		// The driver cannot see whether the primary screen can be compared while
		// the alternate one hides it. Its cursor can get from there to the
		// alternate screen again.
		same = same && !(s.Alternate() && leaves.Match(in[n:]))
		// Nor does pinax follow what Ghostty does with a saved cursor that is
		// on such a character or behind the text.
		if same && !s.Alternate() && saves.Match(sizeMark.ReplaceAll(in[:n], nil)) {
			s = play(cols, rows, append(in[:n:n], "\x1b8"...), nil, nil)
			c := s.Cursor()
			row := s.Row(c.Y)[c.X:]
			same = row[0].Wide() != screen.WideHead && slices.ContainsFunc(row, func(c screen.Cell) bool { return !c.Empty() })
		}
	})
	same = same && (!hidden || s.Alternate())
	cols, rows = s.Size()
	var b strings.Builder
	c := s.Cursor()
	flag := map[bool]int{true: 1}
	fmt.Fprintf(&b, "cursor %d %d pending=%d alt=%d\nmodes", c.Y, c.X, flag[c.Pending], flag[s.Alternate()])
	for _, m := range []int{1, 5, 6, 7, 9, 12, 25, 45, 66, 69, 1000, 1002, 1003, 1004, 1005, 1006, 1007, 1015, 1016, 1045, 2004, 2026, 2027} {
		if s.Mode(m) {
			fmt.Fprintf(&b, " ?%d", m)
		}
	}
	for _, m := range []int{2, 4, 12, 20} {
		if s.ANSIMode(m) {
			fmt.Fprintf(&b, " %d", m)
		}
	}
	fmt.Fprintf(&b, "\nreplies %x\n", replies)
	color := func(c screen.Color) {
		if i, ok := c.Palette(); ok {
			fmt.Fprintf(&b, " p%d", i)
		} else if r, g, bl, ok := c.RGB(); ok {
			fmt.Fprintf(&b, " #%02x%02x%02x", r, g, bl)
		} else {
			b.WriteString(" -")
		}
	}
	line := func(mark string, y int, cells []screen.Cell, wrapped bool) {
		if wrapped {
			fmt.Fprintf(&b, "%s%d wraps\n", mark, y)
		}
		for x, c := range cells {
			st := s.Style(c)
			if c.Empty() && c.Wide() == screen.Narrow && st == (screen.Style{}) {
				continue
			}
			fmt.Fprintf(&b, "%s%d,%d ", mark, y, x)
			for i, r := range []rune(string(s.AppendText(nil, c))) {
				if i > 0 {
					b.WriteByte('+')
				}
				fmt.Fprintf(&b, "%X", r)
			}
			fmt.Fprintf(&b, " w%d", c.Wide())
			color(st.Fg)
			color(st.Bg)
			color(st.UnderlineColor)
			fmt.Fprintf(&b, " u%d ", st.Underline)
			for i, l := range "bfikvhsop" {
				if st.Attr>>i&1 != 0 {
					b.WriteRune(l)
				}
			}
			b.WriteString(" " + s.Link(st) + "\n")
		}
	}
	for y := range rows {
		line("", y, s.Row(y), s.Wrapped(y))
	}
	fmt.Fprintf(&b, "history %d\n", s.History())
	for y := range s.History() {
		cells, wrapped := s.HistoryRow(y)
		line("h", y, cells, wrapped)
	}
	return b.String(), same
}
