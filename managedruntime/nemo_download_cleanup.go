package managedruntime

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

const downloadStagePrefix = ".download-"

// Tokenizer verification requires the exact pinned file set, so a leftover
// download must go before the files can verify.
func clearTokenizerStages(root string) error {
	dir := nemoTokenizerDirectory(root)
	if err := artifact.CheckRoot(dir); err != nil {
		return err
	}
	return clearDownloadStages(dir)
}

// clearDownloadStages removes the os.CreateTemp files that an abrupt exit left
// in dir. The caller owns dir exclusively and has checked its path.
func clearDownloadStages(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), downloadStagePrefix)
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

// NeMo app/model_store.cpp redirects curl failures to a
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
			return errors.New("could not clean temporary model download diagnostics")
		}
		if err := os.Remove(path); err != nil {
			return errors.New("could not clean temporary model download diagnostics")
		}
	}
	return nil
}
