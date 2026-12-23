// Package tuitest tests programs that draw in a terminal. It types and clicks,
// waits for what the screen should show, and compares the screen with golden
// files: a text that a review can read, and a picture.
//
//	term := tuitest.New(t, pty, tuitest.Options{Cols: 60, Rows: 20})
//	term.WaitText("Name:")
//	term.Type("Ada\n")
//	term.Golden("greeting") // testdata/greeting.txt and testdata/greeting.png
//
// To write the golden files, run the tests with PINAX_UPDATE=1, and look at
// what they show. No display, GPU or browser is needed.
//
// The program is anything that reads and writes bytes, such as the master side
// of a PTY. Package tuitest/bubble, a module of its own, runs Bubble Tea models
// without one.
//
// All methods end the test if something goes wrong, so they must be called by
// the goroutine of the test.
package tuitest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/timzifer/pinax/expect"
	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/internal/golden"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
)

// UpdateVar is the environment variable that makes Golden write its files. It
// is not a flag, since many packages define a flag -update already.
const UpdateVar = "PINAX_UPDATE"

// quiet is how long nothing may change before a golden file is written.
const quiet = 300 * time.Millisecond

// Options configure a Terminal.
type Options struct {
	// Cols and Rows are the size of the terminal. The default is 80 by 24.
	Cols, Rows int
	// Timeout is the longest that one call waits. The default is 10 seconds.
	Timeout time.Duration
	// Dir is the directory of the golden files. The default is testdata.
	Dir string
	// TextOnly leaves out the pictures.
	TextOnly bool
	// Render configures the pictures. The default font is that of package
	// fonts, which has neither emoji nor CJK.
	Render render.Options
	// Screen configures the terminal further. Its size is not used.
	Screen screen.Options
	// Resize tells the program about a new size, such as with an ioctl of the
	// PTY.
	Resize func(cols, rows int)
}

// A Terminal is a terminal with a program under test.
type Terminal struct {
	t    testing.TB
	o    Options
	term *expect.Terminal

	r   *render.Renderer
	img *image.RGBA

	mu    sync.Mutex // guards the rest
	wrote bool       // the program has written something
	rec   *record.Recorder
	taped bytes.Buffer
}

// New connects a terminal to a program. The caller ends the program. If the
// test fails, a recording of the session is kept, and the log says where.
func New(t testing.TB, program io.ReadWriter, o Options) *Terminal {
	t.Helper()
	if o.Cols == 0 {
		o.Cols = 80
	}
	if o.Rows == 0 {
		o.Rows = 24
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.Dir == "" {
		o.Dir = "testdata"
	}
	if o.Render.Fonts.Regular == nil {
		fallback := o.Render.Fonts.Fallback
		o.Render.Fonts = fonts.Default()
		o.Render.Fonts.Fallback = fallback
	}
	o.Screen.Cols, o.Screen.Rows = o.Cols, o.Rows
	term := &Terminal{t: t, o: o, r: render.New(o.Render)}

	start := time.Now()
	so := o.Screen
	so.Effect = nil
	rec, err := record.New(&term.taped, so, record.Options{Clock: func() time.Duration { return time.Since(start) }})
	if err != nil {
		t.Fatal(err)
	}
	term.rec = rec
	t.Cleanup(term.keep)
	term.term = expect.New(&tape{program, term}, o.Screen)
	return term
}

// tape records the output of a program.
type tape struct {
	io.ReadWriter
	t *Terminal
}

func (p *tape) Read(b []byte) (int, error) {
	n, err := p.ReadWriter.Read(b)
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	p.t.wrote = p.t.wrote || n > 0
	if p.t.rec != nil {
		p.t.rec.Write(b[:n])
	}
	return n, err
}

// keep saves the recording of a test that failed.
func (t *Terminal) keep() {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.rec
	t.rec = nil
	if !t.t.Failed() || rec.Close() != nil {
		return
	}
	f, err := os.CreateTemp("", "pinax-*.pinax")
	if err != nil {
		t.t.Log(err)
		return
	}
	defer f.Close()
	if _, err := f.Write(t.taped.Bytes()); err != nil {
		t.t.Log(err)
		return
	}
	t.t.Logf("the session is recorded in %s; to watch it: go run github.com/timzifer/pinax/examples/viewer %[1]s", f.Name())
}

func (t *Terminal) must(err error) {
	t.t.Helper()
	if err != nil {
		t.t.Fatal(err)
	}
}

func (t *Terminal) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.t.Context(), t.o.Timeout)
}

