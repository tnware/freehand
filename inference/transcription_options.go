package inference

import (
	"encoding/json"
	"mime/multipart"
	"strconv"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

func validateTranscriptionOptions(profile modelprofile.ID, backend compatibility.ID, options compatibility.TranscriptionOptions) error {
	if err := modelprofile.ValidateTranscription(profile, backend, "", options); err != nil {
		return &Error{Kind: "invalid_settings", Message: err.Error()}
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
