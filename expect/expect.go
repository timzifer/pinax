// Package expect drives a program in a terminal: it types, waits until the
// screen shows something, and reads it. It is made for tests of terminal
// programs and for tools that run commands.
//
// The program may be anything that reads and writes bytes, such as the master
// side of a PTY. pinax does not start programs.
package expect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/screen"
)

// ErrClosed means that the output of the program ended before what was waited
// for.
var ErrClosed = errors.New("expect: the program has ended")

// maxPending bounds the input the program has not read yet.
const maxPending = 1 << 20

// A Terminal is a screen with a program behind it. Its methods may be called by
// several goroutines.
type Terminal struct {
	mu      sync.Mutex
	s       *screen.Screen
	changed chan struct{} // closed at the next change
	err     error         // why there will be no further output
	ended   int           // number of commands that have ended
	mouse   input.Mouse

	program io.ReadWriter
	pending []byte        // input not yet written
	queued  int           // bytes of input so far, with those in pending
	sent    int           // bytes of them that the program took
	lost    error         // why it takes no further input
	more    chan struct{} // there is some
	done    chan struct{} // reading has ended
}

// New connects a terminal to a program and reads its output until that ends.
// The caller then closes program. Replies to the questions of the program are
// sent; o.Effect gets all other effects, and must not use the Terminal.
func New(program io.ReadWriter, o screen.Options) *Terminal {
	t := &Terminal{program: program, changed: make(chan struct{}), more: make(chan struct{}, 1), done: make(chan struct{})}
	host := o.Effect
	o.Effect = func(e *screen.Effect) {
		if e.Kind == screen.Marked && e.Data[0] == 'D' {
			t.ended++
		}
		if e.Kind == screen.Reply {
			t.queue(e.Data)
		} else if host != nil {
			host(e)
		}
	}
	t.s = screen.New(o)
	go t.read()
	go t.write()
	return t
}

