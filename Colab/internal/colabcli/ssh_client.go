package colabcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultSSHPort is the standard OpenSSH port used when SSHClientConfig.Port is zero.
	DefaultSSHPort = 22
	// DefaultRemoteWorkDir is the default non-tmpfs remote work root for SSH VMs (EF-P5-01).
	DefaultRemoteWorkDir = "/var/tmp/fibcolab"
)

var (
	sshHostRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$`)
	sshUserRe  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	sshRunIDRe = regexp.MustCompile(`^fibcolab-[a-z0-9-]+$`)
)

// SSHClientConfig configures the zero-dependency hardened OpenSSH Client adapter.
type SSHClientConfig struct {
	SSHBin        string
	Host          string
	Port          int
	User          string
	KeyPath       string
	KnownHosts    string
	RemoteWorkDir string
	LeaseStore    *LeaseStore
	GOOS          string
}

// SSHClient implements Client over hardened local OpenSSH (`ssh`) invocations
// with zero third-party dependencies and zero local or remote shell interpolation.
type SSHClient struct {
	sshBin        string
	host          string
	port          int
	user          string
	keyPath       string
	knownHosts    string
	remoteWorkDir string
	leaseStore    *LeaseStore
	goos          string
}

var _ Client = (*SSHClient)(nil)

// NewSSHClient validates all SSH configuration fields fail-closed, resolves the
// local ssh binary without invoking a shell, and returns a hardened SSHClient.
func NewSSHClient(cfg SSHClientConfig) (*SSHClient, error) {
	goos := cfg.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	port := cfg.Port
	if port == 0 {
		port = DefaultSSHPort
	}
	workDir := strings.TrimSpace(cfg.RemoteWorkDir)
	if workDir == "" {
		workDir = DefaultRemoteWorkDir
	}

	if err := validateSSHFields(cfg.Host, cfg.User, port, cfg.KeyPath, cfg.KnownHosts, workDir, goos); err != nil {
		return nil, err
	}

	sshBin := strings.TrimSpace(cfg.SSHBin)
	if sshBin == "" {
		var err error
		sshBin, err = ResolveSSHBin(goos)
		if err != nil {
			return nil, err
		}
	} else if err := validateSSHBinPath(sshBin, goos); err != nil {
		return nil, err
	}

	return &SSHClient{
		sshBin:        sshBin,
		host:          cfg.Host,
		port:          port,
		user:          cfg.User,
		keyPath:       cfg.KeyPath,
		knownHosts:    strings.TrimSpace(cfg.KnownHosts),
		remoteWorkDir: strings.TrimRight(workDir, "/"),
		leaseStore:    cfg.LeaseStore,
		goos:          goos,
	}, nil
}

func validateSSHFields(host, user string, port int, keyPath, knownHosts, workDir, goos string) error {
	if err := ValidateSSHHost(host); err != nil {
		return err
	}
	if err := ValidateSSHUser(user); err != nil {
		return err
	}
	if err := ValidateSSHPort(port); err != nil {
		return err
	}
	if err := ValidateSSHKeyPath(keyPath, goos); err != nil {
		return err
	}
	if strings.TrimSpace(knownHosts) != "" {
		if err := ValidateSSHKnownHostsPath(knownHosts); err != nil {
			return err
		}
	}
	return ValidateRemoteWorkDir(workDir)
}

func hasControlOrSpace(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b <= 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

func hasControlChar(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

// ValidateSSHHost verifies host is a safe hostname or IP literal without leading '-'
// or whitespace/control characters (SEC-P5-02).
func ValidateSSHHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || hasControlOrSpace(host) {
		return fmt.Errorf("%w: invalid --ssh-host %q", ErrInvalidSSHConfig, host)
	}
	if strings.ContainsRune(host, '%') {
		return fmt.Errorf("%w: zone identifier forbidden in --ssh-host %q", ErrInvalidSSHConfig, host)
	}
	if net.ParseIP(host) != nil {
		return nil
	}
	if !sshHostRe.MatchString(host) {
		return fmt.Errorf("%w: --ssh-host %q must be a hostname or IP literal", ErrInvalidSSHConfig, host)
	}
	return nil
}

// ValidateSSHUser verifies user matches ^[a-z_][a-z0-9_-]{0,31}$ (SEC-P5-02).
func ValidateSSHUser(user string) error {
	if !sshUserRe.MatchString(user) {
		return fmt.Errorf("%w: --ssh-user %q must match ^[a-z_][a-z0-9_-]{0,31}$", ErrInvalidSSHConfig, user)
	}
	return nil
}

// ValidateSSHPort verifies port is in [1, 65535].
func ValidateSSHPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%w: --ssh-port %d must be in 1..65535", ErrInvalidSSHConfig, port)
	}
	return nil
}

// ValidateSSHKeyPath verifies path is an existing absolute non-symlink regular file
// with mode 0600/0400 (no group/other bits) on POSIX hosts (SEC-P5-02).
func ValidateSSHKeyPath(path, goos string) error {
	if path == "" || strings.HasPrefix(path, "-") || hasControlChar(path) || strings.TrimSpace(path) != path {
		return fmt.Errorf("%w: invalid --ssh-key path %q", ErrInvalidSSHConfig, path)
	}
	if !isAbsoluteLocalPath(path, goos) {
		return fmt.Errorf("%w: --ssh-key %q must be an absolute path", ErrInvalidSSHConfig, path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: stat --ssh-key %q: %w", ErrInvalidSSHConfig, path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: --ssh-key %q must not be a symlink", ErrInvalidSSHConfig, path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: --ssh-key %q must be a regular file", ErrInvalidSSHConfig, path)
	}
	if goos != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: --ssh-key %q permissions %04o too open (require 0600 or 0400)", ErrInvalidSSHConfig, path, info.Mode().Perm())
	}
	return nil
}

// ValidateSSHKnownHostsPath verifies an explicit --ssh-known-hosts file path.
func ValidateSSHKnownHostsPath(path string) error {
	if path == "" || strings.HasPrefix(path, "-") || hasControlChar(path) || strings.TrimSpace(path) != path {
		return fmt.Errorf("%w: invalid --ssh-known-hosts path %q", ErrInvalidSSHConfig, path)
	}
	if !filepath.IsAbs(path) && !strings.HasPrefix(path, "/") {
		return fmt.Errorf("%w: --ssh-known-hosts %q must be an absolute path", ErrInvalidSSHConfig, path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: stat --ssh-known-hosts %q: %w", ErrInvalidSSHConfig, path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: --ssh-known-hosts %q must be a regular non-symlink file", ErrInvalidSSHConfig, path)
	}
	return nil
}

// ValidateRemoteWorkDir verifies a canonical absolute POSIX remote work root,
// rejecting leading '-', '..', whitespace, shell metacharacters, /tmp, /content/drive, and /mnt/g (SEC-P5-03).
func ValidateRemoteWorkDir(dir string) error {
	if dir == "" || strings.HasPrefix(dir, "-") || !strings.HasPrefix(dir, "/") {
		return fmt.Errorf("%w: --remote-work-dir %q must be an absolute POSIX path", ErrInvalidSSHConfig, dir)
	}
	if hasControlOrSpace(dir) || strings.ContainsAny(dir, ";|&$`'\"\\") {
		return fmt.Errorf("%w: --remote-work-dir %q contains forbidden characters", ErrInvalidSSHConfig, dir)
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: --remote-work-dir %q must not contain '..'", ErrInvalidSSHConfig, dir)
		}
	}
	clean := strings.TrimRight(dir, "/")
	if clean == "" {
		return fmt.Errorf("%w: --remote-work-dir cannot be '/'", ErrInvalidSSHConfig)
	}
	low := strings.ToLower(clean)
	switch low {
	case "/tmp", "/home", "/root", "/etc", "/usr", "/var", "/dev", "/dev/shm":
		return fmt.Errorf("%w: --remote-work-dir %q is not permitted", ErrInvalidSSHConfig, dir)
	}
	if low == "/content/drive" || strings.HasPrefix(low, "/content/drive/") ||
		low == "/mnt/g" || strings.HasPrefix(low, "/mnt/g/") ||
		strings.HasPrefix(low, "/home/") {
		return fmt.Errorf("%w: --remote-work-dir %q points to a forbidden mount", ErrInvalidSSHConfig, dir)
	}
	return nil
}

