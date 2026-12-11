package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/cockpit/internal/telemetry"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestSSEHubReplayLastEventIDAndJobSnapshot(t *testing.T) {
	// Small ring size (4) with fast heartbeat (40ms) to deterministically test replay, eviction, heartbeat, and snapshot.
	hub := api.NewSSEHub(4, 10*time.Minute, 40*time.Millisecond)

	jobID := "019b0000-0000-7000-8000-000000000010"
	activeSnap := config.JobRecord{
		ID:    jobID,
		Kind:  config.JobKindRun,
		State: config.JobStateRunning,
	}

	// Publish 3 events (seq 1, 2, 3).
	hub.Publish(jobID, "job.state", map[string]any{"state": "queued"})
	hub.Publish(jobID, "job.state", map[string]any{"state": "running"})
	hub.Publish(jobID, "target.log", map[string]any{"line": "hello"})

	// 1. Reconnect with Last-Event-ID: 1 -> must replay seq 2 and seq 3, receive heartbeat, then close on job.completed (seq 4).
	ctx1, cancel1 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel1()
	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+jobID+"/events", nil).WithContext(ctx1)
	req1.Header.Set("Last-Event-ID", "1")
	rec1 := httptest.NewRecorder()

	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		hub.StreamJob(rec1, req1, jobID, func() (config.JobRecord, bool) {
			return activeSnap, true
		})
	}()

	// Wait long enough for at least one ": ping\n\n" heartbeat, then publish job.completed.
	time.Sleep(110 * time.Millisecond)
	hub.Publish(jobID, "job.completed", map[string]any{"job_id": jobID, "state": "succeeded"})
	<-done1

	body1 := rec1.Body.String()
	if strings.Contains(body1, "id: 1\n") {
		t.Fatalf("replay should NOT re-send event id: 1:\n%s", body1)
	}
	if !strings.Contains(body1, "id: 2\nevent: job.state") ||
		!strings.Contains(body1, "id: 3\nevent: target.log") ||
		!strings.Contains(body1, "id: 4\nevent: job.completed") {
		t.Fatalf("expected replayed events 2, 3 and live event 4:\n%s", body1)
	}
	if !strings.Contains(body1, ": ping\n\n") {
		t.Fatalf("expected heartbeat ': ping\\n\\n' in SSE stream:\n%s", body1)
	}

	// 2. Evicted Last-Event-ID on an active job -> emits immediate event: job.snapshot.
	jobID2 := "019b0000-0000-7000-8000-000000000011"
	for i := 0; i < 7; i++ {
		hub.Publish(jobID2, "target.log", map[string]any{"i": i})
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+jobID2+"/events", nil).WithContext(ctx2)
	req2.Header.Set("Last-Event-ID", "1") // evicted from 4-event ring (minSeq == 4)
	rec2 := httptest.NewRecorder()

	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		hub.StreamJob(rec2, req2, jobID2, func() (config.JobRecord, bool) {
			return config.JobRecord{ID: jobID2, Kind: config.JobKindRun, State: config.JobStateRunning}, true
		})
	}()
	time.Sleep(30 * time.Millisecond)
	hub.Publish(jobID2, "job.completed", map[string]any{"job_id": jobID2, "state": "succeeded"})
	<-done2

	body2 := rec2.Body.String()
	if !strings.Contains(body2, "event: job.snapshot\n") {
		t.Fatalf("expected job.snapshot on evicted Last-Event-ID:\n%s", body2)
	}

	// 3. Connecting to an already-terminal job emits immediate event: job.snapshot and closes immediately.
	termID := "019b0000-0000-7000-8000-000000000012"
	req3 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+termID+"/events", nil)
	rec3 := httptest.NewRecorder()
	hub.StreamJob(rec3, req3, termID, func() (config.JobRecord, bool) {
		return config.JobRecord{ID: termID, Kind: config.JobKindRun, State: config.JobStateSucceeded}, true
	})
	if !strings.Contains(rec3.Body.String(), "event: job.snapshot\n") {
		t.Fatalf("expected immediate job.snapshot for terminal job:\n%s", rec3.Body.String())
	}
}

type failingPingWriter struct {
	header http.Header
	code   int
}

