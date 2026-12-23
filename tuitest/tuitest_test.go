package tuitest_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/tuitest"
)

// echo is a program that shows what it reads.
func echo(t testing.TB, start string) io.ReadWriter {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() {
		io.WriteString(outW, start)
		b := make([]byte, 100)
		for {
			n, err := inR.Read(b)
			if err != nil || string(b[:n]) == "q" {
				outW.Close()
				return
			}
			fmt.Fprintf(outW, "%q\r\n", b[:n])
		}
	}()
	t.Cleanup(func() { inW.Close(); outR.Close(); inR.Close() })
	return struct {
		io.Reader
		io.Writer
	}{outR, inW}
}

// trial is a test that may fail.
type trial struct {
	testing.TB
	log      strings.Builder
	failed   bool
	cleanups []func()
}

func (f *trial) Fatalf(format string, a ...any) {
	fmt.Fprintf(&f.log, format+"\n", a...)
	f.failed = true
	runtime.Goexit()
}
func (f *trial) Fatal(a ...any)               { f.Fatalf("%s", fmt.Sprint(a...)) }
func (f *trial) Logf(format string, a ...any) { fmt.Fprintf(&f.log, format+"\n", a...) }
func (f *trial) Failed() bool                 { return f.failed }
func (f *trial) Cleanup(c func())             { f.cleanups = append(f.cleanups, c) }

// try runs a test and returns what it logs, and whether it fails.
func try(t *testing.T, test func(t testing.TB)) (log string, failed bool) {
	f := &trial{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		test(f)
	}()
	<-done
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
	return f.log.String(), f.failed
}

func TestInput(t *testing.T) {
	term := tuitest.New(t, echo(t, "\x1b[?1000;1006;2004hready\r\n"), tuitest.Options{Cols: 40, Rows: 10})
	term.WaitText("ready")
	term.Press(input.ArrowUp, 0)
	term.WaitText(`"\x1b[A"`)
	term.Paste("x")
	term.WaitText(`"\x1b[200~x\x1b[201~"`)
	term.ClickText("ready")
	term.WaitText(`\x1b[<0;1;1m`)
	term.Type("q")
	term.WaitEnd()
}

// TestMouse clicks before the program asks for the mouse.
func TestMouse(t *testing.T) {
	for _, late := range []bool{true, false} {
		log, failed := try(t, func(t testing.TB) {
			r, w := io.Pipe()
			t.Cleanup(func() { w.Close() })
			got := make(chan string, 9)
			go func() {
				io.WriteString(w, "ready")
				if late {
					time.Sleep(50 * time.Millisecond)
					io.WriteString(w, "\x1b[?1000;1006h")
				}
			}()
			term := tuitest.New(t, struct {
				io.Reader
				io.Writer
			}{r, sink(got)}, tuitest.Options{Timeout: 500 * time.Millisecond})
			term.ClickText("ready")
			if s := <-got; !strings.HasPrefix(s, "\x1b[<0;1;1M") {
				t.Fatalf("got %q", s)
			}
		})
		if failed == late || !late && !strings.Contains(log, "does not use the mouse") {
			t.Errorf("late %v: %v, %s", late, failed, log)
		}
	}
}

type sink chan string

func (s sink) Write(b []byte) (int, error) { s <- string(b); return len(b), nil }

func TestGolden(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR")) // Windows
	o := tuitest.Options{Cols: 20, Rows: 3, Dir: filepath.Join(t.TempDir(), "new"), Timeout: 5 * time.Second}
	fast := o
	fast.Timeout = 200 * time.Millisecond
	const text = "\x1b[1mbold\x1b[0m \x1b[31mred"
	golden := func(start string, o tuitest.Options) func(t testing.TB) {
		return func(t testing.TB) { tuitest.New(t, echo(t, start), o).Golden("a") }
	}

	if log, failed := try(t, golden(text, fast)); !failed || !strings.Contains(log, tuitest.UpdateVar+"=1") {
		t.Errorf("without a file: %v, %s", failed, log)
	}
	t.Setenv(tuitest.UpdateVar, "1")
	if log, failed := try(t, golden(text, o)); failed {
		t.Fatal(log)
	}
	t.Setenv(tuitest.UpdateVar, "0")
	if log, failed := try(t, golden(text, o)); failed {
		t.Error(log)
	}
	// The files of a program that is slow to start are not empty.
	t.Setenv(tuitest.UpdateVar, "1")
	slow := func(t testing.TB) {
		r, w := io.Pipe()
		defer w.Close()
		time.AfterFunc(600*time.Millisecond, func() { io.WriteString(w, "late") })
		tuitest.New(t, struct {
			io.Reader
			io.Writer
		}{r, io.Discard}, o).Golden("slow")
	}
	if log, failed := try(t, slow); failed {
		t.Error(log)
	}
	if b, _ := os.ReadFile(filepath.Join(o.Dir, "slow.txt")); !strings.Contains(string(b), "late") {
		t.Errorf("a slow program: %s", b)
	}
	t.Setenv(tuitest.UpdateVar, "0")
	// Another way to the same screen.
	if log, failed := try(t, golden("\x1b[2;2Hx\x1b[H\x1b[31;1mold\x1b[2J\x1b[H\x1b[0;1mbold\x1b[0m\x1b[32m \x1b[31mred", o)); failed {
		t.Error(log)
	}

	log, failed := try(t, golden("\x1b[1mbold\x1b[0m \x1b[32mred", fast))
	if !failed || !strings.Contains(log, "- 0: 0-3 bold; 5-7 fg=1\n") || !strings.Contains(log, "+ 0: 0-3 bold; 5-7 fg=2\n") {
		t.Errorf("another colour: %v, %s", failed, log)
	}
	kept := 0
	for _, w := range strings.FieldsFunc(log, func(r rune) bool { return strings.ContainsRune(" \n;,", r) }) {
		switch {
		case strings.HasSuffix(w, "pinax-a.png"):
			if _, err := os.Stat(w); err == nil {
				kept |= 1
			}
		case strings.HasSuffix(w, ".pinax"):
			if f, err := os.Open(w); err == nil {
				size, _ := f.Seek(0, io.SeekEnd)
				if p, err := record.Open(f, size, record.PlayOptions{}); err == nil && p.Seek(time.Hour) == nil && p.Screen().Text() == "bold red\n\n\n" {
					kept |= 2
				}
				f.Close()
			}
		}
	}
	if kept != 3 {
		t.Errorf("picture and recording are not both kept (%d): %s", kept, log)
	}

	big := fast
	big.Render.Size = 20
	if log, failed := try(t, golden(text, big)); !failed || !strings.Contains(log, "not the picture") {
		t.Errorf("another size of the font: %v, %s", failed, log)
	}
}

func TestDescribe(t *testing.T) {
	s := screen.New(screen.Options{Cols: 12, Rows: 3})
	s.Write([]byte("\x1b]2;t\a\x1b]8;;https://a.b\alink\x1b]8;;\a \x1b[7m \x1b[0m\x1b[4:3;58:5:9m~\x1b[0m\r\n\x1b[44m世\x1b[0;33m   \x1b[4 q"))
	const want = `12x3, cursor underline in row 1 column 5, title "t"
────────
link  ~
世

────────
0: 0-3 link=https://a.b; 5 inverse; 6 curly-underline underline-color=9
1: 0-1 bg=4
`
	if got := tuitest.Describe(s); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
