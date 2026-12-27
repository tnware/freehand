package inference

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"go.tnw.sh/freehand/modelprofile"
)

const (
	maxFileResponse    = 8 << 20
	maxStreamRejection = 64 << 10
)

// FileTranscriptionCallbacks provides optional progress notifications.
// UploadProgress counts file bytes read. UploadComplete signals that the
// multipart writer finished. It does not guarantee server acceptance.
// Both run on the upload goroutine and may overlap with response callbacks
// on the calling goroutine. Synchronize shared state and return promptly
// without waiting for [Client.TranscribeFile] to finish.
//
// Delta delivers provisional text. StreamBuffered signals a JSON response to
// a streaming request. If the JSON contains a completed transcript instead of
// buffered events, StreamUnsupported receives "completed_json".
type FileTranscriptionCallbacks struct {
	UploadProgress    func(sent, total int64)
	UploadComplete    func()
	Delta             func(string)
	StreamBuffered    func()
	StreamUnsupported func(reason string)
}

// TranscribeFile uploads from input.Reader without buffering the entire file.
// When Stream is set, it decodes server-sent events for the selected profile
// and also accepts a completed JSON response. It never retries the upload
// to negotiate streaming.
//
// Check the error before using the transcript. A stream that fails, times out,
// or is canceled may leave partial text in the result. For incompatible
// events, check [FileStreamUnsupportedError.PartialText] instead.
func (c *Client) TranscribeFile(ctx context.Context, input FileTranscriptionRequest) (TranscriptionResult, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return TranscriptionResult{}, err
	}
	model, key := input.Model, selected.APIKey
	filename, size, r, stream, callbacks := input.Filename, input.Size, input.Reader, input.Stream, input.Callbacks
	contract, language, err := prepareTranscription(input.ModelProfile, input.CompatibilityProfile, model, input.Language, input.Options)
	if err != nil {
		return TranscriptionResult{}, err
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
	pipeReader, pipeWriter := io.Pipe()
	mw := multipart.NewWriter(pipeWriter)
	form := transcriptionForm{
		filename: filename, model: model, language: language, stream: stream,
		options: input.Options, contract: contract,
	}
	contentLength, err := form.contentLength(mw.Boundary(), size)
	if err != nil {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		return TranscriptionResult{}, err
	}
	accept := "application/json"
	if stream {
		accept = "text/event-stream"
	}
	req, err := selected.post(ctx, contract.Path, pipeReader, contentLength, mw.FormDataContentType(), accept)
	if err != nil {
		pipeWriter.Close()
		return TranscriptionResult{}, err
	}
	stopClose := context.AfterFunc(ctx, func() { _ = pipeReader.CloseWithError(ctx.Err()) })
	defer stopClose()
	writeDone := make(chan error, 1)
	go func() {
		writeErr := form.write(mw, &progressReader{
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

	resp, err := c.http.Do(req)
	if err != nil {
		_ = pipeReader.Close()
		<-writeDone
		return TranscriptionResult{}, requestFailure(err, ctx, "audio file transcription")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Stopping an unfinished upload closes the connection, which can discard
		// the rest of the response. Read the reason for a stream rejection first.
		rejected := stream && rejectsStreaming(resp)
		_ = pipeReader.Close()
		<-writeDone
		if rejected {
			return TranscriptionResult{}, &FileStreamUnsupportedError{Reason: "stream_parameter_rejected"}
		}
		message := "transcription request failed"
		if resp.StatusCode == http.StatusRequestEntityTooLarge {
			message = "audio file exceeds the server upload limit"
		}
		return TranscriptionResult{}, &Error{Kind: "http", Status: resp.StatusCode, Message: message}
	}
	// Drain early responses while the transport is still uploading. Waiting for
	// the writer first can deadlock a full-duplex peer with a full send buffer.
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
	if err != nil {
		_ = pipeReader.Close()
	}
	// Only the transport closes a successful request body. It may still be
	// consuming EOF after the writer has reported completion.
	writeErr := <-writeDone
	if writeErr != nil && err == nil {
		if ctx.Err() != nil {
			return TranscriptionResult{}, requestFailure(ctx.Err(), ctx, "audio file transcription")
		}
		return TranscriptionResult{}, &Error{Kind: "request", Message: "audio file could not be uploaded"}
	}
	// Report why the stream ended, but keep the text accepted before then.
	if failure, ok := errors.AsType[*Error](err); ok && failure.Kind == "response" && ctx.Err() != nil {
		err = requestFailure(ctx.Err(), ctx, "audio file transcription")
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
