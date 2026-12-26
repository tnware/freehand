// Package modelprofile owns explicit, qualified model behavior independently
// of server adapters. Generic is a permissive baseline, not model discovery.
package modelprofile

import (
	"errors"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/speechlanguage"
)

type ID string

const (
	Generic ID = "generic"
	S1Mini  ID = "s1-mini"
)

// Profile describes a model/backend combination without request contents. Its
// capabilities are the intersection, never an assertion about an inventory ID.
type Profile struct {
	Voices                []string                   `json:"voices,omitempty"`
	ID                    ID                         `json:"id"`
	Name                  string                     `json:"name"`
	Description           string                     `json:"description"`
	Language              string                     `json:"language,omitempty"`
	AssumeUnknownLanguage string                     `json:"assumeUnknownLanguage,omitempty"`
	ReasoningOffRequired  bool                       `json:"reasoningOffRequired"`
	Capabilities          compatibility.Capabilities `json:"capabilities"`
	Languages             []speechlanguage.Option    `json:"languages,omitempty"`
	RealtimeLanguageHint  bool                       `json:"realtimeLanguageHint,omitempty"`
}

// Contract retains the backend path/response encoding, but narrows request
// capabilities through a model behavior profile.
type Contract struct {
	Profile
	Backend compatibility.Contract
}

func Effective(id ID) ID {
	if id == "" {
		return Generic
	}
	return id
}

func definition(id ID, role compatibility.Role) (Profile, error) {
	id = Effective(id)
	if p, ok := familyProfile(id, role); ok {
		return p, nil
	}
	if id == MagpieTTS && role == compatibility.Speech {
		return magpieTTSProfile(), nil
	}
	if id == Qwen3TTS && role == compatibility.Speech {
		return qwenTTSProfile(), nil
	}
	if id == Qwen3ASR && (role == compatibility.Transcription || role == compatibility.Realtime) {
		return qwenProfile(role), nil
	}
	if role == compatibility.Realtime || (role == compatibility.Transcription && id == Nemotron35) {
		if id != Nemotron35 {
			return Profile{}, errors.New("choose the qualified Nemotron 3.5 streaming model profile")
		}
		return Profile{ID: id, Name: "Nemotron 3.5 ASR streaming", Description: "32 base-model locales and vocabulary boosting. Live text is provisional until finalized.", Languages: NemotronLanguages(), RealtimeLanguageHint: true, Capabilities: compatibility.Capabilities{LanguageHint: true, Realtime: true}}, nil
	}
	p := Profile{ID: id, Name: "Generic"}
	switch role {
	case compatibility.Transcription:
		p.Description = "Standard transcription behavior. Language, context, temperature, and streaming depend on your server and model; no model-specific support is assumed."
		p.Capabilities = compatibility.Capabilities{LanguageHint: true, FileStreaming: true, TranscriptionPrompt: true, TranscriptionHotwords: true, TranscriptionTemperature: true}
	case compatibility.PostProcessing:
		p.Description = "Standard chat cleanup with your own instruction. Generation controls depend on your backend and model."
		p.Capabilities = compatibility.Capabilities{CleanupOutputLimit: true, CleanupDisableReasoning: true}
	case compatibility.Speech:
		p.Description = "Standard WAV speech generation with a provider voice ID. Available voices, languages, and speed depend on your server and model."
		p.Capabilities = compatibility.Capabilities{SpeechSpeed: true}
	default:
		return Profile{}, errors.New("model profile operation is invalid")
	}
	if id == Generic {
		return p, nil
	}
	if role == compatibility.PostProcessing && id == S1Mini {
		p.Name = "S1-mini by Superwhisper"
		p.Description = "English-only cleanup with a fixed prompt and trained output controls. Reasoning must be off; unknown input language is assumed English."
		p.Language = "en"
		p.AssumeUnknownLanguage = "en"
		p.ReasoningOffRequired = true
		return p, nil
	}
	return Profile{}, errors.New("model profile is not supported for this operation")
}
