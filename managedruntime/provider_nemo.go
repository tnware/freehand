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
	models := make([]Model, 0, len(nemoCatalog))
	for _, entry := range nemoCatalog {
		models = append(models, n.model(entry))
	}
	_, supported := recipeFor(NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, "cpu")
	reason := ""
	if supported && !supportsOSVersion(NeMoSpeechCPP, runtime.GOOS, hostOSVersion()) {
		supported = false
		reason = "The pinned NeMo-Speech.cpp binary requires macOS 13.3 or later."
	}
	return ProviderDescriptor{UnavailableReason: reason, ID: NeMoSpeechCPP, Name: "NeMo-Speech.cpp", Version: nemoVersion, Supported: supported, Backends: hostBackends(NeMoSpeechCPP), Models: models, Source: runtimeSource(NeMoSpeechCPP)}
}
func (n nemoProvider) model(entry nemoEntry) Model {
	m := entry.Model
	m.Contracts = []Contract{}
	for _, role := range []compatibility.Role{compatibility.Transcription, compatibility.Realtime, compatibility.PostProcessing, compatibility.Speech, compatibility.Diarization} {
		c, err := n.qualify(m.ID, role)
		if err != nil {
			continue
		}
		m.Contracts = append(m.Contracts, c)
		if role == compatibility.Realtime {
			m.Realtime = true
		}
		if role == compatibility.Transcription || role == compatibility.Speech || role == compatibility.Diarization {
			m.Behavior = &c.Behavior
		}
	}
	m.SizeBytes = entry.totalSize()
	m.Source = entry.modelSpec.source(entry.method)
	if len(entry.members) != 0 {
		m.Source.Companions = []*ModelSource{entry.tokenizer.source(entry.method), entry.codec.source(entry.method)}
	}
	return m
}

func (nemoProvider) qualify(model string, role compatibility.Role) (Contract, error) {
	q, ok := nemoByID[model]
	if !ok {
		return Contract{}, errors.New("choose a supported managed speech model")
	}
	c, err := modelprofile.Resolve(modelprofile.ID(q.Profile), compatibility.NeMoSpeechV1, role)
	if err != nil {
		return Contract{}, err
	}
	return Contract{Role: role, CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.ID(q.Profile), Behavior: c.Profile}, nil
}
