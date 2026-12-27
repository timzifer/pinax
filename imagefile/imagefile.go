// Package imagefile reads the files that programs name as the source of images,
// for screen.Options.ImageFile. The name comes from the output of the program and
// so from anyone, which is why nothing outside of chosen directories is opened.
package imagefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/timzifer/pinax/screen"
)

var (
	errOutside = errors.New("imagefile: not in a directory for images")
	errKind    = errors.New("imagefile: not a regular file")
	errLarge   = errors.New("imagefile: file too large")
)

// Dirs are the directories to read from, with all that is in them.
type Dirs struct {
	// Keep are directories in which files stay.
	Keep []string
	// Temporary are directories for temporary files, such as os.TempDir(). A file
	// there is deleted after reading if the program asks for it and its path
	// contains "tty-graphics-protocol", as the kitty graphics protocol says.
	Temporary []string
}

// Read reads a file. It follows links only within the directory, opens regular
// files only, and does not wait for any.
func (d Dirs) Read(f screen.ImageFile) ([]byte, error) {
	for i, dirs := range [][]string{d.Keep, d.Temporary} {
		for _, dir := range dirs {
			if name, ok := inside(dir, f.Path); ok {
				return read(dir, name, f, i == 1)
			}
		}
	}
	return nil, errOutside
}

// inside returns the path of a file from dir on. It looks at names only, but
// knows dir also by its real name, as programs do.
func inside(dir, path string) (string, bool) {
	if dir == "" || !filepath.IsAbs(path) {
		return "", false
	}
	names := []string{dir}
	if abs, err := filepath.Abs(dir); err == nil {
		names = append(names, abs)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		names = append(names, real)
	}
	for _, dir := range names {
		if name, err := filepath.Rel(dir, path); err == nil && name != "." && filepath.IsLocal(name) {
			return name, true
		}
	}
	return "", false
}

func read(dir, name string, f screen.ImageFile, temporary bool) ([]byte, error) {
	// A Root does not leave its directory, even if links change meanwhile.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Opening some devices does something already, so look first. What is opened
	// is looked at again.
	if info, err := root.Stat(name); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errKind
	}
	file, err := root.OpenFile(name, os.O_RDONLY|nonblock, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errKind
	}
	if f.Offset > 0 {
		if _, err := file.Seek(f.Offset, io.SeekStart); err != nil {
			return nil, err
		}
	}
	size := int64(f.Max) + 1
	if f.Size > 0 {
		size = min(size, f.Size)
	}
	b, err := io.ReadAll(io.LimitReader(file, size))
	if err != nil {
		return nil, err
	}
	if len(b) > f.Max {
		return nil, errLarge
	}
	if temporary && f.Temporary && strings.Contains(f.Path, "tty-graphics-protocol") {
		file.Close() // Windows deletes no open files
		root.Remove(name)
	}
	return b, nil
}
