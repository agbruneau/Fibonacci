package cli

import (
	"errors"
	"os"
	"syscall"
)

// IsTerminal reports whether f refers to an interactive terminal device other than os.DevNull.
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

// IsEPIPE reports whether err represents a broken stdout/downstream pipe.
func IsEPIPE(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EPIPE) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		// Windows reports ERROR_BROKEN_PIPE (109) or ERROR_NO_DATA (232) on closed pipes.
		return errno == syscall.Errno(109) || errno == syscall.Errno(232)
	}
	return false
}
