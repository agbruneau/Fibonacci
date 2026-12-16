package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibcpugpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/suites"
	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/docsapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/cockpit/internal/telemetry"
	"github.com/agbruneau/Fibonacci/cockpit/web"
)

// CalibrateRequest represents POST /api/v1/fibcpu/calibrate input (FR-CPU-02).
type CalibrateRequest struct {
	Mode               string `json:"mode"` // "calibrate" | "auto" | "auto_calibrate"
	CalibrationProfile string `json:"calibration_profile,omitempty"`
	Isolated           bool   `json:"isolated,omitempty"`
	ProfileMaxAge      string `json:"profile_max_age,omitempty"`
}

// FibPolyBenchRequest represents POST /api/v1/fibpoly/bench input (FR-POLY-04).
type FibPolyBenchRequest struct {
	Contre string `json:"contre,omitempty"`
	Runs   int    `json:"runs,omitempty"`
}

// FibPolyDifferentielRequest represents POST /api/v1/fibpoly/differentiel input (FR-POLY-02).
type FibPolyDifferentielRequest struct {
	Langs      []string `json:"langs"`
	Dimensions []string `json:"dimensions"`
	TokensK    *int     `json:"tokens_k,omitempty"`
	Revision   string   `json:"revision,omitempty"`
}

// FibPolyEchelleRequest represents POST /api/v1/fibpoly/echelle input (FR-POLY-03).
type FibPolyEchelleRequest struct {
	Langs  []string `json:"langs"`
	Scales []string `json:"scales"`
}

// IdentitiesCheckRequest represents POST /api/v1/identities/check input (FR-CONF-02).
type IdentitiesCheckRequest struct {
	N                   string   `json:"n"`
	Identities          []string `json:"identities"`
	Targets             []string `json:"targets"`
	Multiplier          uint64   `json:"multiplier,omitempty"`
	AllowLargeTmpExport bool     `json:"allow_large_tmp_export,omitempty"`
}

// FibCPUCalibrator injects FibCPU calibration read & run operations (Task 18).
type FibCPUCalibrator interface {
	ReadCalibration(ctx context.Context) (any, error)
	RunCalibration(ctx context.Context, jobID string, req CalibrateRequest, sink scheduler.EventSink) (config.TargetExecutionResult, error)
}

// FibGPUVerifier injects offline/parity `fibgpu verify` execution (Task 9c).
type FibGPUVerifier interface {
	VerifyFile(ctx context.Context, filePath string, parity, noFibCPU bool) (any, error)
}

// FibGPUBenchRunner injects `fibgpu bench --target local` execution (Task 19a).
type FibGPUBenchRunner interface {
	RunLocalBench(ctx context.Context, jobID string, scales []string, warmup, runs int, opts config.FibGPUOptions, sink scheduler.EventSink) (config.BenchmarkCampaignResult, string, error)
}

// FibPolyRunner injects FibPolyglotte expert benchmarks, differential testing, scaling, and safe cleanup (Task 20b).
type FibPolyRunner interface {
	RunBench(ctx context.Context, jobID string, req FibPolyBenchRequest, sink scheduler.EventSink) (any, error)
	RunDifferentiel(ctx context.Context, jobID string, req FibPolyDifferentielRequest, sink scheduler.EventSink) (any, error)
	RunEchelle(ctx context.Context, jobID string, req FibPolyEchelleRequest, sink scheduler.EventSink) (any, error)
	CleanRevisions(ctx context.Context) (string, error)
}

// IdentitiesRunner injects cross-approach algebraic identity checking (Task 21b).
type IdentitiesRunner interface {
	RunCheck(ctx context.Context, jobID string, req IdentitiesCheckRequest, sink scheduler.EventSink) (any, error)
}

// FibCPUGPUExpert injects FibCPUGPU doctor, range, stride, stream, calibrate, and verify commands (T15).
type FibCPUGPUExpert interface {
	Doctor(ctx context.Context) (fibcpugpu.DoctorReport, error)
	RunRange(ctx context.Context, jobID string, req fibcpugpu.RangeRequest, sink adapters.EventSink) (fibcpugpu.RangeReport, error)
	RunStride(ctx context.Context, jobID string, req fibcpugpu.StrideRequest, sink adapters.EventSink) (fibcpugpu.RangeReport, error)
	RunStream(ctx context.Context, jobID string, req fibcpugpu.StreamRequest, sink adapters.EventSink) (fibcpugpu.StreamReport, error)
	RunCalibrate(ctx context.Context, jobID string, req fibcpugpu.CalibrateRequest, sink adapters.EventSink) (fibcpugpu.CalibrateReport, error)
	VerifyFile(ctx context.Context, filePath string, parity, noFibCPU bool) (any, error)
}

