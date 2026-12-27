package managedruntime

import (
	"context"
	"os"
	"path/filepath"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// A host source supplies the actual pinned executable inputs. Magpie's
// tokenizer members are verified individually, without unpacking an arbitrary
// host archive or calling the network-capable model pull command.
func acquireNeMoFiles(ctx context.Context, root, id string, open artifact.Source, report *acquisitionReporter) error {
	type file struct {
		dest string
		pin  artifact.Request
	}
	var files []file
	var total, completed int64
	add := func(dest, digest string, size int64) {
		files = append(files, file{dest, artifact.Request{Filename: filepath.Base(dest), SHA256: digest, SizeBytes: size}})
		total += size
	}
	model := modelSpecs[id]
	add(model.path(root), model.sha256, model.size)
	if id == "magpie-tts" {
		if err := clearTokenizerStages(root); err != nil {
			return err
		}
		add(nemoCodecSpec.path(root), nemoCodecSpec.sha256, nemoCodecSpec.size)
		for _, member := range nemoTokenizerMembers {
			add(filepath.Join(nemoTokenizerDirectory(root), member.name), member.sha256, member.size)
		}
	}
	for _, f := range files {
		part := acquisitionReporter{emit: func(p AcquisitionProgress) {
			report.update(AcquisitionProgress{Phase: "downloading", Bytes: completed + p.Bytes, TotalBytes: total})
		}}
		if err := acquireFile(ctx, root, f.dest, f.pin, open, &part); err != nil {
			return err
		}
		completed += f.pin.SizeBytes
	}
	report.update(AcquisitionProgress{Phase: "verifying", Bytes: total, TotalBytes: total})
	return verifyNeMoModel(ctx, root, id)
}

// NeMo v0.1.0 (4f9676226f667d14608487df744f375db87127f8),
// app/model_store.cpp:716-722 suppresses curl progress for --json AND for
// redirected stderr. There is no byte-progress output to parse safely.
// materialize():1014-1041 writes <pinned filename>.partial, resumes/restarts it,
// verifies it and renames it to the pinned destination. Observe only metadata
// for these exact files while the owned CLI runs; never replace its downloader,
// open model contents here, scan inventories, or read its diagnostic output.
func nemoAcquiredBytes(root string, spec modelSpec) AcquisitionProgress {
	p := AcquisitionProgress{Phase: "downloading", TotalBytes: spec.size}
	for _, path := range []string{spec.path(root) + ".partial", spec.path(root)} {
		// Check ancestors without walking the concurrently changing cache tree.
		// Do not follow links/reparse points, including an untrusted ancestor.
		safe := true
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			info, err := os.Lstat(dir)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || artifact.IsReparse(dir) {
				safe = false
				break
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		if !safe {
			continue
		}
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() && !artifact.IsReparse(path) {
			p.Bytes = info.Size()
			return boundedAcquisition(p)
		}
	}
	return p
}
