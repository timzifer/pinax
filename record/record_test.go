package record_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/screen"
)

var update = flag.Bool("update", false, "write testdata")

// moment is what the terminal was like when an event had happened.
type moment struct {
	time time.Duration
	snap []byte
}

// session records a corpus file in random pieces, with changes of the size.
func session(t testing.TB, file string, seed uint64, so screen.Options, ro record.Options) (rec []byte, moments []moment, effects []string) {
	in, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(seed, 0))
	var now time.Duration
	ro.Clock = func() time.Duration { return now }
	so.Effect = func(e *screen.Effect) { effects = append(effects, note(e)) }
	var out bytes.Buffer
	rec1, err := record.New(&out, so, ro)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for len(in) > 0 {
		now += time.Duration(r.IntN(3)) * time.Millisecond
		n := min(1+r.IntN(200), len(in))
		_, err := rec1.Write(in[:n])
		must(err)
		in = in[n:]
		switch r.IntN(12) {
		case 0:
			must(rec1.Resize(20+r.IntN(80), 5+r.IntN(30)))
		case 1:
			must(rec1.Input([]byte("ls\r")))
		case 2:
			must(rec1.Mark("here"))
		case 3:
			_, err := rec1.Digest()
			must(err)
		}
		moments = append(moments, moment{now, rec1.Screen().AppendSnapshot(nil)})
	}
	must(rec1.Close())
	if _, err := rec1.Write([]byte("x")); err == nil {
		t.Error("writing after Close works")
	}
	return out.Bytes(), moments, effects
}

func note(e *screen.Effect) string {
	return string(rune('0'+int(e.Kind))) + string(e.Title) + "|" + string(e.Data)
}

func open(t testing.TB, b []byte, o record.PlayOptions) *record.Player {
	t.Helper()
	p, err := record.Open(bytes.NewReader(b), int64(len(b)), o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func play(t testing.TB, p *record.Player) (kinds string) {
	t.Helper()
	for {
		e, err := p.Next()
		if err == io.EOF {
			return kinds
		}
		if err != nil {
			t.Fatal(err)
		}
		kinds += string(rune(e.Kind))
	}
}

// odd is a policy that is no table, and decides by the content.
type odd struct{}

func (odd) Decide(r policy.Request) policy.Decision { return policy.Decision(len(r.Data) % 3) }

func TestPlay(t *testing.T) {
	files, _ := filepath.Glob("../conformance/corpus/testdata/*.vt")
	if len(files) < 5 {
		t.Fatal("no corpus")
	}
	for i, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			so := screen.Options{Cols: 80, Rows: 24, CellWidth: 8, CellHeight: 16, Budgets: screen.Budgets{Scrollback: 100 << 10, Styles: 20}}
			if i%2 == 1 {
				so.Policy = odd{}
			}
			rec, moments, effects := session(t, f, uint64(i), so, record.Options{Keyframe: 2000})
			last := moments[len(moments)-1]

			var got []string
			p := open(t, rec, record.PlayOptions{Effect: func(e *screen.Effect) { got = append(got, note(e)) }})
			if p.Duration() != last.time || p.Truncated() {
				t.Errorf("%v long, want %v", p.Duration(), last.time)
			}
			play(t, p)
			if !bytes.Equal(p.Screen().AppendSnapshot(nil), last.snap) {
				t.Fatal("playing ends in another state")
			}
			if strings.Join(got, "\n") != strings.Join(effects, "\n") {
				t.Errorf("effects %q, want %q", got, effects)
			}

			// Jump around. The last moment of a time is the one to get.
			r := rand.New(rand.NewPCG(1, 1))
			for range 40 {
				k := r.IntN(len(moments))
				at := moments[k].time
				for k+1 < len(moments) && moments[k+1].time == at {
					k++
				}
				if err := p.Seek(at + 500*time.Microsecond); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(p.Screen().AppendSnapshot(nil), moments[k].snap) {
					t.Fatalf("another state at %v", at)
				}
				if r.IntN(3) == 0 {
					play(t, p)
					if !bytes.Equal(p.Screen().AppendSnapshot(nil), last.snap) {
						t.Fatal("playing on after a jump ends in another state")
					}
				}
			}
		})
	}
}

