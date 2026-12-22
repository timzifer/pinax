package export_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/export"
	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
)

type step struct {
	after time.Duration
	text  string
	cols  int // a new size instead
}

func recording(t testing.TB, steps []step) *record.Player {
	t.Helper()
	var b bytes.Buffer
	now := time.Duration(0)
	r, err := record.New(&b, screen.Options{Cols: 20, Rows: 4}, record.Options{Clock: func() time.Duration { return now }})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		now += s.after
		if s.cols > 0 {
			r.Resize(s.cols, 3)
		} else {
			r.Write([]byte(s.text))
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := record.Open(bytes.NewReader(b.Bytes()), int64(b.Len()), record.PlayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newRenderer() *render.Renderer {
	return render.New(render.Options{Fonts: fonts.Default(), Size: 14, Padding: 3})
}

// frames returns the pictures a viewer shows, with their times.
func frames(t testing.TB, data []byte) (all []*image.RGBA, ends []time.Duration) {
	t.Helper()
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	size := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	now := image.NewRGBA(size)
	at := time.Duration(0)
	for i, f := range g.Image {
		draw.Draw(now, f.Bounds(), f, f.Bounds().Min, draw.Over)
		c := image.NewRGBA(size)
		copy(c.Pix, now.Pix)
		at += time.Duration(g.Delay[i]) * 10 * time.Millisecond
		all, ends = append(all, c), append(ends, at)
	}
	return all, ends
}

func TestGIF(t *testing.T) {
	const ms = time.Millisecond
	p := recording(t, []step{
		{text: "$ "}, {after: 300 * ms, text: "l"}, {after: 100 * ms, text: "s\r\n"},
		{after: 5 * ms, text: "\x1b[31mred\x1b[m "}, {after: 5 * ms, text: "\x1b[44mblue\x1b[m\r\n"}, // one picture, and 50 ms after the last
		{after: 20 * time.Second, text: "after a pause"},
		{after: 100 * ms, text: "\x1b[?2026h\x1b[2J"}, {after: 100 * ms, text: "whole\x1b[?2026l"}, // never empty
		{after: 100 * ms, cols: 12}, {after: 100 * ms, text: "\r\nsmall"},
	})
	var b bytes.Buffer
	if err := export.GIF(&b, p, newRenderer(), export.GIFOptions{}); err != nil {
		t.Fatal(err)
	}
	all, ends := frames(t, b.Bytes())
	want := []struct {
		at, end time.Duration // of the recording, of the animation
	}{
		{0, 300 * ms}, {300 * ms, 400 * ms}, {400 * ms, 450 * ms}, {410 * ms, 2410 * ms}, {20410 * ms, 2610 * ms}, {20610 * ms, 2710 * ms}, {20710 * ms, 2810 * ms}, {20810 * ms, 4810 * ms},
	}
	if len(all) != len(want) {
		t.Fatalf("%d pictures at %v", len(all), ends)
	}
	for i, w := range want {
		if d := ends[i] - w.end; d < -20*ms || d > 20*ms {
			t.Errorf("picture %d ends at %v, want %v", i, ends[i], w.end)
		}
		if err := p.Seek(w.at); err != nil {
			t.Fatal(err)
		}
		r := newRenderer()
		img := image.NewRGBA(all[i].Rect)
		draw.Draw(img, img.Rect, image.Black, image.Point{}, draw.Src)
		r.Draw(img, p.Screen(), render.View{})
		if !bytes.Equal(img.Pix, all[i].Pix) {
			t.Errorf("picture %d differs", i)
		}
	}
	var again bytes.Buffer
	if err := export.GIF(&again, p, newRenderer(), export.GIFOptions{}); err != nil || !bytes.Equal(again.Bytes(), b.Bytes()) {
		t.Error("another animation the second time", err)
	}
}

// TestManyColors checks that nobody sees that colours are missing.
func TestManyColors(t *testing.T) {
	var text strings.Builder
	for i := range 20 * 4 {
		fmt.Fprintf(&text, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;40m%c", 255-i, 120+i, i*3, i*3, i, 'a'+i%26)
	}
	p := recording(t, []step{{text: text.String()}})
	var b bytes.Buffer
	if err := export.GIF(&b, p, newRenderer(), export.GIFOptions{}); err != nil {
		t.Fatal(err)
	}
	all, _ := frames(t, b.Bytes())
	r := newRenderer()
	img := image.NewRGBA(all[0].Rect)
	r.Draw(img, p.Screen(), render.View{})
	sum, worst := 0, 0
	colors := map[color.RGBA]bool{}
	for i := range img.Pix {
		if i%4 == 0 {
			colors[color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255}] = true
		}
		d := max(int(img.Pix[i])-int(all[0].Pix[i]), int(all[0].Pix[i])-int(img.Pix[i]))
		sum, worst = sum+d, max(worst, d)
	}
	mean := float64(sum) / float64(len(img.Pix))
	t.Logf("%d colours, mean error %.2f, worst %d", len(colors), mean, worst)
	if len(colors) < 1000 || mean > 3 || worst > 64 {
		t.Error("the colours are off")
	}
}

// TestSession writes the recording of tmux that the player is tested with.
func TestSession(t *testing.T) {
	data, err := os.ReadFile("../record/testdata/tmux.pinax")
	if err != nil {
		t.Fatal(err)
	}
	p, err := record.Open(bytes.NewReader(data), int64(len(data)), record.PlayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := export.GIF(&b, p, newRenderer(), export.GIFOptions{}); err != nil {
		t.Fatal(err)
	}
	all, ends := frames(t, b.Bytes())
	t.Logf("%d pictures, %v, %d KB", len(all), ends[len(ends)-1], b.Len()>>10)
}

// TestNarrow shows a session to someone with less room.
func TestNarrow(t *testing.T) {
	p := recording(t, []step{{text: "\x1b[32mtwenty columns wide!"}, {after: time.Second, text: "\r\nmore"}, {after: time.Second, cols: 30}, {text: "\x1b[2;8Hend"}})
	var b bytes.Buffer
	if err := export.GIF(&b, p, newRenderer(), export.GIFOptions{Cols: 8, Rows: 5}); err != nil {
		t.Fatal(err)
	}
	all, _ := frames(t, b.Bytes())
	want := screen.New(screen.Options{Cols: 8, Rows: 5})
	want.Write([]byte("\x1b[32mtwenty columns wide!\r\nmore   end"))
	r := newRenderer()
	img := image.NewRGBA(r.Bounds(8, 5))
	r.Draw(img, want, render.View{})
	last := all[len(all)-1]
	if len(all) != 3 || !bytes.Equal(img.Pix, last.Pix) {
		t.Errorf("%d pictures of %v, or the last one differs", len(all), last.Rect)
	}
}

func TestErrors(t *testing.T) {
	p := recording(t, []step{{cols: 4000}, {text: "x"}})
	large := render.New(render.Options{Fonts: fonts.Default(), Size: 60})
	if err := export.GIF(io.Discard, p, large, export.GIFOptions{}); err == nil {
		t.Error("a GIF of 70,000 pixels")
	}
	p = recording(t, []step{{text: "x"}})
	if err := export.GIF(broken{}, p, newRenderer(), export.GIFOptions{}); err != io.ErrShortWrite {
		t.Error(err)
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, io.ErrShortWrite }
