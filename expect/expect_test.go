package expect_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/expect"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/screen"
)

type program struct {
	io.Reader
	io.Writer
}

// shell is a shell that knows two commands.
func shell(in io.Reader, out io.WriteCloser) {
	defer out.Close()
	r := bufio.NewReader(in)
	for {
		fmt.Fprint(out, "\x1b]133;A\a$ \x1b]133;B\a")
		line, err := r.ReadString('\r')
		line = strings.TrimSuffix(line, "\r")
		if err != nil || line == "exit" {
			return
		}
		fmt.Fprintf(out, "%s\r\n\x1b]133;C\a", line)
		exit := 0
		if arg, ok := strings.CutPrefix(line, "echo "); ok {
			fmt.Fprintf(out, "%s\r\n", arg)
		} else {
			exit = 127
		}
		fmt.Fprintf(out, "\x1b]133;D;%d\a", exit)
	}
}

func start(t *testing.T, run func(io.Reader, io.WriteCloser)) (*expect.Terminal, context.Context) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go run(inR, outW)
	t.Cleanup(func() { inW.Close(); outR.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return expect.New(program{outR, inW}, screen.Options{Cols: 20, Rows: 5}), ctx
}

func TestRun(t *testing.T) {
	term, ctx := start(t, shell)
	for _, c := range []struct {
		command, output string
		exit            int
	}{{"echo a long line that wraps", "a long line that wraps", 0}, {"nope", "", 127}, {"echo x", "x", 0}} {
		output, exit, err := term.Run(ctx, c.command)
		if err != nil || output != c.output || exit != c.exit {
			t.Errorf("%s: %q, %d, %v", c.command, output, exit, err)
		}
	}
	term.Look(func(s *screen.Screen) {
		all := blocks.All(s)
		if len(all) != 4 || all[3].State != blocks.Input || all[0].Line != "echo a long line that wraps" ||
			blocks.Text(s, all[1].Range()) != "$ nope" {
			t.Errorf("%+v", all)
		}
	})
	if _, _, err := term.Run(ctx, "a\nb"); err == nil {
		t.Error("two lines")
	}
	if err := term.Type("exit\n"); err != nil {
		t.Error(err)
	}
	if err := term.WaitText(ctx, "never"); !errors.Is(err, expect.ErrClosed) || !strings.Contains(err.Error(), "echo x") {
		t.Error(err)
	}
}

// TestReplies checks that questions are answered, also if the program writes a
// lot before it reads.
func TestReplies(t *testing.T) {
	term, ctx := start(t, func(in io.Reader, out io.WriteCloser) {
		defer out.Close()
		io.WriteString(out, strings.Repeat("\x1b[6n", 5000)+"asked")
		b := make([]byte, 5000*len("\x1b[1;1R")+len("\x1b[1;5C"))
		if _, err := io.ReadFull(in, b); err == nil && strings.HasSuffix(string(b), "\x1b[1;5C") {
			io.WriteString(out, "ok")
			io.ReadFull(in, b)
		}
	})
	if err := term.WaitText(ctx, "asked"); err != nil {
		t.Fatal(err)
	}
	if err := term.Press(input.ArrowRight, input.Ctrl); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitText(ctx, "ok"); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err := term.WaitPrompt(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

// deaf is a program whose input is closed while its output stays open.
type deaf struct {
	io.Reader
	taken int // bytes that it takes before
}

func (d *deaf) Write(b []byte) (int, error) {
	if n := min(len(b), d.taken); n < len(b) {
		d.taken = 0
		return n, io.ErrClosedPipe
	}
	d.taken -= len(b)
	return len(b), nil
}

func TestInputLost(t *testing.T) {
	for _, taken := range []int{0, 3} {
		r, w := io.Pipe()
		defer w.Close()
		term := expect.New(&deaf{r, taken}, screen.Options{Cols: 20, Rows: 5})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		fmt.Fprint(w, "\x1b]133;A\a$ \x1b]133;B\a")

		// The shell can never run this, so there is nothing to wait for.
		_, _, err := term.Run(ctx, "echo a")
		if !errors.Is(err, io.ErrClosedPipe) || errors.Is(err, expect.ErrClosed) || ctx.Err() != nil {
			t.Fatalf("Run: %v", err)
		}
		for name, send := range map[string]func() error{
			"Type":  func() error { return term.Type("b") },
			"Press": func() error { return term.Press(input.Enter, 0) },
			"Paste": func() error { return term.Paste("b") },
		} {
			if err := send(); !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("%s: %v", name, err)
			}
		}

		// Output goes on, even with questions that cannot be answered.
		fmt.Fprint(w, "\x1b[clast words")
		if err := term.WaitText(ctx, "last words"); err != nil {
			t.Error(err)
		}
		short, stop := context.WithTimeout(ctx, 20*time.Millisecond)
		defer stop()
		if err := term.WaitText(short, "more"); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("a wait in vain does not tell of the lost input: %v", err)
		}
		w.Close()
		if err := term.WaitText(ctx, "more"); !errors.Is(err, expect.ErrClosed) {
			t.Errorf("at the end: %v", err)
		}
	}
}
