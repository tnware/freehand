package managedruntime

import (
	"context"
	"errors"
	"time"
)

// run reserves admission before calling guards so operations on this worker cannot overlap.
func (s *worker) run(phase, state string, guard bool, work func(context.Context) error) error {
	_, err := s.runOperation(phase, state, guard, "", work)
	return err
}

func (s *worker) runOperation(phase, state string, guard bool, model string, work func(context.Context) error) (*OperationHandle, error) {
	s.mu.Lock()
	if err := s.admitLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	// Reserve the first lock attempt for startup. Only refresh can retry it.
	retryLock := phase == "catalog" && s.lockErr != ErrNotReady
	if phase != "startup" && !retryLock && s.lockErr != nil {
		err := s.lockErr
		s.mu.Unlock()
		return nil, err
	}
	if s.ctx == nil {
		s.mu.Unlock()
		return nil, errors.New("managed speech has not started yet")
	}
	if s.process != nil && (phase == "install" || phase == "download") {
		s.mu.Unlock()
		return nil, errors.New("stop managed speech before changing runtime files")
	}
	s.busy = true
	s.mu.Unlock()
	if guard {
		if err := s.idle(); err != nil {
			s.mu.Lock()
			s.busy = false
			s.mu.Unlock()
			return nil, err
		}
	}
	s.mu.Lock()
	if s.closed {
		s.busy = false
		s.mu.Unlock()
		return nil, ErrNotReady
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.operationCancel = cancel
	s.status.StartupProgress = nil
	s.status.Phase = phase
	s.status.Acquisition = AcquisitionProgress{}
	s.status.Operation = Operation{ID: operationSequence.Add(1), Kind: phase, Model: model, Outcome: OutcomeRunning}
	s.completion = &operationCompletion{done: make(chan struct{})}
	handle := &OperationHandle{id: s.status.Operation.ID, completion: s.completion}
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
		// Sample before our own cleanup cancels ctx. A source may have
		// canceled its own transfer while this operation was still live.
		canceled := ctx.Err() != nil && errors.Is(err, context.Canceled)
		// Publish this terminal snapshot before a newly admitted operation's
		// initial notification, without advertising a terminal-but-busy state.
		s.publicationMu.Lock()
		s.mu.Lock()
		// A new launch transfers cancellation to its process monitor.
		// A repeated Start on an existing process still owns its temporary context.
		if s.operationCancel != nil {
			cancel()
		}
		s.operationCancel = nil
		s.status.StartupProgress = nil
		s.startingProcess = nil
		s.status.Phase = ""
		s.status.Progress = -1
		kind := "none"
		s.status.Operation.Outcome = OutcomeSucceeded
		if err != nil {
			if canceled {
				kind = "cancelled"
				s.status.Operation.Outcome = OutcomeCancelled
				if s.process == nil {
					if s.status.Backend == "" {
						s.status.State = "not_installed"
					} else {
						s.status.State = "installed"
					}
				}
			} else {
				kind = "runtime"
				s.status.Operation.Outcome = OutcomeFailed
				s.status.Error = failureMessage(phase, err)
				// Only a non-selected model can be removed without stopping the
				// active process. Its independent endpoint survives inspection errors.
				independent := phase == "catalog" || phase == "remove_model"
				if !independent || s.status.State != "running" || !s.liveEndpointLocked() {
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
		s.completion.result = s.status.Operation
		s.completion.cause = err
		close(s.completion.done)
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
	return handle, nil
}
