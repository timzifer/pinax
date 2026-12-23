// Package golden compares pictures with files that somebody has looked at.
package golden

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
)

// tolerance is the difference of a channel that does not count, as processors
// round floats differently.
const tolerance = 2

// Picture compares got with a PNG file. If they differ, it keeps got in the
// directory for temporary files, and the error says where. With update it
// writes the file instead, unless that shows the same already.
func Picture(file string, got *image.RGBA, update bool) error {
	err := compare(file, got)
	if err == nil {
		return nil
	}
	if update {
		return write(file, got)
	}
	if os.IsNotExist(err) {
		return err
	}
	out := filepath.Join(os.TempDir(), "pinax-"+filepath.Base(file))
	if e := write(out, got); e != nil {
		return fmt.Errorf("%s: %w (and the picture could not be kept: %w)", file, err, e)
	}
	return fmt.Errorf("%s: %w, see %s", file, err, out)
}

func write(file string, img *image.RGBA) error {
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img); err != nil {
		return err
	}
	return os.WriteFile(file, b.Bytes(), 0o644)
}

func compare(file string, got *image.RGBA) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		return err
	}
	if want.Bounds() != got.Bounds() {
		return fmt.Errorf("the picture is %v, want %v", got.Bounds().Size(), want.Bounds().Size())
	}
	bad, worst := 0, 0
	for y := range got.Rect.Dy() {
		for x := range got.Rect.Dx() {
			r, g, b, _ := want.At(x, y).RGBA()
			p := got.Pix[got.PixOffset(x, y):]
			d := 0
			for i, w := range []uint32{r, g, b} {
				e := int(w>>8) - int(p[i])
				d = max(d, e, -e)
			}
			if d > tolerance {
				bad++
			}
			worst = max(worst, d)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d pixels differ by up to %d", bad, worst)
	}
	return nil
}
