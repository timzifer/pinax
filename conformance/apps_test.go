package conformance

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
	"github.com/timzifer/pinax/tuitest"
)

// A step is something a user does, and the name of the golden files of what
// the program then shows.
type step struct {
	do   func(t *tuitest.Terminal)
	name string
}

// apps are programs made with the common libraries, see apps/Dockerfile. The
// first text is there when the program is ready. They must show the same each
// time: no clocks, and nothing at random.
var apps = []struct {
	name, command, ready string
	steps                []step
}{
	// Bubble Tea v2
	{"superfile", "superfile", "Thanks", []step{{nil, "welcome"}, {typed("\n"), "start"}, {typed("jj"), "down"}, {resized(100, 30), "large"}}},
	{"jqp", "jqp -f data.json", "cities", []step{{nil, "start"}, {typed(".cities[].name\n"), "query"}, {resized(60, 20), "small"}}},
	{"fx", "fx data.json", "cities", []step{{nil, "start"}, {typed("jjjj"), "down"}, {typed("E"), "collapsed"}, {typed("/quoted\n"), "search"}, {resized(40, 12), "small"}}},
	{"tea-list-default", "tea-list-default", "Raspberry", []step{{typed("jj"), "down"}, {typed("/"), "filter"}, {resized(50, 16), "small"}}},
	{"tea-split-editors", "tea-split-editors", "1", []step{{typed("one 世界\ntwo 😀\tx"), "typed"}, {resized(60, 14), "small"}}},
	{"tea-canvas", "tea-canvas", "Goodbye", []step{{nil, "start"}, {typed(" "), "swapped"}}},
	{"tea-clickable", "tea-clickable", "Click to spawn", []step{{nil, "start"}}},
	{"tea-table", "tea-table", "Tokyo", []step{{typed("jjj"), "down"}}},
	{"tea-table-resize", "tea-table-resize", "", []step{{nil, "start"}, {resized(100, 20), "large"}, {resized(40, 20), "small"}}},
	{"tea-tabs", "tea-tabs", "Lip Gloss", []step{{typed("ll"), "right"}}},
	{"tea-textarea", "tea-textarea", "", []step{{typed("a long line that has to wrap 世界 👩\u200d👩\u200d👧 because it goes on\n\tx"), "typed"}}},
	{"tea-views", "tea-views", "", []step{{nil, "start"}}},
	// Bubble Tea v1
	{"glow", "glow -p -s dark README.md", "Sample", []step{{nil, "start"}, {resized(50, 16), "small"}, {typed("d"), "down"}}},
	{"gum-filter", "ls -R | gum filter --height 12", "README.md", []step{{typed("md"), "typed"}}},
	{"gum-choose", "gum choose --no-limit one 'two 世界' 'three 😀'", "one", []step{{typed(" j j"), "chosen"}}},
	// gocui
	{"lazygit", "lazygit", "notes.txt", []step{{nil, "start"}, {clicked(8, 7), "clicked"}, {typed("4"), "log"}, {resized(120, 36), "large"}, {typed("\n"), "commit"}, {typed("?"), "help"}}},
	// tview
	{"gdu", "gdu docs", "zero.bin", []step{{nil, "start"}, {typed("j"), "down"}, {typed("?"), "help"}}},
	// its own
	{"fzf", "seq 1 1000 | fzf --border --preview 'echo item {}; cat README.md'", "1000/1000", []step{{typed("42"), "typed"}, {typed("\x1b[A"), "up"}, {resized(60, 16), "small"}}},
}

func typed(keys string) func(*tuitest.Terminal) {
	return func(t *tuitest.Terminal) { t.Type(keys) }
}

func clicked(col, row int) func(*tuitest.Terminal) {
	return func(t *tuitest.Terminal) { t.Click(col, row) }
}

func resized(cols, rows int) func(*tuitest.Terminal) {
	return func(t *tuitest.Terminal) { t.Resize(cols, rows) }
}

// tape keeps the output of a program and the changes of the size.
type tape struct {
	io.ReadWriter
	mu   sync.Mutex
	out  []byte
	ends []int // of the reads
}

