package modelprofile

import (
	"errors"
	"math"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/speechlanguage"
)

// ValidateLanguage checks selected and reported language against the qualified
// model behavior. It does not invent a language hint or rewrite a prompt.
func ValidateLanguage(id ID, role compatibility.Role, selected string, detected []string) error {
	d, ok := lookup(id, role)
	if !ok {
		return errors.New("model profile is not supported for this operation")
	}
	return validateLanguage(d.build(), role, selected, detected)
}

func validateLanguage(p Profile, role compatibility.Role, selected string, detected []string) error {
	if err := speechlanguage.Validate(selected); err != nil {
		return err
	}
	if p.ID == Nemotron35 {
		// An omitted language delegates automatic detection to the server.
		if selected == "" {
			return nil
		}
		return ValidateNemotron(selected, NemotronOptions{})
	}
	if role == compatibility.Realtime && !p.Capabilities.LanguageHint && selected != "" && selected != speechlanguage.Automatic {
		return errors.New("this realtime profile detects language automatically")
	}
	if role == compatibility.Transcription && len(p.Languages) > 0 && !speechlanguage.Unspecified(selected) {
		for _, option := range p.Languages {
			if selected == option.Code {
				return nil
			}
		}
		return errors.New("choose a language supported by the selected transcription profile")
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

// ValidateTranscription applies the same validation as the completed and file clients.
func ValidateTranscription(id ID, backend compatibility.ID, language string, options compatibility.TranscriptionOptions) error {
	_, _, err := PrepareTranscription(id, backend, language, options)
	return err
}

// PrepareTranscription validates the selected options and returns the narrowed
// server contract and its exact language field. An empty field is omitted.
func PrepareTranscription(id ID, backend compatibility.ID, language string, options compatibility.TranscriptionOptions) (compatibility.Contract, string, error) {
	c, err := Resolve(id, backend, compatibility.Transcription)
	if err != nil {
		return compatibility.Contract{}, "", err
	}
	if err := validateControls(c, options); err != nil {
		return compatibility.Contract{}, "", err
	}
	if err := validateLanguage(c.Profile, compatibility.Transcription, language, nil); err != nil {
		return compatibility.Contract{}, "", err
	}
	field, err := c.Backend.TranscriptionLanguage(language)
	if err != nil {
		return compatibility.Contract{}, "", err
	}
	return c.Backend, field, nil
}

func validateControls(c Contract, options compatibility.TranscriptionOptions) error {
	if err := c.Backend.ValidateTranscriptionOptions(options); err != nil {
		return err
	}
	caps := c.Capabilities
	if options.NeMo != (compatibility.NeMoOptions{}) && !caps.NeMoTranscriptionControls {
		return errors.New("NeMo transcription controls require a qualified NeMo model profile")
	}
	if options.Vocabulary != "" || options.VocabularyBoost != 0 {
		if c.ID != Nemotron35 {
			return errors.New("speech contexts require the qualified Nemotron and NeMo profiles")
		}
		if err := ValidateNemotronOptions(NemotronOptions{Vocabulary: options.Vocabulary, Boost: options.VocabularyBoost}); err != nil {
			return err
		}
	}
	return nil
}

// ValidateCleanup checks whether the model and server accept the requested chat controls.
func ValidateCleanup(id ID, backend compatibility.ID, options compatibility.CleanupOptions) error {
	_, err := PrepareCleanup(id, backend, options)
	return err
}

// PrepareCleanup validates generation controls against the effective chat contract.
func PrepareCleanup(id ID, backend compatibility.ID, options compatibility.CleanupOptions) (compatibility.Contract, error) {
	c, err := Resolve(id, backend, compatibility.PostProcessing)
	if err != nil {
		return compatibility.Contract{}, err
	}
	if err := c.Backend.ValidateCleanupOptions(options); err != nil {
		return compatibility.Contract{}, err
	}
	return c.Backend, nil
}

// ValidateSpeech checks a speed override independently of voice and style controls.
func ValidateSpeech(id ID, backend compatibility.ID, speed float64) error {
	c, err := Resolve(id, backend, compatibility.Speech)
	if err != nil {
		return err
	}
	return validateSpeed(c, speed)
}

func validateSpeed(c Contract, speed float64) error {
	if speed < 0 || math.IsInf(speed, 0) || math.IsNaN(speed) {
		return errors.New("speech speed must be finite and positive or zero for the default")
	}
	if speed != 0 && speed != 1 && !c.Capabilities.SpeechSpeed {
		return errors.New("speech speed is unavailable for this model profile")
	}
	return nil
}
