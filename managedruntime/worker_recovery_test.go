package managedruntime

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"go.tnw.sh/freehand/internal/testwait"
)

type recoveryAdapter struct {
	workerAdapter
	inspectError atomic.Bool
	entered      chan struct{}
	resume       chan struct{}
}

func (a *recoveryAdapter) Inspect(ctx context.Context) (string, []Model, error) {
	if a.inspectError.Load() {
		if a.entered != nil {
			close(a.entered)
			<-a.resume
		}
		return "", nil, errors.New("private catalog failure")
	}
	return a.workerAdapter.Inspect(ctx)
}
func catalogComplete(t *testing.T, s *worker) {
	t.Helper()
	deadline := time.After(testwait.Limit)
	for {
		s.mu.Lock()
		busy := s.busy
		s.mu.Unlock()
		if !busy {
			return
		}
		select {
		case <-deadline:
			t.Fatal("catalog did not complete")
		case <-time.After(time.Millisecond):
		}
	}
}
func TestCatalogFailurePreservesLiveEndpointAndRecovery(t *testing.T) {
	s := runningConcurrencyWorker(t)
	original, err := resolveWorker(s)
	if err != nil {
		t.Fatal(err)
	}
	a := &recoveryAdapter{workerAdapter: workerAdapter{installed: true, downloaded: true}}
	s.adapter = a
	a.inspectError.Store(true)
	if err := s.RefreshCatalog(); err != nil {
		t.Fatal(err)
	}
	catalogComplete(t, s)
	st := s.GetStatus()
	got, err := resolveWorker(s)
	if st.State != "running" || st.Error == "" || st.Error == "private catalog failure" || err != nil || got != original {
		t.Fatalf("catalog failure broke independently live process: state=%+v endpoint=%+v err=%v", st, got, err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitWorker(t, s, "running")
	got, err = resolveWorker(s)
	if err != nil || got != original {
		t.Fatalf("restart retained process without endpoint: %+v %v", got, err)
	}
	a.inspectError.Store(false)
	if err := s.RefreshCatalog(); err != nil {
		t.Fatal(err)
	}
	waitWorker(t, s, "running")
	if st := s.GetStatus(); st.Error != "" {
		t.Fatalf("recovery kept stale error: %+v", st)
	}
}
func TestCatalogFailureCannotResurrectExitedProcess(t *testing.T) {
	s := runningConcurrencyWorker(t)
	a := &recoveryAdapter{entered: make(chan struct{}), resume: make(chan struct{})}
	a.inspectError.Store(true)
	s.adapter = a
	s.mu.Lock()
	proc := s.process
	s.mu.Unlock()
	if err := s.RefreshCatalog(); err != nil {
		t.Fatal(err)
	}
	awaitConcurrency(t, a.entered)
	proc.Kill()
	deadline := time.After(testwait.Limit)
	for {
		s.mu.Lock()
		gone := s.process == nil
		s.mu.Unlock()
		if gone {
			break
		}
		select {
		case <-deadline:
			close(a.resume)
			t.Fatal("process monitor did not clear endpoint")
		case <-time.After(time.Millisecond):
		}
	}
	close(a.resume)
	catalogComplete(t, s)
	if _, err := resolveWorker(s); err == nil || s.GetStatus().State == "running" {
		t.Fatal("catalog failure resurrected dead endpoint")
	}
}

type removalFailure struct{ workerAdapter }

func (*removalFailure) RemoveModel(context.Context, string) error {
	return errors.New("private removal failure")
}

func TestUnrelatedRemovalFailurePreservesEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		inspect bool
	}{
		{"delete", false}, {"reinspect", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := runningConcurrencyWorker(t)
			before, err := resolveWorker(w)
			if err != nil {
				t.Fatal(err)
			}
			if tc.inspect {
				a := &recoveryAdapter{}
				a.inspectError.Store(true)
				w.adapter = a
			} else {
				w.adapter = &removalFailure{}
			}
			if err := w.RemoveModel("parakeet-tdt"); err != nil {
				t.Fatal(err)
			}
			catalogComplete(t, w)
			if st := w.GetStatus(); st.Operation.Outcome != "failed" || st.State != "running" {
				t.Fatalf("state=%s, operation=%+v", st.State, st.Operation)
			}
			if got, err := resolveWorker(w); err != nil || got != before {
				t.Fatalf("lost endpoint: %+v, %v", got, err)
			}
			if err := w.Start(); err != nil {
				t.Fatal(err)
			}
			catalogComplete(t, w)
			if got, err := resolveWorker(w); err != nil || got != before {
				t.Fatalf("start lost endpoint: %+v, %v", got, err)
			}
		})
	}
}

// Quick checks trust a file's size and date. A failed start and a manual
// refresh must not.
func TestDamageBehindUnchangedDateIsFound(t *testing.T) {
	for _, trigger := range []string{"refresh", "failed start"} {
		t.Run(trigger, func(t *testing.T) {
			root := t.TempDir()
			a, _ := managedAdapterFixture(t, root)
			if err := a.Pull(t.Context(), "nemotron-3.5", nil); err != nil {
				t.Fatal(err)
			}
			s := newTestWorker(t, false)
			s.status.Supported, s.adapter = true, a
			s.configuration.Enabled = true
			t.Cleanup(func() { _ = s.Close() })
			if err := s.startup(t.Context()); err != nil {
				t.Fatal(err)
			}
			waitWorker(t, s, "installed")
			path := nemoByID["nemotron-3.5"].modelSpec.path(root)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if trigger == "refresh" {
				if err := s.RefreshCatalog(); err != nil {
					t.Fatal(err)
				}
				s.wg.Wait()
				if s.GetStatus().Models[0].Installed {
					t.Fatal("refresh trusted a damaged model")
				}
				return
			}
			launch := a.launch
			launches := 0
			a.launch = func(context.Context, string, []string, string, []string) (processHandle, error) {
				launches++
				return nil, errors.New("cannot load model")
			}
			for range 2 {
				if err := s.Start(); err != nil {
					t.Fatal(err)
				}
				s.wg.Wait()
			}
			a.launch = launch
			if launches != 1 {
				t.Fatalf("launched a damaged model %d times", launches)
			}
		})
	}
}
