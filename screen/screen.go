// Package screen is the model of a terminal's screen. It applies the output
// of a program and holds the resulting text, styles, cursor and modes.
//
// The model is deterministic: it has no clock, no goroutine and no source of
// randomness. The same events give the same state on every platform.
package screen

import (
	"strings"
	"unicode/utf8"

	"github.com/timzifer/pinax/parse"
	"github.com/timzifer/pinax/policy"
)

// MaxSize is the largest number of columns or rows.
const MaxSize = 4096

// DefaultImageBytes is the default of Budgets.ImageBytes.
const DefaultImageBytes = 64 << 20

// Budgets bound the memory of a screen. A zero field means its default.
type Budgets struct {
	// String is the longest OSC, DCS or APC content in bytes.
	String int
	// Styles is the number of distinct styles in use. Further ones are drawn
	// in the default style.
	Styles int
	// Clusters is the number of distinct cells with combining characters.
	// Further combining characters are dropped.
	Clusters int
	// ClusterBytes is the longest text of one cell.
	ClusterBytes int
	// Links is the number of distinct hyperlinks. Further ones are ignored.
	Links int
	// LinkBytes is the longest address, with its id, of a hyperlink.
	LinkBytes int
	// Scrollback is the memory for rows that scrolled off the top in bytes. A
	// negative value turns the scrollback off.
	Scrollback int
	// ImageBytes is the memory for images, both screens together, with four bytes
	// for a pixel. An image that is still being sent can take as much again.
	ImageBytes int
	// Images is the number of images, and Placements how often each of the two
	// screens can show them. If there are more, the oldest go.
	Images, Placements int
}

func (b *Budgets) defaults() {
	def := func(p *int, v int) {
		if *p <= 0 {
			*p = v
		}
	}
	def(&b.String, parse.DefaultMaxString)
	def(&b.Styles, 1<<16)
	def(&b.Clusters, 1<<15)
	def(&b.ClusterBytes, 128)
	def(&b.Links, 1<<12)
	def(&b.LinkBytes, 2083)
	def(&b.ImageBytes, DefaultImageBytes)
	def(&b.Images, 1<<10)
	def(&b.Placements, 1<<10)
	if b.Scrollback == 0 {
		b.Scrollback = 10 << 20
	}
	b.Scrollback = max(b.Scrollback, 0)
	b.Styles = min(max(b.Styles, 8), styleMask)
	b.Clusters = min(max(b.Clusters, 8), clusterBit-1)
	b.Links = max(b.Links, 2)
}

// Options configure a Screen.
type Options struct {
	Cols, Rows int
	Budgets    Budgets
	// Policy decides on sequences that reach beyond the screen. The default is
	// policy.Default.
	Policy policy.Policy
	// Effect receives what the model wants the host to do. It may be nil. It
	// must not call back into the Screen.
	Effect func(*Effect)
	// CellWidth and CellHeight are the size of a cell in pixels, for programs
	// that ask, and for images, which need them. Zero means unknown.
	CellWidth, CellHeight int
	// Colors are the colours of the host, for programs that ask: the palette,
	// then Foreground, Background and CursorColor. The default is DefaultColors.
	Colors *Colors
	// ImageFile reads a file that the program names as the source of an image, if
	// policy.ImageFile allows it. Without it there are no images from files. It is
	// called while Write runs, which waits for it, and must not call back into the
	// Screen. The program does not learn what an error says.
	ImageFile func(ImageFile) ([]byte, error)
}

// EffectKind is the type of an Effect.
type EffectKind uint8

const (
	// Reply is input for the program, in Data.
	Reply EffectKind = iota
	// Bell is the BEL character.
	Bell
	// TitleChanged and DirectoryChanged say that Title or Directory changed.
	TitleChanged
	DirectoryChanged
	// Notify is a notification with an optional Title and the text in Data.
	Notify
	// ClipboardWrite asks to put Data on the clipboard named in Title.
	ClipboardWrite
	// ClipboardRead asks for the clipboard named in Title.
	ClipboardRead
	// Marked says that Marks has a new last entry. Data is its letter in OSC
	// 133: A, B, C or D.
	Marked
)

