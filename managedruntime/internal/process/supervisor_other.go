//go:build !darwin

package process

// RunSupervisor is a no-op on platforms that own runtime trees directly.
func RunSupervisor(_ []string) (exitCode int, handled bool) { return 0, false }
