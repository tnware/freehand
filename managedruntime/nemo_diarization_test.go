package managedruntime

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

func TestManagedSpeakerCompanions(t *testing.T) {
	for id, want := range map[string]modelSpec{
		"nemotron-3-diarization": {
			repo: "nvidia/Nemotron-3-Diarization", revision: "f667ed73aee57d40cc39428eb768b4fd87a0a29e",
			filename: "Nemotron-3-Diarization.q8_0.gguf", size: 107012128,
			sha256: "08456d9e22cd9a323c0364d98375f3746d6e68507ebb705cd46438c534c7a3a1",
		},
		"sortformer": {
			repo: "nvidia/diar_streaming_sortformer_4spk-v2", revision: "5240a64075176943f677d30fa2171c780229f341",
			filename: "diar_streaming_sortformer_4spk-v2.q8_0.gguf", size: 147075776,
			sha256: "0679cfeb1ce356d0dea9470b31274f4bfc7eb927497d82005483770666da998a",
		},
	} {
		t.Run(id, func(t *testing.T) {
			if nemoByID[id].modelSpec != want {
				t.Fatalf("unexpected pin: %+v", nemoByID[id].modelSpec)
			}
			testManagedSpeakerCompanion(t, id)
		})
	}
}

// fixtureDiarizer replaces one download with bytes the test can serve.
func fixtureDiarizer(t *testing.T, id string) modelSpec {
	t.Helper()
	pin := nemoByID[id].modelSpec
	t.Cleanup(func() { nemoByID[id].modelSpec = pin })
	fixture := pin
	fixture.size = 7
	fixture.sha256 = fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	nemoByID[id].modelSpec = fixture
	return fixture
}

func testManagedSpeakerCompanion(t *testing.T, id string) {
	i := Instance{ID: "local", Name: "Local", Provider: NeMoSpeechCPP, Model: "nemotron-3.5", SpeechModel: "magpie-tts", DiarizationModel: id}
	if err := ValidateInstance(i); err != nil {
		t.Fatal(err)
	}
	invalid := i
	invalid.Model = id
	if ValidateInstance(invalid) == nil {
		t.Error("diarizer accepted as ASR")
	}
	invalid = i
	invalid.DiarizationModel = "magpie-tts"
	if ValidateInstance(invalid) == nil {
		t.Error("speech accepted as diarizer")
	}
	root := t.TempDir()
	m := NewManager(ManagerOptions{Directory: root, Instances: []Instance{i}})
	a, calls := managedSpeechBundleFixture(t, instanceDirectory(root, i.ID))
	for _, model := range []string{i.Model, i.SpeechModel} {
		if err := a.Pull(t.Context(), model, nil); err != nil {
			t.Fatal(err)
		}
	}
	cfg := instanceConfig(i)
	if _, _, err := a.startConfigured(t.Context(), cfg); err == nil {
		t.Fatal("started with missing companion")
	}
	fixture := fixtureDiarizer(t, id)
	a.source = func(_ context.Context, req artifact.Request) (io.ReadCloser, error) {
		if req.URL != fixture.source(FreehandHuggingFace).URL || req.SizeBytes != 7 || req.SHA256 != fixture.sha256 {
			t.Fatal("incorrect companion provenance")
		}
		return io.NopCloser(strings.NewReader("fixture")), nil
	}
	if err := a.Pull(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	m.workers[i.ID].adapter = a
	m.workers[i.ID].status.Supported = true
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, i.ID, "installed")
	if err := m.Start(InstanceRequest{InstanceID: i.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, i.ID, "running")
	asr, err := m.ResolveFor(i, compatibility.Transcription)
	if err != nil || !asr.Contract.Behavior.Capabilities.FileDiarization {
		t.Fatal("ASR companion unavailable", err)
	}
	activity, err := m.ResolveFor(i, compatibility.Diarization)
	if err != nil || activity.Model != "diarization" || activity.CatalogModel != id ||
		activity.Generation != asr.Generation || activity.BaseURL != asr.BaseURL {
		t.Fatal("shared standalone diarizer unavailable", err)
	}
	if _, err = m.ResolveFor(i, compatibility.Speech); err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(*calls, " "), "--diar-model") != 1 || m.Instances()[0].Status.SelectedDiarizationModel != id {
		t.Fatal("unexpected launch or status")
	}
	changed := i
	changed.DiarizationModel = ""
	if err = m.SetInstance(changed); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ResolveFor(i, compatibility.Transcription); err == nil {
		t.Fatal("old selection still ready")
	}
	if m.Instances()[0].Status.State != "stopped" {
		t.Fatal("companion selection did not stop process")
	}
}

