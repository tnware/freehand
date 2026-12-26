package compatibility

import (
	"math"
	"strings"
	"testing"
)

func TestTranscriptionFieldsDoNotAssertBackendSupport(t *testing.T) {
	options := TranscriptionOptions{
		NeMo:   NeMoOptions{Normalize: true, EndpointingMilliseconds: 100},
		Prompt: "context", Hotwords: "name", TemperatureOverride: true, Temperature: 0.5,
	}
	if err := ValidateTranscriptionFields(options); err != nil {
		t.Fatalf("bounded fields rejected: %v", err)
	}
	if err := ValidateTranscriptionOptions(Generic, options); err == nil {
		t.Fatal("field validity bypassed backend restrictions")
	}
	options.NeMo = NeMoOptions{}
	if err := ValidateTranscriptionOptions(Generic, options); err == nil {
		t.Fatal("bounded hotwords admitted by unsupported backend")
	}
	if err := ValidateTranscriptionOptions(Speaches, options); err != nil {
		t.Fatalf("supported bounded fields rejected: %v", err)
	}
}

func TestTranscriptionFieldBoundsApplyToRequests(t *testing.T) {
	for _, fixture := range []struct {
		name    string
		options TranscriptionOptions
	}{
		{"prompt length", TranscriptionOptions{Prompt: strings.Repeat("a", MaxTranscriptionPromptBytes+1)}},
		{"prompt utf8", TranscriptionOptions{Prompt: string([]byte{0xff})}},
		{"prompt control", TranscriptionOptions{Prompt: "context\x00"}},
		{"hotwords length", TranscriptionOptions{Hotwords: strings.Repeat("a", MaxTranscriptionHotwordsBytes+1)}},
		{"hotwords utf8", TranscriptionOptions{Hotwords: string([]byte{0xff})}},
		{"hotwords control", TranscriptionOptions{Hotwords: "name\x00"}},
		{"negative temperature", TranscriptionOptions{Temperature: -0.1}},
		{"high temperature", TranscriptionOptions{Temperature: 1.1}},
		{"nan temperature", TranscriptionOptions{Temperature: math.NaN()}},
		{"infinite temperature", TranscriptionOptions{Temperature: math.Inf(1)}},
		{"endpointing", TranscriptionOptions{NeMo: NeMoOptions{EndpointingMilliseconds: 99}}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			if ValidateTranscriptionFields(fixture.options) == nil {
				t.Fatal("invalid fields admitted")
			}
			if ValidateTranscriptionOptions(Speaches, fixture.options) == nil {
				t.Fatal("invalid fields reached request admission")
			}
		})
	}
	valid := TranscriptionOptions{
		Prompt:      strings.Repeat("a", MaxTranscriptionPromptBytes),
		Hotwords:    strings.Repeat("a", MaxTranscriptionHotwordsBytes),
		Temperature: 1,
	}
	if err := ValidateTranscriptionFields(valid); err != nil {
		t.Fatalf("inclusive bounds rejected: %v", err)
	}
}