// Between two outputs there may be a snapshot, which Next passes over.
func TestSeekToSnapshot(t *testing.T) {
	for name, o := range map[string]screen.Options{"table": {Cols: 10, Rows: 2}, "decisions": {Cols: 10, Rows: 2, Policy: odd{}}} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			now := time.Duration(0)
			// Every call of the clock is a second: "A" at 1, a snapshot at 2, "B" later.
			clock := func() time.Duration { now += time.Second; return now }
			r, err := record.New(&out, o, record.Options{Keyframe: 1, Clock: clock})
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{"A\x1b[c", "B\x1b[c", "C\x1b[c"} {
				if _, err := r.Write([]byte(s)); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}

			// The reference: what Next says about the times.
			p := open(t, out.Bytes(), record.PlayOptions{})
			end := p.Duration()
			want := map[time.Duration]string{}
			text, at := p.Screen().Text(), time.Duration(0)
			for {
				next, more := p.NextTime()
				e, err := p.Next()
				if more != (err == nil) {
					t.Fatalf("NextTime says %v, Next %v", more, err)
				}
				if err != nil {
					break
				}
				if e.Time != next {
					t.Errorf("NextTime says %v, but the event is at %v", next, e.Time)
				}
				for ; at < e.Time; at += time.Second {
					want[at] = text
				}
				text = p.Screen().Text()
			}
			for ; at <= end; at += time.Second {
				want[at] = text
			}

			for from := time.Duration(0); from <= end; from += time.Second {
				for to := time.Duration(0); to <= end; to += time.Second {
					p := open(t, out.Bytes(), record.PlayOptions{})
					for _, at := range []time.Duration{from, to} {
						if err := p.Seek(at); err != nil {
							t.Fatal(err)
						}
						if got := p.Screen().Text(); got != want[at] || p.Time() > at {
							t.Errorf("from %v to %v: %q at %v, want %q", from, to, got, p.Time(), want[at])
						}
					}
				}
			}
		})
	}
}

func TestDamaged(t *testing.T) {
	so := screen.Options{Cols: 40, Rows: 10}
	rec, _, _ := session(t, "../conformance/corpus/testdata/less.vt", 3, so, record.Options{Keyframe: 3000})
	for n := range len(rec) {
		if n > 3000 && n%97 != 0 {
			continue
		}
		p, err := record.Open(bytes.NewReader(rec[:n]), int64(n), record.PlayOptions{})
		if err == nil {
			play(t, p) // what is there is good
		}
	}
	// Other output with the old digests must be noticed.
	i := bytes.LastIndex(rec, []byte("line"))
	bad := bytes.Clone(rec)
	bad[i] = 'L'
	p := open(t, bad, record.PlayOptions{})
	noticed := false
	for {
		_, err := p.Next()
		if err == io.EOF {
			break
		}
		noticed = noticed || errors.Is(err, record.ErrDigest)
	}
	if !noticed {
		t.Error("a change was not noticed")
	}
	if _, err := record.Open(bytes.NewReader(rec), int64(len(rec)), record.PlayOptions{MaxCells: 100}); err != record.ErrLimit {
		t.Error("a large screen:", err)
	}
}

// A session can go on elsewhere, and the recording with it.
func TestHandoff(t *testing.T) {
	a := screen.New(screen.Options{Cols: 20, Rows: 4})
	a.Write([]byte("before\r\n\x1b[1;3"))
	var out bytes.Buffer
	r, err := record.New(&out, screen.Options{}, record.Options{Snapshot: a.AppendSnapshot(nil)})
	if err != nil {
		t.Fatal(err)
	}
	r.Write([]byte("1mafter"))
	r.Close()
	p := open(t, out.Bytes(), record.PlayOptions{})
	if got := p.Screen().Text(); !strings.HasPrefix(got, "before\n\n") {
		t.Errorf("starts with %q", got)
	}
	if kinds := play(t, p); kinds != "oh" || !strings.HasPrefix(p.Screen().Text(), "before\nafter\n") {
		t.Errorf("%q, %q", kinds, p.Screen().Text())
	}
	if err := p.Seek(-1); err != nil || !strings.HasPrefix(p.Screen().Text(), "before\n\n") {
		t.Errorf("back at the start: %q, %v", p.Screen().Text(), err)
	}
}

