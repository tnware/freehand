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
	// UploadProgress reports the file bytes read so far and in total.
	UploadProgress func(sent, total int64)
	// UploadComplete runs after the entire file was written.
	UploadComplete func()
	// Delta receives new text to append to the preview.
	Delta func(string)
	// StreamBuffered runs if the server sent one JSON response, not a stream.
	StreamBuffered func()
	// StreamUnsupported runs if that JSON held only the completed transcript.
	StreamUnsupported func(reason string)
}

// TranscribeFile uploads from input.Reader without buffering the entire file.
// When Stream is set, it decodes server-sent events for the selected profile
// and also accepts a completed JSON response. It never retries the upload
// to negotiate streaming.
//
// For speaker labels, set Diarization and leave Stream false. Select
// compatibility.NeMoSpeechV1 with modelprofile.Nemotron35 or
// modelprofile.ParakeetTDT on a server with a diarizer loaded. A successful
// response may have text without usable labels. Check
// [TranscriptionResult.Diarization] before formatting turns. This method
// never calls [Client.DiarizeFile].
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
	if input.Diarization && (stream || !contract.Capabilities.FileDiarization) {
		return TranscriptionResult{}, &Error{Kind: KindInvalidSettings, Message: "speaker labels require a supported completed file profile"}
	}
	if stream && !contract.Capabilities.FileStreaming {
		return TranscriptionResult{}, &FileStreamUnsupportedError{Reason: StreamReasonProfile}
	}
	form := transcriptionForm{
		filename: filename, model: model, language: language, stream: stream,
		diarization: input.Diarization, options: input.Options, contract: contract,
	}

	var result TranscriptionResult
	var headers http.Header
	var decoded bool
	err = c.uploadFile(ctx, selected, form, r, size, callbacks, func(resp *http.Response) error {
		decoded = true
		headers = resp.Header
		var err error
		if input.Diarization {
			result, err = readSpeakerTranscript(ctx, resp.Body, input.ModelProfile, key)
			return err
		}
		if stream && strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
			result, err = readTranscriptionSSEContract(ctx, resp.Body, key, callbacks.Delta, contract.Capabilities)
		} else {
			result, err = readTranscriptionJSON(ctx, resp.Body, maxFileResponse, key)
			if err == nil && stream {
				if callbacks.StreamBuffered != nil {
					callbacks.StreamBuffered()
				}
				if looksLikeBufferedTranscriptionSSE(result.Text) {
					result, err = readTranscriptionSSEContract(ctx, strings.NewReader(result.Text), key, callbacks.Delta, contract.Capabilities)
				} else if callbacks.StreamUnsupported != nil {
					callbacks.StreamUnsupported("completed_json")
				}
			}
		}

		return err
	})
	// Only a decoded response can carry recoverable text. An incomplete
	// upload invalidates even a peer's early success.
	failure, _ := errors.AsType[*Error](err)
	if !decoded || (failure != nil && (failure.Kind == KindRequest || failure.Kind == KindInvalidFile)) || (err != nil && input.Diarization) {
		return TranscriptionResult{}, err
	}
	if key != "" && strings.Contains(result.Text, key) {
		return TranscriptionResult{}, &Error{Kind: KindCredentialReflection, Message: "transcription response rejected"}
	}
	if err == nil && input.ModelProfile == modelprofile.Nemotron35 {
		var detected string
		result.Text, detected = modelprofile.StripNemotronLanguageTag(result.Text)
		result.Metadata.DetectedLanguages = mergeLanguages(result.Metadata.DetectedLanguages, []string{detected})
	}
	result.Text = strings.TrimSpace(result.Text)
	if result.Metadata.RequestID == "" {
		result.Metadata.RequestID = metadataFromHeaders(headers, key).RequestID
	}
	result.Metadata.RequestCount = 1
	result.Metadata = sanitizeResponseMetadata(result.Metadata, key)
	// A failed stream can carry accepted partial text for manual recovery.
	// The caller must retain the error and must not process it as a success.
	return result, err
}

// uploadFile owns the pipe until both response decoding and the writer have
// finished. Standalone activity and file transcription use the same lifecycle.
func (c *Client) uploadFile(
	ctx context.Context, selected Endpoint, form transcriptionForm,
	r io.Reader, size int64, callbacks FileTranscriptionCallbacks, decode func(*http.Response) error,
) error {
	stream := form.stream
	if r == nil {
		return &Error{Kind: KindInvalidFile, Message: "audio file reader is missing"}
	}
	if size <= 0 {
		return &Error{Kind: KindInvalidFile, Message: "audio file is empty"}
	}
	pipeReader, pipeWriter := io.Pipe()
	mw := multipart.NewWriter(pipeWriter)
	contentLength, err := form.contentLength(mw.Boundary(), size)
	if err != nil {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		return err
	}
	accept := "application/json"
	if stream {
		accept = "text/event-stream"
	}
	req, err := selected.post(ctx, form.contract.Path, pipeReader, contentLength, mw.FormDataContentType(), accept)
	if err != nil {
		pipeWriter.Close()
		return err
	}
	stopClose := context.AfterFunc(ctx, func() { _ = pipeReader.CloseWithError(ctx.Err()) })
	defer stopClose()
	writeDone := make(chan error, 1)
	source := &progressReader{reader: r, total: size, onRead: callbacks.UploadProgress}
	go func() {
		writeErr := form.write(mw, source)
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
		// Canceling can also make a reader fail, so it takes precedence.
		if source.failure != nil && ctx.Err() == nil {
			return source.failure
		}
		return requestFailure(err, ctx, "audio file transcription")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Stopping an unfinished upload closes the connection, which can discard
		// the rest of the response. Read the reason for a stream rejection first.
		rejected := stream && rejectsStreaming(resp)
		_ = pipeReader.Close()
		<-writeDone
		if rejected {
			return &FileStreamUnsupportedError{Reason: StreamReasonRejected}
		}
		message := "transcription request failed"
		if form.standalone {
			message = "speaker activity request failed"
		} else if form.diarization && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity) {
			message = "the server rejected the speaker request. Check that a speaker model is loaded or turn off speaker labels"
		}
		if resp.StatusCode == http.StatusRequestEntityTooLarge {
			message = "audio file exceeds the server upload limit"
		}
		return &Error{Kind: KindHTTP, Status: resp.StatusCode, Message: message}
	}
	// Drain early responses while the transport is still uploading. Waiting for
	// the writer first can deadlock a full-duplex peer with a full send buffer.
	err = decode(resp)
	if err != nil {
		_ = pipeReader.Close()
	}
	// Only the transport closes a successful request body. It may still be
	// consuming EOF after the writer has reported completion.
	writeErr := <-writeDone
	if source.failure != nil && ctx.Err() == nil {
		return source.failure
	}
	if err == nil {
		// A buffered final event can still be decoded after a callback cancels
		// the request. Keep the text for recovery without reporting success.
		if ctx.Err() != nil {
			err = requestFailure(ctx.Err(), ctx, "audio file transcription")
		} else if writeErr != nil {
			return &Error{Kind: KindRequest, Message: "audio file could not be uploaded"}
		}
	}
	return err
}
