package screen

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/timzifer/pinax/policy"
)

func images() *policy.Table {
	p := policy.Default()
	p[policy.Image], p[policy.ImageFile] = policy.Allow, policy.Allow
	return p
}

// imageScreen returns a screen with cells of 10 by 20 pixels that notes replies.
func imageScreen(cols, rows int) (*Screen, *[]string) {
	var got []string
	return New(Options{Cols: cols, Rows: rows, CellWidth: 10, CellHeight: 20, Policy: images(), Effect: func(e *Effect) {
		if e.Kind == Reply {
			got = append(got, strings.TrimSuffix(strings.TrimPrefix(string(e.Data), "\x1b_G"), "\x1b\\"))
		}
	}}), &got
}

func send(keys string, data []byte) string {
	return "\x1b_G" + keys + ";" + base64.StdEncoding.EncodeToString(data) + "\x1b\\"
}

// rgb is a command with w by h pixels.
func rgb(keys string, w, h int) string {
	return send(fmt.Sprintf("%s,f=24,s=%d,v=%d", keys, w, h), bytes.Repeat([]byte{200, 100, 50}, w*h))
}

func pngOf(w, h int) []byte {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		m.Set(i%w, i/w, color.NRGBA{255, uint8(i), 0, 128})
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

func deflate(b []byte) []byte {
	var out bytes.Buffer
	z := zlib.NewWriter(&out)
	z.Write(b)
	z.Close()
	return out.Bytes()
}

// where tells what is on the screen: for each row the columns of its images.
func where(s *Screen) string {
	var out []string
	_, end := s.Rows()
	for y := range s.rows {
		for _, p := range s.AppendImages(nil, end-s.rows+y) {
			out = append(out, fmt.Sprintf("%d:%d-%d@%d", y, p.From, p.To, (p.Cell.Y-1-p.Dst.Min.Y)/p.Cell.Y))
		}
	}
	return strings.Join(out, " ")
}

func TestImageReplies(t *testing.T) {
	half := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1, 2, 3}, 4))
	for _, c := range []struct{ name, in, want string }{
		{"query", rgb("a=q,i=31", 1, 1), "i=31;OK"},
		{"query stores nothing", rgb("a=q,i=31", 1, 1) + "\x1b_Ga=p,i=31\x1b\\", "i=31;OK i=31;ENOENT:no such image"},
		{"no id, no reply", rgb("a=T", 1, 1), ""},
		{"quiet", rgb("i=1,q=1", 1, 1) + "\x1b_Ga=p,i=2,q=1\x1b\\" + "\x1b_Ga=p,i=2,q=2\x1b\\", "i=2;ENOENT:no such image"},
		{"number", rgb("I=7", 1, 1) + "\x1b_Ga=p,I=7,p=3\x1b\\", "i=2147483648,I=7;OK i=2147483648,I=7,p=3;OK"},
		{"id and number", rgb("i=1,I=7", 1, 1), "i=1,I=7;EINVAL:invalid command"},
		{"short", "\x1b_Gi=1,f=24,s=2,v=3;" + half + "\x1b\\", "i=1;ENODATA:not enough data"},
		{"chunks", "\x1b_Gi=1,f=24,s=2,v=2,m=1;" + half[:8] + "\x1b\\\x1b_Gm=0;" + half[8:] + "\x1b\\", "i=1;OK"},
		{"chunks with quiet at the end", "\x1b_Gi=1,f=24,s=2,v=2,m=1;" + half[:8] + "\x1b\\\x1b_Gm=0,q=2;" + half[8:] + "\x1b\\", ""},
		{"deleting ends an upload", "\x1b_Gi=1,f=24,s=2,v=2,m=1;" + half[:8] + "\x1b\\\x1b_Ga=d\x1b\\\x1b_Ga=p,i=1\x1b\\", "i=1;ENOENT:no such image"},
		{"png", send("i=1,f=100", pngOf(3, 2)), "i=1;OK"},
		{"compressed png", send("i=1,f=100,o=z", deflate(pngOf(3, 2))), "i=1;OK"},
		{"damaged png", send("i=1,f=100", pngOf(3, 2)[:40]), "i=1;EBADPNG:damaged image"},
		{"compressed", send("i=1,s=2,v=2,o=z", deflate(make([]byte, 16))), "i=1;OK"},
		{"compressed, short", send("i=1,s=2,v=3,o=z", deflate(make([]byte, 16))), "i=1;ENODATA:not enough data"},
		{"no size", send("i=1", make([]byte, 16)), "i=1;EINVAL:invalid command"},
		{"too large", send("i=1,s=10000,v=10000", make([]byte, 16)), "i=1;EFBIG:image too large"},
		{"bad base64", "\x1b_Gi=1,s=1,v=1;!!!!\x1b\\", "i=1;EINVAL:invalid command"},
		{"a few bytes too many", send("i=1,s=2,v=2", make([]byte, 26)), "i=1;OK"},
		{"too many bytes", send("i=1,s=2,v=2", make([]byte, 27)), "i=1;EFBIG:image too large"},
		{"compressed, too many", send("i=1,s=2,v=2,o=z", deflate(make([]byte, 17))), "i=1;EINVAL:invalid command"},
		{"format 0", send("i=1,f=0,s=2,v=2", make([]byte, 16)), "i=1;OK"},
		{"palette", send("i=1,f=8,s=1,v=1", make([]byte, 16)), "i=1;ENOTSUP:not supported"},
		{"animation", "\x1b_Ga=f,i=1\x1b\\", "i=1;ENOTSUP:not supported"},
		{"control of an animation", rgb("i=1", 1, 1) + "\x1b_Ga=a,i=1\x1b\\", "i=1;OK"},
		{"unknown values", "\x1b_Ga=y,i=1\x1b\\" + rgb("i=1,t=x", 1, 1) + rgb("i=1,o=x", 1, 1), ""},
		{"part outside", rgb("a=T,i=1,x=9", 5, 5), "i=1;OK"},
		{"clear forgets", rgb("a=T,i=1", 1, 1) + rgb("i=2", 1, 1) + "\x1b[2J\x1b_Ga=p,i=1\x1b\\\x1b_Ga=p,i=2\x1b\\", "i=1;OK i=2;OK i=1;ENOENT:no such image i=2;ENOENT:no such image"},
		{"clear keeps what is in the scrollback or for placeholders", rgb("a=T,i=1", 1, 1) + "\x1b[5H\n\n" + rgb("a=T,U=1,i=2", 1, 1) + "\x1b[2J\x1b_Ga=p,i=1\x1b\\\x1b_Ga=p,i=2\x1b\\", "i=1;OK i=2;OK i=1;OK i=2;OK"},
		{"shared memory", send("i=1,s=1,v=1,t=s", []byte("/x")), "i=1;EBADF:failed to read image file"},
		{"no host for files", send("i=1,s=1,v=1,t=f", []byte("/etc/passwd")), "i=1;EBADF:failed to read image file"},
		{"garbage", "\x1b_G\x1b\\\x1b_Gi\x1b\\\x1b_Gi=x\x1b\\\x1b_G=1\x1b\\\x1b_Gi=99999999999\x1b\\\x1b_Ga=TT,i=1\x1b\\", ""},
	} {
		s, got := imageScreen(20, 5)
		s.Write([]byte(c.in))
		if g := strings.Join(*got, " "); g != c.want {
			t.Errorf("%s: %q, want %q", c.name, g, c.want)
		}
		check(t, s)
		restore(t, s, s.opt)
	}
}

