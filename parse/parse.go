// Package parse splits a terminal byte stream into text, control characters
// and escape sequences.
//
// The state machine follows Paul Williams' DEC-compatible parser
// (https://vt100.net/emu/dec_ansi_parser), with UTF-8 text in the ground
// state. It accepts every input: damaged sequences are dropped, invalid UTF-8
// becomes U+FFFD, and string sequences are collected up to a fixed budget.
//
// How the input is cut into Write calls never changes what is reported, except
// that one run of text may arrive as several Text or Runes calls.
package parse

import (
	"encoding/binary"
	"unicode/utf8"
)

const (
	// MaxParams is the number of CSI and DCS parameters kept; later ones are
	// ignored.
	MaxParams = 32
	// MaxIntermediates is the number of private markers and intermediate bytes
	// kept. A sequence with more is dropped: no known sequence has that many.
	MaxIntermediates = 4
	// DefaultMaxString is the default budget for the content of one OSC, DCS,
	// APC, PM or SOS string.
	DefaultMaxString = 64 << 10
)

// A Handler receives the parsed stream. Slices and pointers passed to it are
// valid only until the call returns.
type Handler interface {
	// Text reports a run of printable ASCII, 0x20 to 0x7E.
	Text(run []byte)
	// Runes reports a run of code points from U+00A0 up.
	Runes(run []rune)
	// Control reports a C0 control character.
	Control(c byte)
	// Esc reports an escape sequence without parameters.
	Esc(inter []byte, final byte)
	// CSI reports a control sequence.
	CSI(seq *Sequence)
	// String reports a complete OSC, DCS, APC, PM or SOS string. Cancelled
	// strings are not reported.
	String(s *String)
}

// A Sequence is a CSI sequence or the header of a DCS string.
type Sequence struct {
	// Inter holds the private marker (one of <=>?), if any, and then the
	// intermediate bytes.
	Inter []byte
	// Params holds the parameters. An omitted parameter is 0, and values
	// saturate at 65535.
	Params []uint16
	// Colons has bit i set if a colon, not a semicolon, follows Params[i].
	Colons uint32
	// Final is the final byte.
	Final byte
}

// Param returns parameter i, or def if it is omitted or zero.
func (s *Sequence) Param(i int, def int) int {
	if i < len(s.Params) && s.Params[i] != 0 {
		return int(s.Params[i])
	}
	return def
}

// Kind is the type of a string sequence.
type Kind uint8

// The string sequences.
const (
	OSC Kind = iota
	DCS
	APC
	PM
	SOS
)

// A String is a complete string sequence.
type String struct {
	Kind Kind
	// Header holds the parameters of a DCS; it is empty for other kinds.
	Header Sequence
	Data   []byte
	// Truncated is set if the content was longer than the budget. Data then
	// holds its beginning.
	Truncated bool
	// Bell is set if an OSC ended with BEL and not ST. A reply should end the
	// same way.
	Bell bool
}

type state uint8

const (
	ground state = iota
	escape
	escapeInter
	csiEntry
	csiParam
	csiInter
	csiIgnore
	dcsEntry
	dcsParam
	dcsInter
	dcsIgnore
	dcsData
	oscData
	stringData // APC, PM, SOS
)

// A Parser holds the state of one stream. Use New to make one.
type Parser struct {
	h         Handler
	state     state
	overInter bool
	digits    bool // the current parameter has digits, or a separator precedes it

	inter  [MaxIntermediates]byte
	ninter int

	params  [MaxParams]uint16
	nparams int // finished parameters; may reach MaxParams
	acc     uint32
	colons  uint32

	utf   [utf8.UTFMax]byte
	nutf  int
	runes [64]rune

	maxString int
	str       String
	buf       []byte
	seq       Sequence
}

// New returns a parser that reports to h. maxString bounds the content of one
// string sequence in bytes; 0 means DefaultMaxString.
func New(h Handler, maxString int) *Parser {
	if maxString <= 0 {
		maxString = DefaultMaxString
	}
	return &Parser{h: h, maxString: maxString}
}

// Ground reports whether the stream is outside of any sequence and of any
// partial UTF-8 character.
func (p *Parser) Ground() bool { return p.state == ground && p.nutf == 0 }

