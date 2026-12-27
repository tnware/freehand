package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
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
				if err := Install(t.Context(), root, b, open, nil); err != nil {
					t.Fatal(err)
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
