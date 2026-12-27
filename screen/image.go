package screen

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/timzifer/pinax/policy"
)

// An Image is a picture that the program has sent with the kitty graphics
// protocol. It never changes.
type Image struct {
	id, number uint32
	w, h       int
	pix        []byte // RGBA, premultiplied
	sum        [sha256.Size]byte
}

// Size returns the size in pixels.
func (m *Image) Size() (w, h int) { return m.w, m.h }

// RGBA returns the pixels, which must not be changed.
func (m *Image) RGBA() *image.RGBA {
	return &image.RGBA{Pix: m.pix, Stride: 4 * m.w, Rect: image.Rect(0, 0, m.w, m.h)}
}

func newImage(w, h int, pix []byte) *Image {
	sum := sha256.New()
	sum.Write(binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, uint32(w)), uint32(h)))
	sum.Write(pix)
	m := &Image{w: w, h: h, pix: pix}
	sum.Sum(m.sum[:0])
	return m
}

// An ImageFile is a file that the program names as the source of an image.
type ImageFile struct {
	// Path is what the program has sent. It can be anything.
	Path string
	// Temporary is set if the program wants the file deleted after reading. Do so
	// only in a directory for temporary files, and if the path contains
	// "tty-graphics-protocol".
	Temporary bool
	// Offset and Size are the part to read; a Size of 0 means up to the end.
	Offset, Size int64
	// Max is the most that is of use. More is refused.
	Max int
}

const (
	// maxImageSide bounds the sides of an image in pixels, as in kitty, and those
	// of a placement in cells.
	maxImageSide = 10000
	// maxPath is the longest path of a file.
	maxPath = 4096
	// maxCellSide bounds the size of a cell with which images work.
	maxCellSide = 1 << 16
	// firstImageID is where the ids start that are given to images with a number
	// only.
	firstImageID = 1 << 31
)

// A placement shows an image, or a part of it.
type placement struct {
	img *Image
	id  uint32
	// virtual placements are shown where cells with placeholders are.
	virtual bool
	// row and col are the cell at its top left corner. The row is counted as in
	// Rows on the primary screen, and from the top on the alternate one.
	row, col int
	cell     image.Point     // the size of a cell when it was placed
	src      image.Rectangle // in pixels of the image
	dst      image.Rectangle // in pixels of the screen, from the cell on
	cols     int             // that it covers, and rows from top to bottom-1:
	top      int             // what is above or below was cut by the margins
	bottom   int
	z        int32
}

// imageError is what a program gets to know. Snapshots hold it, so its text must
// not come from there.
type imageError uint8

const (
	imageOK imageError = iota
	imageInvalid
	imageMissing
	imageShort
	imageTooLarge
	imageDamaged
	imageUnreadable
	imageUnsupported
	numImageErrors
)

var imageErrors = [numImageErrors]string{
	"OK", "EINVAL:invalid command", "ENOENT:no such image", "ENODATA:not enough data", "EFBIG:image too large",
	"EBADPNG:damaged image", "EBADF:failed to read image file", "ENOTSUP:not supported",
}

// imageKeys are the keys of a command: a to z, then A to Z. Letters as values are
// kept as their code, and negative numbers in two's complement.
type imageKeys struct {
	set uint64
	val [52]uint32
}

func keyIndex(c byte) int {
	switch {
	case c >= 'a' && c <= 'z':
		return int(c - 'a')
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 26
	}
	return -1
}

func (k *imageKeys) has(c byte) bool   { return k.set>>keyIndex(c)&1 != 0 }
func (k *imageKeys) get(c byte) uint32 { return k.val[keyIndex(c)] }

// or returns the value of a key, or def if it is not there.
func (k *imageKeys) or(c byte, def uint32) uint32 {
	if k.has(c) {
		return k.get(c)
	}
	return def
}

