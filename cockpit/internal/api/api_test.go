package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibcpugpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibpoly"
	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func apiReq(method, path, tok string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, body)
	req.Host = "127.0.0.1:8765"
	if tok != "" {
		req.Header.Set("X-Cockpit-Token", tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestFibcInspectUploadLimit413AndMultipartStream(t *testing.T) {
	srv := newTestServer(t, func(d *api.Deps) {
		d.Options.MaxUploadBytes = 256 // tiny limit for deterministic 413 test
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. Multipart upload exceeding MaxUploadBytes -> 413 ERR_UPLOAD_TOO_LARGE.
	var overBuf bytes.Buffer
	mwOver := multipart.NewWriter(&overBuf)
	fw, _ := mwOver.CreateFormFile("file", "big.fibc")
	_, _ = fw.Write(bytes.Repeat([]byte("A"), 1024))
	_ = mwOver.Close()

	reqOver := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/fibc/inspect", &overBuf)
	reqOver.Host = "127.0.0.1:8765"
	reqOver.Header.Set("X-Cockpit-Token", tok)
	reqOver.Header.Set("Content-Type", mwOver.FormDataContentType())
	recOver := httptest.NewRecorder()
	h.ServeHTTP(recOver, reqOver)
	if recOver.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized multipart upload status = %d, want 413 (body=%s)", recOver.Code, recOver.Body.String())
	}
	if !strings.Contains(recOver.Body.String(), string(config.ErrUploadTooLarge)) {
		t.Fatalf("expected ERR_UPLOAD_TOO_LARGE, got %s", recOver.Body.String())
	}

	// 2. Valid FIBC multipart upload (F(10) = 55) -> 200 OK.
	srvValid := newTestServer(t, func(d *api.Deps) {
		d.Options.MaxUploadBytes = 1 << 20
	})
	var frameBuf bytes.Buffer
	if err := fibc.EncodeFrame(&frameBuf, 10, big.NewInt(55)); err != nil {
		t.Fatalf("EncodeFrame failed: %v", err)
	}
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	part, _ := mw.CreateFormFile("file", "fib_10.fibc")
	_, _ = part.Write(frameBuf.Bytes())
	_ = mw.Close()

	reqValid := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/fibc/inspect?precision=7", &mpBuf)
	reqValid.Host = "127.0.0.1:8765"
	reqValid.Header.Set("X-Cockpit-Token", srvValid.Token())
	reqValid.Header.Set("Content-Type", mw.FormDataContentType())
	recValid := httptest.NewRecorder()
	srvValid.Handler().ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("valid multipart inspect status = %d, body=%s", recValid.Code, recValid.Body.String())
	}
	var inspectOut config.FibcInspectResponse
	if err := json.Unmarshal(recValid.Body.Bytes(), &inspectOut); err != nil {
		t.Fatalf("decode inspect response: %v", err)
	}
	if inspectOut.TotalFrames != 1 || len(inspectOut.Frames) != 1 || inspectOut.Frames[0].N != "10" {
		t.Fatalf("unexpected inspect response: %+v", inspectOut)
	}

	// 3. POST /api/v1/fibc/sci -> 200 OK < 5ms.
	sciBody := `{"bitlen":"6","top_limbs":["0x37"],"precision":7}`
	reqSci := apiReq(http.MethodPost, "/api/v1/fibc/sci", srvValid.Token(), strings.NewReader(sciBody))
	recSci := httptest.NewRecorder()
	srvValid.Handler().ServeHTTP(recSci, reqSci)
	if recSci.Code != http.StatusOK || !strings.Contains(recSci.Body.String(), `"5.500000e+01"`) {
		t.Fatalf("POST /api/v1/fibc/sci status=%d body=%s", recSci.Code, recSci.Body.String())
	}

	// 4. Path traversal attempt on /api/v1/fibc/exports/ -> rejected (404 / 403).
	reqTrav := apiReq(http.MethodGet, "/api/v1/fibc/exports/..%2F..%2FFibCPU%2Fgo.mod", srvValid.Token(), nil)
	recTrav := httptest.NewRecorder()
	srvValid.Handler().ServeHTTP(recTrav, reqTrav)
	if recTrav.Code != http.StatusNotFound && recTrav.Code != http.StatusForbidden {
		t.Fatalf("path traversal status = %d, want 404 or 403", recTrav.Code)
	}
}

func TestColabRejected403WhenDisabledAndStopAllAlwaysAllowed(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	stopAllExitCode := 0
	stopAllStdout := `{"stopped":["sess-1"],"remaining":[]}`
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(stopAllStdout))
			}
			if stopAllExitCode != 0 {
				return proc.ExecResult{ExitCode: stopAllExitCode}, io.ErrUnexpectedEOF
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	sched := scheduler.New(st, nil, 2)
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.Colab = colabSvc
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. POST /api/v1/runs with Colab target while colab_enabled=false -> 403 ERR_COLAB_DISABLED.
	runBody := `{"mode":"single","n":"1000","targets":["fibgpu:colab:cuda-ntt"],"format":"bin","fibgpu":{"colab":{"accelerator":"T4","confirmed_cu_optin":true}}}`
	recRun := httptest.NewRecorder()
	h.ServeHTTP(recRun, apiReq(http.MethodPost, "/api/v1/runs", tok, strings.NewReader(runBody)))
	if recRun.Code != http.StatusForbidden || !strings.Contains(recRun.Body.String(), string(config.ErrColabDisabled)) {
		t.Fatalf("Colab run when disabled: status=%d body=%s", recRun.Code, recRun.Body.String())
	}

	// 2. POST /api/v1/benchmarks with Colab target while colab_enabled=false -> 403 ERR_COLAB_DISABLED (Q12, AC-02).
	benchBody := `{"targets":["fibgpu:colab:cuda-ntt"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"A100","confirmed_cu_optin":true}}}`
	recBench := httptest.NewRecorder()
	h.ServeHTTP(recBench, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(benchBody)))
	if recBench.Code != http.StatusForbidden || !strings.Contains(recBench.Body.String(), string(config.ErrColabDisabled)) {
		t.Fatalf("Colab bench when disabled: status=%d body=%s", recBench.Code, recBench.Body.String())
	}

	// 3. GET /api/v1/colab/{doctor,status,usage} while colab_enabled=false -> 403 ERR_COLAB_DISABLED.
	for _, ep := range []string{"/api/v1/colab/doctor", "/api/v1/colab/status", "/api/v1/colab/usage"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, ep, tok, nil))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), string(config.ErrColabDisabled)) {
			t.Errorf("GET %s when disabled: status=%d body=%s", ep, rec.Code, rec.Body.String())
		}
	}

	// 4. POST /api/v1/colab/stop-all is ALWAYS permitted even when colab_enabled=false (AC-12).
	recStop := httptest.NewRecorder()
	h.ServeHTTP(recStop, apiReq(http.MethodPost, "/api/v1/colab/stop-all", tok, nil))
	if recStop.Code != http.StatusOK || !strings.Contains(recStop.Body.String(), `"sess-1"`) {
		t.Fatalf("stop-all when disabled: status=%d body=%s", recStop.Code, recStop.Body.String())
	}

	// 5. Partial stop-all (exit 4 with remaining sessions) -> 409 {stopped, remaining}.
	stopAllExitCode = 4
	stopAllStdout = `{"stopped":["sess-1"],"remaining":["orphan-2"]}`
	recStop409 := httptest.NewRecorder()
	h.ServeHTTP(recStop409, apiReq(http.MethodPost, "/api/v1/colab/stop-all", tok, nil))
	if recStop409.Code != http.StatusConflict || !strings.Contains(recStop409.Body.String(), `"orphan-2"`) {
		t.Fatalf("partial stop-all: status=%d body=%s, want 409 with remaining", recStop409.Code, recStop409.Body.String())
	}
}

