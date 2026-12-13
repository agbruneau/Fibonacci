package protocol

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
)

func randomHex8() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// CreateTempPath creates a 0600 O_EXCL sibling temporary file for atomic output commits.
func CreateTempPath(destPath string) (string, *os.File, error) {
	dir := filepath.Dir(destPath)
	if dir == "" {
		dir = "."
	}
	suffix, err := randomHex8()
	if err != nil {
		return "", nil, fmt.Errorf("%w: generate temp suffix: %w", ErrWorkerInfra, err)
	}
	tmpPath := filepath.Join(dir, fmt.Sprintf(".fibcpugpu-%d-%s.tmp", os.Getpid(), suffix))
	f, oErr := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if oErr != nil {
		return "", nil, fmt.Errorf("%w: create temp file %s: %w", ErrWorkerInfra, tmpPath, oErr)
	}
	return tmpPath, f, nil
}

// WritePlanFile atomically writes a DAG execution plan using 0600 O_EXCL and returns its path and SHA-256.
func WritePlanFile(dir string, planBytes []byte) (planPath, planSHA256 string, err error) {
	if dir == "" {
		dir = os.TempDir()
	}
	suffix, rErr := randomHex8()
	if rErr != nil {
		return "", "", fmt.Errorf("%w: generate plan suffix: %w", ErrWorkerInfra, rErr)
	}
	planPath = filepath.Join(dir, fmt.Sprintf(".fibcpugpu-plan-%d-%s.json", os.Getpid(), suffix))
	f, oErr := os.OpenFile(planPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if oErr != nil {
		return "", "", fmt.Errorf("%w: create plan file: %w", ErrWorkerInfra, oErr)
	}
	cleanupOnErr := func() {
		_ = f.Close()
		_ = os.Remove(planPath)
	}
	if _, wErr := f.Write(planBytes); wErr != nil {
		cleanupOnErr()
		return "", "", fmt.Errorf("%w: write plan file: %w", ErrWorkerInfra, wErr)
	}
	if sErr := f.Sync(); sErr != nil {
		cleanupOnErr()
		return "", "", fmt.Errorf("%w: sync plan file: %w", ErrWorkerInfra, sErr)
	}
	if cErr := f.Close(); cErr != nil {
		_ = os.Remove(planPath)
		return "", "", fmt.Errorf("%w: close plan file: %w", ErrWorkerInfra, cErr)
	}
	sum := sha256.Sum256(planBytes)
	return planPath, hex.EncodeToString(sum[:]), nil
}

// WriteDAGPlanFile serializes a compiled DAG plan to canonical JSON and writes
// it atomically using 0600 O_EXCL permissions, returning path and SHA-256 hex.
func WriteDAGPlanFile(dir string, plan dag.Plan) (planPath, planSHA256 string, err error) {
	raw, expectedSHA, err := plan.MarshalWire()
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	planPath, planSHA256, err = WritePlanFile(dir, raw)
	if err != nil {
		return "", "", err
	}
	if planSHA256 != expectedSHA {
		_ = os.Remove(planPath)
		return "", "", fmt.Errorf("%w: plan digest mismatch", ErrWorkerInfra)
	}
	return planPath, planSHA256, nil
}

// AtomicFileCommit syncs tmpPath, renames it to destPath, and fsyncs the destination parent directory.
func AtomicFileCommit(tmpPath, destPath string) error {
	if err := syncPath(tmpPath); err != nil {
		return fmt.Errorf("%w: sync temp file %s: %w", ErrWorkerInfra, tmpPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("%w: rename %s -> %s: %w", ErrWorkerInfra, tmpPath, destPath, err)
	}
	if err := syncParentDir(filepath.Dir(destPath)); err != nil {
		return fmt.Errorf("%w: sync dir %s: %w", ErrWorkerInfra, filepath.Dir(destPath), err)
	}
	return nil
}

// CleanupTempFiles deletes any existing temporary files left by a failed or canceled session.
func CleanupTempFiles(paths ...string) {
	for _, p := range paths {
		if p == "" {
			continue
		}
		_ = os.Remove(p)
	}
}

func syncPath(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	sErr := f.Sync()
	cErr := f.Close()
	if sErr != nil {
		return sErr
	}
	return cErr
}

func syncParentDir(dir string) error {
	if runtime.GOOS == "windows" {
		// Windows rejects FlushFileBuffers on directory handles with ERROR_ACCESS_DENIED.
		return nil
	}
	if dir == "" {
		dir = "."
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	sErr := d.Sync()
	cErr := d.Close()
	if sErr != nil {
		return sErr
	}
	return cErr
}
