// Package api implements the local-only HTTP/REST and fetch()-streaming SSE
// server for FibCockpit, enforcing loopback Host allowlisting, constant-time
// X-Cockpit-Token authentication, CrossOriginProtection, strict CSP headers,
// and single-use download tickets.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/discovery"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
	"github.com/agbruneau/Fib/Cockpit/internal/webui"
)

const (
	// MaxRequestBodyBytes caps all JSON request bodies at 1 MiB.
	MaxRequestBodyBytes = 1 << 20
	// TokenHeaderName is the mandatory authentication header for /api/v1/* calls.
	TokenHeaderName = "X-Cockpit-Token"
)

// EngineRunner executes 0-CU diagnostics/planning/verification, confined checkpoint
// inventory/cleanup, and opt-in Colab/SSH actions.
type EngineRunner interface {
	Doctor(ctx context.Context) domain.DoctorDTO
	Plan(ctx context.Context, req domain.PlanRequestDTO) (domain.PlanResponseDTO, error)
	ColabStatus(ctx context.Context) domain.ColabStatusDTO
	ColabSessionUp(ctx context.Context, req domain.ColabSessionUpRequestDTO) domain.ColabSessionUpResponseDTO
	ColabSessionURL(ctx context.Context, session string) domain.ColabSessionURLResponseDTO
	ColabStop(ctx context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO
	VerifyArtifact(ctx context.Context, req domain.VerifyRequestDTO) domain.VerifyResponseDTO
	CompareCerts(ctx context.Context, req domain.CompareCertsRequestDTO) domain.CompareCertsResponseDTO
	ListCheckpoints(ctx context.Context) (domain.CheckpointListDTO, error)
	DeleteCheckpoint(ctx context.Context, id string) error
}

// JobScheduler manages queued and active compute/build jobs.
type JobScheduler interface {
	SubmitCompute(req domain.CreateJobRequestDTO) (domain.JobDTO, error)
	SubmitBuild(target string) (domain.JobDTO, error)
	List(kind string, limit int) []domain.JobDTO
	Get(jobID string) (domain.JobDTO, error)
	Cancel(jobID string) (domain.JobDTO, error)
}

// Discoverer probes local engines and toolchains at 0 CU.
type Discoverer interface {
	Discover(ctx context.Context) domain.DiscoveryDTO
}

// ArtifactStore manages confined artifacts and 30-second single-use download tickets.
type ArtifactStore interface {
	List() (domain.ArtifactListDTO, error)
	IssueTicket(scope, id string) (domain.DownloadTicketDTO, error)
	ConsumeTicket(scope, id, token string) error
	OpenArtifact(scope, id string) (*os.File, os.FileInfo, error)
}

// JobStore queries persisted mathematical compute job history.
type JobStore interface {
	Query(q domain.HistoryQuery) domain.HistoryDTO
}

var (
	_ JobScheduler  = (*scheduler.Scheduler)(nil)
	_ Discoverer    = (*discovery.Service)(nil)
	_ ArtifactStore = (*artifacts.Manager)(nil)
	_ JobStore      = (*store.HistoryStore)(nil)
)

// Config configures the FibCockpit HTTP API Server.
type Config struct {
	Version      string
	Token        string
	ExpectedPort string
	Runner       EngineRunner
	Scheduler    JobScheduler
	Discovery    Discoverer
	Artifacts    ArtifactStore
	Store        JobStore
	SSE          *SSEHub
	UIHandler    http.Handler
}

// Server holds the configured HTTP handler chain and runtime metadata.
type Server struct {
	cfg       Config
	startedAt time.Time
	token     string
	cop       *http.CrossOriginProtection
	handler   http.Handler
}

// GenerateToken produces a 256-bit CSPRNG hex token for X-Cockpit-Token authentication.
func GenerateToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("api: generate auth token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// NewServer builds the hardened HTTP handler serving REST, SSE, and embedded UI.
func NewServer(cfg Config) (*Server, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		tok, err := GenerateToken()
		if err != nil {
			return nil, err
		}
		cfg.Token = tok
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.SSE == nil {
		cfg.SSE = NewSSEHub()
	}
	if cfg.UIHandler == nil {
		cfg.UIHandler = webui.Handler(cfg.Token)
	}

	s := &Server{
		cfg:       cfg,
		startedAt: time.Now(),
		token:     cfg.Token,
		cop:       http.NewCrossOriginProtection(),
	}

	mux := http.NewServeMux()
	// System & planning routes.
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/discovery", s.handleDiscovery)
	mux.HandleFunc("POST /api/v1/build/{target}", s.handleBuild)
	mux.HandleFunc("GET /api/v1/doctor", s.handleDoctor)
	mux.HandleFunc("POST /api/v1/plan", s.handlePlan)

	// Job lifecycle routes.
	mux.HandleFunc("GET /api/v1/jobs", s.handleListJobs)
	mux.HandleFunc("POST /api/v1/jobs", s.handleCreateJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", s.handleCancelJob)

	// Colab routes.
	mux.HandleFunc("GET /api/v1/colab/status", s.handleColabStatus)
	mux.HandleFunc("POST /api/v1/colab/sessions/up", s.handleColabSessionUp)
	mux.HandleFunc("POST /api/v1/colab/sessions/url", s.handleColabSessionURL)
	mux.HandleFunc("POST /api/v1/colab/stop", s.handleColabStop)

	// Verification, artifacts, checkpoints, history, and SSE.
	mux.HandleFunc("POST /api/v1/verify", s.handleVerify)
	mux.HandleFunc("POST /api/v1/compare-certs", s.handleCompareCerts)
	mux.HandleFunc("GET /api/v1/artifacts", s.handleListArtifacts)
	mux.HandleFunc("POST /api/v1/artifacts/{scope}/{id}/ticket", s.handleIssueTicket)
	mux.HandleFunc("GET /api/v1/artifacts/{scope}/{id}", s.handleDownloadArtifact)
	mux.HandleFunc("GET /api/v1/checkpoints", s.handleListCheckpoints)
	mux.HandleFunc("DELETE /api/v1/checkpoints/{id}", s.handleDeleteCheckpoint)
	mux.HandleFunc("GET /api/v1/history", s.handleHistory)
	mux.HandleFunc("GET /api/v1/events", s.handleEvents)
	mux.HandleFunc("/api/v1/", s.handleAPINotFound)

	// Embedded SPA or dev fallback on non-API routes.
	mux.Handle("/", cfg.UIHandler)

	s.handler = s.wrapMiddleware(mux)
	return s, nil
}

// Handler returns the root http.Handler wrapped with all security middlewares.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Token returns the active X-Cockpit-Token secret.
func (s *Server) Token() string {
	return s.token
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "json encode error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, domain.APIErrorDTO{
		Error:     msg,
		ErrorCode: code,
	})
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	limited := http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	defer func() { _ = limited.Close() }()

	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// Reject trailing tokens after the first JSON value.
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, _ *http.Request) {
	writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, "API route not found")
}

func disableWriteTimeout(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, domain.ErrCodeUsage, "request body exceeds 1 MiB limit")
		return
	}
	writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, "invalid JSON payload: "+err.Error())
}

func (s *Server) checkBuildTargetErr(err error) int {
	if errors.Is(err, discovery.ErrUnknownBuildTarget) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
