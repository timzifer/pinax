package record

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"time"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/uni"
)

// Errors of a Player.
var (
	ErrFormat = errors.New("record: damaged recording")
	// ErrVersion says that another version of pinax made the recording, with
	// another format or version of Unicode.
	ErrVersion = errors.New("record: recording of another version")
	// ErrLimit says that the recording asks for more than PlayOptions allow.
	ErrLimit = errors.New("record: recording is over the limit")
	// ErrDigest says that the screen is not what it was when it was recorded:
	// the recording was changed, or this version draws something differently.
	ErrDigest = errors.New("record: the screen differs from the recorded one")
)

// An Event is something that happened in the terminal.
type Event struct {
	Kind Kind
	Time time.Duration
	// Data is the content. It is valid until the next call of the Player.
	Data []byte
	// Cols and Rows are the new size, for Resize.
	Cols, Rows int
}

// PlayOptions configure a Player. Recordings may come from anywhere, so their
// demands are limited. A zero limit means its default.
type PlayOptions struct {
	// MaxCells is the largest screen in cells. The default is 1 << 20.
	MaxCells int
	// MaxScrollback is the largest scrollback budget in bytes. The default is
	// 256 MiB.
	MaxScrollback int
	// MaxImages is the largest budget for images in bytes. The default is 256 MiB.
	MaxImages int
	// MaxEvent is the size of the largest event in bytes, which is a snapshot.
	// The default is 256 MiB.
	MaxEvent int
	// Effect receives the effects of what is played. Nothing should be done
	// about most of them: a reply was given long ago.
	Effect func(*screen.Effect)
}

// A Player plays a recording. It must not be used by several goroutines at
// once.
type Player struct {
	r     io.ReaderAt
	size  int64 // up to the end of the last whole event
	opt   PlayOptions
	so    screen.Options
	s     *screen.Screen
	told  *teller  // nil if the policy is in the header
	files [][]byte // for the next event

	start     int64 // of the first event
	at        int64 // of the next event
	now       time.Duration
	end       time.Duration
	keys      []key
	in        *bufio.Reader
	buf       []byte
	truncated bool
	mute      bool

	// The start of the next event, if Seek has looked at it.
	ahead  bool
	kind   Kind
	delta  time.Duration
	length int
	err    error // of NextTime, for the next call
}

// key is the place of a snapshot.
type key struct {
	at     int64
	before time.Duration // time of the event before it
	time   time.Duration
}

// teller repeats what a policy has decided.
type teller struct{ made []byte }

func (t *teller) Decide(policy.Request) policy.Decision {
	if len(t.made) == 0 {
		return policy.Drop
	}
	d := t.made[0]
	t.made = t.made[1:]
	return policy.Decision(d)
}

// Open reads the first part of a recording of size bytes and finds its
// snapshots. If the end is missing, because the recording was cut off or still
// goes on, what is there can be played.
func Open(r io.ReaderAt, size int64, o PlayOptions) (*Player, error) {
	def := func(p *int, v int) {
		if *p <= 0 {
			*p = v
		}
	}
	def(&o.MaxCells, 1<<20)
	def(&o.MaxScrollback, 256<<20)
	def(&o.MaxImages, 256<<20)
	def(&o.MaxEvent, 256<<20)
	p := &Player{r: r, size: size, opt: o}
	p.jump(0)
	magic := make([]byte, len(Magic))
	if _, err := io.ReadFull(p.in, magic); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrFormat
		}
		return nil, err
	}
	if string(magic) != Magic {
		return nil, ErrVersion
	}
	p.at = int64(len(Magic))
	k, _, n, err := p.head()
	if err != nil {
		return nil, noEOF(err)
	}
	if k != header {
		return nil, ErrFormat
	}
	data, err := p.body(n)
	if err != nil {
		return nil, noEOF(err)
	}
	if err := p.header(data); err != nil {
		return nil, err
	}
	p.start = p.at
	if err := p.scan(); err != nil {
		return nil, err
	}
	return p, p.rewind()
}

func noEOF(err error) error {
	if err == io.EOF {
		return ErrFormat
	}
	return err
}

func (p *Player) jump(at int64) {
	p.at, p.ahead, p.err = at, false, nil
	sec := io.NewSectionReader(p.r, at, max(p.size-at, 0))
	if p.in == nil {
		p.in = bufio.NewReaderSize(sec, 64<<10)
	} else {
		p.in.Reset(sec)
	}
}

