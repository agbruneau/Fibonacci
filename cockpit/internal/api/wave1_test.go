package api_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type captureIdentitiesRunner struct {
	mu   sync.Mutex
	reqs []api.IdentitiesCheckRequest
}

func (c *captureIdentitiesRunner) RunCheck(_ context.Context, _ string, req api.IdentitiesCheckRequest, _ scheduler.EventSink) (any, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	m := req.Multiplier
	if m == 0 {
		m = 2
	}
	return []map[string]any{
		{
			"identity":   "divisibility",
			"n":          req.N,
			"multiplier": m,
			"ok":         true,
		},
	}, nil
}

func waitAPIJobDone(t *testing.T, h http.Handler, tok, jobID string) config.JobRecord {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, "/api/v1/jobs/"+jobID, tok, nil))
		if rec.Code == http.StatusOK {
			var job config.JobRecord
			if err := json.Unmarshal(rec.Body.Bytes(), &job); err == nil && config.IsTerminalJobState(job.State) {
				return job
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s to finish", jobID)
	return config.JobRecord{}
}

func TestWave1RunPopulatesEnvProvenanceAndIndicatorsO1(t *testing.T) {
	t.Parallel()

	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	disc := discovery.NewServiceWithDeps(t.TempDir(), "linux", "amd64", nil, nil)
	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	execFn := func(_ context.Context, _ string, _ config.RunRequest, target runner.TargetID, _ scheduler.EventSink) config.TargetExecutionResult {
		cms := 2.5
		return config.TargetExecutionResult{
			TargetID:       target,
			Status:         config.JobStateSucceeded,
			CommandPreview: "mock " + string(target),
			ComputeMS:      &cms,
			WallMS:         6.0,
			Bitlen:         "694241",
			NumLimbs:       "10848",
			SHA256:         "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
			Sci:            "1.953282e+208987",
		}
	}

	srv, err := api.NewServer(api.Deps{
		Scheduler:      sched,
		Store:          st,
		Discovery:      nil, // avoid missing binary checks in mock test while still populating provenance
		TargetExecutor: execFn,
		Token:          "wave1-test-token",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()
	_ = disc

	h := srv.Handler()
	tok := srv.Token()

	body := `{"mode":"single","n":"1000000","targets":["fibcpu:fast","poly:rust"],"format":"bin"}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/runs", tok, strings.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/runs status=%d body=%s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}

	job := waitAPIJobDone(t, h, tok, accepted.JobID)
	if job.State != config.JobStateSucceeded {
		t.Fatalf("job state = %q, want succeeded", job.State)
	}
	if job.EnvProvenance == nil || job.EnvProvenance.HostOS == "" || job.EnvProvenance.CPUCores <= 0 {
		t.Fatalf("expected EnvProvenance populated on job, got %+v", job.EnvProvenance)
	}
	if len(job.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(job.Results))
	}
	for _, r := range job.Results {
		if r.IndicatorsO1 == nil {
			t.Fatalf("target %s missing indicators_o1", r.TargetID)
		}
		if r.IndicatorsO1.EstimatedDigits != 208_988 || r.IndicatorsO1.DoublingSteps != 20 || r.IndicatorsO1.NMod3Even {
			t.Fatalf("target %s unexpected indicators_o1: %+v", r.TargetID, r.IndicatorsO1)
		}
	}
}

func TestWave1BenchmarkChocPresetAndNonEmptyReports(t *testing.T) {
	t.Parallel()

	st, err := store.OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	execFn := func(_ context.Context, _ string, req config.RunRequest, target runner.TargetID, _ scheduler.EventSink) config.TargetExecutionResult {
		cms := 3.25
		if target == runner.PolyPy {
			cms = 42.5
		}
		return config.TargetExecutionResult{
			TargetID:  target,
			Status:    config.JobStateSucceeded,
			ComputeMS: &cms,
			WallMS:    cms + 2.0,
			Bitlen:    "69424",
			SHA256:    "1111111111111111111111111111111111111111111111111111111111111111",
		}
	}

	srv, err := api.NewServer(api.Deps{
		Scheduler:      sched,
		Store:          st,
		TargetExecutor: execFn,
		Token:          "wave1-bench-token",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	h := srv.Handler()
	tok := srv.Token()

	// 1. Short pedagogical preset choc with shorthand scales ["100K", "1M", "10M"] and pedagogical targets.
	benchBody := `{
		"scales": ["100K", "1M", "10M"],
		"targets": ["poly:py", "poly:ts", "fibcpu:matrix", "fibcpu:fft", "fibcpu:fast", "poly:rust"],
		"warmup": 0,
		"runs": 2
	}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(benchBody)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/benchmarks choc status=%d body=%s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}

	job := waitAPIJobDone(t, h, tok, accepted.JobID)
	if job.State != config.JobStateSucceeded {
		t.Fatalf("benchmark job state = %q, want succeeded", job.State)
	}
	if job.EnvProvenance == nil {
		t.Fatalf("benchmark job missing EnvProvenance")
	}

	// Verify GET /api/v1/benchmarks/{jobId} has normalized scales + EnvProvenance + Parity.
	recCamp := httptest.NewRecorder()
	h.ServeHTTP(recCamp, apiReq(http.MethodGet, "/api/v1/benchmarks/"+accepted.JobID, tok, nil))
	if recCamp.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/benchmarks/%s status=%d body=%s", accepted.JobID, recCamp.Code, recCamp.Body.String())
	}
	var camp config.BenchmarkCampaignResult
	if err := json.Unmarshal(recCamp.Body.Bytes(), &camp); err != nil {
		t.Fatalf("decode campaign: %v", err)
	}
	if camp.EnvProvenance == nil || len(camp.Scales) != 3 || camp.Scales[0].N != "100000" || camp.Scales[2].N != "10000000" {
		t.Fatalf("unexpected campaign scales/provenance: %+v", camp)
	}
	if camp.Scales[0].Parity == nil || !camp.Scales[0].Parity.Unanimous {
		t.Fatalf("expected unanimous scale parity on campaign, got %+v", camp.Scales[0].Parity)
	}

	// Verify GET /api/v1/jobs/{id}/report in md, csv, json is NOT empty ('-').
	recMD := httptest.NewRecorder()
	h.ServeHTTP(recMD, apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID+"/report?format=md", tok, nil))
	if recMD.Code != http.StatusOK {
		t.Fatalf("report md status=%d body=%s", recMD.Code, recMD.Body.String())
	}
	md := recMD.Body.String()
	if strings.Contains(md, "| bench:"+accepted.JobID+" | - |") || !strings.Contains(md, "## Benchmark Campaigns") || !strings.Contains(md, "## Environment Provenance") || !strings.Contains(md, "poly:py") {
		t.Fatalf("unexpected benchmark MD report:\n%s", md)
	}

	recCSV := httptest.NewRecorder()
	h.ServeHTTP(recCSV, apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID+"/report?format=csv", tok, nil))
	if recCSV.Code != http.StatusOK {
		t.Fatalf("report csv status=%d body=%s", recCSV.Code, recCSV.Body.String())
	}
	csvRows, err := csv.NewReader(strings.NewReader(recCSV.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse report csv: %v", err)
	}
	// Header + 3 scales * 6 targets = 19 rows.
	if len(csvRows) != 19 {
		t.Fatalf("benchmark report CSV rows = %d, want 19", len(csvRows))
	}

	recHistCSV := httptest.NewRecorder()
	h.ServeHTTP(recHistCSV, apiReq(http.MethodGet, "/api/v1/history/export?format=csv", tok, nil))
	if recHistCSV.Code != http.StatusOK {
		t.Fatalf("history export csv status=%d", recHistCSV.Code)
	}
	histRows, err := csv.NewReader(strings.NewReader(recHistCSV.Body.String())).ReadAll()
	if err != nil || len(histRows) != 19 {
		t.Fatalf("history export CSV rows = %d err=%v, want 19", len(histRows), err)
	}

	// 2. Named preset "choc" with empty scales also expands to 100K/1M/10M.
	presetBody := `{"preset":"choc","targets":["fibcpu:fast","poly:py"],"warmup":0,"runs":1}`
	recPreset := httptest.NewRecorder()
	h.ServeHTTP(recPreset, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(presetBody)))
	if recPreset.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/benchmarks preset=choc status=%d body=%s", recPreset.Code, recPreset.Body.String())
	}
}

