// Package record stores what happened in a terminal and plays it back exactly.
//
// The model of a terminal depends only on its events, so a recording holds the
// events and their times, and now and then a snapshot to start from. It also
// holds digests of the screen, which playing checks.
//
// Nothing is recorded unless a program asks for it. A recording holds all that
// was on the screen, and what was typed if the program records input: treat it
// like the session itself.
package record

import (
	"encoding/binary"
	"errors"
	"io"
	"time"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/uni"
)

// Magic is what a recording starts with. docs/formats.md describes the rest.
const Magic = "pinax recording 2\n"

// Kind is the type of an Event.
type Kind byte

// The kinds of events. The last four are for the player only.
const (
	// Output is output of the program, in Data.
	Output Kind = 'o'
	// Resize is a new size of the terminal.
	Resize Kind = 'r'
	// Input is what was sent to the program, in Data. It does not change the
	// screen.
	Input Kind = 'i'
	// Mark is a place with a name, in Data.
	Mark Kind = 'm'
	// Digest is a digest of the screen at this place, in Data.
	Digest Kind = 'h'

	keyframe  Kind = 'k'
	decisions Kind = 'd'
	file      Kind = 'f'
	header    Kind = 'p'
)

// maxOutput is the most output in one event.
const maxOutput = 1 << 20

// Options configure a Recorder.
type Options struct {
	// Clock returns the time since the start of the session. Without it all
	// events happen at once. Times never go backward.
	Clock func() time.Duration
	// Keyframe is the least output in bytes between two snapshots, which make
	// jumping fast. With a large scrollback they are further apart, so that
	// they stay a small part of the recording. The default is 256 KiB; a
	// negative value turns them off.
	Keyframe int
	// Snapshot, from Screen.AppendSnapshot, is the state to begin with. The
	// size in the options of the screen is then not used.
	Snapshot []byte
}

// A Recorder is a terminal that writes down all that happens to it. It must
// not be used by several goroutines at once.
type Recorder struct {
	w      io.Writer
	opt    Options
	s      *screen.Screen
	asked  *asker   // nil if the policy is in the header
	files  [][]byte // read during the event
	err    error
	last   time.Duration
	since  int // output since the last snapshot
	size   int // of the last snapshot
	buf    []byte
	head   []byte
	closed bool
}

// asker notes what a policy decides, for playing it back without the policy.
type asker struct {
	policy policy.Policy
	made   []byte
}

func (a *asker) Decide(r policy.Request) policy.Decision {
	d := a.policy.Decide(r)
	a.made = append(a.made, byte(d))
	return d
}

// New makes a terminal and records it to w. Many small writes go to w, so it
// should be buffered. An error of w is kept: the terminal goes on, and every
// later call returns the error.
func New(w io.Writer, so screen.Options, o Options) (*Recorder, error) {
	if o.Keyframe == 0 {
		o.Keyframe = 256 << 10
	}
	r := &Recorder{w: w, opt: o}
	if so.Colors == nil {
		so.Colors = screen.DefaultColors()
	}
	if so.Policy == nil {
		so.Policy = policy.Default()
	}
	var table *policy.Table
	if t, ok := so.Policy.(*policy.Table); ok {
		c := *t // later changes would not be recorded
		table = &c
		so.Policy = table
	} else {
		r.asked = &asker{policy: so.Policy}
		so.Policy = r.asked
	}
	if read := so.ImageFile; read != nil {
		// The content is part of the session: the file may be another one later.
		so.ImageFile = func(f screen.ImageFile) ([]byte, error) {
			b, err := read(f)
			if err != nil || len(b) > f.Max {
				r.files = append(r.files, []byte{0})
				return nil, errFile
			}
			r.files = append(r.files, append([]byte{1}, b...))
			return b, nil
		}
	}
	if o.Snapshot != nil {
		s, err := screen.Restore(o.Snapshot, so)
		if err != nil {
			return nil, err
		}
		r.s = s
	} else {
		r.s = screen.New(so)
	}
	if _, err := io.WriteString(w, Magic); err != nil {
		return nil, err
	}
	cols, rows := r.s.Size()
	b := appendBytes(nil, []byte(uni.Version))
	u := so.Budgets
	for _, v := range []int{cols, rows, u.String, u.Styles, u.Clusters, u.ClusterBytes, u.Links, u.LinkBytes, u.Scrollback, u.ImageBytes, u.Images, u.Placements, so.CellWidth, so.CellHeight} {
		b = binary.AppendVarint(b, int64(v))
	}
	for _, c := range so.Colors {
		red, green, blue, _ := c.RGB()
		b = append(b, red, green, blue)
	}
	if table != nil {
		b = binary.AppendUvarint(b, uint64(len(table)))
		for _, d := range table {
			b = append(b, byte(d))
		}
	} else {
		b = append(b, 0)
	}
	r.frame(header, b)
	if o.Snapshot != nil {
		r.keyframe()
	}
	return r, r.err
}

