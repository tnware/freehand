package managedruntime

import "go.tnw.sh/freehand/managedruntime/internal/process"

// RunSupervisor dispatches the private managed-runtime helper on macOS. Hosts
// must call this with os.Args at the beginning of main, before initializing UI,
// settings, logging, or other application services. If handled is true, the host
// must exit immediately using exitCode. The library itself never calls os.Exit.
//
// On a normal launch, and on platforms that do not need a helper, handled is
// false. Calling this does not start a runtime or perform any network requests.
// macOS runtime launches fail closed if the host has not called RunSupervisor.
func RunSupervisor(args []string) (exitCode int, handled bool) {
	return process.RunSupervisor(args)
}