func TestPostBuildsReturns409WhenLockBusy(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	disc := discovery.NewService(t.TempDir())
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.Discovery = disc
	})

	// Hold buildMu via an active build job.
	started := make(chan struct{})
	release := make(chan struct{})
	buildID, err := sched.SubmitBuild(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBuild},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(started)
			<-release
			return nil
		},
	)
	if err != nil {
		t.Fatalf("SubmitBuild: %v", err)
	}
	<-started

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/builds", srv.Token(), strings.NewReader(`{"targets":["fibcpu:fast"]}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), string(config.ErrLockBusy)) {
		t.Fatalf("concurrent POST /api/v1/builds status=%d body=%s, want 409 ERR_LOCK_BUSY", rec.Code, rec.Body.String())
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if job, ok := sched.GetJob(buildID); ok && config.IsTerminalJobState(job.State) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHistoryPaginationExportStorageAndConfigRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()
	files, err := fibcapi.NewFileStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = files.Close() }()

	// Seed 3 jobs and 1 export file.
	for i := 0; i < 3; i++ {
		ms := float64(10 + i)
		_ = st.SaveJob(config.JobRecord{
			ID:        store.NewUUIDv7(),
			Kind:      config.JobKindRun,
			State:     config.JobStateSucceeded,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
			Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{runner.FibCPUFast}, Format: "bin"},
			Results: []config.TargetExecutionResult{{
				TargetID:  runner.FibCPUFast,
				Status:    "succeeded",
				ComputeMS: &ms,
				WallMS:    ms + 2,
			}},
		})
	}
	if err := os.WriteFile(filepath.Join(files.ExportsDir(), "sample.fibc"), []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("write export: %v", err)
	}

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Files = files
		d.ConfigPath = filepath.Join(dataDir, "config.json")
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. Paginated history (limit=2 -> 2 items + next_cursor).
	recHist := httptest.NewRecorder()
	h.ServeHTTP(recHist, apiReq(http.MethodGet, "/api/v1/history?limit=2", tok, nil))
	if recHist.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/history status=%d body=%s", recHist.Code, recHist.Body.String())
	}
	var page store.HistoryPage
	if err := json.Unmarshal(recHist.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode history page: %v", err)
	}
	if len(page.Items) != 2 || page.Total != 3 || page.NextCursor == "" {
		t.Fatalf("unexpected history page: items=%d total=%d next=%q", len(page.Items), page.Total, page.NextCursor)
	}

	// 2. Export history CSV via single-use ticket.
	route := "/api/v1/history/export?format=csv"
	tBody, _ := json.Marshal(map[string]string{"route": route})
	recT := httptest.NewRecorder()
	h.ServeHTTP(recT, apiReq(http.MethodPost, "/api/v1/downloads/ticket", tok, bytes.NewReader(tBody)))
	var tResp struct {
		Ticket string `json:"ticket"`
	}
	_ = json.Unmarshal(recT.Body.Bytes(), &tResp)

	reqExp := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765"+route+"&ticket="+tResp.Ticket, nil)
	reqExp.Host = "127.0.0.1:8765"
	recExp := httptest.NewRecorder()
	h.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusOK || !strings.Contains(recExp.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("history export CSV: status=%d ct=%q body=%s", recExp.Code, recExp.Header().Get("Content-Type"), recExp.Body.String())
	}

	// 3. Config PUT + GET round-trip.
	recPut := httptest.NewRecorder()
	h.ServeHTTP(recPut, apiReq(http.MethodPut, "/api/v1/config", tok, strings.NewReader(`{"theme":"high-contrast","cpu_pool":4}`)))
	if recPut.Code != http.StatusOK || !strings.Contains(recPut.Body.String(), `"high-contrast"`) {
		t.Fatalf("PUT /api/v1/config status=%d body=%s", recPut.Code, recPut.Body.String())
	}

	// 4. Storage usage + purge exports.
	recPurge := httptest.NewRecorder()
	h.ServeHTTP(recPurge, apiReq(http.MethodPost, "/api/v1/storage/purge", tok, strings.NewReader(`{"scope":"exports"}`)))
	if recPurge.Code != http.StatusOK || !strings.Contains(recPurge.Body.String(), `"deleted_files":1`) {
		t.Fatalf("POST /api/v1/storage/purge status=%d body=%s", recPurge.Code, recPurge.Body.String())
	}
}

func TestEndToEndLocalDuelRunAndReport(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := api.NewSSEHub(64, time.Minute, 50*time.Millisecond)
	sched := scheduler.New(st, hub, 2)

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.SSEHub = hub
		d.TargetExecutor = func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			ms := 2.5
			return config.TargetExecutionResult{
				TargetID:  target,
				Status:    "succeeded",
				ComputeMS: &ms,
				WallMS:    4.0,
				SHA256:    strings.Repeat("f", 64),
			}
		}
	})
	h := srv.Handler()
	tok := srv.Token()

	// Submit duel N=1000 across fibcpu:fast and poly:go.
	runJSON := `{"mode":"single","n":"1000","targets":["fibcpu:fast","poly:go"],"format":"bin"}`
	recRun := httptest.NewRecorder()
	h.ServeHTTP(recRun, apiReq(http.MethodPost, "/api/v1/runs", tok, strings.NewReader(runJSON)))
	if recRun.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/runs status=%d body=%s", recRun.Code, recRun.Body.String())
	}
	var accepted struct {
		JobID     string `json:"job_id"`
		StreamURL string `json:"stream_url"`
	}
	if err := json.Unmarshal(recRun.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}

	// Wait for completion via GET /api/v1/jobs/{id}.
	deadline := time.Now().Add(3 * time.Second)
	var finalJob config.JobRecord
	for time.Now().Before(deadline) {
		recJob := httptest.NewRecorder()
		h.ServeHTTP(recJob, apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID, tok, nil))
		if recJob.Code == http.StatusOK {
			_ = json.Unmarshal(recJob.Body.Bytes(), &finalJob)
			if config.IsTerminalJobState(finalJob.State) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if finalJob.State != config.JobStateSucceeded || finalJob.Parity == nil || !finalJob.Parity.Unanimous {
		t.Fatalf("expected unanimous succeeded duel, got %+v", finalJob)
	}

	// Download Markdown report via GET /api/v1/jobs/{id}/report?format=md.
	recRep := httptest.NewRecorder()
	h.ServeHTTP(recRep, apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID+"/report?format=md", tok, nil))
	if recRep.Code != http.StatusOK || !strings.Contains(recRep.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("GET job report md: status=%d ct=%q", recRep.Code, recRep.Header().Get("Content-Type"))
	}
}

