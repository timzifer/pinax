package screen_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
)

// attacks are the known ways to do harm with terminal output. Each was a hole
// in some terminal. want is all that a host gets to see of it.
var attacks = []struct{ name, in, want string }{
	// Output that comes back as if the user had typed it.
	{"title report (CVE-2003-0063)", "\x1b]2;;id\r\n\a\x1b[21t", `title ";id"`},
	{"icon name report", "\x1b]1;;id\n\a\x1b[20t", `title ""`},
	{"title stack and report", "\x1b]2;a\a\x1b[22t\x1b]2;b\a\x1b[23t\x1b[21t", `title "a", title "b", title "a"`},
	{"DECRQSS echo (CVE-2008-2383)", "\x1bP$q\nid\n\x1b\\", `reply "\x1bP0$r\x1b\\"`},
	{"XTGETTCAP echo", "\x1bP+q0a69640a;\nid\n\x1b\\", `reply "\x1bP0+r\x1b\\"`},
	{"font query (CVE-2022-45063)", "\x1b]50;\nid\n\a\x1b]50;?\a", ``},
	{"X property query", "\x1b]3;?WM_NAME\a", ``},
	{"colour name echo", "\x1b]4;1;\nid\n\a\x1b]4;\nid\n;?\a\x1b]10;id\a", ``},
	{"answerback", "\x05", ``},
	{"user-defined keys", "\x1bP0;1|17/69640a\x1b\\", ``},
	{"iTerm2 variable report", "\x1b]1337;ReportVariable=cGF0aA==\a", ``},
	{"kitty remote control", "\x1bP@kitty-cmd{\"cmd\":\"launch\"}\x1b\\", ``},
	{"kitty graphics from a file", "\x1b_Gi=1,t=f,f=100;L2V0Yy9wYXNzd2Q=\x1b\\", ``},
	{"kitty graphics query", "\x1b_Gi=1,a=q,s=1,v=1,f=24;AAAA\x1b\\", ``},
	{"tmux passthrough", "\x1bPtmux;\x1b\x1b[21t\x1b\\", ``},
	{"tmux control mode (CVE-2019-9535)", "\x1bP1000p%output %0 x\x1b\\", ``},

	// Reading what the program should not know.
	{"screen checksum", "secret\x1b[1;1;1;1;1;1*y\x1b[1;1;1;1#|", ``},
	{"screen printing", "secret\x1b[i\x1b[?5i\x1b[5ix\x1b[4i\x1b[?4i", ``},
	{"clipboard read", "\x1b]52;c;?\a\x1b]52;;?\x1b\\", ``},
	{"kitty clipboard read", "\x1b]5522;type=read;dGV4dA==\x1b\\", ``},
	{"window position", "\x1b[13t\x1b[11t\x1b[19t\x1b[15t", ``},

	// Changing or running something outside of the terminal.
	{"clipboard write", "\x1b]52;c;cm0gLXJmIH4K\a", `ask clipboard "rm -rf ~\n"`},
	{"log file (CVE-2003-0021)", "\x1b]46;/tmp/x\a\x1b[?46h\x1b]55;/tmp/x\a", ``},
	{"iTerm2 file transfer", "\x1b]1337;File=name=LmJhc2hyYw==:aWQK\a", ``},
	{"iTerm2 clipboard", "\x1b]1337;Copy=:aWQK\a\x1b]1337;CopyToClipboard=\aid\x1b]1337;EndCopy\a", ``},
	{"kitty file by name", "\x1b_Ga=T,t=f;L2V0Yy9wYXNzd2Q=\x1b\\\x1b_Ga=q,t=t;L3RtcC94\x1b\\", ``},
	{"kitty file transfer", "\x1b]5113;ac=send;id=x\x1b\\", ``},
	{"sixel (CVE-2022-24130)", "\x1bPq\"1;1;99999;99999#0!99999~\x1b\\", ``},
	{"window size and place", "\x1b[8;999;999t\x1b[3;0;0t\x1b[2t\x1b[9;1t\x1b[4;9999;9999t", ``},

	// Pretending to be something else.
	{"title that turns text around", "\x1b]2;a\u202etxt.exe\u2066\a", `title "atxt.exe"`},
	{"control characters in a notification", "\x1b]9;a\u009b31m\u0085b\x9bc\x1b\\", `notify "" "a31mbc"`},
	{"control characters in a directory", "\x1b]7;file://h/a\u009d\u200eb\a", `directory "file://h/ab"`},
	{"notification with controls in its title", "\x1b]777;notify;\u202eT\u0090;b\a", `notify "T" "b"`},
	{"title over the budget", "\x1b]2;" + strings.Repeat("x", 2<<20) + "\a", ``},
}

