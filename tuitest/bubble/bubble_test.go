package bubble_test

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
	"github.com/timzifer/pinax/tuitest"
	"github.com/timzifer/pinax/tuitest/bubble"
)

// TestMain turns the test into the program itself for TestPTY.
func TestMain(m *testing.M) {
	if os.Getenv("PINAX_APP") != "" {
		if _, err := tea.NewProgram(newApp()).Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func pictures(t *testing.T) render.Options {
	data, err := os.ReadFile("../../text/testdata/NotoColorEmoji-subset.ttf")
	if err != nil {
		t.Fatal(err)
	}
	emoji, err := text.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	f := fonts.Default()
	f.Fallback = emoji
	return render.Options{Fonts: f, Padding: 4}
}

// check compares with the golden files. The picture was drawn over the ones
// before, so it also checks that drawing all of it gives the same.
func check(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	term.Golden(name)
	var whole, updated *image.RGBA
	// The program is quiet now, so both show the same screen.
	updated = term.Picture()
	term.Expect().Look(func(s *screen.Screen) {
		r := render.New(pictures(t))
		whole = image.NewRGBA(r.Bounds(s.Size()))
		r.Draw(whole, s, render.View{})
	})
	if !bytes.Equal(whole.Pix, updated.Pix) {
		t.Errorf("%s: drawing what has changed differs from drawing it all", name)
	}
}

// session uses all of the app.
func session(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	check(t, term, "table")
	term.Press(input.ArrowDown, 0)
	term.Press(input.ArrowDown, 0)
	check(t, term, "table-moved")
	term.ClickText("Form")
	term.WaitText("your name")
	term.Type("Zoë 世界")
	check(t, term, "form-typed")
	term.Press(input.Enter, 0)
	check(t, term, "form-greeting")
	term.Press(input.Tab, 0)
	check(t, term, "styles")
	term.Resize(50, 16)
	check(t, term, "styles-small")
	term.Press(input.Tab, 0)
	check(t, term, "table-small")
}

func TestApp(t *testing.T) {
	t.Parallel()
	term := bubble.Run(t, newApp(), bubble.Options{Options: tuitest.Options{Cols: 64, Rows: 18, Render: pictures(t)}})
	session(t, term.Terminal)
	term.ClickText("Form")
	term.Send(step(0.6))
	term.WaitText("60%")
	check(t, term.Terminal, "form-progress")
	term.Press(input.KeyC, input.Ctrl)
	if m := term.Final().(*app); m.name.Value() != "Zoë 世界" || !m.dark || m.cols != 50 {
		t.Errorf("%q, dark %v, %d columns", m.name.Value(), m.dark, m.cols)
	}
	term.Wait(func(s *screen.Screen) bool { return !s.Alternate() && s.Cursor().Visible })
}

// start runs the app in a real PTY.
func start(t *testing.T, cols, rows int) *os.File {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = []string{"PINAX_APP=1", "TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8"}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		f.Close()
	})
	return f
}

// TestPTY runs the same program in a real PTY. It has to look the same.
func TestPTY(t *testing.T) {
	t.Parallel()
	if os.Getenv(tuitest.UpdateVar) != "" {
		t.Skip("TestApp writes the golden files")
	}
	f := start(t, 64, 18)
	term := tuitest.New(t, f, tuitest.Options{Cols: 64, Rows: 18, Render: pictures(t), Resize: func(cols, rows int) {
		if err := pty.Setsize(f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
			t.Error(err)
		}
	}})
	session(t, term)
	term.Press(input.KeyC, input.Ctrl)
	term.WaitEnd()
}

var corpus = flag.String("corpus", "", "file to write the output of the app to, for the comparison with Ghostty")

// TestCorpus records the app for package conformance.
func TestCorpus(t *testing.T) {
	if *corpus == "" {
		t.Skip("only with -corpus")
	}
	f := start(t, 80, 24)
	var out bytes.Buffer
	term := tuitest.New(t, struct {
		io.Reader
		io.Writer
	}{io.TeeReader(f, &out), f}, tuitest.Options{})
	term.WaitText("Ciudad")
	term.Press(input.ArrowDown, 0)
	term.Press(input.ArrowDown, 0)
	term.ClickText("Form")
	term.WaitText("your name")
	term.Type("Zoë 世界")
	term.WaitText("Zoë 世界")
	term.Press(input.Enter, 0)
	term.WaitText("Hello")
	term.Press(input.Tab, 0)
	term.WaitText("still in line")
	term.Press(input.Tab, 0)
	term.WaitText("Ciudad")
	term.Press(input.Tab, 0)
	term.WaitText("Hello")
	term.Press(input.Tab, 0)
	term.WaitText("still in line")
	term.Expect().Look(func(*screen.Screen) { // nothing reads now
		if err := os.WriteFile(*corpus, out.Bytes(), 0o644); err != nil {
			t.Error(err)
		}
	})
}

// inline is a program that stays in the lines of the shell.
type inline int

func (m inline) Init() tea.Cmd { return nil }

func (m inline) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		return m + inline(len(msg.Content)), nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "+":
			return m + 1, tea.Println("one more")
		case "q":
			return m, tea.Quit
		case "!":
			panic("as asked")
		}
	}
	return m, nil
}

func (m inline) View() tea.View {
	return tea.NewView(fmt.Sprintf("count\n%s %d\n", strings.Repeat("*", int(m)), int(m)))
}

func TestInline(t *testing.T) {
	t.Parallel()
	term := bubble.Run(t, inline(0), bubble.Options{Options: tuitest.Options{Cols: 20, Rows: 8}})
	term.WaitText("count")
	term.Type("+++")
	term.Paste("ab\nc")
	term.WaitText("******* 7")
	term.Type("q")
	if m := term.Final(); m != inline(7) {
		t.Error(m)
	}
	term.WaitEnd()
	term.Golden("inline") // the last view stays
}

// failing is a test that may fail.
type failing struct {
	testing.TB
	errors   []string
	cleanups []func()
}

func (f *failing) Errorf(format string, a ...any) {
	f.errors = append(f.errors, fmt.Sprintf(format, a...))
}
func (f *failing) Failed() bool     { return len(f.errors) > 0 }
func (f *failing) Cleanup(c func()) { f.cleanups = append(f.cleanups, c) }
func (f *failing) end() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}

func TestPanic(t *testing.T) {
	stderr := os.Stderr
	t.Cleanup(func() { os.Stderr = stderr })
	if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stderr = null // Bubble Tea prints the stack there
		defer null.Close()
	}
	t.Setenv("TMPDIR", t.TempDir())
	f := &failing{TB: t}
	term := bubble.Run(f, inline(0), bubble.Options{})
	term.WaitText("count")
	term.Type("!")
	term.WaitEnd()
	f.end()
	if len(f.errors) != 1 || !strings.Contains(f.errors[0], "panic") {
		t.Errorf("%q", f.errors)
	}
}
