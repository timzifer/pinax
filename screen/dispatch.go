package screen

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/timzifer/pinax/parse"
	"github.com/timzifer/pinax/policy"
)

const version = "pinax"

// vt receives the parsed stream. It is a type of its own to keep the methods
// of parse.Handler out of the API of Screen.
type vt Screen

func (v *vt) Text(run []byte)  { (*Screen)(v).text(run) }
func (v *vt) Runes(run []rune) { (*Screen)(v).runes(run) }

func (v *vt) Control(c byte) {
	s := (*Screen)(v)
	s.last = 0
	switch c {
	case '\a':
		s.effect(Effect{Kind: Bell})
	case '\b':
		s.backward(1)
	case '\t':
		s.tab(1)
	case '\n', '\v', '\f':
		s.lineFeed()
	case '\r':
		s.carriageReturn()
	case 0x0E:
		s.g.sets.gl = 1
	case 0x0F:
		s.g.sets.gl = 0
	}
}

func (v *vt) Esc(inter []byte, final byte) {
	s := (*Screen)(v)
	s.last = 0
	if len(inter) == 1 {
		switch inter[0] {
		case '#':
			if final == '8' {
				s.align()
			}
		case '(', ')', '*', '+':
			set := ascii
			switch final {
			case '0':
				set = drawing
			case 'A':
				set = british
			}
			s.g.sets.g[inter[0]-'('] = set
		}
		return
	}
	if len(inter) != 0 {
		return
	}
	switch final {
	case '6':
		s.backIndex()
	case '9':
		s.forwardIndex()
	case '7':
		s.saveCursor()
	case '8':
		s.restoreCursor()
	case 'D':
		s.index()
	case 'E':
		s.index()
		s.carriageReturn()
	case 'H':
		s.tabs[s.g.x] = true
	case 'M':
		s.reverseIndex()
	case 'N':
		s.g.sets.single = 2
	case 'O':
		s.g.sets.single = 3
	case 'V':
		s.protect(true, true)
	case 'W':
		s.protect(false, true)
	case 'Z':
		s.query("\x1b[?64;6;21;22;28c")
	case 'c':
		s.reset()
	case 'n':
		s.g.sets.gl = 2
	case 'o':
		s.g.sets.gl = 3
	case '=':
		s.modes.set(modeKeypad, true)
	case '>':
		s.modes.set(modeKeypad, false)
	}
}

// protect turns protection of new cells on or off. iso tells SPA from DECSCA.
func (s *Screen) protect(on, iso bool) {
	s.g.pen.Attr &^= Protected
	if on {
		s.g.pen.Attr |= Protected
		s.g.iso = iso
	}
	s.penOK = false
}