func TestWave1IdentitiesMultiplierValidationAndForwarding(t *testing.T) {
	t.Parallel()

	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	sched := scheduler.New(st, nil, 2)
	defer func() { _ = sched.Shutdown(context.Background()) }()

	runnerStub := &captureIdentitiesRunner{}
	srv, err := api.NewServer(api.Deps{
		Scheduler:        sched,
		Store:            st,
		IdentitiesRunner: runnerStub,
		Token:            "wave1-id-token",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	h := srv.Handler()
	tok := srv.Token()

	// Invalid multipliers (1 and 101) -> 422 ERR_USAGE.
	for _, badBody := range []string{
		`{"n":"50","identities":["divisibility"],"targets":["fibcpu:fast"],"multiplier":1}`,
		`{"n":"50","identities":["divisibility"],"targets":["fibcpu:fast"],"multiplier":101}`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/identities/check", tok, strings.NewReader(badBody)))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for %s, got %d body=%s", badBody, rec.Code, rec.Body.String())
		}
	}

	// Valid multiplier=7 -> 202 and forwarded to runner.
	validBody := `{"n":"50","identities":["divisibility"],"targets":["fibcpu:fast","poly:go"],"multiplier":7}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/identities/check", tok, strings.NewReader(validBody)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/identities/check multiplier=7 status=%d body=%s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &accepted)
	job := waitAPIJobDone(t, h, tok, accepted.JobID)
	if job.State != config.JobStateSucceeded {
		t.Fatalf("identities job state=%q, want succeeded", job.State)
	}

	runnerStub.mu.Lock()
	defer runnerStub.mu.Unlock()
	if len(runnerStub.reqs) != 1 || runnerStub.reqs[0].Multiplier != 7 {
		t.Fatalf("expected forwarded Multiplier=7, got %+v", runnerStub.reqs)
	}
}
