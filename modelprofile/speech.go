package modelprofile

import (
	"errors"
	"slices"
	"unicode"
	"unicode/utf8"

	"go.tnw.sh/freehand/compatibility"
)

// SpeechOptions selects a synthesis language and style where supported.
// Leave both fields empty to use the selected profile's defaults.
type SpeechOptions struct {
	// Language is the language to speak, or empty for the default.
	Language string `json:"language"`
	// Instructions describes the speaking style.
	Instructions string `json:"instructions"`
}

// PrepareSpeech validates all speech settings and resolves zero speed to normal playback.
func PrepareSpeech(id ID, backend compatibility.ID, voice string, speed float64, options SpeechOptions) (compatibility.Contract, float64, error) {
	c, err := Resolve(id, backend, compatibility.Speech)
	if err != nil {
		return compatibility.Contract{}, 0, err
	}
	if err := validateSpeechOptions(c, voice, options); err != nil {
		return compatibility.Contract{}, 0, err
	}
	if err := validateSpeed(c, speed); err != nil {
		return compatibility.Contract{}, 0, err
	}
	if speed == 0 {
		speed = 1
	}
	return c.Backend, speed, nil
}

// ValidateSpeechOptions checks model-specific voice, language, and style rules.
// Use [PrepareSpeech] to check speed in the same call.
func ValidateSpeechOptions(id ID, backend compatibility.ID, voice string, options SpeechOptions) error {
	c, err := Resolve(id, backend, compatibility.Speech)
	if err != nil {
		return err
	}
	return validateSpeechOptions(c, voice, options)
}

func validateSpeechOptions(c Contract, voice string, options SpeechOptions) error {
	id := c.ID
	if options.Instructions != "" && !c.Capabilities.SpeechInstructions {
		return errors.New("style instructions are unavailable for this speech profile")
	}
	if options.Language != "" && !c.Capabilities.SpeechLanguage {
		return errors.New("language selection is unavailable for this speech profile")
	}
	if !utf8.ValidString(options.Instructions) || utf8.RuneCountInString(options.Instructions) > 500 {
		return errors.New("speech instructions must be valid text of at most 500 characters")
	}
	for _, r := range options.Instructions {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return errors.New("speech instructions contain unsupported control characters")
		}
	}
	if id == MagpieTTS {
		return validateMagpieOptions(voice, options)
	}
	if id == Qwen3TTS {
		if QwenSpeechLanguageName(options.Language) == "" {
			return errors.New("choose one of the ten Qwen3-TTS languages")
		}
		// CustomVoice uses the checkpoint's trained speaker IDs. Uploaded voices
		// invoke a different Base model task and are not this profile's contract.
		if voice != "" && !slices.Contains(c.Voices, voice) {
			return errors.New("choose a Qwen3-TTS CustomVoice speaker")
		}
	}
	return nil
}
