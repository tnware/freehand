package modelprofile

import "go.tnw.sh/freehand/compatibility"

// Profiles returns independently owned metadata for qualified models on one
// backend and operation. Unsupported combinations return an empty slice.
func Profiles(backend compatibility.ID, role compatibility.Role) []Profile {
	ids := []ID{Generic}
	if role == compatibility.Transcription && backend == compatibility.VLLM {
		ids = append(ids, Qwen3ASR, CohereTranscribe, VoxtralRealtime)
	}
	if role == compatibility.Transcription && backend == compatibility.NeMoSpeechV1 {
		ids = append(ids, Nemotron35, ParakeetTDT)
	}
	if role == compatibility.Realtime {
		ids = []ID{Nemotron35, Qwen3ASR, VoxtralRealtime}
	}
	if role == compatibility.Speech && backend == compatibility.NeMoSpeechV1 {
		ids = append(ids, MagpieTTS)
	}
	if role == compatibility.Speech && backend == compatibility.VLLMOmni {
		ids = append(ids, Qwen3TTS)
	}
	if role == compatibility.PostProcessing {
		ids = append(ids, S1Mini)
	}
	result := make([]Profile, 0, len(ids))
	for _, id := range ids {
		if p, err := Resolve(id, backend, role); err == nil {
			result = append(result, p.Profile)
		}
	}
	return result
}