// head reads the start of an event. It returns io.EOF at the end of what there
// is, even if that is in the middle of an event.
func (p *Player) head() (k Kind, dt time.Duration, n int, err error) {
	eof := func(err error) error {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return io.EOF
		}
		return err
	}
	c, err := p.in.ReadByte()
	if err != nil {
		return 0, 0, 0, eof(err)
	}
	p.at++
	var v [2]uint64
	for i := range v {
		for shift := 0; ; shift += 7 {
			b, err := p.in.ReadByte()
			if err != nil {
				return 0, 0, 0, eof(err)
			}
			p.at++
			if shift > 56 {
				return 0, 0, 0, ErrFormat
			}
			v[i] |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
	}
	const most = uint64(math.MaxInt64/2) / uint64(time.Microsecond)
	if v[0] > most || p.now+time.Duration(v[0])*time.Microsecond > math.MaxInt64/2 {
		return 0, 0, 0, ErrFormat
	}
	if v[1] > uint64(p.opt.MaxEvent) {
		return 0, 0, 0, ErrLimit
	}
	return Kind(c), time.Duration(v[0]) * time.Microsecond, int(v[1]), nil
}

// peek reads the start of the next event and keeps it for Next.
func (p *Player) peek() (err error) {
	if p.err != nil {
		return p.err
	}
	if !p.ahead {
		p.kind, p.delta, p.length, err = p.head()
		p.ahead = err == nil
	}
	return err
}

func (p *Player) body(n int) ([]byte, error) {
	if int64(n) > p.size-p.at {
		return nil, io.EOF
	}
	if cap(p.buf) < n {
		p.buf = make([]byte, n)
	}
	b := p.buf[:n]
	if _, err := io.ReadFull(p.in, b); err != nil {
		return nil, err
	}
	p.at += int64(n)
	return b, nil
}

func (p *Player) header(b []byte) error {
	bad := false
	take := func(n uint64) []byte {
		if n > uint64(len(b)) {
			bad = true
			return nil
		}
		v := b[:n]
		b = b[n:]
		return v
	}
	count := func() uint64 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			bad = true
			return 0
		}
		b = b[n:]
		return v
	}
	version := string(take(count()))
	if !bad && version != uni.Version {
		return ErrVersion
	}
	o, u := &p.so, &p.so.Budgets
	for _, f := range []*int{&o.Cols, &o.Rows, &u.String, &u.Styles, &u.Clusters, &u.ClusterBytes, &u.Links, &u.LinkBytes, &u.Scrollback, &u.ImageBytes, &u.Images, &u.Placements, &o.CellWidth, &o.CellHeight} {
		v, n := binary.Varint(b)
		if n <= 0 || v < math.MinInt32 || v > math.MaxInt32 {
			return ErrFormat
		}
		b = b[n:]
		*f = int(v)
	}
	o.Colors = new(screen.Colors)
	if c := take(3 * uint64(len(o.Colors))); !bad {
		for i := range o.Colors {
			o.Colors[i] = screen.RGB(c[3*i], c[3*i+1], c[3*i+2])
		}
	}
	if n := count(); n > 0 {
		table := new(policy.Table)
		made := take(n)
		if bad || len(made) > len(table) {
			return ErrFormat
		}
		for i, d := range made {
			table[i] = policy.Decision(d)
		}
		o.Policy = table
	} else {
		p.told = &teller{}
		o.Policy = p.told
	}
	if bad || len(b) > 0 || o.Cols < 1 || o.Rows < 1 || o.CellWidth < 0 || o.CellHeight < 0 || o.CellWidth > 1<<16 || o.CellHeight > 1<<16 {
		return ErrFormat
	}
	images := u.ImageBytes
	if images <= 0 {
		images = screen.DefaultImageBytes
	}
	const most = 16 << 20
	if !p.fits(o.Cols, o.Rows) || u.Scrollback > p.opt.MaxScrollback || max(u.String, u.ClusterBytes, u.LinkBytes) > most || max(u.Styles, u.Clusters, u.Links, u.Images, u.Placements) > most || images > p.opt.MaxImages {
		return ErrLimit
	}
	o.ImageFile = func(screen.ImageFile) ([]byte, error) {
		if len(p.files) == 0 {
			return nil, errFile
		}
		b := p.files[0]
		p.files = p.files[1:]
		if b[0] == 0 {
			return nil, errFile
		}
		return b[1:], nil
	}
	o.Effect = func(e *screen.Effect) {
		if p.opt.Effect != nil && !p.mute {
			p.opt.Effect(e)
		}
	}
	return nil
}

func (p *Player) fits(cols, rows int) bool {
	return cols <= screen.MaxSize && rows <= screen.MaxSize && cols*rows <= p.opt.MaxCells
}

// scan finds the snapshots, the time of the last event and its end.
func (p *Player) scan() error {
	for {
		at, before := p.at, p.now
		k, dt, n, err := p.head()
		if err == nil && int64(n) > p.size-p.at {
			err = io.EOF
		}
		if err == io.EOF {
			p.truncated = at != p.size
			p.size, p.end = at, before
			return nil
		}
		if err != nil {
			return err
		}
		p.now += dt
		if k == keyframe {
			p.keys = append(p.keys, key{at, before, p.now})
		}
		// Far enough ahead, a jump is cheaper than reading.
		if n > 1<<20 {
			p.jump(p.at + int64(n))
			continue
		}
		if _, err := p.in.Discard(n); err != nil {
			return err
		}
		p.at += int64(n)
	}
}

