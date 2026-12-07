//go:build !linux && !windows

package cli

import "os"

// IsTerminal reports whether f refers to an interactive character device other than os.DevNull.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		return false
	}
	if devNull, nErr := os.Stat(os.DevNull); nErr == nil && os.SameFile(info, devNull) {
		return false
	}
	return true
}
