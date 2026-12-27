package artifact

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const checksName = ".verified.json"

// Checks remembers which files under root already passed a checksum. A file is
// read again when its size, date, or pin changes, or after Forget. This catches
// damage and accidental changes. It cannot detect someone who edits a file and
// restores its size and date, who could equally edit this record.
type Checks struct {
	root    string
	files   map[string]checkedFile
	changed bool
}

type checkedFile struct {
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	SHA256   string `json:"sha256"`
}

// forgotten holds roots whose record could not be deleted, for example because
// another program had it open. It must not vouch for files until it is replaced.
var forgotten sync.Map

// OpenChecks loads the record for root. A missing, unreadable, or forgotten
// record means every file is read again.
func OpenChecks(root string) *Checks {
	c := &Checks{root: root, files: map[string]checkedFile{}}
	if _, ok := forgotten.Load(filepath.Clean(root)); ok {
		return c
	}
	if b, err := readBounded(filepath.Join(root, checksName), maxInstalledBytes); err == nil {
		if json.Unmarshal(b, &c.files) != nil || c.files == nil {
			c.files = map[string]checkedFile{}
		}
	}
	return c
}

// Forget makes the next check read every file under root again, even if it
// returns an error.
func Forget(root string) error {
	// A link in the path could lead to another program's files.
	if err := CheckRoot(root); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(root, checksName)); err != nil && !os.IsNotExist(err) {
		forgotten.Store(filepath.Clean(root), true)
		return err
	}
	return nil
}

// File checks the exact size and SHA256 of a file inside root.
func (c *Checks) File(ctx context.Context, path string, size int64, digest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() || before.Size() != size {
		return ErrIntegrity
	}
	rel, err := filepath.Rel(c.root, path)
	if err != nil {
		return ErrUnsafePath
	}
	key := filepath.ToSlash(rel)
	want := checkedFile{Size: size, Modified: before.ModTime().UnixNano(), SHA256: digest}
	if c.files[key] == want {
		return nil
	}
	if err := VerifyFile(ctx, path, size, digest); err != nil {
		if _, ok := c.files[key]; ok {
			delete(c.files, key)
			c.changed = true
		}
		return err
	}
	// Do not vouch for a file that changed while it was read.
	if after, err := os.Lstat(path); err != nil || after.Size() != size || !after.ModTime().Equal(before.ModTime()) {
		return ErrIntegrity
	}
	c.files[key], c.changed = want, true
	return nil
}

// Save keeps the results for the next start and drops files that are gone. The
// record only saves time, so a failure to write it is not an error.
func (c *Checks) Save() {
	if !c.changed {
		return
	}
	for key := range c.files {
		if _, err := os.Lstat(filepath.Join(c.root, filepath.FromSlash(key))); err != nil {
			delete(c.files, key)
		}
	}
	if writeJSON(c.root, filepath.Join(c.root, checksName), c.files) == nil {
		c.changed = false
		forgotten.Delete(filepath.Clean(c.root))
	}
}
