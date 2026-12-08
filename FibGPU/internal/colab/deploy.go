package colab

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultRemoteDir is the temporary remote directory on Colab VMs holding deployed workers.
const DefaultRemoteDir = "/tmp/fibgpu"

// DefaultRemoteSourceDir is the staging directory on Colab VMs for --remote-build source archives.
const DefaultRemoteSourceDir = "/tmp/fibgpu/src"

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

// RemoteBuildOptions configures streaming CUDA sources and remote nvcc compilation on Colab.
type RemoteBuildOptions struct {
	Session    string
	SourceDir  string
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

// DeployRemoteBuild streams a tar archive of engines/cuda/ into /tmp/fibgpu/src over SSH
// and executes `make -C /tmp/fibgpu/src/engines/cuda remote-build` to produce /tmp/fibgpu/fib_cuda.
func DeployRemoteBuild(ctx context.Context, client *Client, opts RemoteBuildOptions) (DeployResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return DeployResult{}, ClassifyCommandError("ssh", RunResult{}, err)
	}
	if client == nil {
		return DeployResult{}, fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	remotePath, err := validateRemoteBuildInputs(opts)
	if err != nil {
		return DeployResult{}, err
	}

	tarPayload, tarSHA, err := archiveCUDASources(opts.SourceDir)
	if err != nil {
		return DeployResult{}, err
	}

	remoteDir := path.Dir(remotePath)
	builtBin := path.Join(DefaultRemoteSourceDir, "build", "fib_cuda")
	buildCmd := fmt.Sprintf(
		"mkdir -p %s %s && rm -rf %s %s && tar -xf - -C %s && export PATH=\"/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:$PATH\" && make -C %s remote-build && chmod +x %s && mv -f %s %s",
		posixShellArg(remoteDir),
		posixShellArg(DefaultRemoteSourceDir),
		posixShellArg(path.Join(DefaultRemoteSourceDir, "engines")),
		posixShellArg(path.Join(DefaultRemoteSourceDir, "build")),
		posixShellArg(DefaultRemoteSourceDir),
		posixShellArg(path.Join(DefaultRemoteSourceDir, "engines", "cuda")),
		posixShellArg(builtBin),
		posixShellArg(builtBin),
		posixShellArg(remotePath),
	)

	if err := streamReaderOverSSH(ctx, client, opts.Session, buildCmd, bytes.NewReader(tarPayload)); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{
		RemotePath: remotePath,
		SHA256:     tarSHA,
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
	remotePath, err = normalizeRemoteBinaryPath(opts.RemotePath, filepath.Base(opts.LocalPath))
	if err != nil {
		return "", "", err
	}
	localSHA, err = computeLocalFileSHA256(opts.LocalPath)
	if err != nil {
		return "", "", err
	}
	return remotePath, localSHA, nil
}

func validateRemoteBuildInputs(opts RemoteBuildOptions) (string, error) {
	if strings.TrimSpace(opts.Session) == "" {
		return "", fmt.Errorf("%w: session name is required for remote build", ErrInvalidCommand)
	}
	srcDir := strings.TrimSpace(opts.SourceDir)
	if srcDir == "" {
		return "", fmt.Errorf("%w: CUDA source directory is required for remote build", ErrInvalidCommand)
	}
	info, err := os.Stat(srcDir)
	if err != nil {
		return "", fmt.Errorf("%w: stat CUDA source dir %q: %w", ErrInfra, srcDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: CUDA source path %q is not a directory", ErrInvalidCommand, srcDir)
	}
	makefileInfo, mErr := os.Stat(filepath.Join(srcDir, "Makefile"))
	if mErr != nil || makefileInfo.IsDir() {
		return "", fmt.Errorf("%w: missing Makefile in CUDA source dir %q", ErrInfra, srcDir)
	}
	return normalizeRemoteBinaryPath(opts.RemotePath, "fib_cuda")
}

func normalizeRemoteBinaryPath(explicit, defaultName string) (string, error) {
	remotePath := strings.TrimSpace(explicit)
	if remotePath == "" {
		remotePath = RemoteWorkerPath(defaultName)
	}
	if !strings.HasPrefix(remotePath, "/") || remotePath == "/" || strings.HasSuffix(remotePath, "/") {
		return "", fmt.Errorf("%w: invalid remote binary path %q", ErrInvalidCommand, remotePath)
	}
	return remotePath, nil
}

func archiveCUDASources(sourceDir string) (tarBytes []byte, tarSHA string, err error) {
	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		return nil, "", fmt.Errorf("%w: open CUDA source root %q: %w", ErrInfra, sourceDir, err)
	}
	defer func() { _ = root.Close() }()

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	fsys := root.FS()
	epoch := time.Unix(0, 0).UTC()

	walkErr := fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "build") {
			return fs.SkipDir
		}
		archivePath := "engines/cuda"
		if rel != "." {
			archivePath = path.Join("engines/cuda", rel)
		}
		if d.IsDir() {
			return tw.WriteHeader(&tar.Header{
				Typeflag: tar.TypeDir,
				Name:     archivePath + "/",
				Mode:     0o755,
				ModTime:  epoch,
			})
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return writeRegularFileToTar(tw, fsys, rel, archivePath, epoch)
	})
	if walkErr != nil {
		_ = tw.Close()
		return nil, "", fmt.Errorf("%w: archive CUDA sources %q: %w", ErrInfra, sourceDir, walkErr)
	}
	if cErr := tw.Close(); cErr != nil {
		return nil, "", fmt.Errorf("%w: finalize CUDA tar archive: %w", ErrInfra, cErr)
	}

	tarBytes = buf.Bytes()
	sum := sha256.Sum256(tarBytes)
	tarSHA = hex.EncodeToString(sum[:])
	return tarBytes, tarSHA, nil
}

