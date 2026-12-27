package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChecksReadUnchangedFilesOnce(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "model.gguf")
	if err := os.WriteFile(path, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("good")))
	check := func(digest string) error {
		c := OpenChecks(root)
		defer c.Save()
		return c.File(t.Context(), path, 4, digest)
	}
	if err := check(digest); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Same size and date: only a second full read can notice.
	if err := os.WriteFile(path, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := check(digest); err != nil {
		t.Fatalf("read an unchanged file again: %v", err)
	}
	if err := check(strings.Repeat("0", 64)); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("reused a result for another pin: %v", err)
	}
	if err := Forget(root); err != nil {
		t.Fatal(err)
	}
	if err := check(digest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("trusted a forgotten result: %v", err)
	}
	if err := os.WriteFile(path, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := check(digest); err != nil {
		t.Fatal(err)
	}
	// An ordinary edit changes the date.
	if err := os.WriteFile(path, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Now(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := check(digest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("missed an edited file: %v", err)
	}
	// A damaged record must not block or vouch for anything.
	if err := os.WriteFile(filepath.Join(root, checksName), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := check(digest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("damaged record: %v", err)
	}
}

// A record that cannot be deleted must stop vouching for files all the same.
func TestForgetSurvivesUndeletableRecord(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "model.gguf")
	if err := os.WriteFile(path, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("good")))
	record := filepath.Join(root, checksName)
	files := map[string]checkedFile{"model.gguf": {Size: 4, Modified: info.ModTime().UnixNano(), SHA256: digest}}
	// A directory with content cannot be removed on any system.
	blocked := filepath.Join(record, "open")
	if err := os.MkdirAll(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Forget(root); err == nil {
		t.Fatal("deleted a blocked record")
	}
	if err := os.RemoveAll(record); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(root, record, files); err != nil {
		t.Fatal(err)
	}
	if err := OpenChecks(root).File(t.Context(), path, 4, digest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("trusted the old record: %v", err)
	}
	// A new record replaces the old one and is trusted again.
	if err := os.WriteFile(path, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	c := OpenChecks(root)
	if err := c.File(t.Context(), path, 4, digest); err != nil {
		t.Fatal(err)
	}
	c.Save()
	if len(OpenChecks(root).files) != 1 {
		t.Fatal("ignored the new record")
	}
}

func TestForgetNeverFollowsLinks(t *testing.T) {
	outside, link := t.TempDir(), filepath.Join(t.TempDir(), "voice")
	record := filepath.Join(outside, checksName)
	if err := os.WriteFile(record, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		// Windows lets every user create a junction, but not a symbolic link.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Skipf("cannot create a link: %s", out)
		}
	}
	if err := Forget(link); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("followed a link: %v", err)
	}
	if _, err := os.Stat(record); err != nil {
		t.Fatalf("deleted a file outside the installation: %v", err)
	}
}

func TestInstalledBundleKeepsNoArchive(t *testing.T) {
	for _, converted := range []bool{false, true} {
		t.Run(fmt.Sprintf("converted=%t", converted), func(t *testing.T) {
			root := t.TempDir()
			base := filepath.Join(root, "runtime")
			data := zipFixture(t, map[string]string{"bin/server.exe": "server", "bin/lib.dll": "library"})
			b := Bundle{Executable: "bin/server.exe", Archives: []Asset{{Backend: "cpu", URL: "https://example.invalid/a.zip", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data))}}}
			archive := filepath.Join(base, bundleArchive(0))
			if converted {
				// Library v0.1.0 left the archive and no record.
				for name, body := range map[string]string{"bin/server.exe": "server", "bin/lib.dll": "library", bundleArchive(0): string(data), ".backend": "cpu"} {
					file := filepath.Join(base, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				open := func(context.Context, Request) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader(string(data))), nil
				}
				// One stage was abandoned. The other name is not ours to delete.
				for _, name := range []string{"123", "keep"} {
					if err := os.MkdirAll(filepath.Join(root, stagePrefix+name, "bin"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				if err := Install(t.Context(), root, b, open, nil); err != nil {
					t.Fatal(err)
				}
				if kept, err := filepath.Glob(filepath.Join(root, stagePrefix+"*")); err != nil || len(kept) != 1 || filepath.Base(kept[0]) != stagePrefix+"keep" {
					t.Fatalf("stages after install: %v %v", kept, err)
				}
			}
			if !Resembles(base, b) {
				t.Fatal("release not recognized")
			}
			for range 2 {
				if err := Verify(t.Context(), base, b); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(archive); !os.IsNotExist(err) {
					t.Fatalf("archive still uses disk space: %v", err)
				}
			}
			other := b
			other.Archives = []Asset{b.Archives[0]}
			other.Archives[0].SHA256 = strings.Repeat("0", 64)
			if Resembles(base, other) || !errors.Is(Verify(t.Context(), base, other), ErrIntegrity) {
				t.Fatal("accepted another release")
			}
			library := filepath.Join(base, "bin", "lib.dll")
			for name, change := range map[string]func() error{
				"changed": func() error { return os.WriteFile(library, []byte("Library"), 0600) },
				"missing": func() error { return os.Remove(library) },
				"added":   func() error { return os.WriteFile(filepath.Join(base, "bin", "extra.dll"), []byte("x"), 0600) },
			} {
				if err := change(); err != nil {
					t.Fatal(err)
				}
				if name == "changed" {
					if err := os.Chtimes(library, time.Now(), time.Now().Add(time.Minute)); err != nil {
						t.Fatal(err)
					}
				}
				if err := Verify(t.Context(), base, b); !errors.Is(err, ErrIntegrity) {
					t.Fatalf("%s file accepted: %v", name, err)
				}
				_ = os.Remove(filepath.Join(base, "bin", "extra.dll"))
				if err := os.WriteFile(library, []byte("library"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := Verify(t.Context(), base, b); err != nil {
					t.Fatalf("after restoring the %s file: %v", name, err)
				}
			}
		})
	}
}