// IsUnsafeRemoteFSType reports whether fsType is a forbidden remote spill filesystem (SEC-P5-03).
func IsUnsafeRemoteFSType(fsType string) bool {
	switch strings.ToLower(strings.TrimSpace(fsType)) {
	case "vfat", "msdos", "fat32", "fuse.drivefs":
		return true
	default:
		return false
	}
}

func isAbsoluteLocalPath(path, goos string) bool {
	if filepath.IsAbs(path) {
		return true
	}
	if goos != "windows" && strings.HasPrefix(path, "/") {
		return true
	}
	return false
}

func validateSSHBinPath(p, goos string) error {
	if p == "" || strings.HasPrefix(p, "-") || hasControlChar(p) {
		return fmt.Errorf("%w: invalid ssh binary path %q", ErrSSHUnavailable, p)
	}
	absP, err := filepath.Abs(p)
	if err != nil {
		return fmt.Errorf("%w: resolve ssh binary %q: %w", ErrSSHUnavailable, p, err)
	}
	root, err := os.OpenRoot(filepath.Dir(absP))
	if err != nil {
		return fmt.Errorf("%w: ssh binary dir for %q unavailable", ErrSSHUnavailable, p)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(filepath.Base(absP))
	if err != nil || info.IsDir() {
		return fmt.Errorf("%w: ssh binary %q unavailable", ErrSSHUnavailable, p)
	}
	if goos != "windows" && info.Mode()&0o111 == 0 {
		return fmt.Errorf("%w: ssh binary %q is not executable", ErrSSHUnavailable, p)
	}
	return nil
}

// ResolveSSHBin locates the local OpenSSH client binary without invoking any shell (SEC-EXEC-01).
func ResolveSSHBin(goos string) (string, error) {
	if goos == "" {
		goos = runtime.GOOS
	}
	if envBin := strings.TrimSpace(os.Getenv("FIBCOLAB_SSH_BIN")); envBin != "" {
		if err := validateSSHBinPath(envBin, goos); err != nil {
			return "", err
		}
		return envBin, nil
	}

	if goos == "windows" {
		winCand := `C:\Windows\System32\OpenSSH\ssh.exe`
		if info, err := os.Stat(winCand); err == nil && !info.IsDir() {
			return winCand, nil
		}
		for _, name := range []string{"ssh.exe", "ssh"} {
			if found, err := exec.LookPath(name); err == nil {
				return found, nil
			}
		}
		return "", fmt.Errorf("%w: OpenSSH ssh.exe not found (set FIBCOLAB_SSH_BIN to override)", ErrSSHUnavailable)
	}

	for _, cand := range []string{"/usr/bin/ssh", "/usr/local/bin/ssh"} {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand, nil
		}
	}
	if found, err := exec.LookPath("ssh"); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("%w: ssh executable not found (set FIBCOLAB_SSH_BIN to override)", ErrSSHUnavailable)
}

