package modelprofile

import (
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/speechlanguage"
)

// ID selects a set of model behavior rules for a request.
type ID string

const (
	// Generic assumes no model-specific behavior.
	Generic ID = "generic"
	// S1Mini is an English text cleanup model with a fixed prompt. See
	// [BuildS1MiniPrompts].
	S1Mini ID = "s1-mini"
)

// Profile describes a model/backend combination without request contents. Its
// capabilities are the intersection, never an assertion about an inventory ID.
type Profile struct {
	// Voices lists the model's built-in voices, if it has a fixed set.
	Voices []string `json:"voices,omitempty"`
	// ID is the value to save and send back.
	ID ID `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Description is a short explanation for display.
	Description string `json:"description"`
	// Language is the only language the model accepts, or empty.
	Language string `json:"language,omitempty"`
	// AssumeUnknownLanguage is the language to assume when none is known, or
	// empty.
	AssumeUnknownLanguage string `json:"assumeUnknownLanguage,omitempty"`
	// ReasoningOffRequired means requests must disable reasoning.
	ReasoningOffRequired bool `json:"reasoningOffRequired"`
	// Capabilities says which request options are allowed.
	Capabilities compatibility.Capabilities `json:"capabilities"`
	// Languages lists the languages a caller can choose from.
	Languages []speechlanguage.Option `json:"languages,omitempty"`
	// RealtimeLanguageHint means a live session can name its language.
	RealtimeLanguageHint bool `json:"realtimeLanguageHint,omitempty"`
	// MaxRealtimeSeconds is the longest live recording the model can follow, or
	// zero for no known limit. Stop capture in time: a server that runs out of
	// context ends the session, and its text is then incomplete.
	MaxRealtimeSeconds int `json:"maxRealtimeSeconds,omitempty"`
	// MaxSpeakers is how many speakers a diarizer distinguishes in one
	// recording, or zero for models that do not measure speaker activity.
	MaxSpeakers int `json:"maxSpeakers,omitempty"`
}

// Contract retains the backend path/response encoding, but narrows request
// capabilities through a model behavior profile.
type Contract struct {
	// Profile is the model's behavior on this server.
	Profile
	// Backend is the server contract, limited to what the model supports.
	Backend compatibility.Contract
}

// Effective maps an empty ID to [Generic] and preserves explicit selections.
func Effective(id ID) ID {
	if id == "" {
		return Generic
	}
	return id
}

func genericTranscription() Profile {
	return Profile{ID: Generic, Name: "Generic", Description: "Standard transcription behavior. Language, context, temperature, and streaming depend on your server and model; no model-specific support is assumed.",
		Capabilities: compatibility.Capabilities{LanguageHint: true, FileStreaming: true, TranscriptionPrompt: true, TranscriptionHotwords: true, TranscriptionTemperature: true}}
}

func genericSpeech() Profile {
	return Profile{ID: Generic, Name: "Generic", Description: "Standard WAV speech generation with a provider voice ID. Available voices, languages, and speed depend on your server and model.",
		Capabilities: compatibility.Capabilities{SpeechSpeed: true}}
}

func genericCleanup() Profile {
	return Profile{ID: Generic, Name: "Generic", Description: "Standard chat cleanup with your own instruction. Generation controls depend on your backend and model.",
		Capabilities: compatibility.Capabilities{CleanupOutputLimit: true, CleanupDisableReasoning: true}}
}