// Expect returns the terminal behind t, for what t does not offer.
func (t *Terminal) Expect() *expect.Terminal { return t.term }

// Type sends text as if it was typed. A line feed is the Enter key.
func (t *Terminal) Type(text string) {
	t.t.Helper()
	t.must(t.term.Type(text))
}

// Press sends one key with modifiers.
func (t *Terminal) Press(k input.Key, mods input.Mods) {
	t.t.Helper()
	t.must(t.term.Press(k, mods))
}

// Paste sends text as if it was pasted.
func (t *Terminal) Paste(text string) {
	t.t.Helper()
	t.must(t.term.Paste(text))
}

// Mouse sends an event of the mouse. It waits until the program asks for such
// events, since many do so only after they have drawn the first screen.
func (t *Terminal) Mouse(e input.MouseEvent) {
	t.t.Helper()
	ctx, cancel := t.context()
	defer cancel()
	if err := t.term.Wait(ctx, func(s *screen.Screen) bool { return input.StateOf(s).Tracking != 0 }); err != nil {
		t.t.Fatalf("the program does not use the mouse: %v", err)
	}
	t.must(t.term.Mouse(e))
}

// Click presses and releases the left button on a cell, counted from 0.
func (t *Terminal) Click(col, row int) {
	t.t.Helper()
	t.Mouse(input.MouseEvent{Button: input.Left, Col: col, Row: row})
	t.Mouse(input.MouseEvent{Action: input.Release, Button: input.Left, Col: col, Row: row})
}

// ClickText waits until the screen shows text, and clicks on the start of the
// first place that does.
func (t *Terminal) ClickText(text string) {
	t.t.Helper()
	var at screen.Pos
	t.Wait(func(s *screen.Screen) bool {
		_, end := s.Rows()
		_, rows := s.Size()
		for r := range s.Find(text, screen.FindOptions{MatchCase: true}) {
			if r.Start.Row >= end-rows {
				at = screen.Pos{Row: r.Start.Row - (end - rows), Col: r.Start.Col}
				return true
			}
		}
		return false
	})
	t.Click(at.Col, at.Row)
}

// Resize changes the size of the terminal and tells the program, for which
// Options.Resize is needed.
func (t *Terminal) Resize(cols, rows int) {
	t.t.Helper()
	if t.o.Resize == nil {
		t.t.Fatal("tuitest: Options.Resize is not set, so the program would not learn of the new size")
	}
	t.mu.Lock()
	if t.rec != nil {
		t.rec.Resize(cols, rows)
	}
	t.mu.Unlock()
	t.term.Resize(cols, rows)
	t.o.Resize(cols, rows)
}

// Text returns the text of the screen, one line for each row.
func (t *Terminal) Text() string { return t.term.Text() }

// Wait waits until ok reports true. ok must not keep the screen or change it.
func (t *Terminal) Wait(ok func(s *screen.Screen) bool) {
	t.t.Helper()
	ctx, cancel := t.context()
	defer cancel()
	t.must(t.term.Wait(ctx, ok))
}

// WaitText waits until the screen shows text, which may be wrapped.
func (t *Terminal) WaitText(text string) {
	t.t.Helper()
	ctx, cancel := t.context()
	defer cancel()
	if err := t.term.WaitText(ctx, text); err != nil {
		t.t.Fatalf("waiting for %q: %v", text, err)
	}
}

// WaitEnd waits until the output of the program ends.
func (t *Terminal) WaitEnd() {
	t.t.Helper()
	ctx, cancel := t.context()
	defer cancel()
	if err := t.term.Wait(ctx, func(*screen.Screen) bool { return false }); !errors.Is(err, expect.ErrClosed) {
		t.t.Fatalf("waiting for the end: %v", err)
	}
}

