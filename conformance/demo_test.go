package conformance

import (
	"bufio"
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/expect"
	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/screen"
)

var demo = flag.Bool("demo", false, "record the session of examples/viewer again")

// TestDemo records a session of 200 columns, typed at the pace of a person.
func TestDemo(t *testing.T) {
	if !*demo {
		t.Skip("only with -demo")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("docker", "run", "--rm", "-i", "--network=none", "-e", "COLUMNS=200", "-e", "LINES=40", "pinax-shells", "bash")
	in, err := cmd.StdinPipe()
	must(err)
	out, err := cmd.StdoutPipe()
	must(err)
	f, err := os.Create("../examples/viewer/session.pinax")
	must(err)
	defer f.Close()
	w := bufio.NewWriter(f)
	so := screen.Options{Cols: 200, Rows: 40}
	start := time.Now()
	r, err := record.New(w, so, record.Options{Clock: func() time.Duration { return time.Since(start) }})
	must(err)
	must(cmd.Start())
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	term := expect.New(pipes{io.TeeReader(out, r), in}, so)
	run := func(line string) {
		t.Helper()
		must(term.WaitPrompt(ctx))
		time.Sleep(600 * time.Millisecond)
		for _, c := range line {
			must(term.Type(string(c)))
			time.Sleep(45 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		n := 0
		term.Look(func(s *screen.Screen) { n = len(blocks.All(s)) })
		must(term.Type("\n"))
		// The old prompt is there until the shell has read the line.
		must(term.Wait(ctx, func(s *screen.Screen) bool {
			b, _ := blocks.Last(s)
			return b.State != blocks.Input || len(blocks.All(s)) > n
		}))
	}
	run("ls --color=always /etc")
	run(`dpkg-query -W -f=$'\e[33m${Package}\e[m ${Version} needs ${Depends}\n' zsh fish less python3-minimal`)
	run("grep --color=always -rn 'root' /etc/passwd /etc/group /etc/login.defs")
	run(`for i in $(seq 0 4 100); do printf '\r\e[32m%3d%% \e[42m%*s\e[m' $i $((i*3/2+1)) ''; sleep 0.08; done; echo`)
	run("less /etc/login.defs")
	must(term.Wait(ctx, (*screen.Screen).Alternate))
	for range 3 {
		time.Sleep(900 * time.Millisecond)
		must(term.Press(input.Space, 0))
	}
	time.Sleep(900 * time.Millisecond)
	must(term.Press(input.KeyQ, 0))
	run("ls /missing")
	must(term.WaitPrompt(ctx))
	time.Sleep(time.Second)
	in.Close()
	must(ignoreEnded(term.Wait(ctx, func(*screen.Screen) bool { return false })))
	cmd.Wait()
	must(r.Close())
	must(w.Flush())
}

func ignoreEnded(err error) error {
	if strings.Contains(err.Error(), "ended") {
		return nil
	}
	return err
}
