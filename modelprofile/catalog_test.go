package modelprofile

import (
	"slices"
	"testing"

	"go.tnw.sh/freehand/compatibility"
)

func TestProfilesRespectSelectedBackendAndRole(t *testing.T) {
	for _, fixture := range []struct {
		name    string
		backend compatibility.ID
		role    compatibility.Role
		want    []ID
	}{
		{"nemo realtime", compatibility.NeMoSpeechV1, compatibility.Realtime, []ID{Nemotron35}},
		{"vllm realtime", compatibility.VLLM, compatibility.Realtime, []ID{Qwen3ASR, VoxtralRealtime}},
		{"llama realtime", compatibility.LlamaCPP, compatibility.Realtime, []ID{VoxtralRealtime}},
		{"llama transcription", compatibility.LlamaCPP, compatibility.Transcription, []ID{Generic, Qwen3ASR}},
		{"generic realtime", compatibility.Generic, compatibility.Realtime, nil},
		{"generic transcription", compatibility.Generic, compatibility.Transcription, []ID{Generic}},
		{"cleanup", compatibility.LlamaCPP, compatibility.PostProcessing, []ID{Generic, S1Mini}},
		{"unqualified backend", compatibility.OpenAI, compatibility.Transcription, nil},
		{"unknown role", compatibility.Generic, compatibility.Role("unknown"), nil},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			profiles := Profiles(fixture.backend, fixture.role)
			ids := make([]ID, 0, len(profiles))
			for _, profile := range profiles {
				ids = append(ids, profile.ID)
				if _, err := Resolve(profile.ID, fixture.backend, fixture.role); err != nil {
					t.Fatalf("listed profile cannot resolve: %v", err)
				}
			}
			if !slices.Equal(ids, fixture.want) {
				t.Fatalf("profile IDs = %v, want %v", ids, fixture.want)
			}
		})
	}
}

func TestProfilesOwnNestedMetadata(t *testing.T) {
	for _, fixture := range []struct {
		id      ID
		backend compatibility.ID
		role    compatibility.Role
	}{
		{Qwen3ASR, compatibility.VLLM, compatibility.Transcription},
		{Qwen3ASR, compatibility.LlamaCPP, compatibility.Transcription},
		{Nemotron35, compatibility.NeMoSpeechV1, compatibility.Transcription},
		{ParakeetTDT, compatibility.NeMoSpeechV1, compatibility.Transcription},
		{CohereTranscribe, compatibility.VLLM, compatibility.Transcription},
		{VoxtralRealtime, compatibility.VLLM, compatibility.Realtime},
		{Qwen3TTS, compatibility.VLLMOmni, compatibility.Speech},
		{MagpieTTS, compatibility.NeMoSpeechV1, compatibility.Speech},
	} {
		t.Run(string(fixture.id), func(t *testing.T) {
			profiles := Profiles(fixture.backend, fixture.role)
			index := slices.IndexFunc(profiles, func(p Profile) bool { return p.ID == fixture.id })
			if index < 0 || len(profiles[index].Languages) == 0 {
				t.Fatal("qualified language metadata missing")
			}
			language := profiles[index].Languages[0]
			profiles[index].Languages[0].Code = "changed"
			profiles[index].Languages[0].Label = "changed"
			voice := ""
			if len(profiles[index].Voices) > 0 {
				voice = profiles[index].Voices[0]
				profiles[index].Voices[0] = "changed"
			}
			next := Profiles(fixture.backend, fixture.role)[index]
			if next.Languages[0] != language {
				t.Fatal("catalog languages alias mutable state")
			}
			if voice != "" && next.Voices[0] != voice {
				t.Fatal("catalog voices alias mutable state")
			}
		})
	}
}

func TestDefinitionsAreUniqueAndExecutable(t *testing.T) {
	type row struct {
		role    compatibility.Role
		id      ID
		backend compatibility.ID
	}
	seen := map[row]bool{}
	for _, d := range definitions {
		key := row{d.role, d.id, d.backend}
		if seen[key] {
			t.Fatalf("duplicate %+v", key)
		}
		seen[key] = true
		contract, err := Resolve(d.id, d.backend, d.role)
		if err != nil || contract.ID != d.id || contract.Backend.Path == "" {
			t.Fatalf("invalid definition %s/%s: %v", d.role, d.id, err)
		}
	}
}