func (t *Terminal) read() {
	defer close(t.done)
	b := make([]byte, 32<<10)
	for {
		n, err := t.program.Read(b)
		t.mu.Lock()
		t.s.Write(b[:n])
		if err != nil {
			t.err = fmt.Errorf("%w: %w", ErrClosed, err)
		}
		close(t.changed)
		t.changed = make(chan struct{})
		t.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// write sends input on its own, so that a program that does not read cannot
// stop its output from being read.
func (t *Terminal) write() {
	for {
		select {
		case <-t.more:
		case <-t.done:
			return
		}
		t.mu.Lock()
		b := t.pending
		t.pending = nil
		t.mu.Unlock()
		n, err := t.program.Write(b)
		t.mu.Lock()
		t.sent += n
		if err != nil {
			// There may still be output, so this does not end the Terminal.
			t.lost = fmt.Errorf("expect: the program takes no input: %w", err)
			t.pending = nil
			close(t.changed)
			t.changed = make(chan struct{})
		}
		t.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// queue adds input. The lock is held.
func (t *Terminal) queue(b []byte) bool {
	if t.lost != nil || len(t.pending)+len(b) > maxPending {
		return false
	}
	t.pending = append(t.pending, b...)
	t.queued += len(b)
	select {
	case t.more <- struct{}{}:
	default:
	}
	return true
}

func (t *Terminal) send(f func(b []byte, s input.State) []byte) error {
	_, err := t.sendTo(f)
	return err
}

// sendTo is send, and returns the value of t.sent once all of it is written.
func (t *Terminal) sendTo(f func(b []byte, s input.State) []byte) (end int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return 0, t.err
	}
	if t.lost != nil {
		return 0, t.lost
	}
	if !t.queue(f(nil, input.StateOf(t.s))) {
		return 0, errors.New("expect: the program does not read its input")
	}
	return t.queued, nil
}

// Type sends text as if it was typed. A line feed is the Enter key.
//
// Input is written in the background. If that fails, the methods that send
// input return the error from then on.
func (t *Terminal) Type(text string) error {
	_, err := t.typeTo(text)
	return err
}

func (t *Terminal) typeTo(text string) (end int, err error) {
	return t.sendTo(func(b []byte, s input.State) []byte {
		for _, r := range text {
			e := input.KeyEvent{Text: string(r), Rune: r}
			switch r {
			case '\n':
				e = input.KeyEvent{Key: input.Enter}
			case '\t':
				e = input.KeyEvent{Key: input.Tab}
			}
			b = input.AppendKey(b, e, s)
		}
		return b
	})
}

// Press sends one key with modifiers.
func (t *Terminal) Press(k input.Key, mods input.Mods) error {
	return t.send(func(b []byte, s input.State) []byte {
		e := input.KeyEvent{Key: k, Mods: mods}
		if c := k.Rune(); c != 0 {
			e.Rune = c
			if mods&^input.Shift == 0 {
				e.Text = string(c)
				if mods&input.Shift != 0 {
					e.Text, e.Consumed = strings.ToUpper(e.Text), input.Shift
				}
			}
		}
		return input.AppendKey(b, e, s)
	})
}

// Paste sends text as if it was pasted.
func (t *Terminal) Paste(text string) error {
	return t.send(func(b []byte, s input.State) []byte { return input.AppendPaste(b, text, s) })
}

// Mouse sends an event of the mouse, if the program asked for such events.
func (t *Terminal) Mouse(e input.MouseEvent) error {
	return t.send(func(b []byte, s input.State) []byte { return t.mouse.Append(b, e, s) })
}

// Focus tells the program that the terminal gained or lost the focus, if it
// asked for that.
func (t *Terminal) Focus(gained bool) error {
	return t.send(func(b []byte, s input.State) []byte { return input.AppendFocus(b, gained, s) })
}

// Resize changes the size of the screen. The caller tells the PTY.
func (t *Terminal) Resize(cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.s.Resize(cols, rows)
}

// Look calls f with the screen. f must not keep it, change it or use t.
func (t *Terminal) Look(f func(s *screen.Screen)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(t.s)
}

// Text returns the text of the screen.
func (t *Terminal) Text() (text string) {
	t.Look(func(s *screen.Screen) { text = s.Text() })
	return text
}

// Wait waits until ok reports true, which it asks after every change. An update
// that the program has not finished (mode 2026) does not count. The error says
// what was on the screen, and if input was lost.
func (t *Terminal) Wait(ctx context.Context, ok func(s *screen.Screen) bool) error {
	return t.wait(ctx, 0, ok)
}

// wait is Wait for something that cannot happen before the program has taken
// input up to end.
func (t *Terminal) wait(ctx context.Context, end int, ok func(s *screen.Screen) bool) error {
	for {
		t.mu.Lock()
		if !t.s.Held() && ok(t.s) {
			t.mu.Unlock()
			return nil
		}
		changed, err := t.changed, t.err
		if err == nil && t.lost != nil && t.sent < end {
			err = t.lost
		}
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
			if t.lost != nil {
				err = fmt.Errorf("%w; %w", err, t.lost)
			}
		}
		text := ""
		if err != nil {
			text = t.s.Text()
		}
		t.mu.Unlock()
		if err != nil {
			return fmt.Errorf("%w; the screen shows:\n%s", err, text)
		}
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}

// WaitQuiet waits until the program has written nothing for a time, or has
// ended. That it is quiet does not mean that it is ready: if it is known what
// the screen will show, Wait is better.
func (t *Terminal) WaitQuiet(ctx context.Context, quiet time.Duration) error {
	timer := time.NewTimer(quiet)
	defer timer.Stop()
	for {
		t.mu.Lock()
		changed, err, held := t.changed, t.err, t.s.Held()
		t.mu.Unlock()
		if err != nil {
			return nil
		}
		select {
		case <-changed:
			timer.Reset(quiet)
		case <-timer.C:
			if !held {
				return nil
			}
			timer.Reset(quiet)
		case <-ctx.Done():
			return fmt.Errorf("%w; the screen keeps changing and shows:\n%s", ctx.Err(), t.Text())
		}
	}
}

// WaitText waits until the screen shows text, which may be wrapped.
func (t *Terminal) WaitText(ctx context.Context, text string) error {
	return t.Wait(ctx, func(s *screen.Screen) bool {
		_, end := s.Rows()
		cols, rows := s.Size()
		all := screen.Range{Start: screen.Pos{Row: end - rows}, End: screen.Pos{Row: end - 1, Col: cols}}
		return strings.Contains(s.Copy(all), text)
	})
}

// WaitPrompt waits until a shell with marks waits for a command.
func (t *Terminal) WaitPrompt(ctx context.Context) error {
	return t.Wait(ctx, func(s *screen.Screen) bool {
		b, ok := blocks.Last(s)
		return ok && b.State == blocks.Input && !s.Alternate()
	})
}

// Run waits for the prompt of a shell with marks, runs a command of one line,
// and returns its output and exit code once the shell is ready again. The shell
// has to mark the ends of commands too (OSC 133;D). The exit code is -1 if it
// does not tell it.
func (t *Terminal) Run(ctx context.Context, command string) (output string, exit int, err error) {
	if strings.ContainsAny(command, "\r\n") {
		return "", -1, errors.New("expect: a command must be one line")
	}
	if err := t.WaitPrompt(ctx); err != nil {
		return "", -1, err
	}
	before := 0
	t.Look(func(*screen.Screen) { before = t.ended })
	end, err := t.typeTo(command + "\n")
	if err != nil {
		return "", -1, err
	}
	err = t.wait(ctx, end, func(s *screen.Screen) bool {
		b, ok := blocks.Last(s)
		return ok && b.State == blocks.Input && !s.Alternate() && t.ended > before
	})
	if err != nil {
		return "", -1, err
	}
	exit = -1
	t.Look(func(s *screen.Screen) {
		if all := blocks.All(s); len(all) > 1 {
			b := all[len(all)-2]
			output, exit = blocks.Text(s, b.Output), b.Exit
		}
	})
	return output, exit, nil
}
