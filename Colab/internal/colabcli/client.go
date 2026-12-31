package colabcli

import (
	"context"
	"errors"
	"strings"
)

const (
	// AgentSentinelBegin marks the start of framed JSON output from remote_agent.py.
	AgentSentinelBegin = "FIBCOLAB_AGENT_BEGIN_7F3A"
	// AgentSentinelEnd marks the end of framed JSON output from remote_agent.py.
	AgentSentinelEnd = "FIBCOLAB_AGENT_END_7F3A"
	// MinColabCLIVersion is the minimum supported google-colab-cli release.
	MinColabCLIVersion = "0.8.1"
)

var (
	// ErrColabNotFound indicates the google-colab-cli binary could not be located.
	ErrColabNotFound = errors.New("colabcli: colab binary not found")
	// ErrColabVersionUnsupported indicates google-colab-cli is older than MinColabCLIVersion.
	ErrColabVersionUnsupported = errors.New("colabcli: google-colab-cli version unsupported")
	// ErrAuthRequired indicates HTTP 401/403 or missing Colab credentials.
	ErrAuthRequired = errors.New("colabcli: authentication or scopes invalid")
	// ErrQuotaUnavailable indicates HTTP 400/503 or accelerator capacity refusal.
	ErrQuotaUnavailable = errors.New("colabcli: accelerator quota or capacity unavailable")
	// ErrSessionNotFound indicates HTTP 404 or missing/preempted session.
	ErrSessionNotFound = errors.New("colabcli: session not found or preempted")
	// ErrRateLimited indicates HTTP 429 concurrent SSH limit exhaustion.
	ErrRateLimited = errors.New("colabcli: SSH rate limit (HTTP 429)")
	// ErrSSHUnavailable indicates local SSH client or key is unavailable.
	ErrSSHUnavailable = errors.New("colabcli: SSH transport unavailable")
	// ErrInvalidSSHConfig indicates invalid or unsafe SSH configuration parameters.
	ErrInvalidSSHConfig = errors.New("colabcli: invalid SSH configuration")
	// ErrDownloadLimitExceeded indicates a downloaded file exceeded maxBytes.
	ErrDownloadLimitExceeded = errors.New("colabcli: download exceeded --max-pull-bytes limit")
	// ErrTransport indicates a generic colab CLI execution or I/O failure.
	ErrTransport = errors.New("colabcli: transport error")
)

// WhoAmIResult holds parsed fields from `colab --auth=<mode> whoami`.
type WhoAmIResult struct {
	AuthProvider string
	Email        string
	ExpiresIn    string
	Scopes       []string
	RawOutput    string
}

// UsageResult holds parsed fields from `colab --auth=<mode> usage` (0 CU read-only).
type UsageResult struct {
	BalanceCU         float64
	UsageRateCUHour   float64
	ActiveAssignments int
	RawOutput         string
}

// SessionInfo describes one active session reported by `colab sessions` or `colab status`.
type SessionInfo struct {
	Name     string
	Endpoint string
	Hardware string
	Shape    string
	Variant  string
	Status   string
}

// NewSessionOptions configures `colab new`.
type NewSessionOptions struct {
	SessionName   string
	GPUTier       string // "none", "T4", "L4", "G4", "A100", "H100"
	HighMem       bool
	AssignRetries *int // nil uses default (1); 0 disables inner 503 retries for fast multi-tier fallback
}

// SupportsHighMem reports whether Google Colab's /tun/m/assign endpoint accepts
// --high-mem (shape=hm) for tier. Single-shape accelerators (L4, G4, H100) only
// offer one machine shape and reject shape=hm with HTTP 400 on google-colab-cli 0.8.1.
func SupportsHighMem(tier string) bool {
	switch strings.ToUpper(strings.TrimSpace(tier)) {
	case "", "NONE", "T4", "A100":
		return true
	default:
		return false
	}
}

// ExecResult captures stdout, stderr, and exit code of a remote command.
type ExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// AgentSpec is the JSON payload passed to embedded/remote_agent.py via
// FIBCOLAB_SPEC_B64 (Colab) or length-prefixed stdin frames (SSH).
type AgentSpec struct {
	Op         string   `json:"op"`
	Argv       []string `json:"argv,omitempty"`
	Cwd        string   `json:"cwd,omitempty"`
	Path       string   `json:"path,omitempty"`
	DataB64    string   `json:"data_b64,omitempty"`
	Dirs       []string `json:"dirs,omitempty"`
	ShredDirs  []string `json:"shred_dirs,omitempty"`
	WorkDir    string   `json:"work_dir,omitempty"`
	MaxBytes   int64    `json:"max_bytes,omitempty"`
	Mode       uint32   `json:"mode,omitempty"`
	Nonce      string   `json:"nonce,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// AgentResponse is the sentinel-framed JSON envelope emitted by remote_agent.py.
type AgentResponse struct {
	RC       int    `json:"rc"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
	DataJSON []byte `json:"-"`
	RawData  any    `json:"data,omitempty"`
	Residual uint64 `json:"residual_bytes,omitempty"`
}

// Client is the injectable transport interface over google-colab-cli.
// All automated tests inject FakeClient to enforce 0 CU execution.
type Client interface {
	BinaryPath() string
	Version(ctx context.Context) (string, error)
	WhoAmI(ctx context.Context) (*WhoAmIResult, error)
	Usage(ctx context.Context) (*UsageResult, error)
	Sessions(ctx context.Context) ([]SessionInfo, error)
	Status(ctx context.Context, session string) (*SessionInfo, error)
	NewSession(ctx context.Context, opts NewSessionOptions) (*SessionInfo, error)
	StopSession(ctx context.Context, sessionOrEndpoint string) error
	SessionURL(ctx context.Context, session string) (string, error)
	ExportLog(ctx context.Context, session, localPath string) error
	Upload(ctx context.Context, session, localPath, remotePath string) error
	Download(ctx context.Context, session, remotePath, localPath string, maxBytes int64) error
	RunSSH(ctx context.Context, session string, argv []string) (*ExecResult, error)
	RunExec(ctx context.Context, session string, spec AgentSpec) (*AgentResponse, error)
}
