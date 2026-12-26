package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

const maxSpeechResponse = 32 << 20

type SpeechRequest struct {
	Endpoint             Endpoint
	Options              modelprofile.SpeechOptions
	ModelProfile         modelprofile.ID
	CompatibilityProfile compatibility.ID
	Model                string
	Voice                string
	Input                string
	Speed                float64
}

// SynthesizeSpeech invokes the standard OpenAI-compatible speech endpoint.
// It requests buffered WAV so hosts do not need a compressed-audio decoder.
func (c *Client) SynthesizeSpeech(ctx context.Context, input SpeechRequest) ([]byte, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return nil, err
	}
	base, key := selected.BaseURL, selected.APIKey
	contract, err := resolveContract(input.ModelProfile, input.CompatibilityProfile, compatibility.Speech)
	if err != nil {
		return nil, err
	}
	if err := modelprofile.ValidateSpeechOptions(input.ModelProfile, input.CompatibilityProfile, input.Voice, input.Options); err != nil {
		return nil, &Error{Kind: "invalid_settings", Message: err.Error()}
	}
	if input.Speed != 1 && !contract.Capabilities.SpeechSpeed {
		return nil, &Error{Kind: "invalid_settings", Message: "speech speed is unavailable for this profile"}
	}
	request := struct {
		Language       string  `json:"language,omitempty"`
		Instructions   string  `json:"instructions,omitempty"`
		TaskType       string  `json:"task_type,omitempty"`
		Model          string  `json:"model"`
		Input          string  `json:"input"`
		Voice          string  `json:"voice"`
		ResponseFormat string  `json:"response_format"`
		Speed          float64 `json:"speed"`
		Stream         *bool   `json:"stream,omitempty"`
	}{Model: input.Model, Input: input.Input, Voice: input.Voice, ResponseFormat: "wav", Speed: input.Speed}
	if input.ModelProfile == modelprofile.Qwen3TTS {
		request.Language = modelprofile.QwenSpeechLanguageName(input.Options.Language)
		request.Instructions = input.Options.Instructions
		request.TaskType = "CustomVoice"
	}
	if input.ModelProfile == modelprofile.MagpieTTS {
		request.Language = input.Options.Language
	}
	if contract.ID == compatibility.KokoroFastAPI || contract.ID == compatibility.VLLMOmni {
		buffered := false
		request.Stream = &buffered
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	defer zeroBytes(body)
	u, err := endpoint(base, contract.Path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/wav, audio/*")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for name, value := range selected.Headers {
		req.Header.Set(name, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, requestFailure(err, ctx, "speech generation")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, &Error{Kind: "http", Status: resp.StatusCode, Message: "speech generation request failed"}
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "json") || strings.Contains(contentType, "text/") {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, &Error{Kind: "unexpected_response", Message: "speech endpoint did not return audio"}
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxSpeechResponse+1))
	if err != nil {
		return nil, &Error{Kind: "response", Message: "speech audio could not be read"}
	}
	if len(audio) > maxSpeechResponse {
		zeroBytes(audio)
		return nil, &Error{Kind: "response_too_large", Message: "speech audio exceeds 32 MiB"}
	}
	if len(audio) == 0 {
		return nil, &Error{Kind: "empty_response", Message: "speech endpoint returned no audio"}
	}
	return audio, nil
}
