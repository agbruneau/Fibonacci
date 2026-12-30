package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/api"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

type mockRunner struct {
	planErr     error
	verifyDelay time.Duration
	checkpoints []domain.CheckpointItemDTO
	deletedIDs  []string
}

func (m *mockRunner) Doctor(_ context.Context) domain.DoctorDTO {
	return domain.DoctorDTO{
		CheckedAt: "2026-12-24T12:00:00Z",
		LocalWindows: &domain.DoctorSnapshotDTO{
			OK: true, OS: "windows", CPUCores: 24, RAMTotalBytes: 64 << 30, RAMFreeBytes: 32 << 30,
		},
		Colab:    &domain.ColabStatusDTO{OK: true, AuthMode: "adc", Email: "dev@example.com", ScopesValid: true, MissingScopes: []string{}, Sessions: []domain.ColabSessionDTO{}, Orphans: []domain.ColabSessionDTO{}, UsageBalanceCU: 25.0},
		Warnings: []string{},
	}
}

func (m *mockRunner) Plan(_ context.Context, req domain.PlanRequestDTO) (domain.PlanResponseDTO, error) {
	if m.planErr != nil {
		return domain.PlanResponseDTO{}, m.planErr
	}
	n, err := domain.ParseIndex(req.N)
	if err != nil {
		return domain.PlanResponseDTO{}, err
	}
	bl := domain.EstimateBitlenExact(n)
	return domain.PlanResponseDTO{
		N: n, Bitlen: bl, Limbs: domain.LimbsCount(bl),
		FIBCBytes: domain.EstimateFIBCBytes(n), DecimalDigitsApprox: domain.EstimateDecimalDigits(bl),
		GPU:      &domain.GPUPlanDTO{OK: false, Engine: "cuda", Regime: "R3", ToomChain: []int{}, Feasible: false, Reason: "disk budget", Warnings: []string{}},
		Warnings: []string{},
	}, nil
}

func (m *mockRunner) ColabStatus(_ context.Context) domain.ColabStatusDTO {
	return domain.ColabStatusDTO{OK: true, AuthMode: "adc", MissingScopes: []string{}, Sessions: []domain.ColabSessionDTO{}, Orphans: []domain.ColabSessionDTO{}, UsageBalanceCU: 12.5}
}

func (m *mockRunner) ColabSessionUp(_ context.Context, req domain.ColabSessionUpRequestDTO) domain.ColabSessionUpResponseDTO {
	return domain.ColabSessionUpResponseDTO{OK: true, Session: "fc-ckp-test", GPUTier: req.GPUTier, TTLSec: req.TTLSec}
}

func (m *mockRunner) ColabSessionURL(_ context.Context, session string) domain.ColabSessionURLResponseDTO {
	return domain.ColabSessionURLResponseDTO{OK: true, Session: session, URL: "https://colab.local/s/" + session}
}

