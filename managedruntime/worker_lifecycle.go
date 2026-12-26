package managedruntime

import (
	"context"
	"errors"
	"time"
)

func (s *worker) startup(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrNotReady
	}
	if s.ctx != nil {
		s.mu.Unlock()
		return nil
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	supported := s.status.Supported
	s.mu.Unlock()
	if !supported {
		return nil
	}
	return s.run("startup", "", false, func(ctx context.Context) error {
		if err := s.inspect(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		ready := s.configuration.Enabled && s.configuration.AutoStart
		installed := false
		speechInstalled := s.configuration.SpeechModel == ""
		for _, m := range s.status.Models {
			if m.ID == s.configuration.Model && m.Installed {
				installed = true
			}
			if m.ID == s.configuration.SpeechModel && m.Installed {
				speechInstalled = true
			}
		}
		s.mu.Unlock()
		if ready && installed && speechInstalled {
			return s.startProcess(ctx)
		}
		return nil
	})
}

// closeNow revokes admission and cancels children before any shutdown wait.
// Active-work guards do not apply once the owner is shutting down.
func (s *worker) closeNow() {
	s.mu.Lock()
	s.closed = true
	s.outputLaunch++
	s.output.enabled = false
	s.output.clear()
	s.status.StartupProgress = nil
	starting := s.startingProcess
	s.startingProcess = nil
	if s.cancel != nil {
		s.cancel()
	}
	if s.operationCancel != nil {
		s.operationCancel()
	}
	p := s.process
	s.process = nil
	s.endpoint = runtimeEndpoint{}
	s.status.State = "stopped"
	s.mu.Unlock()
	if starting != nil {
		starting.Kill()
	}
	if p != nil {
		p.Kill()
	}
}

func (s *worker) Close() error {
	s.closeNow()
	return waitWorkers([]*worker{s}, 8*time.Second)
}

func waitWorkers(workers []*worker, timeout time.Duration) error {
	done := make(chan struct{})
	go func() {
		for _, w := range workers {
			w.wg.Wait()
		}
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		return errors.New("Managed runtime shutdown exceeded its deadline.")
	}
}