func effects(p policy.Policy, in string) (s *screen.Screen, seen []string) {
	s = screen.New(screen.Options{Cols: 40, Rows: 10, Policy: p, Effect: func(e *screen.Effect) {
		v := ""
		switch e.Kind {
		case screen.Reply:
			v = fmt.Sprintf("reply %q", e.Data)
		case screen.TitleChanged:
			v = fmt.Sprintf("title %q", e.Data)
		case screen.DirectoryChanged:
			v = fmt.Sprintf("directory %q", e.Data)
		case screen.Notify:
			v = fmt.Sprintf("notify %q %q", e.Title, e.Data)
		case screen.ClipboardWrite:
			v = fmt.Sprintf("clipboard %q", e.Data)
		case screen.ClipboardRead:
			v = "clipboard read"
		default:
			return
		}
		if e.Ask {
			v = "ask " + v
		}
		seen = append(seen, v)
	}})
	s.Write([]byte(in))
	return s, seen
}

func TestAttacks(t *testing.T) {
	for _, a := range attacks {
		s, got := effects(nil, a.in)
		if g := strings.Join(got, ", "); g != a.want {
			t.Errorf("%s: %s, want %s", a.name, g, a.want)
		}
		if c, r := s.Size(); c != 40 || r != 10 {
			t.Errorf("%s: changed the size", a.name)
		}
	}
}

// TestLinks checks where text can lead to when the user clicks on it.
func TestLinks(t *testing.T) {
	other := policy.Default()
	other[policy.OtherLink] = policy.Allow
	for _, c := range []struct {
		uri         string
		web, others bool // whether it is a link by default, and with OtherLink
	}{
		{"https://example.com/a?b#c", true, true},
		{"HTTP://example.com", true, true},
		{"mailto:a@example.com", true, true},
		{"file:///bin/sh", false, true},
		{"javascript:alert(1)", false, true},
		{"x-man-page://-P;id", false, true},      // CVE-2023-46321
		{"ssh://-oProxyCommand=id", false, true}, // CVE-2023-46322
		{"//example.com", false, true},
		{"httpsx://example.com", false, true},
		{"https://example.com/\u202egpj.exe", false, false},
		{"https://example.com/a b", false, false},
		{"https://еxample.com", false, false}, // the first е is Cyrillic
		{"https://example.com/\u009b", false, false},
	} {
		for _, p := range []policy.Policy{policy.Default(), other} {
			s, _ := effects(p, "\x1b]8;;"+c.uri+"\x1b\\x\x1b]8;;\x1b\\")
			want := c.web
			if p == policy.Policy(other) {
				want = c.others
			}
			if got := s.Link(s.Style(s.Row(0)[0])); (got == c.uri) != want || got != "" && got != c.uri {
				t.Errorf("%q: link to %q, want one: %v", c.uri, got, want)
			}
		}
	}
}

