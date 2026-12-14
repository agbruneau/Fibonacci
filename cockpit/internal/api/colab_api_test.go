package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type syncSSEBuffer struct {
	mu      sync.Mutex
	header  http.Header
	code    int
	buf     bytes.Buffer
	written chan struct{}
}

func newSyncSSEBuffer() *syncSSEBuffer {
	return &syncSSEBuffer{
		header:  make(http.Header),
		written: make(chan struct{}, 64),
	}
}

func (b *syncSSEBuffer) Header() http.Header { return b.header }

func (b *syncSSEBuffer) WriteHeader(code int) {
	b.mu.Lock()
	b.code = code
	b.mu.Unlock()
}

func (b *syncSSEBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n, err := b.buf.Write(p)
	b.mu.Unlock()
	select {
	case b.written <- struct{}{}:
	default:
	}
	return n, err
}

func (b *syncSSEBuffer) Flush() {}

func (b *syncSSEBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncSSEBuffer) waitForSubstring(t *testing.T, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		cur := b.String()
		if strings.Contains(cur, substr) {
			return cur
		}
		select {
		case <-b.written:
		case <-deadline.C:
			t.Fatalf("timed out waiting for SSE substring %q; captured:\n%s", substr, b.String())
		}
	}
}

func TestGetColabConfigAlways200AtZeroCUAndAuthErrorMaps401(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	var runnerCalls atomic.Int32
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			runnerCalls.Add(1)
			return proc.ExecResult{
				ExitCode:   4,
				StderrTail: "[fibgpu] querying Colab sessions and status\nfibgpu: colab status: missing valid ADC credentials\n",
			}, errors.New("exit status 4")
		},
	})

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Colab = colabSvc
	})
	defer func() { _ = srv.Close() }()
	h := srv.Handler()
	tok := srv.Token()

	// 1. GET /api/v1/colab/config is ALWAYS 200 (0 CU) even when colab_enabled == false.
	recCfg := httptest.NewRecorder()
	h.ServeHTTP(recCfg, apiReq(http.MethodGet, "/api/v1/colab/config", tok, nil))
	if recCfg.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/colab/config when disabled: status=%d body=%s", recCfg.Code, recCfg.Body.String())
	}
	var cfgView struct {
		Enabled     bool    `json:"enabled"`
		WarnCU      float64 `json:"warn_cu"`
		SoftBlockCU float64 `json:"soft_block_cu"`
		CumulatedCU float64 `json:"cumulated_cu"`
	}
	if err := json.Unmarshal(recCfg.Body.Bytes(), &cfgView); err != nil {
		t.Fatalf("decode colab config: %v", err)
	}
	if cfgView.Enabled || cfgView.WarnCU != 25 || cfgView.SoftBlockCU != 30 || cfgView.CumulatedCU != 0 {
		t.Fatalf("unexpected default colab config view: %+v", cfgView)
	}
	if runnerCalls.Load() != 0 {
		t.Fatalf("GET /api/v1/colab/config must make 0 subprocess calls, got %d", runnerCalls.Load())
	}

	// 2. Enable opt-in -> GET /api/v1/colab/status with real fibgpu.exe ADC stderr returns HTTP 401 ERR_COLAB_AUTH.
	recEnable := httptest.NewRecorder()
	h.ServeHTTP(recEnable, apiReq(http.MethodPut, "/api/v1/colab/config", tok, strings.NewReader(`{"enabled":true}`)))
	if recEnable.Code != http.StatusOK {
		t.Fatalf("PUT colab/config enable: status=%d body=%s", recEnable.Code, recEnable.Body.String())
	}

	recStatus := httptest.NewRecorder()
	h.ServeHTTP(recStatus, apiReq(http.MethodGet, "/api/v1/colab/status", tok, nil))
	if recStatus.Code != http.StatusUnauthorized || !strings.Contains(recStatus.Body.String(), string(config.ErrColabAuth)) {
		t.Fatalf("GET /api/v1/colab/status on missing ADC: status=%d body=%s, want 401 ERR_COLAB_AUTH", recStatus.Code, recStatus.Body.String())
	}
}

