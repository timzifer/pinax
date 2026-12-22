package conformance

import (
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const cols, rows = 12, 6

var csi = []string{
	"A", "B", "C", "D", "E", "F", "G", "`", "H", "f", "I", "J", "K", "?J", "?K", "L", "M", "P", "@", "S", "T", "X",
	"Z", "a", "b", "d", "e", "g", "m", "m", "m", "m", "r", "s", "n", "?n", "\"q", "!p", "?W",
}

var fixed = []string{
	"\r", "\n", "\r\n", "\b", "\t", "\v", "\x1b7", "\x1b8", "\x1bD", "\x1bE", "\x1bH", "\x1bM", "\x1b(0", "\x1b(B",
	"\x1b)0", "\x0e", "\x0f", "\x1bN", "\x1bO", "\x1bV", "\x1bW", "\x1b#8", "\x1b=", "\x1b>", "\x1bc",
	"\x1b]8;;http://a\x1b\\", "\x1b]8;;http://b\a", "\x1b]8;;\x1b\\", "\x1b[u", "\x1b[s",
}

var modes = []string{"4", "20", "?1", "?5", "?6", "?7", "?45", "?47", "?69", "?1045", "?1047", "?1048", "?1049", "?2004", "?1000", "?1006"}

// token returns one random piece of terminal output.
func token(r *rand.Rand) string {
	switch n := r.IntN(20); {
	case n < 6:
		b := make([]byte, 1+r.IntN(1+r.IntN(20)))
		for i := range b {
			b[i] = byte('a' + r.IntN(26))
		}
		return string(b)
	case n < 8:
		return []string{"世", "界", "é", "e\u0301", "😀", "\u0301", "─", "\u200d", "ａ"}[r.IntN(9)]
	case n < 11:
		f := fixed[r.IntN(len(fixed))]
		if f == "\x1b#8" {
			return "\x1b[m" + f // Ghostty fills in the colours of the pen
		}
		return f
	case n < 13:
		m := modes[r.IntN(len(modes))]
		if m == "?1049" && r.IntN(2) == 0 {
			// Ghostty clears in the background that the alternate screen had
			// last, pinax and xterm in the current one. ED makes them equal.
			return "\x1b[?1049h\x1b[2J"
		}
		if m == "?1049" {
			return "\x1b[?1049l"
		}
		return "\x1b[" + m + "hl"[r.IntN(2):][:1]
	}
	f := csi[r.IntN(len(csi))]
	mark := ""
	if f[0] == '?' {
		mark, f = "?", f[1:]
	}
	num := func() string { return strconv.Itoa(1 + r.IntN(1+r.IntN(15))) }
	arg := ""
	switch f {
	case "m":
		arg = []string{"0", "1", "2", "3", "4", "7", "9", "21", "22", "24", "27", "31", "42", "39", "49", "53", "4:3", "38;5;9", "48;2;1;2;3", "58:2::1:2:3", "38:5:7"}[r.IntN(21)]
	case "H", "f", "r", "s":
		if r.IntN(4) > 0 {
			arg = num() + ";" + num()
		}
	case "b":
		return "z\x1b[" + num() + "b" // Ghostty also repeats what came long before
	case "J", "K", "g", "\"q":
		arg = strconv.Itoa(r.IntN(3))
	case "!p":
	case "n":
		arg = "6"
	case "W":
		arg = "5"
	default:
		if r.IntN(3) > 0 {
			arg = num()
		}
	}
	return "\x1b[" + mark + arg + f
}

func diff(a, b string) string {
	a, b = spacers(a), spacers(b)
	in := func(s string) map[string]bool {
		m := map[string]bool{}
		for l := range strings.Lines(s) {
			m[l] = true
		}
		return m
	}
	ma, mb := in(a), in(b)
	var out strings.Builder
	for l := range strings.Lines(a) {
		if !mb[l] {
			out.WriteString("  pinax   " + l)
		}
	}
	for l := range strings.Lines(b) {
		if !ma[l] {
			out.WriteString("  ghostty " + l)
		}
	}
	return out.String()
}

// spacers turns the spacers in the last column into plain empty cells. Ghostty
// keeps or drops the mark in some cases where it should not
// (docs/deviations.md), so the marks themselves are not compared.
func spacers(d string) string {
	at := "," + strconv.Itoa(cols-1) + "  w"
	d = strings.ReplaceAll(d, at+"3 ", at+"0 ")
	for y := range rows { // an empty cell in the default style is not listed
		d = strings.ReplaceAll(d, fmt.Sprintf("\n%d%s0 - - - u0  \n", y, at), "\n")
	}
	return d
}

// TestGhostty compares pinax with libghostty-vt on random output.
// PINAX_FUZZTIME sets how long it runs, and PINAX_SEED where it starts.
func TestGhostty(t *testing.T) {
	t.Parallel()
	d := 10 * time.Second
	if v := os.Getenv("PINAX_FUZZTIME"); v != "" {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			t.Fatal(err)
		}
	}
	seed, _ := strconv.ParseUint(os.Getenv("PINAX_SEED"), 10, 64)
	var mu sync.Mutex
	found := map[string]string{} // by the last token, to show different causes
	total := 0
	var wg sync.WaitGroup
	o, err := Start()
	if err == nil {
		_, err = o.Dump(cols, rows, nil)
	}
	if err != nil {
		t.Fatal("build the container with make oracle: ", err)
	}
	defer o.Close()
	end := time.Now().Add(d)
	for w := range runtime.NumCPU() * 2 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(seed, uint64(w)))
			n := 0
			for ; time.Now().Before(end); n++ {
				toks := make([]string, 1+r.IntN(30))
				for i := range toks {
					toks[i] = token(r)
				}
				check := func(toks []string) string {
					in := []byte(strings.Join(toks, ""))
					want, err := o.Dump(cols, rows, in)
					if err != nil {
						t.Error("oracle died on ", strconv.Quote(string(in)), err)
						return ""
					}
					return diff(Dump(cols, rows, in), want)
				}
				if check(toks) == "" {
					if t.Failed() {
						return
					}
					continue
				}
				for i := 0; i < len(toks) && time.Now().Before(end); { // drop what the difference does not need
					less := append(append([]string{}, toks[:i]...), toks[i+1:]...)
					if check(less) != "" {
						toks, i = less, 0
					} else {
						i++
					}
				}
				last := toks[len(toks)-1]
				key := last[max(0, len(last)-1):]
				msg := fmt.Sprintf("%q\n%s", strings.Join(toks, ""), check(toks))
				mu.Lock()
				if old, ok := found[key]; !ok || len(msg) < len(old) {
					found[key] = msg
				}
				mu.Unlock()
			}
			mu.Lock()
			total += n
			mu.Unlock()
		})
	}
	wg.Wait()
	t.Logf("%d inputs", total)
	for _, m := range found {
		t.Error(m)
	}
}