func writeRegularFileToTar(tw *tar.Writer, fsys fs.FS, rel, archivePath string, modTime time.Time) error {
	f, err := fsys.Open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	mode := int64(0o644)
	if info.Mode().Perm()&0o111 != 0 {
		mode = 0o755
	}
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     archivePath,
		Size:     info.Size(),
		Mode:     mode,
		ModTime:  modTime,
	}
	if hErr := tw.WriteHeader(hdr); hErr != nil {
		return hErr
	}
	_, err = io.Copy(tw, f)
	return err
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
	return streamReaderOverSSH(ctx, client, session, uploadCmd, f)
}

func streamReaderOverSSH(ctx context.Context, client *Client, session, remoteCmd string, src io.Reader) error {
	stream, err := client.SSHStream(ctx, session, false, remoteCmd)
	if err != nil {
		if errors.Is(err, ErrInvalidCommand) {
			return err
		}
		return ClassifyCommandError("ssh", RunResult{}, err)
	}
	if stream == nil || stream.Stdin == nil || stream.Stdout == nil || stream.Stderr == nil || stream.Wait == nil {
		closeStreamPipes(stream)
		return fmt.Errorf("%w: incomplete SSH stream handle for deploy", ErrSSH)
	}

	outBuf := limitedBuffer{cap: maxCapturedStderrSize}
	errBuf := limitedBuffer{cap: maxCapturedStderrSize}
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

	_, copyErr := io.Copy(stream.Stdin, src)
	closeErr := stream.Stdin.Close()
	wg.Wait()

	exitCode, waitErr := stream.Wait()
	runRes := RunResult{
		ExitCode: exitCode,
		Stdout:   outBuf.buf.String(),
		Stderr:   errBuf.buf.String(),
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

func closeStreamPipes(stream *Stream) {
	if stream == nil {
		return
	}
	if stream.Stdin != nil {
		_ = stream.Stdin.Close()
	}
	if stream.Stdout != nil {
		_ = stream.Stdout.Close()
	}
	if stream.Stderr != nil {
		_ = stream.Stderr.Close()
	}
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
