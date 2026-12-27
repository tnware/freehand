package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// installedName lists the files of an installed bundle with their checksums. It
// replaces the downloaded archives, which are as large as the installation.
const installedName = ".installed.json"

const maxInstalledBytes = 4 << 20

type installedFile struct {
	Path   string      `json:"path"`
	Size   int64       `json:"size"`
	SHA256 string      `json:"sha256"`
	Mode   fs.FileMode `json:"mode"`
}

type installedManifest struct {
	Backend  string          `json:"backend"`
	Archives []string        `json:"archives"`
	Files    []installedFile `json:"files"`
}

func readInstalled(base string) (installedManifest, error) {
	var m installedManifest
	b, err := readBounded(filepath.Join(base, installedName), maxInstalledBytes)
	if err != nil {
		return m, err
	}
	if json.Unmarshal(b, &m) != nil || len(m.Files) == 0 {
		return m, ErrIntegrity
	}
	return m, nil
}

func (m installedManifest) matches(b Bundle) bool {
	if len(b.Archives) == 0 || m.Backend != b.Archives[0].Backend || len(m.Archives) != len(b.Archives) {
		return false
	}
	for i, a := range b.Archives {
		if m.Archives[i] != a.SHA256 {
			return false
		}
	}
	return true
}

// replaceArchives records the files that just verified against the archives in
// base, then deletes those archives. The archives stay if recording fails.
func replaceArchives(ctx context.Context, base string, b Bundle) error {
	m := installedManifest{Backend: b.Archives[0].Backend}
	archives := map[string]bool{".backend": true, installedName: true}
	for i, a := range b.Archives {
		m.Archives = append(m.Archives, a.SHA256)
		archives[bundleArchive(i)] = true
	}
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if archives[rel] {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		digest, err := hashFile(ctx, path)
		if err != nil {
			return err
		}
		m.Files = append(m.Files, installedFile{Path: filepath.ToSlash(rel), Size: info.Size(), SHA256: digest, Mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return err
	}
	// An interrupted write must not leave an unknown file in the runtime folder.
	if err := writeJSON(filepath.Dir(base), filepath.Join(base, installedName), m); err != nil {
		return err
	}
	removeArchives(base, b)
	return nil
}

// A leftover archive wastes space but is harmless. The next check retries.
func removeArchives(base string, b Bundle) {
	for i := range b.Archives {
		_ = os.Remove(filepath.Join(base, bundleArchive(i)))
	}
}

// verifyInstalled checks the runtime folder against its recorded files. It
// rejects missing, changed, and additional files.
func verifyInstalled(ctx context.Context, base string, b Bundle, m installedManifest) error {
	if !m.matches(b) {
		return ErrIntegrity
	}
	removeArchives(base, b)
	expected := make(map[string]installedFile, len(m.Files))
	for _, f := range m.Files {
		expected[strings.ToLower(f.Path)] = f
	}
	for _, name := range append([]string{b.Executable}, b.Required...) {
		if _, ok := expected[strings.ToLower(name)]; !ok {
			return ErrIntegrity
		}
	}
	ignored := map[string]bool{".backend": true, installedName: true}
	for i := range b.Archives {
		ignored[bundleArchive(i)] = true
	}
	checks := OpenChecks(filepath.Dir(base))
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if ignored[rel] {
			return nil
		}
		key := strings.ToLower(filepath.ToSlash(rel))
		f, ok := expected[key]
		if !ok {
			return ErrIntegrity
		}
		delete(expected, key)
		if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != f.Mode {
			return ErrIntegrity
		}
		return checks.File(ctx, path, f.Size, f.SHA256)
	})
	checks.Save()
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return ErrIntegrity
	}
	return ctx.Err()
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrIntegrity
	}
	return b, nil
}

// writeJSON replaces path in one step, so readers never see part of it. The
// staging directory must be on the same volume.
func writeJSON(staging, path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(staging, ".record-")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
