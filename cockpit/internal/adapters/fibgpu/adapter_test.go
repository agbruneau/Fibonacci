package fibgpu

import (
	"bytes"
	"context"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
	"github.com/klauspost/compress/zstd"
)

type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	jobID     string
	eventType string
	payload   any
}

func (s *recordingSink) Publish(jobID, eventType string, payload any) {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{jobID: jobID, eventType: eventType, payload: payload})
	s.mu.Unlock()
}

func setupTestFibGPURepo(t *testing.T, goos string) (*discovery.Service, *fibcapi.FileStore, string) {
	t.Helper()
	repoDir := t.TempDir()
	buildDir := filepath.Join(repoDir, "FibGPU", "build")
	if err := os.MkdirAll(buildDir, 0o700); err != nil {
		t.Fatalf("mkdir FibGPU/build: %v", err)
	}
	for _, name := range []string{"fibgpu", "fibgpu.exe", "fib_flint", "fib_cuda"} {
		if err := os.WriteFile(filepath.Join(buildDir, name), []byte("stub"), 0o700); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}

	disc := discovery.NewServiceWithDeps(repoDir, goos, "amd64",
		func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
			if spec.Bin == "wsl" {
				return "MemAvailable:   32768000 kB\n", "", 0, nil
			}
			if spec.Bin == "nvidia-smi" {
				return "RTX 5080, 570.0, 16384, 15000\n", "", 0, nil
			}
			return "", "", 0, nil
		},
		func(file string) (string, error) {
			if file == "wsl" || file == "nvidia-smi" {
				return "/usr/bin/" + file, nil
			}
			return "", os.ErrNotExist
		},
	)
	disc.Refresh(t.Context())

	fs, err := fibcapi.NewFileStore(filepath.Join(t.TempDir(), ".cockpit-data"), repoDir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })
	return disc, fs, repoDir
}