func (p *Player) rewind() error {
	p.s = screen.New(p.so)
	p.now = 0
	p.jump(p.start)
	if p.told != nil {
		p.told.made = nil
	}
	p.files = nil
	if len(p.keys) > 0 && p.keys[0].at == p.start {
		return p.load(p.keys[0]) // it did not begin with an empty screen
	}
	return nil
}

// load goes to a snapshot.
func (p *Player) load(k key) error {
	p.jump(k.at)
	p.now, p.files = k.before, nil
	_, dt, n, err := p.head()
	if err != nil {
		return noEOF(err)
	}
	b, err := p.body(n)
	if err != nil {
		return noEOF(err)
	}
	cols, rows, err := screen.SnapshotSize(b)
	if err != nil {
		return fmt.Errorf("record: %w", err)
	}
	if !p.fits(cols, rows) {
		return ErrLimit
	}
	s, err := screen.Restore(b, p.so)
	if err != nil {
		return fmt.Errorf("record: %w", err)
	}
	p.s, p.now = s, p.now+dt
	return nil
}

// Screen returns the terminal as it is after the last event. It is another one
// after Seek.
func (p *Player) Screen() *screen.Screen { return p.s }

// Time returns the time of the last event played.
func (p *Player) Time() time.Duration { return p.now }

// Duration returns the time of the last event.
func (p *Player) Duration() time.Duration { return p.end }

// NextTime returns the time of the next event, and false at the end.
func (p *Player) NextTime() (time.Duration, bool) {
	for p.ahead || p.at < p.size {
		if p.peek() != nil {
			return 0, false
		}
		if p.kind.public() {
			return p.now + p.delta, true
		}
		// It is not what Next returns, and what that returns may be later.
		if _, _, err := p.step(); err != nil {
			p.err = err
			return 0, false
		}
	}
	return 0, false
}

// public reports whether Next returns events of this kind. Others are for the
// Player only, or of a later version.
func (k Kind) public() bool {
	switch k {
	case Output, Resize, Digest, Input, Mark:
		return true
	}
	return false
}

// Truncated reports whether the recording ends in the middle of an event.
func (p *Player) Truncated() bool { return p.truncated }

// Next plays the next event and returns it. At the end it returns io.EOF. After
// ErrDigest, playing can go on.
func (p *Player) Next() (Event, error) {
	for {
		if e, ok, err := p.step(); ok || err != nil {
			return e, err
		}
	}
}

// step plays the next event of any kind, and reports whether Next returns it.
func (p *Player) step() (e Event, ok bool, err error) {
	if !p.ahead && p.at >= p.size {
		return Event{}, false, io.EOF
	}
	if err := p.peek(); err != nil {
		return Event{}, false, noEOF(err)
	}
	k, dt, n := p.kind, p.delta, p.length
	p.ahead = false
	b, err := p.body(n)
	if err != nil {
		return Event{}, false, noEOF(err)
	}
	p.now += dt
	e = Event{Kind: k, Time: p.now, Data: b}
	switch k {
	case Output:
		p.s.Write(b)
		p.files = nil
	case Resize:
		cols, i := binary.Uvarint(b)
		rows, j := binary.Uvarint(b[max(i, 0):])
		if i <= 0 || j <= 0 || cols < 1 || rows < 1 || cols > screen.MaxSize || rows > screen.MaxSize {
			return Event{}, false, ErrFormat
		}
		e.Cols, e.Rows = int(cols), int(rows)
		if !p.fits(e.Cols, e.Rows) {
			return Event{}, false, ErrLimit
		}
		p.s.Resize(e.Cols, e.Rows)
	case Digest:
		if d := p.s.Digest(); string(d[:]) != string(b) {
			return e, true, ErrDigest
		}
	case file:
		if len(b) == 0 {
			return Event{}, false, ErrFormat
		}
		p.files = append(p.files, append([]byte(nil), b...))
	case decisions:
		if p.told != nil {
			p.told.made = append([]byte(nil), b...)
		}
	}
	return e, k.public(), nil
}

// Seek goes to the state after all events up to time t. Effects on the way are
// not reported, and digests not checked.
func (p *Player) Seek(t time.Duration) error {
	i := sort.Search(len(p.keys), func(i int) bool { return p.keys[i].time > t }) - 1
	if t < p.now || i >= 0 && p.keys[i].at > p.at {
		var err error
		if i >= 0 {
			err = p.load(p.keys[i])
		} else {
			err = p.rewind()
		}
		if err != nil {
			return err
		}
	}
	p.mute = true
	defer func() { p.mute = false }()
	for p.ahead || p.at < p.size {
		if err := p.peek(); err != nil {
			return noEOF(err)
		}
		if p.now+p.delta > t {
			break
		}
		// Not Next, which goes on to an event that may be after t.
		if _, _, err := p.step(); err != nil && err != ErrDigest {
			return err
		}
	}
	return nil
}
