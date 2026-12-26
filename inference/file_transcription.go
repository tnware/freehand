package inference

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

const (
	maxFileResponse    = 8 << 20
	maxStreamRejection = 64 << 10
)

// FileTranscriptionCallbacks reports bounded, non-audio progress while a
// stored file is uploaded and, for SSE responses, transcript text arrives.
// UploadProgress and UploadComplete run on the upload goroutine; response
// callbacks run on the calling goroutine. Callbacks must return promptly and
// synchronize any state shared with the host. They must not wait for this call.
type FileTranscriptionCallbacks struct {
	UploadProgress    func(sent, total int64)
	UploadComplete    func()
	Delta             func(string)
	StreamBuffered    func()
	StreamUnsupported func(reason string)
}

// TranscribeFile sends a stored audio file without buffering it in memory.
// The caller owns and closes r. A streaming request accepts both current
// OpenAI typed events and the segment-shaped SSE emitted by older Speaches
// releases. Some compatible peers ignore stream=true and return JSON; that is
// treated as a successful completed response rather than retried.
func (c *Client) TranscribeFile(ctx context.Context, input FileTranscriptionRequest) (TranscriptionResult, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return TranscriptionResult{}, err
	}
	base, model, language, key, headers := selected.BaseURL, input.Model, input.Language, selected.APIKey, selected.Headers
	filename, size, r, stream, callbacks := input.Filename, input.Size, input.Reader, input.Stream, input.Callbacks
	contract, err := resolveContract(input.ModelProfile, input.CompatibilityProfile, compatibility.Transcription)
	if err != nil {
		return TranscriptionResult{}, err
	}
	if !contract.Capabilities.ServerLoadedModel && strings.TrimSpace(model) == "" {
		return TranscriptionResult{}, &Error{Kind: "invalid_settings", Message: "choose a transcription model"}
	}
	if err := validateTranscriptionOptions(input.ModelProfile, input.CompatibilityProfile, input.Options); err != nil {
		return TranscriptionResult{}, err
	}
	if err := modelprofile.ValidateLanguage(input.ModelProfile, compatibility.Transcription, language, nil); err != nil {
		return TranscriptionResult{}, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	language, err = contract.TranscriptionLanguage(language)
	if err != nil {
		return TranscriptionResult{}, &Error{Kind: "invalid_settings", Message: "invalid transcription language selection"}
	}
	if stream && !contract.Capabilities.FileStreaming {
		return TranscriptionResult{}, &FileStreamUnsupportedError{Reason: "profile_streaming_unavailable"}
	}
	if r == nil {
		return TranscriptionResult{}, &Error{Kind: "invalid_file", Message: "audio file reader is missing"}
	}
	if size <= 0 {
		return TranscriptionResult{}, &Error{Kind: "invalid_file", Message: "audio file is empty"}
	}
	u, err := endpoint(base, contract.Path)
	if err != nil {
		return TranscriptionResult{}, err
	}

	pipeReader, pipeWriter := io.Pipe()
	mw := multipart.NewWriter(pipeWriter)
	boundary := mw.Boundary()
	contentLength, err := multipartLength(boundary, filename, size, model, language, stream, input.Options, contract)
	if err != nil {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		return TranscriptionResult{}, err
	}
	writeDone := make(chan error, 1)
	go func() {
		writeErr := writeFileMultipart(mw, filename, model, language, stream, input.Options, contract, &progressReader{
			reader: r,
			total:  size,
			onRead: callbacks.UploadProgress,
		})
		if writeErr == nil {
			writeErr = mw.Close()
		}
		if writeErr != nil {
			_ = pipeWriter.CloseWithError(writeErr)
		} else {
			_ = pipeWriter.Close()
			if callbacks.UploadComplete != nil {
				callbacks.UploadComplete()
			}
		}
		writeDone <- writeErr
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, pipeReader)
	if err != nil {
		_ = pipeReader.Close()
		return TranscriptionResult{}, err
	}
	req.ContentLength = contentLength
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		_ = pipeReader.Close()
		<-writeDone
		return TranscriptionResult{}, requestFailure(err, ctx, "audio file transcription")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = pipeReader.Close()
		<-writeDone
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxStreamRejection+1))
		if stream && len(body) <= maxStreamRejection && rejectsStreamingParameter(resp.StatusCode, body) {
			return TranscriptionResult{}, &FileStreamUnsupportedError{Reason: "stream_parameter_rejected"}
		}
		message := "transcription request failed"
		if resp.StatusCode == http.StatusRequestEntityTooLarge {
			message = "audio file exceeds the server upload limit"
		}
		return TranscriptionResult{}, &Error{Kind: "http", Status: resp.StatusCode, Message: message}
	}
	// A peer may send successful response headers while the transport is still
	// consuming the multipart pipe. Keep the reader alive until the writer
	// has finished; closing it as soon as Do returns truncates larger uploads.
	writeErr := <-writeDone
	_ = pipeReader.Close()
	if writeErr != nil && ctx.Err() == nil {
		return TranscriptionResult{}, &Error{Kind: "request", Message: "audio file could not be uploaded"}
	}

	var result TranscriptionResult
	if stream && strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		result, err = readTranscriptionSSEContract(resp.Body, key, callbacks.Delta, contract.Capabilities)
	} else {
		result, err = readTranscriptionJSON(resp.Body, maxFileResponse, key)
		if err == nil && stream {
			if callbacks.StreamBuffered != nil {
				callbacks.StreamBuffered()
			}
			if looksLikeBufferedTranscriptionSSE(result.Text) {
				result, err = readTranscriptionSSEContract(strings.NewReader(result.Text), key, callbacks.Delta, contract.Capabilities)
			} else if callbacks.StreamUnsupported != nil {
				callbacks.StreamUnsupported("completed_json")
			}
		}
	}
	if key != "" && strings.Contains(result.Text, key) {
		return TranscriptionResult{}, &Error{Kind: "credential_reflection", Message: "transcription response rejected"}
	}
	if err == nil && input.ModelProfile == modelprofile.Nemotron35 {
		var detected string
		result.Text, detected = modelprofile.StripNemotronLanguageTag(result.Text)
		result.Metadata.DetectedLanguages = mergeLanguages(result.Metadata.DetectedLanguages, []string{detected})
	}
	result.Text = strings.TrimSpace(result.Text)
	if result.Metadata.RequestID == "" {
		result.Metadata.RequestID = metadataFromHeaders(resp.Header, key).RequestID
	}
	result.Metadata.RequestCount = 1
	result.Metadata = sanitizeResponseMetadata(result.Metadata, key)
	// A failed stream can carry accepted partial text for manual recovery.
	// The caller must retain the error and must not process it as a success.
	return result, err
}
