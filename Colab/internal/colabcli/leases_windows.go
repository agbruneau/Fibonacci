//go:build windows

package colabcli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	winLeaseLockTimeout  = 5 * time.Second
	winLeaseStaleLockTTL = 30 * time.Second
	winLeaseRetryStep    = 15 * time.Millisecond
)

func lockLeaseFile(lockPath string) (func(), error) {
	absLock, err := filepath.Abs(lockPath)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(absLock)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return nil, mkErr
	}
	base := filepath.Base(absLock)
	deadline := time.Now().Add(winLeaseLockTimeout)

	for {
		fh, openErr := tryCreateLeaseLock(dir, base)
		if openErr == nil {
			_, _ = fmt.Fprintf(fh, "pid=%d\n", os.Getpid())
			_ = fh.Close()
			return func() {
				removeLeaseLock(dir, base)
			}, nil
		}
		if !errors.Is(openErr, os.ErrExist) {
			return nil, openErr
		}
		if isStaleLeaseLock(dir, base) {
			removeLeaseLock(dir, base)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("colabcli: timed out waiting for lease lock %s", absLock)
		}
		time.Sleep(winLeaseRetryStep)
	}
}

func tryCreateLeaseLock(dir, base string) (*os.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.OpenFile(base, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
}

func isStaleLeaseLock(dir, base string) bool {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(base)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) > winLeaseStaleLockTTL
}

func removeLeaseLock(dir, base string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	_ = root.Remove(base)
}

func renameLeaseFile(src, dst string) error {
	var err error
	for attempt := range 4 {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if attempt < 3 {
			time.Sleep(winLeaseRetryStep)
		}
	}
	return err
}
