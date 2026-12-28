package managedruntime

import (
	"errors"
	"os"
	"path/filepath"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// ErrInstallationInUse means another owner holds this installation. Close
// this manager and initialize a new one after the other owner has stopped.
var ErrInstallationInUse = errors.New("another manager owns this runtime installation")

// The sibling survives removal, repair and replacement of the entire tree.
// Never unlink it: another opener could still hold the original file.
func lockInstallation(root string) (*os.File, error) {
	path := filepath.Join(filepath.Dir(root), "."+filepath.Base(root)+".lock")
	if err := artifact.CheckRoot(path); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, ErrUnsafePath
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	entry, checkErr := os.Lstat(path)
	if err != nil || checkErr != nil || !info.Mode().IsRegular() || !os.SameFile(info, entry) || artifact.IsReparse(path) {
		f.Close()
		return nil, ErrUnsafePath
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