// BuildSSHArgs returns the hardened, non-overridable OpenSSH argument slice
// targeting user@host with remoteCmd placed strictly after `--` (SEC-P5-02).
func (c *SSHClient) BuildSSHArgs(remoteCmd string) []string {
	args := make([]string, 0, 26)
	args = append(args,
		"-F", "none",
		"-T",
		"-p", strconv.Itoa(c.port),
		"-i", c.keyPath,
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "IdentitiesOnly=yes",
		"-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
		"-o", "LogLevel=ERROR",
		"-o", "ClearAllForwardings=yes",
		"-o", "PermitLocalCommand=no",
	)
	if c.knownHosts != "" {
		args = append(args, "-o", "UserKnownHostsFile="+c.knownHosts)
	}
	args = append(args, "--", c.user+"@"+c.host, remoteCmd)
	return args
}

// BinaryPath returns the resolved absolute path of the local ssh executable.
func (c *SSHClient) BinaryPath() string {
	return c.sshBin
}

// Host returns the configured remote SSH hostname or IP literal.
func (c *SSHClient) Host() string {
	return c.host
}

// User returns the configured remote SSH username.
func (c *SSHClient) User() string {
	return c.user
}

// Port returns the configured remote SSH TCP port.
func (c *SSHClient) Port() int {
	return c.port
}

