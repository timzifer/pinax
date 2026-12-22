package parse

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// ErrState is returned for a state that no parser can have.
var ErrState = errors.New("parse: invalid parser state")

// AppendState appends the state of the parser, such as an unfinished sequence,
// to b. SetState brings another parser with the same budget into this state.
func (p *Parser) AppendState(b []byte) []byte {
	b = append(b, byte(p.state))
	switch p.state {
	case ground:
		b = append(b, byte(p.nutf))
		return append(b, p.utf[:p.nutf]...)
	case oscData, stringData, dcsData:
		b = append(b, byte(p.str.Kind), p.str.Header.Final, flag(p.str.Truncated))
		b = binary.AppendUvarint(b, uint64(len(p.buf)))
		b = append(b, p.buf...)
	}
	b = append(b, flag(p.overInter), flag(p.digits), byte(p.ninter))
	b = append(b, p.inter[:p.ninter]...)
	b = append(b, byte(p.nparams))
	for _, v := range p.params[:min(p.nparams, MaxParams)] {
		b = binary.AppendUvarint(b, uint64(v))
	}
	b = binary.AppendUvarint(b, uint64(p.acc))
	return binary.AppendUvarint(b, uint64(p.colons))
}

func flag(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// SetState reads what AppendState has written from the start of b, and returns
// the rest. After an error the parser is in the ground state.
func (p *Parser) SetState(b []byte) (rest []byte, err error) {
	p.Reset()
	bad := false
	next := func() byte {
		if len(b) == 0 {
			bad = true
			return 0
		}
		c := b[0]
		b = b[1:]
		return c
	}
	take := func(n uint64) []byte {
		if n > uint64(len(b)) {
			bad = true
			return nil
		}
		v := b[:n]
		b = b[n:]
		return v
	}
	num := func(limit uint64) uint64 {
		v, n := binary.Uvarint(b)
		if n <= 0 || v > limit {
			bad = true
			return 0
		}
		b = b[n:]
		return v
	}
	defer func() {
		if bad {
			p.Reset()
			rest, err = nil, ErrState
		}
	}()

	s := state(next())
	switch s {
	case ground:
		n := next()
		if int(n) >= len(p.utf) {
			bad = true
			return
		}
		c := take(uint64(n))
		if bad || !partial(c) {
			bad = true
			return
		}
		p.nutf = copy(p.utf[:], c)
		return b, nil
	case oscData, stringData, dcsData:
		kind, final, truncated := Kind(next()), next(), next()
		if kind > SOS || truncated > 1 || (s == oscData) != (kind == OSC) || (s == dcsData) != (kind == DCS) {
			bad = true
			return
		}
		data := take(num(uint64(p.maxString)))
		p.str = String{Kind: kind, Truncated: truncated == 1}
		p.str.Header.Final = final
		p.buf = append(p.buf[:0], data...)
	default:
		if s > stringData {
			bad = true
			return
		}
	}
	over, digits, n := next(), next(), next()
	if over > 1 || digits > 1 || n > MaxIntermediates {
		bad = true
		return
	}
	p.overInter, p.digits = over == 1, digits == 1
	p.ninter = copy(p.inter[:], take(uint64(n)))
	n = next()
	if n > MaxParams {
		bad = true
		return
	}
	for i := range int(n) {
		p.params[i] = uint16(num(0xFFFF))
	}
	p.nparams = int(n)
	p.acc = uint32(num(1<<32 - 1))
	p.colons = uint32(num(1<<32 - 1))
	p.state = s
	return b, nil
}

// partial reports whether b is empty or the start of a character.
func partial(b []byte) bool { return !utf8.FullRune(b) }