// Reset drops any partial sequence and returns to the ground state.
func (p *Parser) Reset() {
	p.state = ground
	p.nutf = 0
	p.clear()
}

// Write parses b. It never fails.
func (p *Parser) Write(b []byte) {
	for len(b) > 0 {
		switch p.state {
		case ground:
			b = b[p.ground(b):]
		case oscData, dcsData, stringData:
			b = b[p.collect(b):]
		default:
			p.step(b[0])
			b = b[1:]
		}
	}
}

// textRun returns the length of the printable ASCII prefix of b.
func textRun(b []byte) int {
	const (
		ones  = 0x0101010101010101
		highs = 0x8080808080808080
	)
	i := 0
	for ; i+8 <= len(b); i += 8 {
		w := binary.LittleEndian.Uint64(b[i:])
		// Any byte above 0x7E, or below 0x20.
		if (w|(w+ones)|((w-ones*0x20)&^w))&highs != 0 {
			break
		}
	}
	for i < len(b) && b[i]-0x20 < 0x5F {
		i++
	}
	return i
}

// ground consumes text and control characters and returns the bytes used.
func (p *Parser) ground(b []byte) int {
	i := 0
	for i < len(b) {
		if p.nutf > 0 {
			i += p.continueRune(b[i:])
			continue
		}
		c := b[i]
		switch {
		case c-0x20 < 0x5F:
			n := textRun(b[i:])
			p.h.Text(b[i : i+n])
			i += n
		case c == 0x1B:
			if i+1 < len(b) && b[i+1] == '[' {
				if n := p.wholeCSI(b[i+2:]); n > 0 {
					i += 2 + n
					continue
				}
			}
			p.enter(escape)
			return i + 1
		case c < 0x20:
			p.h.Control(c)
			i++
		case c == 0x7F:
			i++ // DEL is ignored, as in xterm
		default:
			i += p.runeRun(b[i:])
		}
	}
	return i
}

// runeRun consumes characters that are not ASCII, of which there is at least
// one, and returns the bytes used.
func (p *Parser) runeRun(b []byte) int {
	i, n := 0, 0
	for i < len(b) && b[i] >= 0x80 && n < len(p.runes) {
		var r rune
		c := b[i]
		if c >= 0xE1 && c != 0xED && c < 0xF0 && i+2 < len(b) && b[i+1]&0xC0 == 0x80 && b[i+2]&0xC0 == 0x80 {
			// Most characters of three bytes, without the lead bytes for which
			// not every second byte is valid.
			r = rune(c&0x0F)<<12 | rune(b[i+1]&0x3F)<<6 | rune(b[i+2]&0x3F)
			i += 3
		} else {
			var size int
			r, size = utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && size == 1 {
				if !utf8.FullRune(b[i:]) {
					// The rest of b is the start of a character.
					p.nutf = copy(p.utf[:], b[i:])
					i = len(b)
					break
				}
				size = badPrefix(b[i:])
			}
			i += size
		}
		if r >= 0xA0 { // C1 controls encoded as UTF-8 are ignored, as in Ghostty
			p.runes[n] = r
			n++
		}
	}
	if n > 0 {
		p.h.Runes(p.runes[:n])
	}
	return i
}

// wholeCSI reports the control sequence whose part after CSI starts b, and
// returns its length. It returns 0 if the sequence is not complete or has
// anything but parameters; it is then left to step, which gives the same result
// for every sequence.
func (p *Parser) wholeCSI(b []byte) int {
	i, inter := 0, 0
	if len(b) > 0 && b[0] >= 0x3C && b[0] < 0x40 {
		p.inter[0] = b[0]
		i, inter = 1, 1
	}
	var acc, colons uint32
	n, digits := 0, false
	for ; i < len(b); i++ {
		c := b[i]
		switch {
		case c-'0' < 10:
			acc = min(acc*10+uint32(c-'0'), 0xFFFF)
			digits = true
		case c == ';' || c == ':' && i > 0:
			if n < MaxParams {
				if c == ':' {
					colons |= 1 << n
				}
				p.params[n] = uint16(acc)
				n++
			}
			acc = 0
			digits = true // an omitted parameter counts
		case c >= 0x40 && c < 0x7F:
			if digits && n < MaxParams {
				p.params[n] = uint16(acc)
				n++
			}
			p.seq = Sequence{Inter: p.inter[:inter], Params: p.params[:n], Colons: colons, Final: c}
			p.h.CSI(&p.seq)
			return i + 1
		default:
			return 0
		}
	}
	return 0
}

