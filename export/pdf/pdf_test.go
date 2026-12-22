package pdf_test

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/timzifer/cera"
	"github.com/timzifer/pinax/export/pdf"
	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
)

var out = flag.String("out", "", "file to write the document of TestSession to")

func write(t testing.TB, s *screen.Screen, o pdf.Options) (*cera.Document, []byte) {
	t.Helper()
	o.Render.Fonts = fonts.Default()
	var b bytes.Buffer
	if err := pdf.Write(&b, s, o); err != nil {
		t.Fatal(err)
	}
	d, err := cera.Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return d, b.Bytes()
}

func pageText(t testing.TB, d *cera.Document, i int) string {
	t.Helper()
	p, err := d.Page(i)
	if err != nil {
		t.Fatal(err)
	}
	text, err := p.Text(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return text.String()
}

const session = "\x1b]133;A\a\x1b[1;32m~ $\x1b[m \x1b]133;B\ale -l\r\n\x1b]133;C\a" +
	"\x1b[44;97m name \x1b[42m size \x1b[m\r\n\x1b[44;97m a.go \x1b[42m  12k \x1b[m\r\n" +
	"\x1b[1mbold\x1b[m \x1b[3mitalic\x1b[m \x1b[1;3mboth\x1b[m \x1b[4munder\x1b[m \x1b[4:3;58;5;1mcurly\x1b[m \x1b[21mdouble\x1b[m \x1b[4:4mdots\x1b[m \x1b[4:5mdashes\x1b[m \x1b[9mstrike\x1b[m \x1b[53mover\x1b[m \x1b[7minverse\x1b[m \x1b[2mfaint\x1b[m \x1b[8msecret\x1b[m\r\n" +
	"┌──────┬─────┐\r\n│ äöüß │ e\u0301\u0302   │\r\n├──────┼─────┤\r\n│ ░▒▓█ │ ▄▀▌ │\r\n╰──────┴─────╯\r\n" +
	"\x1b]8;;https://example.com/a\x1b\\a link\x1b]8;;\x1b\\ 世界 end\r\n\x1b]133;D;0\a" +
	"\x1b]133;A\a~ $ \x1b]133;B\afalse\r\n\x1b]133;C\a\x1b]133;D;1\a\x1b]133;A\a~ $ \x1b]133;B\a"

func TestSession(t *testing.T) {
	s := screen.New(screen.Options{Cols: 80, Rows: 24})
	s.Write([]byte(session))
	d, data := write(t, s, pdf.Options{Title: "A session"})
	if *out != "" {
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := pageText(t, d, 0)
	for _, want := range []string{"~ $ le -l", "bold italic both under curly", "│ äöüß │", "├──────┼─────┤", "a link", "end", "~ $ false"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "secret") {
		t.Error("invisible text is in the document")
	}
	var titles []string
	for _, i := range d.Outline() {
		titles = append(titles, i.Title)
	}
	if got := strings.Join(titles, "|"); got != "le -l|false" {
		t.Errorf("outline %q", got)
	}
	p, _ := d.Page(0)
	if links := p.Links(); len(links) != 1 || links[0].Target.URI != "https://example.com/a" {
		t.Errorf("links %+v", links)
	}
	if d.Metadata().Title != "A session" {
		t.Error("title")
	}
}

func TestPages(t *testing.T) {
	s := screen.New(screen.Options{Cols: 80, Rows: 24})
	for i := range 500 {
		fmt.Fprintf(writer{s}, "line %03d.\r\n", i)
	}
	d, _ := write(t, s, pdf.Options{})
	var all strings.Builder
	for i := range d.NumPages() {
		all.WriteString(pageText(t, d, i) + "\n")
	}
	if got := strings.Join(strings.Fields(all.String()), " "); d.NumPages() < 8 || strings.Count(got, "line") != 500 || !strings.HasPrefix(got, "line 000. line 001.") {
		t.Errorf("%d pages, %d lines", d.NumPages(), strings.Count(got, "line"))
	}

	first, _ := s.Rows()
	d, _ = write(t, s, pdf.Options{Range: screen.Range{Start: screen.Pos{Row: first + 10, Col: 5}, End: screen.Pos{Row: first + 11, Col: 8}}})
	if got := strings.Join(strings.Fields(pageText(t, d, 0)), " "); got != "010. line 011" {
		t.Errorf("a range is %q", got)
	}
}

func TestWide(t *testing.T) {
	s := screen.New(screen.Options{Cols: 200, Rows: 5})
	s.Write([]byte(strings.Repeat("x", 200)))
	d, _ := write(t, s, pdf.Options{})
	p, _ := d.Page(0)
	if w, h := p.Size(); w <= h {
		t.Errorf("a page of %v by %v for 200 columns", w, h)
	}
	empty, _ := write(t, screen.New(screen.Options{Cols: 10, Rows: 2}), pdf.Options{})
	if empty.NumPages() != 1 {
		t.Error("an empty screen has", empty.NumPages(), "pages")
	}
	if err := pdf.Write(&bytes.Buffer{}, s, pdf.Options{}); err == nil {
		t.Error("no font")
	}
	if err := pdf.Write(&bytes.Buffer{}, s, pdf.Options{Render: render.Options{Fonts: fonts.Default()}, Margin: 500}); err == nil {
		t.Error("no room")
	}
}

type writer struct{ s *screen.Screen }

func (w writer) Write(b []byte) (int, error) { w.s.Write(b); return len(b), nil }
