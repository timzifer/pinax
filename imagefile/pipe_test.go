//go:build unix && !aix && !solaris

package imagefile

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/timzifer/pinax/screen"
)

// A pipe that nobody writes to must not stop the terminal.
func TestPipe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip(err)
	}
	if _, err := (Dirs{Keep: []string{dir}}).Read(screen.ImageFile{Path: path, Max: 10}); err == nil {
		t.Error("read a pipe")
	}
}