func TestGetBenchmarksAndByJobID(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	id1 := store.NewUUIDv7()
	time.Sleep(2 * time.Millisecond)
	id2 := store.NewUUIDv7()

	c1 := config.BenchmarkCampaignResult{
		JobID:     id1,
		CreatedAt: "2026-12-11T10:00:00Z",
		GitCommit: "1111111",
		Warmup:    1,
		Runs:      3,
	}
	c2 := config.BenchmarkCampaignResult{
		JobID:     id2,
		CreatedAt: "2026-12-11T11:00:00Z",
		GitCommit: "2222222",
		Warmup:    1,
		Runs:      5,
	}
	if err := st.SaveCampaign(c1); err != nil {
		t.Fatalf("SaveCampaign 1: %v", err)
	}
	if err := st.SaveCampaign(c2); err != nil {
		t.Fatalf("SaveCampaign 2: %v", err)
	}

	srv := newTestServer(t, func(d *api.Deps) { d.Store = st })
	h := srv.Handler()
	tok := srv.Token()

	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, apiReq(http.MethodGet, "/api/v1/benchmarks?limit=50", tok, nil))
	if recList.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/benchmarks status=%d body=%s", recList.Code, recList.Body.String())
	}
	var listResp struct {
		Campaigns []config.BenchmarkCampaignResult `json:"campaigns"`
		Total     int                              `json:"total"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode campaigns list: %v", err)
	}
	if listResp.Total != 2 || len(listResp.Campaigns) != 2 {
		t.Fatalf("expected 2 campaigns, got total=%d len=%d", listResp.Total, len(listResp.Campaigns))
	}
	if listResp.Campaigns[0].JobID != id2 || listResp.Campaigns[1].JobID != id1 {
		t.Fatalf("expected newest-first order [%s, %s], got [%s, %s]", id2, id1, listResp.Campaigns[0].JobID, listResp.Campaigns[1].JobID)
	}

	recOne := httptest.NewRecorder()
	h.ServeHTTP(recOne, apiReq(http.MethodGet, "/api/v1/benchmarks/"+id1, tok, nil))
	if recOne.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/benchmarks/%s status=%d body=%s", id1, recOne.Code, recOne.Body.String())
	}
	var got config.BenchmarkCampaignResult
	if err := json.Unmarshal(recOne.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode campaign: %v", err)
	}
	if got.JobID != id1 || got.GitCommit != "1111111" || got.CreatedAt != "2026-12-11T10:00:00Z" {
		t.Fatalf("unexpected campaign payload: %+v", got)
	}

	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, apiReq(http.MethodGet, "/api/v1/benchmarks/missing-job-id", tok, nil))
	if rec404.Code != http.StatusNotFound || !strings.Contains(rec404.Body.String(), string(config.ErrNotFound)) {
		t.Fatalf("GET missing benchmark status=%d body=%s, want 404 ERR_NOT_FOUND", rec404.Code, rec404.Body.String())
	}
}

type stubFibPolyRunner struct {
	benchCalls   atomic.Int32
	diffCalls    atomic.Int32
	echelleCalls atomic.Int32
	benchOut     any
	benchErr     error
	diffOut      any
	diffErr      error
	echelleOut   any
	echelleErr   error
}

func (s *stubFibPolyRunner) RunBench(ctx context.Context, jobID string, req api.FibPolyBenchRequest, sink scheduler.EventSink) (any, error) {
	s.benchCalls.Add(1)
	return s.benchOut, s.benchErr
}
func (s *stubFibPolyRunner) RunDifferentiel(ctx context.Context, jobID string, req api.FibPolyDifferentielRequest, sink scheduler.EventSink) (any, error) {
	s.diffCalls.Add(1)
	return s.diffOut, s.diffErr
}
func (s *stubFibPolyRunner) RunEchelle(ctx context.Context, jobID string, req api.FibPolyEchelleRequest, sink scheduler.EventSink) (any, error) {
	s.echelleCalls.Add(1)
	return s.echelleOut, s.echelleErr
}
func (s *stubFibPolyRunner) CleanRevisions(ctx context.Context) (string, error) {
	return "cleaned", nil
}

type stubIdentitiesRunner struct {
	calls atomic.Int32
	out   any
	err   error
}

func (s *stubIdentitiesRunner) RunCheck(ctx context.Context, jobID string, req api.IdentitiesCheckRequest, sink scheduler.EventSink) (any, error) {
	s.calls.Add(1)
	return s.out, s.err
}

type stubFibGPUVerifier struct {
	out any
	err error
}

func (s *stubFibGPUVerifier) VerifyFile(ctx context.Context, filePath string, parity, noFibCPU bool) (any, error) {
	return s.out, s.err
}

func TestExpertCompletedEmittedAndPersistedOnDifferentielExit3(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	files, err := fibcapi.NewFileStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = files.Close() }()
	if err := os.WriteFile(filepath.Join(files.ExportsDir(), "v.fibc"), []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("write export: %v", err)
	}

	hub := api.NewSSEHub(64, time.Minute, 50*time.Millisecond)
	sched := scheduler.New(st, hub, 2)

	polyStub := &stubFibPolyRunner{
		diffOut: fibpoly.DifferentielResult{
			ExitCode: 3,
			Status:   config.JobStateFailed,
			Report: fibpoly.DifferentielReport{
				TotalEntries: 12,
				TotalGaps:    1,
				Gaps: []fibpoly.DifferentielGap{{
					Dimension: "grammaire",
					Entry:     "--bad",
					Groups: []fibpoly.DifferentielGroup{
						{Targets: []string{"go"}},
						{Targets: []string{"rust"}},
					},
				}},
			},
		},
		diffErr: errors.New("exit status 3"),
		benchOut: fibpoly.BenchResult{
			ExitCode: 0,
			Status:   config.JobStateSucceeded,
			Report:   fibpoly.BenchReport{Mode: "standard", EffectiveRuns: 11},
		},
		echelleOut: fibpoly.EchelleResult{
			ExitCode: 0,
			Status:   config.JobStateSucceeded,
			Report:   fibpoly.EchelleReport{GlobalPass: true},
		},
	}
	idStub := &stubIdentitiesRunner{
		out: []map[string]any{{"identity": "cassini", "n": "10", "ok": true}},
	}
	verStub := &stubFibGPUVerifier{
		out: map[string]any{"verified": true, "n": "10"},
	}

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Files = files
		d.Scheduler = sched
		d.SSEHub = hub
		d.FibPolyRunner = polyStub
		d.IdentitiesRunner = idStub
		d.FibGPUVerifier = verStub
	})
	h := srv.Handler()
	tok := srv.Token()

	waitJob := func(jobID string) config.JobRecord {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, apiReq(http.MethodGet, "/api/v1/jobs/"+jobID, tok, nil))
			if rec.Code == http.StatusOK {
				var jr config.JobRecord
				if err := json.Unmarshal(rec.Body.Bytes(), &jr); err == nil && config.IsTerminalJobState(jr.State) {
					return jr
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for job %s", jobID)
		return config.JobRecord{}
	}

	submitAndGetID := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, path, tok, strings.NewReader(body)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			JobID string `json:"job_id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.JobID == "" {
			t.Fatalf("decode accepted %s: %v (%s)", path, err, rec.Body.String())
		}
		return out.JobID
	}

	// 1. differentiel exit 3 -> failed job STILL persists extra_kind="differentiel", extra_result, and emits expert.completed (NOT target.completed).
	diffID := submitAndGetID("/api/v1/fibpoly/differentiel", `{"langs":["go","rust"],"dimensions":["grammaire"]}`)
	diffJob := waitJob(diffID)
	if diffJob.State != config.JobStateFailed {
		t.Fatalf("differentiel exit 3 state = %q, want failed", diffJob.State)
	}
	if diffJob.ExtraKind != config.ExtraKindDifferentiel {
		t.Fatalf("differentiel ExtraKind = %q, want %q", diffJob.ExtraKind, config.ExtraKindDifferentiel)
	}
	if !strings.Contains(string(diffJob.ExtraResult), `"exit_code":3`) || !strings.Contains(string(diffJob.ExtraResult), `"total_gaps":1`) {
		t.Fatalf("differentiel ExtraResult missing exit 3 partial report: %s", string(diffJob.ExtraResult))
	}

	// Replay SSE events from seq 0 via Last-Event-ID: 0 (Wait: use Last-Event-ID: 1 to replay from ring buffer after seq 1).
	recSSE := httptest.NewRecorder()
	reqSSE := apiReq(http.MethodGet, "/api/v1/jobs/"+diffID+"/events", tok, nil)
	reqSSE.Header.Set("Last-Event-ID", "1")
	h.ServeHTTP(recSSE, reqSSE)
	sseBody := recSSE.Body.String()
	if !strings.Contains(sseBody, "event: expert.completed\n") {
		t.Fatalf("expected expert.completed SSE event on differentiel exit 3:\n%s", sseBody)
	}
	if strings.Contains(sseBody, "event: target.completed\n") {
		t.Fatalf("differentiel must NOT emit target.completed:\n%s", sseBody)
	}
	if !strings.Contains(sseBody, `"kind":"differentiel"`) || !strings.Contains(sseBody, `"status":"failed"`) {
		t.Fatalf("expert.completed payload missing kind/status:\n%s", sseBody)
	}

	// 2. fibpoly/bench -> extra_kind="fibpoly_bench".
	benchID := submitAndGetID("/api/v1/fibpoly/bench", `{"runs":5}`)
	benchJob := waitJob(benchID)
	if benchJob.ExtraKind != config.ExtraKindFibPolyBench || !strings.Contains(string(benchJob.ExtraResult), `"effective_runs":11`) {
		t.Fatalf("fibpoly/bench unexpected extra fields: kind=%q result=%s", benchJob.ExtraKind, string(benchJob.ExtraResult))
	}

	// 3. fibpoly/echelle -> extra_kind="echelle".
	echelleID := submitAndGetID("/api/v1/fibpoly/echelle", `{"langs":["go"],"scales":["1M"]}`)
	echelleJob := waitJob(echelleID)
	if echelleJob.ExtraKind != config.ExtraKindEchelle || !strings.Contains(string(echelleJob.ExtraResult), `"global_pass":true`) {
		t.Fatalf("fibpoly/echelle unexpected extra fields: kind=%q result=%s", echelleJob.ExtraKind, string(echelleJob.ExtraResult))
	}

	// 4. identities/check -> extra_kind="identities" wrapped in {"results": [...]}.
	idJobID := submitAndGetID("/api/v1/identities/check", `{"n":"10","identities":["cassini"],"targets":["fibcpu:fast"]}`)
	idJob := waitJob(idJobID)
	if idJob.ExtraKind != config.ExtraKindIdentities {
		t.Fatalf("identities ExtraKind = %q, want %q", idJob.ExtraKind, config.ExtraKindIdentities)
	}
	var idEnv struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(idJob.ExtraResult, &idEnv); err != nil || len(idEnv.Results) != 1 {
		t.Fatalf("identities ExtraResult must be {results:[...]} object, got %s (%v)", string(idJob.ExtraResult), err)
	}

	// 5. fibc/verify -> extra_kind="fibc_verify".
	verJobID := submitAndGetID("/api/v1/fibc/verify", `{"file_id":"v.fibc","source":"exports"}`)
	verJob := waitJob(verJobID)
	if verJob.ExtraKind != config.ExtraKindFibcVerify || !strings.Contains(string(verJob.ExtraResult), `"verified":true`) {
		t.Fatalf("fibc/verify unexpected extra fields: kind=%q result=%s", verJob.ExtraKind, string(verJob.ExtraResult))
	}
}