// Deps bundles all services and adapter interfaces wired into the HTTP/SSE API server.
type Deps struct {
	Config            *config.Config
	ConfigPath        string
	Options           config.ServerOptions
	Store             store.Store
	Discovery         *discovery.Service
	Scheduler         *scheduler.Scheduler
	Telemetry         *telemetry.Service
	Files             *fibcapi.FileStore
	Docs              *docsapi.Store
	Colab             *colab.Service
	Suites            *suites.Adapter
	TargetExecutor    scheduler.TargetExecutor
	BuildRunner       func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error)
	FibCPUCalibrator  FibCPUCalibrator
	FibGPUVerifier    FibGPUVerifier
	FibGPUBenchRunner FibGPUBenchRunner
	FibPolyRunner     FibPolyRunner
	IdentitiesRunner  IdentitiesRunner
	FibCPUGPUExpert   FibCPUGPUExpert
	WebFS             fs.FS
	SSEHub            *SSEHub
	HeartbeatInterval time.Duration
	ColabPollInterval time.Duration
	TicketTTL         time.Duration
	TicketClock       func() time.Time
	Token             string // optional override for tests; 256-bit crypto/rand hex when empty
}

// Dependencies is an alias for Deps matching DashboardPlan.md Task 10 naming.
type Dependencies = Deps

// Server serves the cockpit REST API, SSE streams, confined architecture docs, and embedded SPA (GET /).
type Server struct {
	deps        Deps
	cfgMu       sync.RWMutex
	cfg         config.Config
	mux         *http.ServeMux
	sse         *SSEHub
	colabStream *colabTelemetryHub
	tickets     *TicketManager
	token       string
	boundPort   atomic.Int32
	webFS       fs.FS
	assetETags  map[string]string
}

// NewServer builds a configured local-secure cockpit HTTP server.
func NewServer(deps Deps) (*Server, error) {
	cfg := config.DefaultConfig()
	if deps.Config != nil {
		cfg = *deps.Config
	}
	if deps.Options.MaxUploadBytes <= 0 {
		deps.Options.MaxUploadBytes = config.DefaultMaxUploadBytes
	}
	if deps.Options.Dev && deps.Options.DevOrigin == "" {
		deps.Options.DevOrigin = config.DefaultDevOrigin
	}

	tok := strings.TrimSpace(deps.Token)
	if tok == "" {
		var err error
		tok, err = generateToken256()
		if err != nil {
			return nil, err
		}
	}

	if deps.Options.Dev && deps.Options.DataDir != "" {
		if err := writeDevTokenFile(deps.Options.DataDir, tok); err != nil {
			return nil, err
		}
	}

	hub := deps.SSEHub
	if hub == nil {
		hub = NewSSEHub(DefaultSSERingSize, DefaultSSERetention, deps.HeartbeatInterval)
	}

	webFS := deps.WebFS
	if webFS == nil {
		webFS = web.DistFS
	}

	s := &Server{
		deps:       deps,
		cfg:        cfg,
		mux:        http.NewServeMux(),
		sse:        hub,
		tickets:    NewTicketManager(deps.TicketTTL, deps.TicketClock),
		token:      tok,
		webFS:      webFS,
		assetETags: precomputeAssetETags(webFS),
	}
	s.boundPort.Store(int32(deps.Options.Port))
	s.colabStream = newColabTelemetryHub(deps.Colab, func() bool {
		return s.ConfigSnapshot().ColabEnabled
	}, deps.ColabPollInterval)

	s.registerRoutes()
	return s, nil
}

// SetBoundPort updates the active listening port (useful when binding --port 0).
func (s *Server) SetBoundPort(port int) {
	s.boundPort.Store(int32(port))
}

// Token returns the active 256-bit X-Cockpit-Token.
func (s *Server) Token() string {
	return s.token
}

// SSEHub returns the server's SSEHub so the scheduler can publish job events into it.
func (s *Server) SSEHub() *SSEHub {
	return s.sse
}

// Tickets returns the server's single-use download TicketManager.
func (s *Server) Tickets() *TicketManager {
	return s.tickets
}

