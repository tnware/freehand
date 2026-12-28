//go:build !windows && !darwin && !linux

package managedruntime

import "os"

func tryLock(*os.File) error { return ErrUnsupported }

func unlockInstallation(*os.File) {}
