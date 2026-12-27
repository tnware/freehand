package inference

import (
	"encoding/json"
	"mime/multipart"
	"strconv"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

func prepareTranscription(profile modelprofile.ID, backend compatibility.ID, model, language string, options compatibility.TranscriptionOptions) (compatibility.Contract, string, error) {
	contract, field, err := modelprofile.PrepareTranscription(profile, backend, language, options)
	if err != nil {
		return compatibility.Contract{}, "", &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	if err := requireModel(contract, model, "transcription"); err != nil {
		return compatibility.Contract{}, "", err
	}
	return contract, field, nil
}

// requireModel rejects a missing name unless the server ignores it.
func requireModel(contract compatibility.Contract, model, task string) error {
	if !contract.Capabilities.ServerLoadedModel && strings.TrimSpace(model) == "" {
		return &Error{Kind: KindInvalidSettings, Message: "choose a " + task + " model"}
	}
	return nil
}

func writeTranscriptionOptions(mw *multipart.Writer, options compatibility.TranscriptionOptions) error {
	if options.Vocabulary != "" {
		value, err := json.Marshal([]struct {
			Phrases []string `json:"phrases"`
			Boost   float64  `json:"boost"`
		}{{Phrases: strings.Split(options.Vocabulary, "\n"), Boost: options.VocabularyBoost}})
		if err != nil {
			return err
		}
		if err = mw.WriteField("speech_contexts", string(value)); err != nil {
			return err
		}
	}
	if options.Prompt != "" {
		if err := mw.WriteField("prompt", options.Prompt); err != nil {
			return err
		}
	}
	if options.Hotwords != "" {
		if err := mw.WriteField("hotwords", options.Hotwords); err != nil {
			return err
		}
	}
	if options.TemperatureOverride {
		return mw.WriteField("temperature", strconv.FormatFloat(options.Temperature, 'f', -1, 64))
	}
	return nil
}
