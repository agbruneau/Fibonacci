package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/identities"
	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

var (
	reReadyURL  = regexp.MustCompile(`COCKPIT_READY url=(http://127\.0\.0\.1:[0-9]+)`)
	reMetaToken = regexp.MustCompile(`<meta name="cockpit-token" content="([0-9a-f]{64})"\s*/?>`)
)

func startCockpitInProcess(t *testing.T, extraArgs ...string) (baseURL, token string, shutdown func() int) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	var stderrBuf bytes.Buffer
	exitCh := make(chan int, 1)

	args := append([]string{"--port", "0", "--no-open"}, extraArgs...)
	go func() {
		code := run(ctx, args, pw, &stderrBuf)
		_ = pw.Close()
		exitCh <- code
	}()

	readyCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line := sc.Text()
			if m := reReadyURL.FindStringSubmatch(line); len(m) == 2 {
				readyCh <- m[1]
				return
			}
		}
		close(readyCh)
	}()

	select {
	case url, ok := <-readyCh:
		if !ok || url == "" {
			cancel()
			code := <-exitCh
			t.Fatalf("cockpit exited before ready (code=%d): %s", code, stderrBuf.String())
		}
		baseURL = url
	case <-time.After(5 * time.Second):
		cancel()
		code := <-exitCh
		t.Fatalf("timed out waiting for COCKPIT_READY (code=%d): %s", code, stderrBuf.String())
	}

	// Fetch GET / and extract injected 256-bit token from <meta name="cockpit-token">.
	resp, err := http.Get(baseURL + "/")
	if err != nil {
		cancel()
		<-exitCh
		t.Fatalf("GET / failed: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cancel()
		<-exitCh
		t.Fatalf("GET / status=%d, want 200", resp.StatusCode)
	}
	m := reMetaToken.FindSubmatch(bodyBytes)
	if len(m) != 2 {
		cancel()
		<-exitCh
		t.Fatalf("GET / missing injected 256-bit meta token: %s", string(bodyBytes))
	}
	token = string(m[1])

	shutdown = func() int {
		cancel()
		select {
		case code := <-exitCh:
			return code
		case <-time.After(7 * time.Second):
			t.Fatalf("graceful shutdown exceeded 7s budget")
			return -1
		}
	}
	return baseURL, token, shutdown
}

func doAuthRequest(t *testing.T, method, url, token, body string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-Cockpit-Token", token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, raw
}

func TestCLIFlagsRejectRemoteFlagsAndBindLoopbackOnly(t *testing.T) {
	// 1. Reject --addr and --allow-remote (SEC-NET-01).
	for _, badArgs := range [][]string{
		{"--addr", "0.0.0.0:8765"},
		{"--addr=0.0.0.0:8765"},
		{"--allow-remote"},
	} {
		var out, errBuf bytes.Buffer
		code := run(context.Background(), badArgs, &out, &errBuf)
		if code == 0 {
			t.Fatalf("expected non-zero exit for forbidden flags %v, got 0", badArgs)
		}
	}

	// 2. Boot on --port 0 --no-open -> strictly 127.0.0.1:<port>, env 200, Colab run 403 ERR_COLAB_DISABLED.
	dataDir := t.TempDir()
	start := time.Now()
	baseURL, tok, shutdown := startCockpitInProcess(t, "--data-dir", dataDir, "--root", t.TempDir())
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Logf("warning: startup took %v", elapsed)
	}
	if !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
		t.Fatalf("expected loopback bind http://127.0.0.1:<port>, got %q", baseURL)
	}

	respEnv, envRaw := doAuthRequest(t, http.MethodGet, baseURL+"/api/v1/env", tok, "")
	if respEnv.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/env status=%d body=%s", respEnv.StatusCode, string(envRaw))
	}

	colabRun := `{"mode":"single","n":"1000","targets":["fibgpu:colab:cuda-ntt"],"format":"bin","fibgpu":{"colab":{"accelerator":"T4","confirmed_cu_optin":true}}}`
	respColab, colabRaw := doAuthRequest(t, http.MethodPost, baseURL+"/api/v1/runs", tok, colabRun)
	if respColab.StatusCode != http.StatusForbidden || !strings.Contains(string(colabRaw), string(config.ErrColabDisabled)) {
		t.Fatalf("Colab run expected 403 ERR_COLAB_DISABLED, got status=%d body=%s", respColab.StatusCode, string(colabRaw))
	}

	if code := shutdown(); code != 0 {
		t.Fatalf("graceful shutdown exit code = %d, want 0", code)
	}
}

