package colab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

const exportCopyBufSize = 256 * 1024

// ExportOptions configures non-PTY raw binary streaming from a Colab VM to a local path.
type ExportOptions struct {
	Session    string
	RemotePath string
	LocalPath  string
}

// RemoteExportTempPath builds a clean POSIX temp file path under DefaultRemoteDir.
func RemoteExportTempPath(name string) string {
	cleaned := path.Base(strings.TrimSpace(name))
	if cleaned == "" || cleaned == "." || cleaned == "/" {
		cleaned = "export.tmp"
	}
	return path.Join(DefaultRemoteDir, cleaned)
}

// StreamRemoteFile streams a remote file verbatim over non-PTY SSH (`cat <remote> </dev/null`),
// writes to a staging temp file in the destination directory, and atomically renames to LocalPath.
// On any transport or write error, no LocalPath artifact is committed and the staging temp is removed.
func StreamRemoteFile(ctx context.Context, client *Client, opts ExportOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ClassifyCommandError("ssh", RunResult{}, err)
	}
	if client == nil {
		return fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	if err := validateExportInputs(opts); err != nil {
		return err
	}

	destDir := filepath.Dir(opts.LocalPath)
	tmpFile, err := os.CreateTemp(destDir, ".fibgpu-export-*.tmp")
	if err != nil {
		return fmt.Errorf("%w: create local export temp in %q: %w", ErrInfra, destDir, err)
	}
	tmpPath := tmpFile.Name()
	tmpOpen := true
	committed := false
	defer func() {
		if tmpOpen {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	stream, sErr := client.SSHStream(ctx, opts.Session, true, "cat", opts.RemotePath)
	if sErr != nil {
		if errors.Is(sErr, ErrInvalidCommand) {
			return sErr
		}
		return ClassifyCommandError("ssh", RunResult{}, sErr)
	}
	if copyErr := copyRemoteStreamToFile(stream, tmpFile); copyErr != nil {
		return copyErr
	}
	if syncErr := tmpFile.Sync(); syncErr != nil {
		return fmt.Errorf("%w: flush local export %q: %w", ErrInfra, tmpPath, syncErr)
	}
	tmpOpen = false
	if closeErr := tmpFile.Close(); closeErr != nil {
		return fmt.Errorf("%w: close local export %q: %w", ErrInfra, tmpPath, closeErr)
	}
	if renErr := os.Rename(tmpPath, opts.LocalPath); renErr != nil {
		return fmt.Errorf("%w: commit local export %q: %w", ErrInfra, opts.LocalPath, renErr)
	}
	committed = true
	return nil
}

func copyRemoteStreamToFile(stream *Stream, dst *os.File) error {
	if stream == nil || stream.Stdout == nil || stream.Wait == nil {
		closeStreamPipes(stream)
		return fmt.Errorf("%w: incomplete SSH stream handle for export", ErrSSH)
	}
	if stream.Stdin != nil {
		_ = stream.Stdin.Close()
	}

	errBuf := limitedBuffer{cap: maxCapturedStderrSize}
	var errWg sync.WaitGroup
	if stream.Stderr != nil {
		errWg.Add(1)
		go func() {
			defer errWg.Done()
			_, _ = io.Copy(&errBuf, stream.Stderr)
		}()
	}

	buf := make([]byte, exportCopyBufSize)
	_, copyErr := io.CopyBuffer(dst, stream.Stdout, buf)
	_ = stream.Stdout.Close()
	errWg.Wait()

	exitCode, waitErr := stream.Wait()
	if cErr := ClassifyCommandError("ssh", RunResult{
		ExitCode: exitCode,
		Stderr:   errBuf.buf.String(),
	}, waitErr); cErr != nil {
		return cErr
	}
	if copyErr != nil {
		return fmt.Errorf("%w: read remote export stream: %w", ErrSSH, copyErr)
	}
	return nil
}

// RemoveRemoteTemp deletes remotePath on session using context.WithoutCancel(ctx)
// bounded by DefaultStopTimeout so cleanup completes without hanging indefinitely.
func RemoveRemoteTemp(ctx context.Context, client *Client, session, remotePath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	if strings.TrimSpace(session) == "" {
		return fmt.Errorf("%w: session name is required for remote cleanup", ErrInvalidCommand)
	}
	if err := validateRemoteFilePath(remotePath); err != nil {
		return err
	}
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), DefaultStopTimeout)
	defer cancel()
	_, err := client.SSHRun(cleanCtx, session, fmt.Sprintf("rm -f %s", posixShellArg(remotePath)))
	return err
}

func validateExportInputs(opts ExportOptions) error {
	if strings.TrimSpace(opts.Session) == "" {
		return fmt.Errorf("%w: session name is required for export", ErrInvalidCommand)
	}
	if err := validateRemoteFilePath(opts.RemotePath); err != nil {
		return err
	}
	local := strings.TrimSpace(opts.LocalPath)
	if local == "" {
		return fmt.Errorf("%w: local export path is required", ErrInvalidCommand)
	}
	if info, err := os.Stat(local); err == nil && info.IsDir() {
		return fmt.Errorf("%w: local export path %q is a directory", ErrInvalidCommand, local)
	}
	return nil
}

func validateRemoteFilePath(remotePath string) error {
	trimmed := strings.TrimSpace(remotePath)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || trimmed == "/" || strings.HasSuffix(trimmed, "/") {
		return fmt.Errorf("%w: invalid remote file path %q", ErrInvalidCommand, remotePath)
	}
	return nil
}
