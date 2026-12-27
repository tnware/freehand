package inference

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

const maxSpeechResponse = 32 << 20

// SpeechRequest selects a voice and optional model-specific controls.
// A successful request returns a complete mono or stereo PCM16 WAV.
type SpeechRequest struct {
	// Endpoint is the server to contact.
	Endpoint Endpoint
	// Options holds the language and speaking style where supported.
	Options modelprofile.SpeechOptions
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID
	// Model is the name the server knows the model by.
	Model string
	// Voice is a voice ID such as one from [Client.ListVoices].
	Voice string
	// Input is the text to speak.
	Input string
	// Speed defaults to 1. A fixed-speed model accepts only 0 or 1.
	Speed float64
}

// SynthesizeSpeech returns a complete mono or stereo PCM16 WAV recording
// for caller-managed playback. It rejects malformed recordings and responses
// larger than 32 MiB. If a server streamed the WAV with unknown-size markers
// (0xffffffff), the returned header contains the received sizes instead.
func (c *Client) SynthesizeSpeech(ctx context.Context, input SpeechRequest) ([]byte, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return nil, err
	}
	contract, speed, err := modelprofile.PrepareSpeech(input.ModelProfile, input.CompatibilityProfile, input.Voice, input.Speed, input.Options)
	if err != nil {
		return nil, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	if err := requireModel(contract, input.Model, "speech"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Input) == "" {
		return nil, &Error{Kind: KindInvalidSettings, Message: "speech input is empty"}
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
	}{Model: input.Model, Input: input.Input, Voice: input.Voice, ResponseFormat: "wav", Speed: speed}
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
	payload := newRequestPayload(body)
	defer payload.release()
	req, err := selected.postPayload(ctx, contract.Path, payload, "application/json", "audio/wav")
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, requestFailure(err, ctx, "speech generation")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, &Error{Kind: KindHTTP, Status: resp.StatusCode, Message: "speech generation request failed"}
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "json") || strings.Contains(contentType, "text/") {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, &Error{Kind: KindUnexpectedResponse, Message: "speech endpoint did not return audio"}
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxSpeechResponse+1))
	if err != nil {
		return nil, responseFailure(err, ctx, "speech generation", "speech audio could not be read")
	}
	if len(audio) > maxSpeechResponse {
		zeroBytes(audio)
		return nil, &Error{Kind: KindResponseTooLarge, Message: "speech audio exceeds 32 MiB"}
	}
	if len(audio) == 0 {
		return nil, &Error{Kind: KindEmptyResponse, Message: "speech endpoint returned no audio"}
	}
	resolveStreamedWAVSizes(audio)
	if err := pcm.ValidatePCM16WAV(audio); err != nil {
		clear(audio)
		return nil, &Error{Kind: KindUnexpectedResponse, Message: "speech endpoint did not return a complete PCM16 WAV recording"}
	}
	return audio, nil
}

// resolveStreamedWAVSizes replaces the 0xffffffff markers that an encoder
// writes when it cannot seek back to record the audio length. Call it only
// after the HTTP body ends without error. Its length supplies the real sizes,
// and strict validation still applies to the rest of the recording.
func resolveStreamedWAVSizes(wav []byte) {
	const unknown = math.MaxUint32
	le := binary.LittleEndian
	if len(wav) < 12 || le.Uint32(wav[4:]) != unknown {
		return
	}
	le.PutUint32(wav[4:], uint32(len(wav)-8))
	for rest := wav[12:]; len(rest) >= 8; {
		size := uint64(le.Uint32(rest[4:]))
		if string(rest[:4]) == "data" {
			if size == unknown {
				le.PutUint32(rest[4:], uint32(len(rest)-8))
			}
			return
		}
		next := 8 + size + size%2
		if next > uint64(len(rest)) {
			return
		}
		rest = rest[next:]
	}
}