// One companion is loaded at a time. Replacing it stops the process, revokes
// both endpoints and keeps the transcription and speech selections.
func TestSwitchManagedSpeakerCompanion(t *testing.T) {
	i := Instance{ID: "local", Name: "Local", Provider: NeMoSpeechCPP, Model: "nemotron-3.5", DiarizationModel: "sortformer"}
	root := t.TempDir()
	m := NewManager(ManagerOptions{Directory: root, Instances: []Instance{i}})
	a, calls := managedSpeechBundleFixture(t, instanceDirectory(root, i.ID))
	a.source = func(context.Context, artifact.Request) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("fixture")), nil
	}
	for _, id := range []string{"sortformer", "nemotron-3-diarization"} {
		fixtureDiarizer(t, id)
	}
	for _, id := range []string{i.Model, "sortformer", "nemotron-3-diarization"} {
		if err := a.Pull(t.Context(), id, nil); err != nil {
			t.Fatal(err)
		}
	}
	m.workers[i.ID].adapter = a
	m.workers[i.ID].status.Supported = true
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, i.ID, "installed")
	// The last step restores the earlier selection, as a failed setup would.
	for _, id := range []string{"sortformer", "nemotron-3-diarization", "sortformer"} {
		previous := i
		i.DiarizationModel = id
		if err := m.SetInstance(i); err != nil {
			t.Fatal(err)
		}
		if previous != i {
			for _, role := range []compatibility.Role{compatibility.Transcription, compatibility.Diarization} {
				for _, selection := range []Instance{previous, i} {
					if _, err := m.ResolveFor(selection, role); err == nil {
						t.Fatalf("%s endpoint survived a companion change", role)
					}
				}
			}
		}
		*calls = nil
		if err := m.Start(InstanceRequest{InstanceID: i.ID}); err != nil {
			t.Fatal(err)
		}
		waitInstance(t, m, i.ID, "running")
		activity, err := m.ResolveFor(i, compatibility.Diarization)
		if err != nil || activity.CatalogModel != id || activity.Contract.ModelProfile != activity.Contract.Behavior.ID {
			t.Fatalf("selected companion unavailable: %+v, %v", activity, err)
		}
		if asr, err := m.ResolveFor(i, compatibility.Transcription); err != nil || asr.CatalogModel != "nemotron-3.5" {
			t.Fatal("companion change replaced transcription", err)
		}
		launch := strings.Join(*calls, " ")
		if strings.Count(launch, "--diar-model") != 1 || !strings.Contains(launch, nemoByID[id].modelSpec.filename) {
			t.Fatalf("launched another companion: %s", launch)
		}
	}
}

func TestCompanionReadiness(t *testing.T) {
	row := nemoLoadedModel{ID: "selected", Capability: "transcription"}
	if _, _, err := nemoModelIdentities([]nemoLoadedModel{row}, false, false); err != nil {
		t.Fatal(err)
	}
	companion := nemoLoadedModel{ID: "diarization", Capability: "diarization"}
	for _, flags := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
		row.SpeakerDiarization, row.WordTimestamps = flags[0], flags[1]
		_, _, err := nemoModelIdentities([]nemoLoadedModel{companion, row}, false, true)
		if (err == nil) != (flags[0] && flags[1]) {
			t.Fatalf("readiness for %v: %v", flags, err)
		}
	}
	for _, inventory := range [][]nemoLoadedModel{
		{row}, {row, companion, companion}, {companion, companion},
		{row, {ID: "other", Capability: "diarization"}},
		{{ID: "diarization", Capability: "transcription", SpeakerDiarization: true, WordTimestamps: true}, companion},
	} {
		if _, _, err := nemoModelIdentities(inventory, false, true); err == nil {
			t.Fatalf("invalid companion inventory accepted: %v", inventory)
		}
	}
	if _, _, err := nemoModelIdentities([]nemoLoadedModel{row, companion}, false, false); err == nil {
		t.Fatal("unsolicited diarizer accepted")
	}
}
