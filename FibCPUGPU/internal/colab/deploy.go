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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Remote staging directories and minimum runtime baselines for prebuilt fatbinary compatibility.
const (
	DefaultRemoteDir        = "/tmp/fibcpugpu"
	DefaultRemoteSourceDir  = "/tmp/fibcpugpu/src"
	MinFatbinaryGLIBC       = "2.39"
	MinFatbinaryDriverMajor = 580
	remoteCUDAEnvPATH       = "PATH=/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:/usr/local/bin:/usr/bin:/bin"
)

var safeRemotePathRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// ValidateRemotePath checks that p is an absolute, shell-free POSIX path matching ^[A-Za-z0-9._/-]+$.
func ValidateRemotePath(p string) error {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || trimmed != p {
		return fmt.Errorf("%w: invalid remote path %q", ErrInvalidCommand, p)
	}
	if !strings.HasPrefix(trimmed, "/") || trimmed == "/" || strings.HasSuffix(trimmed, "/") {
		return fmt.Errorf("%w: remote path %q must be a non-root absolute path", ErrInvalidCommand, p)
	}
	if !safeRemotePathRe.MatchString(trimmed) {
		return fmt.Errorf("%w: remote path %q contains unsafe characters", ErrInvalidCommand, p)
	}
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: remote path %q must not contain parent traversal", ErrInvalidCommand, p)
		}
	}
	return nil
}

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

// RemoteBuildOptions configures streaming CUDA/common sources via os.OpenRoot and remote compilation.
type RemoteBuildOptions struct {
	Session    string
	RepoRoot   string
	RemotePath string
}

// CUDADeployOptions configures two-level CUDA worker deployment (fatbinary default + --remote-build fallback).
type CUDADeployOptions struct {
	Session          string
	LocalBinaryPath  string
	RepoRoot         string
	RemotePath       string
	ForceRemoteBuild bool
}

// DeployResult describes the remote binary path, SHA-256 or archive digest, and action taken.
type DeployResult struct {
	RemotePath  string
	SHA256      string
	Uploaded    bool
	RemoteBuilt bool
	CacheHit    bool
}

// RemoteRuntimeInfo captures driver, glibc, and deployed binary hash probed via unit SSH calls.
type RemoteRuntimeInfo struct {
	DriverVersion      string
	DriverMajor        int
	GLIBCVersion       string
	RemoteBinarySHA256 string
}

// CanUseFatbinary reports whether the remote Colab VM meets glibc >= 2.39 and NVIDIA driver >= 580.
func (r RemoteRuntimeInfo) CanUseFatbinary() bool {
	return r.DriverMajor >= MinFatbinaryDriverMajor && isGLIBCAtLeast239(r.GLIBCVersion)
}

// ProbeRemoteRuntime inspects driver version, glibc version, and optional deployed binary hash
// using separate shell-free SSH calls.
func ProbeRemoteRuntime(ctx context.Context, client *Client, session, remoteBinPath string) (RemoteRuntimeInfo, error) {
	if strings.TrimSpace(session) == "" {
		return RemoteRuntimeInfo{}, fmt.Errorf("%w: session name is required for runtime probe", ErrInvalidCommand)
	}
	if remoteBinPath != "" {
		if err := ValidateRemotePath(remoteBinPath); err != nil {
			return RemoteRuntimeInfo{}, err
		}
	}

	var info RemoteRuntimeInfo
	drvRes, drvErr := client.SSHRun(ctx, session, "nvidia-smi", "--query-gpu=driver_version", "--format=csv,noheader,nounits")
	if drvErr == nil {
		info.DriverVersion, info.DriverMajor = parseDriverVersion(drvRes.Stdout)
	} else if isFatalSSHOrAuth(drvErr) {
		return RemoteRuntimeInfo{}, drvErr
	}

	lddRes, lddErr := client.SSHRun(ctx, session, "ldd", "--version")
	if lddErr == nil {
		info.GLIBCVersion = parseGLIBCVersion(lddRes.Stdout)
	} else if isFatalSSHOrAuth(lddErr) {
		return RemoteRuntimeInfo{}, lddErr
	}

	if remoteBinPath != "" {
		sha, sErr := probeRemoteSHA256(ctx, client, session, remoteBinPath)
		if sErr != nil {
			return RemoteRuntimeInfo{}, sErr
		}
		info.RemoteBinarySHA256 = sha
	}
	return info, nil
}

