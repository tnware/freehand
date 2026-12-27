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

func TestManagedSpeakerCompanion(t *testing.T) {
	i := Instance{ID: "local", Name: "Local", Provider: NeMoSpeechCPP, Model: "nemotron-3.5", SpeechModel: "magpie-tts", DiarizationModel: "sortformer"}
	if err := ValidateInstance(i); err != nil {
		t.Fatal(err)
	}
	invalid := i
	invalid.Model = "sortformer"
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
	pin := modelSpecs["sortformer"]
	if pin.revision != "5240a64075176943f677d30fa2171c780229f341" || pin.size != 147075776 ||
		pin.sha256 != "0679cfeb1ce356d0dea9470b31274f4bfc7eb927497d82005483770666da998a" {
		t.Fatal("unexpected v2 pin")
	}
	t.Cleanup(func() { modelSpecs["sortformer"] = pin })
	fixture := pin
	fixture.size = 7
	fixture.sha256 = fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	modelSpecs["sortformer"] = fixture
	a.source = func(_ context.Context, req artifact.Request) (io.ReadCloser, error) {
		if req.URL != pin.source(FreehandHuggingFace).URL || req.SizeBytes != 7 || req.SHA256 != fixture.sha256 {
			t.Fatal("incorrect companion provenance")
		}
		return io.NopCloser(strings.NewReader("fixture")), nil
	}
	if err := a.Pull(t.Context(), "sortformer", nil); err != nil {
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
	if err != nil || activity.Model != "diarization" || activity.CatalogModel != "sortformer" ||
		activity.Generation != asr.Generation || activity.BaseURL != asr.BaseURL {
		t.Fatal("shared standalone diarizer unavailable", err)
	}
	if _, err = m.ResolveFor(i, compatibility.Speech); err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(*calls, " "), "--diar-model") != 1 || m.GetInstances()[0].Status.SelectedDiarizationModel != "sortformer" {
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
	if m.GetInstances()[0].Status.State != "stopped" {
		t.Fatal("companion selection did not stop process")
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
