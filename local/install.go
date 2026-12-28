package local

import (
	"context"
	"errors"
	"fmt"
	"io"

	"go.tnw.sh/freehand/managedruntime"
)

// Installer customizes explicit setup. The zero value uses the provider's
// default binary selection and official download sources.
type Installer struct {
	// Backend selects a specific binary, such as "cpu" or "cuda".
	Backend string
	// OpenArtifact supplies pinned bytes, for example from an offline cache.
	// The manager verifies the data. A missing file never triggers a network fallback.
	OpenArtifact func(context.Context, managedruntime.ArtifactRequest) (io.ReadCloser, error)
	// Completed optionally receives each successful inspection, engine install
	// and model download. It runs synchronously between steps and before return.
	Completed func(managedruntime.Operation)
}

func (s Installer) finish(op managedruntime.Operation, err error) error {
	if err == nil && s.Completed != nil {
		s.Completed(op)
	}
	return operationError(op, err)
}

// Install installs or repairs the engine and acquires each selected model.
// It waits for verification and stops without starting an inference server.
func Install(ctx context.Context, o Options) error { return (Installer{}).Install(ctx, o) }

// Install performs [Install] with the specified binary and artifact source.
// Canceling ctx stops the owned work. Setup may upgrade an older installation.
func (s Installer) Install(ctx context.Context, o Options) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = o.Validate(); err != nil {
		return err
	}
	if s.Backend != "" && !managedruntime.KnownBackend(s.Backend) {
		return errors.New("choose a supported runtime binary")
	}
	i := o.instance()
	m := managedruntime.NewManager(managedruntime.ManagerOptions{
		Directory:    o.Directory,
		Instances:    []managedruntime.Instance{i},
		OpenArtifact: s.OpenArtifact,
	})
	defer func() { err = errors.Join(err, m.Close()) }()
	// Ending a wait returns the caller's context error. Close then cancels
	// and drains the manager without racing the wait for inspection.
	if err = m.Initialize(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	if err = s.finish(m.WaitOperation(ctx, i.ID, 0)); err != nil && !errors.Is(err, managedruntime.ErrIntegrity) {
		return fmt.Errorf("inspect: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	var op *managedruntime.OperationHandle
	if s.Backend == "" {
		op, err = m.BeginInstall(managedruntime.InstanceRequest{InstanceID: i.ID})
	} else {
		op, err = m.BeginInstallBackend(managedruntime.BackendRequest{InstanceID: i.ID, Backend: s.Backend})
	}
	if err != nil {
		return err
	}
	if err = s.finish(op.Wait(ctx)); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	for _, id := range []string{i.Model, i.DiarizationModel, i.SpeechModel} {
		if id == "" {
			continue
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		op, err = m.BeginDownloadModel(managedruntime.ModelRequest{InstanceID: i.ID, Model: id})
		if err != nil {
			return err
		}
		if err = s.finish(op.Wait(ctx)); err != nil {
			return fmt.Errorf("download model: %w", err)
		}
	}
	return nil
}
