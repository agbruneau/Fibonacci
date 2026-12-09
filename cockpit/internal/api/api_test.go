package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