func (v *vt) CSI(q *parse.Sequence) {
	s := (*Screen)(v)
	last := s.last // REP repeats only what comes directly before it
	s.last = 0
	if q.Colons != 0 && q.Final != 'm' {
		return
	}
	// The marker and intermediates, packed; a control sequence is then one
	// number.
	key := uint32(q.Final)
	for i, c := range q.Inter {
		if i == 2 {
			return
		}
		key |= uint32(c) << (8 * (i + 1))
	}
	n := q.Param(0, 1)
	first := q.Param(0, 0)
	switch key {
	case 'A', 'k':
		s.up(n)
	case 'B':
		s.down(n)
	case 'C':
		s.forward(n)
	case 'D', 'j':
		s.backward(n)
	case 'E':
		s.down(n)
		s.carriageReturn()
	case 'F':
		s.up(n)
		s.carriageReturn()
	case 'G', '`':
		y, _ := s.position()
		s.moveTo(y, n)
	case 'H', 'f':
		s.moveTo(n, q.Param(1, 1))
	case 'I':
		s.tab(n)
	case 'J':
		s.eraseDisplay(first, false)
	case 'J' | '?'<<8:
		s.eraseDisplay(first, true)
	case 'K':
		s.eraseLine(first, false)
	case 'K' | '?'<<8:
		s.eraseLine(first, true)
	case 'L':
		s.insertLines(n)
	case 'M':
		s.deleteLines(n)
	case 'P':
		s.deleteChars(n)
	case '@':
		s.insertBlanks(n)
	case 'S':
		s.scroll(s.top, s.bottom, n, s.top == 0 && s.left == 0 && s.right == s.cols-1 &&
			(!s.Alternate() || s.bottom == s.rows-1))
	case 'T':
		// Five parameters are highlight tracking. An explicit 0 does nothing.
		if len(q.Params) == 0 || len(q.Params) == 1 && first != 0 {
			s.scroll(s.top, s.bottom, -n, false)
		}
	case 'W' | '?'<<8:
		if first == 5 {
			for i := range s.tabs {
				s.tabs[i] = i%8 == 0
			}
		}
	case 'X':
		s.eraseChars(n)
	case 'Z':
		s.backTab(n)
	case 'a':
		y, x := s.position()
		s.moveTo(y, x+n)
	case 'b':
		if last != 0 {
			// The bound keeps a few bytes from causing much work.
			for range min(n, max(s.cols*s.rows*2, 4096)) {
				s.print(last)
			}
			s.last = 0
		}
	case 'c':
		if first == 0 {
			s.query("\x1b[?64;6;21;22;28c")
		}
	case 'c' | '>'<<8:
		if first == 0 {
			s.query("\x1b[>41;10;0c")
		}
	case 'c' | '='<<8:
		if first == 0 {
			s.query("\x1bP!|00000000\x1b\\")
		}
	case 'd':
		_, x := s.position()
		s.moveTo(n, x)
	case 'e':
		y, x := s.position()
		s.moveTo(y+n, x)
	case 'g':
		switch first {
		case 0:
			s.tabs[s.g.x] = false
		case 3:
			clear(s.tabs)
		}
	case 'h', 'l', 'h' | '?'<<8, 'l' | '?'<<8:
		for _, p := range q.Params {
			if m, ok := findMode(int(p), len(q.Inter) == 0); ok {
				s.setMode(m, q.Final == 'h')
			}
		}
	case 's' | '?'<<8, 'r' | '?'<<8:
		for _, p := range q.Params {
			m, ok := findMode(int(p), false)
			switch {
			case !ok:
			case q.Final == 's':
				s.savedModes.set(m, s.modes.has(m))
			default:
				s.setMode(m, s.savedModes.has(m))
			}
		}
	case 'm':
		s.sgr(q)
	case 'm' | '>'<<8:
		if first == 4 {
			s.modifyKeys = uint8(min(q.Param(1, 0), 2))
		} else if len(q.Params) == 0 {
			s.modifyKeys = 0
		}
	case 'n':
		switch first {
		case 5:
			s.query("\x1b[0n")
		case 6:
			y, x := s.position()
			s.query("\x1b[" + strconv.Itoa(y) + ";" + strconv.Itoa(x) + "R")
		}
	case 'n' | '?'<<8:
		switch first {
		case 6:
			y, x := s.position()
			s.query("\x1b[?" + strconv.Itoa(y) + ";" + strconv.Itoa(x) + ";1R")
		case 15:
			s.query("\x1b[?13n") // no printer
		case 25:
			s.query("\x1b[?21n") // user-defined keys are locked
		case 26:
			s.query("\x1b[?27;0;0;0n") // keyboard of unknown language
		case 53, 55:
			s.query("\x1b[?50n") // no locator
		case 56:
			s.query("\x1b[?57;0n")
		case 75:
			s.query("\x1b[?70n") // no malfunction
		case 85:
			s.query("\x1b[?83n") // a single session
		}
	case 'p' | '!'<<8:
		s.softReset()
	case 'p' | '$'<<8, 'p' | '?'<<8 | '$'<<16:
		ansi := q.Inter[0] == '$'
		state := "0"
		if m, ok := findMode(first, ansi); ok {
			state = "2"
			if s.modes.has(m) {
				state = "1"
			}
		} else if ansi && (first == 1 || first == 5 || first == 7 || first >= 10 && first <= 19) {
			state = "4" // of the standard, and always off
		}
		mark := "?"
		if ansi {
			mark = ""
		}
		s.query("\x1b[" + mark + strconv.Itoa(first) + ";" + state + "$y")
	case 'q' | ' '<<8:
		switch {
		case first == 0:
			s.shape, s.blink = CursorDefault, false
		case first <= 6:
			s.shape = CursorShape((first + 1) / 2)
			s.blink = first%2 == 1
		default:
			return
		}
		s.modes.set(modeCursorBlink, s.blink)
	case 'q' | '"'<<8:
		s.protect(first == 1, false)
	case 'q' | '>'<<8:
		if first == 0 {
			s.query("\x1bP>|" + version + "\x1b\\")
		}
	case 'r':
		top, bottom := q.Param(0, 1), min(q.Param(1, s.rows), s.rows)
		if top < bottom {
			s.top, s.bottom = top-1, bottom-1
			s.moveTo(1, 1)
		}
	case 's':
		if !s.modes.has(modeMargins) {
			if len(q.Params) == 0 {
				s.saveCursor()
			}
			return
		}
		left, right := q.Param(0, 1), min(q.Param(1, s.cols), s.cols)
		if left < right {
			s.left, s.right = left-1, right-1
			s.moveTo(1, 1)
		}
	case 'u':
		s.restoreCursor()
	case 't':
		s.window(first, q.Param(1, 0))
	case '}' | '\''<<8:
		s.shiftColumns(s.g.x, n)
	case '~' | '\''<<8:
		s.shiftColumns(s.g.x, -n)
	case '@' | ' '<<8:
		s.shiftColumns(s.left, -n)
	case 'A' | ' '<<8:
		s.shiftColumns(s.left, n)
	case 'v' | '$'<<8:
		s.copyRect(q)
	case 'x' | '$'<<8:
		s.fillRect(q)
	case 'z' | '$'<<8:
		s.eraseRect(q, false)
	case '{' | '$'<<8:
		s.eraseRect(q, true)
	case 'r' | '$'<<8:
		s.attrRect(q, false)
	case 't' | '$'<<8:
		s.attrRect(q, true)
	case 'x' | '*'<<8:
		s.rectExtent = first == 2
	case 'y' | '*'<<8:
		s.checksum(q)
	case '|' | '#'<<8:
		s.reportStyle(q)
	case 'u' | '?'<<8:
		s.query("\x1b[?" + strconv.Itoa(s.KittyFlags()) + "u")
	case 'u' | '>'<<8:
		g := s.g
		if g.nkitty == len(g.kitty)-1 {
			copy(g.kitty[:], g.kitty[1:])
		} else {
			g.nkitty++
		}
		g.kitty[g.nkitty] = uint8(first & 31)
	case 'u' | '<'<<8:
		for range min(n, len(s.g.kitty)) {
			s.g.kitty[s.g.nkitty] = 0
			s.g.nkitty = max(s.g.nkitty-1, 0)
		}
	case 'u' | '='<<8:
		f := &s.g.kitty[s.g.nkitty]
		switch q.Param(1, 1) {
		case 1:
			*f = uint8(first & 31)
		case 2:
			*f |= uint8(first & 31)
		case 3:
			*f &^= uint8(first & 31)
		}
	}
}

