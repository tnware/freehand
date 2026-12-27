package managedruntime

import (
	"errors"
	"io"
	"net/url"
)

// failureMessage is the display text for a failed operation. It never includes
// the cause, which can carry private paths or peer content.
func failureMessage(phase string, err error) string {
	for _, known := range []error{errProviderRunning, errCUDAUnavailable, ErrUnsafePath} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if diskFull(err) {
		return "There is not enough free disk space. Free up some space and try again."
	}
	if phase == "install" || phase == "download" {
		var transport *url.Error
		switch {
		case errors.Is(err, ErrIntegrity):
			return "The download was damaged or incomplete, so it was not installed. Try again."
		case errors.Is(err, ErrDownload):
			return "The download server did not provide the file. Try again later."
		case errors.As(err, &transport), errors.Is(err, io.ErrUnexpectedEOF):
			return "The download was interrupted. Check your internet connection and try again."
		}
	}
	if errors.Is(err, ErrIntegrity) {
		return "Some installed files are damaged. Remove them and install again."
	}
	return "Managed speech could not complete the operation. Check setup and try again."
}
