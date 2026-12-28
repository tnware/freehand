package managedruntime

import (
	"errors"
	"io"
	"net/url"
)

// failureMessage is the display text for a failed operation. It never includes
// the cause, which can carry private paths or peer content.
func failureMessage(phase string, err error) string {
	switch {
	case errors.Is(err, ErrNotInstalled):
		return ErrNotInstalled.Error()
	case errors.Is(err, ErrSupervisorRequired):
		return ErrSupervisorRequired.Error()
	case errors.Is(err, ErrInstallationInUse):
		return ErrInstallationInUse.Error()
	case errors.Is(err, errProviderRunning):
		return "This runtime provider is already starting or running. Stop it before starting another installation."
	case errors.Is(err, errCUDAUnavailable):
		return "NVIDIA CUDA requires a compatible GPU and driver. Update the NVIDIA driver or choose CPU."
	case errors.Is(err, errVulkanUnavailable):
		return "Vulkan requires a compatible graphics driver. Update the graphics driver or choose CPU."
	case errors.Is(err, ErrUnsafePath):
		return "Managed speech storage is unsafe. Choose an ordinary local directory without links."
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