// ConfigSnapshot returns a thread-safe copy of the current runtime configuration.
func (s *Server) ConfigSnapshot() config.Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// RegisterRoute adds or overrides an HTTP route on the underlying mux.
func (s *Server) RegisterRoute(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, h)
}

// Handler returns the root http.Handler wrapped with SEC-NET-02 security middleware.
func (s *Server) Handler() http.Handler {
	return s.securityMiddleware(s.mux)
}

// HTTPServer constructs a *http.Server with PRD SEC-NET-01 timeouts
// (ReadHeaderTimeout: 10s, IdleTimeout: 60s, WriteTimeout: 0 for long-lived SSE streams)
// and wires baseCtx into BaseContext so shutdown immediately cancels active SSE requests.
func (s *Server) HTTPServer(addr string, baseCtx context.Context) *http.Server {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		WriteTimeout:      0,
	}
}

// Close releases server-owned resources cleanly and unblocks active SSE streams.
func (s *Server) Close() error {
	if s.sse != nil {
		s.sse.Close()
	}
	if s.colabStream != nil {
		s.colabStream.Close()
	}
	return nil
}

func (s *Server) registerRoutes() {
	// Environment, records, config, builds, git refs (7 routes).
	s.mux.HandleFunc("GET /api/v1/env", s.handleGetEnv)
	s.mux.HandleFunc("POST /api/v1/env/refresh", s.handleRefreshEnv)
	s.mux.HandleFunc("GET /api/v1/records", s.handleGetRecords)
	s.mux.HandleFunc("GET /api/v1/config", s.handleGetConfig)
	s.mux.HandleFunc("PUT /api/v1/config", s.handlePutConfig)
	s.mux.HandleFunc("POST /api/v1/builds", s.handlePostBuilds)
	s.mux.HandleFunc("GET /api/v1/git/refs", s.handleGetGitRefs)

	// Tickets, preflight, runs, jobs, reports, benchmarks (11 routes).
	s.mux.HandleFunc("POST /api/v1/downloads/ticket", s.handlePostDownloadTicket)
	s.mux.HandleFunc("POST /api/v1/preflight", s.handlePostPreflight)
	s.mux.HandleFunc("POST /api/v1/runs", s.handlePostRuns)
	s.mux.HandleFunc("GET /api/v1/jobs", s.handleListJobs)
	s.mux.HandleFunc("GET /api/v1/jobs/{id}", s.handleGetJob)
	s.mux.HandleFunc("GET /api/v1/jobs/{id}/events", s.handleJobEvents)
	s.mux.HandleFunc("GET /api/v1/jobs/{id}/report", s.handleGetJobReport)
	s.mux.HandleFunc("DELETE /api/v1/jobs/{id}", s.handleDeleteJob)
	s.mux.HandleFunc("GET /api/v1/benchmarks", s.handleListBenchmarks)
	s.mux.HandleFunc("GET /api/v1/benchmarks/{jobId}", s.handleGetBenchmark)
	s.mux.HandleFunc("POST /api/v1/benchmarks", s.handlePostBenchmarks)

	// FIBC streaming inspector, sci, verify & exports (5 routes).
	s.mux.HandleFunc("GET /api/v1/fibc/files", s.handleGetFibcFiles)
	s.mux.HandleFunc("POST /api/v1/fibc/inspect", s.handlePostFibcInspect)
	s.mux.HandleFunc("POST /api/v1/fibc/sci", s.handlePostFibcSci)
	s.mux.HandleFunc("POST /api/v1/fibc/verify", s.handlePostFibcVerify)
	s.mux.HandleFunc("GET /api/v1/fibc/exports/{fileId}", s.handleGetFibcExport)

	// Storage (2 routes).
	s.mux.HandleFunc("GET /api/v1/storage", s.handleGetStorage)
	s.mux.HandleFunc("POST /api/v1/storage/purge", s.handlePostStoragePurge)

	// History & export (2 routes).
	s.mux.HandleFunc("GET /api/v1/history", s.handleGetHistory)
	s.mux.HandleFunc("GET /api/v1/history/export", s.handleExportHistory)

	// Google Colab opt-in governance & emergency stop-all (6 routes).
	s.mux.HandleFunc("GET /api/v1/colab/config", s.handleGetColabConfig)
	s.mux.HandleFunc("PUT /api/v1/colab/config", s.handlePutColabConfig)
	s.mux.HandleFunc("GET /api/v1/colab/doctor", s.handleGetColabDoctor)
	s.mux.HandleFunc("GET /api/v1/colab/status", s.handleGetColabStatus)
	s.mux.HandleFunc("GET /api/v1/colab/usage", s.handleGetColabUsage)
	s.mux.HandleFunc("POST /api/v1/colab/stop-all", s.handlePostColabStopAll)

	// Expert panels (FibCPU, FibPolyglotte, FibCPUGPU, suites, identities) & telemetry SSE (15 routes).
	s.mux.HandleFunc("GET /api/v1/fibcpu/calibration", s.handleGetFibCPUCalibration)
	s.mux.HandleFunc("POST /api/v1/fibcpu/calibrate", s.handlePostFibCPUCalibrate)
	s.mux.HandleFunc("GET /api/v1/fibcpu/profiles/{fileId}", s.handleGetFibCPUProfile)
	s.mux.HandleFunc("GET /api/v1/fibcpugpu/doctor", s.handleGetFibCPUGPUDoctor)
	s.mux.HandleFunc("POST /api/v1/fibcpugpu/range", s.handlePostFibCPUGPURange)
	s.mux.HandleFunc("POST /api/v1/fibcpugpu/stride", s.handlePostFibCPUGPUStride)
	s.mux.HandleFunc("POST /api/v1/fibcpugpu/stream", s.handlePostFibCPUGPUStream)
	s.mux.HandleFunc("POST /api/v1/fibcpugpu/calibrate", s.handlePostFibCPUGPUCalibrate)
	s.mux.HandleFunc("POST /api/v1/fibpoly/bench", s.handlePostFibPolyBench)
	s.mux.HandleFunc("POST /api/v1/fibpoly/differentiel", s.handlePostFibPolyDifferentiel)
	s.mux.HandleFunc("POST /api/v1/fibpoly/echelle", s.handlePostFibPolyEchelle)
	s.mux.HandleFunc("POST /api/v1/fibpoly/revisions/clean", s.handlePostFibPolyCleanRevisions)
	s.mux.HandleFunc("POST /api/v1/suites/run", s.handlePostSuitesRun)
	s.mux.HandleFunc("POST /api/v1/identities/check", s.handlePostIdentitiesCheck)
	s.mux.HandleFunc("GET /api/v1/telemetry/stream", s.handleTelemetryStream)

	// Integrated architecture documentation portal: REST metadata + confined read-only static docs (3 routes).
	s.mux.HandleFunc("GET /api/v1/docs/architecture", s.handleGetArchitectureDocs)
	s.mux.HandleFunc("GET /architecture-docs", s.handleArchitectureDocsRedirect)
	s.mux.HandleFunc("GET /architecture-docs/{path...}", s.handleArchitectureDocsFile)

	// Embedded SPA & static assets (GET /).
	s.mux.HandleFunc("GET /", s.handleSPA)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, config.ErrNotFound, "route API introuvable")
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" || cleaned == "." || cleaned == "index.html" {
		s.serveIndexHTML(w)
		return
	}

	if data, err := fs.ReadFile(s.webFS, cleaned); err == nil {
		if ct := mime.TypeByExtension(path.Ext(cleaned)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if strings.HasPrefix(cleaned, "assets/") {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			etag := s.assetETags[cleaned]
			if etag == "" {
				etag = computeStrongETag(data)
			}
			w.Header().Set("ETag", etag)
			if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	// Missing static assets or paths with an explicit file extension MUST return 404 JSON
	// instead of falling back to index.html (prevents leaking __COCKPIT_TOKEN__ / master token).
	if strings.HasPrefix(cleaned, "assets/") || path.Ext(cleaned) != "" {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("ressource statique %q introuvable", cleaned))
		return
	}

	// SPA client-side route fallback -> index.html with injected token.
	s.serveIndexHTML(w)
}

func precomputeAssetETags(webFS fs.FS) map[string]string {
	etags := make(map[string]string)
	if webFS == nil {
		return etags
	}
	_ = fs.WalkDir(webFS, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if data, readErr := fs.ReadFile(webFS, p); readErr == nil {
			etags[p] = computeStrongETag(data)
		}
		return nil
	})
	return etags
}

func computeStrongETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func ifNoneMatchMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" || cand == etag || strings.TrimPrefix(cand, "W/") == etag {
			return true
		}
	}
	return false
}

func (s *Server) serveIndexHTML(w http.ResponseWriter) {
	raw, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "index.html introuvable dans web.DistFS")
		return
	}
	injected := strings.Replace(string(raw), tokenPlaceholder, s.token, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(injected))
}
