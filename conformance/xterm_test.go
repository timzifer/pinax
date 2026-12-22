package conformance

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
)

// different names the cases where pinax differs from xterm on purpose; see
// docs/deviations.md.
var different = map[string]bool{
	"ICH wide edge": true, "38;5 short": true, "8-bit in utf8": true, "48;2 short": true,
	"DECALN pen after": true, // xterm shows bold as a bright colour
}

// TestXterm compares pinax with what a real xterm did (xterm/xterm.tsv). It
// reads the state back in the same way as xterm/probe.py.
func TestXterm(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("xterm/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]string
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile("xterm/xterm.tsv")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSuffix(line, "\n")
		name, _, _ := strings.Cut(line, "\t")
		in, ok := cases[name]
		if !ok {
			t.Errorf("no case %q", name)
			continue
		}
		seen++
		p := policy.Default()
		p[policy.ScreenReport] = policy.Allow
		reply := ""
		s := screen.New(screen.Options{Cols: 12, Rows: 6, Policy: p, Effect: func(e *screen.Effect) {
			if e.Kind == screen.Reply {
				reply = string(e.Data)
			}
		}})
		ask := func(q string) string {
			reply = ""
			s.Write([]byte(q))
			return reply
		}
		s.Write([]byte(in))
		pos := strings.TrimPrefix(ask("\x1b[6n"), "\x1b")
		s.Write([]byte("\x1b[?6l"))
		var cells []string
		for y := 1; y <= 6; y++ {
			for x := 1; x <= 12; x++ {
				at := fmt.Sprintf("%d;%d;%d;%d", y, x, y, x)
				var sum uint16
				fmt.Sscanf(ask("\x1b[1;1;"+at+"*y"), "\x1bP1!~%X", &sum)
				ch := string(rune(-sum))
				sgr := strings.Trim(ask("\x1b["+at+"#|"), "\x1b[m")
				if ch != " " || sgr != "0" {
					cells = append(cells, fmt.Sprintf("%d,%d:%s[%s]", y, x, ch, sgr))
				}
			}
		}
		got := name + "\t" + pos + "\t" + strings.Join(cells, " ")
		if (got != line) != different[name] {
			t.Errorf("%q\n  pinax %s\n  xterm %s", in, got, line)
		}
	}
	if seen != len(cases) {
		t.Errorf("%d results for %d cases; run make xterm", seen, len(cases))
	}
}
