//go:build !windows

package managedruntime

// nemoPath returns the path unchanged; only Windows limits its length.
func nemoPath(path string) string { return path }
