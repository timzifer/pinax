package conformance

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/timzifer/pinax/screen"
)

const cols, rows = 12, 6

var csi = []string{
	"A", "B", "C", "D", "E", "F", "G", "`", "H", "f", "I", "J", "K", "?J", "?K", "L", "M", "P", "@", "S", "T", "X",
	"Z", "a", "b", "d", "e", "g", "m", "m", "m", "m", "r", "s", "n", "?n", "\"q", "!p", "?W",
}

// handVariant finds the emoji in parts that take a skin tone. Without mode 2027,
// Ghostty drops a variation selector after them, unlike after other emoji.
var handVariant = regexp.MustCompile(`^h?\d+,\d+ (1F44D|1F467|1F469)\b`)

var fixed = []string{
	"\r", "\n", "\r\n", "\b", "\t", "\v", "\x1b7", "\x1b8", "\x1bD", "\x1bE", "\x1bH", "\x1bM", "\x1b(0", "\x1b(B",
	"\x1b)0", "\x0e", "\x0f", "\x1bN", "\x1bO", "\x1bV", "\x1bW", "\x1b#8", "\x1b=", "\x1b>", "\x1bc",
	"\x1b]8;;http://a\x1b\\", "\x1b]8;;http://b\a", "\x1b]8;;\x1b\\", "\x1b[u", "\x1b[s",
}

var modes = []string{"4", "20", "?1", "?5", "?6", "?7", "?45", "?47", "?69", "?1045", "?1047", "?1048", "?1049", "?2004", "?1000", "?1006", "?2027", "?2027"}

// parts are what clusters are made of, one of each kind and a few whole ones.
var parts = []string{
	"世", "界", "é", "e\u0301", "😀", "\u0301", "─", "\u200d", "ａ",
	"\ufe0f", "\ufe0e", "\u2764", "\u2764\ufe0f", "👍", "\U0001F3FB", "👍\U0001F3FD", "👩\u200d👩\u200d👧", "🇩", "🇩🇪",
	"\u0915", "\u094d", "\u0915\u094d\u0937", "\u0903", "\u0600", "\u1100", "\u1161", "\u11a8", "각", "\u200c", "\u20e3",
}

