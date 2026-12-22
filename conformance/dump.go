// Package conformance compares pinax with other terminals.
package conformance

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"

	"github.com/timzifer/pinax/screen"
)

// Image is the container with the libghostty-vt driver.
const Image = "pinax-oracle-ghostty:1.4.0"

// An Oracle is a running driver.
// It answers in order, so any number of goroutines can share it.
type Oracle struct {
	cmd     *exec.Cmd
	mu      sync.Mutex // guards in and the order of waiting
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
	o := &Oracle{cmd: cmd, in: bufio.NewWriter(in), close: in, waiting: make(chan chan string, 256)}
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
	return o.cmd.Wait()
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
	if err != nil {
		return "", err
	}
	d, ok := <-c
	if !ok {
		return "", errors.New("the driver ended")
	}
	return d, nil
}

// Dump returns the state of pinax in the format of the driver.
func Dump(cols, rows int, in []byte) string {
	var replies []byte
	s := screen.New(screen.Options{Cols: cols, Rows: rows, Effect: func(e *screen.Effect) {
		if e.Kind == screen.Reply {
			replies = append(replies, e.Data...)
		}
	}})
	s.Write(in)
	var b strings.Builder
	c := s.Cursor()
	flag := map[bool]int{true: 1}
	fmt.Fprintf(&b, "cursor %d %d pending=%d alt=%d\nmodes", c.Y, c.X, flag[c.Pending], flag[s.Alternate()])
	for _, m := range []int{1, 5, 6, 7, 9, 12, 25, 45, 66, 69, 1000, 1002, 1003, 1004, 1005, 1006, 1007, 1015, 1016, 1045, 2004, 2026} {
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
	for y := range rows {
		if s.Wrapped(y) {
			fmt.Fprintf(&b, "%d wraps\n", y)
		}
		for x, c := range s.Row(y) {
			st := s.Style(c)
			if c.Empty() && c.Wide() == screen.Narrow && st == (screen.Style{}) {
				continue
			}
			fmt.Fprintf(&b, "%d,%d ", y, x)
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
	return b.String()
}
