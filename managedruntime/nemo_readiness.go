package managedruntime

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const nemoDiarizationID = "diarization"

type nemoLoadedModel struct {
	ID, Capability     string
	SpeakerDiarization bool `json:"speaker_diarization"`
	WordTimestamps     bool `json:"word_timestamps"`
}

func nemoModelIdentities(models []nemoLoadedModel, speech, diarization bool) (string, string, error) {
	want := 1
	if speech {
		want++
	}
	if diarization {
		want++
	}
	invalid := errors.New("Managed speech returned an unexpected model identity.")
	if len(models) != want {
		return "", "", invalid
	}
	var asr, tts string
	var companion bool
	for _, model := range models {
		if strings.TrimSpace(model.ID) == "" || len(model.ID) > 512 || !utf8.ValidString(model.ID) || strings.IndexFunc(model.ID, unicode.IsControl) >= 0 {
			return "", "", invalid
		}
		switch model.Capability {
		case "transcription":
			if asr != "" || (diarization && (!model.SpeakerDiarization || !model.WordTimestamps)) {
				return "", "", invalid
			}
			asr = model.ID
		case "speech":
			if !speech || tts != "" {
				return "", "", invalid
			}
			tts = model.ID
		case "diarization":
			if !diarization || companion || model.ID != nemoDiarizationID {
				return "", "", invalid
			}
			companion = true
		default:
			return "", "", invalid
		}
	}
	if asr == "" || (speech && tts == "") || asr == tts ||
		companion != diarization || (companion && (asr == nemoDiarizationID || tts == nemoDiarizationID)) {
		return "", "", invalid
	}
	return asr, tts, nil
}
