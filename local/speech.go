package local

import (
	"context"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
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
	return e.client.SynthesizeSpeech(ctx, inference.SpeechRequest{
		Endpoint:             inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true},
		Model:                ep.Model,
		CompatibilityProfile: ep.Contract.CompatibilityProfile,
		ModelProfile:         ep.Contract.ModelProfile,
		Voice:                ep.Voice(request.Voice),
		Input:                request.Input,
		Options:              modelprofile.SpeechOptions{Language: request.Language},
	})
}