func TestPostBenchmarksColabSingleBenchCallD2ValidationAndWarmupCU(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	var benchRunnerCalls atomic.Int32
	var capturedArgs []string
	var argsMu sync.Mutex
	var targetExecCalls atomic.Int32

	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			benchRunnerCalls.Add(1)
			argsMu.Lock()
			capturedArgs = append([]string(nil), spec.Args...)
			argsMu.Unlock()
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"engine":"cuda-ntt","target":"colab","accelerator":"A100","warmup":1,"runs":3,"cu_before":50.0,"cu_after":48.75,"cu_delta":1.25,"results":[{"n":1000000,"verified":true,"compute_ms":{"min":10,"median":11,"p95":12,"max":13},"wall_ms":{"min":20,"median":21,"p95":22,"max":23}},{"n":10000000,"verified":true,"compute_ms":{"min":40,"median":41,"p95":42,"max":43},"wall_ms":{"min":50,"median":51,"p95":52,"max":53}}]}`))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	sched := scheduler.New(st, nil, 2)
	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	cfg.WarnCU = 0.5
	cfg.SoftBlockCU = 1.0

	srv := newTestServer(t, func(d *api.Deps) {
		d.Config = &cfg
		d.Store = st
		d.Scheduler = sched
		d.Colab = colabSvc
		d.TargetExecutor = func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			targetExecCalls.Add(1)
			return config.TargetExecutionResult{TargetID: target, Status: "succeeded"}
		}
	})
	defer func() { _ = srv.Close() }()
	h := srv.Handler()
	tok := srv.Token()

	// 1. D2 rejections before execution (0 runner calls).
	d2Cases := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   config.ErrorCode
	}{
		{
			name:       "slow_fp64_required_on_T4_cufft",
			body:       `{"targets":["fibgpu:colab:cuda-cufft"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"T4","confirmed_cu_optin":true}}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   config.ErrSlowFP64,
		},
		{
			name:       "cuda_forbidden_on_cpu_accel",
			body:       `{"targets":["fibgpu:colab:cuda-ntt"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"cpu","confirmed_cu_optin":true}}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   config.ErrUsage,
		},
		{
			name:       "remote_build_forbidden_with_cpu_flint",
			body:       `{"targets":["fibgpu:colab:cpu-flint"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"cpu","remote_build":true,"confirmed_cu_optin":true}}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   config.ErrUsage,
		},
		{
			name:       "invalid_session_name",
			body:       `{"targets":["fibgpu:colab:cuda-ntt"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"A100","session":"../bad","confirmed_cu_optin":true}}}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   config.ErrUsage,
		},
		{
			name:       "missing_confirmed_cu_optin",
			body:       `{"targets":["fibgpu:colab:cuda-ntt"],"scales":["1000000"],"warmup":1,"runs":2,"fibgpu":{"colab":{"accelerator":"A100","confirmed_cu_optin":false}}}`,
			wantStatus: http.StatusForbidden,
			wantCode:   config.ErrColabDisabled,
		},
	}
	for _, tc := range d2Cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(tc.body)))
		if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), string(tc.wantCode)) {
			t.Fatalf("D2 case %s: status=%d body=%s, want status=%d code=%s", tc.name, rec.Code, rec.Body.String(), tc.wantStatus, tc.wantCode)
		}
	}
	if benchRunnerCalls.Load() != 0 {
		t.Fatalf("rejected D2 requests must make 0 runner calls, got %d", benchRunnerCalls.Load())
	}

	// 2. Valid 2-scale Colab benchmark -> 1 single `fibgpu bench --target colab` call (not 8 runs!).
	validBody := `{"targets":["fibgpu:colab:cuda-ntt"],"scales":["1000000","10000000"],"warmup":1,"runs":3,"fibgpu":{"colab":{"accelerator":"A100","confirmed_cu_optin":true}}}`
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(validBody)))
	if recOK.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/benchmarks valid: status=%d body=%s", recOK.Code, recOK.Body.String())
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}

	// Wait for job completion.
	deadline := time.Now().Add(5 * time.Second)
	var finalRec config.JobRecord
	for time.Now().Before(deadline) {
		r, ok := sched.GetJob(accepted.JobID)
		if ok && config.IsTerminalJobState(r.State) {
			finalRec = r
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if finalRec.State != config.JobStateSucceeded {
		t.Fatalf("colab bench final state = %q, want succeeded", finalRec.State)
	}
	if benchRunnerCalls.Load() != 1 {
		t.Fatalf("colab bench runner calls = %d, want exactly 1", benchRunnerCalls.Load())
	}
	if targetExecCalls.Load() != 0 {
		t.Fatalf("TargetExecutor calls = %d, want 0 (must use colab.Service.Bench)", targetExecCalls.Load())
	}
	argsMu.Lock()
	joined := strings.Join(capturedArgs, " ")
	argsMu.Unlock()
	if !strings.HasPrefix(joined, "bench --target colab --engine cuda-ntt --accelerator A100") ||
		!strings.Contains(joined, "1000000 10000000") {
		t.Fatalf("unexpected fibgpu bench args: %q", joined)
	}
	if math.Abs(finalRec.TotalCUDelta-1.25) > 1e-9 {
		t.Fatalf("TotalCUDelta = %v, want 1.25", finalRec.TotalCUDelta)
	}

	// 3. Budget now 1.25 CU >= soft_block_cu (1.0) -> next bench blocked with 422 ERR_COLAB_BUDGET unless override is confirmed.
	recBlocked := httptest.NewRecorder()
	h.ServeHTTP(recBlocked, apiReq(http.MethodPost, "/api/v1/benchmarks", tok, strings.NewReader(validBody)))
	if recBlocked.Code != http.StatusUnprocessableEntity || !strings.Contains(recBlocked.Body.String(), string(config.ErrColabBudget)) {
		t.Fatalf("budget soft-block expected 422 ERR_COLAB_BUDGET, got status=%d body=%s", recBlocked.Code, recBlocked.Body.String())
	}
}

func TestTelemetryStreamColabSessionsZeroCUWhenOffAndLiveWhenEnabled(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	mon := colab.NewSessionMonitorWithClock(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})
	mon.TrackKeep("demo-a100", "A100")
	// Advance clock by 50 minutes (3000 s) so proxy_warning=true triggers on SyncFromStatus/CheckProxyWarnings.
	clockMu.Lock()
	now = now.Add(3000 * time.Second)
	clockMu.Unlock()

	var statusCalls atomic.Int32
	var usageCalls atomic.Int32
	var stopAllCalls atomic.Int32

	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Sessions:  mon,
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case strings.Contains(joined, "colab status"):
				statusCalls.Add(1)
				if stdoutHandler != nil {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"status","sessions":[{"name":"demo-a100","accelerator":"A100","orphan":false},{"name":"orphan-1","accelerator":"T4","orphan":true}]}`))
				}
			case strings.Contains(joined, "colab usage"):
				usageCalls.Add(1)
				if stdoutHandler != nil {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"usage","cu_balance":42.5,"cu_rate_per_hour":7.52,"active_assignments":2}`))
				}
			case strings.Contains(joined, "colab stop-all"):
				stopAllCalls.Add(1)
				if stdoutHandler != nil {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"stop-all","stopped":["demo-a100","orphan-1"],"remaining":[]}`))
				}
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	srv := newTestServer(t, func(d *api.Deps) {
		d.Store = st
		d.Colab = colabSvc
		d.HeartbeatInterval = 5 * time.Second
		d.ColabPollInterval = 40 * time.Millisecond
	})
	defer func() { _ = srv.Close() }()
	h := srv.Handler()
	tok := srv.Token()

	// 1. Connect SSE /api/v1/telemetry/stream while colab_enabled == false -> MUST execute 0 status/usage calls.
	ctx, cancel := context.WithCancel(context.Background())
	sseBuf := newSyncSSEBuffer()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		req := apiReq(http.MethodGet, "/api/v1/telemetry/stream", tok, nil).WithContext(ctx)
		h.ServeHTTP(sseBuf, req)
	}()

	time.Sleep(120 * time.Millisecond)
	if statusCalls.Load() != 0 || usageCalls.Load() != 0 {
		cancel()
		<-sseDone
		t.Fatalf("0 CU violation: telemetry stream polled Colab while disabled (status=%d, usage=%d)", statusCalls.Load(), usageCalls.Load())
	}

	// 2. Toggle colab_enabled = true -> stream wakes and emits event: colab.sessions with balance, orphan, and 50m age_sec.
	recOn := httptest.NewRecorder()
	h.ServeHTTP(recOn, apiReq(http.MethodPut, "/api/v1/colab/config", tok, strings.NewReader(`{"enabled":true}`)))
	if recOn.Code != http.StatusOK {
		cancel()
		<-sseDone
		t.Fatalf("enable colab failed: status=%d body=%s", recOn.Code, recOn.Body.String())
	}

	out := sseBuf.waitForSubstring(t, "event: colab.sessions\n", 2*time.Second)
	if !strings.Contains(out, `"cu_balance":42.5`) ||
		!strings.Contains(out, `"name":"demo-a100"`) ||
		!strings.Contains(out, `"age_sec":3000`) ||
		!strings.Contains(out, `"proxy_warning":true`) ||
		!strings.Contains(out, `"orphan":true`) {
		cancel()
		<-sseDone
		t.Fatalf("unexpected colab.sessions SSE payload:\n%s", out)
	}

	// 3. POST /api/v1/colab/stop-all emits an immediate colab.sessions event with empty sessions list.
	recStop := httptest.NewRecorder()
	h.ServeHTTP(recStop, apiReq(http.MethodPost, "/api/v1/colab/stop-all", tok, nil))
	if recStop.Code != http.StatusOK {
		cancel()
		<-sseDone
		t.Fatalf("stop-all failed: status=%d body=%s", recStop.Code, recStop.Body.String())
	}
	_ = sseBuf.waitForSubstring(t, `"sessions":[]`, 2*time.Second)

	// 4. Disable colab_enabled = false -> polling halts immediately.
	recOff := httptest.NewRecorder()
	h.ServeHTTP(recOff, apiReq(http.MethodPut, "/api/v1/colab/config", tok, strings.NewReader(`{"enabled":false}`)))
	if recOff.Code != http.StatusOK {
		cancel()
		<-sseDone
		t.Fatalf("disable colab failed: status=%d body=%s", recOff.Code, recOff.Body.String())
	}
	time.Sleep(50 * time.Millisecond)
	sBefore, uBefore := statusCalls.Load(), usageCalls.Load()
	time.Sleep(120 * time.Millisecond)
	if statusCalls.Load() != sBefore || usageCalls.Load() != uBefore {
		cancel()
		<-sseDone
		t.Fatalf("polling continued after disabling Colab: status %d->%d, usage %d->%d",
			sBefore, statusCalls.Load(), uBefore, usageCalls.Load())
	}

	cancel()
	<-sseDone
}

