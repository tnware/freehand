package managedruntime

import (
	"errors"
	"runtime"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/modelprofile"
)

type nemoProvider struct{}

func (nemoProvider) newAdapter(root string, source artifact.Source) runtimeAdapter {
	a := newAdapter(root)
	a.source = source
	return a
}
func (n nemoProvider) descriptor() ProviderDescriptor {
	models := make([]Model, 0, len(qualified))
	for _, id := range []string{"nemotron-3.5", "parakeet-tdt", "magpie-tts", "nemotron-3-diarization", "sortformer"} {
		m := n.model(id)
		models = append(models, m)
	}
	_, supported := recipeFor(NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, "cpu")
	reason := ""
	if supported && !supportsOSVersion(NeMoSpeechCPP, runtime.GOOS, hostOSVersion()) {
		supported = false
		reason = "The pinned NeMo-Speech.cpp binary requires macOS 13.3 or later."
	}
	return ProviderDescriptor{UnavailableReason: reason, ID: NeMoSpeechCPP, Name: "NeMo-Speech.cpp", Version: nemoVersion, Supported: supported, Backends: hostBackends(NeMoSpeechCPP), Models: models, Source: runtimeSource(NeMoSpeechCPP)}
}
func (n nemoProvider) model(id string) Model {
	m := qualified[id]
	m.Contracts = []Contract{}
	for _, role := range []compatibility.Role{compatibility.Transcription, compatibility.Realtime, compatibility.PostProcessing, compatibility.Speech, compatibility.Diarization} {
		c, err := n.qualify(id, role)
		if err != nil {
			continue
		}
		m.Contracts = append(m.Contracts, c)
		if role == compatibility.Transcription || role == compatibility.Speech || role == compatibility.Diarization {
			m.Behavior = &c.Behavior
		}
	}
	m.SizeBytes = nemoModelSize(id)
	if spec, ok := modelSpecs[id]; ok {
		m.Source = spec.source(nemoAcquisitionMethod(id))
		if id == "magpie-tts" {
			m.Source.Companions = []*ModelSource{nemoTokenizerArchive.source(NeMoModelManager), nemoCodecSpec.source(NeMoModelManager)}
		}
	}
	return m
}

func (nemoProvider) qualify(model string, role compatibility.Role) (Contract, error) {
	q, ok := qualified[model]
	if !ok {
		return Contract{}, errors.New("Choose a supported managed speech model.")
	}
	c, err := modelprofile.Resolve(modelprofile.ID(q.Profile), compatibility.NeMoSpeechV1, role)
	if err != nil {
		return Contract{}, err
	}
	return Contract{Role: role, CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.ID(q.Profile), Behavior: c.Profile}, nil
}

// Qualified model metadata; never used by the generic supervisor.
var qualified = map[string]Model{
	"nemotron-3-diarization": {ID: "nemotron-3-diarization", Name: "Nemotron 3 Diarization", Description: "Optional speaker labels for up to eight speakers on audio files.", Recommended: true, Profile: string(modelprofile.Nemotron3Diarization)},
	"sortformer":             {ID: "sortformer", Name: "Streaming Sortformer v2", Description: "Optional speaker labels for up to four speakers on audio files.", Profile: string(modelprofile.Sortformer)},
	"nemotron-3.5":           {ID: "nemotron-3.5", Name: "Nemotron 3.5 Streaming", Description: "Multilingual speech recognition with realtime dictation.", Recommended: true, Realtime: true, Profile: "nemotron-3.5-streaming"},
	"parakeet-tdt":           {ID: "parakeet-tdt", Name: "Parakeet TDT v3", Description: "Multilingual completed speech recognition.", Profile: "parakeet-tdt-v3"},
	"magpie-tts":             {ID: "magpie-tts", Name: "Magpie TTS Multilingual 357M", Description: "Speech synthesis with the pinned v2607 model, tokenizer and NanoCodec.", Profile: "magpie-tts-multilingual-357m"},
}