// TestGolden plays a recording made earlier, perhaps on another platform. If
// it fails because the terminal was changed on purpose, run it with -update.
func TestGolden(t *testing.T) {
	if *update {
		rec, _, _ := session(t, "../conformance/corpus/testdata/tmux.vt", 7, screen.Options{Cols: 80, Rows: 24}, record.Options{Keyframe: 2000})
		if err := os.WriteFile("testdata/tmux.pinax", rec, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rec, err := os.ReadFile("testdata/tmux.pinax")
	if err != nil {
		t.Fatal(err)
	}
	p := open(t, rec, record.PlayOptions{})
	kinds := play(t, p)
	d := p.Screen().Digest()
	t.Log(strings.Count(kinds, "h"), "digests, the last", hex.EncodeToString(d[:]))
	if strings.Count(kinds, "h") < 3 || strings.Count(kinds, "r") < 3 {
		t.Error("few digests:", kinds)
	}
	// Made again, it is the same down to the last byte.
	again, _, _ := session(t, "../conformance/corpus/testdata/tmux.vt", 7, screen.Options{Cols: 80, Rows: 24}, record.Options{Keyframe: 2000})
	if !bytes.Equal(again, rec) {
		t.Error("recording the same session gives other bytes")
	}
}

func FuzzOpen(f *testing.F) {
	var out bytes.Buffer
	small := screen.Options{Cols: 10, Rows: 3, Budgets: screen.Budgets{Scrollback: 4096, String: 64}, Policy: odd{}}
	r, err := record.New(&out, small, record.Options{Keyframe: 20})
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range []string{"hello\r\n", "\x1b]2;title\a\x1b[c", "world\r\n\r\n\r\n世界\x1b[31", "mx\x1b[?1049h"} {
		r.Write([]byte(s))
		r.Resize(8+len(s)%5, 4)
	}
	r.Mark("m")
	r.Close()
	f.Add(out.Bytes(), int64(0))
	f.Fuzz(func(t *testing.T, b []byte, at int64) {
		p, err := record.Open(bytes.NewReader(b), int64(len(b)), record.PlayOptions{MaxCells: 1000, MaxScrollback: 1 << 16, MaxEvent: 1 << 16})
		if err != nil {
			return
		}
		for {
			if _, err := p.Next(); err != nil && err != record.ErrDigest {
				break
			}
		}
		p.Seek(time.Duration(at))
		p.Next()
	})
}

func BenchmarkRecord(b *testing.B) {
	in := []byte(strings.Repeat("\x1b[31mtext\x1b[0m and more of it to fill the line\r\n", 100))
	r, err := record.New(io.Discard, screen.Options{Cols: 120, Rows: 40}, record.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(in)))
	b.ReportAllocs()
	for b.Loop() {
		r.Write(in)
	}
}

// TestImageFiles checks that a recording holds the files, and playing it needs
// none.
func TestImageFiles(t *testing.T) {
	p := policy.Default()
	p[policy.Image], p[policy.ImageFile] = policy.Allow, policy.Allow
	pixels := bytes.Repeat([]byte{9, 8, 7}, 20*20)
	reads := 0
	for name, pol := range map[string]policy.Policy{"table": p, "code": code{p}} {
		var out bytes.Buffer
		r, err := record.New(&out, screen.Options{Cols: 20, Rows: 5, CellWidth: 10, CellHeight: 20, Policy: pol, ImageFile: func(f screen.ImageFile) ([]byte, error) {
			reads++
			if f.Path != "/a" {
				return nil, errors.New("no")
			}
			return pixels, nil
		}}, record.Options{Keyframe: 100})
		if err != nil {
			t.Fatal(err)
		}
		const cmd = "\x1b_Ga=T,t=f,f=24,s=20,v=20,i=%;" // the paths are /a and /b
		one := strings.Replace(cmd, "%", "1", 1) + "L2E=\x1b\\" + strings.Replace(cmd, "%", "2", 1) + "L2I=\x1b\\"
		r.Write([]byte(one + "text" + one))
		r.Digest()
		r.Write([]byte(strings.Repeat("more ", 50) + one))
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		before := reads
		play, err := record.Open(bytes.NewReader(out.Bytes()), int64(out.Len()), record.PlayOptions{})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			for {
				if _, err := play.Next(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(name, err)
				}
			}
			var shown []screen.ImagePart
			first, end := play.Screen().Rows()
			for row := first; row < end; row++ {
				shown = play.Screen().AppendImages(shown, row)
			}
			if play.Screen().Digest() != r.Screen().Digest() || len(shown) != 1 {
				t.Error(name, "played to another screen, with", len(shown), "images")
			}
			if err := play.Seek(0); err != nil {
				t.Fatal(err)
			}
		}
		if reads != before || before == 0 {
			t.Error(name, "playing reads files")
		}
	}
}

// code is a policy that is not a table.
type code struct{ policy.Policy }