// KittyFlags returns the active flags of the kitty keyboard protocol.
func (s *Screen) KittyFlags() int { return int(s.g.kitty[s.g.nkitty]) }

// ModifyOtherKeys returns xterm's modifyOtherKeys level, 0 to 2.
func (s *Screen) ModifyOtherKeys() int { return int(s.modifyKeys) }

func (s *Screen) sgr(q *parse.Sequence) {
	p := &s.g.pen
	s.penOK = false
	if len(q.Params) == 0 {
		p.reset()
		return
	}
	for i := 0; i < len(q.Params); {
		// A group is a parameter with those joined to it by colons.
		end := i + 1
		for end < len(q.Params) && q.Colons>>(end-1)&1 != 0 {
			end++
		}
		group := q.Params[i:end]
		switch n := group[0]; n {
		case 38, 48, 58:
			var c Color
			var ok bool
			if len(group) > 1 {
				c, ok = colonColor(group[1:])
			} else {
				var used int
				c, used, ok = semicolonColor(q.Params[end:])
				end += used
			}
			if ok {
				switch n {
				case 38:
					p.Fg = c
				case 48:
					p.Bg = c
				default:
					p.UnderlineColor = c
				}
			}
		case 4:
			if len(group) == 1 {
				p.Underline = UnderlineSingle
			} else if len(group) == 2 && group[1] <= 5 {
				p.Underline = Underline(group[1])
			}
		default:
			if len(group) == 1 {
				p.apply(n)
			}
		}
		i = end
	}
}

