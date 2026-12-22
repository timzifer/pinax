// Command pinax draws terminal output from standard input as a PNG picture.
// The input may also be a recording, of which it draws one moment.
//
//	some-program | pinax -crlf -o out.png -cols 80 -rows 24
//	pinax -at 12.5s -o out.png < session.pinax
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strings"

	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
	"github.com/timzifer/pinax/text"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pinax:", err)
		os.Exit(1)
	}
}

func run() error {
	cols := flag.Int("cols", 80, "columns")
	rows := flag.Int("rows", 24, "rows")
	size := flag.Float64("size", 16, "font size in pixels")
	pad := flag.Int("pad", 8, "space around the text in pixels")
	out := flag.String("o", "pinax.png", "picture to write")
	font := flag.String("font", "", "font file to use instead of the built-in one")
	fallback := flag.String("fallback", "", "font files for missing characters, separated by commas")
	crlf := flag.Bool("crlf", false, "read a line feed as a new line, for output that did not go to a terminal")
	at := flag.Duration("at", 1<<62, "time to draw of a recording; the default is its end")
	flag.Parse()

	family := fonts.Default()
	if *font != "" {
		f, err := load(*font)
		if err != nil {
			return err
		}
		family = text.Family{Regular: f[0]}
	}
	for _, name := range strings.FieldsFunc(*fallback, func(r rune) bool { return r == ',' }) {
		f, err := load(name)
		if err != nil {
			return err
		}
		family.Fallback = append(family.Fallback, f[0])
	}
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	r := render.New(render.Options{Fonts: family, Size: *size, Padding: *pad})
	w, h := r.Cell()
	var s *screen.Screen
	if bytes.HasPrefix(in, []byte(record.Magic)) {
		p, err := record.Open(bytes.NewReader(in), int64(len(in)), record.PlayOptions{})
		if err != nil {
			return err
		}
		if err := p.Seek(*at); err != nil {
			return err
		}
		s = p.Screen()
	} else {
		s = screen.New(screen.Options{Cols: *cols, Rows: *rows, CellWidth: w, CellHeight: h})
		if *crlf {
			s.Write([]byte("\x1b[20h"))
		}
		s.Write(in)
	}
	img := image.NewRGBA(r.Bounds(s.Size()))
	r.Draw(img, s, render.View{})
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func load(name string) ([]*text.Font, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	f, err := text.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return f, nil
}
