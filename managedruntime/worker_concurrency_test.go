package managedruntime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.tnw.sh/freehand/internal/testwait"
)

func runningConcurrencyWorker(t *testing.T) *worker {
	t.Helper()
	s := newTestWorker(t, true)
	s.status.Supported = true
	s.adapter = &workerAdapter{installed: true, downloaded: true}
	if err := s.startup(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	waitWorker(t, s, "running")
	return s
}

func awaitConcurrency(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(testwait.Limit):
		t.Fatal("barrier timed out")
	}
}

// idleAdmission models the host contract: activity reserves admission until its
// active state is published. The runtime only receives the idle-check callback;
// recording, file transcription, and the host activity coordinator stay outside
// the library.
type idleAdmission struct {
	mu     sync.Mutex
	active atomic.Bool
}

func (a *idleAdmission) begin() func() {
	a.mu.Lock()
	return a.mu.Unlock
}

func (a *idleAdmission) check() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active.Load() {
		return errors.New("host activity is active")
	}
	return nil
}

func TestAdmissionFencedAfterIdleCheck(t *testing.T) {
	s := runningConcurrencyWorker(t)
	var admission idleAdmission
	checked, resume := make(chan struct{}), make(chan struct{})
	s.checkIdle = func() error { err := admission.check(); close(checked); <-resume; return err }
	stopped := make(chan error, 1)
	go func() { stopped <- s.Stop() }()
	awaitConcurrency(t, checked)
	release := admission.begin()
	_, resolveErr := resolveWorker(s)
	release()
	close(resume)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	waitWorker(t, s, "stopped")
	if resolveErr == nil {
		t.Fatal("host captured endpoint after idle guard released and before stop transition")
	}
}

func TestPublicationBeforeIdleCheckRejectsMutation(t *testing.T) {
	s := runningConcurrencyWorker(t)
	var admission idleAdmission
	release := admission.begin()
	endpoint, err := resolveWorker(s)
	if err != nil {
		release()
		t.Fatal(err)
	}
	entered := make(chan struct{})
	s.checkIdle = func() error { close(entered); return admission.check() }
	stopped := make(chan error, 1)
	go func() { stopped <- s.Stop() }()
	awaitConcurrency(t, entered)
	admission.active.Store(true) // Host publishes active work before releasing admission.
	release()
	if err := <-stopped; err == nil {
		t.Fatal("runtime stopped admitted host activity")
	}
	got, err := resolveWorker(s)
	if err != nil || got != endpoint {
		t.Fatalf("admitted endpoint lost: %+v %v", got, err)
	}
}
