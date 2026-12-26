package managedruntime

import "errors"

// Admission errors describe why a runtime operation could not begin. Callers
// can classify them with errors.Is; asynchronous completion is reported through
// Status.Operation instead of the method's returned error.
var (
	// ErrBusy means an inventory transaction or runtime operation currently
	// prevents the requested operation from being admitted.
	ErrBusy = errors.New("Wait for the current managed speech operation to finish.")
	// ErrNotReady means an endpoint or owner is not available for the request.
	ErrNotReady = errors.New("Managed speech is not ready. Start the selected installed model or disable managed speech.")
	// ErrUnsupported means the host has no qualified runtime binary.
	ErrUnsupported = errors.New("This managed runtime has no qualified binary for this operating system and architecture.")
)