func TestFibGPUAdapterOSRoutingAndZstdVerifyFallback(t *testing.T) {
	t.Parallel()

	disc, fs, repoDir := setupTestFibGPURepo(t, "windows")

	// 1. Under Windows: local `run` routes through WSL2 (`wsl -e <ToWSLPath>/FibGPU/build/fibgpu`) and tracks phases.
	var capturedRunSpec proc.CommandSpec
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		capturedRunSpec = spec
		if stderrHandler != nil {
			_ = stderrHandler(strings.NewReader("[fibgpu] preflight checks ok\n[fibgpu] compute cuda-ntt\n[fibgpu] challenge 8 primes verified\n"))
		}
		if stdoutHandler != nil {
			jsonOut := `{"schema_version":2,"n":94,"engine":"cuda-ntt","target":"local","accelerator":"local","bitlen":65,"num_limbs":2,"sha256":"4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc","sci":"1.974027e+19","max_roe":null,"verified":true,"challenge_primes_count":8,"cassini_ok":true,"doubling_ok":true,"fibcpu_cross_check":true,"compute_ms":1.25,"verify_ms":0.35,"wall_ms":12.4,"cu_delta":0}`
			_ = stdoutHandler(strings.NewReader(jsonOut))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 12 * time.Millisecond}, nil
	}

	adp := NewAdapterWithDeps(disc, fs, "windows", fakeRun, func(string) (string, error) { return "", os.ErrNotExist })
	sink := &recordingSink{}

	res := adp.Execute(t.Context(), "job-gpu-1", config.RunRequest{
		Mode:      "single",
		N:         "94",
		Format:    "bin",
		Precision: 7,
	}, runner.FibGPUCudaNTT, sink)

	if res.Status != "succeeded" {
		t.Fatalf("Execute status=%q code=%s msg=%s", res.Status, res.ErrorCode, res.ErrorMessage)
	}
	if !capturedRunSpec.IsWSL || capturedRunSpec.Bin != "wsl" {
		t.Fatalf("expected WSL routing on Windows, got IsWSL=%v Bin=%q", capturedRunSpec.IsWSL, capturedRunSpec.Bin)
	}
	wantWSLBin := runner.ToWSLPath(filepath.Join(repoDir, "FibGPU", "build", "fibgpu"))
	if len(capturedRunSpec.Args) < 2 || capturedRunSpec.Args[0] != "-e" || capturedRunSpec.Args[1] != wantWSLBin {
		t.Fatalf("unexpected WSL args: %v (want -e %s ...)", capturedRunSpec.Args, wantWSLBin)
	}
	if res.CUDelta != 0 || res.Bitlen != "65" || res.Sci != "1.974027e+19" {
		t.Errorf("unexpected run metrics: %+v", res)
	}
	if res.Proof == nil || !res.Proof.Verified || res.Proof.CassiniOK == nil || !*res.Proof.CassiniOK {
		t.Errorf("unexpected proof: %+v", res.Proof)
	}

	// Verify stderr phase state machine emitted preflight, compute, challenge.
	var phases []string
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.eventType == "target.phase" {
			if m, ok := ev.payload.(map[string]any); ok {
				if p, ok := m["phase"].(string); ok {
					phases = append(phases, p)
				}
			}
		}
	}
	sink.mu.Unlock()
	for _, wantPhase := range []string{"preflight", "compute", "challenge"} {
		if !slices.Contains(phases, wantPhase) {
			t.Errorf("missing phase %q in emitted phases %v", wantPhase, phases)
		}
	}

	// K02: cuda-cufft in list mode is cleanly rejected before spawning subprocess.
	listRes := adp.Execute(t.Context(), "job-k02", config.RunRequest{
		Mode:     "list",
		ListSpec: "0..10",
		Format:   "bin",
	}, runner.FibGPUCudaCuFFT, nil)
	if listRes.Status != "failed" || listRes.ErrorCode != config.ErrUsage {
		t.Errorf("cuda-cufft list got status=%q code=%q, want failed/ERR_USAGE", listRes.Status, listRes.ErrorCode)
	}

	// 2. Under Windows: VerifyFile on raw .fibc uses native fibgpu.exe (IsWSL=false).
	var rawFIBC bytes.Buffer
	if err := fibc.EncodeFrame(&rawFIBC, 10, big.NewInt(55)); err != nil {
		t.Fatalf("EncodeFrame(10): %v", err)
	}
	rawPath := filepath.Join(t.TempDir(), "fib_10.fibc")
	if err := os.WriteFile(rawPath, rawFIBC.Bytes(), 0o600); err != nil {
		t.Fatalf("write raw fibc: %v", err)
	}

	var verifySpecs []proc.CommandSpec
	var stagedTmpPath string
	fakeVerifyRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		verifySpecs = append(verifySpecs, spec)
		targetArg := spec.Args[len(spec.Args)-1]
		if strings.HasPrefix(targetArg, fs.TmpDir()) {
			stagedTmpPath = targetArg
			// Verify the staged temp file is indeed decompressed FIBC matching rawFIBC.
			data, rErr := os.ReadFile(targetArg)
			if rErr != nil || !bytes.Equal(data, rawFIBC.Bytes()) {
				t.Errorf("staged decompressed file mismatch (err=%v)", rErr)
			}
		}
		if stdoutHandler != nil {
			out := `{"schema_version":2,"file":"fib_10.fibc","n":10,"bitlen":6,"num_limbs":1,"sha256":"f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b","sci":"5.500000e+01","verified":true,"challenge_primes_count":8,"fibcpu_cross_check":true,"parity_ok":true,"verify_ms":0.42}`
			_ = stdoutHandler(strings.NewReader(out))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 2 * time.Millisecond}, nil
	}

	verifyAdp := NewAdapterWithDeps(disc, fs, "windows", fakeVerifyRun, func(string) (string, error) {
		return "", os.ErrNotExist // simulate zstd.exe absent on Windows PATH (K01/Q05)
	})

	rawOut, err := verifyAdp.VerifyFile(t.Context(), rawPath, true, false)
	if err != nil {
		t.Fatalf("VerifyFile(raw): %v", err)
	}
	if rawOut.UsedPureGoZstd || !rawOut.Verified || rawOut.N != "10" {
		t.Errorf("unexpected raw VerifyOutput: %+v", rawOut)
	}
	if verifySpecs[0].IsWSL || !strings.HasSuffix(verifySpecs[0].Bin, "fibgpu.exe") {
		t.Errorf("expected native fibgpu.exe for raw verify, got IsWSL=%v Bin=%q", verifySpecs[0].IsWSL, verifySpecs[0].Bin)
	}
	if slices.Contains(verifySpecs[0].Args, "--no-fibcpu") {
		t.Errorf("did not expect --no-fibcpu when noFibCPU=false: %v", verifySpecs[0].Args)
	}

	// VerifyFile with noFibCPU=true must forward --no-fibcpu to fibgpu verify.
	if _, err := verifyAdp.VerifyFile(t.Context(), rawPath, false, true); err != nil {
		t.Fatalf("VerifyFile(noFibCPU=true): %v", err)
	}
	if !slices.Contains(verifySpecs[1].Args, "--no-fibcpu") {
		t.Errorf("expected --no-fibcpu in args when noFibCPU=true, got %v", verifySpecs[1].Args)
	}

	// 3. Under Windows without zstd.exe: VerifyFile on .fibc.zst decompresses via fibcapi into tmp/, verifies, and removes temp in defer!
	var zstBuf bytes.Buffer
	enc, _ := zstd.NewWriter(&zstBuf)
	_, _ = enc.Write(rawFIBC.Bytes())
	_ = enc.Close()

	zstPath := filepath.Join(t.TempDir(), "fib_10.fibc.zst")
	if err := os.WriteFile(zstPath, zstBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write zst fibc: %v", err)
	}

	zstOut, err := verifyAdp.VerifyFile(t.Context(), zstPath, true, false)
	if err != nil {
		t.Fatalf("VerifyFile(zst fallback): %v", err)
	}
	if !zstOut.UsedPureGoZstd || !zstOut.Verified || zstOut.N != "10" {
		t.Errorf("unexpected zst fallback VerifyOutput: %+v", zstOut)
	}
	if stagedTmpPath == "" {
		t.Fatal("expected pure-Go zstd fallback to stage decompressed file in tmp/")
	}
	if _, statErr := os.Stat(stagedTmpPath); !os.IsNotExist(statErr) {
		t.Errorf("expected staged temp file %q to be removed in defer, statErr=%v", stagedTmpPath, statErr)
	}

	// 4. Verify executeList emits target.progress.bytes_streamed as decimal ASCII string (Q24).
	listSink := &recordingSink{}
	listAdp := NewAdapterWithDeps(disc, fs, "windows", func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		if stdoutHandler != nil {
			if err := stdoutHandler(bytes.NewReader(rawFIBC.Bytes())); err != nil {
				return proc.ExecResult{ExitCode: 1}, err
			}
		}
		return proc.ExecResult{ExitCode: 0, Duration: 2 * time.Millisecond}, nil
	}, nil)
	listBinRes := listAdp.Execute(t.Context(), "job-list-bytes", config.RunRequest{
		Mode:     "list",
		ListSpec: "10",
		Format:   "bin",
	}, runner.FibGPUCudaNTT, listSink)
	if listBinRes.Status != "succeeded" {
		t.Fatalf("executeList failed: %+v", listBinRes)
	}
	sawListProgress := false
	listSink.mu.Lock()
	for _, ev := range listSink.events {
		if ev.eventType == "target.progress" {
			sawListProgress = true
			m, _ := ev.payload.(map[string]any)
			if bs, ok := m["bytes_streamed"].(string); !ok || bs == "" {
				t.Errorf("fibgpu target.progress.bytes_streamed expected decimal ASCII string, got %T (%v)", m["bytes_streamed"], m["bytes_streamed"])
			}
		}
	}
	listSink.mu.Unlock()
	if !sawListProgress {
		t.Errorf("expected target.progress event during fibgpu list bin")
	}
}