func appendBytes(b, v []byte) []byte {
	return append(binary.AppendUvarint(b, uint64(len(v))), v...)
}

// Screen returns the terminal. Only the Recorder may change it.
func (r *Recorder) Screen() *screen.Screen { return r.s }

func (r *Recorder) frame(k Kind, data []byte) {
	if r.closed && r.err == nil {
		r.err = errors.New("record: the recording is closed")
	}
	if r.err != nil {
		return
	}
	now := r.last
	if r.opt.Clock != nil && k != header {
		now = max(r.opt.Clock().Truncate(time.Microsecond), now)
	}
	b := append(r.head[:0], byte(k))
	b = binary.AppendUvarint(b, uint64((now-r.last)/time.Microsecond))
	b = binary.AppendUvarint(b, uint64(len(data)))
	r.head, r.last = b, now
	if _, r.err = r.w.Write(b); r.err == nil && len(data) > 0 {
		_, r.err = r.w.Write(data)
	}
}

var errFile = errors.New("record: the file was not read")

// decided writes what the policy has decided during the event that follows, and
// the files that were read.
func (r *Recorder) decided() {
	for _, b := range r.files {
		r.frame(file, b)
	}
	r.files = nil
	if r.asked != nil && len(r.asked.made) > 0 {
		r.frame(decisions, r.asked.made)
		r.asked.made = r.asked.made[:0]
	}
}

func (r *Recorder) keyframe() {
	r.buf = r.s.AppendSnapshot(r.buf[:0])
	r.frame(keyframe, r.buf)
	r.since, r.size = 0, len(r.buf)
}

// Write applies output of the program. The terminal takes all of b even if
// there is an error.
func (r *Recorder) Write(b []byte) (int, error) {
	for rest := b; len(rest) > 0; {
		part := rest[:min(len(rest), maxOutput)]
		rest = rest[len(part):]
		r.s.Write(part)
		r.decided()
		r.frame(Output, part)
		r.since += len(part)
		if r.opt.Keyframe > 0 && r.since >= max(r.opt.Keyframe, 8*r.size) && r.err == nil {
			r.keyframe()
		}
	}
	return len(b), r.err
}

// Resize changes the size of the terminal.
func (r *Recorder) Resize(cols, rows int) error {
	r.s.Resize(cols, rows)
	r.decided()
	cols, rows = r.s.Size()
	r.frame(Resize, binary.AppendUvarint(binary.AppendUvarint(nil, uint64(cols)), uint64(rows)))
	return r.err
}

// Input records what is sent to the program, such as keys and the answers to
// what the policy left to the host. That can be a password: only call it if
// the person at the terminal knows.
func (r *Recorder) Input(b []byte) error {
	r.frame(Input, b)
	return r.err
}

// Mark records a place with a name.
func (r *Recorder) Mark(name string) error {
	r.frame(Mark, []byte(name))
	return r.err
}

// Digest returns the digest of the screen and records it.
func (r *Recorder) Digest() ([32]byte, error) {
	d := r.s.Digest()
	r.frame(Digest, d[:])
	return d, r.err
}

// Close ends the recording with a digest. It does not close the writer. A
// recording that was not closed can still be played.
func (r *Recorder) Close() error {
	if !r.closed {
		r.Digest()
		r.closed = true
	}
	return r.err
}
