package artifact

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Bundle is private recipe data, not renderer input. Each archive is pinned
// independently and extracted without overwrites into the same fresh directory.
// Archives are deleted once their files are verified and recorded.
type Bundle struct {
	Archives   []Asset
	Executable string
	Required   []string
}

func bundleArchive(index int) string {
	if index == 0 {
		return ".release.zip"
	}
	return fmt.Sprintf(".release-%d.zip", index)
}

// Resembles cheaply tells pinned releases apart, without reading their files.
// It does not establish integrity; call Verify with the matching bundle.
func Resembles(base string, b Bundle) bool {
	if len(b.Archives) == 0 {
		return false
	}
	if m, err := readInstalled(base); err == nil {
		return m.matches(b)
	}
	// Installations from library v0.1.0 kept the archive instead.
	info, err := os.Lstat(filepath.Join(base, bundleArchive(0)))
	return err == nil && info.Mode().IsRegular() && info.Size() == b.Archives[0].Size
}

// Verify admits only the pinned bundle files and private installation records.
// It converts an installation that still keeps its archives, freeing their space.
func Verify(ctx context.Context, base string, b Bundle) error {
	if len(b.Archives) == 0 {
		return ErrIntegrity
	}
	if err := CheckRoot(base); err != nil {
		return err
	}
	marker, err := os.ReadFile(filepath.Join(base, ".backend"))
	if err != nil {
		return err
	}
	if string(marker) != b.Archives[0].Backend {
		return ErrIntegrity
	}
	m, err := readInstalled(base)
	if err == nil {
		return verifyInstalled(ctx, base, b, m)
	}
	if !os.IsNotExist(err) {
		return err
	}
	if err := verifyArchives(ctx, base, b); err != nil {
		return err
	}
	// The files are good either way. Without a record the archives stay.
	_ = replaceArchives(ctx, base, b)
	return ctx.Err()
}

// verifyArchives compares every extracted file with the pinned archives.
func verifyArchives(ctx context.Context, base string, b Bundle) error {
	allowed := map[string]bool{".backend": true}
	for i, a := range b.Archives {
		name := bundleArchive(i)
		allowed[strings.ToLower(name)] = true
		if err := verifyRuntimeArchive(ctx, base, filepath.Join(base, name), a); err != nil {
			return err
		}
		names, err := archiveFileNames(ctx, filepath.Join(base, name))
		if err != nil {
			return err
		}
		for _, entry := range names {
			allowed[strings.ToLower(entry)] = true
		}
	}
	for _, name := range append([]string{b.Executable}, b.Required...) {
		st, err := os.Stat(filepath.Join(base, filepath.FromSlash(name)))
		if err != nil || !st.Mode().IsRegular() {
			return ErrIntegrity
		}
	}
	if err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if !allowed[strings.ToLower(filepath.ToSlash(rel))] {
			return ErrIntegrity
		}
		return ctx.Err()
	}); err != nil {
		return err
	}
	return ctx.Err()
}

// Called only while the worker owns a stopped runtime. If publication was
// interrupted after moving the old installation aside, restore it on next use.
func Recover(root string) error {
	if err := CheckRoot(root); err != nil {
		return err
	}
	current, previous := filepath.Join(root, "runtime"), filepath.Join(root, ".runtime-previous")
	if _, err := os.Stat(current); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := os.Stat(previous); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return os.Rename(previous, current)
}

const stagePrefix = ".install-"

// clearStages frees the space of installations that ended abruptly. Failure is
// harmless, and a later installation tries again.
func clearStages(root string) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), stagePrefix)
		if _, err := strconv.ParseUint(suffix, 10, 32); ok && err == nil && entry.IsDir() {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

// Install verifies a fresh stage before replacing the current runtime. The
// caller must hold exclusive admission to a stopped runtime for the entire call.
func Install(ctx context.Context, root string, b Bundle, open Source, progress func(float64)) error {
	if len(b.Archives) == 0 {
		return ErrIntegrity
	}
	if err := Recover(root); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	clearStages(root)
	stage, err := os.MkdirTemp(root, stagePrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var total, completed int64
	for _, a := range b.Archives {
		if a.Backend != b.Archives[0].Backend || a.Size <= 0 {
			return ErrIntegrity
		}
		total += a.Size
	}
	for i, a := range b.Archives {
		report := func(p float64) {
			if progress != nil {
				progress((float64(completed) + p*float64(a.Size)) / float64(total))
			}
		}
		archive := filepath.Join(stage, bundleArchive(i))
		if err := downloadRuntimeArchive(ctx, archive, a, open, report); err != nil {
			return err
		}
		if err := extractArchive(ctx, archive, stage); err != nil {
			return err
		}
		completed += a.Size
	}
	if err := os.WriteFile(filepath.Join(stage, ".backend"), []byte(b.Archives[0].Backend), 0600); err != nil {
		return err
	}
	if err := verifyArchives(ctx, stage, b); err != nil {
		return err
	}
	if err := replaceArchives(ctx, stage, b); err != nil {
		return err
	}
	if err := CheckRoot(root); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	current, previous := filepath.Join(root, "runtime"), filepath.Join(root, ".runtime-previous")
	// A previous successful publication may have left a backup during shutdown.
	// Never touch it until the replacement has fully verified.
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	hadOld := false
	if _, err := os.Stat(current); err == nil {
		if err := os.Rename(current, previous); err != nil {
			return err
		}
		hadOld = true
	} else if !os.IsNotExist(err) {
		return err
	}
	rollback := func(cause error) error {
		if hadOld {
			if err := os.Rename(previous, current); err != nil {
				return fmt.Errorf("runtime restoration required: %w", err)
			}
		}
		return cause
	}
	if err := ctx.Err(); err != nil {
		return rollback(err)
	}
	if err := os.Rename(stage, current); err != nil {
		return rollback(err)
	}
	// Publication is the commit point. Cancellation after it cannot undo success.
	// Backup cleanup failure is recoverable and must not report a failed switch.
	_ = os.RemoveAll(previous)
	return nil
}
