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

func Resolve(id ID, backend compatibility.ID, role compatibility.Role) (Contract, error) {
	if (id == Qwen3ASR || id == CohereTranscribe || id == VoxtralRealtime) && backend != compatibility.VLLM {
		return Contract{}, errors.New("this model profile requires the vLLM backend")
	}
	if (id == Nemotron35 || id == ParakeetTDT || id == MagpieTTS) && backend != compatibility.NeMoSpeechV1 {
		return Contract{}, errors.New("this model profile requires the NeMo-Speech.cpp backend")
	}
	if id == Qwen3TTS && backend != compatibility.VLLMOmni {
		return Contract{}, errors.New("Qwen3-TTS profile requires the vLLM-Omni backend")
	}
	p, err := definition(id, role)
	if err != nil {
		return Contract{}, err
	}
	wire, err := compatibility.Resolve(backend, role)
	if err != nil {
		return Contract{}, err
	}
	p.Capabilities = constrain(wire.Capabilities, p.Capabilities)
	p.Capabilities.NeMoTranscriptionControls = backend == compatibility.NeMoSpeechV1 && (id == Nemotron35 || id == ParakeetTDT)
	wire.Capabilities = p.Capabilities
	return Contract{Profile: p, Backend: wire}, nil
}