func TestPostBenchmarksAppliesEvaluateBenchmarkPreflight(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{FibGPUBin: "fibgpu.exe"})

	// 1. Static / mixed Colab fail-fast + K08 override_warnings (Discovery == nil).
	srv := newTestServer(t, func(d *api.Deps) {
		d.Config = &cfg
		d.Store = st
		d.Scheduler = sched
		d.Colab = colabSvc
		d.TargetExecutor = func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			return config.TargetExecutionResult{TargetID: target, Status: "succeeded"}
		}
	})
	h := srv.Handler()
	tok := srv.Token()

	// Mixed Colab with remote_build + cpu-flint -> 422 ERR_USAGE fail-fast.
	mixedBody := `{"targets":["fibgpu:colab:cpu-flint","fibgpu:colab:cuda-ntt"],"scales":["1000000"],"warmup":0,"runs":1,"fibgpu":{"colab":{"accelerator":"A100","remote_build":true,"confirmed_cu_optin":true}}}`
	recMixed := httptest.NewRecorder()
	h.ServeHTTP(recMixed, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(mixedBody)))
	if recMixed.Code != http.StatusUnprocessableEntity || !strings.Contains(recMixed.Body.String(), string(config.ErrUsage)) {
		t.Fatalf("mixed Colab incompatible option expected 422 ERR_USAGE, got status=%d body=%s", recMixed.Code, recMixed.Body.String())
	}

	// K08 poly:py at 100M without override_warnings -> 422 ERR_WARNING_CONFIRM_REQUIRED.
	k08Body := `{"targets":["poly:py"],"scales":["100000000"],"warmup":0,"runs":1}`
	recK08 := httptest.NewRecorder()
	h.ServeHTTP(recK08, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(k08Body)))
	if recK08.Code != http.StatusUnprocessableEntity || !strings.Contains(recK08.Body.String(), string(config.ErrWarningConfirmRequired)) {
		t.Fatalf("K08 poly:py 100M without override expected 422 ERR_WARNING_CONFIRM_REQUIRED, got status=%d body=%s", recK08.Code, recK08.Body.String())
	}

	// K08 poly:py at 100M WITH override_warnings=true -> 202 Accepted.
	k08Override := `{"targets":["poly:py"],"scales":["100000000"],"warmup":0,"runs":1,"override_warnings":true}`
	recK08OK := httptest.NewRecorder()
	h.ServeHTTP(recK08OK, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(k08Override)))
	if recK08OK.Code != http.StatusAccepted {
		t.Fatalf("K08 poly:py 100M with override expected 202, got status=%d body=%s", recK08OK.Code, recK08OK.Body.String())
	}

	// 2. With Discovery wired on empty repo -> missing local binary rejected with 422 ERR_BINARY_MISSING.
	disc := discovery.NewService(t.TempDir())
	disc.Refresh(context.Background())
	srvDisc := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.Discovery = disc
	})
	recMiss := httptest.NewRecorder()
	srvDisc.Handler().ServeHTTP(recMiss, apiReq(http.MethodPost, "/api/v1/benchmarks", srvDisc.Token(),
		strings.NewReader(`{"targets":["fibcpu:fast"],"scales":["1000000"],"warmup":0,"runs":1}`)))
	if recMiss.Code != http.StatusUnprocessableEntity || !strings.Contains(recMiss.Body.String(), string(config.ErrBinaryMissing)) {
		t.Fatalf("missing local binary in benchmark expected 422 ERR_BINARY_MISSING, got status=%d body=%s", recMiss.Code, recMiss.Body.String())
	}
}

