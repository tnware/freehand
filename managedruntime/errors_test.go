package managedruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

type failingInspection struct {
	workerAdapter
	err error
}

func (a *failingInspection) Inspect(context.Context) (string, []Model, error) {
	return "", nil, a.err
}

func TestOperationCauseRemainsPrivate(t *testing.T) {
	for _, cause := range []error{ErrIntegrity, ErrUnsafePath, ErrSupervisorRequired, os.ErrPermission} {
		t.Run(cause.Error(), func(t *testing.T) {
			i := Instance{ID: "voice", Name: "Voice", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
			m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{i}})
			defer m.Close()
			w := m.workers[i.ID]
			w.status.Supported = true
			w.adapter = &failingInspection{err: fmt.Errorf("private-path: %w", cause)}
			if err := m.Initialize(t.Context()); err != nil {
				t.Fatal(err)
			}
			op, err := m.WaitOperation(t.Context(), i.ID, 0)
			if !errors.Is(err, ErrOperationFailed) || !errors.Is(err, cause) {
				t.Fatalf("missing classification: %v", err)
			}
			if errors.Is(cause, ErrUnsafePath) && op.Error == failureMessage("", os.ErrPermission) {
				t.Fatalf("expected storage guidance, got %q", op.Error)
			}
			if strings.Contains(fmt.Sprint(err, op, m.Instances()), "private-path") {
				t.Fatal("cause appeared in public output")
			}
		})
	}
}

func TestHostCallbackCauses(t *testing.T) {
	i := Instance{ID: "voice", Name: "Voice", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	private := errors.New("private-path")
	m := NewManager(ManagerOptions{Directory: t.TempDir(), Instances: []Instance{i},
		CheckIdle:     func() error { return private },
		SaveInstances: func([]Instance) error { return private },
	})
	defer m.Close()
	w := m.workers[i.ID]
	w.status.Supported = true
	w.adapter = &workerAdapter{}
	if err := m.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WaitOperation(t.Context(), i.ID, 0); err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, private) || strings.Contains(err.Error(), private.Error()) {
			t.Fatalf("callback failure: %v", err)
		}
	}
	check(m.Start(InstanceRequest{InstanceID: i.ID}))
	check(m.SetInstance(i))
	_, err := m.ReserveInstances([]Instance{i})
	check(err)
	m.checkIdle = nil
	check(m.SetInstance(i))
}

func TestAdmissionErrorsAreClassifiable(t *testing.T) {
	instance := Instance{ID: "errors", Name: "Errors", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	request := InstanceRequest{InstanceID: instance.ID}
	manager := NewManager(ManagerOptions{Instances: []Instance{instance}})

	reservation, err := manager.ReserveInstances([]Instance{instance})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(request); !errors.Is(err, ErrBusy) {
		t.Fatalf("reserved inventory admission: got %v, want ErrBusy", err)
	}
	reservation.Finish(false)

	// This checks admission only, independently of the test host and without
	// initializing the manager, inspecting files, or launching a runtime.
	manager.workers[instance.ID].status.Supported = false
	if err := manager.Start(request); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported host admission: got %v, want ErrUnsupported", err)
	}
	if _, err := manager.ResolveFor(instance, "transcription"); !errors.Is(err, ErrNotReady) {
		t.Fatalf("unavailable endpoint admission: got %v, want ErrNotReady", err)
	}
}
