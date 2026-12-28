//go:build linux || darwin

package managedruntime

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReleaseWithInheritedDescriptor(t *testing.T) {
	root := filepath.Join(t.TempDir(), "voice")
	f, err := lockInstallation(root)
	if err != nil {
		t.Fatal(err)
	}
	w := &worker{lockFile: f}
	fd, err := unix.Dup(int(f.Fd()))
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	defer unix.Close(fd)
	w.drain()
	next, err := lockInstallation(root)
	if err != nil {
		t.Fatal("descriptor held installation after shutdown", err)
	}
	next.Close()
}
