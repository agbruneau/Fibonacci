package colab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// DefaultRemoteDir is the temporary remote directory on Colab VMs holding deployed workers.
const DefaultRemoteDir = "/tmp/fibaccel"

// RemoteWorkerPath returns the canonical remote executable path inside DefaultRemoteDir.
func RemoteWorkerPath(binaryName string) string {
	cleaned := path.Base(strings.TrimSpace(binaryName))
	if cleaned == "" || cleaned == "." || cleaned == "/" {
		return DefaultRemoteDir
	}
	return path.Join(DefaultRemoteDir, cleaned)
}

// DeployOptions configures atomic binary deployment onto a Colab session.
type DeployOptions struct {
	Session    string
	LocalPath  string
	RemotePath string
}

// DeployResult describes the remote binary path, SHA-256 digest, and whether an upload occurred.
type DeployResult struct {
	RemotePath string
	SHA256     string
	Uploaded   bool
}

// EnsureBinaryDeployed checks the remote SHA-256 checksum on session and uploads the local
// binary atomically only if absent or mismatched (never skipping based on file size alone).
func EnsureBinaryDeployed(ctx context.Context, client *Client, opts DeployOptions) (DeployResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return DeployResult{}, ClassifyCommandError("ssh", RunResult{}, err)
	}
	if client == nil {
		return DeployResult{}, fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	remotePath, localSHA, err := validateDeployInputs(opts)
	if err != nil {
		return DeployResult{}, err
	}

	remoteSHA, err := probeRemoteSHA256(ctx, client, opts.Session, remotePath)
	if err != nil {
		return DeployResult{}, err
	}
	if remoteSHA != "" && strings.EqualFold(remoteSHA, localSHA) {
		return DeployResult{
			RemotePath: remotePath,
			SHA256:     localSHA,
			Uploaded:   false,
		}, nil
	}

	if err := streamBinaryAtomic(ctx, client, opts.Session, opts.LocalPath, remotePath); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{
		RemotePath: remotePath,
		SHA256:     localSHA,
		Uploaded:   true,
	}, nil
}

// DeployBinary unconditionally uploads the local binary atomically over a non-PTY SSH stream.
func DeployBinary(ctx context.Context, client *Client, opts DeployOptions) (DeployResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return DeployResult{}, ClassifyCommandError("ssh", RunResult{}, err)
	}
	if client == nil {
		return DeployResult{}, fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	remotePath, localSHA, err := validateDeployInputs(opts)
	if err != nil {
		return DeployResult{}, err
	}
	if err := streamBinaryAtomic(ctx, client, opts.Session, opts.LocalPath, remotePath); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{
		RemotePath: remotePath,
		SHA256:     localSHA,
		Uploaded:   true,
	}, nil
}

func validateDeployInputs(opts DeployOptions) (remotePath, localSHA string, err error) {
	if strings.TrimSpace(opts.Session) == "" {
		return "", "", fmt.Errorf("%w: session name is required for deploy", ErrInvalidCommand)
	}
	if strings.TrimSpace(opts.LocalPath) == "" {
		return "", "", fmt.Errorf("%w: local binary path is required for deploy", ErrInvalidCommand)
	}
	remotePath = strings.TrimSpace(opts.RemotePath)
	if remotePath == "" {
		remotePath = RemoteWorkerPath(filepath.Base(opts.LocalPath))
	}
	if !strings.HasPrefix(remotePath, "/") || remotePath == "/" || strings.HasSuffix(remotePath, "/") {
		return "", "", fmt.Errorf("%w: invalid remote binary path %q", ErrInvalidCommand, remotePath)
	}
	localSHA, err = computeLocalFileSHA256(opts.LocalPath)
	if err != nil {
		return "", "", err
	}
	return remotePath, localSHA, nil
}

func computeLocalFileSHA256(localPath string) (string, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("%w: open local binary %q: %w", ErrInfra, localPath, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: stat local binary %q: %w", ErrInfra, localPath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: local binary path %q is a directory", ErrInvalidCommand, localPath)
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%w: hash local binary %q: %w", ErrInfra, localPath, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func probeRemoteSHA256(ctx context.Context, client *Client, session, remotePath string) (string, error) {
	qPath := posixShellArg(remotePath)
	probeCmd := fmt.Sprintf("if [ -x %s ]; then sha256sum %s; fi", qPath, qPath)
	res, err := client.SSHRun(ctx, session, probeCmd)
	if err != nil {
		return "", err
	}
	return parseSHA256SumOutput(res.Stdout), nil
}

func parseSHA256SumOutput(stdout string) string {
	for line := range strings.SplitSeq(normalizeLF(stdout), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if isHex64(fields[0]) {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		isDigit := b >= '0' && b <= '9'
		isLower := b >= 'a' && b <= 'f'
		isUpper := b >= 'A' && b <= 'F'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}

func streamBinaryAtomic(ctx context.Context, client *Client, session, localPath, remotePath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("%w: open local binary %q: %w", ErrInfra, localPath, err)
	}
	defer func() { _ = f.Close() }()

	remoteDir := path.Dir(remotePath)
	tmpPath := remotePath + ".tmp"
	uploadCmd := fmt.Sprintf(
		"mkdir -p %s && cat > %s && chmod +x %s && mv -f %s %s",
		posixShellArg(remoteDir),
		posixShellArg(tmpPath),
		posixShellArg(tmpPath),
		posixShellArg(tmpPath),
		posixShellArg(remotePath),
	)

	stream, err := client.SSHStream(ctx, session, false, uploadCmd)
	if err != nil {
		if errors.Is(err, ErrInvalidCommand) {
			return err
		}
		return ClassifyCommandError("ssh", RunResult{}, err)
	}
	if stream == nil || stream.Stdin == nil || stream.Stdout == nil || stream.Stderr == nil || stream.Wait == nil {
		return fmt.Errorf("%w: incomplete SSH stream handle for deploy", ErrSSH)
	}

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&outBuf, stream.Stdout)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&errBuf, stream.Stderr)
	}()

	_, copyErr := io.Copy(stream.Stdin, f)
	closeErr := stream.Stdin.Close()
	wg.Wait()

	exitCode, waitErr := stream.Wait()
	runRes := RunResult{
		ExitCode: exitCode,
		Stdout:   outBuf.String(),
		Stderr:   errBuf.String(),
	}
	if cErr := ClassifyCommandError("ssh", runRes, waitErr); cErr != nil {
		return cErr
	}
	if copyErr != nil {
		return fmt.Errorf("%w: write deploy stream: %w", ErrSSH, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("%w: close deploy stream: %w", ErrSSH, closeErr)
	}
	return nil
}

func posixShellArg(s string) string {
	if s == "" {
		return "''"
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		isSafe := (b >= 'A' && b <= 'Z') ||
			(b >= 'a' && b <= 'z') ||
			(b >= '0' && b <= '9') ||
			b == '_' || b == '.' || b == '/' || b == '-'
		if !isSafe {
			return shellQuote(s)
		}
	}
	return s
}
