package render

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
)

func imageScreen(r *Renderer, cols, rows int) *screen.Screen {
	p := policy.Default()
	p[policy.Image] = policy.Allow
	w, h := r.Cell()
	return screen.New(screen.Options{Cols: cols, Rows: rows, CellWidth: w, CellHeight: h, Policy: p})
}

// target is a picture with a border and circles, to see what is cut or bent.
func target(keys string, w, h int) string {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		x, y := i%w, i/w
		dx, dy := 2*x-w+1, 2*y-h+1
		c := color.NRGBA{uint8(255 * x / w), uint8(255 * y / h), 160, 255}
		switch d := dx*dx + dy*dy; {
		case x == 0 || y == 0 || x == w-1 || y == h-1:
			c = color.NRGBA{255, 255, 255, 255}
		case d > w*h*4/5:
			c.A = 90
		case d < w*h/6:
			c = color.NRGBA{255, 220, 0, 255}
		}
		m.Set(x, y, c)
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return "\x1b_Gf=100," + keys + ";" + base64.StdEncoding.EncodeToString(b.Bytes()) + "\x1b\\"
}

func TestImages(t *testing.T) {
	opt := options(t)
	opt.Size = 20
	r := New(opt)
	s := imageScreen(r, 48, 11)
	s.Write([]byte("as it is, smaller, larger, a part, bent\r\n" +
		target("a=T,i=1,C=1", 60, 60) + "\x1b[8C\x1b_Ga=p,i=1,r=2,C=1\x1b\\\x1b[6C\x1b_Ga=p,i=1,r=4,C=1\x1b\\" +
		"\x1b[11C\x1b_Ga=p,i=1,x=30,y=30,X=5,Y=5,C=1\x1b\\\x1b[6C\x1b_Ga=p,i=1,c=12,r=2,C=1\x1b\\" +
		"\x1b[7;1Hbehind \x1b[44mtext\x1b[m and backgrounds, and in front\r" +
		target("a=T,i=2,z=-1,C=1", 90, 60) + "\x1b[16C\x1b_Ga=p,i=2,z=-1073741825,C=1\x1b\\\x1b[4Cx\x1b[41mred\x1b[m\x1b[10C\x1b_Ga=p,i=2,C=1\x1b\\" +
		"\x1b[10;1H\x1b_Ga=p,U=1,i=2,c=8,r=2,q=2\x1b\\placeholders \x1b[38;5;2m\U0010EEEE\u0305\u0305" + strings.Repeat("\U0010EEEE", 7) +
		"\x1b[m|\r\n" + strings.Repeat(" ", 13) + "\x1b[38;5;2m\U0010EEEE\u030D\u0305" + strings.Repeat("\U0010EEEE", 7) + "\x1b[m|"))
	compare(t, "images", draw(r, s, View{}))
}

// Drawing only what changed must give the same as drawing everything.
func TestImagesDamage(t *testing.T) {
	opt := options(t)
	r, whole := New(opt), New(opt)
	s := imageScreen(r, 30, 8)
	img := image.NewRGBA(r.Bounds(30, 8))
	rnd := rand.New(rand.NewPCG(3, 4))
	for i := range 150 {
		s.Write([]byte([]string{
			target(fmt.Sprintf("a=T,i=%d,C=%d,z=%d", 1+rnd.IntN(3), rnd.IntN(2), rnd.IntN(3)-1), 10+rnd.IntN(50), 10+rnd.IntN(50)),
			fmt.Sprintf("\x1b_Ga=p,i=%d,r=%d\x1b\\", 1+rnd.IntN(3), 1+rnd.IntN(5)), "\r\n", "\r\n\n", "text \x1b[4", fmt.Sprintf("%dm", 1+rnd.IntN(6)),
			fmt.Sprintf("\x1b[%d;%dH", 1+rnd.IntN(8), 1+rnd.IntN(30)), "\x1b_Ga=d,d=c\x1b\\", "\x1b[2M", "\x1b[3;6r", "\x1b[r",
		}[rnd.IntN(11)]))
		r.Draw(img, s, View{})
		if want := draw(whole, s, View{}); !bytes.Equal(img.Pix, want.Pix) {
			t.Fatalf("frame %d differs", i)
		}
	}
}

func TestWeights(t *testing.T) {
	for _, c := range [][2]int{{1, 1}, {1, 9}, {9, 1}, {7, 3}, {3, 7}, {100, 99}, {10000, 1}, {1, 10000}} {
		n, m := c[0], c[1]
		for i, w := range weights(n, m, 0, m) {
			sum := uint32(0)
			for _, v := range w.w {
				sum += v
			}
			if sum != 1<<16 || w.at < 0 || w.at+len(w.w) > n {
				t.Errorf("%d to %d: pixel %d is %d of %d from %d on", n, m, i, sum, 1<<16, w.at)
			}
		}
	}
}