func TestColabStreamEmitsNullBalanceBeforeFirstUsage(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	var allowUsage atomic.Bool
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "colab status") {
				if stdoutHandler != nil {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"status","sessions":[]}`))
				}
				return proc.ExecResult{ExitCode: 0}, nil
			}
			if strings.Contains(joined, "colab usage") {
				if !allowUsage.Load() {
					return proc.ExecResult{ExitCode: 4, StderrTail: "usage unavailable"}, errors.New("exit status 4")
				}
				if stdoutHandler != nil {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"usage","cu_balance":42.5,"cu_rate_per_hour":1.96}`))
				}
				return proc.ExecResult{ExitCode: 0}, nil
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	srv := newTestServer(t, func(d *api.Deps) {
		d.Config = &cfg
		d.Store = st
		d.Colab = colabSvc
		d.HeartbeatInterval = 5 * time.Second
		d.ColabPollInterval = time.Hour
	})
	h := srv.Handler()
	tok := srv.Token()

	ctx, cancel := context.WithCancel(context.Background())
	sseBuf := newSyncSSEBuffer()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		req := apiReq(http.MethodGet, "/api/v1/telemetry/stream", tok, nil).WithContext(ctx)
		h.ServeHTTP(sseBuf, req)
	}()

	// First status succeeds while usage fails -> MUST emit "cu_balance":null (never 0 or 0.0).
	out1 := sseBuf.waitForSubstring(t, "event: colab.sessions\n", 2*time.Second)
	if !strings.Contains(out1, `"cu_balance":null`) {
		cancel()
		<-sseDone
		t.Fatalf("expected \"cu_balance\":null before first successful Usage, got:\n%s", out1)
	}
	if strings.Contains(out1, `"cu_balance":0`) {
		cancel()
		<-sseDone
		t.Fatalf("must NOT flash \"cu_balance\":0 before first Usage:\n%s", out1)
	}

	// Once Usage succeeds via GET /api/v1/colab/usage, stream emits numeric balance 42.5.
	allowUsage.Store(true)
	recUsage := httptest.NewRecorder()
	h.ServeHTTP(recUsage, apiReq(http.MethodGet, "/api/v1/colab/usage", tok, nil))
	if recUsage.Code != http.StatusOK {
		cancel()
		<-sseDone
		t.Fatalf("GET /api/v1/colab/usage status=%d body=%s", recUsage.Code, recUsage.Body.String())
	}
	_ = sseBuf.waitForSubstring(t, `"cu_balance":42.5`, 2*time.Second)

	cancel()
	<-sseDone
}

