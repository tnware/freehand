// Package local provisions and runs one explicitly selected speech engine.
// Hosts sharing a manager can also use [SpeechRequestFor] and
// [RealtimeOptions.ForEndpoint] without opening a second engine.
// Call managedruntime.RunSupervisor at the beginning of main.
// Use Install in a separate setup action, then Open for offline use.
// The caller owns the data directory and must close each engine.
// Use errors.Is and errors.As to classify failures. Unwrapped errors may
// contain sensitive information and should not be displayed.
package local

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/managedruntime"
)

// Options selects the same installation and models for [Install] and [Open].
type Options struct {
	// Directory is an absolute, host-owned data directory.
	Directory string
	// Provider selects an engine, for example managedruntime.NeMoSpeechCPP.
	Provider managedruntime.ProviderID
	// Model is a transcription model ID from the provider's catalog.
	Model string
	// Realtime requires live dictation support at setup and startup. Set it
	// for realtime-only models. The default requires file transcription.
	Realtime bool
	// DiarizationModel optionally selects a compatible NeMo speaker model.
	// Selecting it does not request labels for every file.
	DiarizationModel string
	// SpeechModel optionally selects a NeMo synthesis model to load alongside Model.
	SpeechModel string
	// InstanceID defaults to the provider ID, as in freehand-transcribe.
	// Preserve this value when reusing an installation.
	InstanceID string
}

func (o Options) role() compatibility.Role {
	if o.Realtime {
		return compatibility.Realtime
	}
	return compatibility.Transcription
}

func (o Options) instance() managedruntime.Instance {
	id := o.InstanceID
	if id == "" {
		id = string(o.Provider)
	}
	return managedruntime.Instance{
		ID:               id,
		Name:             string(o.Provider),
		Provider:         o.Provider,
		Model:            o.Model,
		DiarizationModel: o.DiarizationModel,
		SpeechModel:      o.SpeechModel,
	}
}

// Validate checks the selection and absolute path without accessing storage.
// It does not check platform support or installation status.
func (o Options) Validate() error {
	if !filepath.IsAbs(o.Directory) {
		return managedruntime.ErrUnsafePath
	}
	_, err := managedruntime.QualifyInstance(o.instance(), o.role())
	return err
}

// Engine owns one running installation and its HTTP connection pool.
// Use [Open] to construct it. Do not copy an Engine.
type Engine struct {
	manager   *managedruntime.Manager
	instance  managedruntime.Instance
	client    *inference.Client
	lifetime  context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	closeErr  error
}

// Open starts the installed selection and waits for readiness. It never
// downloads or upgrades anything. Missing files match managedruntime.ErrNotInstalled.
// ctx bounds startup only. After success the caller must call [Engine.Close].
func Open(ctx context.Context, o Options) (*Engine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	i := o.instance()
	m := managedruntime.NewManager(managedruntime.ManagerOptions{Directory: o.Directory, Instances: []managedruntime.Instance{i}})
	life, cancel := context.WithCancel(context.Background())
	if err := start(ctx, life, m, i, o.role()); err != nil {
		cancel()
		return nil, errors.Join(err, m.Close())
	}
	return &Engine{manager: m, instance: i, client: inference.New(), lifetime: life, cancel: cancel}, nil
}

func start(ctx, life context.Context, m *managedruntime.Manager, i managedruntime.Instance, role compatibility.Role) error {
	if err := m.Initialize(life); err != nil {
		return err
	}
	// No other controller can change this private manager. Explicit Start
	// distinguishes a missing installation from an unavailable endpoint.
	if err := operationError(m.WaitOperation(ctx, i.ID, 0)); err != nil {
		return err
	}
	if err := m.Start(managedruntime.InstanceRequest{InstanceID: i.ID}); err != nil {
		return err
	}
	if err := operationError(m.WaitOperation(ctx, i.ID, 0)); err != nil {
		return err
	}
	ep, err := m.ResolveFor(i, role)
	if err != nil {
		return err
	}
	return ep.Validate(role)
}

// Close cancels active requests, shuts down the server and releases the
// installation after the child exits. Concurrent and repeated calls are safe.
func (e *Engine) Close() error {
	e.closeOnce.Do(func() {
		e.cancel()
		e.client.CloseIdleConnections()
		e.closeErr = e.manager.Close()
	})
	return e.closeErr
}

func (e *Engine) resolve(role compatibility.Role) (managedruntime.ResolvedEndpoint, error) {
	if e.lifetime.Err() != nil {
		return managedruntime.ResolvedEndpoint{}, managedruntime.ErrNotReady
	}
	return e.manager.ResolveFor(e.instance, role)
}

func (e *Engine) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(e.lifetime, cancel)
	return ctx, func() { stop(); cancel() }
}
