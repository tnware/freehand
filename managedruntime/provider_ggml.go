package managedruntime

import (
	"errors"
	"runtime"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/managedruntime/internal/process"
	"go.tnw.sh/freehand/modelprofile"
)

// These recipes target qualified Windows/macOS hosts. CPU remains the default; a GPU binary is an
// explicit, durable selection.
// Release asset sizes and SHA256 are from the official GitHub release API,
// independently checked against downloaded ZIPs. Model pins are HF LFS metadata.
// No catalog operation downloads or executes a model.
type ggmlProvider struct {
	id   ProviderID
	name string
	platformRecipe
	backend compatibility.ID
	profile modelprofile.ID
	role    compatibility.Role
	models  []Model
	specs   map[string]modelSpec
	// speech holds the models that differ from the provider's profile and role.
	speech map[string]ggmlSpeechModel
}

// ggmlSpeechModel is a llama.cpp model that hears audio.
type ggmlSpeechModel struct {
	profile modelprofile.ID
	role    compatibility.Role
	// encoder is the separate file that turns audio into model input.
	encoder modelSpec
	// contextSize bounds how much audio fits in one request.
	contextSize int
}

const (
	qwen06Repository  = "ggml-org/Qwen3-ASR-0.6B-GGUF"
	qwen06Revision    = "b98bf4381df3b400b929dcaff0dc83b6dafe221b"
	qwen17Repository  = "ggml-org/Qwen3-ASR-1.7B-GGUF"
	qwen17Revision    = "3b2c29585c2180452ccb14d3b6b58127f352400d"
	voxtralRepository = "ggml-org/Voxtral-Mini-4B-Realtime-2602-GGUF"
	voxtralRevision   = "0b0f7ac97a2bc290053ec2339b70227c59ae6386"
)

var llamaProvider = ggmlProvider{
	id: LlamaCPP, name: "llama.cpp", platformRecipe: hostCPURecipe(LlamaCPP),
	backend: compatibility.LlamaCPP, profile: modelprofile.S1Mini, role: compatibility.PostProcessing,
	models: []Model{
		{ID: "s1-mini", Name: "S1-mini by Superwhisper", Description: "v1 Q4_K_M. English transcript cleanup; not speech recognition.", Recommended: true},
		{ID: "qwen3-asr-0.6b", Name: "Qwen3-ASR 0.6B", Description: "Multilingual completed transcription that follows names and vocabulary."},
		{ID: "qwen3-asr-1.7b", Name: "Qwen3-ASR 1.7B", Description: "Multilingual completed transcription. More accurate than 0.6B; more memory and time."},
		{ID: "voxtral-mini-realtime", Name: "Voxtral Mini Realtime 4B", Description: "Multilingual realtime dictation, up to 10 minutes at a time. Needs a GPU with 8 GB of memory. Cannot transcribe audio files.", Realtime: true},
	},
	specs: map[string]modelSpec{
		"s1-mini":               {"superwhisper/s1-mini-GGUF", "34add00a48a2e5d24e5a4ee5405a99620a3a240c", "s1-mini-q4_k_m.gguf", "3b41ebe2502cbd03e811d5d16b022f5ab551eda58d62597d152f89535003c634", 484219808},
		"qwen3-asr-0.6b":        {qwen06Repository, qwen06Revision, "Qwen3-ASR-0.6B-Q8_0.gguf", "05c9e10cecb37f6fc0cac0e786195dba82f12c15021f0b8a09473dbf3b6f090d", 804749536},
		"qwen3-asr-1.7b":        {qwen17Repository, qwen17Revision, "Qwen3-ASR-1.7B-Q8_0.gguf", "cd5f5ce9d7c9c03ff47d54d7f2726e63a39e61e3001640c5d08b6e4d3aed1e6d", 2165035232},
		"voxtral-mini-realtime": {voxtralRepository, voxtralRevision, "Voxtral-Mini-4B-Realtime-2602-Q4_K_M.gguf", "aa7a91fd78a896562642c61950887ec18c999425ab064bfc5ca9e64f8f5b29be", 2551244000},
	},
	speech: map[string]ggmlSpeechModel{
		// Qwen uses about 780 tokens for a minute of audio, so this is 15 minutes.
		"qwen3-asr-0.6b": {modelprofile.Qwen3ASR, compatibility.Transcription, modelSpec{qwen06Repository, qwen06Revision, "mmproj-Qwen3-ASR-0.6B-Q8_0.gguf", "3b5e371a03e7d14bc1b5a66f38ff3c5eec3a99b3f96deb72b3814da9adafb16d", 214392544}, 16384},
		"qwen3-asr-1.7b": {modelprofile.Qwen3ASR, compatibility.Transcription, modelSpec{qwen17Repository, qwen17Revision, "mmproj-Qwen3-ASR-1.7B-Q8_0.gguf", "24eaf9a96fa94fe36ed0c1de68d44cccdb3f2229ee614e5b1b5bab951bc37883", 355709376}, 16384},
		// Voxtral uses 750. The profile's MaxRealtimeSeconds depends on this.
		"voxtral-mini-realtime": {modelprofile.VoxtralRealtime, compatibility.Realtime, modelSpec{voxtralRepository, voxtralRevision, "mmproj-Voxtral-Mini-4B-Realtime-2602-Q8_0.gguf", "f28ae3e40f2b610c1c39b5c936ae854b73d0fc487518c6f69b76c22dbcea9ee3", 1063756032}, 8192},
	},
}

