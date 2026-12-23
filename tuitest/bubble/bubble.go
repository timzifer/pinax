// Package bubble tests Bubble Tea programs in a real terminal emulator, but
// without a terminal: package tuitest types, clicks and compares the screen
// with golden files.
//
//	func TestForm(t *testing.T) {
//		term := bubble.Run(t, newForm(), bubble.Options{})
//		term.WaitText("Name:")
//		term.Type("Ada\n")
//		term.Golden("form")
//	}
//
// The model runs as in production: Bubble Tea draws it, asks the terminal what
// it can do, and reads keys and mouse events as bytes.
package bubble

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/timzifer/pinax/tuitest"
)

// Options configure Run.
type Options struct {
	tuitest.Options
	// Env are the environment variables that Bubble Tea sees, instead of those
	// of the test, so that a test does the same everywhere. The default is a
	// terminal with all colours.
	Env []string
	// Program are more options for the program. Its colours are not looked up
	// but always complete, unless there is a tea.WithColorProfile here.
	Program []tea.ProgramOption
}

// A Terminal is a terminal in which a Bubble Tea program runs.
type Terminal struct {
	*tuitest.Terminal
	// Program is the program, such as for Send.
	Program *tea.Program

	t       testing.TB
	timeout time.Duration
	done    chan struct{} // closed when the program has ended
	model   tea.Model     // then the last one
	err     error
}

// Run starts a program and ends it with the test. The test fails if the
// program ends with an error or a panic.
func Run(t testing.TB, model tea.Model, o Options) *Terminal {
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
	if o.Env == nil {
		o.Env = []string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8"}
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	opts := append([]tea.ProgramOption{
		tea.WithInput(inR), tea.WithOutput(cooked{outW}), tea.WithEnvironment(o.Env),
		tea.WithWindowSize(o.Cols, o.Rows), tea.WithColorProfile(colorprofile.TrueColor), tea.WithoutSignalHandler(),
	}, o.Program...)

	term := &Terminal{t: t, Program: tea.NewProgram(model, opts...), timeout: o.Timeout, done: make(chan struct{})}
	resized := o.Resize
	o.Resize = func(cols, rows int) {
		if resized != nil {
			resized(cols, rows)
		}
		term.Program.Send(tea.WindowSizeMsg{Width: cols, Height: rows})
	}
	term.Terminal = tuitest.New(t, struct {
		io.Reader
		io.Writer
	}{outR, inW}, o.Options)
	go func() {
		defer close(term.done)
		term.model, term.err = term.Program.Run()
		outW.Close()
		inR.Close()
	}()
	t.Cleanup(func() {
		ended := false
		select {
		case <-term.done:
			ended = true
		default:
			term.Program.Kill()
		}
		select {
		case <-term.done:
		case <-time.After(o.Timeout):
			t.Error("bubble: the program does not end")
		}
		inW.Close()
		outR.Close()
		if err := term.err; ended && err != nil || errors.Is(err, tea.ErrProgramPanic) {
			t.Errorf("bubble: the program ended with: %v", err)
		}
	})
	return term
}

// Send sends a message to the model.
func (t *Terminal) Send(m tea.Msg) { t.Program.Send(m) }

// Final waits until the program has ended by itself, and returns its last
// model.
func (t *Terminal) Final() tea.Model {
	t.t.Helper()
	select {
	case <-t.done:
	case <-time.After(t.timeout):
		t.t.Fatalf("the program has not ended; the screen shows:\n%s", t.Text())
	}
	return t.model
}

// cooked turns LF into CR LF, as the terminal driver does. Bubble Tea counts on
// that if its input is no terminal, except on Windows.
type cooked struct{ w io.Writer }

func (c cooked) Write(b []byte) (int, error) {
	out := b
	if runtime.GOOS != "windows" {
		out = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	}
	if _, err := c.w.Write(out); err != nil {
		return 0, err
	}
	return len(b), nil
}
