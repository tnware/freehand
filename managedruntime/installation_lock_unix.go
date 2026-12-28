//go:build darwin || linux

package managedruntime

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryLock(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return ErrInstallationInUse
	}
	return err
}

// A child between fork and exec can still share our open file description.
// Explicit unlock makes the installation reusable before that copy closes.
func unlockInstallation(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