func TestIdentitiesCheckRejectsColabTargetsBefore202(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	idStub := &stubIdentitiesRunner{}
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.IdentitiesRunner = idStub
	})
	h := srv.Handler()
	tok := srv.Token()

	for _, body := range []string{
		`{"n":"100","identities":["cassini"],"targets":["fibgpu:colab:cuda-ntt"]}`,
		`{"n":"100","identities":["cassini"],"targets":["not:a:target"]}`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/identities/check", tok, strings.NewReader(body)))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), string(config.ErrUsage)) {
			t.Fatalf("identities %s expected 422 ERR_USAGE, got status=%d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	if idStub.calls.Load() != 0 {
		t.Fatalf("invalid identities targets must be rejected before 202 (0 calls), got %d", idStub.calls.Load())
	}
}

func TestFibPolyEchelleValidatesBefore202(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	polyStub := &stubFibPolyRunner{}
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.FibPolyRunner = polyStub
	})
	h := srv.Handler()
	tok := srv.Token()

	for _, body := range []string{
		`{"langs":["cobol"],"scales":["1M"]}`,
		`{"langs":["go"],"scales":["999Z"]}`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/fibpoly/echelle", tok, strings.NewReader(body)))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), string(config.ErrUsage)) {
			t.Fatalf("echelle %s expected 422 ERR_USAGE, got status=%d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	if polyStub.echelleCalls.Load() != 0 {
		t.Fatalf("invalid echelle request must be rejected before 202 (0 calls), got %d", polyStub.echelleCalls.Load())
	}
}

func TestFibPolyDifferentielVerifiesGitCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.local")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("hi\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")

	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	polyStub := &stubFibPolyRunner{}
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.FibPolyRunner = polyStub
		d.Options.RepoRoot = repoDir
	})
	h := srv.Handler()
	tok := srv.Token()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/fibpoly/differentiel", tok,
		strings.NewReader(`{"langs":["go","rust"],"dimensions":["grammaire"],"revision":"nonexistent-ref-xyz-999"}`)))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), string(config.ErrUsage)) {
		t.Fatalf("nonexistent git revision expected 422 ERR_USAGE, got status=%d body=%s", rec.Code, rec.Body.String())
	}
	if polyStub.diffCalls.Load() != 0 {
		t.Fatalf("invalid git revision must be rejected before 202 (0 calls), got %d", polyStub.diffCalls.Load())
	}
}

type stubFibCPUGPUExpert struct {
	doctorCalls    atomic.Int32
	rangeCalls     atomic.Int32
	strideCalls    atomic.Int32
	streamCalls    atomic.Int32
	calibrateCalls atomic.Int32
	verifyCalls    atomic.Int32

	verifyOut any
	verifyErr error
	blockCh   <-chan struct{}
	enteredCh chan struct{}
}

func (s *stubFibCPUGPUExpert) Doctor(_ context.Context) (fibcpugpu.DoctorReport, error) {
	s.doctorCalls.Add(1)
	return fibcpugpu.DoctorReport{
		SchemaVersion: 1,
		Command:       "doctor",
		OK:            true,
		Host: fibcpugpu.DoctorHost{
			OS:             "windows",
			CPUCores:       24,
			MemoryMode100B: "ram",
		},
		Checks: []fibcpugpu.DoctorCheck{{ID: "cpu_worker", OK: true, Detail: "ok"}},
	}, nil
}

func (s *stubFibCPUGPUExpert) waitGate() {
	if s.enteredCh != nil {
		select {
		case s.enteredCh <- struct{}{}:
		default:
		}
	}
	if s.blockCh != nil {
		<-s.blockCh
	}
}

