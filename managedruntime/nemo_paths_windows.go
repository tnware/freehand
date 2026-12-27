//go:build windows

package managedruntime

import "golang.org/x/sys/windows"

// nemoPath returns the 8.3 form of the existing folder that holds NeMo's files.
// NeMo opens files through APIs limited to MAX_PATH, and Magpie's
// tokenizer members come within a few characters of it, so a long account name
// alone made unpacking fail. Shorten only the root: names below it carry file
// extensions and revisions NeMo reads. Without 8.3 names the path is unchanged.
func nemoPath(path string) string {
	long, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	size, err := windows.GetShortPathName(long, nil, 0)
	if err != nil || size == 0 {
		return path
	}
	short := make([]uint16, size)
	size, err = windows.GetShortPathName(long, &short[0], uint32(len(short)))
	if err != nil || size == 0 || int(size) >= len(short) {
		return path
	}
	return windows.UTF16ToString(short[:size])
}