func (f *failingPingWriter) Header() http.Header { return f.header }
func (f *failingPingWriter) WriteHeader(code int) {
	f.code = code
}
func (f *failingPingWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), ": ping") {
		return 0, errors.New("broken pipe on ping")
	}
	return len(p), nil
}
func (f *failingPingWriter) Flush() {}

func TestSSEHubCloseUnblocksActiveStreamImmediately(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := api.NewSSEHub(64, time.Minute, 5*time.Second)
	sched := scheduler.New(st, hub, 2)
	tel := telemetry.NewService(sched)
	defer tel.Close()

	// Start an active long-running job so GET /api/v1/jobs/{id}/events stays open.
	jobStarted := make(chan struct{})
	releaseJob := make(chan struct{})
	defer close(releaseJob)
	jobID, err := sched.SubmitGenericJob(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(jobStarted)
			select {
			case <-releaseJob:
			case <-ctx.Done():
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("SubmitGenericJob: %v", err)
	}
	<-jobStarted

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.Telemetry = tel
		d.SSEHub = hub
		d.Options.Port = 0
	})

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv.SetBoundPort(port)

	serverCtx, cancelServerCtx := context.WithCancel(context.Background())
	httpSrv := srv.HTTPServer(ln.Addr().String(), serverCtx)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = httpSrv.Serve(ln)
	}()

	baseURL := "http://" + ln.Addr().String()
	openSSE := func(path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
		if err != nil {
			t.Fatalf("NewRequest %s: %v", path, err)
		}
		req.Header.Set("X-Cockpit-Token", srv.Token())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatalf("GET %s status=%d, want 200", path, resp.StatusCode)
		}
		return resp
	}

	respTel := openSSE("/api/v1/telemetry/stream")
	defer func() { _ = respTel.Body.Close() }()
	respJob := openSSE("/api/v1/jobs/" + jobID + "/events")
	defer func() { _ = respJob.Body.Close() }()

	// Drain initial headers/first event asynchronously so connections stay open on server.
	go func() {
		sc := bufio.NewScanner(respTel.Body)
		for sc.Scan() {
		}
	}()
	go func() {
		sc := bufio.NewScanner(respJob.Body)
		for sc.Scan() {
		}
	}()
	time.Sleep(40 * time.Millisecond)

	start := time.Now()
	cancelServerCtx()
	_ = srv.Close()
	tel.Close()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutCancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil {
		t.Fatalf("httpSrv.Shutdown failed: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("graceful shutdown with 2 open SSE streams took %v, want < 500ms", elapsed)
	}
	<-serveDone
}

func TestStreamJobTerminalAndEvictedEmitCompletedAndClose(t *testing.T) {
	hub := api.NewSSEHub(2, 10*time.Minute, 25*time.Millisecond)

	// 1. Already-terminal job must emit job.snapshot + synthetic job.completed and close immediately.
	termID := "019b0000-0000-7000-8000-000000000021"
	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+termID+"/events", nil)
	rec1 := httptest.NewRecorder()
	hub.StreamJob(rec1, req1, termID, func() (config.JobRecord, bool) {
		return config.JobRecord{
			ID:           termID,
			Kind:         config.JobKindRun,
			State:        config.JobStateSucceeded,
			FinishedAt:   "2026-12-11T12:00:00Z",
			TotalCUDelta: 0.5,
		}, true
	})
	body1 := rec1.Body.String()
	if !strings.Contains(body1, "event: job.snapshot\n") || !strings.Contains(body1, "event: job.completed\n") {
		t.Fatalf("already-terminal job must emit both job.snapshot and synthetic job.completed:\n%s", body1)
	}
	if !strings.Contains(body1, `"finished_at":"2026-12-11T12:00:00Z"`) || !strings.Contains(body1, `"total_cu_delta":0.5`) {
		t.Fatalf("synthetic job.completed missing fields:\n%s", body1)
	}

	// 2. Evicted Last-Event-ID where job becomes terminal before snapshotFn re-reads must emit job.completed and exit immediately.
	evictID := "019b0000-0000-7000-8000-000000000022"
	for i := 0; i < 6; i++ {
		hub.Publish(evictID, "target.log", map[string]any{"i": i})
	}
	var snapCalls atomic.Int32
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+evictID+"/events", nil).WithContext(ctx2)
	req2.Header.Set("Last-Event-ID", "1")
	rec2 := httptest.NewRecorder()

	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		hub.StreamJob(rec2, req2, evictID, func() (config.JobRecord, bool) {
			if snapCalls.Add(1) == 1 {
				return config.JobRecord{ID: evictID, Kind: config.JobKindRun, State: config.JobStateRunning}, true
			}
			return config.JobRecord{
				ID:         evictID,
				Kind:       config.JobKindRun,
				State:      config.JobStateFailed,
				FinishedAt: "2026-12-11T12:01:00Z",
			}, true
		})
	}()

	select {
	case <-done2:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("evicted terminal StreamJob hung in infinite ping loop")
	}
	body2 := rec2.Body.String()
	if !strings.Contains(body2, "event: job.snapshot\n") || !strings.Contains(body2, "event: job.completed\n") {
		t.Fatalf("evicted terminal stream must emit job.snapshot + synthetic job.completed:\n%s", body2)
	}
	if strings.Contains(body2, ": ping\n\n") {
		t.Fatalf("evicted terminal stream must close before sending pings:\n%s", body2)
	}

	// 3. Ping write error must terminate StreamJob immediately.
	pingID := "019b0000-0000-7000-8000-000000000023"
	ctx3, cancel3 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel3()
	req3 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+pingID+"/events", nil).WithContext(ctx3)
	fw := &failingPingWriter{header: make(http.Header)}
	done3 := make(chan struct{})
	go func() {
		defer close(done3)
		hub.StreamJob(fw, req3, pingID, func() (config.JobRecord, bool) {
			return config.JobRecord{ID: pingID, Kind: config.JobKindRun, State: config.JobStateRunning}, true
		})
	}()
	select {
	case <-done3:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("StreamJob did not exit immediately on ': ping' write error")
	}
}

