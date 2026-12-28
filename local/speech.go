package local

import (
	"context"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/modelprofile"
)

// SpeechRequest selects text and a voice for the configured speech model.
type SpeechRequest struct {
	// Input is the text to speak.
	Input string
	// Voice is the original voice name selected by the caller.
	Voice string
	// Language is an optional locale supported by the model.
	Language string
}

// SynthesizeSpeech returns a complete PCM16 WAV for caller-owned playback.
// Set [Options.SpeechModel] at setup and startup. The engine applies any
// voice correction required by the loaded revision only to this request.
func (e *Engine) SynthesizeSpeech(ctx context.Context, request SpeechRequest) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := e.requestContext(ctx)
	defer cancel()
	ep, err := e.resolve(compatibility.Speech)
	if err != nil {
		return nil, err
	}
	req, err := SpeechRequestFor(ep, inference.SpeechRequest{
		Voice:   request.Voice,
		Input:   request.Input,
		Options: modelprofile.SpeechOptions{Language: request.Language},
	})
	if err != nil {
		return nil, err
	}
	return e.client.SynthesizeSpeech(ctx, req)
}

// SpeechRequestFor prepares speech for a host that shares a runtime manager.
// Pass a fresh speech endpoint and the original voice name. Only input, voice,
// speed and speech options are used. Transport settings, including any remote
// credentials, are replaced. The loaded revision determines the wire voice.
func SpeechRequestFor(ep managedruntime.ResolvedEndpoint, request inference.SpeechRequest) (inference.SpeechRequest, error) {
	if err := ep.Validate(compatibility.Speech); err != nil {
		return inference.SpeechRequest{}, err
	}
	return inference.SpeechRequest{
		Endpoint:             inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true},
		Model:                ep.Model,
		CompatibilityProfile: ep.Contract.CompatibilityProfile,
		ModelProfile:         ep.Contract.ModelProfile,
		Voice:                ep.Voice(request.Voice),
		Input:                request.Input,
		Options:              request.Options,
		Speed:                request.Speed,
	}, nil
}