func TestImagesOff(t *testing.T) {
	for name, o := range map[string]Options{
		"default policy": {CellWidth: 10, CellHeight: 20},
		"no cell size":   {Policy: images()},
	} {
		o.Cols, o.Rows = 20, 5
		o.Effect = func(e *Effect) { t.Errorf("%s: %q", name, e.Data) }
		s := New(o)
		s.Write([]byte(rgb("a=T,i=1", 30, 30) + rgb("a=q,i=1", 1, 1)))
		if where(s) != "" || s.Cursor().X != 0 {
			t.Error(name, "shows an image")
		}
	}
}

func TestImagePlaces(t *testing.T) {
	big := rgb("a=T,i=1", 25, 50) // 3 by 3 cells
	for _, c := range []struct {
		name, in, want string
		x, y           int // of the cursor
	}{
		{"natural size", "ab" + big, "0:2-5@0 1:2-5@1 2:2-5@2", 5, 2},
		{"cursor stays", "ab" + rgb("a=T,C=1", 25, 50), "0:2-5@0 1:2-5@1 2:2-5@2", 2, 0},
		{"columns", rgb("a=T,c=5", 10, 20), "0:0-5@0 1:0-5@1 2:0-5@2 3:0-5@3 4:0-5@4", 5, 4},
		{"rows", rgb("a=T,r=2", 10, 20), "0:0-2@0 1:0-2@1", 2, 1},
		{"offset", rgb("a=T,X=5,Y=5", 10, 20), "0:0-2@0 1:0-2@1", 2, 1},
		{"at the end of the row", "\x1b[1;19H" + rgb("a=T", 25, 20), "0:18-20@0", 0, 1},
		{"scrolls", "\x1b[5H" + big, "2:0-3@0 3:0-3@1 4:0-3@2", 3, 4},
		{"scrolls into the scrollback", "\x1b[5H" + big + "\r\n\n\n\n", "0:0-3@2", 0, 4},
		{"taller than the screen", rgb("a=T", 10, 140), "0:0-1@2 1:0-1@3 2:0-1@4 3:0-1@5 4:0-1@6", 1, 4},
		{"taller, alternate", "\x1b[?1049h" + rgb("a=T", 10, 140), "0:0-1@2 1:0-1@3 2:0-1@4 3:0-1@5 4:0-1@6", 1, 4},
		{"margins cut", "\x1b[2;4r\x1b[2H" + big + "\r\n", "1:0-3@1 2:0-3@2", 0, 3},
		{"margins cut below", "\x1b[2;4r\x1b[2H" + big + "\x1b[T", "2:0-3@0 3:0-3@1", 3, 3},
		{"not inside of the margins", big + "\x1b[2;4r\x1b[S", "0:0-3@0 1:0-3@1 2:0-3@2", 0, 0},
		{"below the margins", "\x1b[4H" + rgb("a=T", 10, 20) + "\x1b[1;3r\x1b[3H\n", "3:0-1@0", 0, 2},
		{"insert lines", big + "\x1b[1H\x1b[L", "0:0-3@0 1:0-3@1 2:0-3@2", 0, 0},
		{"delete lines", "\x1b[2H" + big + "\x1b[1H\x1b[M", "1:0-3@0 2:0-3@1 3:0-3@2", 0, 0},
		{"scroll down", big + "\x1b[1H\x1bM", "1:0-3@0 2:0-3@1 3:0-3@2", 0, 0},
		{"part outside", rgb("a=T,x=99", 25, 50), "", 0, 2},
		{"part outside in both directions", "a" + rgb("a=T,x=99,y=99", 25, 50), "", 1, 0},
		{"clear", big + "\x1b[2J", "", 3, 2},
		{"erase to the end", big + "\x1b[1H\x1b[J", "0:0-3@0 1:0-3@1 2:0-3@2", 0, 0},
		{"reset", big + "\x1bc", "", 0, 0},
		{"other screen", big + "\x1b[?1049h", "", 3, 2},
		{"and back", big + "\x1b[?1049hx\x1b[?1049l", "0:0-3@0 1:0-3@1 2:0-3@2", 3, 2},
		{"same placement moves", rgb("a=T,i=1,p=4,C=1", 10, 20) + "\r\n" + "\x1b_Ga=p,i=1,p=4\x1b\\", "1:0-1@0", 1, 1},
		{"sending again removes", big + rgb("i=1", 5, 5), "", 3, 2},
		{"a part", rgb("i=1", 50, 50) + "\x1b_Ga=p,i=1,x=10,y=10,w=20,h=20\x1b\\", "0:0-2@0", 2, 0},
		{"delete all", big + "\x1b_Ga=d\x1b\\", "", 3, 2},
		{"delete at the cursor", big + "\x1b_Ga=d,d=c\x1b\\" + "\b\x1b_Ga=d,d=c\x1b\\", "", 2, 2},
		{"delete in a column", big + "\x1b_Ga=d,d=x,x=4\x1b\\", "0:0-3@0 1:0-3@1 2:0-3@2", 3, 2},
		{"delete by z", rgb("a=T,z=-3", 10, 20) + rgb("a=T,z=2", 10, 20) + "\x1b_Ga=d,d=z,z=-3\x1b\\", "0:1-2@0", 2, 0},
	} {
		s, _ := imageScreen(20, 5)
		s.Write([]byte(c.in))
		if g := where(s); g != c.want {
			t.Errorf("%s: %s, want %s", c.name, g, c.want)
		}
		if x, y := s.g.x, s.g.y; x != c.x || y != c.y {
			t.Errorf("%s: cursor at %d,%d, want %d,%d", c.name, x, y, c.x, c.y)
		}
		check(t, s)
		r := restore(t, s, s.opt)
		if r.Digest() != s.Digest() {
			t.Error(c.name, "restored with another digest")
		}
	}
}

