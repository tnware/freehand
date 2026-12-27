package managedruntime

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

func installBundle(ctx context.Context, root string, bundle artifact.Bundle, open artifact.Source, progress func(float64)) error {
	if open == nil {
		client := releaseClient()
		defer client.CloseIdleConnections()
		return artifact.Install(ctx, root, bundle, artifact.HTTPSource(client), progress)
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Minute*time.Duration(len(bundle.Archives)))
	defer cancel()
	return artifact.Install(bounded, root, bundle, open, progress)
}

func acquireModel(ctx context.Context, root string, files []modelSpec, open artifact.Source, progress func(AcquisitionProgress)) error {
	var done, total int64
	for _, s := range files {
		total += s.size
	}
	// Several files report as one download.
	report := acquisitionReporter{emit: func(p AcquisitionProgress) {
		if progress == nil {
			return
		}
		if p.TotalBytes > 0 {
			p.Bytes, p.TotalBytes = done+p.Bytes, total
		}
		progress(p)
	}}
	report.update(AcquisitionProgress{Phase: "preparing"})
	bounded, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	for _, s := range files {
		request := artifact.Request{Filename: s.filename, SHA256: s.sha256, SizeBytes: s.size, URL: s.source(FreehandHuggingFace).URL}
		if err := acquireFile(bounded, root, s.path(root), request, open, &report); err != nil {
			return err
		}
		done += s.size
	}
	return nil
}

// Cache paths and expected pins always come from the provider. Only verified
// files are published, including when resuming an incomplete set of companions.
func acquireFile(ctx context.Context, root, dest string, pin artifact.Request, open artifact.Source, report *acquisitionReporter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(root); err != nil {
		return err
	}
	if err := artifact.VerifyFile(ctx, dest, pin.SizeBytes, pin.SHA256); err == nil {
		return nil
	} else if errors.Is(err, artifact.ErrIntegrity) {
		// Replace a damaged file, but never anything that is not a file.
		if info, err := os.Lstat(dest); err != nil || !info.Mode().IsRegular() {
			return artifact.ErrIntegrity
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Leftovers only waste space here, so a file that stays is not a failure.
	_ = clearDownloadStages(dir)
	body, err := open(ctx, pin)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.CreateTemp(dir, downloadStagePrefix)
	if err != nil {
		return err
	}
	stage := f.Name()
	defer os.Remove(stage)
	report.update(AcquisitionProgress{Phase: "downloading", TotalBytes: pin.SizeBytes})
	n, err := io.Copy(&acquisitionWriter{Writer: f, report: report, total: pin.SizeBytes}, io.LimitReader(artifact.ContextReader{Context: ctx, Reader: body}, pin.SizeBytes+1))
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if n != pin.SizeBytes {
		return artifact.ErrIntegrity
	}
	report.update(AcquisitionProgress{Phase: "verifying", Bytes: n, TotalBytes: pin.SizeBytes})
	if err = artifact.VerifyFile(ctx, stage, pin.SizeBytes, pin.SHA256); err != nil {
		return err
	}
	if err = artifact.CheckRoot(root); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}

const acquisitionInterval = 200 * time.Millisecond

// Adapter callbacks run synchronously on the acquisition owner. Emit phase
// transitions and the first measured bytes immediately; coalesce steady transfer
// updates to five per second, with a final transfer update before verification.
type acquisitionReporter struct {
	emit func(AcquisitionProgress)
	last AcquisitionProgress
	at   time.Time
}

func (r *acquisitionReporter) update(p AcquisitionProgress) {
	p = boundedAcquisition(p)
	if r.emit == nil || p == r.last {
		return
	}
	now := time.Now()
	if p.Phase == r.last.Phase && r.last.Bytes > 0 && p.Bytes != p.TotalBytes && now.Sub(r.at) < acquisitionInterval {
		return
	}
	r.last, r.at = p, now
	r.emit(p)
}
func boundedAcquisition(p AcquisitionProgress) AcquisitionProgress {
	switch p.Phase {
	case "preparing", "downloading", "verifying":
	default:
		return AcquisitionProgress{Phase: "preparing"}
	}
	// Catalog model files are much smaller; this also keeps JSON integers exact.
	const maxBytes int64 = 1 << 40
	if p.TotalBytes < 0 || p.TotalBytes > maxBytes {
		p.TotalBytes = 0
	}
	if p.Bytes < 0 {
		p.Bytes = 0
	}
	if p.Bytes > maxBytes {
		p.Bytes = maxBytes
	}
	if p.TotalBytes > 0 && p.Bytes > p.TotalBytes {
		p.Bytes = p.TotalBytes
	}
	return p
}

type acquisitionWriter struct {
	io.Writer
	report       *acquisitionReporter
	bytes, total int64
}

func (w *acquisitionWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.bytes += int64(n)
	w.report.update(AcquisitionProgress{Phase: "downloading", Bytes: w.bytes, TotalBytes: w.total})
	return n, err
}
func (s *worker) acquisitionProgress(ctx context.Context, p AcquisitionProgress) {
	p = boundedAcquisition(p)
	s.mu.Lock()
	if s.closed || ctx.Err() != nil || !s.busy || s.status.Operation.Outcome != "running" || s.status.Operation.Kind != "download" {
		s.mu.Unlock()
		return
	}
	s.status.Acquisition = p
	s.status.Progress = -1
	if p.Phase == "downloading" && p.TotalBytes > 0 {
		s.status.Progress = float64(p.Bytes) / float64(p.TotalBytes)
	}
	// Preserve installing for older renderers; acquisition.phase distinguishes
	// preparation, transfer and verification without conflating 100% with success.
	s.mu.Unlock()
	s.notify()
}
