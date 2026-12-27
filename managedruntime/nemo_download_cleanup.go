package managedruntime

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// Tokenizer verification requires the exact pinned file set. An abrupt exit
// can leave an os.CreateTemp file behind. Only reclaim regular staging files
// in this exclusively owned directory, never relax verification of extra files.
func clearTokenizerStages(root string) error {
	dir := nemoTokenizerDirectory(root)
	if err := artifact.CheckRoot(dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), ".download-")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// NeMo v0.1.0 app/model_store.cpp:683-749 redirects curl failures to a
// temporary diagnostic beside the .partial model download. Job cancellation
// bypasses its own removal, so clean exact qualified paths after pulls and
// during inspection on the next launch. Never read or publish their contents.
func (a *nemoAdapter) clearDownloadDiagnostics() error {
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	for _, spec := range nemoDownloadSpecs() {
		path := spec.path(a.root) + ".partial.curl-errors"
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("Could not clean temporary model download diagnostics.")
		}
		if err := os.Remove(path); err != nil {
			return errors.New("Could not clean temporary model download diagnostics.")
		}
	}
	return nil
}
