//go:build unix

package colabcli

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	fh, err := root.OpenFile(filepath.Base(absLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if chErr := fh.Chmod(0o600); chErr != nil {
		_ = fh.Close()
		return nil, chErr
	}
	for {
		err = syscall.Flock(int(fh.Fd()), syscall.LOCK_EX)
		if err == nil {
			break
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		_ = fh.Close()
		return nil, err
	}
	unlock := func() {
		_ = syscall.Flock(int(fh.Fd()), syscall.LOCK_UN)
		_ = fh.Close()
	}
	return unlock, nil
}

func renameLeaseFile(src, dst string) error {
	return os.Rename(src, dst)
}
