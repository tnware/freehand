package modelprofile

import (
	"errors"

	"go.tnw.sh/freehand/compatibility"
)

// constrain preserves transport facts (routes/event encoding/server-loaded
// models). Only user-facing model capabilities participate in the intersection.
func constrain(backend, model compatibility.Capabilities) compatibility.Capabilities {
	backend.Realtime = backend.Realtime && model.Realtime
	backend.LanguageHint = backend.LanguageHint && model.LanguageHint
	backend.FileDiarization = backend.FileDiarization && model.FileDiarization
	backend.FileStreaming = backend.FileStreaming && model.FileStreaming
	backend.TranscriptionPrompt = backend.TranscriptionPrompt && model.TranscriptionPrompt
	backend.TranscriptionHotwords = backend.TranscriptionHotwords && model.TranscriptionHotwords
	backend.TranscriptionTemperature = backend.TranscriptionTemperature && model.TranscriptionTemperature
	backend.CleanupOutputLimit = backend.CleanupOutputLimit && model.CleanupOutputLimit
	backend.CleanupDisableReasoning = backend.CleanupDisableReasoning && model.CleanupDisableReasoning
	backend.SpeechSpeed = backend.SpeechSpeed && model.SpeechSpeed
	backend.SpeechInstructions = backend.SpeechInstructions && model.SpeechInstructions
	backend.SpeechLanguage = backend.SpeechLanguage && model.SpeechLanguage
	return backend
}

// Resolve returns the intersection of the model's behavior and the selected wire contract.
func Resolve(id ID, backend compatibility.ID, role compatibility.Role) (Contract, error) {
	d, ok := lookup(id, role)
	if !ok {
		return Contract{}, errors.New("model profile is not supported for this operation")
	}
	for _, row := range definitions {
		if row.id == d.id && row.role == role && row.backend == backend {
			d = row
		}
	}
	if d.backend != "" && d.backend != backend {
		return Contract{}, errors.New("model profile requires the " + string(d.backend) + " backend")
	}
	wire, err := compatibility.Resolve(backend, role)
	if err != nil {
		return Contract{}, err
	}
	p := d.build()
	controls := backend == compatibility.NeMoSpeechV1 && p.Capabilities.NeMoTranscriptionControls
	p.Capabilities = constrain(wire.Capabilities, p.Capabilities)
	p.Capabilities.NeMoTranscriptionControls = controls
	wire.Capabilities = p.Capabilities
	return Contract{Profile: p, Backend: wire}, nil
}