// DeployCUDAWorker deploys `fibcpugpu-cuda` using the two-level strategy (GM-COLAB-10):
// Level 1 (default): upload local precompiled fatbinary when present and remote VM satisfies glibc >= 2.39 && driver >= 580.
// Level 2 (opt-in `--remote-build` or automatic fallback): tar `engines/{common,cuda}` via os.OpenRoot and build `-arch=native`.
func DeployCUDAWorker(ctx context.Context, client *Client, opts CUDADeployOptions) (DeployResult, error) {
	remotePath, err := validateCUDADeployPreconditions(ctx, client, opts)
	if err != nil {
		return DeployResult{}, err
	}

	if opts.ForceRemoteBuild || !regularFileExists(opts.LocalBinaryPath) {
		return DeployRemoteCUDABuild(ctx, client, RemoteBuildOptions{
			Session:    opts.Session,
			RepoRoot:   opts.RepoRoot,
			RemotePath: remotePath,
		})
	}

	rtInfo, rtErr := ProbeRemoteRuntime(ctx, client, opts.Session, remotePath)
	if rtErr != nil {
		return DeployResult{}, rtErr
	}
	if !rtInfo.CanUseFatbinary() {
		return DeployRemoteCUDABuild(ctx, client, RemoteBuildOptions{
			Session:    opts.Session,
			RepoRoot:   opts.RepoRoot,
			RemotePath: remotePath,
		})
	}

	return deployFatbinaryWithCache(ctx, client, opts.Session, opts.LocalBinaryPath, remotePath, rtInfo.RemoteBinarySHA256)
}

func validateCUDADeployPreconditions(ctx context.Context, client *Client, opts CUDADeployOptions) (string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", ClassifyCommandError("ssh", RunResult{}, err)
		}
	}
	if client == nil {
		return "", fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	if strings.TrimSpace(opts.Session) == "" {
		return "", fmt.Errorf("%w: session name is required for CUDA deploy", ErrInvalidCommand)
	}
	return normalizeRemoteBinaryPath(opts.RemotePath, "fibcpugpu-cuda")
}

func regularFileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func deployFatbinaryWithCache(
	ctx context.Context,
	client *Client,
	session string,
	localBinPath string,
	remotePath string,
	remoteSHA string,
) (DeployResult, error) {
	localSHA, err := computeLocalFileSHA256(localBinPath)
	if err != nil {
		return DeployResult{}, err
	}
	if remoteSHA != "" && strings.EqualFold(remoteSHA, localSHA) {
		return DeployResult{
			RemotePath: remotePath,
			SHA256:     localSHA,
			Uploaded:   false,
			CacheHit:   true,
		}, nil
	}
	if err := streamBinaryAtomic(ctx, client, session, localBinPath, remotePath); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{
		RemotePath: remotePath,
		SHA256:     localSHA,
		Uploaded:   true,
	}, nil
}

// EnsureBinaryDeployed checks the remote SHA-256 checksum on session and uploads the local
// binary atomically only if absent or mismatched.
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
			CacheHit:   true,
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

// DeployRemoteCUDABuild archives strictly `engines/common` and `engines/cuda` using `os.OpenRoot`,
// checks cache marker `/tmp/fibcpugpu/.build-<sha16>`, extracts over non-PTY SSH, and runs
// `env PATH=... make -C <dir> remote-build` without any shell operators.
func DeployRemoteCUDABuild(ctx context.Context, client *Client, opts RemoteBuildOptions) (DeployResult, error) {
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

	tarPayload, tarSHA, err := ArchiveRemoteBuildSources(opts.RepoRoot)
	if err != nil {
		return DeployResult{}, err
	}

	remoteDir := path.Dir(remotePath)
	if vErr := ValidateRemotePath(remoteDir); vErr != nil {
		return DeployResult{}, vErr
	}
	markerPath := path.Join(remoteDir, ".build-"+tarSHA[:16])
	if vErr := ValidateRemotePath(markerPath); vErr != nil {
		return DeployResult{}, vErr
	}

	if hasRemoteBuildCache(ctx, client, opts.Session, markerPath, remotePath) {
		return DeployResult{
			RemotePath:  remotePath,
			SHA256:      tarSHA,
			Uploaded:    false,
			RemoteBuilt: true,
			CacheHit:    true,
		}, nil
	}

	if err := executeRemoteBuildSequence(ctx, client, opts.Session, remoteDir, remotePath, markerPath, tarSHA, tarPayload); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{
		RemotePath:  remotePath,
		SHA256:      tarSHA,
		Uploaded:    true,
		RemoteBuilt: true,
	}, nil
}

func hasRemoteBuildCache(ctx context.Context, client *Client, session, markerPath, remotePath string) bool {
	if _, err := client.SSHRun(ctx, session, "test", "-f", markerPath); err != nil {
		return false
	}
	if _, err := client.SSHRun(ctx, session, "test", "-x", remotePath); err != nil {
		return false
	}
	return true
}