func parseImageKeys(b []byte) (k imageKeys, ok bool) {
	if len(b) == 0 {
		return k, true
	}
	for part := range bytes.SplitSeq(b, []byte{','}) {
		if len(part) < 3 || part[1] != '=' {
			return k, false
		}
		i := keyIndex(part[0])
		if i < 0 {
			return k, false
		}
		v := string(part[2:])
		var n uint32
		switch part[0] {
		case 'a', 't', 'o', 'd':
			if len(v) != 1 || keyIndex(v[0]) < 0 {
				return k, false
			}
			n = uint32(v[0])
			// kitty and Ghostty do not answer a command they cannot read.
			if known, ok := map[byte]string{'a': "tTqpdfac", 't': "dfts", 'o': "z"}[part[0]]; ok && !strings.Contains(known, v) {
				return k, false
			}
		case 'z', 'H', 'V':
			s, err := strconv.ParseInt(v, 10, 32)
			if err != nil {
				return k, false
			}
			n = uint32(int32(s))
		default:
			u, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return k, false
			}
			n = uint32(u)
		}
		k.set |= 1 << i
		k.val[i] = n
	}
	return k, true
}

// upload is an image that comes in several commands.
type upload struct {
	keys imageKeys
	data []byte
	err  imageError
}

// graphics carries out a command of the kitty graphics protocol, without the G at
// its start.
func (s *Screen) graphics(b []byte) {
	if w, h := s.opt.CellWidth, s.opt.CellHeight; w <= 0 || h <= 0 || w > maxCellSide || h > maxCellSide {
		return
	}
	control, payload, _ := bytes.Cut(b, []byte{';'})
	k, ok := parseImageKeys(control)
	if u := s.upload; u != nil {
		if ok && u.goesOn(&k) {
			if k.has('q') {
				u.keys.set |= 1 << keyIndex('q')
				u.keys.val[keyIndex('q')] = k.get('q')
			}
			s.receive(u, payload)
			if k.get('m') == 0 {
				s.upload = nil
				s.received(u)
			}
			return
		}
		s.upload = nil
	}
	if !s.allow(policy.Image, control) || !ok {
		return
	}
	switch k.or('a', 't') {
	case 't', 'T', 'q':
		u := &upload{keys: k}
		if k.has('i') && k.has('I') {
			u.err = imageInvalid
		}
		s.receive(u, payload)
		if k.get('m') != 0 {
			s.upload = u
			return
		}
		s.received(u)
	case 'p':
		img := s.g.image(k.get('i'), k.get('I'))
		err := imageMissing
		if k.has('i') && k.has('I') {
			err = imageInvalid
		} else if img != nil {
			err = s.place(img, &k)
		}
		s.imageReply(&k, img, err)
	case 'd':
		s.deleteImages(&k)
	case 'a': // to control an animation, which has no answer
	default:
		s.imageReply(&k, nil, imageUnsupported)
	}
}

// goesOn reports whether a command holds the next part of the upload.
func (u *upload) goesOn(k *imageKeys) bool {
	if !k.has('m') || k.has('a') && k.get('a') != u.keys.or('a', 't') {
		return false
	}
	other := k.set
	for _, c := range []byte("amqipI") {
		other &^= 1 << keyIndex(c)
	}
	return other == 0
}

func (s *Screen) receive(u *upload, payload []byte) {
	if u.err != imageOK {
		return
	}
	payload = bytes.TrimRight(payload, "=")
	limit := s.opt.Budgets.ImageBytes
	if u.keys.or('t', 'd') != 'd' {
		limit = maxPath
	}
	n := base64.RawStdEncoding.DecodedLen(len(payload))
	if n > limit-len(u.data) {
		u.data, u.err = nil, imageTooLarge
		return
	}
	at := len(u.data)
	u.data = slices.Grow(u.data, n)[:at+n]
	n, err := base64.RawStdEncoding.Decode(u.data[at:], payload)
	u.data = u.data[:at+n]
	if err != nil {
		u.data, u.err = nil, imageInvalid
	}
}

// received is called with the last part.
func (s *Screen) received(u *upload) {
	k := &u.keys
	var img *Image
	err := u.err
	if err == imageOK {
		img, err = s.decodeImage(k, u.data)
	}
	if err == imageOK && k.or('a', 't') != 'q' {
		img.id, img.number = k.get('i'), k.get('I')
		if img.number != 0 && img.id == 0 {
			img.id = s.freeImageID()
		}
		s.addImage(img)
		if k.get('a') == 'T' {
			err = s.place(img, k)
		}
		s.g.tidy()
	}
	s.imageReply(k, img, err)
}

