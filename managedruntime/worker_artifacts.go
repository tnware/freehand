package managedruntime

import (
	"context"
	"errors"
	"math"
	"os"
	"slices"
	"time"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

func (s *worker) inspect(ctx context.Context) error {
	backend, models, err := s.adapter.Inspect(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	pinned := s.provider.descriptor().Version
	if errors.Is(err, os.ErrNotExist) {
		s.status.Backend = ""
		s.status.Version, s.status.UpdateAvailable = pinned, false
		s.status.Models = []Model{}
		if s.process == nil {
			s.status.State = "not_installed"
		}
		return nil
	}
	if err != nil {
		return err
	}
	s.status.Backend = backend
	s.status.Models = append([]Model{}, models...)
	s.status.Version = pinned
	if a, ok := s.adapter.(versionedInstallation); ok {
		s.status.Version = a.installedVersion(backend)
	}
	s.status.UpdateAvailable = s.status.Version != pinned
	if s.process == nil {
		s.status.State = "installed"
	} else {
		s.status.State = "running"
	}
	return nil
}

// versionedInstallation is implemented by adapters that keep supporting an
// older pinned release after the recipe moves on.
type versionedInstallation interface {
	installedVersion(backend string) string
}

type backendInstaller interface {
	InstallBackend(context.Context, string, func(float64)) (string, error)
}

func (s *worker) InstallBackend(backend string) (*OperationHandle, error) {
	if !KnownBackend(backend) {
		return nil, errors.New("choose a supported runtime binary")
	}
	a, ok := s.adapter.(backendInstaller)
	if !ok {
		return nil, errors.New("this provider does not support explicit backend selection")
	}
	return s.replaceRuntime(func(ctx context.Context, progress func(float64)) (string, error) {
		return a.InstallBackend(ctx, backend, progress)
	})
}

// replaceRuntime owns the runtime files until the installation publishes.
func (s *worker) replaceRuntime(install func(context.Context, func(float64)) (string, error)) (*OperationHandle, error) {
	// Fence a child whose endpoint was cleared but whose Job Object is still
	// draining, and prevent another owner starting until publication finishes.
	owner := s.providerProcess
	if !owner.mu.TryLock() {
		return nil, errProviderRunning
	}
	if owner.process != nil {
		select {
		case <-owner.process.Done():
			owner.process = nil
		default:
			owner.mu.Unlock()
			return nil, errProviderRunning
		}
	}
	h, err := s.install(func(ctx context.Context, progress func(float64)) (string, error) {
		defer owner.mu.Unlock()
		return install(ctx, progress)
	}, true)
	if err != nil {
		owner.mu.Unlock()
	}
	return h, err
}

func (s *worker) Install() (*OperationHandle, error) {
	s.mu.Lock()
	installed := s.status.Backend != "" || s.status.State == "error"
	s.mu.Unlock()
	if installed {
		// Install can replace an older or damaged runtime.
		return s.replaceRuntime(s.adapter.Install)
	}
	return s.install(s.adapter.Install, false)
}

func (s *worker) install(install func(context.Context, func(float64)) (string, error), guard bool) (*OperationHandle, error) {
	return s.runOperation("install", "installing", guard, "", func(ctx context.Context) error {
		s.mu.Lock()
		running := s.process != nil
		s.mu.Unlock()
		if running {
			return ErrBusy
		}
		last, at := math.Inf(-1), time.Time{}
		_, err := install(ctx, func(p float64) {
			if math.IsNaN(p) || math.IsInf(p, 0) {
				p = -1
			}
			if p > 1 {
				p = 1
			}
			if p < 0 {
				p = -1
			}
			// The installer reports every write. A host redraws for each status,
			// so a large archive must not publish thousands of them.
			now := time.Now()
			if p == last || p < 1 && now.Sub(at) < acquisitionInterval {
				return
			}
			last, at = p, now
			s.mu.Lock()
			s.status.Progress = p
			s.mu.Unlock()
			s.notify()
		})
		if err != nil {
			return err
		}
		return s.inspect(ctx)
	})
}

// RefreshCatalog reads every installed file again instead of trusting earlier checks.
func (s *worker) RefreshCatalog() error {
	return s.run("catalog", "", false, func(ctx context.Context) error {
		if err := s.ensureInstallation(); err != nil {
			return err
		}
		s.recheck()
		return s.inspect(ctx)
	})
}

// recheck discards earlier file checks. Damage is one reason for a failed start.
func (s *worker) recheck() {
	if a, ok := s.adapter.(interface{ recheck() error }); ok {
		_ = a.recheck()
	}
}

func (s *worker) DownloadModel(id string) (*OperationHandle, error) {
	if !s.supportsModel(id) {
		return nil, errors.New("choose a supported managed speech model")
	}
	for _, model := range s.GetStatus().Models {
		if model.ID == id && model.RequiresUpdate {
			return nil, ErrUpdateRequired
		}
	}
	return s.runOperation("download", "installing", false, id, func(ctx context.Context) error {
		if err := s.adapter.Pull(ctx, id, func(p AcquisitionProgress) { s.acquisitionProgress(ctx, p) }); err != nil {
			return err
		}
		if err := s.inspect(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, model := range s.status.Models {
			if model.ID == id && model.Installed {
				return nil
			}
		}
		return artifact.ErrIntegrity
	})
}

func (s *worker) RemoveModel(id string) error {
	if !s.supportsModel(id) {
		return errors.New("choose a supported managed speech model")
	}
	return s.run("remove_model", "", true, func(ctx context.Context) error {
		s.mu.Lock()
		selected := slices.Contains(s.configuration.selected(), id)
		s.mu.Unlock()
		if selected {
			if err := s.stopProcess(ctx); err != nil {
				return err
			}
		}
		if err := s.adapter.RemoveModel(ctx, id); err != nil {
			return err
		}
		return s.inspect(ctx)
	})
}

func (s *worker) Remove() error {
	return s.run("remove", "stopping", true, func(ctx context.Context) error {
		if err := s.stopProcess(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		s.outputLaunch++
		s.output.clear()
		s.mu.Unlock()
		if err := s.adapter.Remove(ctx); err != nil {
			return err
		}
		return s.inspect(ctx)
	})
}
