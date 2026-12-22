package conformance

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/expect"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/screen"
)

type pipes struct {
	io.Reader
	io.Writer
}

// TestShells runs commands in real shells, reads their output, exit codes and
// the state of the shell, and uses a program on the alternate screen.
func TestShells(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command("docker", "run", "--rm", "-i", "--network=none", "pinax-shells", shell)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Skip(err)
			}
			defer func() { in.Close(); cmd.Wait() }()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			term := expect.New(pipes{out, in}, screen.Options{Cols: 60, Rows: 12})
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(term.WaitPrompt(ctx))
			for _, c := range []struct {
				command, output string
				exit            int
			}{
				{"echo hello", "hello", 0},
				{"sh -c 'exit 3'", "", 3},
				{"seq 1 40", strings.TrimSpace(strings.Join(strings.Fields("1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33 34 35 36 37 38 39 40"), "\n")), 0},
				{"echo '" + strings.Repeat("wide 世界 ", 12) + "'", strings.TrimSpace(strings.Repeat("wide 世界 ", 12)), 0},
				{"printf 'no newline'", "no newline", 0},
				{"clear", "", 0},
				{"echo again; false", "again", 1},
			} {
				output, exit, err := term.Run(ctx, c.command)
				must(err)
				// zsh and fish show a missing line end with a character of their own.
				if output = strings.TrimRight(output, "%#⏎ \n"); output != c.output || exit != c.exit {
					t.Errorf("%s: %q, exit %d, want %q, %d", c.command, output, exit, c.output, c.exit)
				}
			}
			term.Look(func(s *screen.Screen) {
				b, ok := blocks.LastDone(s)
				if !ok || b.Line != "echo again; false" {
					t.Errorf("the last command is %q", b.Line)
				}
			})

			must(term.Type("seq 1 99 | less\n"))
			must(term.Wait(ctx, func(s *screen.Screen) bool {
				b, _ := blocks.Last(s)
				return s.Alternate() && b.State == blocks.Running && strings.HasPrefix(s.Text(), "1\n2\n")
			}))
			must(term.Press(input.KeyG, input.Shift))
			must(term.WaitText(ctx, "99\n"))
			must(term.Press(input.KeyQ, 0))
			must(term.WaitPrompt(ctx))
			must(term.Type("exit\n"))
			err = term.Wait(ctx, func(*screen.Screen) bool { return false })
			if !strings.Contains(err.Error(), "ended") {
				t.Error(err)
			}
		})
	}
}