// An Effect is something the model asks of its host. It is valid only during the
// call: the Screen uses the same one again.
type Effect struct {
	Kind EffectKind
	// Ask is set if the policy leaves the decision to the host.
	Ask bool
	// Title and Data depend on Kind. Their bytes are valid only during the call.
	Title, Data []byte
}

type row struct {
	cells []Cell
	// wrapped is set if the logical line goes on in the next row.
	wrapped bool
	// Columns lo to hi-1 have changed since ClearDamage.
	lo, hi int
}

func (r *row) damage(lo, hi int) {
	if r.lo == r.hi {
		r.lo, r.hi = lo, hi
		return
	}
	r.lo, r.hi = min(r.lo, lo), max(r.hi, hi)
}

type charset uint8

const (
	ascii charset = iota
	drawing
	british
)

type charsets struct {
	g      [4]charset
	gl     uint8
	single uint8 // 0, or 2 or 3 for the next character
}

type savedCursor struct {
	set     bool
	x, y    int
	pending bool
	origin  bool
	pen     Style
	sets    charsets
}

// grid is one of the two screens.
type grid struct {
	rows []row
	// ring is a longer array in which rows moves down when the whole screen
	// scrolls, so that the other rows stay where they are. See turn.
	ring []row
	// moved is set if every row has changed since ClearDamage.
	moved   bool
	x, y    int
	pending bool // the next character wraps first
	pen     Style
	sets    charsets
	saved   savedCursor
	iso     bool // the last protection was SPA, which every erase respects
	kitty   [8]uint8
	nkitty  int      // index of the current entry
	images  []*Image // the oldest first
	places  []placement
}

// CursorShape is the shape a program has chosen with DECSCUSR.
type CursorShape uint8

// The cursor shapes.
const (
	CursorDefault CursorShape = iota
	CursorBlock
	CursorUnderline
	CursorBar
)

// Cursor is the state of the cursor.
type Cursor struct {
	X, Y int
	// Pending is set if the cursor is past the last column: the next character
	// wraps first.
	Pending bool
	Visible bool
	Shape   CursorShape
	Blink   bool
}

const recentBits = 8

// A Screen is the state of a terminal.
type Screen struct {
	cols, rows int
	opt        Options
	parser     *parse.Parser

	primary, alternate grid
	g                  *grid // the active one
	hist               history

	top, bottom, left, right int // margins, inclusive
	modes                    modeSet
	savedModes               modeSet
	tabs                     []bool
	last                     rune // for REP
	shape                    CursorShape
	blink                    bool
	modifyKeys               uint8
	rectExtent               bool // DECSACE 2: attributes change in rectangles

	titles [][2][]byte // titles and icon names saved by CSI 22 t

	title, icon, dir []byte
	marks            []Mark // in order
	colors           colors

	styles   table[Style]
	clusters table[string]
	links    table[link]
	// penID and blankID are the interned pen and its background alone. They
	// are valid if penOK is set.
	penID, blankID uint32
	penOK          bool
	recent         [1 << recentBits]uint32 // indices of styles, by hash

	upload  *upload // the image being sent, if any
	imageID uint32  // for the next image without an id
	pruned  int     // the base of the scrollback at the last pruneImages

	buf   []byte
	event Effect // the one that Options.Effect is called with
}

