package managedruntime

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.tnw.sh/freehand/compatibility"
)

type gatedInspection struct {
	workerAdapter
	entered, resume chan struct{}
}

func (a *gatedInspection) Inspect(ctx context.Context) (string, []Model, error) {
	close(a.entered)
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-a.resume:
		return a.workerAdapter.Inspect(ctx)
	}
}

func TestWaitForInspectionThenStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	i := Instance{ID: "example-runtime", Name: "Example runtime", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{i}})
	defer m.Close()
	a := &gatedInspection{workerAdapter: workerAdapter{installed: true, downloaded: true}, entered: make(chan struct{}), resume: make(chan struct{})}
	w := m.workers[i.ID]
	w.adapter = a
	w.status.Supported = true
	if err := m.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	awaitConcurrency(t, a.entered)
	request := InstanceRequest{InstanceID: i.ID}
	if err := m.Start(request); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected inspection in progress, got %v", err)
	}
	id := m.GetInstances()[0].Status.Operation.ID
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := m.WaitOperation(stopped, i.ID, id); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(a.resume)
	op, err := m.WaitOperation(ctx, i.ID, id)
	if err != nil || op.ID != id || op.Kind != "startup" || op.Outcome != OutcomeSucceeded {
		t.Fatalf("startup %+v: %v", op, err)
	}
	if err := m.Start(request); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(ctx, i.ID, id); !errors.Is(err, ErrOperationSuperseded) {
		t.Fatal(err)
	}
	ep, err := m.WaitReady(ctx, i, compatibility.Transcription)
	if err != nil || ep.Model != "authoritative" {
		t.Fatalf("endpoint=%+v: %v", ep, err)
	}
	i.Name = "edited"
	if _, err := m.WaitReady(ctx, i, compatibility.Transcription); !errors.Is(err, ErrNotReady) {
		t.Fatal(err)
	}
}

func TestWaitOperationTerminalErrors(t *testing.T) {
	i := Instance{ID: "test", Name: "Test", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{i}})
	defer m.Close()
	a := &workerAdapter{installed: true, pullEntered: make(chan struct{})}
	w := m.workers[i.ID]
	w.status.Supported = true
	w.adapter = a
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := m.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(ctx, i.ID, 0); err != nil {
		t.Fatal(err)
	}
	req := InstanceRequest{InstanceID: i.ID}
	if err := m.Start(req); err != nil {
		t.Fatal(err)
	}
	if op, err := m.WaitOperation(ctx, i.ID, 0); !errors.Is(err, ErrOperationFailed) || !errors.Is(err, ErrNotInstalled) || op.Outcome != OutcomeFailed || op.Error == "" {
		t.Fatalf("failed %+v: %v", op, err)
	}
	if err := m.DownloadModel(ModelRequest{InstanceID: i.ID, Model: i.Model}); err != nil {
		t.Fatal(err)
	}
	awaitConcurrency(t, a.pullEntered)
	if err := m.Cancel(req); err != nil {
		t.Fatal(err)
	}
	if op, err := m.WaitOperation(ctx, i.ID, 0); !errors.Is(err, context.Canceled) || op.Outcome != OutcomeCancelled {
		t.Fatalf("cancelled %+v: %v", op, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(ctx, i.ID, 0); !errors.Is(err, ErrNotReady) {
		t.Fatal(err)
	}
}

func TestNeMoFreshInstallChoices(t *testing.T) {
	if got := installableBackends(NeMoSpeechCPP, "windows", "amd64"); !slices.Equal(got, []string{"cpu", "cuda"}) {
		t.Fatal(got)
	}
	if got := installableBackends(NeMoSpeechCPP, "darwin", "arm64"); !slices.Equal(got, []string{"metal"}) {
		t.Fatal(got)
	}
	if _, ok := recipeFor(NeMoSpeechCPP, "windows", "amd64", "vulkan"); !ok {
		t.Fatal("cannot inspect existing Vulkan installation")
	}
}