func TestImageDelete(t *testing.T) {
	for _, c := range []struct {
		how   string
		stays bool
	}{{"d=i,i=1", true}, {"d=I,i=1", false}, {"d=I,i=1,p=9", true}, {"d=a", true}, {"d=A", false}, {"d=r,x=1,y=2", true}, {"d=R,x=1,y=2", false}, {"d=R,x=2,y=3", true}, {"d=N,I=5", true}} {
		s, _ := imageScreen(20, 5)
		s.Write([]byte(rgb("a=T,i=1", 10, 20) + "\x1b_Ga=d," + c.how + "\x1b\\"))
		if got := s.g.image(1, 0) != nil; got != c.stays {
			t.Errorf("%s: image is there: %v", c.how, got)
		}
	}
}

func TestImageResize(t *testing.T) {
	s, _ := imageScreen(20, 6)
	s.Write([]byte(strings.Repeat("x", 30) + "\r\n" + rgb("a=T", 30, 40) + "\r\nend"))
	for _, c := range []struct {
		cols, rows int
		want       string
	}{{20, 6, "2:0-3@0 3:0-3@1"}, {10, 6, "3:0-3@0 4:0-3@1"}, {40, 6, "1:0-3@0 2:0-3@1"}, {40, 2, "0:0-3@1"}, {40, 6, "1:0-3@0 2:0-3@1"}} {
		s.Resize(c.cols, c.rows)
		if g := where(s); g != c.want {
			t.Errorf("%dx%d: %s, want %s\n%s", c.cols, c.rows, g, c.want, s.Text())
		}
		check(t, s)
		s = restore(t, s, s.opt)
	}
}