// New returns an empty screen.
func New(o Options) *Screen {
	o.Budgets.defaults()
	if o.Policy == nil {
		o.Policy = policy.Default()
	}
	if o.Colors == nil {
		o.Colors = DefaultColors()
	}
	s := &Screen{opt: o, cols: clamp(o.Cols, 1, MaxSize), rows: clamp(o.Rows, 1, MaxSize)}
	s.parser = parse.New((*vt)(s), o.Budgets.String)
	s.styles = newTable[Style](o.Budgets.Styles)
	s.clusters = newTable[string](o.Budgets.Clusters)
	s.links = newTable[link](o.Budgets.Links)
	s.hist.init(o.Budgets.Scrollback, s.cols)
	s.primary.rows = makeRows(s.cols, s.rows)
	s.alternate.rows = makeRows(s.cols, s.rows)
	s.reset()
	return s
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func makeRows(cols, rows int) []row {
	all := make([]Cell, cols*rows)
	rs := make([]row, rows)
	for i := range rs {
		rs[i].cells = all[i*cols : (i+1)*cols : (i+1)*cols]
		rs[i].hi = cols
	}
	return rs
}

// Write applies output of the program. It never fails.
func (s *Screen) Write(b []byte) { s.parser.Write(b) }

// Size returns the number of columns and rows.
func (s *Screen) Size() (cols, rows int) { return s.cols, s.rows }

// Row returns the cells of row y. They are valid until the next change.
func (s *Screen) Row(y int) []Cell { return s.g.rows[y].cells }

// Wrapped reports whether the line in row y goes on in the next row.
func (s *Screen) Wrapped(y int) bool { return s.g.rows[y].wrapped }

// Style returns the style of a cell.
func (s *Screen) Style(c Cell) Style { return s.styles.vals[c.style()] }

// Link returns the address of the style's hyperlink, or "".
func (s *Screen) Link(st Style) string { return s.links.vals[st.link].uri }

// AppendText appends the text of a cell to b. An empty cell has none.
func (s *Screen) AppendText(b []byte, c Cell) []byte {
	switch {
	case c.text == 0:
		return b
	case c.text&clusterBit != 0:
		return append(b, s.clusters.vals[c.text&^clusterBit]...)
	}
	return utf8.AppendRune(b, rune(c.text))
}

// Text returns the text of the screen, one line for each row, without blanks
// at the ends of lines.
func (s *Screen) Text() string {
	var out strings.Builder
	var b []byte
	for y := range s.rows {
		b = b[:0]
		for _, c := range s.Row(y) {
			if w := c.Wide(); w == WideTail || w == WideSpacer {
				continue
			}
			if c.Empty() {
				b = append(b, ' ')
				continue
			}
			b = s.AppendText(b, c)
		}
		out.WriteString(strings.TrimRight(string(b), " "))
		out.WriteByte('\n')
	}
	return out.String()
}

// Cursor returns the state of the cursor.
func (s *Screen) Cursor() Cursor {
	return Cursor{
		X: s.g.x, Y: s.g.y, Pending: s.g.pending,
		Visible: s.modes.has(modeCursorVisible), Shape: s.shape, Blink: s.blink,
	}
}

// Pen returns the style of the next character.
func (s *Screen) Pen() Style { return s.g.pen }

// Alternate reports whether the alternate screen is active.
func (s *Screen) Alternate() bool { return s.g == &s.alternate }

// Title returns the window title.
func (s *Screen) Title() string { return string(s.title) }

// IconName returns the name for the icon of the window.
func (s *Screen) IconName() string { return string(s.icon) }

// Directory returns the working directory, as the address the program gave.
func (s *Screen) Directory() string { return string(s.dir) }

// Damage returns the columns lo to hi-1 of row y that changed since
// ClearDamage. They are equal if there are none.
//
// While Held reports true, the program is in the middle of an update, and a
// renderer should keep showing the last frame.
func (s *Screen) Damage(y int) (lo, hi int) {
	if s.g.moved {
		return 0, s.cols
	}
	r := &s.g.rows[y]
	return r.lo, min(r.hi, s.cols)
}

// ClearDamage marks everything as drawn.
func (s *Screen) ClearDamage() {
	s.g.moved = false
	for i := range s.g.rows {
		s.g.rows[i].lo, s.g.rows[i].hi = 0, 0
	}
}

// Held reports whether synchronized output (mode 2026) is on.
func (s *Screen) Held() bool { return s.modes.has(modeSync) }

func (s *Screen) damageAll() { s.g.moved = true }

func (s *Screen) resetMargins() {
	s.top, s.bottom, s.left, s.right = 0, s.rows-1, 0, s.cols-1
}

// reset is RIS.
func (s *Screen) reset() {
	for _, g := range []*grid{&s.primary, &s.alternate} {
		rows := g.rows
		for i := range rows {
			clear(rows[i].cells)
			rows[i].wrapped = false
		}
		*g = grid{rows: rows, ring: g.ring}
	}
	s.g = &s.primary
	s.hist.clear()
	s.modes = defaultModes
	s.savedModes = defaultModes
	s.tabs = make([]bool, s.cols)
	for i := range s.tabs {
		s.tabs[i] = i%8 == 0
	}
	s.last = 0
	s.shape, s.blink = CursorDefault, false
	s.modifyKeys = 0
	s.rectExtent = false
	s.titles = nil
	s.title, s.icon, s.dir = s.title[:0], s.icon[:0], s.dir[:0]
	s.colors = colors{}
	s.marks = s.marks[:0]
	s.upload, s.imageID = nil, 0
	s.penOK = false
	s.resetMargins()
	s.damageAll()
}

// setPen makes sure that penID and blankID are valid.
func (s *Screen) setPen() {
	if s.penOK {
		return
	}
	if s.styles.full(2) {
		s.collect()
	}
	s.penID = s.intern(s.g.pen)
	s.blankID = s.intern(Style{Bg: s.g.pen.Bg})
	s.penOK = true
}

// intern is styles.put with a shortcut for styles that were in use lately.
func (s *Screen) intern(st Style) uint32 {
	h := uint32(st.Fg) ^ uint32(st.Bg)*31 ^ uint32(st.UnderlineColor)*37 ^
		uint32(st.Attr)<<8 ^ uint32(st.Underline)<<20 ^ st.link*41
	recent := &s.recent[h*0x9E3779B1>>(32-recentBits)]
	// Comparing with the table itself keeps old entries from doing any harm.
	if i := *recent; int(i) < len(s.styles.vals) && s.styles.vals[i] == st {
		return i
	}
	i := s.styles.put(st)
	*recent = i
	return i
}

// collect drops styles, clusters and links that no cell uses. If the tables are
// full of what the scrollback uses, its older half goes, again and again.
func (s *Screen) collect() {
	if s.styles.wait > 0 {
		s.styles.wait--
		return
	}
	for {
		s.sweep()
		if !s.styles.full(s.styles.max/8+2) && !s.clusters.full(s.clusters.max/8+1) && !s.links.full(s.links.max/8+1) {
			return
		}
		if len(s.hist.chunks) == 0 {
			s.styles.wait = 1024
			return
		}
		s.hist.drop()
		s.pruneImages()
	}
}

func (s *Screen) sweep() {
	styles := make([]uint32, len(s.styles.vals))
	clusters := make([]uint32, len(s.clusters.vals))
	links := make([]uint32, len(s.links.vals))
	use := func(cells []Cell) {
		for _, c := range cells {
			styles[c.style()] = 1
			if c.text&clusterBit != 0 {
				clusters[c.text&^clusterBit] = 1
			}
		}
	}
	for _, c := range s.hist.chunks {
		use(c.cells)
	}
	grids := []*grid{&s.primary, &s.alternate}
	for _, g := range grids {
		for i := range g.rows {
			use(g.rows[i].cells)
		}
		links[g.pen.link] = 1
		links[g.saved.pen.link] = 1
	}
	for i, used := range styles {
		if used != 0 {
			links[s.styles.vals[i].link] = 1
		}
	}
	s.links.keep(links)
	for i := range s.styles.vals {
		// Styles that go away may lose their link; the others keep it.
		s.styles.vals[i].link = links[s.styles.vals[i].link]
	}
	s.styles.keep(styles)
	s.clusters.keep(clusters)
	renumber := func(cells []Cell) {
		for j, c := range cells {
			if c.text&clusterBit != 0 {
				c.text = clusterBit | clusters[c.text&^clusterBit]
			}
			c.meta = c.meta&^styleMask | styles[c.style()]
			cells[j] = c
		}
	}
	for _, c := range s.hist.chunks {
		renumber(c.cells)
	}
	for _, g := range grids {
		for i := range g.rows {
			renumber(g.rows[i].cells)
		}
		g.pen.link = links[g.pen.link]
		g.saved.pen.link = links[g.saved.pen.link]
	}
	s.penOK = false
}