// continueRune adds bytes to a character split between two writes.
func (p *Parser) continueRune(b []byte) int {
	used := 0
	for !utf8.FullRune(p.utf[:p.nutf]) {
		if used == len(b) {
			return used
		}
		p.utf[p.nutf] = b[used]
		p.nutf++
		used++
	}
	n := p.nutf
	p.nutf = 0
	r, size := utf8.DecodeRune(p.utf[:n])
	if r == utf8.RuneError && size == 1 {
		// Only the last byte can be the one that does not fit, because
		// everything before it was a valid prefix. It is parsed again.
		p.rune(r)
		return used - 1
	}
	p.rune(r)
	return used
}

// badPrefix returns the length of the invalid sequence at the start of b that
// one U+FFFD replaces: the longest prefix of a valid character, or one byte
// (Unicode, "substitution of maximal subparts").
func badPrefix(b []byte) int {
	n := 1
	for n < len(b) && n < utf8.UTFMax && !utf8.FullRune(b[:n]) {
		n++
	}
	if n > 1 {
		n-- // b[:n] became complete, that is invalid, with its last byte
	}
	return n
}

func (p *Parser) rune(r rune) {
	if r < 0xA0 {
		return // C1 controls encoded as UTF-8 are ignored, as in Ghostty
	}
	p.runes[0] = r
	p.h.Runes(p.runes[:1])
}

func (p *Parser) clear() {
	p.ninter = 0
	p.overInter = false
	p.nparams = 0
	p.acc = 0
	p.digits = false
	p.colons = 0
}

// enter moves to the state that begins a sequence.
func (p *Parser) enter(s state) {
	p.state = s
	switch s {
	case escape, csiEntry, dcsEntry:
		p.clear()
	}
}

func (p *Parser) begin(k Kind) {
	p.buf = p.buf[:0]
	p.str = String{Kind: k}
	switch k {
	case OSC:
		p.state = oscData
	case DCS:
		p.state = dcsData
	default:
		p.state = stringData
	}
}

func (p *Parser) end(bell bool) {
	p.str.Data = p.buf
	p.str.Bell = bell
	if p.str.Kind == DCS {
		p.str.Header = p.sequence(p.str.Header.Final)
	}
	p.h.String(&p.str)
	p.str.Data = nil
}

// collect consumes string content and returns the bytes used.
func (p *Parser) collect(b []byte) int {
	i := 0
	for i < len(b) {
		c := b[i]
		if c < 0x20 || (c >= 0x80 && c < 0xA0 && p.state == stringData) {
			break
		}
		i++
	}
	p.put(b[:i])
	if i == len(b) {
		return i
	}
	c := b[i]
	switch {
	case c == 0x1B:
		p.end(false)
		p.enter(escape)
	case c == 0x18 || c == 0x1A:
		p.state = ground
		p.h.Control(c)
	case c == 0x07 && p.state == oscData:
		p.end(true)
		p.state = ground
	case c == 0x9C:
		p.end(false)
		p.state = ground
	case c >= 0x80:
		p.c1(c)
	case p.state != oscData:
		p.put(b[i : i+1])
	}
	return i + 1
}

func (p *Parser) put(b []byte) {
	if room := p.maxString - len(p.buf); len(b) > room {
		b = b[:room]
		p.str.Truncated = true
	}
	p.buf = append(p.buf, b...)
}

// c1 handles an 8-bit control inside a sequence. In the ground state these
// bytes belong to UTF-8.
func (p *Parser) c1(c byte) {
	switch c {
	case 0x90:
		p.enter(dcsEntry)
	case 0x98:
		p.begin(SOS)
	case 0x9B:
		p.enter(csiEntry)
	case 0x9C:
		p.state = ground
	case 0x9D:
		p.begin(OSC)
	case 0x9E:
		p.begin(PM)
	case 0x9F:
		p.begin(APC)
	default:
		p.state = ground
		p.h.Esc(nil, c-0x40)
	}
}

