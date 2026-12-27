package imagefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/timzifer/pinax/screen"
)

func TestRead(t *testing.T) {
	top := t.TempDir()
	temp, keep := filepath.Join(top, "temp"), filepath.Join(top, "keep")
	write := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	secret := write(filepath.Join(top, "secret"))
	marked := write(filepath.Join(temp, "tty-graphics-protocol-1"))
	plain := write(filepath.Join(temp, "sub", "plain"))
	kept := write(filepath.Join(keep, "tty-graphics-protocol-2"))
	links := os.Symlink(secret, filepath.Join(temp, "link")) == nil &&
		os.Symlink("sub", filepath.Join(temp, "dir")) == nil

	d := Dirs{Keep: []string{keep}, Temporary: []string{temp}}
	sep := string(filepath.Separator)
	for _, c := range []struct {
		name string
		f    screen.ImageFile
		want string // empty if it is refused
		gone bool
	}{
		{"a part", screen.ImageFile{Path: plain, Offset: 2, Size: 3, Max: 100}, "234", false},
		{"not marked", screen.ImageFile{Path: plain, Temporary: true, Max: 100}, "0123456789", false},
		{"to keep", screen.ImageFile{Path: kept, Temporary: true, Max: 100}, "0123456789", false},
		{"not asked to delete", screen.ImageFile{Path: marked, Max: 100}, "0123456789", false},
		{"too large", screen.ImageFile{Path: marked, Temporary: true, Max: 9}, "", false},
		{"temporary", screen.ImageFile{Path: marked, Temporary: true, Max: 10}, "0123456789", true},
		{"outside", screen.ImageFile{Path: secret, Max: 100}, "", false},
		{"dots", screen.ImageFile{Path: temp + sep + ".." + sep + "secret", Max: 100}, "", false},
		{"relative", screen.ImageFile{Path: "secret", Max: 100}, "", false},
		{"a directory", screen.ImageFile{Path: filepath.Join(temp, "sub"), Max: 100}, "", false},
		{"the directory itself", screen.ImageFile{Path: temp, Max: 100}, "", false},
		{"missing", screen.ImageFile{Path: filepath.Join(temp, "missing"), Max: 100}, "", false},
		{"a link out", screen.ImageFile{Path: filepath.Join(temp, "link"), Max: 100}, "", false},
	} {
		b, err := d.Read(c.f)
		if string(b) != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s: %q, %v", c.name, b, err)
		}
		if _, err := os.Stat(c.f.Path); filepath.IsAbs(c.f.Path) && c.want != "" && (err != nil) != c.gone {
			t.Errorf("%s: deleted: %v", c.name, err != nil)
		}
	}
	if links {
		if b, err := d.Read(screen.ImageFile{Path: filepath.Join(temp, "dir", "plain"), Max: 100}); err != nil {
			t.Errorf("a link within: %q, %v", b, err)
		}
	}
	if _, err := (Dirs{}).Read(screen.ImageFile{Path: plain, Max: 100}); err == nil {
		t.Error("no directories, but a file")
	}
}