func (g ggmlProvider) behavior(id string) (modelprofile.ID, compatibility.Role) {
	if m, ok := g.speech[id]; ok {
		return m.profile, m.role
	}
	return g.profile, g.role
}

// files lists every file the model needs, or nothing for an unknown model.
func (g ggmlProvider) files(id string) []modelSpec {
	spec, ok := g.specs[id]
	if !ok {
		return nil
	}
	if m, ok := g.speech[id]; ok {
		return []modelSpec{spec, m.encoder}
	}
	return []modelSpec{spec}
}

func (g ggmlProvider) qualify(id string, role compatibility.Role) (Contract, error) {
	profile, qualified := g.behavior(id)
	if _, ok := g.specs[id]; !ok || role != qualified {
		return Contract{}, errors.New("This runtime model does not support the selected role.")
	}
	c, err := modelprofile.Resolve(profile, g.backend, role)
	if err != nil {
		return Contract{}, err
	}
	return Contract{Role: role, CompatibilityProfile: g.backend, ModelProfile: profile, Behavior: c.Profile}, nil
}
func (g ggmlProvider) descriptor() ProviderDescriptor {
	models := append([]Model(nil), g.models...)
	for i := range models {
		profile, role := g.behavior(models[i].ID)
		c, _ := g.qualify(models[i].ID, role)
		models[i].Contracts = []Contract{c}
		models[i].Behavior = &c.Behavior
		models[i].Profile = string(profile)
		for n, file := range g.files(models[i].ID) {
			models[i].SizeBytes += file.size
			if n == 0 {
				models[i].Source = file.source(FreehandHuggingFace)
			} else {
				models[i].Source.Companions = append(models[i].Source.Companions, file.source(FreehandHuggingFace))
			}
		}
	}
	_, supported := recipeFor(g.id, runtime.GOOS, runtime.GOARCH, "cpu")
	supported = supported && supportsOSVersion(g.id, runtime.GOOS, hostOSVersion())
	reason := ""
	if !supported && runtime.GOOS == "darwin" {
		if g.id == WhisperCPP {
			reason = "Upstream does not publish a macOS server binary. Use an independently managed server."
		}
		if g.id == LlamaCPP && (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64") {
			reason = "The pinned llama.cpp binary requires macOS 13.3 or later."
		}
	}
	return ProviderDescriptor{ID: g.id, Name: g.name, Version: g.version, Supported: supported, UnavailableReason: reason, Backends: hostBackends(g.id), Models: models, Source: runtimeSource(g.id)}
}
func (g ggmlProvider) newAdapter(root string, source artifact.Source) runtimeAdapter {
	return &ggmlAdapter{root: root, source: source, recipe: g, launch: launchOwned, listenerOwner: process.OwnsListener, graphics: hostGraphics}
}
