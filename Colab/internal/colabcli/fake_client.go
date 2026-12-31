package colabcli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FakeClient is a thread-safe in-memory and local-filesystem test double for
// Client covering nominal runs, fault injection (401/400/404/429/stop retries),
// and real local binary E2E orchestration at 0 CU.
type FakeClient struct {
	mu sync.Mutex

	BinPath       string
	VersionStr    string
	VersionErr    error
	WhoAmIRes     *WhoAmIResult
	WhoAmIErr     error
	UsageRes      *UsageResult
	UsageErr      error
	Active        []SessionInfo
	SessionsErr   error
	NewErrQueue   []error
	StopErrQueue  []error
	URLStr        string
	URLErr        error
	ExportLogErr  error
	UploadErr     error
	DownloadErr   error
	SSHHandler    func(ctx context.Context, session string, argv []string) (*ExecResult, error)
	ExecHandler   func(ctx context.Context, session string, spec AgentSpec) (*AgentResponse, error)
	LocalRootDir  string
	Provider      string
	RemoteArch    string
	WorkFSType    string
	WorkFreeBytes uint64
	Calls         []string
	NewHistory    []NewSessionOptions
	NewHook       func(opts NewSessionOptions) error
	StoppedIDs    []string
	UploadedFiles map[string][]byte
}

// NewFakeClient returns a ready-to-use 0-CU FakeClient with healthy ADC defaults.
func NewFakeClient() *FakeClient {
	return &FakeClient{
		BinPath:    "/home/test/.local/bin/colab",
		VersionStr: "0.8.1",
		WhoAmIRes: &WhoAmIResult{
			AuthProvider: "adc",
			Email:        "test@example.com",
			ExpiresIn:    "59m",
			Scopes: []string{
				"openid",
				"https://www.googleapis.com/auth/cloud-platform",
				"https://www.googleapis.com/auth/userinfo.email",
				"https://www.googleapis.com/auth/colaboratory",
			},
		},
		UsageRes: &UsageResult{
			BalanceCU:         100.0,
			UsageRateCUHour:   0,
			ActiveAssignments: 0,
		},
		URLStr:        "https://colab.research.google.com/notebooks/empty.ipynb?dbu=%2Ftun%2Fm%2Fm-s-fake",
		UploadedFiles: map[string][]byte{},
	}
}

func (f *FakeClient) record(call string) {
	f.Calls = append(f.Calls, call)
}

// BinaryPath returns the simulated colab binary path.
func (f *FakeClient) BinaryPath() string {
	return f.BinPath
}

// Version returns the configured version string.
func (f *FakeClient) Version(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("version")
	return f.VersionStr, f.VersionErr
}

// WhoAmI returns the configured identity result.
func (f *FakeClient) WhoAmI(_ context.Context) (*WhoAmIResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("whoami")
	if f.WhoAmIErr != nil {
		return nil, f.WhoAmIErr
	}
	cp := *f.WhoAmIRes
	return &cp, nil
}

// Usage returns the configured 0-CU usage result.
func (f *FakeClient) Usage(_ context.Context) (*UsageResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("usage")
	if f.UsageErr != nil {
		return nil, f.UsageErr
	}
	cp := *f.UsageRes
	return &cp, nil
}

// Sessions lists simulated active sessions.
func (f *FakeClient) Sessions(_ context.Context) ([]SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("sessions")
	if f.SessionsErr != nil {
		return nil, f.SessionsErr
	}
	out := make([]SessionInfo, len(f.Active))
	copy(out, f.Active)
	return out, nil
}

// Status looks up a simulated session by name or endpoint.
func (f *FakeClient) Status(_ context.Context, session string) (*SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("status:" + session)
	for _, s := range f.Active {
		if s.Name == session || s.Endpoint == session {
			cp := s
			return &cp, nil
		}
	}
	return nil, ErrSessionNotFound
}

// NewSession allocates a simulated session unless NewHook or NewErrQueue returns an error.
func (f *FakeClient) NewSession(_ context.Context, opts NewSessionOptions) (*SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("new:" + opts.SessionName + ":" + opts.GPUTier)
	f.NewHistory = append(f.NewHistory, opts)
	if f.NewHook != nil {
		if err := f.NewHook(opts); err != nil {
			return nil, err
		}
	}
	if len(f.NewErrQueue) > 0 {
		err := f.NewErrQueue[0]
		f.NewErrQueue = f.NewErrQueue[1:]
		if err != nil {
			return nil, err
		}
	}
	hw := opts.GPUTier
	if hw == "" || strings.EqualFold(hw, "none") {
		hw = "CPU"
	}
	shape := "STANDARD"
	if opts.HighMem && SupportsHighMem(opts.GPUTier) {
		shape = "HIGH_RAM"
	}
	info := SessionInfo{
		Name:     opts.SessionName,
		Endpoint: "m-s-fake-" + opts.SessionName,
		Hardware: hw,
		Shape:    shape,
		Variant:  "GPU",
		Status:   "IDLE",
	}
	if strings.EqualFold(f.Provider, "ssh") {
		info.Endpoint = "ssh://ubuntu@fake-ssh:22"
		info.Variant = "SSH"
		info.Status = "READY"
	} else if hw == "CPU" {
		info.Variant = "DEFAULT"
	}
	f.Active = append(f.Active, info)
	return &info, nil
}

