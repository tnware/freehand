package managedruntime

import "go.tnw.sh/freehand/modelprofile"

// The order here is the public catalog order. Each entry owns its profile,
// acquisition method and current file set. Older pins live in nemo_releases.go.
type nemoEntry struct {
	Model
	nemoModelRelease
}

var nemoCatalog = []nemoEntry{
	// The file in the runtime index lacks the tokenizer for custom vocabulary.
	{
		Model: Model{ID: "nemotron-3.5", Name: "Nemotron 3.5 Streaming", Description: "Multilingual speech recognition with realtime dictation.", Recommended: true, Profile: string(modelprofile.Nemotron35)},
		nemoModelRelease: nemoModelRelease{
			modelSpec: modelSpec{"nvidia/nemotron-3.5-asr-streaming-0.6b", "ea30d66debe3740a08b573244286791d423d6b3e", "nemotron-3.5-asr-streaming-0.6b.q8_0.gguf", "3fc991d3badad7277c11030a7519832cddaf2057aafed6d4b25147e953a070b1", 742090464},
			method:    FreehandHuggingFace,
		},
	},
	{
		Model: Model{ID: "parakeet-tdt", Name: "Parakeet TDT v3", Description: "Multilingual completed speech recognition.", Profile: string(modelprofile.ParakeetTDT)},
		nemoModelRelease: nemoModelRelease{
			modelSpec: modelSpec{"nvidia/parakeet-tdt-0.6b-v3", "541d1f99c6b0c3cd0b11a95167540bb8edefd82b", "parakeet-tdt-0.6b-v3.q8_0.gguf", "e3880d0aaaaf2c308ea2c35016b2b895c423eb3fda924c1b463d1c19b7f4d32e", 713975456},
			method:    FreehandHuggingFace,
		},
	},
	{
		Model: Model{ID: "magpie-tts", Name: "Magpie TTS Multilingual 357M", Description: "Speech synthesis with the pinned v2607 model, tokenizer and NanoCodec.", Profile: string(modelprofile.MagpieTTS)},
		nemoModelRelease: nemoModelRelease{
			modelSpec: modelSpec{"nvidia/magpie_tts_multilingual_357m", "19806879b16d3f2ccf28fb112b1bcd16a3c7923e", "magpie_tts_multilingual_357m.v2607.f16.gguf", "30d27551fc4a050e8095139f0185796024493373e83d49443c8ddba33c514e68", 568663328},
			method:    NeMoModelManager, // extracts the tokenizer from ranges of the archive
			tokenizer: nemoTokenizerArchive, members: nemoTokenizerMembers, codec: nemoCodecSpec,
		},
	},
	{
		Model: Model{ID: "nemotron-3-diarization", Name: "Nemotron 3 Diarization", Description: "Optional speaker labels for up to eight speakers on audio files.", Recommended: true, Profile: string(modelprofile.Nemotron3Diarization)},
		nemoModelRelease: nemoModelRelease{
			modelSpec: modelSpec{
				repo: "nvidia/Nemotron-3-Diarization", revision: "f667ed73aee57d40cc39428eb768b4fd87a0a29e",
				filename: "Nemotron-3-Diarization.q8_0.gguf",
				sha256:   "08456d9e22cd9a323c0364d98375f3746d6e68507ebb705cd46438c534c7a3a1", size: 107012128,
			},
			method: FreehandHuggingFace,
		},
	},
	{
		Model: Model{ID: "sortformer", Name: "Streaming Sortformer v2", Description: "Optional speaker labels for up to four speakers on audio files.", Profile: string(modelprofile.Sortformer)},
		nemoModelRelease: nemoModelRelease{
			modelSpec: modelSpec{
				repo: "nvidia/diar_streaming_sortformer_4spk-v2", revision: "5240a64075176943f677d30fa2171c780229f341",
				filename: "diar_streaming_sortformer_4spk-v2.q8_0.gguf",
				sha256:   "0679cfeb1ce356d0dea9470b31274f4bfc7eb927497d82005483770666da998a", size: 147075776,
			},
			method: FreehandHuggingFace,
		},
	},
}

var nemoByID = func() map[string]*nemoEntry {
	index := make(map[string]*nemoEntry, len(nemoCatalog))
	for i := range nemoCatalog {
		entry := &nemoCatalog[i]
		index[entry.ID] = entry
	}
	return index
}()