func TestColabStreamPollsStatusAndUsageConcurrentlyAndMaintains60sCadence(t *testing.T) {
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer func() { _ = st.Close() }()

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var statusStarts []time.Time
	var startsMu sync.Mutex
	secondPollCh := make(chan struct{}, 1)

	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inFlight.Add(-1)

			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "colab status") {
				startsMu.Lock()
				statusStarts = append(statusStarts, time.Now())
				if len(statusStarts) == 2 {
					select {
					case secondPollCh <- struct{}{}:
					default:
					}
				}
				startsMu.Unlock()
			}
			time.Sleep(80 * time.Millisecond)

			if strings.Contains(joined, "colab status") && stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"status","sessions":[]}`))
			}
			if strings.Contains(joined, "colab usage") && stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"action":"usage","cu_balance":25.0}`))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	const pollInterval = 180 * time.Millisecond
	srv := newTestServer(t, func(d *api.Deps) {
		d.Config = &cfg
		d.Store = st
		d.Colab = colabSvc
		d.HeartbeatInterval = 5 * time.Second
		d.ColabPollInterval = pollInterval
	})
	h := srv.Handler()
	tok := srv.Token()

	ctx, cancel := context.WithCancel(context.Background())
	sseBuf := newSyncSSEBuffer()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		req := apiReq(http.MethodGet, "/api/v1/telemetry/stream", tok, nil).WithContext(ctx)
		h.ServeHTTP(sseBuf, req)
	}()

	select {
	case <-secondPollCh:
	case <-time.After(1 * time.Second):
		cancel()
		<-sseDone
		t.Fatalf("timed out waiting for second poll (likely drifted to 2x interval because lastPoll was stamped after CLI calls)")
	}

	cancel()
	<-sseDone

	if maxInFlight.Load() < 2 {
		t.Fatalf("expected Status and Usage to execute concurrently (maxInFlight >= 2), got %d", maxInFlight.Load())
	}
	startsMu.Lock()
	gap := statusStarts[1].Sub(statusStarts[0])
	startsMu.Unlock()
	// With lastPoll stamped BEFORE the 80ms CLI call, the second poll fires on the very next 180ms tick (~180ms),
	// NOT skipped until the 2nd tick (360ms).
	if gap >= 320*time.Millisecond {
		t.Fatalf("poll cadence drifted to %v (want ~%v without double-tick skip)", gap, pollInterval)
	}
}

