package compatibility

// NeMoSpeechV1 is the NeMo-Speech.cpp v0.4.0 project-specific WebSocket
// protocol. It is deliberately separate from OpenAI Realtime compatibility.
const NeMoSpeechV1 ID = "nemo-speech-v1"

// Realtime selects a live WebSocket session instead of an HTTP file upload.
const Realtime Role = "realtime"

func realtimeProfiles() []Profile {
	return []Profile{{ID: VLLM, Label: "vLLM", Available: true, Description: "vLLM 0.28.0 realtime JSON PCM16 transport. Requires an explicitly qualified realtime model profile.", Capabilities: Capabilities{Realtime: true}}, {ID: LlamaCPP, Label: "llama.cpp", Available: true, Description: "llama.cpp b13171 realtime JSON PCM16 transport. Requires a model that writes text while it listens.", Capabilities: Capabilities{Realtime: true}}, {ID: NeMoSpeechV1, Label: "NeMo-Speech.cpp", Available: true,
		Description:  "Live PCM16 transcription using the v0.4.0 WebSocket contract. Uses the server's loaded model.",
		Capabilities: Capabilities{Realtime: true, ServerLoadedModel: true, LanguageHint: true}}}
}
