package managedruntime

import (
	"context"
	"errors"

	"go.tnw.sh/freehand/compatibility"
)

// Operation outcomes are stable values in Status and Changed snapshots.
const (
	OutcomeRunning   = "running"
	OutcomeSucceeded = "succeeded"
	OutcomeFailed    = "failed"
	OutcomeCancelled = "cancelled"
)

var (
	// ErrOperationFailed identifies an admitted operation that failed. See Operation.Error for a safe description.
	ErrOperationFailed = errors.New("managed runtime operation failed")
	// ErrOperationSuperseded means the requested ID is no longer the instance's current operation.
	ErrOperationSuperseded = errors.New("managed runtime operation is no longer current")
)

// Waiters retain this receipt even if the next operation replaces the snapshot.
type operationCompletion struct {
	done   chan struct{}
	result Operation
	cause  error
}

// OperationHandle retains the result of one admitted operation. Multiple
// goroutines may wait, including after another operation starts or the manager
// closes. Releasing the handle allows the old result to be collected.
type OperationHandle struct {
	id         uint64
	completion *operationCompletion
}

// ID is the operation ID reported in status snapshots.
func (h *OperationHandle) ID() uint64 { return h.id }

// Wait returns the terminal record and classifies failures as [Manager.WaitOperation]
// does. Canceling ctx only ends this wait. Do not block a Changed callback here.
func (h *OperationHandle) Wait(ctx context.Context) (Operation, error) {
	if h == nil || h.completion == nil {
		return Operation{}, ErrNotReady
	}
	select {
	case <-ctx.Done():
		return Operation{}, ctx.Err()
	case <-h.completion.done:
		if err := ctx.Err(); err != nil {
			return Operation{}, err
		}
		return h.completion.outcome()
	}
}

// WaitOperation waits for one admitted operation, including the initial
// inspection by [Manager.Initialize]. Pass the ID from a status snapshot.
// If another operation has already replaced that ID, WaitOperation returns
// [ErrOperationSuperseded]. Pass zero to capture the latest operation only
// when the host serializes changes.
//
// A failed operation returns its terminal record and an error matching
// [ErrOperationFailed] and the underlying cause via errors.Is. The error text
// is safe to display. Unwrapped causes may contain paths or other private data.
// Check ErrOperationFailed before context errors. A source may time out or
// cancel its own transfer while the operation and wait contexts remain live.
// A canceled operation returns its record and [context.Canceled] while its
// owner remains active. Canceling ctx stops only the wait. Use [Manager.Cancel]
// to stop the underlying work. Do not block a Changed callback on a wait.
func (m *Manager) WaitOperation(ctx context.Context, instanceID string, operationID uint64) (Operation, error) {
	if err := ctx.Err(); err != nil {
		return Operation{}, err
	}
	m.mu.Lock()
	w := m.workers[instanceID]
	if w == nil || m.closed || m.ctx == nil {
		m.mu.Unlock()
		return Operation{}, ErrNotReady
	}
	w.mu.Lock()
	completion, id, supported, owner := w.completion, w.status.Operation.ID, w.status.Supported, w.ctx
	w.mu.Unlock()
	m.mu.Unlock()
	if !supported {
		return Operation{}, ErrUnsupported
	}
	if completion == nil || owner == nil {
		return Operation{}, ErrNotReady
	}
	if operationID != 0 && operationID != id {
		return Operation{}, ErrOperationSuperseded
	}
	select {
	case <-ctx.Done():
		return Operation{}, ctx.Err()
	case <-owner.Done():
		return Operation{}, ErrNotReady
	case <-completion.done:
		if err := ctx.Err(); err != nil {
			return Operation{}, err
		}
		if owner.Err() != nil {
			return Operation{}, ErrNotReady
		}
		return completion.outcome()
	}
}

func (completion *operationCompletion) outcome() (Operation, error) {
	op := completion.result
	switch op.Outcome {
	case OutcomeSucceeded:
		return op, nil
	case OutcomeCancelled:
		return op, context.Canceled
	default:
		return op, &hostError{ErrOperationFailed.Error(), errors.Join(ErrOperationFailed, completion.cause)}
	}
}

// WaitReady waits for the current operation to succeed, then calls
// [Manager.ResolveFor] with the exact instance and role. It never starts a
// model or waits for a future [Manager.Start]. The returned endpoint has the
// same lifetime and request admission rules as one from [Manager.ResolveFor].
//
// WaitReady returns [ErrNotReady] if inspection finished without starting the
// instance. An inventory transaction or a new operation on this instance can
// also cause a brief ErrNotReady.
func (m *Manager) WaitReady(ctx context.Context, expected Instance, role compatibility.Role) (ResolvedEndpoint, error) {
	if _, err := m.WaitOperation(ctx, expected.ID, 0); err != nil {
		return ResolvedEndpoint{}, err
	}
	return m.ResolveFor(expected, role)
}
