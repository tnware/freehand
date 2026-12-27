package artifact

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
)

// Asset is a pinned public release archive selected by the owning provider.
// Its URLs and integrity values are built-in recipe data, never renderer input.
type Asset struct {
	Backend, URL, SHA256 string
	Size                 int64
}

var ErrIntegrity = errors.New("Runtime integrity verification failed. Remove and reinstall the runtime.")
var ErrDownload = errors.New("artifact server rejected the download")

// ContextReader stops synchronous file and response reads after cancellation.
type ContextReader struct {
	Context context.Context
	Reader  io.Reader
}

func (r ContextReader) Read(p []byte) (int, error) {
	if err := r.Context.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// VerifyFile checks exact size and SHA256 without executing or loading content.
func VerifyFile(ctx context.Context, path string, size int64, digest string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() != size {
		return ErrIntegrity
	}
	got, e := hashReader(ctx, f)
	if e != nil {
		return e
	}
	if got != digest {
		return ErrIntegrity
	}
	return nil
}

func hashFile(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return hashReader(ctx, f)
}

func hashReader(ctx context.Context, r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, ContextReader{ctx, r}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type progressWriter struct {
	w        io.Writer
	total, n int64
	changed  func(float64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, e := p.w.Write(b)
	p.n += int64(n)
	if p.changed != nil {
		p.changed(float64(p.n) / float64(p.total))
	}
	return n, e
}

// Request is immutable recipe metadata copied to a source for one transfer.
type Request struct {
	Filename, URL, SHA256 string
	SizeBytes             int64
}

// Source hands ownership of a successful stream to the installer.
type Source func(context.Context, Request) (io.ReadCloser, error)

func HTTPSource(client *http.Client) Source {
	return func(ctx context.Context, a Request) (io.ReadCloser, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, ErrDownload
		}
		if res.ContentLength > 0 && res.ContentLength != a.SizeBytes {
			res.Body.Close()
			return nil, ErrIntegrity
		}
		return res.Body, nil
	}
}

// The caller owns a fresh staging directory and removes it on failure.
func downloadRuntimeArchive(ctx context.Context, dest string, a Asset, open Source, progress func(float64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := open(ctx, Request{Filename: path.Base(a.URL), URL: a.URL, SHA256: a.SHA256, SizeBytes: a.Size})
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(&progressWriter{w: f, total: a.Size, changed: progress}, io.LimitReader(ContextReader{ctx, body}, a.Size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n != a.Size {
		return ErrIntegrity
	}
	return VerifyFile(ctx, dest, a.Size, a.SHA256)
}

func extractArchive(ctx context.Context, archive, dest string) error {
	if gzipArchive(archive) {
		return extractTarArchive(ctx, archive, dest)
	}
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	if e = safeArchive(z); e != nil {
		return e
	}
	if e = CheckRoot(dest); e != nil {
		return e
	}
	for _, entry := range z.File {
		target := filepath.Join(dest, filepath.FromSlash(archiveName(entry.Name)))
		if archiveDirectory(entry) {
			if e = os.MkdirAll(target, 0700); e != nil {
				return e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		r, e := entry.Open()
		if e != nil {
			return e
		}
		f, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			r.Close()
			return e
		}
		_, e = io.Copy(f, ContextReader{ctx, r})
		r.Close()
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
	}
	return nil
}
func verifyRuntimeArchive(ctx context.Context, base, archive string, a Asset) error {
	if e := VerifyFile(ctx, archive, a.Size, a.SHA256); e != nil {
		return e
	}
	if gzipArchive(archive) {
		entries, err := tarManifest(ctx, archive)
		if err != nil {
			return err
		}
		return verifyTarEntries(ctx, base, entries)
	}
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	if e = safeArchive(z); e != nil {
		return e
	}
	for _, entry := range z.File {
		if archiveDirectory(entry) {
			continue
		}
		r, e := entry.Open()
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(h, ContextReader{ctx, r})
		r.Close()
		if e != nil {
			return e
		}
		if e = VerifyFile(ctx, filepath.Join(base, filepath.FromSlash(archiveName(entry.Name))), int64(entry.UncompressedSize64), hex.EncodeToString(h.Sum(nil))); e != nil {
			return e
		}
	}
	return nil
}