func TestStopAll409ReturnsCanonicalErrorEnvelope(t *testing.T) {
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "fibgpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"stopped":["sess-a"],"remaining":["orphan-1"]}`))
			}
			return proc.ExecResult{ExitCode: 4}, errors.New("exit status 4")
		},
	})

	srv := newTestServer(t, func(d *api.Deps) {
		d.Colab = colabSvc
	})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, apiReq(http.MethodPost, "/api/v1/colab/stop-all", srv.Token(), nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("partial stop-all status=%d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	var env config.ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode 409 ErrorEnvelope: %v (body=%s)", err, rec.Body.String())
	}
	if env.Error.Code != config.ErrLockBusy {
		t.Fatalf("409 error.code = %q, want %q", env.Error.Code, config.ErrLockBusy)
	}
	if len(env.Error.SuggestedActions) != 2 ||
		env.Error.SuggestedActions[0] != config.ErrorActionColabStopAll ||
		env.Error.SuggestedActions[1] != config.ErrorActionOpenColabDoctor {
		t.Fatalf("409 suggested_actions = %v, want [colab_stop_all, open_colab_doctor]", env.Error.SuggestedActions)
	}
	rawDetails, err := json.Marshal(env.Error.Details)
	if err != nil {
		t.Fatalf("marshal details: %v", err)
	}
	var details colab.StopAllResponse
	if err := json.Unmarshal(rawDetails, &details); err != nil {
		t.Fatalf("decode details: %v (raw=%s)", err, string(rawDetails))
	}
	if len(details.Stopped) != 1 || details.Stopped[0] != "sess-a" || len(details.Remaining) != 1 || details.Remaining[0] != "orphan-1" {
		t.Fatalf("unexpected 409 details: %+v", details)
	}
}