// RemoteWorkDir returns the configured canonical remote work root.
func (c *SSHClient) RemoteWorkDir() string {
	return c.remoteWorkDir
}

func (c *SSHClient) endpoint() string {
	return fmt.Sprintf("ssh://%s@%s:%d", c.user, c.host, c.port)
}

// Version queries the local OpenSSH client version via `ssh -V`.
func (c *SSHClient) Version(ctx context.Context) (string, error) {
	stdout, stderr, rc, err := runSSHProcess(ctx, c.sshBin, []string{"-V"}, bytes.NewReader(nil))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSSHUnavailable, err)
	}
	if rc != 0 {
		return "", ClassifyCLIError(rc, stdout, stderr)
	}
	out := strings.TrimSpace(stderr)
	if out == "" {
		out = strings.TrimSpace(stdout)
	}
	return out, nil
}

// WhoAmI returns the configured SSH target identity (0 CU / 0 USD, no network call).
func (c *SSHClient) WhoAmI(_ context.Context) (*WhoAmIResult, error) {
	return &WhoAmIResult{
		AuthProvider: "ssh",
		Email:        c.user + "@" + c.host,
	}, nil
}

// Usage returns zero Colab CU usage because SSH billing is governed by USD/h in internal/budget.
func (c *SSHClient) Usage(_ context.Context) (*UsageResult, error) {
	return &UsageResult{
		BalanceCU:         0,
		UsageRateCUHour:   0,
		ActiveAssignments: 0,
	}, nil
}

// Sessions lists tracked SSH leases persisted in LeaseStore.
func (c *SSHClient) Sessions(_ context.Context) ([]SessionInfo, error) {
	if c.leaseStore == nil {
		return nil, nil
	}
	recs, err := c.leaseStore.Load()
	if err != nil {
		return nil, err
	}
	out := make([]SessionInfo, 0, len(recs))
	for i := range recs {
		r := &recs[i]
		if r.Provider != "ssh" {
			continue
		}
		out = append(out, SessionInfo{
			Name:     r.SessionName,
			Endpoint: r.Endpoint,
			Hardware: r.GPUTier,
			Variant:  "SSH",
			Status:   "ACTIVE",
		})
	}
	return out, nil
}

// Status verifies SSH reachability and returns session metadata.
func (c *SSHClient) Status(ctx context.Context, session string) (*SessionInfo, error) {
	probe, err := c.probeWorkDir(ctx, session)
	if err != nil {
		return nil, err
	}
	hw := probe.GPUName
	if hw == "" {
		hw = "CPU"
	}
	return &SessionInfo{
		Name:     session,
		Endpoint: c.endpoint(),
		Hardware: hw,
		Variant:  "SSH",
		Status:   "READY",
	}, nil
}

type sshProbeSummary struct {
	Arch          string `json:"arch"`
	WorkDir       string `json:"work_dir"`
	WorkFSType    string `json:"work_fs_type"`
	WorkFreeBytes uint64 `json:"work_free_bytes"`
	GPUName       string `json:"gpu_name"`
}

func (c *SSHClient) probeWorkDir(ctx context.Context, session string) (*sshProbeSummary, error) {
	resp, err := c.RunExec(ctx, session, AgentSpec{
		Op:      "probe",
		WorkDir: c.remoteWorkDir,
	})
	if err != nil {
		return nil, err
	}
	if resp.RC != 0 {
		return nil, fmt.Errorf("%w: remote probe failed (rc=%d): %s", ErrTransport, resp.RC, resp.Error)
	}
	var summary sshProbeSummary
	if len(resp.DataJSON) > 0 {
		if uErr := json.Unmarshal(resp.DataJSON, &summary); uErr != nil {
			return nil, fmt.Errorf("%w: decode remote probe: %w", ErrTransport, uErr)
		}
	}
	return &summary, nil
}