func TestStartupReconcilesCrashedJobsAndPurgesTmp(t *testing.T) {
	dataDir := t.TempDir()
	tmpFile := filepath.Join(dataDir, "tmp", "stale_stage.fibc")
	if err := os.MkdirAll(filepath.Dir(tmpFile), 0o700); err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	if err := os.WriteFile(tmpFile, []byte("junk"), 0o600); err != nil {
		t.Fatalf("write tmp: %v", err)
	}

	// Seed a crashed non-terminal job in runs.jsonl.
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	crashedID := store.NewUUIDv7()
	if err := st.SaveJob(config.JobRecord{
		ID:        crashedID,
		Kind:      config.JobKindRun,
		State:     config.JobStateRunning,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("SaveJob: %v", err)
	}
	_ = st.Close()

	baseURL, tok, shutdown := startCockpitInProcess(t, "--data-dir", dataDir, "--root", t.TempDir())
	defer func() { _ = shutdown() }()

	// Verify tmp/ was purged at startup.
	if _, err := os.Stat(tmpFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale tmp file purged at startup, stat err=%v", err)
	}

	// Verify crashed job was reconciled to failed (ERR_SERVER_RESTARTED).
	resp, raw := doAuthRequest(t, http.MethodGet, baseURL+"/api/v1/jobs/"+crashedID, tok, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET reconciled job status=%d body=%s", resp.StatusCode, string(raw))
	}
	var job config.JobRecord
	if err := json.Unmarshal(raw, &job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	if job.State != config.JobStateFailed {
		t.Fatalf("reconciled job state = %q, want failed", job.State)
	}
	if !strings.Contains(string(raw), string(config.ErrServerRestarted)) {
		t.Fatalf("expected ERR_SERVER_RESTARTED in reconciled job: %s", string(raw))
	}
}

func TestStoreSQLiteFlagMigratesIdempotently(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.OpenJSONL(dataDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	seedID := store.NewUUIDv7()
	if err := st.SaveJob(config.JobRecord{
		ID:        seedID,
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Request:   config.RunRequest{Mode: "single", N: "94", Targets: []runner.TargetID{runner.FibCPUFast}, Format: "bin"},
	}); err != nil {
		t.Fatalf("SaveJob: %v", err)
	}
	_ = st.Close()

	baseURL, tok, shutdown := startCockpitInProcess(t, "--data-dir", dataDir, "--root", t.TempDir(), "--store", "sqlite")
	defer func() { _ = shutdown() }()

	if _, err := os.Stat(filepath.Join(dataDir, "cockpit.db")); err != nil {
		t.Fatalf("expected cockpit.db created by --store sqlite: %v", err)
	}

	resp, raw := doAuthRequest(t, http.MethodGet, baseURL+"/api/v1/history", tok, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/history status=%d body=%s", resp.StatusCode, string(raw))
	}
	if !strings.Contains(string(raw), seedID) {
		t.Fatalf("expected migrated job %s in sqlite history: %s", seedID, string(raw))
	}
}

func TestEndToEndZeroCULocalRun1000AndInspectFib94(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil || !isMonorepoRoot(repoRoot) {
		t.Skipf("monorepo root not found at %q", repoRoot)
	}

	dataDir := t.TempDir()
	baseURL, tok, shutdown := startCockpitInProcess(t, "--data-dir", dataDir, "--root", repoRoot)
	defer func() { _ = shutdown() }()

	// 1. Inspect real versioned vector FibGPU/contracts/fib_94.fibc (0 CU).
	inspectReq := `{"file_id":"fib_94.fibc","source":"fibgpu_contracts","precision":7}`
	respIns, rawIns := doAuthRequest(t, http.MethodPost, baseURL+"/api/v1/fibc/inspect", tok, inspectReq)
	if respIns.StatusCode != http.StatusOK {
		t.Fatalf("inspect fib_94.fibc status=%d body=%s", respIns.StatusCode, string(rawIns))
	}
	var ins config.FibcInspectResponse
	if err := json.Unmarshal(rawIns, &ins); err != nil {
		t.Fatalf("decode inspect: %v", err)
	}
	if ins.TotalFrames != 1 || len(ins.Frames) != 1 || ins.Frames[0].N != "94" || ins.Frames[0].Bitlen != "65" {
		t.Fatalf("unexpected fib_94.fibc inspection: %+v", ins)
	}
	if len(ins.Frames[0].Residues) != 8 {
		t.Fatalf("expected 8 challenge prime residues, got %d", len(ins.Frames[0].Residues))
	}
	for _, r := range ins.Frames[0].Residues {
		if !r.OK {
			t.Fatalf("expected all 8 residues OK on fib_94.fibc, failed on prime %s", r.Prime)
		}
	}

	// 2. Refresh 0-CU discovery and pick up to 2 ready/stale local targets for a real N=1000 duel.
	respRef, rawRef := doAuthRequest(t, http.MethodPost, baseURL+"/api/v1/env/refresh", tok, "")
	if respRef.StatusCode != http.StatusOK {
		t.Fatalf("env refresh status=%d body=%s", respRef.StatusCode, string(rawRef))
	}
	var envSnap struct {
		Targets []struct {
			Info struct {
				ID runner.TargetID `json:"id"`
			} `json:"info"`
			State string `json:"state"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(rawRef, &envSnap); err != nil {
		t.Fatalf("decode env: %v", err)
	}

	preferred := []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.PolyRust, runner.PolyPy}
	readySet := make(map[runner.TargetID]bool)
	for _, ts := range envSnap.Targets {
		if ts.State == "ready" || ts.State == "stale" {
			readySet[ts.Info.ID] = true
		}
	}
	var duelTargets []runner.TargetID
	for _, id := range preferred {
		if readySet[id] {
			duelTargets = append(duelTargets, id)
			if len(duelTargets) == 2 {
				break
			}
		}
	}
	if len(duelTargets) < 2 {
		t.Skipf("fewer than 2 local targets built on this host (%v); skipping live duel", duelTargets)
	}

	runReqBytes, _ := json.Marshal(config.RunRequest{
		Mode:      "single",
		N:         "1000",
		Targets:   duelTargets,
		Format:    "bin",
		Precision: 7,
	})
	respRun, rawRun := doAuthRequest(t, http.MethodPost, baseURL+"/api/v1/runs", tok, string(runReqBytes))
	if respRun.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/v1/runs status=%d body=%s", respRun.StatusCode, string(rawRun))
	}
	var accepted struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rawRun, &accepted); err != nil || accepted.JobID == "" {
		t.Fatalf("decode accepted run: %v (%s)", err, string(rawRun))
	}

	deadline := time.Now().Add(20 * time.Second)
	var finalJob config.JobRecord
	for time.Now().Before(deadline) {
		respJob, rawJob := doAuthRequest(t, http.MethodGet, baseURL+"/api/v1/jobs/"+accepted.JobID, tok, "")
		if respJob.StatusCode == http.StatusOK {
			_ = json.Unmarshal(rawJob, &finalJob)
			if config.IsTerminalJobState(finalJob.State) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalJob.State != config.JobStateSucceeded {
		t.Fatalf("live duel N=1000 (%v) state=%q, want succeeded (results=%+v)", duelTargets, finalJob.State, finalJob.Results)
	}
	if finalJob.Parity == nil || !finalJob.Parity.Evaluated || !finalJob.Parity.Unanimous {
		t.Fatalf("live duel N=1000 parity not unanimous: %+v", finalJob.Parity)
	}
	if finalJob.TotalCUDelta != 0 {
		t.Fatalf("live local duel must consume 0 CU, got %v", finalJob.TotalCUDelta)
	}
}

func TestArchitectureDocsWiredInCLI(t *testing.T) {
	// 1. Missing architecture/atlas -> clean startup, available: false.
	dataDir1 := t.TempDir()
	baseURL1, tok1, shutdown1 := startCockpitInProcess(t, "--data-dir", dataDir1, "--root", t.TempDir())
	resp1, raw1 := doAuthRequest(t, http.MethodGet, baseURL1+"/api/v1/docs/architecture", tok1, "")
	if resp1.StatusCode != http.StatusOK || !strings.Contains(string(raw1), `"available":false`) {
		_ = shutdown1()
		t.Fatalf("missing atlas CLI check status=%d body=%s", resp1.StatusCode, string(raw1))
	}
	if code := shutdown1(); code != 0 {
		t.Fatalf("shutdown1 exit code = %d, want 0", code)
	}

	// 2. Populated architecture/atlas -> available: true and static doc served with SAMEORIGIN.
	repoRoot := t.TempDir()
	atlasDir := filepath.Join(repoRoot, "architecture", "atlas")
	if err := os.MkdirAll(atlasDir, 0o700); err != nil {
		t.Fatalf("mkdir atlas: %v", err)
	}
	if err := os.WriteFile(filepath.Join(atlasDir, "index.html"), []byte("<!doctype html><title>CLI Atlas</title>"), 0o600); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	manifest := `{"schemaVersion":1,"title":"Atlas CLI","revision":"abc","generatedAt":"2026-12-10","portalEntry":"index.html","summary":{"diagramsCount":0,"diagnosticsCount":0,"verifiedCitations":0,"analyzedFiles":0,"errors":0,"cycles":0},"diagrams":[],"diagnostics":[]}`
	if err := os.WriteFile(filepath.Join(atlasDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write manifest.json: %v", err)
	}

	dataDir2 := t.TempDir()
	baseURL2, tok2, shutdown2 := startCockpitInProcess(t, "--data-dir", dataDir2, "--root", repoRoot)
	defer func() { _ = shutdown2() }()

	resp2, raw2 := doAuthRequest(t, http.MethodGet, baseURL2+"/api/v1/docs/architecture", tok2, "")
	if resp2.StatusCode != http.StatusOK || !strings.Contains(string(raw2), `"available":true`) {
		t.Fatalf("populated atlas CLI check status=%d body=%s", resp2.StatusCode, string(raw2))
	}
	if got := resp2.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("CLI /api/v1/docs/architecture X-Frame-Options=%q, want DENY", got)
	}

	docResp, err := http.Get(baseURL2 + "/architecture-docs/index.html")
	if err != nil {
		t.Fatalf("GET /architecture-docs/index.html failed: %v", err)
	}
	docBody, _ := io.ReadAll(docResp.Body)
	_ = docResp.Body.Close()
	if docResp.StatusCode != http.StatusOK || !strings.Contains(string(docBody), "CLI Atlas") {
		t.Fatalf("CLI static doc status=%d body=%q", docResp.StatusCode, string(docBody))
	}
	if got := docResp.Header.Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("CLI /architecture-docs/index.html X-Frame-Options=%q, want SAMEORIGIN", got)
	}
}

func TestGracefulShutdownUnder1sWithActiveSSEStreams(t *testing.T) {
	dataDir := t.TempDir()
	baseURL, tok, shutdown := startCockpitInProcess(t, "--data-dir", dataDir, "--root", t.TempDir())

	openStream := func() *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, baseURL+"/api/v1/telemetry/stream", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("X-Cockpit-Token", tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("open SSE stream: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatalf("SSE stream status=%d, want 200", resp.StatusCode)
		}
		return resp
	}

	s1 := openStream()
	defer func() { _ = s1.Body.Close() }()
	s2 := openStream()
	defer func() { _ = s2.Body.Close() }()

	// Drain streams in background while open.
	go func() { _, _ = io.Copy(io.Discard, s1.Body) }()
	go func() { _, _ = io.Copy(io.Discard, s2.Body) }()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	code := shutdown()
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("graceful shutdown exit code = %d, want 0", code)
	}
	if elapsed >= time.Second {
		t.Fatalf("graceful shutdown with 2 open SSE streams took %v, want < 1s", elapsed)
	}
}

func TestIdentitiesBridgeForwardsMultiplier(t *testing.T) {
	t.Parallel()

	var requestedNs []uint64
	fetcher := func(_ context.Context, target runner.TargetID, n uint64, _ bool) (identities.TermData, error) {
		requestedNs = append(requestedNs, n)
		// Compute F(n) iteratively for small n.
		a, b := big.NewInt(0), big.NewInt(1)
		for range n {
			next := new(big.Int).Add(a, b)
			a, b = b, next
		}
		var buf bytes.Buffer
		if err := fibc.EncodeFrame(&buf, n, a); err != nil {
			return identities.TermData{}, err
		}
		_, val, sum, err := fibc.ReadBigInt(bytes.NewReader(buf.Bytes()))
		if err != nil {
			return identities.TermData{}, err
		}
		return identities.TermData{
			N:        n,
			TargetID: target,
			Summary:  sum,
			Exact:    val,
		}, nil
	}

	bridge := &identitiesBridge{adapter: identities.NewAdapterWithFetcher(nil, nil, fetcher)}
	out, err := bridge.RunCheck(context.Background(), "job-mult", api.IdentitiesCheckRequest{
		N:          "7",
		Identities: []string{identities.IdentityDivisibility},
		Targets:    []string{string(runner.FibCPUFast), string(runner.PolyGo)},
		Multiplier: 5,
	}, nil)
	if err != nil {
		t.Fatalf("RunCheck(multiplier=5): %v", err)
	}
	resList, ok := out.([]identities.IdentityResult)
	if !ok || len(resList) != 1 || !resList[0].OK {
		t.Fatalf("unexpected RunCheck result: %#v", out)
	}
	if len(requestedNs) != 2 || requestedNs[0] != 7 || requestedNs[1] != 35 {
		t.Fatalf("expected terms [7, 35] for n=7 m=5, got %v", requestedNs)
	}
	if !strings.Contains(resList[0].Detail, "m=5") {
		t.Fatalf("expected detail mentioning m=5, got %q", resList[0].Detail)
	}
}
