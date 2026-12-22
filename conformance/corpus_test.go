package conformance

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timzifer/pinax/screen"
)

var update = flag.Bool("update", false, "write the golden screens")

func withoutReplies(d string) string {
	a, b, _ := strings.Cut(d, "\nreplies ")
	_, b, _ = strings.Cut(b, "\n")
	return a + "\n" + b
}

// TestCorpus replays recorded programs and compares the screen with
// libghostty-vt at several points, and at the end with a golden text.
func TestCorpus(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("corpus/testdata/*.vt")
	if len(files) == 0 {
		t.Fatal("no recordings")
	}
	o, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			in, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for i := 1; i <= 20; i++ {
				part := in[:len(in)*i/20]
				want, err := o.Dump(80, 24, part)
				if err != nil {
					t.Fatal(err)
				}
				if d := diff(withoutReplies(Dump(80, 24, part)), withoutReplies(want)); d != "" {
					t.Fatalf("after %d bytes:\n%.3000s", len(part), d)
				}
			}
			s := screen.New(screen.Options{Cols: 80, Rows: 24})
			s.Write(in)
			golden := strings.TrimSuffix(f, ".vt") + ".txt"
			if *update {
				if err := os.WriteFile(golden, []byte(s.Text()), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if want, _ := os.ReadFile(golden); string(want) != s.Text() {
				t.Errorf("the screen differs from %s:\n%s", golden, s.Text())
			}
		})
	}
}

// TestWidths compares the width of every character on its own.
func TestWidths(t *testing.T) {
	t.Parallel()
	o, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	column := func(d string) []string {
		_, d, _ = strings.Cut(d, "\nreplies ")
		d, _, _ = strings.Cut(d, "\n")
		b, _ := hex.DecodeString(d)
		return strings.Split(string(b), "R")
	}
	bad, lo, last := 0, rune(-1), ""
	flush := func(hi rune) {
		if lo >= 0 {
			t.Errorf("%U to %U: %s", lo, hi, last)
		}
		lo = -1
	}
	for base := rune(0xA0); base < 0x110000; base += 4096 {
		var in strings.Builder
		var rs []rune
		for r := base; r < min(base+4096, 0x110000); r++ {
			if r < 0xD800 || r > 0xDFFF {
				rs = append(rs, r)
				in.WriteString("\r" + string(r) + "\x1b[6n")
			}
		}
		if len(rs) == 0 {
			continue
		}
		want, err := o.Dump(cols, rows, []byte(in.String()))
		if err != nil {
			t.Fatal(err)
		}
		a, b := column(Dump(cols, rows, []byte(in.String()))), column(want)
		for i, r := range rs {
			msg := ""
			if a[i] != b[i] {
				msg = fmt.Sprintf("column %q, Ghostty %q", a[i][len(a[i])-1:], b[i][len(b[i])-1:])
				bad++
			}
			if msg != last || msg == "" {
				flush(r - 1)
				last = msg
				if msg != "" {
					lo = r
				}
			}
		}
	}
	flush(0x10FFFF)
	t.Logf("%d characters differ", bad)
}