// NewSession validates SSH reachability and remote work_dir filesystem safety
// (rejecting vfat/msdos/fat32/fuse.drivefs) and records a provider="ssh" lease.
// It never provisions a third-party cloud VM.
func (c *SSHClient) NewSession(ctx context.Context, opts NewSessionOptions) (*SessionInfo, error) {
	probe, err := c.probeWorkDir(ctx, opts.SessionName)
	if err != nil {
		return nil, err
	}
	if IsUnsafeRemoteFSType(probe.WorkFSType) {
		return nil, fmt.Errorf("%w: remote work dir %q uses forbidden filesystem %q (SEC-P5-03)",
			ErrInvalidSSHConfig, c.remoteWorkDir, probe.WorkFSType)
	}
	hw := probe.GPUName
	if hw == "" {
		hw = opts.GPUTier
	}
	if hw == "" {
		hw = "SSH"
	}
	info := &SessionInfo{
		Name:     opts.SessionName,
		Endpoint: c.endpoint(),
		Hardware: hw,
		Variant:  "SSH",
		Status:   "READY",
	}
	if c.leaseStore != nil {
		_ = c.leaseStore.Upsert(LeaseRecord{
			SessionName:   opts.SessionName,
			Endpoint:      info.Endpoint,
			GPUTier:       hw,
			Provider:      "ssh",
			SSHHost:       c.host,
			RemoteWorkDir: c.remoteWorkDir,
			CreatedAt:     time.Now().UTC(),
		})
	}
	return info, nil
}

// StopSession purges /dev/shm/<runID> and <remoteWorkDir>/<runID> when
// sessionOrEndpoint is a fibcolab-* run ID and removes the local lease record.
// It never terminates an external provider VM.
func (c *SSHClient) StopSession(ctx context.Context, sessionOrEndpoint string) error {
	var purgeErr error
	if sshRunIDRe.MatchString(sessionOrEndpoint) {
		resp, err := c.RunExec(ctx, sessionOrEndpoint, AgentSpec{
			Op:        "purge",
			WorkDir:   c.remoteWorkDir,
			ShredDirs: []string{"/dev/shm/" + sessionOrEndpoint},
			Dirs:      []string{c.remoteWorkDir + "/" + sessionOrEndpoint},
		})
		if err != nil {
			purgeErr = err
		} else if resp.RC != 0 {
			purgeErr = fmt.Errorf("%w: remote purge failed (rc=%d): %s", ErrTransport, resp.RC, resp.Error)
		}
	}
	if c.leaseStore != nil {
		_ = c.leaseStore.Remove(sessionOrEndpoint)
	}
	return purgeErr
}

// SessionURL returns the ssh:// target URI for the configured VM.
func (c *SSHClient) SessionURL(_ context.Context, _ string) (string, error) {
	return c.endpoint(), nil
}

