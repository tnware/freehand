package managedruntime

import (
	"context"
	"errors"
	"time"
)

// run reserves admission before calling guards, so UI tasks cannot overlap.
func (s *worker) run(phase, state string, guard bool, work func(context.Context) error) error {
	return s.runOperation(phase, state, guard, "", work)
}

func (s *worker) runOperation(phase, state string, guard bool, model string, work func(context.Context) error) error {
	s.mu.Lock()
	if err := s.admitLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.ctx == nil {
		s.mu.Unlock()
		return errors.New("Managed speech has not started yet.")
	}
	if s.process != nil && (phase == "install" || phase == "download") {
		s.mu.Unlock()
		return errors.New("Stop managed speech before changing runtime files.")
	}
	s.busy = true
	s.mu.Unlock()
	if guard {
		if err := s.idle(); err != nil {
			s.mu.Lock()
			s.busy = false
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Lock()
	if s.closed {
		s.busy = false
		s.mu.Unlock()
		return ErrNotReady
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.operationCancel = cancel
	s.status.StartupProgress = nil
	s.status.Phase = phase
	s.status.Acquisition = AcquisitionProgress{}
	s.status.Operation = Operation{ID: operationSequence.Add(1), Kind: phase, Model: model, Outcome: "running"}
	s.status.Error = ""
	s.status.Progress = -1
	if state != "" {
		s.status.State = state
	}
	// Reserve shutdown ownership while admission is still locked; launching
	// with WaitGroup.Go after unlocking would race Close.
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		started := time.Now()
		if s.logger != nil {
			s.logger.Info("managed operation started", "operation", phase)
		}
		s.notify()
		err := work(ctx)
		// Publish this terminal snapshot before a newly admitted operation's
		// initial notification, without advertising a terminal-but-busy state.
		s.publicationMu.Lock()
		s.mu.Lock()
		keep := (phase == "start" || phase == "startup" || phase == "restart") && err == nil && s.process != nil
		if !keep {
			cancel()
		}
		s.operationCancel = nil
		s.status.StartupProgress = nil
		s.startingProcess = nil
		s.status.Phase = ""
		s.status.Progress = -1
		kind := "none"
		s.status.Operation.Outcome = "succeeded"
		if err != nil {
			if errors.Is(err, context.Canceled) {
				kind = "cancelled"
				s.status.Operation.Outcome = "cancelled"
				if s.process == nil {
					if s.status.Backend == "" {
						s.status.State = "not_installed"
					} else {
						s.status.State = "installed"
					}
				}
			} else {
				kind = "runtime"
				s.status.Operation.Outcome = "failed"
				s.status.Error = "Managed speech could not complete the operation. Check setup and try again."
				if errors.Is(err, errProviderRunning) {
					s.status.Error = errProviderRunning.Error()
				}
				if errors.Is(err, errCUDAUnavailable) {
					s.status.Error = errCUDAUnavailable.Error()
				}
				// Metadata failure does not invalidate a separately supervised live
				// process. Its monitor still clears the endpoint on process exit.
				if phase != "catalog" || s.process == nil || s.status.State != "running" || !s.endpoint.Enabled || s.endpoint.BaseURL == "" || s.endpoint.Model == "" {
					s.status.State = "error"
					s.endpoint = runtimeEndpoint{}
				}
			}
		}
		s.status.Operation.Error = s.status.Error
		if s.closed {
			s.status.State = "stopped"
			s.endpoint = runtimeEndpoint{}
		}
		s.busy = false
		snapshot := s.publicationLocked()
		s.mu.Unlock()
		if s.logger != nil {
			s.logger.Info("managed operation finished", "operation", phase, "error_kind", kind, "duration_ms", time.Since(started).Milliseconds())
		}
		if s.changed != nil {
			s.changed(snapshot)
		}
		s.publicationMu.Unlock()
	}()
	return nil
}