// Picture returns a picture of the screen as it is now.
func (t *Terminal) Picture() *image.RGBA {
	var c *image.RGBA
	t.term.Look(func(s *screen.Screen) { c = t.draw(s) })
	return c
}

// draw draws over the last picture, as a window would.
func (t *Terminal) draw(s *screen.Screen) *image.RGBA {
	if b := t.r.Bounds(s.Size()); t.img == nil || t.img.Rect != b {
		t.img = image.NewRGBA(b)
		t.r.Invalidate()
	}
	t.r.Draw(t.img, s, render.View{})
	c := *t.img
	c.Pix = bytes.Clone(c.Pix)
	return &c
}

// Golden waits until the screen is as in the golden files: name.txt holds text,
// styles and cursor, name.png the picture. It does not matter how the program
// gets there, so no other wait is needed before. A screen that is right only
// for a moment counts too.
//
// With PINAX_UPDATE=1 it waits until nothing changes any more, and writes the
// files. A program with a clock or a spinner has to hold them still for that.
func (t *Terminal) Golden(name string) {
	t.t.Helper()
	ctx, cancel := t.context()
	defer cancel()
	text, picture := filepath.Join(t.o.Dir, name+".txt"), filepath.Join(t.o.Dir, name+".png")
	update := os.Getenv(UpdateVar) != "" && os.Getenv(UpdateVar) != "0"

	var got string
	var img *image.RGBA
	look := func(s *screen.Screen) {
		got = Describe(s)
		if !t.o.TextOnly {
			img = t.draw(s)
		}
	}
	if update {
		// A program that is slow to start is quiet too.
		t.must(t.term.Wait(ctx, func(*screen.Screen) bool {
			t.mu.Lock()
			defer t.mu.Unlock()
			return t.wrote
		}))
		t.must(t.term.WaitQuiet(ctx, quiet))
		t.term.Look(look)
		t.must(os.MkdirAll(filepath.Dir(text), 0o755))
		t.must(os.WriteFile(text, []byte(got), 0o644))
	} else {
		b, err := os.ReadFile(text)
		if os.IsNotExist(err) {
			t.t.Fatalf("%v; to write it, run the test with %s=1", err, UpdateVar)
		}
		t.must(err)
		want := strings.ReplaceAll(string(b), "\r\n", "\n") // git may have added them
		err = t.term.Wait(ctx, func(s *screen.Screen) bool {
			if Describe(s) != want {
				return false
			}
			look(s)
			return true
		})
		if err != nil {
			t.term.Look(look)
			out := ""
			if img != nil {
				// Fails, as nothing is as before, and keeps the picture.
				if err := golden.Picture(picture, img, false); err != nil {
					out = "\n" + err.Error()
				}
			}
			reason := "in time"
			if errors.Is(err, expect.ErrClosed) {
				reason = "before the program ended"
			}
			t.t.Fatalf("the screen did not become as in %s %s (- want, + got):\n%s%s", text, reason, diff(want, got), out)
		}
	}
	if img == nil {
		return
	}
	if err := golden.Picture(picture, img, update); os.IsNotExist(err) {
		t.t.Fatalf("%v; to write it, run the test with %s=1", err, UpdateVar)
	} else if err != nil {
		t.t.Fatalf("the text is right, but not the picture: %v", err)
	}
}

// diff shows the lines that differ.
func diff(want, got string) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	// Longest common subsequence; the texts are short.
	n := make([][]int, len(a)+1)
	for i := range n {
		n[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				n[i][j] = n[i+1][j+1] + 1
			} else {
				n[i][j] = max(n[i+1][j], n[i][j+1])
			}
		}
	}
	var out strings.Builder
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			fmt.Fprintf(&out, "  %s\n", a[i])
			i++
			j++
		case j == len(b) || i < len(a) && n[i+1][j] >= n[i][j+1]:
			fmt.Fprintf(&out, "- %s\n", a[i])
			i++
		default:
			fmt.Fprintf(&out, "+ %s\n", b[j])
			j++
		}
	}
	return out.String()
}