func TestPersistingEventSinkWritesRedactedTargetLogsToStore(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := api.NewSSEHub(64, time.Minute, 50*time.Millisecond)
	sink := api.NewPersistingEventSink(hub, st)
	sched := scheduler.New(st, sink, 2)

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Scheduler = sched
		d.SSEHub = hub
		d.TargetExecutor = func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, s scheduler.EventSink) config.TargetExecutionResult {
			s.Publish(jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": target,
				"stream":    "stderr",
				"line":      "auth Bearer supersecret999 ticket=abc12345 refresh 1//my-refresh-token-42",
				"level":     "warn",
			})
			ms := 1.0
			return config.TargetExecutionResult{
				TargetID:  target,
				Status:    "succeeded",
				ComputeMS: &ms,
				WallMS:    2.0,
			}
		}
	})

	h := srv.Handler()
	tok := srv.Token()
	recPost := httptest.NewRecorder()
	h.ServeHTTP(recPost, apiReq(http.MethodPost, "/api/v1/runs", tok, strings.NewReader(`{"mode":"single","n":"100","targets":["fibcpu:fast"],"format":"bin"}`)))
	if recPost.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/runs status=%d body=%s", recPost.Code, recPost.Body.String())
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(recPost.Body.Bytes(), &accepted)

	deadline := time.Now().Add(3 * time.Second)
	var jobBody string
	for time.Now().Before(deadline) {
		recGet := httptest.NewRecorder()
		h.ServeHTTP(recGet, apiReq(http.MethodGet, "/api/v1/jobs/"+accepted.JobID, tok, nil))
		if recGet.Code == http.StatusOK && strings.Contains(recGet.Body.String(), `"state":"succeeded"`) {
			jobBody = recGet.Body.String()
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if jobBody == "" {
		t.Fatalf("timed out waiting for job %s to complete", accepted.JobID)
	}
	var resp struct {
		Logs []store.LogEntry `json:"logs"`
	}
	if err := json.Unmarshal([]byte(jobBody), &resp); err != nil {
		t.Fatalf("decode job with logs: %v", err)
	}
	if len(resp.Logs) == 0 {
		t.Fatalf("expected non-empty persisted logs on GET /api/v1/jobs/%s; body=%s", accepted.JobID, jobBody)
	}
	for _, secret := range []string{"supersecret999", "abc12345", "1//my-refresh-token-42"} {
		if strings.Contains(jobBody, secret) {
			t.Fatalf("secret %q leaked in persisted logs: %s", secret, jobBody)
		}
	}
	if !strings.Contains(resp.Logs[0].Line, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in persisted log line, got %q", resp.Logs[0].Line)
	}
}
