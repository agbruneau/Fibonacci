package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/api"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/discovery"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

func TestCLIFlagsVersionAndLoopbackGuard(t *testing.T) {
	t.Parallel()

	// --version prints version and exits 0.
	var out, errBuf bytes.Buffer
	if rc := run(t.Context(), []string{"--version"}, &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "cockpit") {
		t.Fatalf("--version rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	// Non-loopback bind address exits 2 (SEC-CKP-01).
	for _, bad := range []string{"0.0.0.0:8787", "192.168.1.10:8787", "example.com:8787"} {
		out.Reset()
		errBuf.Reset()
		if rc := run(t.Context(), []string{"--addr", bad}, &out, &errBuf); rc != domain.ExitUsage {
			t.Errorf("--addr %s rc=%d, want 2", bad, rc)
		}
	}

	// Positional arg exits 2; --help exits 0; bad flag exits 2.
	if rc := run(t.Context(), []string{"extra"}, &out, &errBuf); rc != domain.ExitUsage {
		t.Errorf("positional arg rc=%d, want 2", rc)
	}
	if rc := run(t.Context(), []string{"--unknown-flag"}, &out, &errBuf); rc != domain.ExitUsage {
		t.Errorf("unknown flag rc=%d, want 2", rc)
	}
	if rc := run(t.Context(), []string{"--help"}, &out, &errBuf); rc != domain.ExitOK {
		t.Errorf("--help rc=%d, want 0", rc)
	}

	// Helpers resolveRepoRoot (#8), resolveBuildMetadata (#18), resolveDataDir, and invalid data-dir error branch.
	tmp := t.TempDir()
	var warnBuf bytes.Buffer
	if got, rErr := resolveRepoRoot(tmp, &warnBuf); rErr != nil || got != tmp || !strings.Contains(warnBuf.String(), "warning:") {
		t.Errorf("resolveRepoRoot explicit without engine dirs = (%q, %v) warn=%q", got, rErr, warnBuf.String())
	}
	if _, rErr := resolveRepoRoot(filepath.Join(tmp, "does-not-exist"), &warnBuf); rErr == nil {
		t.Error("#8 expected error for nonexistent explicit --repo-root")
	}
	if rc := run(t.Context(), []string{"--repo-root", filepath.Join(tmp, "does-not-exist")}, &out, &errBuf); rc != domain.ExitUsage {
		t.Errorf("#8 nonexistent --repo-root rc=%d, want 2", rc)
	}
	if got, rErr := resolveRepoRoot("", nil); rErr != nil || got == "" {
		t.Errorf("resolveRepoRoot auto = (%q, %v)", got, rErr)
	}
	if ver, rev := resolveBuildMetadata("1.2.3", "abc1234"); ver != "1.2.3" || rev != "abc1234" {
		t.Errorf("#18 resolveBuildMetadata explicit = (%q, %q)", ver, rev)
	}
	if ver, _ := resolveBuildMetadata("0.1.0-dev", "unknown"); ver == "" {
		t.Error("#18 resolveBuildMetadata fallback returned empty version")
	}
	if got, err := resolveDataDir(""); err != nil || got == "" {
		t.Errorf("resolveDataDir default = (%q, %v)", got, err)
	}
	blockFile := filepath.Join(tmp, "file")
	if err := os.WriteFile(blockFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rc := run(t.Context(), []string{"--addr", "127.0.0.1:0", "--data-dir", blockFile}, &out, &errBuf); rc != 1 {
		t.Errorf("expected rc=1 for file data-dir, got %d", rc)
	}
	if walkUpForMonorepo(tmp) != "" {
		t.Error("expected empty walkUpForMonorepo on isolated TempDir")
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		bin, args := buildOpenURLCommand(goos, "http://127.0.0.1:8787/")
		if bin == "" || len(args) == 0 {
			t.Errorf("buildOpenURLCommand(%s) returned empty", goos)
		}
	}

	// #15: runSupervisedBuild runs a local command cleanly and reports non-zero exit.
	if err := runSupervisedBuild(t.Context(), false, "", "go", []string{"version"}, nil, func(_, _ string) {}); err != nil {
		t.Errorf("#15 runSupervisedBuild(go version) failed: %v", err)
	}
	if err := runSupervisedBuild(t.Context(), false, "", "go", []string{"nonexistent-subcommand-xyz"}, nil, nil); err == nil {
		t.Error("#15 runSupervisedBuild expected error on invalid subcommand")
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestServerLiveStartupAndGracefulShutdown(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var out, errBuf syncBuffer
	done := make(chan int, 1)
	go func() {
		// #6: leading/trailing whitespace in --addr is canonicalized before net.Listen.
		done <- run(ctx, []string{"--addr", " 127.0.0.1:0 ", "--data-dir", t.TempDir()}, &out, &errBuf)
	}()

	// Wait for startup banner to print the ephemeral loopback URL.
	deadline := time.Now().Add(5 * time.Second)
	var url string
	for time.Now().Before(deadline) {
		line := out.String()
		if idx := strings.Index(line, "http://127.0.0.1:"); idx >= 0 {
			rest := line[idx:]
			if sp := strings.IndexByte(rest, ' '); sp > 0 {
				url = rest[:sp]
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if url == "" {
		cancel()
		t.Fatalf("server failed to print URL; out=%q err=%q", out.String(), errBuf.String())
	}

	resp, err := http.Get(url + "api/v1/health")
	if err != nil {
		cancel()
		t.Fatalf("GET health failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		cancel()
		t.Fatalf("health unexpected: status=%d body=%s", resp.StatusCode, body)
	}

	cancel()
	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatalf("graceful shutdown rc=%d err=%q", rc, errBuf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}

func TestParallelShutdownUnder3SecondsWithOpenSSEStream(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var out, errBuf syncBuffer
	done := make(chan int, 1)
	go func() {
		// #6: leading/trailing whitespace in --addr is canonicalized before net.Listen.
		done <- run(ctx, []string{"--addr", " 127.0.0.1:0 ", "--data-dir", t.TempDir()}, &out, &errBuf)
	}()

	deadline := time.Now().Add(5 * time.Second)
	var baseURL string
	for time.Now().Before(deadline) {
		line := out.String()
		if idx := strings.Index(line, "http://127.0.0.1:"); idx >= 0 {
			rest := line[idx:]
			if sp := strings.IndexByte(rest, ' '); sp > 0 {
				baseURL = rest[:sp]
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if baseURL == "" {
		cancel()
		t.Fatalf("server failed to print URL; out=%q err=%q", out.String(), errBuf.String())
	}

	indexResp, err := http.Get(baseURL)
	if err != nil {
		cancel()
		t.Fatalf("GET index: %v", err)
	}
	indexBytes, _ := io.ReadAll(indexResp.Body)
	_ = indexResp.Body.Close()

	var token string
	const needle = `name="cockpit-token" content="`
	if idx := bytes.Index(indexBytes, []byte(needle)); idx >= 0 {
		rest := indexBytes[idx+len(needle):]
		if end := bytes.IndexByte(rest, '"'); end > 0 {
			token = string(rest[:end])
		}
	}
	if token == "" {
		cancel()
		t.Fatalf("failed to extract cockpit-token from %q", string(indexBytes))
	}

	sseReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL+"api/v1/events", http.NoBody)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	sseReq.Header.Set(api.TokenHeaderName, token)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		cancel()
		t.Fatalf("open SSE stream: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()
	buf := make([]byte, 64)
	if _, rErr := sseResp.Body.Read(buf); rErr != nil {
		cancel()
		t.Fatalf("read initial SSE bytes: %v", rErr)
	}

	shutdownStart := time.Now()
	cancel()
	select {
	case rc := <-done:
		elapsed := time.Since(shutdownStart)
		if rc != 0 {
			t.Fatalf("shutdown rc=%d err=%q", rc, errBuf.String())
		}
		if elapsed >= 3*time.Second {
			t.Fatalf("ISS-04b violated: shutdown with open SSE stream took %v (>= 3s)", elapsed)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for parallel shutdown with open SSE stream")
	}
}

// TestRealLocalEnginesIntegration exercises the full wired FibCockpit backend
// at 0 CU against real CPU/ (fibcalc) and GPU/ (fibtitan) binaries and
// GPU/contracts/fib_94.fibc: compute F(0)/F(93)/F(94)/F(100000), synced
// --merkle-chunk 16M, cross-engine compare-certs, verify (both verifiers),
// plan, ticket download, history JSON/CSV, and Colab 400 consent guards.
func TestRealLocalEnginesIntegration(t *testing.T) {
	t.Parallel()

	repoRoot := walkUpForMonorepo(".")
	if repoRoot == "" {
		t.Skip("monorepo root with CPU/GPU/Colab not found")
	}

	fibCalcBin, fibTitanBin := ensureRealLocalBinaries(t, repoRoot)

	dataDir := t.TempDir()
	artMgr, err := artifacts.Open(dataDir, repoRoot)
	if err != nil {
		t.Fatalf("artifacts.Open: %v", err)
	}
	t.Cleanup(func() { _ = artMgr.Close() })

	histStore, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = histStore.Close() })

	var ov adapters.BinaryOverrides
	if runtime.GOOS == "windows" {
		ov.FibCalcWin = fibCalcBin
		ov.FibTitanWin = fibTitanBin
	} else {
		ov.FibCalcWSL = fibCalcBin
		ov.FibTitanWSL = fibTitanBin
	}

	runner := adapters.New(repoRoot, artMgr).WithTestConfig(runtime.GOOS, nil, ov)
	discSvc := discovery.New(repoRoot)
	sseHub := api.NewSSEHub()
	sched := scheduler.New(scheduler.Config{
		Executor:  runner,
		Builder:   discSvc,
		Artifacts: artMgr,
		Store:     histStore,
		Events:    sseHub,
	})
	t.Cleanup(func() { _ = sched.Shutdown(context.Background()) })

	srv, err := api.NewServer(api.Config{
		Version:   "integ-test",
		Token:     "integ-token-0cu",
		Runner:    runner,
		Scheduler: sched,
		Discovery: discSvc,
		Artifacts: artMgr,
		Store:     histStore,
		SSE:       sseHub,
	})
	if err != nil {
		t.Fatalf("api.NewServer: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// 1. Real plan on F(100000) and infeasible GPU plan both return HTTP 200.
	planResp := apiJSONRequest[domain.PlanResponseDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/plan", `{"n":"100000","targets":["cpu:fibcalc","gpu:inproc"]}`, http.StatusOK)
	if planResp.Bitlen != 69424 || planResp.GPU == nil || !planResp.GPU.OK {
		t.Fatalf("unexpected real plan F(100000): %+v", planResp)
	}

	// 2. Real verify on GPU/contracts/fib_94.fibc with BOTH fibtitan and fibcalc (including boundary_sha256).
	vTitan := apiJSONRequest[domain.VerifyResponseDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/verify", `{"scope":"contracts","id":"fib_94.fibc","verifier":"fibtitan"}`, http.StatusOK)
	if !vTitan.OK || vTitan.Status != domain.ProofVerifiedEndToEnd || vTitan.N == nil || *vTitan.N != 94 {
		t.Fatalf("real fibtitan verify fib_94.fibc failed: %+v", vTitan)
	}
	vCalc := apiJSONRequest[domain.VerifyResponseDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/verify", `{"scope":"contracts","id":"fib_94.fibc","verifier":"fibcalc"}`, http.StatusOK)
	if !vCalc.OK || vCalc.Status != domain.ProofVerifiedEndToEnd || vCalc.BoundarySHA256 == "" {
		t.Fatalf("real fibcalc verify fib_94.fibc failed: %+v", vCalc)
	}

	// 3. Real multi-engine compute jobs on F(0), F(93), F(94), and F(100_000) with synced --merkle-chunk 16M.
	var cpuCertID94, gpuCertID94 string
	for _, nStr := range []string{"0", "93", "94", "100000"} {
		created := apiJSONRequest[domain.JobDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
			`{"n":"`+nStr+`","merkle_chunk":"16M","targets":[{"target_id":"cpu:fibcalc","cpu_algo":"fast"},{"target_id":"gpu:inproc"}]}`,
			http.StatusAccepted)
		finished := pollJobDone(t, ts.URL, srv.Token(), created.JobID)
		if finished.Status != domain.JobStatusCompleted || len(finished.Targets) != 2 {
			t.Fatalf("F(%s) job failed: %+v", nStr, finished)
		}
		tCPU, tGPU := finished.Targets[0], finished.Targets[1]
		if tCPU.FIBCSHA256 == "" || tCPU.FIBCSHA256 != tGPU.FIBCSHA256 {
			t.Fatalf("F(%s) fibc_sha256 mismatch: cpu=%q gpu=%q", nStr, tCPU.FIBCSHA256, tGPU.FIBCSHA256)
		}
		if tCPU.MerkleRootSHA256 == "" || tCPU.MerkleRootSHA256 != tGPU.MerkleRootSHA256 {
			t.Fatalf("F(%s) merkle_root mismatch (D5): cpu=%q gpu=%q", nStr, tCPU.MerkleRootSHA256, tGPU.MerkleRootSHA256)
		}
		if nStr == "94" {
			cpuCertID94 = tCPU.CertArtifactID
			gpuCertID94 = tGPU.CertArtifactID
		}
	}

	// 3b. Real CPU v6.0.0 -algo all + -sequence pair cross-checked against gpu:inproc on N=94.
	pairCreated := apiJSONRequest[domain.JobDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
		`{"n":"94","sequence":"pair","merkle_chunk":"16M","targets":[{"target_id":"cpu:fibcalc","cpu_algo":"all","memory_limit":"4G"},{"target_id":"gpu:inproc"}]}`,
		http.StatusAccepted)
	pairDone := pollJobDone(t, ts.URL, srv.Token(), pairCreated.JobID)
	if pairDone.Status != domain.JobStatusCompleted || len(pairDone.Targets) != 2 {
		t.Fatalf("pair(94) job failed: %+v", pairDone)
	}
	pCPU, pGPU := pairDone.Targets[0], pairDone.Targets[1]
	if pCPU.FIBCSHA256 == "" || pCPU.FIBCSHA256 != pGPU.FIBCSHA256 || pCPU.LUCCSHA256 == "" || pCPU.LUCCSHA256 != pGPU.LUCCSHA256 {
		t.Fatalf("pair(94) hash mismatch: cpu=(%q,%q) gpu=(%q,%q)", pCPU.FIBCSHA256, pCPU.LUCCSHA256, pGPU.FIBCSHA256, pGPU.LUCCSHA256)
	}
	if pCPU.LucasIdentityOK == nil || !*pCPU.LucasIdentityOK {
		t.Fatalf("pair(94) CPU lucas_identity_ok expected true: %+v", pCPU)
	}

	// 4. Real cross-engine compare-certs (fibcalc cert vs fibtitan cert -> MATCH).
	cmp := apiJSONRequest[domain.CompareCertsResponseDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/compare-certs",
		`{"left_scope":"certs","left_id":"`+cpuCertID94+`","right_scope":"certs","right_id":"`+gpuCertID94+`"}`,
		http.StatusOK)
	if !cmp.Match || cmp.Status != "MATCH" {
		t.Fatalf("real cross-engine compare-certs F(94) failed: %+v", cmp)
	}

	// 5. Real ticket download of emitted cert.
	tk := apiJSONRequest[domain.DownloadTicketDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/artifacts/certs/"+cpuCertID94+"/ticket", "", http.StatusOK)
	dlResp, err := http.Get(ts.URL + tk.DownloadURL)
	if err != nil {
		t.Fatalf("ticket download failed: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || !strings.Contains(string(dlBytes), `"cert_version"`) {
		t.Fatalf("ticket download unexpected: code=%d len=%d", dlResp.StatusCode, len(dlBytes))
	}

	// 6. Real history contains all 5 completed compute jobs.
	hist := apiJSONRequest[domain.HistoryDTO](t, ts.URL, srv.Token(), http.MethodGet, "/api/v1/history", "", http.StatusOK)
	if hist.Total != 5 {
		t.Fatalf("expected 5 compute jobs in history, got %d", hist.Total)
	}

	// 7. 0-CU Colab safety & retired CPU flag guards (400).
	apiJSONRequest[domain.APIErrorDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
		`{"n":"100","targets":[{"target_id":"colab:gpu","gpu_tier":"L4"}]}`, http.StatusBadRequest)
	apiJSONRequest[domain.APIErrorDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
		`{"n":"100","targets":[{"target_id":"colab:gpu","gpu_tier":"T4","confirm_spend_cu":true}]}`, http.StatusBadRequest)
	apiJSONRequest[domain.APIErrorDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
		`{"n":"100","targets":[{"target_id":"cpu:fibcalc","cpu_algo":"fft"}]}`, http.StatusBadRequest)
	apiJSONRequest[domain.APIErrorDTO](t, ts.URL, srv.Token(), http.MethodPost, "/api/v1/jobs",
		`{"n":"100","targets":[{"target_id":"cpu:fibcalc","calibrate":true}]}`, http.StatusBadRequest)
}

func ensureRealLocalBinaries(t *testing.T, repoRoot string) (fibCalcBin, fibTitanBin string) {
	t.Helper()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpBins := t.TempDir()

	candCalc := filepath.Join(repoRoot, "CPU", "build", "fibcalc"+ext)
	if _, err := os.Stat(candCalc); err == nil {
		fibCalcBin = candCalc
	} else {
		fibCalcBin = filepath.Join(tmpBins, "fibcalc"+ext)
		cmd := exec.CommandContext(t.Context(), "go", "build", "-C", filepath.Join(repoRoot, "CPU"), "-o", fibCalcBin, "./cmd/fibcalc")
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		if out, bErr := cmd.CombinedOutput(); bErr != nil {
			t.Fatalf("build temp fibcalc: %v\n%s", bErr, out)
		}
	}

	candTitan := filepath.Join(repoRoot, "GPU", "build", "fibtitan"+ext)
	if _, err := os.Stat(candTitan); err == nil {
		fibTitanBin = candTitan
	} else {
		fibTitanBin = filepath.Join(tmpBins, "fibtitan"+ext)
		cmd := exec.CommandContext(t.Context(), "go", "build", "-C", filepath.Join(repoRoot, "GPU"), "-o", fibTitanBin, "./cmd/fibtitan")
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		if out, bErr := cmd.CombinedOutput(); bErr != nil {
			t.Fatalf("build temp fibtitan: %v\n%s", bErr, out)
		}
	}
	return fibCalcBin, fibTitanBin
}

func apiJSONRequest[T any](t *testing.T, baseURL, token, method, path, body string, wantStatus int) T {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(api.TokenHeaderName, token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status=%d want=%d body=%s", method, path, resp.StatusCode, wantStatus, raw)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s %s: %v (raw=%s)", method, path, err, raw)
	}
	return out
}

func pollJobDone(t *testing.T, baseURL, token, jobID string) domain.JobDTO {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		j := apiJSONRequest[domain.JobDTO](t, baseURL, token, http.MethodGet, "/api/v1/jobs/"+jobID, "", http.StatusOK)
		if j.Status == domain.JobStatusCompleted || j.Status == domain.JobStatusFailed || j.Status == domain.JobStatusCanceled {
			return j
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s", jobID)
	return domain.JobDTO{}
}
