package modelprofile

import (
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/speechlanguage"
)

const (
	// Nemotron3Diarization measures activity for up to eight speakers on
	// NeMo-Speech.cpp.
	Nemotron3Diarization ID = "nemotron-3-diarization"
	// Sortformer measures activity for up to four speakers on NeMo-Speech.cpp.
	Sortformer ID = "sortformer-4spk-v2"
	// ParakeetTDT transcribes files in 25 languages on NeMo-Speech.cpp.
	ParakeetTDT ID = "parakeet-tdt-v3"
	// CohereTranscribe transcribes files in 14 languages on vLLM.
	CohereTranscribe ID = "cohere-transcribe"
	// VoxtralRealtime transcribes files and live audio on vLLM, and live
	// audio only on llama.cpp.
	VoxtralRealtime ID = "voxtral-realtime"
)

func nemotronDiarizationProfile() Profile {
	return Profile{ID: Nemotron3Diarization, Name: "Nemotron 3 Diarization", MaxSpeakers: 8,
		Description: "Speaker activity for up to eight speakers in one recording."}
}

func sortformerProfile() Profile {
	return Profile{ID: Sortformer, Name: "Streaming Sortformer v2", MaxSpeakers: 4,
		Description: "Speaker activity for up to four speakers in one recording."}
}

func parakeetProfile() Profile {
	p := Profile{ID: ParakeetTDT}
	p.Capabilities.FileDiarization = true
	p.Capabilities.NeMoTranscriptionControls = true
	p.Name = "Parakeet TDT v3"
	p.Description = "Transcribe recordings and audio files in 25 languages with automatic language detection and punctuation. NeMo-Speech.cpp uses completed audio for this model."
	p.Languages = []speechlanguage.Option{{Code: "auto", Label: "Automatic detection"}}
	return p
}

func cohereProfile() Profile {
	p := Profile{ID: CohereTranscribe}
	p.Name = "Cohere Transcribe"
	p.Description = "Completed transcription in 14 languages. Select the spoken language; the server default is English. vLLM adds punctuation automatically."
	p.Capabilities = compatibility.Capabilities{LanguageHint: true, FileStreaming: true, TranscriptionTemperature: true}
	p.Languages = []speechlanguage.Option{
		{Code: "auto", Label: "Server default (English)"},
		{Code: "en", Label: "English"}, {Code: "fr", Label: "French"}, {Code: "de", Label: "German"},
		{Code: "it", Label: "Italian"}, {Code: "es", Label: "Spanish"}, {Code: "pt", Label: "Portuguese"},
		{Code: "el", Label: "Greek"}, {Code: "nl", Label: "Dutch"}, {Code: "pl", Label: "Polish"},
		{Code: "zh", Label: "Chinese"}, {Code: "ja", Label: "Japanese"}, {Code: "ko", Label: "Korean"},
		{Code: "vi", Label: "Vietnamese"}, {Code: "ar", Label: "Arabic"},
	}
	return p
}

func voxtralProfile() Profile {
	p := Profile{ID: VoxtralRealtime}
	p.Name = "Voxtral Mini Realtime"
	p.Description = "Voxtral Mini 4B Realtime on vLLM. Receive live results or transcribe completed recordings with automatic language detection."
	p.Capabilities = compatibility.Capabilities{Realtime: true}
	p.Languages = []speechlanguage.Option{{Code: "auto", Label: "Automatic detection"}}
	return p
}

// llama.cpp serves this model through its live connection only.
func voxtralLlamaProfile() Profile {
	p := voxtralProfile()
	p.Description = "Voxtral Mini 4B Realtime on llama.cpp. Writes text while you speak and detects the language. It cannot transcribe audio files."
	// The model uses 12.5 tokens for a second of audio, text included. The
	// managed runtime loads it with 8192.
	p.MaxRealtimeSeconds = 600
	return p
}