func (p *Style) reset() { *p = Style{Attr: p.Attr & Protected, link: p.link} }

func (p *Style) apply(n uint16) {
	switch {
	case n == 0:
		p.reset()
	case n >= 30 && n <= 37:
		p.Fg = Palette(uint8(n - 30))
	case n >= 40 && n <= 47:
		p.Bg = Palette(uint8(n - 40))
	case n >= 90 && n <= 97:
		p.Fg = Palette(uint8(n - 90 + 8))
	case n >= 100 && n <= 107:
		p.Bg = Palette(uint8(n - 100 + 8))
	}
	switch n {
	case 1:
		p.Attr |= Bold
	case 2:
		p.Attr |= Faint
	case 3:
		p.Attr |= Italic
	case 5, 6:
		p.Attr |= Blink
	case 7:
		p.Attr |= Inverse
	case 8:
		p.Attr |= Invisible
	case 9:
		p.Attr |= Strikethrough
	case 21:
		p.Underline = UnderlineDouble
	case 22:
		p.Attr &^= Bold | Faint
	case 23:
		p.Attr &^= Italic
	case 24:
		p.Underline = UnderlineNone
	case 25:
		p.Attr &^= Blink
	case 27:
		p.Attr &^= Inverse
	case 28:
		p.Attr &^= Invisible
	case 29:
		p.Attr &^= Strikethrough
	case 39:
		p.Fg = 0
	case 49:
		p.Bg = 0
	case 53:
		p.Attr |= Overline
	case 55:
		p.Attr &^= Overline
	case 59:
		p.UnderlineColor = 0
	}
}

// colonColor reads 5:n, 2:r:g:b or 2:space:r:g:b, with optional tolerance
// values after it.
func colonColor(v []uint16) (Color, bool) {
	switch {
	case v[0] == 5 && len(v) >= 2:
		return Palette(uint8(v[1])), true
	case v[0] == 2 && len(v) == 4:
		return RGB(uint8(v[1]), uint8(v[2]), uint8(v[3])), true
	case v[0] == 2 && len(v) >= 5:
		return RGB(uint8(v[2]), uint8(v[3]), uint8(v[4])), true
	}
	return 0, false
}

func semicolonColor(v []uint16) (c Color, used int, ok bool) {
	switch {
	case len(v) >= 2 && v[0] == 5:
		return Palette(uint8(v[1])), 2, true
	case len(v) >= 4 && v[0] == 2:
		return RGB(uint8(v[1]), uint8(v[2]), uint8(v[3])), 4, true
	case len(v) > 0 && (v[0] == 2 || v[0] == 5):
		return 0, len(v), false
	}
	return 0, min(len(v), 1), false
}