// StopSession terminates a simulated session unless StopErrQueue pops an error.
func (f *FakeClient) StopSession(_ context.Context, sessionOrEndpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("stop:" + sessionOrEndpoint)
	if len(f.StopErrQueue) > 0 {
		err := f.StopErrQueue[0]
		f.StopErrQueue = f.StopErrQueue[1:]
		if err != nil {
			return err
		}
	}
	kept := make([]SessionInfo, 0, len(f.Active))
	for _, s := range f.Active {
		if s.Name == sessionOrEndpoint || s.Endpoint == sessionOrEndpoint {
			continue
		}
		kept = append(kept, s)
	}
	f.Active = kept
	f.StoppedIDs = append(f.StoppedIDs, sessionOrEndpoint)
	return nil
}

// SessionURL returns the simulated Colab URL.
func (f *FakeClient) SessionURL(_ context.Context, session string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("url:" + session)
	return f.URLStr, f.URLErr
}

// ExportLog writes a synthetic notebook or log file locally.
func (f *FakeClient) ExportLog(_ context.Context, session, localPath string) error {
	f.mu.Lock()
	f.record("log:" + session)
	err := f.ExportLogErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if mkErr := os.MkdirAll(filepath.Dir(localPath), 0o700); mkErr != nil {
		return mkErr
	}
	return os.WriteFile(localPath, []byte(`{"cells":[],"metadata":{},"nbformat":4,"nbformat_minor":5}`+"\n"), 0o600)
}

// Upload copies localPath into UploadedFiles (and into LocalRootDir if set).
func (f *FakeClient) Upload(_ context.Context, session, localPath, remotePath string) error {
	f.mu.Lock()
	f.record("upload:" + session + ":" + remotePath)
	uErr := f.UploadErr
	localRoot := f.LocalRootDir
	f.mu.Unlock()
	if uErr != nil {
		return uErr
	}
	absSrc, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(absSrc))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(filepath.Base(absSrc))
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.UploadedFiles[remotePath] = data
	f.mu.Unlock()

	if localRoot != "" {
		dst := f.MapRemotePath(remotePath)
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o700); mkErr != nil {
			return mkErr
		}
		dstRoot, rErr := os.OpenRoot(filepath.Dir(dst))
		if rErr != nil {
			return rErr
		}
		defer func() { _ = dstRoot.Close() }()
		if wErr := dstRoot.WriteFile(filepath.Base(dst), data, 0o600); wErr != nil {
			return wErr
		}
	}
	return nil
}

// Download copies remotePath from LocalRootDir (or UploadedFiles) enforcing maxBytes.
func (f *FakeClient) Download(_ context.Context, session, remotePath, localPath string, maxBytes int64) error {
	f.mu.Lock()
	f.record("download:" + session + ":" + remotePath)
	dErr := f.DownloadErr
	localRoot := f.LocalRootDir
	data, inMem := f.UploadedFiles[remotePath]
	f.mu.Unlock()
	if dErr != nil {
		return dErr
	}
	if localRoot != "" {
		mapped := f.MapRemotePath(remotePath)
		root, err := os.OpenRoot(filepath.Dir(mapped))
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		fh, err := root.Open(filepath.Base(mapped))
		if err != nil {
			return err
		}
		defer func() { _ = fh.Close() }()
		var r io.Reader = fh
		if maxBytes > 0 {
			r = io.LimitReader(fh, maxBytes+1)
		}
		raw, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if maxBytes > 0 && int64(len(raw)) > maxBytes {
			return fmt.Errorf("%w: %d > %d", ErrDownloadLimitExceeded, len(raw), maxBytes)
		}
		data = raw
		inMem = true
	}
	if !inMem {
		return fmt.Errorf("%w: remote file %q missing", ErrTransport, remotePath)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return fmt.Errorf("%w: %d > %d", ErrDownloadLimitExceeded, len(data), maxBytes)
	}
	if mkErr := os.MkdirAll(filepath.Dir(localPath), 0o700); mkErr != nil {
		return mkErr
	}
	return os.WriteFile(localPath, data, 0o600)
}