func executeRemoteBuildSequence(
	ctx context.Context,
	client *Client,
	session string,
	remoteDir string,
	remotePath string,
	markerPath string,
	tarSHA string,
	tarPayload []byte,
) error {
	srcDir := DefaultRemoteSourceDir
	if remoteDir != DefaultRemoteDir {
		srcDir = path.Join(remoteDir, "src")
	}
	enginesSub := path.Join(srcDir, "engines")
	buildSub := path.Join(srcDir, "build")
	cudaMakeDir := path.Join(enginesSub, "cuda")
	builtBin := path.Join(buildSub, "fibcpugpu-cuda")

	for _, p := range []string{remoteDir, srcDir, enginesSub, buildSub, cudaMakeDir, builtBin, remotePath, markerPath} {
		if err := ValidateRemotePath(p); err != nil {
			return err
		}
	}

	if _, err := client.SSHRun(ctx, session, "mkdir", "-p", remoteDir, srcDir); err != nil {
		return err
	}
	if _, err := client.SSHRun(ctx, session, "rm", "-rf", enginesSub, buildSub); err != nil {
		return err
	}
	if err := streamReaderOverSSH(ctx, client, session, bytes.NewReader(tarPayload), "tar", "-xf", "-", "-C", srcDir); err != nil {
		return err
	}
	if _, err := client.SSHRun(ctx, session, "env", remoteCUDAEnvPATH, "make", "-C", cudaMakeDir, "remote-build"); err != nil {
		return err
	}
	if _, err := client.SSHRun(ctx, session, "chmod", "+x", builtBin); err != nil {
		return err
	}
	if _, err := client.SSHRun(ctx, session, "mv", "-f", builtBin, remotePath); err != nil {
		return err
	}
	return streamReaderOverSSH(ctx, client, session, strings.NewReader(tarSHA+"\n"), "dd", "of="+markerPath, "status=none")
}

// ArchiveRemoteBuildSources builds a deterministic tar archive strictly bounded by os.OpenRoot(repoRoot)
// to `engines/common` and `engines/cuda`.
func ArchiveRemoteBuildSources(repoRoot string) (tarBytes []byte, tarSHA string, err error) {
	root, err := os.OpenRoot(repoRoot)
	if err != nil {
		return nil, "", fmt.Errorf("%w: open repo root %q: %w", ErrInfra, repoRoot, err)
	}
	defer func() { _ = root.Close() }()

	fsys := root.FS()
	if _, mErr := fs.Stat(fsys, "engines/cuda/Makefile"); mErr != nil {
		return nil, "", fmt.Errorf("%w: missing engines/cuda/Makefile under %q: %w", ErrInfra, repoRoot, mErr)
	}
	if _, cErr := fs.Stat(fsys, "engines/common"); cErr != nil {
		return nil, "", fmt.Errorf("%w: missing engines/common under %q: %w", ErrInfra, repoRoot, cErr)
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	epoch := time.Unix(0, 0).UTC()

	if err := tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeDir,
		Name:     "engines/",
		Mode:     0o755,
		ModTime:  epoch,
	}); err != nil {
		_ = tw.Close()
		return nil, "", fmt.Errorf("%w: write engines header: %w", ErrInfra, err)
	}

	for _, sub := range []string{"engines/common", "engines/cuda"} {
		walkErr := fs.WalkDir(fsys, sub, func(rel string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "build" {
					return fs.SkipDir
				}
				return tw.WriteHeader(&tar.Header{
					Typeflag: tar.TypeDir,
					Name:     rel + "/",
					Mode:     0o755,
					ModTime:  epoch,
				})
			}
			if !d.Type().IsRegular() || isSkippedBuildArtifact(rel) {
				return nil
			}
			return writeRegularFileToTar(tw, fsys, rel, rel, epoch)
		})
		if walkErr != nil {
			_ = tw.Close()
			return nil, "", fmt.Errorf("%w: archive %s: %w", ErrInfra, sub, walkErr)
		}
	}
	if cErr := tw.Close(); cErr != nil {
		return nil, "", fmt.Errorf("%w: finalize tar archive: %w", ErrInfra, cErr)
	}

	tarBytes = buf.Bytes()
	sum := sha256.Sum256(tarBytes)
	tarSHA = hex.EncodeToString(sum[:])
	return tarBytes, tarSHA, nil
}

