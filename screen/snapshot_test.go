package screen

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"testing"
)

func restore(t *testing.T, s *Screen, o Options) *Screen {
	t.Helper()
	snap := s.AppendSnapshot(nil)
	out, err := Restore(snap, o)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(snap, out.AppendSnapshot(nil)) {
		t.Fatal("a restored screen has another snapshot")
	}
	return out
}

var smallBudgets = Budgets{Styles: 16, Clusters: 8, Links: 4, String: 64, Scrollback: 4096}

const busy = "a\r\nb\r\n世\r\nd\r\n\x1b[32me\x1b[m\r\nf\r\ng\r\nh\r\n\x1b[H\x1b[J" +
	"\x1b]2;title\a\x1b[22t\x1b]8;id=a;http://x\x1b\\link\x1b]8;;\a\r\n\x1b[1;31mred 世界\r\ne\u0301 \x1b[4:3;58;5;3mcurly\x1b[m\r\n" +
	"\x1b[2;5r\x1b[?6h\x1b7\x1b[48;5;4m\x1b[K\x1b[3g\x1b[5G\x1bH\x1b]4;1;#123456\a\x1b[>1u\x1b[?2004h\x1b(0qqq\x1b[5 q" +
	"\r\n1\r\n2\r\n3\r\n4\r\n5\r\n6\r\n7\r\n8\r\n\x1b[?1049hother \x1b]0;unfini"

func TestSnapshot(t *testing.T) {
	opt := Options{Cols: 12, Rows: 6, Budgets: smallBudgets}
	s := New(opt)
	s.Write([]byte(busy))
	r := restore(t, s, opt)
	check(t, r)
	checkHistory(t, r)
	for _, s := range []*Screen{s, r} {
		s.Write([]byte("shed\a\x1b[?1049l\x1b8more\x1b[23t"))
	}
	if r.Title() != "title" || r.Text() != s.Text() || r.History() == 0 {
		t.Errorf("title %q, %d rows of scrollback, text\n%s\nwant\n%s", r.Title(), r.History(), r.Text(), s.Text())
	}

	snap := s.AppendSnapshot(nil)
	if _, err := Restore(snap, Options{}); !errors.Is(err, ErrBudgets) {
		t.Error("other budgets:", err)
	}
	if _, err := Restore([]byte("no"), opt); !errors.Is(err, ErrVersion) {
		t.Error("no snapshot:", err)
	}
	if c, r, err := SnapshotSize(snap); c != 12 || r != 6 || err != nil {
		t.Error(c, r, err)
	}
	for i := range snap {
		if _, err := Restore(snap[:i], opt); err == nil {
			t.Fatalf("%d of %d bytes are enough", i, len(snap))
		}
	}
}

// use does everything to a screen that came from damaged bytes.
func use(t *testing.T, snap []byte, opt Options) bool {
	if c, r, err := SnapshotSize(snap); err != nil || c > 100 || r > 100 {
		return false
	}
	s, err := Restore(snap, opt)
	if err != nil {
		return false
	}
	check(t, s)
	checkHistory(t, s)
	restore(t, s, opt)
	s.Digest()
	first, end := s.Rows()
	s.Copy(s.Select(Pos{first, 0}, Pos{end, 0}, Lines))
	s.Write([]byte("x\u0301世\x1b[J\x1b8\x1b[2L\x1b[3b\x1b[?1049lyz\x1b[S\x1b[@\x1b[P\r\n\n\n\n\n\n\n" + busy))
	check(t, s)
	s.Resize(7, 9)
	s.Resize(30, 3)
	check(t, s)
	checkHistory(t, s)
	return true
}

func TestDamagedSnapshot(t *testing.T) {
	opt := Options{Cols: 12, Rows: 6, Budgets: smallBudgets}
	s := New(opt)
	s.Write([]byte(busy))
	snap := s.AppendSnapshot(nil)
	good := 0
	const n = 30000
	for seed := range uint64(n) {
		r := rand.New(rand.NewPCG(seed, 0))
		d := bytes.Clone(snap)
		for range 1 + r.IntN(3) {
			i := r.IntN(len(d))
			if r.IntN(2) == 0 {
				d[i] = byte(r.IntN(8))
			} else {
				d[i] ^= 1 << r.IntN(8)
			}
		}
		if use(t, d, opt) {
			good++
		}
	}
	if good < n/20 {
		t.Errorf("only %d of %d were read, so this tests little", good, n)
	}
}

func FuzzRestore(f *testing.F) {
	opt := Options{Cols: 12, Rows: 6, Budgets: smallBudgets}
	for _, n := range []int{len(busy), 150, 60, 0} {
		s := New(opt)
		s.Write([]byte(busy[:n]))
		f.Add(s.AppendSnapshot(nil))
	}
	pics := opt
	pics.CellWidth, pics.CellHeight, pics.Policy = 10, 20, images()
	s := New(pics)
	s.Write([]byte(rgb("a=T,i=1", 12, 30) + rgb("a=T,U=1,i=2,c=2,r=2", 2, 2) + "\x1b_Gi=3,s=9,v=9,m=1;AAAA\x1b\\"))
	f.Add(s.AppendSnapshot(nil))
	f.Fuzz(func(t *testing.T, b []byte) { use(t, b, opt) })
}

func TestDigest(t *testing.T) {
	of := func(in string) [32]byte { return write(10, 3, in).Digest() }
	want := of("\x1b[1mab\x1b[m c")
	for _, same := range []string{
		"x\r\x1b[1mab\x1b[m\x1b[Cc", "\x1b[1mab\x1b[m c\x1b]2;title\a", "\n\n\n\x1b[H\x1b[1mab\x1b[m c", "\x1b[1m\x1b[1\"qab\x1b[m\x1b[0\"q c\x1b[?2004h",
	} {
		if of(same) != want {
			t.Errorf("%q looks the same but has another digest", same)
		}
	}
	for _, other := range []string{
		"\x1b[1mab\x1b[m  c", "ab c", "\x1b[1mab\x1b[m c\b", "\x1b[1mab\x1b[m c\x1b[?25l", "\x1b[1mab\x1b[m c\x1b]10;#fff\a", "\x1b[1mab\x1b[m c\x1b[?5h",
		"\x1b[1;4mab\x1b[m c", "\x1b]8;;http://x\a\x1b[1mab\x1b]8;;\a\x1b[m c",
	} {
		if of(other) == want {
			t.Errorf("%q looks different but has the same digest", other)
		}
	}
}

func BenchmarkSnapshot(b *testing.B) {
	s := New(Options{Cols: 120, Rows: 40})
	line := []byte("\x1b[31mtext\x1b[0m 世界 some more text that fills most of a line of the terminal\r\n")
	for range 50000 {
		s.Write(line)
	}
	var buf []byte
	b.Run("snapshot", func(b *testing.B) {
		for b.Loop() {
			buf = s.AppendSnapshot(buf[:0])
		}
		b.ReportMetric(float64(len(buf)), "bytes")
		b.ReportMetric(float64(s.History()), "rows")
	})
	b.Run("restore", func(b *testing.B) {
		for b.Loop() {
			if _, err := Restore(buf, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("digest", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s.Digest()
		}
	})
}
