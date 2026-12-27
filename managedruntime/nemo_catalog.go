package managedruntime

// Nemotron is newer than the file in the v0.4.0 model index: it embeds the
// tokenizer that custom vocabulary needs. Freehand downloads it by revision
// instead of asking the model manager, which only knows its own index.
var modelSpecs = map[string]modelSpec{
	"nemotron-3-diarization": {
		repo: "nvidia/Nemotron-3-Diarization", revision: "f667ed73aee57d40cc39428eb768b4fd87a0a29e",
		filename: "Nemotron-3-Diarization.q8_0.gguf",
		sha256:   "08456d9e22cd9a323c0364d98375f3746d6e68507ebb705cd46438c534c7a3a1", size: 107012128,
	},
	"sortformer": {
		repo: "nvidia/diar_streaming_sortformer_4spk-v2", revision: "5240a64075176943f677d30fa2171c780229f341",
		filename: "diar_streaming_sortformer_4spk-v2.q8_0.gguf",
		sha256:   "0679cfeb1ce356d0dea9470b31274f4bfc7eb927497d82005483770666da998a", size: 147075776,
	},
	"nemotron-3.5": {"nvidia/nemotron-3.5-asr-streaming-0.6b", "ea30d66debe3740a08b573244286791d423d6b3e", "nemotron-3.5-asr-streaming-0.6b.q8_0.gguf", "3fc991d3badad7277c11030a7519832cddaf2057aafed6d4b25147e953a070b1", 742090464},
	"parakeet-tdt": {"nvidia/parakeet-tdt-0.6b-v3", "541d1f99c6b0c3cd0b11a95167540bb8edefd82b", "parakeet-tdt-0.6b-v3.q8_0.gguf", "e3880d0aaaaf2c308ea2c35016b2b895c423eb3fda924c1b463d1c19b7f4d32e", 713975456},
	"magpie-tts":   {"nvidia/magpie_tts_multilingual_357m", "19806879b16d3f2ccf28fb112b1bcd16a3c7923e", "magpie_tts_multilingual_357m.v2607.f16.gguf", "30d27551fc4a050e8095139f0185796024493373e83d49443c8ddba33c514e68", 568663328},
}

// Only Magpie needs the model manager, which extracts its tokenizer from ranges
// of a large tar. Its index matches the pins above.
func nemoAcquisitionMethod(id string) ModelAcquisitionMethod {
	if id == "magpie-tts" {
		return NeMoModelManager
	}
	return FreehandHuggingFace
}
