// The part that runs in the browser: it plays a recording and draws it into a
// canvas, in the width of whoever looks at it.
package main

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"math"
	"syscall/js"
	"time"

	"github.com/timzifer/pinax/access"
	"github.com/timzifer/pinax/blocks"
	"github.com/timzifer/pinax/fonts"
	"github.com/timzifer/pinax/record"
	"github.com/timzifer/pinax/render"
	"github.com/timzifer/pinax/screen"
)

// maxPause is the longest time in which nothing happens.
const maxPause = 2 * time.Second

type viewer struct {
	doc, room, canvas, ctx js.Value
	slider, clock, button  js.Value

	p      *record.Player
	r      *render.Renderer
	view   screen.Viewer
	img    *image.RGBA
	pixels js.Value // a Uint8ClampedArray as large as img
	data   js.Value // the ImageData over it
	scale  float64  // pixels of the screen for each of the page

	cols    int // wanted: 0 as the window, -1 as the session
	back    int
	wheel   float64
	now     time.Duration
	last    float64
	playing bool
	changed bool

	// For screen readers.
	text, news js.Value
	reader     access.Reader
	quiet      float64 // when the terminal changed last
	unread     bool
}

func main() {
	doc := js.Global().Get("document")
	id := func(s string) js.Value { return doc.Call("getElementById", s) }
	v := &viewer{doc: doc, room: id("room"), canvas: id("screen"), slider: id("time"), clock: id("clock"), button: id("play"), text: id("text"), news: id("news"), playing: true}
	v.ctx = v.canvas.Call("getContext", "2d")
	if err := v.open(); err != nil {
		js.Global().Call("fail", err.Error())
		return
	}

	// The address may say how to look at it: ?cols=50&at=12.5
	query := js.Global().Get("URLSearchParams").New(js.Global().Get("location").Get("search"))
	if c := query.Call("get", "cols"); !c.IsNull() {
		id("cols").Set("value", c)
	}
	v.cols = number(id("cols").Get("value"))
	if at := query.Call("get", "at"); !at.IsNull() {
		v.play(false)
		v.seek(js.Global().Call("Number", at).Float())
	}

	v.fonts()
	on := func(target js.Value, event string, f func(e js.Value)) {
		target.Call("addEventListener", event, js.FuncOf(func(_ js.Value, args []js.Value) any {
			f(args[0])
			return nil
		}), map[string]any{"passive": false})
	}
	on(js.Global(), "resize", func(js.Value) { v.fonts() })
	on(id("cols"), "change", func(js.Value) {
		v.cols, v.back, v.changed = number(id("cols").Get("value")), 0, true
	})
	on(v.button, "click", func(js.Value) {
		if !v.playing && v.now+20*time.Millisecond >= v.p.Duration() { // the slider rounds
			v.seek(0)
		}
		v.play(!v.playing)
	})
	on(v.slider, "input", func(js.Value) { v.seek(v.slider.Get("valueAsNumber").Float()) })
	on(v.room, "wheel", func(e js.Value) {
		if math.Abs(e.Get("deltaX").Float()) < math.Abs(e.Get("deltaY").Float()) {
			e.Call("preventDefault")
			d := e.Get("deltaY").Float()
			if e.Get("deltaMode").Int() == 1 { // rows
				d *= v.row()
			}
			v.scroll(-d)
		}
	})
	touch := 0.0
	on(v.room, "pointerdown", func(e js.Value) { touch = e.Get("clientY").Float() })
	on(v.room, "pointermove", func(e js.Value) {
		if e.Get("buttons").Int() != 0 {
			y := e.Get("clientY").Float()
			v.scroll(y - touch)
			touch = y
		}
	})

	var frame js.Func
	frame = js.FuncOf(func(_ js.Value, args []js.Value) any {
		v.frame(args[0].Float())
		js.Global().Call("requestAnimationFrame", frame)
		return nil
	})
	js.Global().Call("requestAnimationFrame", frame)
	select {}
}

func number(v js.Value) int { return js.Global().Call("Number", v).Int() }

// await waits for a promise. It must not be called by an event handler.
func await(p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	c := make(chan result, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{v: a[0]}; return nil })
	failed := js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{err: js.Error{Value: a[0]}}; return nil })
	defer ok.Release()
	defer failed.Release()
	p.Call("then", ok, failed)
	r := <-c
	return r.v, r.err
}

func (v *viewer) open() error {
	res, err := await(js.Global().Call("fetch", "session.pinax"))
	if err != nil {
		return err
	}
	if !res.Get("ok").Bool() {
		return fmt.Errorf("no recording: %s", res.Get("statusText").String())
	}
	buf, err := await(res.Call("arrayBuffer"))
	if err != nil {
		return err
	}
	b := make([]byte, buf.Get("byteLength").Int())
	js.CopyBytesToGo(b, js.Global().Get("Uint8Array").New(buf))
	v.p, err = record.Open(bytes.NewReader(b), int64(len(b)), record.PlayOptions{MaxScrollback: 32 << 20})
	if err != nil {
		return err
	}
	v.slider.Set("max", v.p.Duration().Seconds())
	return nil
}

// fonts makes a renderer for the pixels of this screen.
func (v *viewer) fonts() {
	if s := max(js.Global().Get("devicePixelRatio").Float(), 0.5); s != v.scale {
		v.scale = s
		v.r = render.New(render.Options{Fonts: fonts.Default(), Size: math.Round(14 * s), Padding: int(6 * s)})
		v.img = nil
	}
	v.changed = true
}

// row returns the height of a row on the page.
func (v *viewer) row() float64 {
	_, h := v.r.Cell()
	return float64(h) / v.scale
}

