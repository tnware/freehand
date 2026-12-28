package local

import "go.tnw.sh/freehand/managedruntime"

// Keep errors.Is and errors.As useful without printing paths or raw causes.
// Only the outer error is intended for display.
type displayError struct {
	message string
	cause   error
}

func (e *displayError) Error() string { return e.message }
func (e *displayError) Unwrap() error { return e.cause }

func operationError(op managedruntime.Operation, err error) error {
	if err != nil && op.Error != "" {
		return &displayError{op.Error, err}
	}
	return err
}