func TestImageBudgets(t *testing.T) {
	o := Options{Cols: 20, Rows: 5, CellWidth: 10, CellHeight: 20, Policy: images(), Budgets: Budgets{ImageBytes: 4000, Images: 3, Placements: 2}}
	s := New(o)
	for i := 1; i <= 5; i++ {
		s.Write([]byte(rgb(fmt.Sprintf("i=%d", i), 10, 10)))
	}
	if len(s.g.images) != 3 || s.g.image(3, 0) == nil {
		t.Error(len(s.g.images), "images")
	}
	s.Write([]byte("\x1b_Ga=p,i=3\x1b\\" + rgb("i=6", 10, 90)))
	if len(s.g.images) != 2 || s.g.image(3, 0) == nil {
		t.Error("the image in use went first")
	}
	s.Write([]byte(strings.Repeat("\x1b_Ga=p,i=3\x1b\\", 5)))
	if len(s.g.places) != 2 {
		t.Error(len(s.g.places), "placements")
	}
	s.Write([]byte(rgb("i=7", 10, 101)))
	if s.g.image(7, 0) != nil {
		t.Error("an image larger than the budget")
	}
	// A small message must not make a large image.
	s.Write([]byte(send("i=8,s=1000,v=1000,o=z", deflate(make([]byte, 4e6)))))
	s.Write([]byte(send("i=8,f=100,o=z", deflate(make([]byte, 4e6)))))
	if s.g.image(8, 0) != nil {
		t.Error("a bomb went off")
	}
}

