package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func writeAtomicFile(path string, write func(io.Writer) error) error {
	if path == "" {
		return nil
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			return fmt.Errorf("failed to create directory: %w", mkErr)
		}
	}

	tmp, err := os.CreateTemp(dir, ".fibcalc-out-*")
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to set output file permissions: %w", err)
	}

	if err := write(tmp); err != nil {
		_ = tmp.Close()
		return err
	}

	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to sync output file: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to close output file: %w", err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("failed to finalize output file: %w", err)
	}

	cleanup = false
	return nil
}

func createScopedFile(path string) (*os.File, func() error, error) {
	if path == "" {
		return nil, nil, errors.New("empty file path")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve path %q: %w", path, err)
	}
	dir := filepath.Dir(absPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return nil, nil, fmt.Errorf("create directory for %q: %w", path, mkErr)
	}
	rootDir, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("open directory for %q: %w", path, err)
	}
	f, err := rootDir.OpenFile(filepath.Base(absPath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		_ = rootDir.Close()
		return nil, nil, fmt.Errorf("create file %q: %w", path, err)
	}
	closeFn := func() error {
		closeFileErr := f.Close()
		closeRootErr := rootDir.Close()
		return errors.Join(closeFileErr, closeRootErr)
	}
	return f, closeFn, nil
}