// ExportLog writes a concise JSON session summary locally (SSH VMs have no Colab notebook).
func (c *SSHClient) ExportLog(_ context.Context, session, localPath string) error {
	absLocal, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	if mkErr := os.MkdirAll(filepath.Dir(absLocal), 0o700); mkErr != nil {
		return mkErr
	}
	payload, err := json.MarshalIndent(map[string]any{
		"provider":        "ssh",
		"session":         session,
		"endpoint":        c.endpoint(),
		"remote_work_dir": c.remoteWorkDir,
	}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return os.WriteFile(absLocal, payload, 0o600)
}

// Upload streams localPath directly over stdin to remote_agent.py `upload_stream`
// with O(1) memory and atomic remote publication (zero scp/sftp, zero shell).
func (c *SSHClient) Upload(ctx context.Context, _, localPath, remotePath string) error {
	absSrc, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(absSrc))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	fh, err := root.Open(filepath.Base(absSrc))
	if err != nil {
		return err
	}
	defer func() { _ = fh.Close() }()

	info, err := fh.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: upload source %q is not a regular file", ErrTransport, localPath)
	}
	mode := uint32(0o600)
	if info.Mode().Perm()&0o111 != 0 {
		mode = 0o755
	}

	specJSON, err := json.Marshal(AgentSpec{
		Op:   "upload_stream",
		Path: remotePath,
		Mode: mode,
	})
	if err != nil {
		return err
	}

	sizeHdr := strconv.FormatInt(info.Size(), 10) + "\n"
	stdin := io.MultiReader(
		bytes.NewReader(EncodeLengthPrefixedFrame(remoteAgentScript)),
		bytes.NewReader(EncodeLengthPrefixedFrame(specJSON)),
		strings.NewReader(sizeHdr),
		io.LimitReader(fh, info.Size()),
	)
	stdout, stderr, rc, runErr := runSSHProcess(ctx, c.sshBin, c.BuildSSHArgs(SSHRemoteBootstrapCmd), stdin)
	if runErr != nil {
		return fmt.Errorf("%w: %w", ErrSSHUnavailable, runErr)
	}
	resp, pErr := ParseAgentResponse(stdout)
	if pErr != nil {
		if rc != 0 {
			return ClassifyCLIError(rc, stdout, stderr)
		}
		return pErr
	}
	if resp.RC != 0 {
		return fmt.Errorf("%w: remote upload %q failed (rc=%d): %s", ErrTransport, remotePath, resp.RC, resp.Error)
	}
	return nil
}

// Download streams remotePath from remote_agent.py `download_stream` directly
// through io.LimitReader and publishes it atomically via copyBoundedAtomic.
func (c *SSHClient) Download(ctx context.Context, _, remotePath, localPath string, maxBytes int64) error {
	absLocal, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absLocal)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}

	specJSON, err := json.Marshal(AgentSpec{
		Op:       "download_stream",
		Path:     remotePath,
		MaxBytes: maxBytes,
	})
	if err != nil {
		return err
	}

	stdin := io.MultiReader(
		bytes.NewReader(EncodeLengthPrefixedFrame(remoteAgentScript)),
		bytes.NewReader(EncodeLengthPrefixedFrame(specJSON)),
	)
	return runSSHDownloadProcess(ctx, c.sshBin, c.BuildSSHArgs(SSHRemoteBootstrapCmd), stdin, absLocal, maxBytes)
}

func runSSHDownloadProcess(ctx context.Context, bin string, args []string, stdin io.Reader, absLocal string, maxBytes int64) error {
	dlCtx, dlCancel := context.WithCancel(ctx)
	defer dlCancel()

	cmd := exec.CommandContext(dlCtx, bin, args...)
	cmd.Stdin = stdin
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if sErr := cmd.Start(); sErr != nil {
		return fmt.Errorf("%w: %w", ErrSSHUnavailable, sErr)
	}

	stagePath, dlErr := receiveBoundedDownload(stdoutPipe, filepath.Dir(absLocal), maxBytes)
	if stagePath != "" {
		defer func() { _ = os.Remove(stagePath) }()
	}
	if dlErr != nil {
		dlCancel()
	}
	waitErr := cmd.Wait()
	if dlErr != nil {
		return dlErr
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return ClassifyCLIError(exitErr.ExitCode(), "", errBuf.String())
		}
		return fmt.Errorf("%w: %w", ErrSSHUnavailable, waitErr)
	}
	return copyBoundedAtomic(stagePath, absLocal, maxBytes)
}