func (v *vt) String(q *parse.String) {
	s := (*Screen)(v)
	s.last = 0
	if q.Truncated {
		return // half a title, address or clipboard is worse than none
	}
	switch {
	case q.Kind == parse.OSC:
		s.osc(q)
	case q.Kind == parse.DCS && q.Header.Final == 'q' && string(q.Header.Inter) == "$":
		s.reportSetting(string(q.Data))
	case q.Kind == parse.DCS && q.Header.Final == 'q' && string(q.Header.Inter) == "+":
		s.reportCapability(string(q.Data))
	case q.Kind == parse.APC && len(q.Data) > 0 && q.Data[0] == 'G':
		s.graphics(q.Data[1:])
	}
}

func (s *Screen) osc(q *parse.String) {
	num, arg, _ := bytes.Cut(q.Data, []byte{';'})
	n, err := strconv.ParseUint(string(num), 10, 16)
	if err != nil {
		return
	}
	switch n {
	case 0, 1, 2:
		arg = plain(arg)
		if s.allow(policy.Title, arg) {
			if n != 1 {
				s.title = append(s.title[:0], arg...)
			}
			if n != 2 {
				s.icon = append(s.icon[:0], arg...)
			}
			s.effect(Effect{Kind: TitleChanged, Data: s.title})
		}
	case 7:
		arg = plain(arg)
		if s.allow(policy.Directory, arg) {
			s.dir = append(s.dir[:0], arg...)
			s.effect(Effect{Kind: DirectoryChanged, Data: s.dir})
		}
	case 8:
		params, uri, ok := bytes.Cut(arg, []byte{';'})
		if ok {
			s.hyperlink(params, uri)
		}
	case 9:
		// 9;4 is the progress of a task, as of ConEmu, and no text.
		if string(arg) != "4" && !bytes.HasPrefix(arg, []byte("4;")) {
			s.notify(nil, arg)
		}
	case 777:
		if kind, rest, _ := bytes.Cut(arg, []byte{';'}); string(kind) == "notify" {
			title, body, _ := bytes.Cut(rest, []byte{';'})
			s.notify(title, body)
		}
	case 52:
		s.clipboard(arg)
	case 133, 633:
		s.shellMark(arg, int(n))
	case 4, 10, 11, 12, 104, 110, 111, 112:
		s.colorCommand(int(n), arg, q.Bell)
	}
}

func (s *Screen) hyperlink(params, uri []byte) {
	s.penOK = false
	s.g.pen.link = 0
	if len(uri) == 0 {
		return
	}
	var id []byte
	for p := range bytes.SplitSeq(params, []byte{':'}) {
		if v, ok := bytes.CutPrefix(p, []byte("id=")); ok {
			id = v
		}
	}
	if len(id)+len(uri) > s.opt.Budgets.LinkBytes {
		return
	}
	for _, c := range uri {
		if c <= ' ' || c > '~' {
			return // OSC 8 wants the rest encoded, and it could hide where the link leads
		}
	}
	class := policy.OtherLink
	if scheme, _, ok := bytes.Cut(uri, []byte{':'}); ok {
		for _, web := range []string{"http", "https", "mailto"} {
			if len(scheme) == len(web) && strings.EqualFold(string(scheme), web) {
				class = policy.Link
			}
		}
	}
	if !s.allow(class, uri) {
		return
	}
	if s.links.full(1) {
		s.collect()
	}
	i, ok := s.links.index[link{string(id), string(uri)}] // does not allocate, unlike put
	if !ok {
		i = s.links.put(link{string(id), string(uri)})
	}
	s.g.pen.link = i
}