func (s *stubFibCPUGPUExpert) RunRange(_ context.Context, _ string, req fibcpugpu.RangeRequest, _ adapters.EventSink) (fibcpugpu.RangeReport, error) {
	s.rangeCalls.Add(1)
	s.waitGate()
	return fibcpugpu.RangeReport{
		SchemaVersion: 1,
		Command:       "range",
		Engine:        "cpu-l1tiled",
		MemoryMode:    "ram",
		Start:         req.Start,
		End:           req.End,
		Count:         "101",
		Digest:        &fibcpugpu.DigestSummary{XOR64: "333619808cff5251", Sum64: "b7eb922561bfad01", IndexedMixXOR64: "08f1cd11d953930b"},
	}, nil
}

func (s *stubFibCPUGPUExpert) RunStride(_ context.Context, _ string, req fibcpugpu.StrideRequest, _ adapters.EventSink) (fibcpugpu.RangeReport, error) {
	s.strideCalls.Add(1)
	s.waitGate()
	return fibcpugpu.RangeReport{
		SchemaVersion: 1,
		Command:       "stride",
		Engine:        "cpu-l1tiled",
		MemoryMode:    "ram",
		Start:         req.Start,
		End:           req.End,
		Step:          req.Step,
		Count:         "15",
		Digest:        &fibcpugpu.DigestSummary{XOR64: "1f4fd5945b70f992", Sum64: "a8c6583a35e87936", IndexedMixXOR64: "faebb807e0da4a4c"},
	}, nil
}

func (s *stubFibCPUGPUExpert) RunStream(_ context.Context, _ string, req fibcpugpu.StreamRequest, _ adapters.EventSink) (fibcpugpu.StreamReport, error) {
	s.streamCalls.Add(1)
	s.waitGate()
	return fibcpugpu.StreamReport{
		SchemaVersion: 1,
		Command:       "stream",
		Engine:        "cuda-stream",
		Start:         req.Start,
		End:           req.End,
		Count:         "1000000001",
		Digest:        &fibcpugpu.DigestSummary{XOR64: "3842418d9a953901", Sum64: "163988fb2b152357", IndexedMixXOR64: "a6f22a1ff7a18d24"},
	}, nil
}

func (s *stubFibCPUGPUExpert) RunCalibrate(_ context.Context, _ string, _ fibcpugpu.CalibrateRequest, _ adapters.EventSink) (fibcpugpu.CalibrateReport, error) {
	s.calibrateCalls.Add(1)
	s.waitGate()
	return fibcpugpu.CalibrateReport{
		SchemaVersion:   1,
		Command:         "bench",
		MemoryMode:      "ram",
		ABBATours:       3,
		ConfidenceScore: 0.91,
		Thresholds: &fibcpugpu.CalibrateThresholds{
			AutoCUDAMinN: "50000000",
			Toom3Limbs:   256,
			NTTLimbs24T:  8192,
		},
	}, nil
}

func (s *stubFibCPUGPUExpert) VerifyFile(_ context.Context, filePath string, parity, noFibCPU bool) (any, error) {
	s.verifyCalls.Add(1)
	if s.verifyOut != nil || s.verifyErr != nil {
		return s.verifyOut, s.verifyErr
	}
	return fibcpugpu.VerifyOutput{
		SchemaVersion:        1,
		Verifier:             "fibcpugpu",
		File:                 filePath,
		Format:               "FIBC-v1",
		FrameCount:           1,
		N:                    "94",
		Bitlen:               "65",
		NumLimbs:             "2",
		Verified:             true,
		ChallengePrimesCount: 8,
		VerifyMS:             1.5,
		CommandPreview:       "fibcpugpu.exe verify --json " + filePath,
	}, nil
}

