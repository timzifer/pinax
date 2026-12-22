package blocks_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/screen"
)

func TestBlocks(t *testing.T) {
	const a, b, c = "\x1b]133;A\a", "\x1b]133;B\a", "\x1b]133;C\a"
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{a + "$ ", `0 "$" "" "" -1`},
		{a + "$ " + b + "ls", `1 "$" "ls" "" -1`},
		{a + "$ " + b + "ls\r\n" + c + "a\r\nb", `2 "$" "ls" "a\nb" -1`},
		{a + "$ " + b + "ls\r\n" + c + "a\r\nb\r\n\x1b]133;D;2\ax" + a + "$ " + b, `3 "$" "ls" "a\nb" 2|1 "$" "" "" -1`},
		{a + "$ " + b + "\r\n" + a + "$ " + b, `3 "$" "" "" -1|1 "$" "" "" -1`},
		// fish: no end of the prompt, but the command
		{a + "$ ls\r\n\x1b]133;C;cmdline_url=ls%20%C3%A4%0a\aout\r\n\x1b]133;D;0\a" + a + "$ \x1b[?2004h", `3 "$ ls" "ls ä" "out" 0|1 "$" "" "" -1`},
		// a command whose prompt is long gone
		{a + "$ " + b + "seq\r\n" + c + strings.Repeat("n\r\n", 5) + "\x1b[3J\x1b]133;D;0\a", `3 "" "" "n\nn\nn" 0`},
		{a + "$ " + b + "vi\r\n" + c + "\x1b[?1049h", `2 "" "" "" -1`},
	} {
		s := screen.New(screen.Options{Cols: 20, Rows: 4})
		s.Write([]byte(tc.in))
		var got []string
		all := blocks.All(s)
		for _, b := range all {
			got = append(got, fmt.Sprintf("%d %q %q %q %d", b.State, blocks.Text(s, b.Prompt), b.Line, blocks.Text(s, b.Output), b.Exit))
		}
		if g := strings.Join(got, "|"); g != tc.want {
			t.Errorf("%q:\n%s, want\n%s", tc.in, g, tc.want)
		}
		if last, ok := blocks.Last(s); ok != (len(all) > 0) || ok && last != all[len(all)-1] {
			t.Errorf("%q: last %+v", tc.in, last)
		}
	}
}