// imageReply answers a command. It sends nothing but numbers and fixed texts.
func (s *Screen) imageReply(k *imageKeys, img *Image, err imageError) {
	id, number := k.get('i'), k.get('I')
	if id == 0 && number == 0 || k.get('q') >= 2 || k.get('q') == 1 && err == imageOK {
		return
	}
	if id == 0 && img != nil {
		id = img.id
	}
	var parts []string
	for _, v := range []struct {
		name  string
		value uint32
	}{{"i=", id}, {"I=", number}, {"p=", k.get('p')}} {
		if v.value != 0 {
			parts = append(parts, v.name+strconv.FormatUint(uint64(v.value), 10))
		}
	}
	s.query("\x1b_G" + strings.Join(parts, ",") + ";" + imageErrors[err] + "\x1b\\")
}

// decodeImage makes an image of the data of a command. It allocates no more than
// the budget allows, whatever the data says.
func (s *Screen) decodeImage(k *imageKeys, data []byte) (*Image, imageError) {
	most := s.opt.Budgets.ImageBytes
	fits := func(w, h int) imageError {
		if w < 1 || h < 1 {
			return imageInvalid
		}
		if w > maxImageSide || h > maxImageSide || w*h > most/4 {
			return imageTooLarge
		}
		return imageOK
	}
	format := k.get('f')
	if format == 0 {
		format = 32
	}
	w, h, want := 0, 0, most
	switch format {
	case 24, 32:
		w, h = int(min(k.get('s'), math.MaxInt32)), int(min(k.get('v'), math.MaxInt32))
		if err := fits(w, h); err != imageOK {
			return nil, err
		}
		want = w * h * int(format/8)
	case 100:
	default:
		return nil, imageUnsupported
	}

	switch k.or('t', 'd') {
	case 'd':
	case 'f', 't':
		var ok bool
		if data, ok = s.readImage(k, string(data)); !ok {
			return nil, imageUnreadable
		}
	default:
		return nil, imageUnreadable
	}
	switch k.or('o', 0) {
	case 0:
	case 'z':
		z, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, imageInvalid
		}
		if data, err = io.ReadAll(io.LimitReader(z, int64(want)+1)); err != nil && len(data) < want {
			return nil, imageInvalid
		}
		if len(data) > want {
			if format == 100 { // beyond the budget
				return nil, imageTooLarge
			}
			return nil, imageInvalid
		}
	default:
		return nil, imageInvalid
	}

	if format == 100 {
		c, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, imageDamaged
		}
		if err := fits(c.Width, c.Height); err != imageOK {
			return nil, err
		}
		p, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, imageDamaged
		}
		out := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
		draw.Draw(out, out.Rect, p, p.Bounds().Min, draw.Src)
		return newImage(c.Width, c.Height, out.Pix), imageOK
	}
	if len(data) < want {
		return nil, imageShort
	}
	// kitty lets a few bytes too many pass, Ghostty none. A file may go on.
	if len(data) > want+10 && k.or('t', 'd') == 'd' {
		return nil, imageTooLarge
	}
	pix := make([]byte, 4*w*h)
	if format == 24 {
		for i := range w * h {
			p, q := pix[4*i:4*i+4], data[3*i:3*i+3]
			p[0], p[1], p[2], p[3] = q[0], q[1], q[2], 255
		}
		return newImage(w, h, pix), imageOK
	}
	for i := 0; i < len(pix); i += 4 {
		p, q := pix[i:i+4], data[i:i+4]
		a := uint32(q[3])
		for j := range 3 {
			p[j] = uint8((uint32(q[j])*a + 127) / 255)
		}
		p[3] = q[3]
	}
	return newImage(w, h, pix), imageOK
}

// readImage asks the host for a file. All that goes wrong looks the same to the
// program, as it could look around in the file system otherwise.
func (s *Screen) readImage(k *imageKeys, path string) ([]byte, bool) {
	if path == "" || strings.IndexByte(path, 0) >= 0 || !s.allow(policy.ImageFile, []byte(path)) || s.opt.ImageFile == nil {
		return nil, false
	}
	most := s.opt.Budgets.ImageBytes
	b, err := s.opt.ImageFile(ImageFile{
		Path: path, Temporary: k.get('t') == 't', Offset: int64(k.get('O')), Size: int64(k.get('S')), Max: most,
	})
	return b, err == nil && len(b) <= most
}

// image returns the image with an id, or the newest one with a number.
func (g *grid) image(id, number uint32) *Image {
	for _, m := range slices.Backward(g.images) {
		if id != 0 && m.id == id || id == 0 && number != 0 && m.number == number {
			return m
		}
	}
	return nil
}