// step handles one byte inside an escape, CSI or DCS header.
func (p *Parser) step(c byte) {
	switch {
	case c == 0x1B:
		p.enter(escape)
		return
	case c == 0x18 || c == 0x1A:
		p.state = ground
		p.h.Control(c)
		return
	case c < 0x20:
		if p.state < dcsEntry {
			p.h.Control(c)
		}
		return
	case c == 0x7F:
		return
	case c >= 0x80:
		if c < 0xA0 && p.state != dcsIgnore {
			p.c1(c)
		}
		return
	}

	switch p.state {
	case escape:
		switch c {
		case '[':
			p.enter(csiEntry)
		case ']':
			p.begin(OSC)
		case 'P':
			p.enter(dcsEntry)
		case 'X':
			p.begin(SOS)
		case '^':
			p.begin(PM)
		case '_':
			p.begin(APC)
		default:
			p.escByte(c)
		}
	case escapeInter:
		p.escByte(c)

	case csiEntry, csiParam:
		switch {
		case c < 0x30:
			p.intermediate(c)
			p.state = csiInter
		case c <= '9' || c == ';' || (c == ':' && p.state == csiParam):
			p.param(c)
			p.state = csiParam
		case c >= 0x3C && c < 0x40 && p.state == csiEntry:
			p.intermediate(c)
			p.state = csiParam
		case c < 0x40:
			p.state = csiIgnore
		default:
			p.csi(c)
		}
	case csiInter:
		switch {
		case c < 0x30:
			p.intermediate(c)
		case c < 0x40:
			p.state = csiIgnore
		default:
			p.csi(c)
		}
	case csiIgnore:
		if c >= 0x40 {
			p.state = ground
		}

	case dcsEntry, dcsParam:
		switch {
		case c < 0x30:
			p.intermediate(c)
			p.state = dcsInter
		case c <= '9' || c == ';':
			p.param(c)
			p.state = dcsParam
		case c >= 0x3C && c < 0x40 && p.state == dcsEntry:
			p.intermediate(c)
			p.state = dcsParam
		case c < 0x40:
			p.state = dcsIgnore
		default:
			p.dcs(c)
		}
	case dcsInter:
		switch {
		case c < 0x30:
			p.intermediate(c)
		case c < 0x40:
			p.state = dcsIgnore
		default:
			p.dcs(c)
		}
	}
}

func (p *Parser) escByte(c byte) {
	if c < 0x30 {
		p.intermediate(c)
		p.state = escapeInter
		return
	}
	p.state = ground
	if !p.overInter {
		p.h.Esc(p.inter[:p.ninter], c)
	}
}

func (p *Parser) csi(final byte) {
	p.state = ground
	if p.overInter {
		return
	}
	p.seq = p.sequence(final)
	p.h.CSI(&p.seq)
}

func (p *Parser) dcs(final byte) {
	if p.overInter {
		p.state = dcsIgnore
		return
	}
	p.finishParam()
	p.begin(DCS)
	p.str.Header.Final = final
}

func (p *Parser) sequence(final byte) Sequence {
	p.finishParam()
	return Sequence{
		Inter:  p.inter[:p.ninter],
		Params: p.params[:p.nparams],
		Colons: p.colons,
		Final:  final,
	}
}

func (p *Parser) intermediate(c byte) {
	if p.ninter == len(p.inter) {
		p.overInter = true
		return
	}
	p.inter[p.ninter] = c
	p.ninter++
}

func (p *Parser) param(c byte) {
	if c >= '0' && c <= '9' {
		p.acc = min(p.acc*10+uint32(c-'0'), 0xFFFF)
		p.digits = true
		return
	}
	p.digits = true // an omitted parameter counts
	if c == ':' && p.nparams < MaxParams {
		p.colons |= 1 << p.nparams
	}
	p.finishParam()
	p.digits = true // and so does the one after the separator
}

func (p *Parser) finishParam() {
	if p.digits && p.nparams < MaxParams {
		p.params[p.nparams] = uint16(p.acc)
		p.nparams++
	}
	p.acc = 0
	p.digits = false
}
