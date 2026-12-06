//go:build windows

package cli

import (
	"os"
	"syscall"
)

// IsTerminal reports whether f refers to an interactive Windows console.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