func isSkippedBuildArtifact(rel string) bool {
	for _, suffix := range []string{".o", ".a", ".so", ".tmp", ".out", ".test", ".exe"} {
		if strings.HasSuffix(rel, suffix) {
			return true
		}
	}
	return false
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
	repoRoot := strings.TrimSpace(opts.RepoRoot)
	if repoRoot == "" {
		return "", fmt.Errorf("%w: repository root is required for remote build", ErrInvalidCommand)
	}
	info, err := os.Stat(repoRoot)
	if err != nil {
		return "", fmt.Errorf("%w: stat repo root %q: %w", ErrInfra, repoRoot, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: repo root %q is not a directory", ErrInvalidCommand, repoRoot)
	}
	return normalizeRemoteBinaryPath(opts.RemotePath, "fibcpugpu-cuda")
}

func normalizeRemoteBinaryPath(explicit, defaultName string) (string, error) {
	remotePath := strings.TrimSpace(explicit)
	if remotePath == "" {
		remotePath = RemoteWorkerPath(defaultName)
	}
	if err := ValidateRemotePath(remotePath); err != nil {
		return "", err
	}
	return remotePath, nil
}

func computeLocalFileSHA256(localPath string) (string, error) {
	cleaned := filepath.Clean(localPath)
	root, err := os.OpenRoot(filepath.Dir(cleaned))
	if err != nil {
		return "", fmt.Errorf("%w: open local binary dir %q: %w", ErrInfra, cleaned, err)
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(cleaned))
	if err != nil {
		return "", fmt.Errorf("%w: open local binary %q: %w", ErrInfra, cleaned, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: stat local binary %q: %w", ErrInfra, cleaned, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: local binary path %q is a directory", ErrInvalidCommand, cleaned)
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%w: hash local binary %q: %w", ErrInfra, cleaned, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func probeRemoteSHA256(ctx context.Context, client *Client, session, remotePath string) (string, error) {
	if err := ValidateRemotePath(remotePath); err != nil {
		return "", err
	}
	res, err := client.SSHRun(ctx, session, "sha256sum", remotePath)
	if err != nil {
		if isFatalSSHOrAuth(err) {
			return "", err
		}
		return "", nil
	}
	return ParseSHA256SumOutput(res.Stdout), nil
}

func isFatalSSHOrAuth(err error) bool {
	return errors.Is(err, ErrAuth) ||
		errors.Is(err, ErrTimeout) ||
		errors.Is(err, ErrCanceled) ||
		errors.Is(err, ErrSSH) ||
		errors.Is(err, ErrNotFound)
}

// ParseSHA256SumOutput extracts the first 64-hex digest emitted by `sha256sum`.
func ParseSHA256SumOutput(stdout string) string {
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
	cleaned := filepath.Clean(localPath)
	root, err := os.OpenRoot(filepath.Dir(cleaned))
	if err != nil {
		return fmt.Errorf("%w: open local binary dir %q: %w", ErrInfra, cleaned, err)
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(cleaned))
	if err != nil {
		return fmt.Errorf("%w: open local binary %q: %w", ErrInfra, cleaned, err)
	}
	defer func() { _ = f.Close() }()

	remoteDir := path.Dir(remotePath)
	tmpPath := remotePath + ".tmp"
	for _, p := range []string{remoteDir, tmpPath, remotePath} {
		if vErr := ValidateRemotePath(p); vErr != nil {
			return vErr
		}
	}

	if _, rErr := client.SSHRun(ctx, session, "mkdir", "-p", remoteDir); rErr != nil {
		return rErr
	}
	if rErr := streamReaderOverSSH(ctx, client, session, f, "dd", "of="+tmpPath, "status=none"); rErr != nil {
		return rErr
	}
	if _, rErr := client.SSHRun(ctx, session, "chmod", "+x", tmpPath); rErr != nil {
		return rErr
	}
	_, err = client.SSHRun(ctx, session, "mv", "-f", tmpPath, remotePath)
	return err
}

func streamReaderOverSSH(ctx context.Context, client *Client, session string, src io.Reader, remoteCmd ...string) error {
	stream, err := client.SSHStream(ctx, session, false, remoteCmd...)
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

func parseDriverVersion(stdout string) (version string, major int) {
	line := firstNonEmptyLine(normalizeLF(stdout), "")
	if line == "" {
		return "", 0
	}
	head, _, _ := strings.Cut(line, ".")
	m, err := strconv.Atoi(strings.TrimSpace(head))
	if err != nil || m < 0 {
		return line, 0
	}
	return line, m
}

func parseGLIBCVersion(stdout string) string {
	line := firstNonEmptyLine(normalizeLF(stdout), "")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimSpace(fields[len(fields)-1])
}

func isGLIBCAtLeast239(ver string) bool {
	const (
		wantMajor = 2
		wantMinor = 39
	)
	if ver == "" {
		return false
	}
	majStr, minStr, ok := strings.Cut(ver, ".")
	if !ok {
		return false
	}
	maj, err1 := strconv.Atoi(majStr)
	minPart, _, _ := strings.Cut(minStr, "-")
	minVal, err2 := strconv.Atoi(minPart)
	if err1 != nil || err2 != nil {
		return false
	}
	if maj != wantMajor {
		return maj > wantMajor
	}
	return minVal >= wantMinor
}
