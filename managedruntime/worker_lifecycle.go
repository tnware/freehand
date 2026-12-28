package managedruntime

import (
	"context"
	"errors"
	"sync"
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
	s.lockErr = ErrNotReady // Block other operations until startup owns the installation.
	supported := s.status.Supported
	s.mu.Unlock()
	if !supported {
		return nil
	}
	return s.run("startup", "", false, func(ctx context.Context) error {
		if err := s.ensureInstallation(); err != nil {
			return err
		}
		if err := s.inspect(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		ready := s.configuration.Enabled && s.configuration.AutoStart
		ready = ready && s.configuration.installed(s.status.Models)
		s.mu.Unlock()
		if ready {
			return s.startProcess(ctx)
		}
		return nil
	})
}

// Only the currently admitted operation may acquire the installation.
// A catalog refresh can retry a failed lock without re-creating the worker.
func (s *worker) ensureInstallation() error {
	s.mu.Lock()
	held := s.lockFile != nil
	s.mu.Unlock()
	if held {
		return nil
	}
	file, err := lockInstallation(s.directory)
	if err != nil {
		err = &hostError{failureMessage("startup", err), err}
	}
	s.mu.Lock()
	s.lockFile, s.lockErr = file, err
	s.mu.Unlock()
	return err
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

// drain is shared by retirement and shutdown. A timeout at the caller
// must not free an installation still in use by a worker or child process.
func (s *worker) drain() {
	s.wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lockFile != nil {
		unlockInstallation(s.lockFile)
		s.lockFile.Close()
		s.lockFile = nil
	}
}

func waitWorkers(workers []*worker, timeout time.Duration) error {
	done := make(chan struct{})
	var draining sync.WaitGroup
	for _, w := range workers {
		draining.Go(w.drain)
	}
	go func() {
		draining.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		return errors.New("managed runtime shutdown exceeded its deadline")
	}
}