func TestAPIFibCPUGPURoutesSecurity(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	fgStub := &stubFibCPUGPUExpert{}
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.FibCPUGPUExpert = fgStub
	})
	h := srv.Handler()
	tok := srv.Token()

	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/fibcpugpu/doctor", ""},
		{http.MethodPost, "/api/v1/fibcpugpu/range", `{"start":"0","end":"100","format":"digest"}`},
		{http.MethodPost, "/api/v1/fibcpugpu/stride", `{"start":"0","end":"100","step":"7","format":"digest"}`},
		{http.MethodPost, "/api/v1/fibcpugpu/stream", `{"start":"0","end":"1000000000","engine":"cuda","format":"digest"}`},
		{http.MethodPost, "/api/v1/fibcpugpu/calibrate", `{"engine":"auto"}`},
	}

	// 1. Missing token and ?token= query param must always return 403 ERR_FORBIDDEN.
	for _, rt := range routes {
		var rdrNoTok io.Reader
		if rt.body != "" {
			rdrNoTok = strings.NewReader(rt.body)
		}
		recNoTok := httptest.NewRecorder()
		h.ServeHTTP(recNoTok, apiReq(rt.method, rt.path, "", rdrNoTok))
		if recNoTok.Code != http.StatusForbidden {
			t.Errorf("%s %s without token = %d, want 403", rt.method, rt.path, recNoTok.Code)
		}

		var rdrQTok io.Reader
		if rt.body != "" {
			rdrQTok = strings.NewReader(rt.body)
		}
		recQTok := httptest.NewRecorder()
		h.ServeHTTP(recQTok, apiReq(rt.method, rt.path+"?token="+tok, tok, rdrQTok))
		if recQTok.Code != http.StatusForbidden {
			t.Errorf("%s %s with ?token= = %d, want 403", rt.method, rt.path, recQTok.Code)
		}
	}

	// 2. GET /api/v1/fibcpugpu/doctor with header token -> 200 OK.
	recDoc := httptest.NewRecorder()
	h.ServeHTTP(recDoc, apiReq(http.MethodGet, "/api/v1/fibcpugpu/doctor", tok, nil))
	if recDoc.Code != http.StatusOK || !strings.Contains(recDoc.Body.String(), `"memory_mode_100b":"ram"`) {
		t.Fatalf("doctor status=%d body=%s", recDoc.Code, recDoc.Body.String())
	}

	// 3. Invalid request -> 422 ERR_USAGE before 202.
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, apiReq(http.MethodPost, "/api/v1/fibcpugpu/range", tok, strings.NewReader(`{"start":"100","end":"10"}`)))
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), string(config.ErrUsage)) {
		t.Fatalf("inverted range status=%d body=%s", recBad.Code, recBad.Body.String())
	}

	// 4. All 4 POST routes accept with 202 {job_id, stream_url} and settle cleanly.
	for _, rt := range routes[1:] {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(rt.method, rt.path, tok, strings.NewReader(rt.body)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s status=%d body=%s, want 202", rt.path, rec.Code, rec.Body.String())
		}
		var acc struct {
			JobID     string `json:"job_id"`
			StreamURL string `json:"stream_url"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.JobID == "" {
			t.Fatalf("%s decode 202 failed: %v body=%s", rt.path, err, rec.Body.String())
		}
		job := waitAPIJobDone(t, h, tok, acc.JobID)
		if job.State != config.JobStateSucceeded {
			t.Fatalf("%s job state=%q, want succeeded", rt.path, job.State)
		}
	}
	if fgStub.doctorCalls.Load() != 1 || fgStub.rangeCalls.Load() != 1 ||
		fgStub.strideCalls.Load() != 1 || fgStub.streamCalls.Load() != 1 || fgStub.calibrateCalls.Load() != 1 {
		t.Fatalf("unexpected call counts: doc=%d range=%d stride=%d stream=%d cal=%d",
			fgStub.doctorCalls.Load(), fgStub.rangeCalls.Load(), fgStub.strideCalls.Load(),
			fgStub.streamCalls.Load(), fgStub.calibrateCalls.Load())
	}
}

func TestPostBuildsMultiStepExecutionAndStopOnFailure(t *testing.T) {
	runCase := func(t *testing.T, failStep1 bool) {
		t.Helper()
		st, err := store.OpenJSONL(t.TempDir())
		if err != nil {
			t.Fatalf("OpenJSONL: %v", err)
		}
		defer func() { _ = st.Close() }()

		hub := api.NewSSEHub(64, time.Minute, 50*time.Millisecond)
		sched := scheduler.New(st, hub, 2)
		defer func() { _ = sched.Shutdown(context.Background()) }()

		disc := discovery.NewServiceWithDeps(
			t.TempDir(),
			"windows",
			"amd64",
			func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
				return "", "", 0, nil
			},
			func(name string) (string, error) { return "", os.ErrNotExist },
		)

		var steps []proc.CommandSpec
		buildRunner := func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			steps = append(steps, spec)
			stepNum := len(steps)
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader("step log " + spec.Bin + "\n"))
			}
			if failStep1 && stepNum == 1 {
				return proc.ExecResult{ExitCode: 1, Duration: 12 * time.Millisecond}, errors.New("exit status 1")
			}
			dur := 15 * time.Millisecond
			if stepNum == 2 {
				dur = 25 * time.Millisecond
			}
			return proc.ExecResult{ExitCode: 0, Duration: dur}, nil
		}

		srv := newTestServer(t, func(d *api.Deps) {
			d.Store = st
			d.Scheduler = sched
			d.SSEHub = hub
			d.Discovery = disc
			d.BuildRunner = buildRunner
		})
		h := srv.Handler()
		tok := srv.Token()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/builds", tok, strings.NewReader(`{"targets":["fibcpugpu:cpu"]}`)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST /api/v1/builds status=%d body=%s", rec.Code, rec.Body.String())
		}
		var accepted struct {
			JobID string `json:"job_id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
			t.Fatalf("decode accepted: %v", err)
		}

		job := waitAPIJobDone(t, h, tok, accepted.JobID)
		if len(job.Results) != 1 {
			t.Fatalf("expected 1 target result, got %d", len(job.Results))
		}
		res := job.Results[0]
		if !strings.Contains(res.CommandPreview, " ; ") {
			t.Fatalf("expected multi-step command preview joined by ' ; ', got %q", res.CommandPreview)
		}

		// Replay SSE stream to assert exactly 1 target.started and 1 target.completed per target.
		recSSE := httptest.NewRecorder()
		reqSSE := apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID+"/events", tok, nil)
		reqSSE.Header.Set("Last-Event-ID", "1")
		h.ServeHTTP(recSSE, reqSSE)
		sseBody := recSSE.Body.String()
		if gotStarted := strings.Count(sseBody, "event: target.started\n"); gotStarted != 1 {
			t.Fatalf("expected exactly 1 target.started event, got %d:\n%s", gotStarted, sseBody)
		}
		if gotCompleted := strings.Count(sseBody, "event: target.completed\n"); gotCompleted != 1 {
			t.Fatalf("expected exactly 1 target.completed event, got %d:\n%s", gotCompleted, sseBody)
		}

		if failStep1 {
			if len(steps) != 1 {
				t.Fatalf("expected build to stop after step 1 failure, ran %d steps", len(steps))
			}
			if res.Status != "failed" || res.ExitCode != 1 || res.WallMS < 11.9 || res.WallMS > 12.1 {
				t.Fatalf("unexpected failed multi-step result: %+v", res)
			}
		} else {
			if len(steps) != 2 || steps[0].Bin != "powershell" || steps[1].Bin != "go" {
				t.Fatalf("expected [powershell, go] build steps, got %+v", steps)
			}
			if res.Status != "succeeded" || res.ExitCode != 0 || res.WallMS < 39.9 || res.WallMS > 40.1 {
				t.Fatalf("expected succeeded result with summed WallMS=40ms, got %+v", res)
			}
			if !strings.Contains(sseBody, "step log powershell") || !strings.Contains(sseBody, "step log go") {
				t.Fatalf("expected streamed logs from both build steps:\n%s", sseBody)
			}
		}
	}

	t.Run("success_two_steps", func(t *testing.T) { runCase(t, false) })
	t.Run("stop_on_step1_failure", func(t *testing.T) { runCase(t, true) })
}