func (v *viewer) scroll(by float64) {
	v.wheel += by
	rows := int(v.wheel / v.row())
	v.wheel -= float64(rows) * v.row()
	if rows != 0 {
		v.back, v.changed = max(v.back+rows, 0), true
	}
}

func (v *viewer) play(on bool) {
	v.playing = on
	label := "Play"
	if on {
		label = "Pause"
	}
	v.button.Set("textContent", label)
}

func (v *viewer) seek(seconds float64) {
	if !(seconds >= 0) {
		return
	}
	v.now = time.Duration(min(seconds, v.p.Duration().Seconds()) * float64(time.Second))
	v.tell()
	v.check(v.p.Seek(v.now))
	v.changed, v.unread = true, true
	v.reader = access.Reader{} // a jump is no news
}

// check shows an error and stops.
func (v *viewer) check(err error) {
	if err != nil && err != io.EOF {
		v.play(false)
		js.Global().Call("fail", err.Error())
	}
}

func (v *viewer) frame(ms float64) {
	dt := time.Duration(min(ms-v.last, 100) * float64(time.Millisecond))
	v.last = ms
	if v.playing {
		v.now += dt
		for {
			next, ok := v.p.NextTime()
			if !ok {
				v.now = v.p.Duration()
				v.play(false)
				break
			}
			v.now = max(v.now, next-maxPause)
			if next > v.now {
				break
			}
			if _, err := v.p.Next(); err != nil {
				v.check(err)
				break
			}
			v.changed, v.unread, v.quiet = true, true, ms
		}
		v.tell()
	}
	if v.unread && ms-v.quiet > 150 {
		v.unread = false
		v.read()
	}
	if v.changed && !(v.playing && v.p.Screen().Held()) {
		v.changed = false
		v.draw()
	}
}

// read brings what screen readers find up to date. Nothing but text and checked
// links comes from the session.
func (v *viewer) read() {
	s := v.p.Screen()
	element := func(to js.Value, name, text string) js.Value {
		e := v.doc.Call("createElement", name)
		e.Set("textContent", text)
		to.Call("append", e)
		return e
	}
	for _, n := range v.reader.Next(s) {
		text := n.Text
		switch n.Kind {
		case access.Typed:
			continue
		case access.Ended:
			if n.Exit <= 0 {
				continue
			}
			text = fmt.Sprintf("%s failed with %d", n.Text, n.Exit)
		case access.Entered:
			text = "Full screen"
		case access.Left:
			text = "Back at the shell"
		}
		if n.Skipped > 0 {
			text = fmt.Sprintf("%d more lines, then %s", n.Skipped, text)
		}
		element(v.news, "p", text)
	}
	for v.news.Get("childElementCount").Int() > 20 {
		v.news.Get("firstElementChild").Call("remove")
	}

	all := v.doc.Call("createDocumentFragment")
	var add func(n access.Node)
	add = func(n access.Node) {
		switch n.Role {
		case access.Command:
			title := n.Name
			if title == "" {
				title = "Prompt"
			}
			if n.State == blocks.Done && n.Exit > 0 {
				title += fmt.Sprintf(", failed with %d", n.Exit)
			}
			element(all, "h2", title)
		case access.Output, access.Text:
			element(all, "pre", access.Plain(access.Read(s, n.Range)))
		case access.Link:
			element(all, "a", n.Name).Set("href", n.URI)
		case access.Image:
			element(all, "p", fmt.Sprintf("Image, %d by %d pixels", n.Width, n.Height))
		}
		for _, c := range n.Children {
			add(c)
		}
	}
	add(access.Tree(s, access.Options{Commands: 20}))
	v.text.Call("replaceChildren", all)
}

// tell shows the time.
func (v *viewer) tell() {
	v.slider.Set("value", v.now.Seconds())
	v.clock.Set("textContent", fmt.Sprintf("%.1f s", v.now.Seconds()))
}

func (v *viewer) draw() {
	s := v.p.Screen()

	pad := 2 * int(6*v.scale)
	cw, ch := v.r.Cell()
	fit := func(name string, cell int) int {
		return min(max((int(v.room.Get(name).Float()*v.scale)-pad)/cell, 1), screen.MaxSize)
	}
	cols, rows := fit("clientWidth", cw), fit("clientHeight", ch)
	switch {
	case v.cols > 0:
		cols = min(v.cols, screen.MaxSize)
	case v.cols < 0:
		cols, _ = s.Size()
	}
	shown := v.view.Show(s, cols, rows, v.back)
	v.back = v.view.Back()

	size := v.r.Bounds(cols, rows)
	if v.img == nil || v.img.Rect != size {
		v.img = image.NewRGBA(size)
		v.r.Invalidate()
		v.canvas.Set("width", size.Dx())
		v.canvas.Set("height", size.Dy())
		v.canvas.Get("style").Set("width", fmt.Sprintf("%gpx", float64(size.Dx())/v.scale))
		v.canvas.Get("style").Set("height", fmt.Sprintf("%gpx", float64(size.Dy())/v.scale))
		v.pixels = js.Global().Get("Uint8ClampedArray").New(len(v.img.Pix))
		v.data = js.Global().Get("ImageData").New(v.pixels, size.Dx(), size.Dy())
	}
	area := v.r.Draw(v.img, shown, render.View{})
	if area.Empty() {
		return
	}
	// Only the rows that changed cross over to the browser.
	from, to := area.Min.Y*v.img.Stride, area.Max.Y*v.img.Stride
	js.CopyBytesToJS(v.pixels.Call("subarray", from, to), v.img.Pix[from:to])
	v.ctx.Call("putImageData", v.data, 0, 0, area.Min.X, area.Min.Y, area.Dx(), area.Dy())
}