func (m *mockRunner) ColabStop(_ context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO {
	return domain.ColabStopResponseDTO{OK: true, Scope: req.Scope, Stopped: []string{"fc-ckp-test"}, RemainingSessions: []domain.ColabSessionDTO{}}
}

func (m *mockRunner) VerifyArtifact(_ context.Context, req domain.VerifyRequestDTO) domain.VerifyResponseDTO {
	if m.verifyDelay > 0 {
		time.Sleep(m.verifyDelay)
	}
	return domain.VerifyResponseDTO{OK: true, Verifier: req.Verifier, Scope: req.Scope, ID: req.ID, Status: domain.ProofVerifiedEndToEnd, ErrorCode: domain.ErrCodeOK}
}

func (m *mockRunner) CompareCerts(_ context.Context, _ domain.CompareCertsRequestDTO) domain.CompareCertsResponseDTO {
	return domain.CompareCertsResponseDTO{Match: true, Status: "MATCH", Diffs: []domain.CertDiffDTO{}, RawOutput: "CERT_COMPARE: MATCH", ErrorCode: domain.ErrCodeOK}
}

func (m *mockRunner) ListCheckpoints(_ context.Context) (domain.CheckpointListDTO, error) {
	items := m.checkpoints
	if items == nil {
		items = []domain.CheckpointItemDTO{}
	}
	return domain.CheckpointListDTO{Checkpoints: items}, nil
}

func (m *mockRunner) DeleteCheckpoint(_ context.Context, id string) error {
	for i, c := range m.checkpoints {
		if c.ID == id {
			m.checkpoints = append(m.checkpoints[:i], m.checkpoints[i+1:]...)
			m.deletedIDs = append(m.deletedIDs, id)
			return nil
		}
	}
	return artifacts.ErrNotFound
}

type mockDiscovery struct{}

func (mockDiscovery) Discover(_ context.Context) domain.DiscoveryDTO {
	return domain.DiscoveryDTO{
		RepoRoot:     "/repo",
		WSLAvailable: true,
		GoAvailable:  true,
		WSLGoPath:    "/usr/local/go/bin/go",
		Engines: domain.EnginesDiscoveryDTO{
			CPU:   domain.EngineDiscoveryDTO{Name: "cpu", Present: true, Binaries: []domain.BinaryInfoDTO{}},
			GPU:   domain.EngineDiscoveryDTO{Name: "gpu", Present: true, Binaries: []domain.BinaryInfoDTO{}},
			Colab: domain.EngineDiscoveryDTO{Name: "colab", Present: true, Binaries: []domain.BinaryInfoDTO{}},
		},
	}
}

type mockScheduler struct {
	jobs         map[string]domain.JobDTO
	queueFull    bool
	shuttingDown bool
}

func newMockScheduler() *mockScheduler {
	return &mockScheduler{jobs: map[string]domain.JobDTO{}}
}

func (m *mockScheduler) SubmitCompute(req domain.CreateJobRequestDTO) (domain.JobDTO, error) {
	if m.shuttingDown {
		return domain.JobDTO{}, scheduler.ErrShuttingDown
	}
	if m.queueFull {
		return domain.JobDTO{}, scheduler.ErrQueueFull
	}
	n, _ := domain.ParseIndex(req.N)
	j := domain.JobDTO{JobID: "job_mock_1", JobKind: domain.JobKindCompute, N: n, Status: domain.JobStatusQueued, Targets: []domain.TargetResultDTO{}}
	m.jobs[j.JobID] = j
	return j, nil
}

func (m *mockScheduler) SubmitBuild(target string) (domain.JobDTO, error) {
	if m.shuttingDown {
		return domain.JobDTO{}, scheduler.ErrShuttingDown
	}
	if m.queueFull {
		return domain.JobDTO{}, scheduler.ErrQueueFull
	}
	j := domain.JobDTO{JobID: "bld_mock_1", JobKind: domain.JobKindBuild, Status: domain.JobStatusQueued, Targets: []domain.TargetResultDTO{{TargetID: "build:" + target}}}
	m.jobs[j.JobID] = j
	return j, nil
}

func (m *mockScheduler) List(_ string, _ int) []domain.JobDTO {
	out := make([]domain.JobDTO, 0, len(m.jobs))
	for id := range m.jobs {
		out = append(out, m.jobs[id])
	}
	return out
}

func (m *mockScheduler) Get(id string) (domain.JobDTO, error) {
	j, ok := m.jobs[id]
	if !ok {
		return domain.JobDTO{}, scheduler.ErrJobNotFound
	}
	return j, nil
}

func (m *mockScheduler) Cancel(id string) (domain.JobDTO, error) {
	j, ok := m.jobs[id]
	if !ok {
		return domain.JobDTO{}, scheduler.ErrJobNotFound
	}
	if j.Status == domain.JobStatusCompleted {
		return domain.JobDTO{}, scheduler.ErrJobNotCancelable
	}
	j.Status = domain.JobStatusCanceled
	m.jobs[id] = j
	return j, nil
}

func newTestServer(t *testing.T) (*api.Server, *artifacts.Manager, *store.HistoryStore, *mockScheduler, *api.SSEHub) {
	t.Helper()
	tmp := t.TempDir()
	art, err := artifacts.Open(tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = art.Close() })

	st, err := store.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sched := newMockScheduler()
	hub := api.NewSSEHub()
	hub.SetHeartbeatInterval(40 * time.Millisecond)

	srv, err := api.NewServer(api.Config{
		Version:      "test-1.0",
		Token:        "test-secret-token-256",
		ExpectedPort: "8787",
		Runner:       &mockRunner{},
		Scheduler:    sched,
		Discovery:    mockDiscovery{},
		Artifacts:    art,
		Store:        st,
		SSE:          hub,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv, art, st, sched, hub
}

func doReq(srv *api.Server, method, path, body string, withToken bool, extraHeaders map[string]string) *httptest.ResponseRecorder {
	var rBody io.Reader
	if body != "" {
		rBody = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, rBody)
	req.Host = "127.0.0.1:8787"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if withToken {
		req.Header.Set(api.TokenHeaderName, srv.Token())
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestSecurityMiddlewares(t *testing.T) {
	t.Parallel()
	srv, _, _, _, _ := newTestServer(t)

	// Health requires no token and sets strict CSP + companion headers.
	rec := doReq(srv, http.MethodGet, "/api/v1/health", "", false, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/health = %d, want 200", rec.Code)
	}
	for _, hdr := range []string{
		"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options",
		"Referrer-Policy", "Cross-Origin-Resource-Policy", "Cross-Origin-Opener-Policy", "Permissions-Policy",
	} {
		if rec.Header().Get(hdr) == "" {
			t.Errorf("missing security header %s", hdr)
		}
	}
	if !strings.Contains(rec.Body.String(), `"uptime_ms":"`) {
		t.Errorf("health uptime_ms must be JSON string: %s", rec.Body.String())
	}

	// DNS rebinding Host rejection.
	badHostReq := httptest.NewRequest(http.MethodGet, "http://evil.com:8787/api/v1/health", http.NoBody)
	badHostReq.Host = "evil.com:8787"
	recHost := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recHost, badHostReq)
	if recHost.Code != http.StatusForbidden {
		t.Errorf("evil Host expected 403, got %d", recHost.Code)
	}

	// Wrong port Host rejection.
	wrongPortReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/v1/health", http.NoBody)
	wrongPortReq.Host = "127.0.0.1:9999"
	recPort := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recPort, wrongPortReq)
	if recPort.Code != http.StatusForbidden {
		t.Errorf("wrong port expected 403, got %d", recPort.Code)
	}

	// Protected routes require X-Cockpit-Token (403 Forbidden when absent/invalid).
	for _, ep := range []string{"/api/v1/discovery", "/api/v1/doctor", "/api/v1/jobs", "/api/v1/colab/status", "/api/v1/artifacts", "/api/v1/history", "/api/v1/events"} {
		r := doReq(srv, http.MethodGet, ep, "", false, nil)
		if r.Code != http.StatusForbidden {
			t.Errorf("GET %s without token = %d, want 403", ep, r.Code)
		}
	}

	// Cross-origin POST rejected (Sec-Fetch-Site and Origin).
	rCross := doReq(srv, http.MethodPost, "/api/v1/plan", `{"n":"10"}`, true, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rCross.Code != http.StatusForbidden {
		t.Errorf("cross-site POST expected 403, got %d", rCross.Code)
	}
	rBadOrigin := doReq(srv, http.MethodPost, "/api/v1/plan", `{"n":"10"}`, true, map[string]string{"Origin": "http://evil.example"})
	if rBadOrigin.Code != http.StatusForbidden {
		t.Errorf("foreign Origin expected 403, got %d", rBadOrigin.Code)
	}

	// DisallowUnknownFields rejects unknown JSON fields.
	rUnknown := doReq(srv, http.MethodPost, "/api/v1/plan", `{"n":"10","bogus_field":true}`, true, nil)
	if rUnknown.Code != http.StatusBadRequest {
		t.Errorf("unknown JSON field expected 400, got %d", rUnknown.Code)
	}

	// GET / serves UI with injected token meta.
	rUI := doReq(srv, http.MethodGet, "/", "", false, nil)
	if rUI.Code != http.StatusOK || !strings.Contains(rUI.Body.String(), srv.Token()) {
		t.Errorf("GET / failed: code=%d", rUI.Code)
	}
}

func TestAllRestEndpointsAndGuards(t *testing.T) {
	t.Parallel()
	srv, art, st, sched, _ := newTestServer(t)

	if err := art.WriteCert("c1.cert.json", []byte(`{"cert_version":"1.1","n":94}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.Record(domain.JobDTO{JobID: "hist_1", JobKind: domain.JobKindCompute, N: 94, Status: domain.JobStatusCompleted}); err != nil {
		t.Fatal(err)
	}

	// Discovery, Doctor, Colab status.
	if r := doReq(srv, http.MethodGet, "/api/v1/discovery", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("discovery = %d", r.Code)
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/doctor", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("doctor = %d", r.Code)
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/colab/status", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("colab status = %d", r.Code)
	}

	// Build allowlist (8 targets; retired cpu-gmp rejected with 400).
	if r := doReq(srv, http.MethodPost, "/api/v1/build/cpu-win", "", true, nil); r.Code != http.StatusAccepted {
		t.Errorf("build cpu-win = %d, want 202", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/build/cpu-gmp", "", true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("build retired cpu-gmp = %d, want 400", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/build/not-allowed", "", true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("build not-allowed = %d, want 400", r.Code)
	}

	// Plan always HTTP 200 even when GPU infeasible.
	if r := doReq(srv, http.MethodPost, "/api/v1/plan", `{"n":"100000"}`, true, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"n":"100000"`) {
		t.Errorf("plan = %d body=%s", r.Code, r.Body.String())
	}

	// Create job: reject Colab without consent (400), reject T4 without burn_rate (400), accept valid CPU job (202).
	if r := doReq(srv, http.MethodPost, "/api/v1/jobs", `{"n":"100","targets":[{"target_id":"colab:gpu","gpu_tier":"L4"}]}`, true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("unconfirmed colab job = %d, want 400", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/jobs", `{"n":"100","targets":[{"target_id":"colab:gpu","gpu_tier":"T4","confirm_spend_cu":true}]}`, true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("T4 without burn_rate = %d, want 400", r.Code)
	}
	rCreate := doReq(srv, http.MethodPost, "/api/v1/jobs", `{"n":"100","targets":[{"target_id":"cpu:fibcalc"}]}`, true, nil)
	if rCreate.Code != http.StatusAccepted {
		t.Fatalf("create CPU job = %d body=%s", rCreate.Code, rCreate.Body.String())
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/jobs?kind=compute&limit=10", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("list jobs = %d", r.Code)
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/jobs/job_mock_1", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("get job = %d", r.Code)
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/jobs/missing", "", true, nil); r.Code != http.StatusNotFound {
		t.Errorf("get missing job = %d, want 404", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/jobs/job_mock_1/cancel", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("cancel job = %d", r.Code)
	}

	// Queue full returns 429.
	sched.queueFull = true
	if r := doReq(srv, http.MethodPost, "/api/v1/jobs", `{"n":"10","targets":[{"target_id":"cpu:fibcalc"}]}`, true, nil); r.Code != http.StatusTooManyRequests {
		t.Errorf("queue full = %d, want 429", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/build/cpu-win", "", true, nil); r.Code != http.StatusTooManyRequests {
		t.Errorf("build queue full = %d, want 429", r.Code)
	}
	sched.queueFull = false

	// Colab sessions up/url/stop.
	if r := doReq(srv, http.MethodPost, "/api/v1/colab/sessions/up", `{"gpu_tier":"L4","ttl_sec":600,"max_cu":5,"confirm_spend_cu":false}`, true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("session up without consent = %d, want 400", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/colab/sessions/up", `{"gpu_tier":"L4","ttl_sec":600,"max_cu":5,"confirm_spend_cu":true}`, true, nil); r.Code != http.StatusOK {
		t.Errorf("session up valid = %d", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/colab/sessions/url", `{"session":"fc-ckp-test"}`, true, nil); r.Code != http.StatusOK {
		t.Errorf("session url = %d", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/colab/stop", `{"scope":"orphans"}`, true, nil); r.Code != http.StatusOK {
		t.Errorf("colab stop orphans = %d", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/colab/stop", `{"scope":"bad"}`, true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("colab stop bad scope = %d, want 400", r.Code)
	}

	// Verify & compare certs.
	if r := doReq(srv, http.MethodPost, "/api/v1/verify", `{"scope":"certs","id":"c1.cert.json","verifier":"fibtitan"}`, true, nil); r.Code != http.StatusOK {
		t.Errorf("verify = %d body=%s", r.Code, r.Body.String())
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/verify", `{"scope":"certs","id":"../bad","verifier":"fibtitan"}`, true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("verify bad id = %d, want 400", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/compare-certs", `{"left_scope":"certs","left_id":"c1.cert.json","right_scope":"certs","right_id":"c1.cert.json"}`, true, nil); r.Code != http.StatusOK {
		t.Errorf("compare-certs = %d", r.Code)
	}

	// Artifacts list, single-use ticket download (without header token on download!).
	if r := doReq(srv, http.MethodGet, "/api/v1/artifacts", "", true, nil); r.Code != http.StatusOK {
		t.Errorf("list artifacts = %d", r.Code)
	}
	rTk := doReq(srv, http.MethodPost, "/api/v1/artifacts/certs/c1.cert.json/ticket", "", true, nil)
	if rTk.Code != http.StatusOK {
		t.Fatalf("issue ticket = %d body=%s", rTk.Code, rTk.Body.String())
	}
	var tk domain.DownloadTicketDTO
	if err := json.Unmarshal(rTk.Body.Bytes(), &tk); err != nil {
		t.Fatal(err)
	}
	rDL := doReq(srv, http.MethodGet, tk.DownloadURL, "", false, nil)
	if rDL.Code != http.StatusOK || !strings.Contains(rDL.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download artifact = %d cd=%q", rDL.Code, rDL.Header().Get("Content-Disposition"))
	}
	// Replay of single-use ticket fails with 401.
	if rReplay := doReq(srv, http.MethodGet, tk.DownloadURL, "", false, nil); rReplay.Code != http.StatusUnauthorized {
		t.Errorf("replayed ticket = %d, want 401", rReplay.Code)
	}

	// History JSON and CSV.
	if r := doReq(srv, http.MethodGet, "/api/v1/history?min_n=0&max_n=1000&limit=10", "", true, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"hist_1"`) {
		t.Errorf("history json = %d body=%s", r.Code, r.Body.String())
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/history?format=csv", "", true, nil); r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Type"), "text/csv") {
		t.Errorf("history csv = %d ct=%q", r.Code, r.Header().Get("Content-Type"))
	}
	if r := doReq(srv, http.MethodGet, "/api/v1/history?min_n=bad", "", true, nil); r.Code != http.StatusBadRequest {
		t.Errorf("history bad min_n = %d, want 400", r.Code)
	}
}

func TestSSEStreamingHeartbeatAndLastEventID(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	art, _ := artifacts.Open(tmp, "")
	t.Cleanup(func() { _ = art.Close() })
	hub := api.NewSSEHub()
	hub.SetHeartbeatInterval(30 * time.Millisecond)

	srv, err := api.NewServer(api.Config{
		Token:     "sse-token",
		Runner:    &mockRunner{},
		Scheduler: newMockScheduler(),
		Artifacts: art,
		SSE:       hub,
	})
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Pre-publish an event so replay via Last-Event-ID can be verified.
	hub.PublishJob(domain.JobDTO{JobID: "j_before", JobKind: domain.JobKindCompute, Status: domain.JobStatusQueued})
	hub.PublishProgress(domain.TargetProgressDTO{JobID: "j_before", TargetID: domain.TargetGPUCUDA, Phase: "ntt", Step: 1, Total: 4, Percent: 25, ElapsedMS: 5})
	hub.PublishLog(domain.TargetLogDTO{JobID: "j_before", TargetID: domain.TargetGPUCUDA, Stream: "stderr", Line: "hello"})

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(api.TokenHeaderName, "sse-token")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Last-Event-ID", "1")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		hub.PublishColabStatus(domain.ColabStatusDTO{OK: true, UsageBalanceCU: 9.5, MissingScopes: []string{}, Sessions: []domain.ColabSessionDTO{}, Orphans: []domain.ColabSessionDTO{}})
	}()

	var buf bytes.Buffer
	sc := bufio.NewScanner(resp.Body)
	seenSnapshot, seenReplay, seenPing, seenLive := false, false, false, false
	for sc.Scan() {
		line := sc.Text()
		buf.WriteString(line + "\n")
		if line == "event: snapshot" {
			seenSnapshot = true
		}
		if line == "event: target.progress" {
			seenReplay = true
		}
		if line == ": ping" {
			seenPing = true
		}
		if line == "event: colab.status" {
			seenLive = true
		}
		if seenSnapshot && seenReplay && seenPing && seenLive {
			cancel()
			break
		}
	}
	if !seenSnapshot || !seenReplay || !seenPing || !seenLive {
		t.Fatalf("SSE missing expected events (snap=%v replay=%v ping=%v live=%v):\n%s", seenSnapshot, seenReplay, seenPing, seenLive, buf.String())
	}

	// Verify Runner error path on Plan returns 400.
	srvErr, _ := api.NewServer(api.Config{
		Token:  "t",
		Runner: &mockRunner{planErr: errors.New("bad index")},
	})
	rErr := doReq(srvErr, http.MethodPost, "/api/v1/plan", `{"n":"10"}`, true, nil)
	if rErr.Code != http.StatusBadRequest {
		t.Errorf("plan error expected 400, got %d", rErr.Code)
	}
}

func TestAPINilDependenciesAndValidationErrors(t *testing.T) {
	t.Parallel()

	// Auto-generated token via GenerateToken and nil dependencies (503/404/empty).
	tok, err := api.GenerateToken()
	if err != nil || len(tok) != 64 {
		t.Fatalf("GenerateToken = (%q, %v)", tok, err)
	}
	srvNil, err := api.NewServer(api.Config{})
	if err != nil || len(srvNil.Token()) != 64 {
		t.Fatalf("NewServer defaults: err=%v tokLen=%d", err, len(srvNil.Token()))
	}

	for _, ep := range []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{http.MethodGet, "/api/v1/discovery", "", http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/build/cpu-win", "", http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/doctor", "", http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/plan", `{"n":"10"}`, http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/jobs", "", http.StatusOK},
		{http.MethodPost, "/api/v1/jobs", `{"n":"10","targets":[{"target_id":"cpu:fibcalc"}]}`, http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/jobs/j1", "", http.StatusNotFound},
		{http.MethodPost, "/api/v1/jobs/j1/cancel", "", http.StatusNotFound},
		{http.MethodGet, "/api/v1/colab/status", "", http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/colab/sessions/up", `{"gpu_tier":"L4","ttl_sec":60,"max_cu":5,"confirm_spend_cu":true}`, http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/colab/sessions/url", `{"session":"fc-ckp-1"}`, http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/colab/stop", `{"scope":"all"}`, http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/verify", `{"scope":"certs","id":"a.cert.json","verifier":"fibtitan"}`, http.StatusServiceUnavailable},
		{http.MethodPost, "/api/v1/compare-certs", `{"left_scope":"certs","left_id":"a.cert.json","right_scope":"certs","right_id":"b.cert.json"}`, http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/artifacts", "", http.StatusOK},
		{http.MethodPost, "/api/v1/artifacts/certs/a.cert.json/ticket", "", http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/artifacts/certs/a.cert.json?ticket=abc", "", http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/history", "", http.StatusOK},
	} {
		r := doReq(srvNil, ep.method, ep.path, ep.body, true, nil)
		if r.Code != ep.want {
			t.Errorf("nil deps %s %s = %d, want %d (body=%s)", ep.method, ep.path, r.Code, ep.want, r.Body.String())
		}
	}

	// Additional validation error branches on full test server.
	srv, _, _, sched, _ := newTestServer(t)
	sched.jobs["done_1"] = domain.JobDTO{JobID: "done_1", Status: domain.JobStatusCompleted}

	for _, ep := range []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{http.MethodPost, "/api/v1/plan", `{"n":"10"} {}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/jobs", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/jobs", `{"n":"93","sequence":"bogus","targets":[{"target_id":"cpu:fibcalc"}]}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/jobs", `{"n":"93","targets":[{"target_id":"cpu:fibcalc","cpu_algo":"fft"}]}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/jobs", `{"n":"93","targets":[{"target_id":"cpu:fibcalc","calibrate":true}]}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/jobs/missing/cancel", "", http.StatusNotFound},
		{http.MethodPost, "/api/v1/jobs/done_1/cancel", "", http.StatusConflict},
		{http.MethodPost, "/api/v1/colab/sessions/up", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/colab/sessions/url", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/colab/sessions/url", `{"session":"BAD"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/colab/stop", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/colab/stop", `{"scope":"single","session":"../bad"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/verify", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/verify", `{"scope":"bad","id":"a.json"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/verify", `{"scope":"certs","id":"a.json","merkle_root":"nothex"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/verify", `{"scope":"certs","id":"a.json","merkle_chunk":"3M"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/compare-certs", `{bad`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/compare-certs", `{"left_scope":"bad","left_id":"a","right_scope":"certs","right_id":"b"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/compare-certs", `{"left_scope":"certs","left_id":"../a","right_scope":"certs","right_id":"b"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/artifacts/bad/a.json/ticket", "", http.StatusBadRequest},
		{http.MethodPost, "/api/v1/artifacts/certs/missing.json/ticket", "", http.StatusNotFound},
		{http.MethodGet, "/api/v1/history?max_n=bad", "", http.StatusBadRequest},
	} {
		r := doReq(srv, ep.method, ep.path, ep.body, true, nil)
		if r.Code != ep.want {
			t.Errorf("validation %s %s = %d, want %d (body=%s)", ep.method, ep.path, r.Code, ep.want, r.Body.String())
		}
	}

	// Empty Host header rejected; bare loopback Host accepted when ExpectedPort unset.
	emptyHostReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", http.NoBody)
	emptyHostReq.Host = ""
	recEmpty := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEmpty, emptyHostReq)
	if recEmpty.Code != http.StatusForbidden {
		t.Errorf("empty Host expected 403, got %d", recEmpty.Code)
	}
	bareHostReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", http.NoBody)
	bareHostReq.Host = "[::1]"
	recBare := httptest.NewRecorder()
	srvNil.Handler().ServeHTTP(recBare, bareHostReq)
	if recBare.Code != http.StatusOK {
		t.Errorf("bare [::1] Host expected 200, got %d", recBare.Code)
	}
}

func TestJ5CheckpointsRoutesSSEThrottleAndClose(t *testing.T) {
	t.Parallel()

	// 1. Routes #21 (GET /api/v1/checkpoints) and #22 (DELETE /api/v1/checkpoints/{id}) + PROTO-04 guards.
	runner := &mockRunner{
		checkpoints: []domain.CheckpointItemDTO{
			{
				ID:            "ckpt_2026_01",
				N:             1_000_000_000_000,
				M:             500_000_000_000,
				Bitlen:        domain.EstimateBitlenExact(1_000_000_000_000),
				SizeBytes:     4096,
				CreatedAt:     "2026-12-28T12:00:00Z",
				Location:      domain.CheckpointLocationWSL2,
				SignedEd25519: true,
			},
		},
	}
	hub := api.NewSSEHub()
	srv, err := api.NewServer(api.Config{
		Version:      "test-j5",
		Token:        "tok-j5",
		ExpectedPort: "8787",
		Runner:       runner,
		SSE:          hub,
	})
	if err != nil {
		t.Fatal(err)
	}

	// GET requires token (403 without), returns 200 with token.
	rNoTok := doReq(srv, http.MethodGet, "/api/v1/checkpoints", "", false, nil)
	if rNoTok.Code != http.StatusForbidden {
		t.Fatalf("GET /api/v1/checkpoints without token = %d, want 403", rNoTok.Code)
	}
	rList := doReq(srv, http.MethodGet, "/api/v1/checkpoints", "", true, nil)
	if rList.Code != http.StatusOK || !strings.Contains(rList.Body.String(), `"ckpt_2026_01"`) {
		t.Fatalf("GET /api/v1/checkpoints = %d body=%s", rList.Code, rList.Body.String())
	}

	// DELETE PROTO-04 negative witnesses: invalid ID (400), cross-origin (403), missing (404), valid (204).
	rBadID := doReq(srv, http.MethodDelete, "/api/v1/checkpoints/.hidden", "", true, nil)
	if rBadID.Code != http.StatusBadRequest {
		t.Errorf("DELETE invalid id = %d, want 400", rBadID.Code)
	}
	rBadDot := doReq(srv, http.MethodDelete, "/api/v1/checkpoints/a..b", "", true, nil)
	if rBadDot.Code != http.StatusBadRequest {
		t.Errorf("DELETE traversal id = %d, want 400", rBadDot.Code)
	}
	rCross := doReq(srv, http.MethodDelete, "/api/v1/checkpoints/ckpt_2026_01", "", true, map[string]string{
		"Origin":         "http://evil.example",
		"Sec-Fetch-Site": "cross-site",
	})
	if rCross.Code != http.StatusForbidden {
		t.Errorf("DELETE cross-origin = %d, want 403", rCross.Code)
	}
	rMiss := doReq(srv, http.MethodDelete, "/api/v1/checkpoints/not_here", "", true, nil)
	if rMiss.Code != http.StatusNotFound {
		t.Errorf("DELETE missing = %d, want 404", rMiss.Code)
	}
	rDel := doReq(srv, http.MethodDelete, "/api/v1/checkpoints/ckpt_2026_01", "", true, nil)
	if rDel.Code != http.StatusNoContent {
		t.Fatalf("DELETE valid = %d, want 204 (body=%s)", rDel.Code, rDel.Body.String())
	}

	// Nil runner guards on checkpoint routes.
	srvNil, _ := api.NewServer(api.Config{Token: "tok-nil"})
	if rNilGet := doReq(srvNil, http.MethodGet, "/api/v1/checkpoints", "", true, nil); rNilGet.Code != http.StatusOK {
		t.Errorf("nil runner GET checkpoints = %d, want 200", rNilGet.Code)
	}
	if rNilDel := doReq(srvNil, http.MethodDelete, "/api/v1/checkpoints/ckpt_1", "", true, nil); rNilDel.Code != http.StatusServiceUnavailable {
		t.Errorf("nil runner DELETE checkpoint = %d, want 503", rNilDel.Code)
	}

	// 2. SSE progress throttling >= 200 ms: burst of 100 events in 50 ms collapses to 1 initial + 1 phase change + 1 terminal.
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	hub.SetClock(func() time.Time { return now })
	hub.SetProgressThrottle(200 * time.Millisecond)

	for step := uint64(1); step <= 98; step++ {
		now = now.Add(500 * time.Microsecond)
		hub.PublishProgress(domain.TargetProgressDTO{
			JobID: "j_burst", TargetID: domain.TargetCPUFibCalc,
			Phase: "doubling", Step: step, Total: 100, Percent: float64(step),
		})
	}
	hub.PublishProgress(domain.TargetProgressDTO{
		JobID: "j_burst", TargetID: domain.TargetCPUFibCalc,
		Phase: "cert", Step: 1, Total: 1, Percent: 100,
	})
	now = now.Add(250 * time.Millisecond)
	hub.PublishProgress(domain.TargetProgressDTO{
		JobID: "j_burst", TargetID: domain.TargetGPUInproc,
		Phase: "inproc_doubling", Step: 5, Total: 10, Percent: 50,
	})
	hub.PublishProgress(domain.TargetProgressDTO{
		JobID: "j_burst", TargetID: domain.TargetGPUInproc,
		Phase: "inproc_doubling", Step: 10, Total: 10, Percent: 100,
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", http.NoBody)
	req.Header.Set(api.TokenHeaderName, srv.Token())
	req.Header.Set("Last-Event-ID", "1")
	req.Host = "127.0.0.1:8787"

	recSSE := httptest.NewRecorder()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		srv.Handler().ServeHTTP(recSSE, req)
	}()

	time.Sleep(40 * time.Millisecond)
	closeStart := time.Now()
	hub.Close()
	hub.Close()
	select {
	case <-sseDone:
		if time.Since(closeStart) > 500*time.Millisecond {
			t.Errorf("SSEHub.Close took too long: %v", time.Since(closeStart))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SSEHub.Close did not unblock open SSE stream")
	}

	progressFrames := strings.Count(recSSE.Body.String(), "event: target.progress")
	if progressFrames != 3 {
		t.Errorf("expected 3 replayed throttled progress events (4 total from 101 calls), got %d:\n%s", progressFrames, recSSE.Body.String())
	}
}

func TestAudit36SecurityValidationTimeoutsAndMonotonicSSE(t *testing.T) {
	t.Parallel()
	srv, art, _, sched, _ := newTestServer(t)
	if err := art.WriteCert("t1.cert.json", []byte(`{"cert_version":"1.1","n":10}`)); err != nil {
		t.Fatal(err)
	}

	// #4: Strict Host allowlist rejects missing port when ExpectedPort=8787 and malformed bracketed hosts.
	for _, badHost := range []string{"127.0.0.1", "localhost", "[::1]", "[127.0.0.1]", "[localhost]", "::1", "[127.0.0.1]:8787", "127.0.0.1:0", " 127.0.0.1:8787"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/health", http.NoBody)
		req.Host = badHost
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("#4 Host=%q returned %d, want 403", badHost, rec.Code)
		}
	}
	okIPv6 := httptest.NewRequest(http.MethodGet, "http://[::1]:8787/api/v1/health", http.NoBody)
	okIPv6.Host = "[::1]:8787"
	recIPv6 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recIPv6, okIPv6)
	if recIPv6.Code != http.StatusOK {
		t.Errorf("#4 Host=[::1]:8787 returned %d, want 200", recIPv6.Code)
	}

	// #5: Strict Origin rejects path, query, fragment, and userinfo.
	for _, badOrigin := range []string{
		"http://127.0.0.1:8787/evil",
		"http://127.0.0.1:8787?x=1",
		"http://127.0.0.1:8787#frag",
		"http://user@127.0.0.1:8787",
	} {
		r := doReq(srv, http.MethodPost, "/api/v1/plan", `{"n":"10"}`, true, map[string]string{"Origin": badOrigin})
		if r.Code != http.StatusForbidden {
			t.Errorf("#5 Origin=%q returned %d, want 403", badOrigin, r.Code)
		}
	}

	// #11: POST /api/v1/verify validates verifier, challenge_primes, and verify_merkle_chunk combos (400).
	for _, body := range []string{
		`{"scope":"certs","id":"t1.cert.json","verifier":"bogus"}`,
		`{"scope":"certs","id":"t1.cert.json","verifier":"fibtitan","challenge_primes":-5}`,
		`{"scope":"certs","id":"t1.cert.json","verifier":"fibtitan","challenge_primes":999}`,
		`{"scope":"certs","id":"t1.cert.json","verifier":"fibcalc","verify_merkle_chunk":"0"}`,
		`{"scope":"certs","id":"t1.cert.json","verifier":"fibtitan","merkle_chunk":"0","verify_merkle_chunk":"0"}`,
	} {
		if r := doReq(srv, http.MethodPost, "/api/v1/verify", body, true, nil); r.Code != http.StatusBadRequest {
			t.Errorf("#11 verify %s = %d, want 400", body, r.Code)
		}
	}

	// #12: HEAD on artifact download returns 405 WITHOUT consuming the single-use ticket; ticket cap -> 429.
	tkRec := doReq(srv, http.MethodPost, "/api/v1/artifacts/certs/t1.cert.json/ticket", "", true, nil)
	if tkRec.Code != http.StatusOK {
		t.Fatalf("issue ticket = %d", tkRec.Code)
	}
	var tk domain.DownloadTicketDTO
	if err := json.Unmarshal(tkRec.Body.Bytes(), &tk); err != nil {
		t.Fatal(err)
	}
	if rHead := doReq(srv, http.MethodHead, tk.DownloadURL, "", true, nil); rHead.Code != http.StatusMethodNotAllowed {
		t.Errorf("#12 HEAD download = %d, want 405", rHead.Code)
	}
	if rGet := doReq(srv, http.MethodGet, tk.DownloadURL, "", false, nil); rGet.Code != http.StatusOK {
		t.Errorf("#12 GET after HEAD failed: %d (ticket was wrongly consumed by HEAD)", rGet.Code)
	}
	art.SetMaxTickets(1)
	if r1 := doReq(srv, http.MethodPost, "/api/v1/artifacts/certs/t1.cert.json/ticket", "", true, nil); r1.Code != http.StatusOK {
		t.Fatalf("ticket 1 = %d", r1.Code)
	}
	if r2 := doReq(srv, http.MethodPost, "/api/v1/artifacts/certs/t1.cert.json/ticket", "", true, nil); r2.Code != http.StatusTooManyRequests {
		t.Errorf("#12 ticket limit = %d, want 429", r2.Code)
	}

	// #14: ErrShuttingDown -> 503; unknown /api/v1/* -> 404 JSON; oversized body -> 413.
	sched.shuttingDown = true
	if r := doReq(srv, http.MethodPost, "/api/v1/jobs", `{"n":"10","targets":[{"target_id":"cpu:fibcalc"}]}`, true, nil); r.Code != http.StatusServiceUnavailable {
		t.Errorf("#14 shuttingDown createJob = %d, want 503", r.Code)
	}
	if r := doReq(srv, http.MethodPost, "/api/v1/build/cpu-win", "", true, nil); r.Code != http.StatusServiceUnavailable {
		t.Errorf("#14 shuttingDown build = %d, want 503", r.Code)
	}
	sched.shuttingDown = false

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r404 := doReq(srv, method, "/api/v1/does-not-exist", "", true, nil)
		if r404.Code != http.StatusNotFound || !strings.Contains(r404.Header().Get("Content-Type"), "application/json") || !strings.Contains(r404.Body.String(), `"ERR_NOT_FOUND"`) {
			t.Errorf("#14 %s unknown /api/v1 route = %d ct=%q body=%s", method, r404.Code, r404.Header().Get("Content-Type"), r404.Body.String())
		}
	}
	oversized := `{"n":"` + strings.Repeat("1", api.MaxRequestBodyBytes+64) + `"}`
	if r413 := doReq(srv, http.MethodPost, "/api/v1/plan", oversized, true, nil); r413.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("#14 body > 1 MiB = %d, want 413", r413.Code)
	}

	// #17: Invalid query parameters on /api/v1/jobs and /api/v1/history -> 400.
	for _, badPath := range []string{
		"/api/v1/jobs?kind=bogus",
		"/api/v1/jobs?limit=-5",
		"/api/v1/jobs?limit=abc",
		"/api/v1/jobs?limit=9999",
		"/api/v1/history?format=xml",
		"/api/v1/history?status=bogus",
		"/api/v1/history?limit=0",
		"/api/v1/history?limit=9999",
		"/api/v1/history?min_n=100&max_n=10",
	} {
		if r := doReq(srv, http.MethodGet, badPath, "", true, nil); r.Code != http.StatusBadRequest {
			t.Errorf("#17 GET %s = %d, want 400", badPath, r.Code)
		}
	}

	// #13: SSE reconnect with Last-Event-ID emits strictly monotonic event IDs (snapshot=1, replay=2, 3...).
	hub := api.NewSSEHub()
	srvSSE, err := api.NewServer(api.Config{Token: "sse-mono", SSE: hub})
	if err != nil {
		t.Fatal(err)
	}
	hub.PublishJob(domain.JobDTO{JobID: "j1", JobKind: domain.JobKindCompute, Status: domain.JobStatusQueued})
	hub.PublishJob(domain.JobDTO{JobID: "j2", JobKind: domain.JobKindCompute, Status: domain.JobStatusRunning})
	hub.PublishJob(domain.JobDTO{JobID: "j3", JobKind: domain.JobKindCompute, Status: domain.JobStatusCompleted})

	reqSSE := httptest.NewRequest(http.MethodGet, "/api/v1/events", http.NoBody)
	reqSSE.Host = "127.0.0.1"
	reqSSE.Header.Set(api.TokenHeaderName, "sse-mono")
	reqSSE.Header.Set("Last-Event-ID", "1")
	recSSE := httptest.NewRecorder()
	doneSSE := make(chan struct{})
	go func() {
		defer close(doneSSE)
		srvSSE.Handler().ServeHTTP(recSSE, reqSSE)
	}()
	time.Sleep(30 * time.Millisecond)
	hub.Close()
	<-doneSSE

	var ids []int
	for line := range strings.SplitSeq(recSSE.Body.String(), "\n") {
		if rawID, ok := strings.CutPrefix(line, "id: "); ok {
			var parsed int
			if _, scanErr := json.Marshal(rawID); scanErr == nil {
				for _, ch := range rawID {
					parsed = parsed*10 + int(ch-'0')
				}
				ids = append(ids, parsed)
			}
		}
	}
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Errorf("#13 expected strictly monotonic SSE IDs [1 2 3], got %v\nbody:\n%s", ids, recSSE.Body.String())
	}

	// #3: WriteTimeout disabled on long verify handler (real http.Server with 30ms WriteTimeout, 80ms verify).
	slowSrv, err := api.NewServer(api.Config{
		Token:  "slow-tok",
		Runner: &mockRunner{verifyDelay: 80 * time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	tsSlow := httptest.NewUnstartedServer(slowSrv.Handler())
	tsSlow.Config.WriteTimeout = 30 * time.Millisecond
	tsSlow.Start()
	t.Cleanup(tsSlow.Close)

	slowReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, tsSlow.URL+"/api/v1/verify", strings.NewReader(`{"scope":"certs","id":"t1.cert.json","verifier":"fibtitan"}`))
	if err != nil {
		t.Fatal(err)
	}
	slowReq.Header.Set(api.TokenHeaderName, "slow-tok")
	slowReq.Header.Set("Content-Type", "application/json")
	slowResp, err := http.DefaultClient.Do(slowReq)
	if err != nil {
		t.Fatalf("#3 slow verify aborted by WriteTimeout: %v", err)
	}
	_, _ = io.ReadAll(slowResp.Body)
	_ = slowResp.Body.Close()
	if slowResp.StatusCode != http.StatusOK {
		t.Fatalf("#3 slow verify status = %d, want 200", slowResp.StatusCode)
	}
}
