package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
)

// FileOptions controls one completed transcription.
type FileOptions struct {
	// MaxBytes optionally bounds the audio file size. Zero disables the limit.
	MaxBytes int64
	// Diarization requests speaker labels in the same upload. A successful
	// transcription can still lack usable labels. Check the result's Diarization.
	Diarization bool
}

// TranscribeFile streams a regular file to the running engine. The caller
// controls the request deadline. Canceling it leaves the engine available.
func (e *Engine) TranscribeFile(ctx context.Context, path string) (inference.TranscriptionResult, error) {
	return e.TranscribeFileWithOptions(ctx, path, FileOptions{})
}

// TranscribeFileWithOptions applies options to a single upload.
func (e *Engine) TranscribeFileWithOptions(ctx context.Context, path string, opts FileOptions) (inference.TranscriptionResult, error) {
	var zero inference.TranscriptionResult
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if opts.MaxBytes < 0 {
		return zero, errors.New("audio size limit must be nonnegative")
	}
	// Reject named pipes before open and check the opened file itself as well.
	info, err := os.Stat(path)
	if err != nil {
		return zero, &displayError{"cannot inspect audio file", err}
	}
	if !info.Mode().IsRegular() {
		return zero, errors.New("expected a regular audio file")
	}
	f, err := os.Open(path)
	if err != nil {
		return zero, &displayError{"cannot open audio file", err}
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return zero, &displayError{"cannot inspect audio file", err}
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return zero, errors.New("expected a nonempty regular audio file")
	}
	if opts.MaxBytes > 0 && info.Size() > opts.MaxBytes {
		return zero, errors.New("audio exceeds the selected size limit")
	}
	ctx, cancel := e.requestContext(ctx)
	defer cancel()
	ep, err := e.resolve(compatibility.Transcription)
	if err != nil {
		return zero, err
	}
	if err := ep.Validate(compatibility.Transcription); err != nil {
		return zero, err
	}
	if opts.Diarization && !ep.Contract.Behavior.Capabilities.FileDiarization {
		return zero, &inference.Error{Kind: inference.KindInvalidSettings, Message: "speaker labels require a loaded companion"}
	}
	return e.client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint:             inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true},
		Model:                ep.Model,
		CompatibilityProfile: ep.Contract.CompatibilityProfile,
		ModelProfile:         ep.Contract.ModelProfile,
		Reader:               f,
		Size:                 info.Size(),
		Filename:             filepath.Base(path),
		Diarization:          opts.Diarization,
	})
}
