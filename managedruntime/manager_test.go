package managedruntime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/internal/testwait"
)

func TestIndependentAdmissionDuringIdleCheck(t *testing.T) {
	a := Instance{ID: "a", Name: "A", Provider: NeMoSpeechCPP, Model: "nemotron-3.5", AutoStart: true}
	b := Instance{ID: "b", Name: "B", Provider: registerTestProvider(t), Model: a.Model, AutoStart: true}
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	guard := sync.OnceFunc(func() { close(entered); <-resume })
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{a, b},
		CheckIdle: func() error { guard(); return nil },
	})
	defer m.Close()
	defer release()
	for _, w := range m.workers {
		w.status.Supported = true
		w.adapter = &workerAdapter{installed: true, downloaded: true}
	}
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, i := range []Instance{a, b} {
		if _, err := m.WaitReady(t.Context(), i, compatibility.Transcription); err != nil {
			t.Fatal(err)
		}
	}
	stopped := make(chan error, 1)
	go func() { stopped <- m.Stop(InstanceRequest{InstanceID: b.ID}) }()
	awaitConcurrency(t, entered)
	if _, err := m.ResolveFor(a, compatibility.Transcription); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveFor(b, compatibility.Transcription); !errors.Is(err, ErrNotReady) {
		t.Fatalf("B escaped its guard: %v", err)
	}
	if err := m.Cancel(InstanceRequest{InstanceID: b.ID}); !errors.Is(err, ErrBusy) {
		t.Fatalf("same instance admission: %v", err)
	}
	if err := m.SetInstance(a); !errors.Is(err, ErrBusy) {
		t.Fatalf("inventory admission: %v", err)
	}
	gate := &gatedInspection{entered: make(chan struct{}), resume: make(chan struct{})}
	m.workers[a.ID].adapter = gate
	if err := m.RefreshCatalog(InstanceRequest{InstanceID: a.ID}); err != nil {
		t.Fatal(err)
	}
	awaitConcurrency(t, gate.entered)
	if err := m.Cancel(InstanceRequest{InstanceID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(t.Context(), a.ID, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("independent cancel: %v", err)
	}
	if _, err := m.ResolveFor(a, compatibility.Transcription); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(t.Context(), b.ID, 0); err != nil {
		t.Fatal(err)
	}
	r, err := m.ReserveInstances([]Instance{a, b})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Finish(false)
	if _, err := m.ResolveFor(a, compatibility.Transcription); !errors.Is(err, ErrNotReady) {
		t.Fatalf("inventory fence: %v", err)
	}
}

func waitInstance(t *testing.T, m *Manager, id, state string) InstanceStatus {
	t.Helper()
	deadline := time.After(testwait.Limit)
	for {
		for _, s := range m.Instances() {
			if s.Instance.ID == id && s.Status.State == state && s.Status.Phase == "" {
				return s
			}
		}
		select {
		case <-deadline:
			t.Fatalf("instance %s never became %s: %+v", id, state, m.Instances())
		case <-time.After(time.Millisecond):
		}
	}
}

func TestManagerRealAdaptersIsolatePathsAndRestartGenerations(t *testing.T) {
	root := t.TempDir()
	one := Instance{ID: LegacyInstanceID, Name: "Legacy", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	two := Instance{ID: "second", Name: "Second", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	m := NewManager(ManagerOptions{Directory: root, Instances: []Instance{one, two}})
	if _, err := os.Stat(filepath.Join(root, "managed-runtime")); !os.IsNotExist(err) {
		t.Fatal("constructor performed I/O", err)
	}
	for _, i := range []Instance{one, two} {
		dir := filepath.Join(root, "managed-runtimes", i.ID)
		if i.ID == LegacyInstanceID {
			dir = filepath.Join(root, "managed-runtime")
		}
		a, _ := managedAdapterFixture(t, dir)
		if err := a.Pull(t.Context(), i.Model, nil); err != nil {
			t.Fatal(err)
		}
		m.workers[i.ID].adapter = a
		m.workers[i.ID].status.Supported = true
	}
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, i := range []Instance{one, two} {
		waitInstance(t, m, i.ID, "installed")
		if err := m.Start(InstanceRequest{InstanceID: i.ID}); err != nil {
			t.Fatal(err)
		}
		waitInstance(t, m, i.ID, "running")
	}
	before, err := m.ResolveFor(one, compatibility.Realtime)
	if err != nil {
		t.Fatal(err)
	}
	other, err := m.ResolveFor(two, compatibility.Transcription)
	if err != nil || other.BaseURL == before.BaseURL {
		t.Fatalf("distinct servers: %+v %v", other, err)
	}
	if err := before.ValidateFor(one, compatibility.Realtime); err != nil {
		t.Fatal(err)
	}
	if before.ValidateFor(two, compatibility.Realtime) == nil || before.ValidateFor(one, compatibility.Transcription) == nil {
		t.Fatal("endpoint matched another owner or task")
	}
	if before.Model != "actual GGUF name" {
		t.Fatal("lost authoritative API model", before)
	}
	if err := m.Stop(InstanceRequest{InstanceID: one.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, one.ID, "stopped")
	if err := m.Start(InstanceRequest{InstanceID: one.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, one.ID, "running")
	after, err := m.ResolveFor(one, compatibility.Transcription)
	if err != nil || after.Generation <= before.Generation {
		t.Fatalf("restart reused endpoint generation: before=%+v after=%+v err=%v", before, after, err)
	}
	if err := m.Remove(InstanceRequest{InstanceID: one.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, one.ID, "not_installed")
	if _, err := os.Stat(filepath.Join(root, "managed-runtime")); !os.IsNotExist(err) {
		t.Fatal("legacy removal failed", err)
	}
	if _, err := os.Stat(filepath.Join(root, "managed-runtimes", two.ID, "runtime")); err != nil {
		t.Fatal("legacy removal deleted sibling", err)
	}
	client := loopbackClient()
	defer client.CloseIdleConnections()
	var models struct{ Data []struct{ ID string } }
	if err := metadataJSON(t.Context(), client, other.BaseURL+"/models", &models); err != nil || len(models.Data) != 1 {
		t.Fatal("other server lost", err)
	}
}

func TestManagerIndependentlySupervisesInstances(t *testing.T) {
	secondProvider := registerTestProvider(t)
	one := Instance{ID: LegacyInstanceID, Name: "Voice", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	two := Instance{ID: "second", Name: "Files", Provider: secondProvider, Model: "nemotron-3.5"}
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{one, two}})
	adapters := map[string]*workerAdapter{}
	for id, w := range m.workers {
		a := &workerAdapter{installed: true, downloaded: true}
		adapters[id] = a
		w.adapter = a
		w.status.Supported = true
	}
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	for _, i := range []Instance{one, two} {
		waitInstance(t, m, i.ID, "installed")
		if err := m.Start(InstanceRequest{InstanceID: i.ID}); err != nil {
			t.Fatal(err)
		}
		waitInstance(t, m, i.ID, "running")
	}
	before, err := m.ResolveFor(two, compatibility.Transcription)
	if err != nil || before.InstanceID != two.ID || before.Model != "authoritative" || before.CatalogModel != two.Model || before.Generation == 0 {
		t.Fatalf("resolve %+v %v", before, err)
	}
	if _, err := m.ResolveFor(one, compatibility.PostProcessing); err == nil {
		t.Fatal("speech instance resolved as cleanup")
	}
	if err := m.Stop(InstanceRequest{InstanceID: one.ID}); err != nil {
		t.Fatal(err)
	}
	waitInstance(t, m, one.ID, "stopped")
	after, err := m.ResolveFor(two, compatibility.Transcription)
	if err != nil || after.Generation != before.Generation || after.BaseURL != before.BaseURL {
		t.Fatalf("stopping one changed other: %+v %v", after, err)
	}
	select {
	case <-adapters[two.ID].process.Done():
		t.Fatal("stopped another process")
	default:
	}
	old := two
	two.Name = "Renamed"
	if err := m.SetInstance(two); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveFor(old, compatibility.Transcription); err == nil {
		t.Fatal("stale definition resolved")
	}
	if _, err := m.ResolveFor(two, compatibility.Transcription); err != nil {
		t.Fatal(err)
	}
	one.Model = "parakeet-tdt"
	if err := m.SetInstance(one); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveFor(two, compatibility.Transcription); err != nil {
		t.Fatal("changing one invalidated another", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, a := range adapters {
		select {
		case <-a.process.Done():
		default:
			t.Fatal("shutdown left a child owned")
		}
	}
	if _, err := m.ResolveFor(two, compatibility.Transcription); err == nil {
		t.Fatal("resolved after shutdown")
	}
}
