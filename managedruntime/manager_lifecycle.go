package managedruntime

import (
	"context"
	"time"
)

// Initialize binds the manager and its workers to the host lifecycle. It inspects
// existing installations and starts only instances with AutoStart enabled whose
// selected models are already installed. It never downloads models or binaries.
// Inspection runs asynchronously. WaitOperation(ctx, id, 0) joins it before
// an explicit Start, Install or DownloadModel for that instance.
// Repeated calls are harmless; after Close the manager cannot be initialized again.
// The host must call Close during shutdown, even when ctx is canceled.
func (m *Manager) Initialize(ctx context.Context) error {
	m.mu.Lock()
	if m.closed || m.initErr != nil {
		err := m.initErr
		m.mu.Unlock()
		if err != nil {
			return err
		}
		return ErrNotReady
	}
	if m.ctx != nil {
		m.mu.Unlock()
		return nil
	}
	m.ctx, m.cancel = context.WithCancel(ctx)
	owned := m.ctx
	workers := make([]*worker, 0, len(m.workers))
	for _, w := range m.workers {
		workers = append(workers, w)
	}
	m.mu.Unlock()
	for _, w := range workers {
		if err := w.startup(owned); err != nil {
			return err
		}
	}
	return nil
}

// Close stops admission, revokes endpoint leases and process-output access, and
// cancels every live and retired owner. It waits against one overall eight-second
// deadline, never eight seconds per instance. Calling Close again is safe.
func (m *Manager) Close() error {
	deadline := time.Now().Add(8 * time.Second)
	m.mu.Lock()
	m.closed = true
	if m.cancel != nil {
		m.cancel()
	}
	workers := make([]*worker, 0, len(m.workers)+len(m.retired))
	for _, w := range m.workers {
		workers = append(workers, w)
	}
	for _, w := range m.retired {
		workers = append(workers, w)
	}
	m.mu.Unlock()
	for _, w := range workers {
		w.closeNow()
	}
	return waitWorkers(workers, time.Until(deadline))
}