func (p *tape) Read(b []byte) (int, error) {
	n, err := p.ReadWriter.Read(b)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.out = append(p.out, b[:n]...)
	p.ends = append(p.ends, len(p.out))
	return n, err
}

// TestApps uses real programs and compares each step with golden files, and
// all of the output with libghostty-vt.
func TestApps(t *testing.T) {
	o, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { o.Close() })
	data, err := os.ReadFile("../text/testdata/NotoColorEmoji-subset.ttf")
	if err != nil {
		t.Fatal(err)
	}
	emoji, err := text.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	family := fonts.Default()
	family.Fallback = emoji
	// One container for all, as starting one takes long. Removing it ends the
	// programs.
	name := fmt.Sprintf("pinax-apps-%d", os.Getpid())
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--init", "--network=none", "--hostname=sample", "--tmpfs=/home/tester/work:uid=1000,gid=1000,mode=755", "--name="+name, "pinax-apps", "sleep", "900").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", name).CombinedOutput(); err != nil {
			t.Errorf("the container %s is left: %v: %s", name, err, out)
		}
	})
	if out, err := exec.Command("docker", "exec", name, "cp", "-a", "/home/tester/files/.", "/home/tester/work").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	running := make(chan struct{}, 6)
	for _, a := range apps {
		t.Run(a.name, func(t *testing.T) {
			t.Parallel()
			running <- struct{}{}
			defer func() { <-running }()
			const cols, rows = 80, 24
			cmd := exec.Command("docker", "exec", "-it", name, "sh", "-c", a.command)
			f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				cmd.Process.Kill()
				cmd.Wait()
				f.Close()
			}()
			p := &tape{ReadWriter: f}
			term := tuitest.New(t, p, tuitest.Options{Cols: cols, Rows: rows, Dir: "apps/testdata", Timeout: 20 * time.Second,
				Render: render.Options{Fonts: family},
				Resize: func(cols, rows int) {
					p.mu.Lock()
					p.out = append(p.out, 0, 1, byte(cols), byte(rows))
					p.ends = append(p.ends, len(p.out))
					p.mu.Unlock()
					if err := pty.Setsize(f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
						t.Error(err)
					}
				}})
			if a.ready != "" {
				term.WaitText(a.ready)
			} else {
				term.Wait(shows)
			}
			for _, s := range a.steps {
				if s.do != nil {
					s.do(term)
				}
				term.Golden(a.name + "-" + s.name)
			}
			p.mu.Lock()
			out, ends := bytes.Clone(p.out), slices.Clone(p.ends)
			p.mu.Unlock()
			compared, checks := 0, min(len(ends), 40)
			for i := range checks {
				part := out[:ends[(i+1)*len(ends)/checks-1]]
				// The full comparison knows more of the differences that are
				// meant, but takes long for so much output.
				want, err := o.Dump(cols, rows, part)
				if err != nil {
					t.Fatal(err)
				}
				same := true
				d := appDiff(Dump(cols, rows, part), want)
				if d != "" {
					if d, same, err = against(o, cols, rows, part); err != nil {
						t.Fatal(err)
					}
					if d != "" {
						d = appDiff(Dump(cols, rows, part), want)
					}
				}
				if same {
					compared++
				}
				if d != "" {
					os.WriteFile("out/"+a.name+".vt", part, 0o644)
					t.Fatalf("after %d of %d bytes, differs from Ghostty:\n%.3000s", len(part), len(out), d)
				}
			}
			t.Logf("%d bytes, %d of %d places compared", len(out), compared, checks)
		})
	}
}

func shows(s *screen.Screen) bool { return strings.TrimSpace(s.Text()) != "" }

// mouseModes are those of which only the last one counts. Ghostty still reports
// the others as on; see docs/deviations.md.
var mouseModes = regexp.MustCompile(`(?m)^(modes.*?)(?: \?(?:9|1000|1002|1003))+`)

func appDiff(got, want string) string {
	return diff(withoutReplies(mouseModes.ReplaceAllString(got, "$1 mouse")), withoutReplies(mouseModes.ReplaceAllString(want, "$1 mouse")))
}