// plain removes from b, in place, what is not text: control characters, those
// that change the direction of the text around them, and invalid bytes. A host
// shows titles and notifications outside of the terminal, where such characters
// can do harm or pretend to be something else.
func plain(b []byte) []byte {
	out := b[:0]
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		switch {
		case r == utf8.RuneError && n == 1:
		case r < ' ', r >= 0x7f && r < 0xa0:
		case r == 0x061c, r >= 0x200e && r <= 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		default:
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	return out
}

func (s *Screen) notify(title, body []byte) {
	title, body = plain(title), plain(body)
	if d := s.opt.Policy.Decide(policy.Request{Class: policy.Notification, Data: body}); d != policy.Drop {
		s.effect(Effect{Kind: Notify, Ask: d == policy.Ask, Title: title, Data: body})
	}
}

func (s *Screen) clipboard(arg []byte) {
	name, data, ok := bytes.Cut(arg, []byte{';'})
	if !ok {
		return
	}
	class, kind := policy.ClipboardWrite, ClipboardWrite
	if string(data) == "?" {
		class, kind, data = policy.ClipboardRead, ClipboardRead, nil
	} else {
		n, err := base64.StdEncoding.Decode(data, data)
		if err != nil {
			return
		}
		data = data[:n]
	}
	if d := s.opt.Policy.Decide(policy.Request{Class: class, Data: data}); d != policy.Drop {
		s.effect(Effect{Kind: kind, Ask: d == policy.Ask, Title: name, Data: data})
	}
}

// allow asks the policy about something that has no way to ask the host.
func (s *Screen) allow(c policy.Class, data []byte) bool {
	return s.opt.Policy.Decide(policy.Request{Class: c, Data: data}) == policy.Allow
}

// effect hands e to the host in a place that is used again each time, as an
// Effect of its own would be allocated.
func (s *Screen) effect(e Effect) {
	if s.opt.Effect != nil {
		s.event = e
		s.opt.Effect(&s.event)
		s.event = Effect{}
	}
}

// query answers a query if the policy lets it.
func (s *Screen) query(reply string) {
	if s.allow(policy.Query, nil) {
		s.effect(Effect{Kind: Reply, Data: []byte(reply)})
	}
}

// maxTitles is the number of titles that CSI 22 t can save, as in xterm.
const maxTitles = 10

// window is CSI n t. Only reports and the title stack are carried out: the
// host owns the window.
func (s *Screen) window(n, arg int) {
	switch n {
	case 22:
		n := len(s.titles)
		if n == maxTitles {
			oldest := s.titles[0]
			copy(s.titles, s.titles[1:])
			n--
			s.titles[n] = oldest // its memory is used again
		} else if n < cap(s.titles) {
			s.titles = s.titles[:n+1] // so is that of a title taken off before
		} else {
			s.titles = append(s.titles, [2][]byte{})
		}
		t := &s.titles[n]
		t[0], t[1] = append(t[0][:0], s.title...), append(t[1][:0], s.icon...)
	case 23:
		last := len(s.titles) - 1
		if last < 0 {
			return
		}
		if arg != 1 {
			s.title = append(s.title[:0], s.titles[last][0]...)
		}
		if arg != 2 {
			s.icon = append(s.icon[:0], s.titles[last][1]...)
		}
		s.titles = s.titles[:last]
		s.effect(Effect{Kind: TitleChanged, Data: s.title})
	default:
		s.reportSize(n)
	}
}

// reportSize answers CSI n t and mode 2048.
func (s *Screen) reportSize(n int) {
	w, h := s.opt.CellWidth, s.opt.CellHeight
	send := func(prefix string, vals ...int) {
		b := []byte("\x1b[" + prefix)
		for _, v := range vals {
			b = strconv.AppendInt(append(b, ';'), int64(v), 10)
		}
		s.query(string(append(b, 't')))
	}
	switch {
	case n == 18:
		send("8", s.rows, s.cols)
	case n == 20 || n == 21:
		kind, v := "L", s.icon
		if n == 21 {
			kind, v = "l", s.title
		}
		if s.allow(policy.TitleReport, v) {
			s.effect(Effect{Kind: Reply, Data: []byte("\x1b]" + kind + string(v) + "\x1b\\")})
		}
	case n == 48:
		send("48", s.rows, s.cols, s.rows*h, s.cols*w)
	case w == 0 || h == 0:
	case n == 14:
		send("4", s.rows*h, s.cols*w)
	case n == 16:
		send("6", h, w)
	}
}

// reportSetting is DECRQSS. Only known names are answered, and never echoed
// from the input.
func (s *Screen) reportSetting(name string) {
	var v string
	switch name {
	case "m":
		v = s.g.pen.sgr() + "m"
	case "r":
		v = strconv.Itoa(s.top+1) + ";" + strconv.Itoa(s.bottom+1) + "r"
	case "s":
		v = strconv.Itoa(s.left+1) + ";" + strconv.Itoa(s.right+1) + "s"
	case " q":
		n := 0
		if s.shape != CursorDefault {
			n = int(s.shape) * 2
			if s.blink {
				n--
			}
		}
		v = strconv.Itoa(n) + " q"
	case "\"p":
		v = "64;1\"p"
	case "*x":
		v = "0*x"
		if s.rectExtent {
			v = "2*x"
		}
	case "t":
		v = strconv.Itoa(s.rows) + "t"
	case "*|":
		v = strconv.Itoa(s.rows) + "*|"
	case "\"q":
		v = "0\"q"
		if s.g.pen.Attr&Protected != 0 {
			v = "1\"q"
		}
	default:
		s.query("\x1bP0$r\x1b\\")
		return
	}
	s.query("\x1bP1$r" + v + "\x1b\\")
}

// reportCapability is XTGETTCAP: names of terminfo capabilities in hexadecimal.
func (s *Screen) reportCapability(names string) {
	for name := range strings.SplitSeq(names, ";") {
		v := ""
		switch strings.ToUpper(name) {
		case "436F", "636F6C6F7273": // Co, colors
			v = "323536" // 256
		case "544E", "6E616D65": // TN, name
			v = "787465726D2D323536636F6C6F72" // xterm-256color
		case "524742": // RGB
			v = "38" // 8
		default:
			s.query("\x1bP0+r\x1b\\")
			return
		}
		s.query("\x1bP1+r" + strings.ToUpper(name) + "=" + v + "\x1b\\")
	}
}

// sgr returns the parameters that set p from the default style.
func (p *Style) sgr() string {
	b := []byte("0")
	for _, a := range []struct {
		on   bool
		code string
	}{
		{p.Attr&Bold != 0, ";1"}, {p.Attr&Faint != 0, ";2"}, {p.Attr&Italic != 0, ";3"},
		{p.Underline == UnderlineSingle, ";4"}, {p.Attr&Blink != 0, ";5"}, {p.Attr&Inverse != 0, ";7"},
		{p.Attr&Invisible != 0, ";8"}, {p.Attr&Strikethrough != 0, ";9"}, {p.Attr&Overline != 0, ";53"},
	} {
		if a.on {
			b = append(b, a.code...)
		}
	}
	if p.Underline == UnderlineDouble {
		b = append(b, ";21"...)
	} else if p.Underline > UnderlineDouble {
		b = append(b, ";4:"...)
		b = strconv.AppendUint(b, uint64(p.Underline), 10)
	}
	color := func(base string, low int, c Color) {
		if i, ok := c.Palette(); ok && i < 16 && low != 0 {
			n := low + int(i)
			if i >= 8 {
				n += 60 - 8
			}
			b = strconv.AppendInt(append(b, ';'), int64(n), 10)
		} else if ok {
			b = append(append(b, base...), ":5:"...)
			b = strconv.AppendUint(b, uint64(i), 10)
		} else if r, g, bl, ok := c.RGB(); ok {
			b = append(append(b, base...), ":2:"...)
			for _, v := range []uint8{r, g, bl} {
				b = strconv.AppendUint(append(b, ':'), uint64(v), 10)
			}
		}
	}
	color(";38", 30, p.Fg)
	color(";48", 40, p.Bg)
	color(";58", 0, p.UnderlineColor)
	return string(b)
}