func TestFibCPUGPUColabAPICheckMCPRejectedAndAbortedStopAll(t *testing.T) {
	colabSvc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibCPUGPUBin: "fibcpugpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"command":"stop-all","stopped":[],"remaining":[],"aborted":true}`))
			}
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	srv := newTestServer(t, func(d *api.Deps) {
		d.Colab = colabSvc
	})

	// Enable Colab opt-in to test doctor?check_mcp=true guard on FibCPUGPU.
	recCfg := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recCfg, apiReq(http.MethodPut, "/api/v1/colab/config", srv.Token(), strings.NewReader(`{"colab_enabled":true}`)))
	if recCfg.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/colab/config status=%d, body=%s", recCfg.Code, recCfg.Body.String())
	}

	recMCP := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recMCP, apiReq(http.MethodGet, "/api/v1/colab/doctor?check_mcp=true", srv.Token(), nil))
	if recMCP.Code != http.StatusUnprocessableEntity {
		t.Fatalf("doctor?check_mcp=true status=%d, want 422 (body=%s)", recMCP.Code, recMCP.Body.String())
	}

	recStop := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recStop, apiReq(http.MethodPost, "/api/v1/colab/stop-all", srv.Token(), nil))
	if recStop.Code != http.StatusOK {
		t.Fatalf("stop-all status=%d, want 200 (body=%s)", recStop.Code, recStop.Body.String())
	}
	var sa colab.StopAllResponse
	if err := json.Unmarshal(recStop.Body.Bytes(), &sa); err != nil || !sa.Aborted {
		t.Fatalf("decode stop-all aborted = (%+v, %v)", sa, err)
	}
}
