package managedruntime

import (
	"context"
	"errors"
	"os"
	"testing"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// LocalFixture replaces only the provider adapter for tests of public
// callers. Manager admission, locking, endpoint leases and HTTP stay real.
type LocalFixture struct {
	provider
	workerAdapter
	source        artifact.Source
	BaseURL       string
	Launches      int
	Downloads     []string
	Backend       string
	StartEntered  chan struct{}
	SwappedVoices bool
}

func LocalProviderFixture(t *testing.T, id ProviderID, base string) *LocalFixture {
	t.Helper()
	original := providers[id]
	f := &LocalFixture{provider: original, BaseURL: base}
	providers[id] = f
	t.Cleanup(func() { providers[id] = original })
	return f
}

func (f *LocalFixture) descriptor() ProviderDescriptor {
	d := f.provider.descriptor()
	d.Supported = true
	return d
}

func (f *LocalFixture) newAdapter(root string, source artifact.Source) runtimeAdapter {
	f.source = source
	return f
}

func (f *LocalFixture) Inspect(ctx context.Context) (string, []Model, error) {
	if !f.installed {
		return "", nil, os.ErrNotExist
	}
	var models []Model
	for _, id := range f.Downloads {
		models = append(models, Model{ID: id, Installed: true})
	}
	return f.Backend, models, nil
}

func (f *LocalFixture) InstallBackend(ctx context.Context, backend string, progress func(float64)) (string, error) {
	f.Backend = backend
	f.installed = true
	return backend, nil
}

func (f *LocalFixture) Pull(ctx context.Context, id string, _ func(AcquisitionProgress)) error {
	if !f.installed {
		return errors.New("model before engine")
	}
	if f.source != nil {
		r, err := f.source(ctx, artifact.Request{Filename: id})
		if err != nil {
			return err
		}
		r.Close()
	}
	f.Downloads = append(f.Downloads, id)
	return nil
}

func (f *LocalFixture) startConfigured(ctx context.Context, cfg workerConfig) (processHandle, runtimeEndpoint, error) {
	f.Launches++
	if f.StartEntered != nil {
		close(f.StartEntered)
		<-ctx.Done()
		return nil, runtimeEndpoint{}, ctx.Err()
	}
	p := &fakeProcess{done: make(chan struct{})}
	p.closeJob = func() { close(p.done) }
	f.process = p
	ep := runtimeEndpoint{Enabled: true, Model: "authoritative", BaseURL: f.BaseURL}
	if cfg.SpeechModel != "" {
		ep.SpeechModel = "loaded speech"
		ep.SwappedVoices = f.SwappedVoices
	}
	ep.FileDiarization = cfg.DiarizationModel != ""
	return p, ep, nil
}

func (f *LocalFixture) Exit() { f.process.Kill() }
