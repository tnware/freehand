//go:build windows

package managedruntime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNeMoPathShortensLongFoldersAndStaysTheSameFolder(t *testing.T) {
	long := filepath.Join(t.TempDir(), "an account name that is rather long", "models")
	if got := nemoPath(long); got != long {
		t.Fatalf("a folder that does not exist changed to %q", got)
	}
	if err := os.MkdirAll(long, 0700); err != nil {
		t.Fatal(err)
	}
	got := nemoPath(long)
	if got == long {
		t.Skip("this volume does not create 8.3 names")
	}
	if len(got) >= len(long) {
		t.Fatalf("path did not get shorter: %d >= %d", len(got), len(long))
	}
	want, err := os.Stat(long)
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(want, have) {
		t.Fatal("the short path names another folder")
	}
}