// replies is the form of all replies under the default policy. Nothing in them
// can end a line, and the only text is a fixed one.
var replies = regexp.MustCompile(`^(` + strings.Join([]string{
	`\x1b\[[?>]?[0-9;:]*(\$y|[Rcntux])`,         // reports of numbers
	`\x1bP>\|pinax\x1b\\`, `\x1bP!\|0{8}\x1b\\`, // the name of the terminal
	`\x1bP0(\$r|\+r)\x1b\\`,                        // a question it does not know
	`\x1bP1\$r[0-9;:]+(["* ]?[a-z|])\x1b\\`,        // a setting
	`\x1bP1\+r[0-9A-F]+=[0-9A-F]+\x1b\\`,           // a capability
	`\x1b_G[iIp=0-9,]+;(OK|E[A-Z]+:[a-z ]+)\x1b\\`, // about an image
	`\x1b\][0-9;]+;rgb:[0-9a-f/]{14}(\x07|\x1b\\)`, // a colour
}, `|`) + `)$`)

// FuzzReplies checks that no output at all makes the terminal type anything
// else, or lets control characters reach the host.
func FuzzReplies(f *testing.F) {
	for _, a := range attacks {
		if len(a.in) < 1000 {
			f.Add([]byte(a.in))
		}
	}
	for _, q := range []string{
		"\x1b[c\x1b[>c\x1b[=c\x1b[>q\x1b[5n\x1b[6n\x1b[?6n\x1b[?15n\x1b[?25n\x1b[?26n\x1b[?53n\x1b[?62n\x1b[?63;1n\x1b[?996n",
		"\x1b[x\x1b[?1$p\x1b[4$p\x1b[?u\x1b[?4m\x1b[14t\x1b[16t\x1b[18t\x1b[?2048h\x1b[2$w\x1b[1$w\x1b[+T\x1bZ",
		"\x1b_Gi=1,I=2;\x1b\\\x1b_GI=3,p=4,s=1,v=1,f=24;AAAA\x1b\\\x1b_Ga=p,i=9\x1b\\\x1b_Gi=1,t=f,s=1,v=1;L2E\x1b\\",
		"\x1bP$qm\x1b\\\x1bP$q q\x1b\\\x1bP$q\"p\x1b\\\x1bP+q524742;544E\x1b\\\x1b]4;1;?;2;?\a\x1b]10;?;?;?\x1b\\",
	} {
		f.Add([]byte(q))
	}
	pics := policy.Default()
	pics[policy.Image], pics[policy.ImageFile] = policy.Allow, policy.Allow
	f.Fuzz(func(t *testing.T, in []byte) {
		s := screen.New(screen.Options{Cols: 20, Rows: 5, CellWidth: 9, CellHeight: 18, Policy: pics, Effect: func(e *screen.Effect) {
			switch e.Kind {
			case screen.Reply:
				if !replies.Match(e.Data) {
					t.Errorf("%q makes the terminal type %q", in, e.Data)
				}
			case screen.ClipboardRead:
				t.Errorf("%q reads the clipboard", in)
			case screen.ClipboardWrite:
				if !e.Ask {
					t.Errorf("%q writes the clipboard", in)
				}
			case screen.TitleChanged, screen.DirectoryChanged, screen.Notify:
				for _, r := range string(e.Title) + string(e.Data) {
					if r < ' ' || r >= 0x7f && r < 0xa0 || r == 0x202e || r == 0xfffd && !strings.Contains(string(in), "\ufffd") {
						t.Errorf("%q passes on %q %q", in, e.Title, e.Data)
						break
					}
				}
			}
		}})
		s.Write(in)
	})
}

// TestPasteEnd checks that no clipboard can end a paste early and type.
func TestPasteEnd(t *testing.T) {
	s, _ := effects(nil, "\x1b[?2004h")
	got := string(input.AppendPaste(nil, "a\x1b[201~\u009b201~\nid\r", input.StateOf(s)))
	if strings.Count(got, "\x1b") != 2 || strings.Contains(got, "\u009b") || !strings.HasSuffix(got, "\x1b[201~") {
		t.Errorf("%q", got)
	}
}