func (s *Screen) freeImageID() uint32 {
	for {
		id := firstImageID + s.imageID
		s.imageID = (s.imageID + 1) % (firstImageID - 1)
		if s.g.image(id, 0) == nil {
			return id
		}
	}
}

// addImage stores an image, in place of one with the same id. If there is no
// room, the oldest images go, but first those that nothing shows.
func (s *Screen) addImage(img *Image) {
	if old := s.g.image(img.id, 0); old != nil {
		s.g.dropImage(old)
	}
	other := &s.primary
	if s.g == other {
		other = &s.alternate
	}
	for {
		used, count := len(img.pix), 1
		for _, g := range []*grid{other, s.g} {
			count += len(g.images)
			for _, m := range g.images {
				used += len(m.pix)
			}
		}
		if used <= s.opt.Budgets.ImageBytes && count <= s.opt.Budgets.Images {
			break
		}
		s.evictImage(other)
	}
	s.g.images = append(s.g.images, img)
	s.damageAll()
}

func (s *Screen) evictImage(other *grid) {
	for _, g := range []*grid{other, s.g} {
		for _, m := range g.images {
			if !g.shows(m) {
				g.dropImage(m)
				return
			}
		}
	}
	for _, g := range []*grid{other, s.g} {
		if len(g.images) > 0 {
			g.dropImage(g.images[0])
			return
		}
	}
}

// shows reports whether an image has a placement.
func (g *grid) shows(m *Image) bool {
	return slices.ContainsFunc(g.places, func(p placement) bool { return p.img == m })
}

func (g *grid) dropImage(m *Image) {
	g.images = slices.DeleteFunc(g.images, func(o *Image) bool { return o == m })
	g.places = slices.DeleteFunc(g.places, func(p placement) bool { return p.img == m })
}

// tidy drops images that can never be seen again: they have no id, and nothing
// shows them.
func (g *grid) tidy() {
	g.images = slices.DeleteFunc(g.images, func(m *Image) bool { return m.id == 0 && !g.shows(m) })
}

// unplace removes placements.
func (g *grid) unplace(which func(*placement) bool) {
	if len(g.places) == 0 {
		return
	}
	n := len(g.places)
	g.places = slices.DeleteFunc(g.places, func(p placement) bool { return which(&p) })
	if len(g.places) < n {
		g.tidy()
	}
}