func receiveBoundedDownload(r io.Reader, stageDir string, maxBytes int64) (string, error) {
	br := bufio.NewReader(r)
	resp, err := readSentinelEnvelope(br)
	if err != nil {
		return "", err
	}
	if resp.RC == 4 {
		return "", fmt.Errorf("%w: %s", ErrDownloadLimitExceeded, resp.Error)
	}
	if resp.RC != 0 {
		return "", fmt.Errorf("%w: remote download failed (rc=%d): %s", ErrTransport, resp.RC, resp.Error)
	}

	sizeLine, err := br.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("%w: read download length header: %w", ErrTransport, err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(sizeLine), 10, 64)
	if err != nil || size < 0 {
		return "", fmt.Errorf("%w: invalid download length %q", ErrTransport, strings.TrimSpace(sizeLine))
	}
	if maxBytes > 0 && size > maxBytes {
		return "", fmt.Errorf("%w: remote file %d > %d bytes", ErrDownloadLimitExceeded, size, maxBytes)
	}

	stageFile, err := os.CreateTemp(stageDir, ".fibcolab-ssh-dl-*.tmp")
	if err != nil {
		return "", err
	}
	stagePath := stageFile.Name()
	limit := size
	if maxBytes > 0 && maxBytes < limit {
		limit = maxBytes
	}
	written, copyErr := io.Copy(stageFile, io.LimitReader(br, limit))
	closeErr := stageFile.Close()
	if copyErr != nil {
		return stagePath, copyErr
	}
	if closeErr != nil {
		return stagePath, closeErr
	}
	if written != size {
		return stagePath, fmt.Errorf("%w: truncated download stream (%d/%d bytes)", ErrTransport, written, size)
	}
	return stagePath, nil
}

func readSentinelEnvelope(br *bufio.Reader) (*AgentResponse, error) {
	var collected bytes.Buffer
	foundBegin := false
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			trimmed := strings.TrimSpace(line)
			if trimmed == AgentSentinelBegin {
				foundBegin = true
			}
			if foundBegin {
				collected.WriteString(line)
				if trimmed == AgentSentinelEnd {
					return ParseAgentResponse(collected.String())
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && foundBegin {
				return ParseAgentResponse(collected.String())
			}
			return nil, fmt.Errorf("%w: missing remote agent sentinel in download stream: %w", ErrTransport, err)
		}
	}
}

// RunSSH executes argv on the remote VM via the constant Python bootstrap
// (`op: "exec"`), guaranteeing zero remote login-shell interpolation of argv.
func (c *SSHClient) RunSSH(ctx context.Context, session string, argv []string) (*ExecResult, error) {
	resp, err := c.RunExec(ctx, session, AgentSpec{
		Op:   "exec",
		Argv: argv,
	})
	if err != nil {
		return nil, err
	}
	stderr := resp.Stderr
	if stderr == "" && resp.Error != "" {
		stderr = resp.Error
	}
	return &ExecResult{
		ExitCode: resp.RC,
		Stdout:   resp.Stdout,
		Stderr:   stderr,
	}, nil
}

// RunExec executes embedded/remote_agent.py over hardened OpenSSH using the
// constant bootstrap command and length-prefixed stdin frames.
func (c *SSHClient) RunExec(ctx context.Context, _ string, spec AgentSpec) (*AgentResponse, error) {
	if spec.WorkDir == "" && (spec.Op == "probe" || spec.Op == "purge") {
		spec.WorkDir = c.remoteWorkDir
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("colabcli: encode agent spec: %w", err)
	}
	stdin := io.MultiReader(
		bytes.NewReader(EncodeLengthPrefixedFrame(remoteAgentScript)),
		bytes.NewReader(EncodeLengthPrefixedFrame(specJSON)),
	)
	stdout, stderr, rc, runErr := runSSHProcess(ctx, c.sshBin, c.BuildSSHArgs(SSHRemoteBootstrapCmd), stdin)
	if runErr != nil {
		return nil, fmt.Errorf("%w: %w", ErrSSHUnavailable, runErr)
	}
	if rc != 0 {
		if resp, pErr := ParseAgentResponse(stdout); pErr == nil {
			return resp, nil
		}
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseAgentResponse(stdout)
}

func runSSHProcess(ctx context.Context, bin string, args []string, stdin io.Reader) (stdout, stderr string, rc int, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = stdin
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, runErr
}
