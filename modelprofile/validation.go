package modelprofile

import (
	"errors"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/speechlanguage"
)

// ValidateLanguage checks selected and reported language against the qualified
// model behavior. It does not invent a language hint or rewrite a prompt.
func ValidateLanguage(id ID, role compatibility.Role, selected string, detected []string) error {
	if _, ok := familyProfile(id, role); ok {
		return validateFamilyLanguage(id, selected)
	}
	if id == Qwen3ASR && role == compatibility.Transcription {
		return validateQwenLanguage(selected)
	}
	p, err := definition(id, role)
	if err != nil {
		return err
	}
	if id == Nemotron35 {
		// An omitted language delegates automatic detection to the server.
		if selected == "" {
			return nil
		}
		return ValidateNemotron(selected, NemotronOptions{})
	}
	if p.Language == "" {
		return nil
	}
	accepts := func(value string) bool {
		if speechlanguage.Unspecified(value) {
			return p.AssumeUnknownLanguage == p.Language
		}
		return p.Language == "en" && speechlanguage.English(value)
	}
	if !accepts(selected) {
		return errors.New("model profile does not support the input language")
	}
	for _, value := range detected {
		if !accepts(value) {
			return errors.New("model profile does not support the input language")
		}
	}
	return nil
}

func ValidateTranscription(id ID, backend compatibility.ID, language string, options compatibility.TranscriptionOptions) error {
	if options.NeMo != (compatibility.NeMoOptions{}) && id != Nemotron35 && id != ParakeetTDT {
		return errors.New("NeMo transcription controls require a qualified NeMo model profile")
	}
	if options.Vocabulary != "" || options.VocabularyBoost != 0 {
		if VocabularyMode(id, backend, false) != "speech-contexts" {
			return errors.New("speech contexts require the qualified Nemotron and NeMo profiles")
		}
		if err := ValidateNemotron("auto", NemotronOptions{Vocabulary: options.Vocabulary, Boost: options.VocabularyBoost}); err != nil {
			return err
		}
	}
	c, err := Resolve(id, backend, compatibility.Transcription)
	if err != nil {
		return err
	}
	if err = compatibility.ValidateTranscriptionOptions(backend, options); err != nil {
		return err
	}
	if (options.Prompt != "" && !c.Capabilities.TranscriptionPrompt) || (options.Hotwords != "" && !c.Capabilities.TranscriptionHotwords) || (options.TemperatureOverride && !c.Capabilities.TranscriptionTemperature) {
		return errors.New("transcription options are unavailable for this model profile")
	}
	if !speechlanguage.Unspecified(language) && !c.Capabilities.LanguageHint {
		return errors.New("language hints are unavailable for this model profile")
	}
	return ValidateLanguage(id, compatibility.Transcription, language, nil)
}

func ValidateCleanup(id ID, backend compatibility.ID, options compatibility.CleanupOptions) error {
	c, err := Resolve(id, backend, compatibility.PostProcessing)
	if err != nil {
		return err
	}
	if err = compatibility.ValidateCleanupOptions(backend, options); err != nil {
		return err
	}
	if (options.LimitOutputTokens && !c.Capabilities.CleanupOutputLimit) || (options.DisableReasoning && !c.Capabilities.CleanupDisableReasoning) {
		return errors.New("cleanup options are unavailable for this model profile")
	}
	return nil
}

func ValidateSpeech(id ID, backend compatibility.ID, speed float64) error {
	c, err := Resolve(id, backend, compatibility.Speech)
	if err != nil {
		return err
	}
	if speed != 0 && speed != 1 && !c.Capabilities.SpeechSpeed {
		return errors.New("speech speed is unavailable for this model profile")
	}
	return nil
}