// rowBase is the number of the first row on the screen, as placements count.
func (s *Screen) rowBase(g *grid) int {
	if g == &s.primary {
		return s.hist.end()
	}
	return 0
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

// place shows an image at the cursor and moves the cursor behind it, as kitty
// does.
func (s *Screen) place(img *Image, k *imageKeys) imageError {
	if k.get('P') != 0 || k.get('Q') != 0 {
		return imageUnsupported
	}
	g := s.g
	cw, ch := s.opt.CellWidth, s.opt.CellHeight
	p := placement{img: img, cell: image.Pt(cw, ch), z: int32(k.get('z')), virtual: k.get('U') != 0}
	if img.id != 0 {
		p.id = k.get('p')
	}

	x, y := int(min(k.get('x'), uint32(img.w))), int(min(k.get('y'), uint32(img.h)))
	sw, sh := img.w-x, img.h-y
	if w := k.get('w'); w != 0 {
		sw = int(min(w, uint32(sw)))
	}
	if h := k.get('h'); h != 0 {
		sh = int(min(h, uint32(sh)))
	}
	p.src = image.Rect(x, y, x+sw, y+sh)
	nothing := sw == 0 || sh == 0 // the part is outside of the image, which is no error

	cols, rows := k.get('c'), k.get('r')
	if cols > maxImageSide || rows > maxImageSide {
		return imageInvalid
	}
	dx, dy := int(min(k.get('X'), uint32(cw-1))), int(min(k.get('Y'), uint32(ch-1)))
	if p.virtual {
		dx, dy = 0, 0
	}
	right, bottom := int64(dx+sw), int64(dy+sh)
	if cols != 0 {
		right = int64(cols) * int64(cw)
	}
	if rows != 0 {
		bottom = int64(rows) * int64(ch)
	}
	switch { // the other side follows from the shape
	case nothing:
	case cols != 0 && rows == 0:
		bottom = int64(dy) + max((right-int64(dx))*int64(sh)/int64(sw), 1)
	case rows != 0 && cols == 0:
		right = int64(dx) + max((bottom-int64(dy))*int64(sw)/int64(sh), 1)
	}
	if right > maxImageSide*int64(cw) || bottom > maxImageSide*int64(ch) {
		return imageInvalid
	}
	p.dst = image.Rect(dx, dy, int(right), int(bottom))
	p.cols, p.bottom = ceilDiv(p.dst.Max.X, cw), ceilDiv(p.dst.Max.Y, ch)

	if p.id != 0 {
		g.places = slices.DeleteFunc(g.places, func(o placement) bool { return o.img == img && o.id == p.id })
	}
	if len(g.places) >= s.opt.Budgets.Placements && !nothing {
		g.places = slices.Delete(g.places, 0, 1)
	}
	s.damageAll()
	if p.virtual {
		if !nothing {
			g.places = append(g.places, p)
		}
		return imageOK
	}

	// First there has to be room.
	still := k.get('C') == 1
	saves := s.top == 0 && s.left == 0 && s.right == s.cols-1 && g == &s.primary
	at := g.y
	if !still && at <= s.bottom {
		for more := at + p.bottom - 1 - s.bottom; more > 0; {
			n := min(more, s.bottom-s.top+1)
			s.scroll(s.top, s.bottom, n, s.left == 0 && s.right == s.cols-1)
			more, at = more-n, at-n
		}
	}
	if !saves && at < s.top && g.y >= s.top {
		p.top = s.top - at
	}
	p.row, p.col = s.rowBase(g)+at, g.x
	if !nothing {
		g.places = append(g.places, p)
	}
	s.pruneImages()
	if still {
		return imageOK
	}
	g.pending = false
	g.y = min(at+max(p.bottom, 1)-1, s.rows-1)
	if g.x += p.cols; g.x >= s.cols {
		g.x = 0
		s.index()
	}
	return imageOK
}

// deleteImages is the command to delete placements, and with a capital letter
// also the images that then nothing shows.
func (s *Screen) deleteImages(k *imageKeys) {
	g := s.g
	base := s.rowBase(g)
	how := byte(k.or('d', 'a'))
	free := how < 'a'
	how |= 0x20
	x, y := int(min(k.get('x'), MaxSize+1))-1, int(min(k.get('y'), MaxSize+1))-1
	z := int32(k.get('z'))
	if how == 'c' {
		x, y = g.x, g.y
	}
	rows := func(p *placement) bool { return y >= p.row-base+p.top && y < p.row-base+p.bottom }
	cols := func(p *placement) bool { return x >= p.col && x < p.col+p.cols }

	var img func(*Image) bool // for the commands that name images
	var place func(*placement) bool
	switch how {
	case 'a':
		place = func(p *placement) bool { return s.onScreen(g, p) }
	case 'i', 'n':
		m := g.image(k.get('i'), 0)
		if how == 'n' {
			m = g.image(0, k.get('I'))
		}
		if m == nil {
			return
		}
		img = func(o *Image) bool { return o == m }
		place = func(p *placement) bool { return p.img == m && (k.get('p') == 0 || p.id == k.get('p')) }
	case 'r':
		img = func(m *Image) bool { return m.id != 0 && m.id >= k.get('x') && m.id <= k.get('y') }
		place = func(p *placement) bool { return img(p.img) }
	case 'c', 'p':
		place = func(p *placement) bool { return !p.virtual && rows(p) && cols(p) }
	case 'q':
		place = func(p *placement) bool { return !p.virtual && rows(p) && cols(p) && p.z == z }
	case 'x':
		place = func(p *placement) bool { return s.onScreen(g, p) && cols(p) }
	case 'y':
		place = func(p *placement) bool { return !p.virtual && rows(p) }
	case 'z':
		place = func(p *placement) bool { return !p.virtual && p.z == z }
	default:
		return
	}
	had := map[*Image]bool{}
	if free {
		for _, m := range g.images {
			had[m] = img != nil && img(m)
		}
		for i := range g.places {
			if p := &g.places[i]; place(p) {
				had[p.img] = true
			}
		}
	}
	g.unplace(place)
	if free {
		g.images = slices.DeleteFunc(g.images, func(m *Image) bool { return had[m] && !g.shows(m) })
	}
	s.damageAll()
}

// onScreen reports whether a placement is on the screen, and not only in the
// scrollback or in placeholders.
func (s *Screen) onScreen(g *grid, p *placement) bool {
	y := p.row - s.rowBase(g)
	return !p.virtual && y+p.bottom > 0 && y+p.top < len(g.rows)
}

// eraseImages removes what is on the screen, as clearing it does, and all images
// that nothing shows then. kitty and Ghostty forget even those that nothing has
// shown yet.
func (s *Screen) eraseImages() {
	s.g.unplace(func(p *placement) bool { return s.onScreen(s.g, p) })
	s.g.images = slices.DeleteFunc(s.g.images, func(m *Image) bool { return !s.g.shows(m) })
}

// pruneImages removes placements whose rows the scrollback has dropped.
func (s *Screen) pruneImages() {
	if len(s.primary.places) == 0 || s.pruned == s.hist.base {
		return
	}
	s.pruned = s.hist.base
	s.primary.unplace(func(p *placement) bool { return !p.virtual && p.row+p.bottom <= s.hist.base })
}

// covered reports whether an image is in row y of the screen.
func (s *Screen) covered(g *grid, y int) bool {
	base := s.rowBase(g)
	for i := range g.places {
		if p := &g.places[i]; !p.virtual && y >= p.row-base+p.top && y < p.row-base+p.bottom {
			return true
		}
	}
	return false
}

// scrollImages moves placements with rows top to bottom. With saved, the rows are
// about to go to the scrollback, and so do the placements by themselves. As in
// kitty, those that are not inside of the margins stay where they are.
func (s *Screen) scrollImages(top, bottom, n int, saved bool) {
	g := s.g
	base := s.rowBase(g)
	last := bottom == s.rows-1 // what is below the screen moves too
	gone := false
	for i := range g.places {
		p := &g.places[i]
		if p.virtual {
			continue
		}
		y := p.row - base
		above := last || y+p.bottom-1 <= bottom
		if saved {
			if !above {
				p.row += n
			}
			continue
		}
		if !above || y+p.top < top || (s.left > 0 || s.right < s.cols-1) && (p.col < s.left || p.col+p.cols-1 > s.right) {
			continue
		}
		p.row -= n
		y -= n
		p.top = max(p.top, top-y)
		if !last {
			p.bottom = min(p.bottom, bottom+1-y)
		}
		gone = gone || p.top >= p.bottom || y+p.top >= s.rows
	}
	if gone {
		g.unplace(func(p *placement) bool {
			return !p.virtual && (p.top >= p.bottom || p.row-base+p.top >= s.rows)
		})
	}
}

// An ImagePart is the part of an image in one row of the screen.
type ImagePart struct {
	Image *Image
	// Src is the part of the image to show, and Dst where it goes. Dst is in
	// pixels, with Cell as the size of a cell, from the left end of the row and
	// its top. It covers other rows too.
	Src, Dst image.Rectangle
	Cell     image.Point
	// From and To are the columns to draw in: From to To-1.
	From, To int
	// Z tells the order. Below 0 the image is behind the text, and below
	// DeepImage also behind backgrounds other than the default one.
	Z int32
}

// DeepImage is the lowest Z of an image in front of backgrounds.
const DeepImage = math.MinInt32 / 2

// AppendImages appends the parts of images in a row, counted as in Rows, in the
// order to draw them.
func (s *Screen) AppendImages(b []ImagePart, row int) []ImagePart {
	g := s.g
	if len(g.places) == 0 {
		return b
	}
	from := len(b)
	line := row
	row += s.rowBase(g) - s.hist.end()
	virtual := false
	for i := range g.places {
		p := &g.places[i]
		virtual = virtual || p.virtual
		k := row - p.row
		if p.virtual || k < p.top || k >= p.bottom || p.col >= s.cols {
			continue
		}
		b = append(b, ImagePart{
			Image: p.img, Src: p.src, Dst: p.dst.Add(image.Pt(p.col*p.cell.X, -k*p.cell.Y)), Cell: p.cell,
			From: p.col, To: min(p.col+p.cols, s.cols), Z: p.z,
		})
	}
	if virtual {
		b = s.placeholders(b, line)
	}
	slices.SortStableFunc(b[from:], func(p, q ImagePart) int {
		return cmp.Or(cmp.Compare(p.Z, q.Z), cmp.Compare(p.Image.id, q.Image.id))
	})
	return b
}

// Placeholder is the character that stands for a piece of an image in the kitty
// graphics protocol. It is never drawn itself.
const Placeholder = '\U0010EEEE'

// piece is what a placeholder stands for.
type piece struct {
	image, place uint32
	row, col     int
	ok           bool
}

// placeholders appends the parts of images that the placeholders in a row show.
func (s *Screen) placeholders(b []ImagePart, line int) []ImagePart {
	cells, _ := s.Line(line)
	var last piece
	var buf [64]byte
	open := false // whether the last part can grow
	for x, c := range cells {
		var now piece
		if c.text == uint32(Placeholder) || c.text&clusterBit != 0 {
			now = s.piece(s.AppendText(buf[:0], c), s.Style(c), last)
		}
		joins := open && now.ok && now.image == last.image && now.place == last.place && now.row == last.row && now.col == last.col+1
		last = now
		if joins {
			b[len(b)-1].To = x + 1
			continue
		}
		open = false
		if !now.ok {
			continue
		}
		for i := range s.g.places {
			p := &s.g.places[i]
			if !p.virtual || p.img.id != now.image || now.place != 0 && p.id != now.place {
				continue
			}
			if now.row < p.bottom && now.col < p.cols {
				b = append(b, ImagePart{
					Image: p.img, Src: p.src, Dst: p.inside().Add(image.Pt((x-now.col)*p.cell.X, -now.row*p.cell.Y)),
					Cell: p.cell, From: x, To: x + 1, Z: -1,
				})
				open = true
			}
			break
		}
	}
	return b
}

// inside returns the largest place for the image in the middle of a virtual
// placement that keeps its shape.
func (p *placement) inside() image.Rectangle {
	w, h := int64(p.cols*p.cell.X), int64(p.bottom*p.cell.Y)
	sw, sh := int64(p.src.Dx()), int64(p.src.Dy())
	iw, ih := w, h
	if sw*h > sh*w {
		ih = max(sh*w/sw, 1)
	} else {
		iw = max(sw*h/sh, 1)
	}
	x, y := (w-iw)/2, (h-ih)/2
	return image.Rect(int(x), int(y), int(x+iw), int(y+ih))
}

// piece reads a placeholder: the colour of the text is the id of the image, the
// one of the underline that of the placement, and marks above are the row, the
// column and the highest byte of the id. What is missing goes on from the cell
// before.
func (s *Screen) piece(text []byte, st Style, last piece) (p piece) {
	r, n := utf8.DecodeRune(text)
	if r != Placeholder {
		return p
	}
	var nums [3]int
	have := 0
	for _, r := range string(text[n:]) {
		i, ok := slices.BinarySearch(diacritics[:], r)
		if !ok || have == len(nums) {
			break
		}
		nums[have] = i
		have++
	}
	id := func(c Color) uint32 {
		if i, ok := c.Palette(); ok {
			return uint32(i)
		}
		return uint32(c) & 0xFFFFFF
	}
	p = piece{image: id(st.Fg), place: id(st.UnderlineColor), row: nums[0], col: nums[1], ok: true}
	high := uint32(nums[2])
	follows := last.ok && last.image&0xFFFFFF == p.image && last.place == p.place
	if follows && (have == 0 || last.row == p.row && (have == 1 || have == 2 && last.col+1 == p.col)) {
		p.row, p.col, high = last.row, last.col+1, last.image>>24
	}
	p.image |= high << 24
	return p
}

// images writes the images and placements of one of the two screens.
func (e *encoder) images(g *grid) {
	e.num(len(g.images))
	for _, m := range g.images {
		e.uint32(m.id, m.number)
		e.num(m.w, m.h)
		e.b = append(e.b, m.pix...)
	}
	e.num(len(g.places))
	for _, p := range g.places {
		e.num(slices.Index(g.images, p.img))
		e.uint32(p.id)
		e.flag(p.virtual)
		e.int(p.row)
		e.num(p.col, p.cell.X, p.cell.Y, p.src.Min.X, p.src.Min.Y, p.src.Max.X, p.src.Max.Y)
		e.num(p.dst.Min.X, p.dst.Min.Y, p.dst.Max.X, p.dst.Max.Y, p.cols, p.top, p.bottom)
		e.int(int(p.z))
	}
}

func (e *encoder) uint32(vs ...uint32) {
	for _, v := range vs {
		e.b = binary.AppendUvarint(e.b, uint64(v))
	}
}

func (e *encoder) int(v int) { e.b = binary.AppendVarint(e.b, int64(v)) }

func (e *encoder) upload(u *upload) {
	e.flag(u != nil)
	if u == nil {
		return
	}
	e.b = binary.AppendUvarint(e.b, u.keys.set)
	for i, v := range u.keys.val {
		if u.keys.set>>i&1 != 0 {
			e.uint32(v)
		}
	}
	e.num(int(u.err))
	e.bytes(u.data)
}

func (d *decoder) uint32() uint32 {
	v, n := binary.Uvarint(d.b)
	if n <= 0 || v > math.MaxUint32 {
		d.fail()
		return 0
	}
	d.b = d.b[n:]
	return uint32(v)
}

// int reads a number from lo to hi.
func (d *decoder) int(lo, hi int) int {
	v, n := binary.Varint(d.b)
	if n <= 0 || v < int64(lo) || v > int64(hi) {
		d.fail()
		return 0
	}
	d.b = d.b[n:]
	return int(v)
}

func (d *decoder) images(s *Screen, g *grid, used *int) {
	u := s.opt.Budgets
	ids := map[uint32]bool{0: true}
	for range d.num(u.Images) {
		id, number, w, h := d.uint32(), d.uint32(), d.num(maxImageSide), d.num(maxImageSide)
		d.must(w > 0 && h > 0 && (id == 0 || !ids[id]) && w*h <= (u.ImageBytes-*used)/4 && 4*w*h <= len(d.b))
		if d.err != nil {
			return
		}
		ids[id] = true
		*used += 4 * w * h
		pix := bytes.Clone(d.b[:4*w*h])
		d.b = d.b[4*w*h:]
		for i := 0; i < len(pix); i += 4 {
			if a := pix[i+3]; pix[i] > a || pix[i+1] > a || pix[i+2] > a {
				d.fail()
				return
			}
		}
		m := newImage(w, h, pix)
		m.id, m.number = id, number
		g.images = append(g.images, m)
	}
	for range d.num(u.Placements) {
		if len(g.images) == 0 || d.err != nil {
			d.fail()
			return
		}
		p := placement{img: g.images[d.num(len(g.images)-1)], id: d.uint32(), virtual: d.flag()}
		p.row, p.col = d.int(-maxImageSide, s.rowBase(g)+s.rows-1), d.num(MaxSize)
		p.cell = image.Pt(d.num(maxCellSide), d.num(maxCellSide))
		p.src = image.Rectangle{Min: image.Pt(d.num(p.img.w), d.num(p.img.h)), Max: image.Pt(d.num(p.img.w), d.num(p.img.h))}
		most := maxImageSide * maxCellSide
		p.dst = image.Rectangle{Min: image.Pt(d.num(most), d.num(most)), Max: image.Pt(d.num(most), d.num(most))}
		p.cols, p.top, p.bottom, p.z = d.num(maxImageSide), d.num(maxImageSide), d.num(maxImageSide), int32(d.int(math.MinInt32, math.MaxInt32))
		d.must(p.cell.X > 0 && p.cell.Y > 0 && !p.src.Empty() && !p.dst.Empty() && p.top < p.bottom && p.cols > 0)
		if d.err != nil {
			return
		}
		d.must(p.cols == ceilDiv(p.dst.Max.X, p.cell.X) && p.bottom <= ceilDiv(p.dst.Max.Y, p.cell.Y))
		g.places = append(g.places, p)
	}
}

func (d *decoder) upload(s *Screen) {
	if !d.flag() {
		return
	}
	u := &upload{}
	set, n := binary.Uvarint(d.b)
	if n <= 0 || set >= 1<<len(u.keys.val) {
		d.fail()
		return
	}
	d.b = d.b[n:]
	u.keys.set = set
	for ; set != 0; set &= set - 1 {
		u.keys.val[bits.TrailingZeros64(set)] = d.uint32()
	}
	u.err = imageError(d.num(int(numImageErrors) - 1))
	u.data = bytes.Clone(d.bytes(max(s.opt.Budgets.ImageBytes, maxPath)))
	switch u.keys.or('a', 't') {
	case 't', 'T', 'q':
	default:
		d.fail()
	}
	s.upload = u
}