func TestFibcContractsScopeAndVerifierSelection(t *testing.T) {
	repoDir := t.TempDir()
	contractsDir := filepath.Join(repoDir, "FibCPUGPU", "contracts")
	if err := os.MkdirAll(contractsDir, 0o700); err != nil {
		t.Fatalf("mkdir contracts: %v", err)
	}
	var fib94Buf bytes.Buffer
	f94, _ := new(big.Int).SetString("19740274219868223167", 10)
	if err := fibc.EncodeFrame(&fib94Buf, 94, f94); err != nil {
		t.Fatalf("EncodeFrame(94): %v", err)
	}
	if err := os.WriteFile(filepath.Join(contractsDir, "fib_94.fibc"), fib94Buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write fib_94.fibc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(contractsDir, "feature_map.md"), []byte("# map\n"), 0o600); err != nil {
		t.Fatalf("write feature_map.md: %v", err)
	}

	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	files, err := fibcapi.NewFileStore(dataDir, repoDir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = files.Close() }()

	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	fgStub := &stubFibCPUGPUExpert{}
	// Deliberately leave FibGPUVerifier == nil to prove verifier="fibcpugpu" does NOT require it.
	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Files = files
		d.Scheduler = sched
		d.FibCPUGPUExpert = fgStub
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. GET /api/v1/fibc/files exposes fibcpugpu_contracts and hides non-.fibc files.
	recFiles := httptest.NewRecorder()
	h.ServeHTTP(recFiles, apiReq(http.MethodGet, "/api/v1/fibc/files", tok, nil))
	if recFiles.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/fibc/files status=%d body=%s", recFiles.Code, recFiles.Body.String())
	}
	if !strings.Contains(recFiles.Body.String(), `"source":"fibcpugpu_contracts"`) ||
		!strings.Contains(recFiles.Body.String(), `"id":"fib_94.fibc"`) ||
		strings.Contains(recFiles.Body.String(), "feature_map.md") {
		t.Fatalf("unexpected GET /api/v1/fibc/files body: %s", recFiles.Body.String())
	}

	// 2. POST /api/v1/fibc/inspect supports source="fibcpugpu_contracts".
	recInsp := httptest.NewRecorder()
	h.ServeHTTP(recInsp, apiReq(http.MethodPost, "/api/v1/fibc/inspect", tok,
		strings.NewReader(`{"file_id":"fib_94.fibc","source":"fibcpugpu_contracts"}`)))
	if recInsp.Code != http.StatusOK || !strings.Contains(recInsp.Body.String(), `"n":"94"`) {
		t.Fatalf("POST /api/v1/fibc/inspect fibcpugpu_contracts status=%d body=%s", recInsp.Code, recInsp.Body.String())
	}

	// 3. POST /api/v1/fibc/verify with invalid verifier -> 422 ERR_USAGE.
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, apiReq(http.MethodPost, "/api/v1/fibc/verify", tok,
		strings.NewReader(`{"file_id":"fib_94.fibc","source":"fibcpugpu_contracts","verifier":"invalid"}`)))
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), string(config.ErrUsage)) {
		t.Fatalf("invalid verifier expected 422 ERR_USAGE, got status=%d body=%s", recBad.Code, recBad.Body.String())
	}

	// 4. Default verifier ("fibgpu") with FibGPUVerifier==nil -> 503 ERR_BINARY_MISSING.
	recNoGPU := httptest.NewRecorder()
	h.ServeHTTP(recNoGPU, apiReq(http.MethodPost, "/api/v1/fibc/verify", tok,
		strings.NewReader(`{"file_id":"fib_94.fibc","source":"fibcpugpu_contracts"}`)))
	if recNoGPU.Code != http.StatusServiceUnavailable || !strings.Contains(recNoGPU.Body.String(), string(config.ErrBinaryMissing)) {
		t.Fatalf("missing fibgpu verifier expected 503 ERR_BINARY_MISSING, got status=%d body=%s", recNoGPU.Code, recNoGPU.Body.String())
	}

	// 5. verifier="fibcpugpu" succeeds even when FibGPUVerifier==nil and routes to FibCPUGPUExpert.VerifyFile.
	recFG := httptest.NewRecorder()
	h.ServeHTTP(recFG, apiReq(http.MethodPost, "/api/v1/fibc/verify", tok,
		strings.NewReader(`{"file_id":"fib_94.fibc","source":"fibcpugpu_contracts","verifier":"fibcpugpu"}`)))
	if recFG.Code != http.StatusAccepted {
		t.Fatalf("fibcpugpu verify status=%d body=%s", recFG.Code, recFG.Body.String())
	}
	var acc struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(recFG.Body.Bytes(), &acc); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}
	job := waitAPIJobDone(t, h, tok, acc.JobID)
	if job.State != config.JobStateSucceeded || job.ExtraKind != config.ExtraKindFibcVerify {
		t.Fatalf("unexpected fibcpugpu verify job: state=%q extra_kind=%q", job.State, job.ExtraKind)
	}
	if !strings.Contains(string(job.ExtraResult), `"verifier":"fibcpugpu"`) || fgStub.verifyCalls.Load() != 1 {
		t.Fatalf("expected verifier=fibcpugpu in ExtraResult and 1 call, got calls=%d result=%s", fgStub.verifyCalls.Load(), string(job.ExtraResult))
	}
}

func TestFibCPUGPUHandlersPrefillExtraKindOnSubmission(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	cases := []struct {
		path          string
		body          string
		wantExtraKind string
	}{
		{"/api/v1/fibcpugpu/range", `{"start":"0","end":"100","format":"digest"}`, config.ExtraKindFibCPUGPURange},
		{"/api/v1/fibcpugpu/stride", `{"start":"0","end":"100","step":"7","format":"digest"}`, config.ExtraKindFibCPUGPUStride},
		{"/api/v1/fibcpugpu/stream", `{"start":"0","end":"1000","engine":"cpu","format":"digest"}`, config.ExtraKindFibCPUGPUStream},
		{"/api/v1/fibcpugpu/calibrate", `{"engine":"cpu"}`, config.ExtraKindFibCPUGPUCalibrate},
	}

	for _, tc := range cases {
		gate := make(chan struct{})
		entered := make(chan struct{}, 1)
		fgStub := &stubFibCPUGPUExpert{blockCh: gate, enteredCh: entered}
		srv := newTestServer(t, func(d *api.Deps) {
			d.Store = st
			d.Scheduler = sched
			d.FibCPUGPUExpert = fgStub
		})
		h := srv.Handler()
		tok := srv.Token()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, tc.path, tok, strings.NewReader(tc.body)))
		if rec.Code != http.StatusAccepted {
			close(gate)
			t.Fatalf("POST %s status=%d body=%s", tc.path, rec.Code, rec.Body.String())
		}
		var acc struct {
			JobID string `json:"job_id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil {
			close(gate)
			t.Fatalf("decode 202 %s: %v", tc.path, err)
		}

		// Wait until execution has entered the stub (still in-flight, before publishExpertResult).
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(gate)
			t.Fatalf("timed out waiting for %s job to start", tc.path)
		}

		recJob := httptest.NewRecorder()
		h.ServeHTTP(recJob, apiReq(http.MethodGet, "/api/v1/jobs/"+acc.JobID, tok, nil))
		if recJob.Code != http.StatusOK {
			close(gate)
			t.Fatalf("GET job %s status=%d", acc.JobID, recJob.Code)
		}
		var inFlight config.JobRecord
		if err := json.Unmarshal(recJob.Body.Bytes(), &inFlight); err != nil {
			close(gate)
			t.Fatalf("decode in-flight job: %v", err)
		}
		if inFlight.ExtraKind != tc.wantExtraKind {
			close(gate)
			t.Fatalf("%s in-flight ExtraKind = %q, want %q before completion", tc.path, inFlight.ExtraKind, tc.wantExtraKind)
		}

		close(gate)
		doneJob := waitAPIJobDone(t, h, tok, acc.JobID)
		if doneJob.State != config.JobStateSucceeded || doneJob.ExtraKind != tc.wantExtraKind {
			t.Fatalf("%s completed job state=%q extra_kind=%q", tc.path, doneJob.State, doneJob.ExtraKind)
		}
	}
}