// RunSSH delegates to SSHHandler or returns an empty success result.
func (f *FakeClient) RunSSH(ctx context.Context, session string, argv []string) (*ExecResult, error) {
	f.mu.Lock()
	f.record("ssh:" + session + ":" + strings.Join(argv, " "))
	handler := f.SSHHandler
	f.mu.Unlock()
	if handler != nil {
		return handler(ctx, session, argv)
	}
	return &ExecResult{ExitCode: 0}, nil
}

// RunExec delegates to ExecHandler or handles known agent ops locally.
func (f *FakeClient) RunExec(ctx context.Context, session string, spec AgentSpec) (*AgentResponse, error) {
	f.mu.Lock()
	f.record("exec:" + session + ":" + spec.Op)
	handler := f.ExecHandler
	localRoot := f.LocalRootDir
	f.mu.Unlock()
	if handler != nil {
		return handler(ctx, session, spec)
	}
	if localRoot != "" {
		return f.handleLocalAgentOp(spec)
	}
	switch spec.Op {
	case "exec", "write_secret", "probe", "purge", "upload_stream", "download_stream":
		return &AgentResponse{RC: 0}, nil
	default:
		return &AgentResponse{RC: 2, Error: fmt.Sprintf("unknown op %q", spec.Op)}, nil
	}
}

func (f *FakeClient) handleLocalAgentOp(spec AgentSpec) (*AgentResponse, error) {
	switch spec.Op {
	case "exec":
		return &AgentResponse{RC: 0}, nil
	case "write_secret":
		raw, err := base64.StdEncoding.DecodeString(spec.DataB64)
		if err != nil {
			return &AgentResponse{RC: 2, Error: err.Error()}, nil
		}
		dst := f.MapRemotePath(spec.Path)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return &AgentResponse{RC: 1, Error: err.Error()}, nil
		}
		if err := os.WriteFile(dst, raw, 0o600); err != nil {
			return &AgentResponse{RC: 1, Error: err.Error()}, nil
		}
		return &AgentResponse{RC: 0}, nil
	case "purge":
		allDirs := make([]string, 0, len(spec.ShredDirs)+len(spec.Dirs))
		allDirs = append(allDirs, spec.ShredDirs...)
		allDirs = append(allDirs, spec.Dirs...)
		for _, d := range allDirs {
			if d == "/" || d == "/home" || strings.Contains(d, "..") {
				return &AgentResponse{RC: 2, Error: "purge path rejected: " + d}, nil
			}
			_ = os.RemoveAll(f.MapRemotePath(d))
		}
		return &AgentResponse{RC: 0, Residual: 0}, nil
	case "probe":
		return f.handleLocalProbe(spec), nil
	default:
		return &AgentResponse{RC: 2, Error: fmt.Sprintf("unknown op %q", spec.Op)}, nil
	}
}

func (f *FakeClient) handleLocalProbe(spec AgentSpec) *AgentResponse {
	arch := f.RemoteArch
	if arch == "" {
		arch = "x86_64"
	}
	workDir := spec.WorkDir
	if workDir == "" {
		workDir = "/tmp"
	}
	workFS := f.WorkFSType
	if workFS == "" {
		workFS = "ext4"
	}
	workFree := f.WorkFreeBytes
	if workFree == 0 {
		workFree = uint64(200) << 30
	}
	raw, _ := json.Marshal(map[string]any{
		"arch":               arch,
		"work_dir":           workDir,
		"work_fs_type":       workFS,
		"work_free_bytes":    workFree,
		"nvcc_version":       "release 13.0",
		"gxx_version":        "g++ 13.3",
		"make_present":       true,
		"objdump_present":    true,
		"readelf_present":    true,
		"ldd_present":        true,
		"nproc_count":        8,
		"bash_present":       true,
		"avx2":               arch == "x86_64",
		"bmi2":               arch == "x86_64",
		"dev_shm_bytes":      uint64(16) << 30,
		"tmp_fs_type":        "ext4",
		"tmp_free_bytes":     uint64(200) << 30,
		"io_uring_ok":        true,
		"io_backend_mode":    "io_uring_direct",
		"punch_hole_ok":      true,
		"gpu_name":           "NVIDIA L4",
		"gpu_compute_cap":    "8.9",
		"gpu_vram_total_mib": 23034,
		"ram_total_bytes":    uint64(52) << 30,
		"ram_avail_bytes":    uint64(50) << 30,
	})
	return &AgentResponse{RC: 0, DataJSON: raw}
}

// MapRemotePath maps a Linux remote path (/tmp/..., /dev/shm/..., /content/...)
// into LocalRootDir for 0-CU local E2E testing.
func (f *FakeClient) MapRemotePath(remotePath string) string {
	trimmed := strings.TrimPrefix(filepath.ToSlash(remotePath), "/")
	return filepath.Join(f.LocalRootDir, filepath.FromSlash(trimmed))
}