// token returns one random piece of terminal output.
func token(r *rand.Rand, resize bool) string {
	n := r.IntN(20)
	if resize && r.IntN(12) == 0 {
		return string([]byte{0, 1, byte(1 + r.IntN(20)), byte(1 + r.IntN(10))})
	}
	switch {
	case n < 6:
		b := make([]byte, 1+r.IntN(1+r.IntN(20)))
		for i := range b {
			b[i] = byte('a' + r.IntN(26))
		}
		return string(b)
	case n < 8:
		return parts[r.IntN(len(parts))]
	case n < 11:
		f := fixed[r.IntN(len(fixed))]
		if resize && f == "\x1bH" {
			return "" // Ghostty resets the tab stops with the width, xterm does not
		}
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
	case "g", "?W":
		if resize {
			return ""
		}
		arg = "0"
	case "m":
		arg = []string{"0", "1", "2", "3", "4", "7", "9", "21", "22", "24", "27", "31", "42", "39", "49", "53", "4:3", "38;5;9", "48;2;1;2;3", "58:2::1:2:3", "38:5:7"}[r.IntN(21)]
	case "H", "f", "r", "s":
		if r.IntN(4) > 0 {
			arg = num() + ";" + num()
		}
	case "b":
		return "z\x1b[" + num() + "b" // Ghostty also repeats what came long before
	case "J", "K", "\"q":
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

// withoutReplies drops the replies, in which terminals identify themselves.
func withoutReplies(d string) string { return repliesLine.ReplaceAllString(d, "") }

var repliesLine = regexp.MustCompile(`(?m)^ *(pinax|ghostty)? *replies .*\n`)

func diff(a, b string) string {
	a, b = spacers(a, b), spacers(b, a)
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
//
// In the scrollback Ghostty may also change the style of a spacer when the
// character goes, so a cell that is a spacer in either dump is left out.
func spacers(d, other string) string {
	out := map[string]bool{}
	for l := range strings.Lines(d + other) {
		if l[0] == 'h' && strings.Contains(l, "  w3 ") {
			out[strings.Fields(l)[0]] = true
		}
	}
	var b strings.Builder
	for l := range strings.Lines(d) {
		if l[0] == 'h' && strings.Contains(l, "  w") && out[strings.Fields(l)[0]] {
			continue
		}
		if l[0] == 'h' && strings.Contains(l, "  w0 - - - u0  http") {
			continue // a link without text, from a wide character in a single column
		}
		if handVariant.MatchString(l) {
			l = strings.NewReplacer("+FE0E", "", "+FE0F", "").Replace(l)
		}
		l = strings.Replace(l, "  w3 ", "  w0 ", 1)
		if !strings.HasSuffix(l, "  w0 - - - u0  \n") { // an empty default cell is not listed
			b.WriteString(l)
		}
	}
	return b.String()
}

// TestGhostty compares pinax with libghostty-vt on random output.
// PINAX_FUZZTIME sets how long it runs, and PINAX_SEED where it starts.
func TestGhostty(t *testing.T) {
	t.Parallel()
	compare(t, false)
}

// TestGhosttyResize does the same with changes of the size.
func TestGhosttyResize(t *testing.T) {
	t.Parallel()
	compare(t, true)
}

// Without a reflow, Ghostty keeps the wrap marks of rows that get wider only if
// its memory page happens to be wide enough already. pinax drops them always.
var (
	noReflow = regexp.MustCompile(`\x1b\[\?(7l|47h|1047h|1049h)`)
	// With reverse wrapping the cursor depends on the marks too.
	usesWraps = regexp.MustCompile(`\x1b\[\?45h`)
	wraps     = regexp.MustCompile(`(?m)^h?\d+ wraps\n`)
)

// against returns where pinax and Ghostty differ after in, which may hold
// changes of the size. If same is false they cannot be compared.
func against(o *Oracle, cols, rows int, in []byte) (d string, same bool, err error) {
	got, same := dump(cols, rows, in)
	if !same {
		return "", false, nil
	}
	want, err := o.Dump(cols, rows, in)
	if err != nil {
		return "", true, err
	}
	if strings.HasPrefix(want, "unsure\n") { // see driver.c
		return "", false, nil
	}
	if text := sizeMark.ReplaceAll(in, nil); len(text) < len(in) && noReflow.Match(text) {
		if usesWraps.Match(text) {
			return "", false, nil
		}
		got, want = wraps.ReplaceAllString(got, ""), wraps.ReplaceAllString(want, "")
	}
	d = diff(got, want)
	if d != "" && onlyBlank(d) && lostSpacer(cols, rows, in) {
		return "", false, nil
	}
	if d != "" && (staleWrap(cols, rows, in) || unprotected(d) || marginsDEC.Match(in) || variantThenTone.Match(in)) {
		return "", false, nil
	}
	return d, true, nil
}

// variantThenTone finds a skin tone that comes with mode 2027 on, after a
// variation selector that Ghostty dropped with it off (see handVariant). Only
// without the selector do the emoji and the tone belong together.
var variantThenTone = regexp.MustCompile(`(?s)[👍👧👩][\x{FE0E}\x{FE0F}].*\x1b\[\?2027h.*[\x{1F3FB}-\x{1F3FF}]`)

// marginsDEC finds output with margins and the character set for lines. Ghostty
// then wraps wide characters to the right of the margins in another way than
// without the character set, and than xterm.
var marginsDEC = regexp.MustCompile(`(?s)\x1b\[\?69h.*\x1b[()]0|\x1b[()]0.*\x1b\[\?69h`)

// unprotected reports whether d is only about characters that Ghostty does not
// protect. That happens to the first one that is written over a wide one.
func unprotected(d string) bool {
	for l := range strings.Lines(d) {
		if l = strings.TrimRight(l, "\n"); l != "" && !(strings.HasPrefix(l, "  pinax ") && strings.HasSuffix(l, "p ")) {
			return false
		}
	}
	return true
}

// staleWrap reports whether a character before the cursor became wide while a
// wrap was pending although the cursor had left the edge, as after CBT. Ghostty
// then still wraps before the next character, in the middle of the row.
func staleWrap(cols, rows int, in []byte) bool {
	old := screen.Cursor{}
	for n := range in {
		c := play(cols, rows, in[:n+1], nil, nil).Cursor()
		if in[n] >= 0x80 && old.Pending && !c.Pending && c.Y == old.Y && (c.X == old.X+1 || c.X == old.X+2) {
			return true
		}
		old = c
	}
	return false
}

// onlyBlank reports whether d is only about cells without text: about their
// style, and the background of at most one of them.
func onlyBlank(d string) bool {
	places := map[string]bool{}
	for l := range strings.Lines(d) {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		m := blankCell.FindStringSubmatch(l)
		if m == nil {
			return false
		}
		if m[2] != "-" {
			places[m[1]] = true
		}
	}
	return len(places) <= 1
}

var blankCell = regexp.MustCompile(`^(?:pinax|ghostty)\s+(h?\d+,\d+)  w[03] \S+ (\S+) `)

// lostSpacer reports whether there was at some time an empty cell left by a
// wide character that wrapped, without that character, or by one that did not
// fit at all. Ghostty then keeps the style of the empty cell in more cases.
func lostSpacer(cols, rows int, in []byte) bool {
	for n := range in {
		s := play(cols, rows, in[:n+1], nil, nil)
		w, h := s.Size()
		for y := range h {
			// In a single column a wide character leaves only its style.
			if c := s.Row(y)[0]; w == 1 && c.Empty() && s.Style(c) != (screen.Style{}) {
				return true
			}
		}
		for y := range h {
			if s.Row(y)[w-1].Wide() == screen.WideSpacer && (y == h-1 || s.Row(y + 1)[0].Wide() != screen.WideHead) {
				return true
			}
		}
	}
	return false
}

// settings returns the time for a random comparison and where it starts.
func settings(t *testing.T) (time.Duration, uint64) {
	d := 10 * time.Second
	if v := os.Getenv("PINAX_FUZZTIME"); v != "" {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			t.Fatal(err)
		}
	}
	seed, _ := strconv.ParseUint(os.Getenv("PINAX_SEED"), 10, 64)
	return d, seed
}

func compare(t *testing.T, resize bool) {
	d, seed := settings(t)
	var mu sync.Mutex
	found := map[string]string{} // by the last token, to show different causes
	total := 0
	var wg sync.WaitGroup
	var skipped atomic.Int64
	o, err := Start()
	if err == nil {
		_, err = o.Dump(cols, rows, nil)
	}
	if err != nil {
		t.Fatal("build the container with make oracle: ", err)
	}
	defer o.Close()
	end := time.Now().Add(d)
	for w := range runtime.NumCPU() {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(seed, uint64(w)))
			n := 0
			for ; time.Now().Before(end); n++ {
				toks := make([]string, 1+r.IntN(30))
				for i := range toks {
					toks[i] = token(r, resize)
				}
				check := func(toks []string) string {
					in := []byte(strings.Join(toks, ""))
					d, same, err := against(o, cols, rows, in)
					if err != nil {
						t.Error("oracle died on ", strconv.Quote(string(in)), err)
					}
					if !same {
						skipped.Add(1)
					}
					return d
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
	t.Logf("%d inputs, %d skipped", total, skipped.Load())
	for _, m := range found {
		t.Error(m)
	}
}
