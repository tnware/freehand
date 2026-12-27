package compatibility

import (
	"errors"
	"math"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxTranscriptionPromptBytes limits [TranscriptionOptions.Prompt].
	MaxTranscriptionPromptBytes = 8192
	// MaxTranscriptionHotwordsBytes limits [TranscriptionOptions.Hotwords].
	MaxTranscriptionHotwordsBytes = 2048
)

// TranscriptionOptions is a value-only snapshot of optional request controls.
// TemperatureOverride distinguishes an explicit zero from the server default.
type TranscriptionOptions struct {
	// NeMo holds controls that only NeMo-Speech.cpp accepts.
	NeMo NeMoOptions `json:"nemo"`
	// Vocabulary lists phrases for Nemotron to favor, one per line. It is
	// request-only and excluded from JSON serialization.
	Vocabulary string `json:"-"`
	// VocabularyBoost sets how strongly to favor Vocabulary, from 0 to 5.
	VocabularyBoost float64 `json:"-"`
	// Prompt gives the model context, such as names or earlier text.
	Prompt string `json:"prompt"`
	// Hotwords lists words to favor on servers that accept them.
	Hotwords string `json:"hotwords"`
	// TemperatureOverride sends Temperature instead of the server's default.
	TemperatureOverride bool `json:"temperatureOverride"`
	// Temperature is between 0 and 1. It is ignored without the override.
	Temperature float64 `json:"temperature"`
}

// ValidateTranscriptionOptions checks field bounds and backend support.
// Errors describe the field, never the user-provided contents.
func ValidateTranscriptionOptions(id ID, options TranscriptionOptions) error {
	contract, err := Resolve(id, Transcription)
	if err != nil {
		return err
	}
	return contract.ValidateTranscriptionOptions(options)
}

// ValidateTranscriptionOptions checks the fields against this wire contract.
// A model profile may narrow the capabilities before calling this method.
func (contract Contract) ValidateTranscriptionOptions(options TranscriptionOptions) error {
	if err := ValidateTranscriptionFields(options); err != nil {
		return err
	}
	if options.NeMo != (NeMoOptions{}) && contract.ID != NeMoSpeechV1 {
		return errors.New("NeMo transcription controls require the NeMo-Speech.cpp backend")
	}
	if options.Prompt != "" && !contract.Capabilities.TranscriptionPrompt {
		return errors.New("transcription context is unavailable for this profile")
	}
	if options.Hotwords != "" && !contract.Capabilities.TranscriptionHotwords {
		return errors.New("transcription hotwords are unavailable for this backend profile")
	}
	if options.TemperatureOverride && !contract.Capabilities.TranscriptionTemperature {
		return errors.New("transcription temperature is unavailable for this profile")
	}
	return nil
}

// ValidateTranscriptionFields checks bounded text, numeric values, and NeMo
// controls independently of backend or model support. Recognition vocabulary
// requires its model-specific validation in modelprofile. Request admission must
// also use ValidateTranscriptionOptions and the selected model contract.
func ValidateTranscriptionFields(options TranscriptionOptions) error {
	if err := options.NeMo.Validate(); err != nil {
		return err
	}
	if !validHint(options.Prompt, MaxTranscriptionPromptBytes) {
		return errors.New("transcription context must be valid text of at most 8192 UTF-8 bytes without control characters other than tabs and newlines")
	}
	if !validHint(options.Hotwords, MaxTranscriptionHotwordsBytes) {
		return errors.New("transcription hotwords must be valid text of at most 2048 UTF-8 bytes without control characters other than tabs and newlines")
	}
	if math.IsNaN(options.Temperature) || math.IsInf(options.Temperature, 0) || options.Temperature < 0 || options.Temperature > 1 {
		return errors.New("transcription temperature must be a finite number between 0 and 1")
	}
	return nil
}

func validHint(value string, maximum int) bool {
	if len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) && char != '\n' && char != '\r' && char != '\t' {
			return false
		}
	}
	return true
}
