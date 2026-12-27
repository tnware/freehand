package inference

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"strings"

	"go.tnw.sh/freehand/modelprofile"
)

// TranscribeWAV sends up to 8 MiB of WAV audio to a named model using the
// generic OpenAI-compatible contract. Use [Client.Transcribe] to select a
// specific backend, model behavior, or language.
func (c *Client) TranscribeWAV(ctx context.Context, endpoint Endpoint, model string, wav []byte) (TranscriptionResult, error) {
	return c.Transcribe(ctx, TranscriptionRequest{Endpoint: endpoint, Model: model, WAV: wav})
}

// Transcribe sends an in-memory WAV recording and waits for a completed
// transcript. Use [Client.TranscribeFile] for recordings larger than 8 MiB
// or to receive provisional text during transcription.
func (c *Client) Transcribe(ctx context.Context, input TranscriptionRequest) (TranscriptionResult, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return TranscriptionResult{}, err
	}
	key, wav := selected.APIKey, input.WAV
	contract, language, err := prepareTranscription(input.ModelProfile, input.CompatibilityProfile, input.Model, input.Language, input.Options)
	if err != nil {
		return TranscriptionResult{}, err
	}
	if len(wav) == 0 {
		return TranscriptionResult{}, &Error{Kind: KindInvalidFile, Message: "recording is empty"}
	}
	if len(wav) > 8<<20 {
		return TranscriptionResult{}, &Error{Kind: KindRequestTooLarge, Message: "recording exceeds 8 MiB"}
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	form := transcriptionForm{filename: "recording.wav", model: input.Model, language: language, options: input.Options, contract: contract}
	if err := form.write(mw, bytes.NewReader(wav)); err != nil {
		return TranscriptionResult{}, err
	}
	if err := mw.Close(); err != nil {
		return TranscriptionResult{}, err
	}
	payload := newRequestPayload(body.Bytes())
	defer payload.release()
	req, err := selected.postPayload(ctx, contract.Path, payload, mw.FormDataContentType(), "application/json")
	if err != nil {
		return TranscriptionResult{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return TranscriptionResult{}, requestFailure(err, ctx, "transcription request")
	}
	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return TranscriptionResult{}, responseFailure(err, ctx, "transcription request", "transcription response could not be read")
	}
	if len(bodyBytes) > maxResponse {
		return TranscriptionResult{}, &Error{Kind: KindResponseTooLarge, Message: "response exceeds 1 MiB"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The peer controls the response body and can reflect Authorization or
		// transcript data. Preserve only the status code across this boundary.
		return TranscriptionResult{}, &Error{Kind: KindHTTP, Status: resp.StatusCode, Message: "transcription request failed"}
	}
	result, err := decodeTranscriptionJSON(bodyBytes, key)
	if err != nil {
		return TranscriptionResult{}, err
	}
	text := strings.TrimSpace(result.Text)
	if key != "" && strings.Contains(text, key) {
		return TranscriptionResult{}, &Error{Kind: KindCredentialReflection, Message: "transcription response rejected"}
	}
	if input.ModelProfile == modelprofile.Nemotron35 {
		var detected string
		text, detected = modelprofile.StripNemotronLanguageTag(text)
		result.Metadata.DetectedLanguages = mergeLanguages(result.Metadata.DetectedLanguages, []string{detected})
	}
	if result.Metadata.RequestID == "" {
		result.Metadata.RequestID = metadataFromHeaders(resp.Header, key).RequestID
	}
	result.Text = text
	result.Metadata = sanitizeResponseMetadata(result.Metadata, key)
	return result, nil
}
