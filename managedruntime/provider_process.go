package managedruntime

import (
	"context"
	"errors"
	"sync"
)

var errProviderRunning = errors.New("this runtime provider is already starting or running; stop it before starting another installation")

// Per installation, or shared across a provider when requested. Keep the child
// identity until actual exit, even after cancellation clears its endpoint.
// Holding this lock through Start also fences concurrent auto-starts.
type providerProcess struct {
	mu      sync.Mutex
	process processHandle
}

// start launches the primary model and its selected companions.
func (p *providerProcess) start(ctx context.Context, a runtimeAdapter, cfg workerConfig) (processHandle, runtimeEndpoint, error) {
	if !p.mu.TryLock() {
		return nil, runtimeEndpoint{}, errProviderRunning
	}
	defer p.mu.Unlock()
	if p.process != nil {
		select {
		case <-p.process.Done():
			p.process = nil
		default:
			return nil, runtimeEndpoint{}, errProviderRunning
		}
	}
	var proc processHandle
	var endpoint runtimeEndpoint
	var err error
	models := cfg.selected()
	if configured, ok := a.(interface {
		startConfigured(context.Context, workerConfig) (processHandle, runtimeEndpoint, error)
	}); ok {
		proc, endpoint, err = configured.startConfigured(ctx, cfg)
	} else if len(models) == 1 {
		proc, endpoint, err = a.Start(ctx, models[0])
	} else if combined, ok := a.(interface {
		StartModels(context.Context, string, string) (processHandle, runtimeEndpoint, error)
	}); ok && len(models) == 2 {
		proc, endpoint, err = combined.StartModels(ctx, models[0], models[1])
	} else {
		return nil, runtimeEndpoint{}, errors.New("this runtime cannot load these models together")
	}
	p.process = proc
	return proc, endpoint, err
}
