package managedruntime

import (
	"errors"
	"testing"
)

func TestAdmissionErrorsAreClassifiable(t *testing.T) {
	instance := Instance{ID: "errors", Name: "Errors", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
	request := InstanceRequest{InstanceID: instance.ID}
	manager := NewManager(ManagerOptions{Instances: []Instance{instance}})

	reservation, err := ReserveInstances(manager, []Instance{instance})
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