func TestImageFiles(t *testing.T) {
	var asked []ImageFile
	p := images()
	o := Options{Cols: 20, Rows: 5, CellWidth: 10, CellHeight: 20, Policy: p, ImageFile: func(f ImageFile) ([]byte, error) {
		asked = append(asked, f)
		if f.Path != "/tmp/a" {
			return nil, errors.New("no such file, or whatever")
		}
		return pngOf(20, 20), nil
	}}
	var got []string
	o.Effect = func(e *Effect) { got = append(got, string(e.Data)) }
	s := New(o)
	s.Write([]byte(send("a=T,i=1,f=100,t=t,S=9,O=3", []byte("/tmp/a")) + send("i=2,f=100,t=f", []byte("/etc/passwd")) + send("i=3,f=100,t=f", []byte("a\x00b"))))
	if len(asked) != 2 || asked[0] != (ImageFile{"/tmp/a", true, 3, 9, 64 << 20}) || where(s) != "0:0-2@0" {
		t.Errorf("%+v, %s", asked, where(s))
	}
	const no = ";EBADF:failed to read image file\x1b\\"
	if strings.Join(got, "") != "\x1b_Gi=1;OK\x1b\\\x1b_Gi=2"+no+"\x1b_Gi=3"+no {
		t.Errorf("%q", got)
	}
	p[policy.ImageFile] = policy.Drop
	s.Write([]byte(send("i=2,f=100,t=f", []byte("/tmp/a"))))
	if len(asked) != 2 || got[len(got)-1] != "\x1b_Gi=2"+no {
		t.Error("a file although the policy forbids it")
	}
}

func TestPlaceholders(t *testing.T) {
	s, _ := imageScreen(20, 5)
	cell := func(marks ...int) string {
		out := string(Placeholder)
		for _, m := range marks {
			out += string(diacritics[m])
		}
		return out
	}
	s.Write([]byte(rgb("a=T,U=1,i=42,c=4,r=2,q=2", 40, 40)))
	if where(s) != "" || s.g.x != 0 {
		t.Fatal("a virtual placement shows by itself")
	}
	s.Write([]byte("ab\x1b[38;5;42m" + cell(0, 0) + cell() + cell(0) + cell(0, 3) + "\r\n" + cell(1, 1) + cell(1, 2) + "\x1b[39mc" + cell()))
	if g := where(s); g != "0:2-6@0 1:0-2@1" {
		t.Error(g)
	}
	_, end := s.Rows()
	if p := s.AppendImages(nil, end-4)[0]; p.Dst != image.Rect(-10, -20, 30, 20) || p.Z >= 0 {
		t.Errorf("%+v", p)
	}
	check(t, s)
	restore(t, s, s.opt)
	// They move as text does, also into the scrollback.
	s.Write([]byte("\r\n\n\n\n\n"))
	if p := s.AppendImages(nil, 1); len(p) != 1 {
		t.Error(where(s))
	}
	// An id of 32 bits.
	s.Write([]byte("\x1b[2J\x1b[H" + rgb("a=T,U=1,i=33554474,c=1,r=1", 5, 5) + "\x1b[38;2;0;0;42m" + cell(0, 0, 2)))
	if g := where(s); g != "0:0-1@0" {
		t.Error(g)
	}
}

