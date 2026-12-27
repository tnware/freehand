package managedruntime

import (
	"context"
	"errors"
	"time"
)

func (s *worker) startProcess(ctx context.Context) error {
	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		return context.Canceled
	}
	p := s.configuration
	generation := s.generation
	if s.process != nil {
		defer s.mu.Unlock()
		if !s.liveEndpointLocked() {
			return ErrNotReady
		}
		s.status.State = "running"
		return nil
	}
	installed := false
	speechInstalled := p.SpeechModel == ""
	for _, m := range s.status.Models {
		if m.ID == p.Model && m.Installed {
			installed = true
		}
		if m.ID == p.SpeechModel && m.Installed {
			speechInstalled = true
		}
	}
	s.mu.Unlock()

	if !p.Enabled {
		return ErrNotReady
	}
	if !installed || !speechInstalled {
		return ErrNotInstalled
	}
	// Auto-start first inspects the installation, which reports "installed".
	// Publish the launch transition before adapters report readiness progress.
	s.mu.Lock()
	if s.closed || ctx.Err() != nil || generation != s.generation {
		s.mu.Unlock()
		return context.Canceled
	}
	entering := s.status.State != "starting"
	s.status.State = "starting"
	s.mu.Unlock()
	if entering {
		s.notify()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = s.observeStartup(ctx)
	proc, endpoint, err := s.providerProcess.startModels(ctx, s.adapter, p.Model, p.SpeechModel)
	if err != nil {
		if proc != nil {
			s.discardProcess(proc)
		}
		if ctx.Err() == nil {
			s.recheck()
		}
		return err
	}
	if proc == nil || !endpoint.Enabled || endpoint.BaseURL == "" || endpoint.Model == "" || (p.SpeechModel != "" && endpoint.SpeechModel == "") {
		if proc != nil {
			s.discardProcess(proc)
		}
		return ErrNotReady
	}
	s.mu.Lock()
	if s.closed || ctx.Err() != nil || generation != s.generation {
		s.mu.Unlock()
		s.discardProcess(proc)
		return context.Canceled
	}
	s.generation = leaseGeneration.Add(1) // Every newly owned endpoint has a distinct lease generation.
	endpoint.Realtime = p.Realtime
	s.process = proc
	s.endpoint = endpoint
	s.processCancel = s.operationCancel
	s.operationCancel = nil // The monitor now owns this launch context.
	s.status.State = "running"
	// Reserve shutdown ownership while admission is still locked; launching
	// with WaitGroup.Go after unlocking would race Close.
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		select {
		case <-proc.Done():
		case <-s.ctx.Done():
			proc.Kill()
			<-proc.Done()
		}
		s.mu.Lock()
		if s.process != proc {
			s.mu.Unlock()
			return
		}
		s.process = nil
		s.endpoint = runtimeEndpoint{}
		if s.processCancel != nil {
			s.processCancel()
			s.processCancel = nil
		}
		if !s.closed {
			s.status.State = "error"
			s.status.Error = "Managed speech stopped unexpectedly. Start it again when ready."
		}
		closed := s.closed
		s.mu.Unlock()
		if !closed {
			s.recheck()
		}
		s.notify()
	}()
	return nil
}

// Called inside an admitted start operation, whose WaitGroup reservation is
// still held. Rejected launches remain owned until the OS confirms their exit.
func (s *worker) discardProcess(proc processHandle) {
	proc.Kill()
	s.wg.Go(func() { <-proc.Done() })
}

func (s *worker) Start() error { return s.run("start", "starting", true, s.startProcess) }

func (s *worker) stopProcess(ctx context.Context) error {
	s.mu.Lock()
	p := s.process
	s.process = nil
	s.endpoint = runtimeEndpoint{}
	if s.processCancel != nil {
		s.processCancel()
		s.processCancel = nil
	}
	s.mu.Unlock()
	if p != nil {
		p.Kill()
		select {
		case <-p.Done():
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(4 * time.Second):
			return errors.New("Managed speech did not stop in time.")
		}
	}
	s.mu.Lock()
	if s.status.Backend == "" {
		s.status.State = "not_installed"
	} else {
		s.status.State = "stopped"
	}
	s.mu.Unlock()
	return nil
}

func (s *worker) Stop() error { return s.run("stop", "stopping", true, s.stopProcess) }

func (s *worker) Restart() error {
	return s.run("restart", "stopping", true, func(ctx context.Context) error {
		if err := s.stopProcess(ctx); err != nil {
			return err
		}
		return s.startProcess(ctx)
	})
}

func (s *worker) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.status.Supported {
		return ErrUnsupported
	}
	if s.closed {
		return ErrNotReady
	}
	if s.operationCancel != nil {
		s.operationCancel()
	}
	return nil
}
