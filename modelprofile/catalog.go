package modelprofile

import "go.tnw.sh/freehand/compatibility"

// One row per executable role and server, in presentation order. A blank backend
// allows any server implementing that role. Each builder returns fresh nested slices.
type modelDefinition struct {
	id      ID
	role    compatibility.Role
	backend compatibility.ID
	build   func() Profile
}

var definitions = []modelDefinition{
	{Generic, compatibility.Transcription, "", genericTranscription},
	{Generic, compatibility.Speech, "", genericSpeech},
	{Generic, compatibility.PostProcessing, "", genericCleanup},
	{S1Mini, compatibility.PostProcessing, "", s1MiniProfile},
	{Nemotron35, compatibility.Transcription, compatibility.NeMoSpeechV1, nemotronProfile},
	{Nemotron35, compatibility.Realtime, compatibility.NeMoSpeechV1, nemotronProfile},
	{ParakeetTDT, compatibility.Transcription, compatibility.NeMoSpeechV1, parakeetProfile},
	{Nemotron3Diarization, compatibility.Diarization, compatibility.NeMoSpeechV1, nemotronDiarizationProfile},
	{Sortformer, compatibility.Diarization, compatibility.NeMoSpeechV1, sortformerProfile},
	{MagpieTTS, compatibility.Speech, compatibility.NeMoSpeechV1, magpieTTSProfile},
	{Qwen3ASR, compatibility.Transcription, compatibility.VLLM, func() Profile { return qwenProfile(compatibility.Transcription) }},
	{Qwen3ASR, compatibility.Realtime, compatibility.VLLM, func() Profile { return qwenProfile(compatibility.Realtime) }},
	{Qwen3ASR, compatibility.Transcription, compatibility.LlamaCPP, qwenLlamaProfile},
	{CohereTranscribe, compatibility.Transcription, compatibility.VLLM, cohereProfile},
	{VoxtralRealtime, compatibility.Transcription, compatibility.VLLM, voxtralProfile},
	{VoxtralRealtime, compatibility.Realtime, compatibility.VLLM, voxtralProfile},
	{VoxtralRealtime, compatibility.Realtime, compatibility.LlamaCPP, voxtralLlamaProfile},
	{Qwen3TTS, compatibility.Speech, compatibility.VLLMOmni, qwenTTSProfile},
}

// lookup returns the first row for a model and role, whatever the server.
func lookup(id ID, role compatibility.Role) (modelDefinition, bool) {
	id = Effective(id)
	for _, d := range definitions {
		if d.id == id && d.role == role {
			return d, true
		}
	}
	return modelDefinition{}, false
}

// Profiles returns independently owned metadata for qualified models on one
// backend and operation. Unsupported combinations return an empty slice.
func Profiles(backend compatibility.ID, role compatibility.Role) []Profile {
	result := []Profile{}
	for _, d := range definitions {
		if d.role != role || d.backend != "" && d.backend != backend {
			continue
		}
		if c, err := Resolve(d.id, backend, role); err == nil {
			result = append(result, c.Profile)
		}
	}
	return result
}