func TestImageViewer(t *testing.T) {
	s, _ := imageScreen(40, 8)
	s.Write([]byte(strings.Repeat("y", 40) + "\r\n" + rgb("a=T,c=30", 30, 6) + "\r\nend"))
	var v Viewer
	o := v.Show(s, 10, 8, 0)
	if g := where(o); g != "4:0-10@0" {
		t.Errorf("%s\n%s", g, o.Text())
	}
}

// commands turns bytes into commands, so that a fuzzer gets far.
func commands(in []byte) []byte {
	parts := []string{
		rgb("a=T,i=1", 15, 45), rgb("a=T,C=1", 9, 99), rgb("i=2", 30, 5), rgb("a=T,I=2,c=3,r=9,z=-2", 3, 3), "\x1b_Ga=p,i=2,p=1,X=4,Y=9\x1b\\", "\x1b_Ga=p,i=1,r=4\x1b\\",
		"\x1b_Ga=d\x1b\\", "\x1b_Ga=d,d=C\x1b\\", "\x1b_Ga=d,d=I,i=1\x1b\\", rgb("a=T,U=1,i=3,c=3,r=3", 8, 8), "\x1b[38;5;3m\U0010EEEE\u0305\u030D\U0010EEEE", "\x1b_Gi=4,s=1,v=1,f=24,m=1;AAAA\x1b\\", "\x1b_Gm=0;\x1b\\",
		"\r\n", "\n\n\n", "\x1b[H", "\x1b[J", "\x1b[2J", "\x1b[3J", "\x1b[22J", "\x1b[L", "\x1b[M", "\x1b[2S", "\x1b[T", "\x1b[2;4r", "\x1b[r", "\x1b[?1049h", "\x1b[?1049l", "\x1b[?69h\x1b[2;5s", "\x1b[?69l", "text", "\x1b[9;9H", "\x1b[?7l", "\x1b[?7h", "\x1bc",
	}
	var out []byte
	for _, c := range in {
		out = append(out, parts[int(c)%len(parts)]...)
	}
	return out
}

func FuzzImages(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 13, 14, 9, 10}, uint8(8), uint8(4))
	f.Add([]byte{26, 0, 24, 13, 13, 20, 21, 27, 3, 28, 22}, uint8(12), uint8(6))
	f.Fuzz(func(t *testing.T, in []byte, cols, rows uint8) {
		if len(in) > 200 {
			return
		}
		opt := Options{Cols: int(cols%20) + 1, Rows: int(rows%10) + 1, CellWidth: 10, CellHeight: 20, Policy: images(),
			Budgets: Budgets{Styles: 8, Clusters: 8, Links: 4, Scrollback: 2048, ImageBytes: 9000, Images: 4, Placements: 5}}
		in = commands(in)
		a, b := New(opt), New(opt)
		a.Write(in)
		check(t, a)
		b.Write(in[:len(in)/2])
		b = restore(t, b, opt)
		b.Write(in[len(in)/2:])
		for _, s := range []*Screen{a, b} {
			s.Resize(int(rows%30)+1, int(cols%12)+1)
			check(t, s)
			s.Write(in)
			s.Resize(int(cols%20)+3, int(rows%10)+1)
			var v Viewer
			v.Show(s, int(rows%7)+1, 5, int(cols%3)).Digest()
		}
		if !bytes.Equal(a.AppendSnapshot(nil), b.AppendSnapshot(nil)) || a.Digest() != b.Digest() {
			t.Fatal("a restored screen goes on in another way")
		}
	})
}
