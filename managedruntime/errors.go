package managedruntime

import (
	"errors"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/managedruntime/internal/process"
)

// Admission errors describe why a runtime operation could not begin. Callers
// can classify them with errors.Is. Use WaitOperation to inspect asynchronous
// failures after admission.
var (
	// ErrBusy means an inventory transaction or runtime operation currently
	// prevents the requested operation from being admitted.
	ErrBusy = errors.New("Wait for the current managed speech operation to finish.")
	// ErrNotReady means an endpoint or owner is not available for the request.
	ErrNotReady = errors.New("Managed speech is not ready. Start the selected installed model or disable managed speech.")
	// ErrUnsupported means the host has no qualified runtime binary.
	ErrUnsupported = errors.New("This managed runtime has no qualified binary for this operating system and architecture.")
)

var (
	// ErrIntegrity means a pinned artifact failed verification.
	ErrIntegrity = artifact.ErrIntegrity
	// ErrUnsafePath means the storage path or archive layout failed safety checks.
	ErrUnsafePath = artifact.ErrUnsafePath
	// ErrDownload means a built-in HTTP download returned a non-success status.
	ErrDownload = artifact.ErrDownload
	// ErrSupervisorRequired means the host omitted RunSupervisor at process entry.
	ErrSupervisorRequired = process.ErrSupervisorRequired
	// ErrUpdateRequired means the installed engine is older than the requested
	// model needs. Call Install to update it, then download the model again.
	ErrUpdateRequired = errors.New("Update the installed runtime before downloading this model.")
	// ErrNotInstalled means the selected engine or model was unavailable at Start.
	ErrNotInstalled = errors.New("selected runtime or model is not installed")
)

// Keep potentially sensitive causes out of display text and serialized snapshots.
// Only Go callers explicitly inspecting the error chain see them.
type hostError struct {
	message string
	cause   error
}

func (e *hostError) Error() string { return e.message }
func (e *hostError) Unwrap() error { return e.cause }
