package conformance

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/timzifer/pinax/screen"
)

var update = flag.Bool("update", false, "write the golden screens")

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

// TestCorpusResize changes the size at random points of the recordings.
func TestCorpusResize(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("corpus/testdata/*.vt")
	o, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	seed := uint64(1)
	if n, err := strconv.ParseUint(os.Getenv("PINAX_SEED"), 10, 64); err == nil {
		seed = n
	}
	for i, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			rec, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(rec, []byte{0, 1}) {
				t.Skip("holds the mark for a change of the size")
			}
			r := rand.New(rand.NewPCG(seed, uint64(i)))
			compared := 0
			const tries = 60
			for range tries {
				var in []byte
				rest := rec[:1+r.IntN(len(rec))]
				desc := ""
				for range 1 + r.IntN(3) {
					n := r.IntN(len(rest) + 1)
					w, h := 10+r.IntN(140), 3+r.IntN(50)
					in = append(append(in, rest[:n]...), 0, 1, byte(w), byte(h))
					rest = rest[n:]
					desc += fmt.Sprintf(" %dx%d at %d", w, h, len(in)-4)
				}
				in = append(in, rest...)
				d, same, err := against(o, 80, 24, in)
				if err != nil {
					t.Fatal(err)
				}
				if same {
					compared++
				}
				if d = withoutReplies(d); d != "" {
					t.Fatalf("%d bytes,%s:\n%.3000s", len(in), desc, d)
				}
			}
			t.Logf("%d of %d compared", compared, tries)
		})
	}
}

// TestWidths compares the width of every character on its own, and in clusters
// that tell its properties.
func TestWidths(t *testing.T) {
	t.Parallel()
	o, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	const on = "\x1b[?2027h"
	var wg sync.WaitGroup
	for _, c := range []struct {
		mode, format string
		last         rune
	}{
		{"", "%c", 0x110000},
		{"", "%c\ufe0f", 0x20000},
		{on, "a%c", 0x110000},
		{on, "%c\ufe0f", 0x20000},
		{on, "%c\ufe0e", 0x20000},
		{on, "%c\U0001F3FB", 0x20000},
		{on, "%c\u200d😀", 0x20000},
		{on, "😀\u200d%c", 0x20000},
		{on, "\u0915\u094d%c", 0x20000},
		{on, "%c\u0915", 0x20000},
		{on, "\u1100%c", 0x20000},
		{on, "\uac00%c", 0x20000},
		{on, "\uac01%c", 0x20000},
		{on, "%c\u1100", 0x20000},
		{on, "%c\u1161", 0x20000},
		{on, "%c\u11a8", 0x20000},
		{on, "\u0600%c", 0x20000},
		{on, "🇩%c", 0x20000},
	} {
		wg.Go(func() { widths(t, o, c.mode, c.format, c.last) })
	}
	wg.Wait()
}

func widths(t *testing.T, o *Oracle, mode, format string, end rune) {
	column := func(d string) []string {
		_, d, _ = strings.Cut(d, "\nreplies ")
		d, _, _ = strings.Cut(d, "\n")
		b, _ := hex.DecodeString(d)
		return strings.Split(string(b), "R")
	}
	bad, lo, last := 0, rune(-1), ""
	flush := func(hi rune) {
		if lo >= 0 {
			t.Errorf("%s%q: %U to %U: %s", mode[min(1, len(mode)):], format, lo, hi, last)
		}
		lo = -1
	}
	for base := rune(0xA0); base < end; base += 4096 {
		var in strings.Builder
		in.WriteString(mode)
		var rs []rune
		for r := base; r < min(base+4096, end); r++ {
			if r < 0xD800 || r > 0xDFFF {
				rs = append(rs, r)
				fmt.Fprintf(&in, "\r"+format+"\x1b[6n", r)
			}
		}
		if len(rs) == 0 {
			continue
		}
		want, err := o.Dump(cols, rows, []byte(in.String()))
		if err != nil {
			t.Error(err)
			return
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
	flush(end - 1)
	if bad > 0 {
		t.Errorf("%s%q: %d characters differ", mode[min(1, len(mode)):], format, bad)
	}
}
