package fibcpugpu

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

func setupTestFibCPUGPURepo(t *testing.T, goos string) (*discovery.Service, *fibcapi.FileStore, string) {
	t.Helper()
	repoDir := t.TempDir()
	buildDir := filepath.Join(repoDir, "FibCPUGPU", "build")
	if err := os.MkdirAll(buildDir, 0o700); err != nil {
		t.Fatalf("mkdir FibCPUGPU/build: %v", err)
	}
	exe := ""
	if goos == "windows" {
		exe = ".exe"
	}
	for _, name := range []string{"fibcpugpu" + exe, "fibcpugpu-cpu" + exe, "fibcpugpu-cuda"} {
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

func TestAdapterFibCPUGPUExecuteAndExpert(t *testing.T) {
	t.Parallel()

	disc, fs, _ := setupTestFibCPUGPURepo(t, "windows")

	var rawFIBC bytes.Buffer
	if err := fibc.EncodeFrame(&rawFIBC, 10, big.NewInt(55)); err != nil {
		t.Fatalf("EncodeFrame(10): %v", err)
	}

	var specs []proc.CommandSpec
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		specs = append(specs, spec)
		if len(spec.Args) == 0 {
			return proc.ExecResult{ExitCode: 2}, nil
		}
		sub := spec.Args[0]
		if stderrHandler != nil {
			_ = stderrHandler(strings.NewReader("[fibcpugpu] preflight check ok\n[fibcpugpu] compute step\n[fibcpugpu] challenge proof ok\n"))
		}
		switch sub {
		case "calc":
			if idx := slices.Index(spec.Args, "-o"); idx >= 0 && idx+1 < len(spec.Args) && !slices.Contains(spec.Args, "--zstd") {
				_ = os.WriteFile(spec.Args[idx+1], rawFIBC.Bytes(), 0o600)
			}
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"calc","n":10,"engine":"cuda-3p64","memory_mode":"spill-odirect","vram_tier":"C(ii-b)","bitlen":6,"num_limbs":1,"sha256":"f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b","sci":"5.500000e+01","verified":true,"challenge_primes_count":8,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"output_path":"","compute_ms":1.5,"verify_ms":0.2,"wall_ms":12.1}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		case "list":
			if idx := slices.Index(spec.Args, "-o"); idx >= 0 && idx+1 < len(spec.Args) && !slices.Contains(spec.Args, "--zstd") {
				_ = os.WriteFile(spec.Args[idx+1], rawFIBC.Bytes(), 0o600)
			}
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"list","engine":"cuda-3p64","memory_mode":"ram","format":"bin","count":1,"dag_nodes":4,"max_live_nodes":2,"dag_savings_pct":25.0,"items":[{"n":10,"bitlen":6,"num_limbs":1,"sha256":"f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b","sci":"5.500000e+01","verified":true}],"total_bytes":32,"output_path":"","compute_ms":1.1,"verify_ms":0.1,"wall_ms":9.5}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		case "doctor":
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"doctor","ok":true,"host":{"os":"windows","cpu_cores":24,"mem_total_bytes":68150000000,"mem_available_bytes":54600000000,"gpu_name":"RTX 5080","vram_free_bytes":16000000000,"nvme_free_bytes":500000000000,"memory_mode_100b":"ram","wslconfig_recommended":false},"checks":[{"id":"cpu_worker","ok":true,"detail":"ok"},{"id":"cuda_worker","ok":true,"detail":"ok"}]}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		case "range", "stride":
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"` + sub + `","engine":"cpu-l1tiled","memory_mode":"ram","start":0,"end":100,"step":1,"format":"digest","count":101,"last_bitlen":68,"last_sci":"3.542248e+20","total_bits":3500,"digest":{"xor64":"333619808cff5251","sum64":"b7eb922561bfad01","indexed_mix_xor64":"08f1cd11d953930b"},"output_path":"","seed_ms":0.1,"step_ms":0.2,"compute_ms":0.3,"wall_ms":1.4}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		case "stream":
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"stream","engine":"cuda-stream","start":0,"end":1000000000,"format":"digest","modulus":"2^64","precision":null,"count":1000000001,"digest":{"xor64":"3842418d9a953901","sum64":"163988fb2b152357","indexed_mix_xor64":"a6f22a1ff7a18d24"},"fallback_bf512_count":0,"output_path":"","compute_ms":10.0,"wall_ms":120.0}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		case "bench":
			if stdoutHandler != nil {
				out := `{"schema_version":1,"command":"bench","calibrate":true,"memory_mode":"ram","profile_path":".fibcpugpu_calibration.json","calibrated_at":"2026-12-13T12:00:00Z","ttl_days":7,"host_signature":{"os":"windows","arch":"amd64","cpu_model":"Core Ultra 9 275HX","cpu_cores":24,"gpu_name":"RTX 5080","vram_bytes":17179869184},"thresholds":{"auto_cuda_min_n":50000000,"toom3_limbs":256,"ntt_limbs_24t":8192},"abba_tours":3,"confidence_score":0.92}`
				_ = stdoutHandler(strings.NewReader(out))
			}
		}
		return proc.ExecResult{ExitCode: 0, Duration: 5 * time.Millisecond}, nil
	}

	adp := NewAdapterWithDeps(disc, fs, "windows", fakeRun)
	sink := &recordingSink{}

	// 1. Single calc (fibcpugpu:cuda with spill + export_bin + decimal preview)
	calcRes := adp.Execute(t.Context(), "job-fg-calc", config.RunRequest{
		Mode:      "single",
		N:         "10",
		Format:    "bin",
		Precision: 7,
		ExportBin: true,
		FibCPUGPU: &config.FibCPUGPUOptions{Spill: "auto"},
	}, runner.FibCPUGPUCUDA, sink)
	if calcRes.Status != "succeeded" || calcRes.MemoryMode != "spill-odirect" || calcRes.VRAMTier != "C(ii-b)" {
		t.Fatalf("calc unexpected result: %+v", calcRes)
	}
	if calcRes.DecimalPreview != "55" || calcRes.CUDelta != 0 || calcRes.ExportFileID == "" {
		t.Fatalf("calc preview/export mismatch: %+v", calcRes)
	}

	// 2. List CSV on fibcpugpu:cuda with export_bin + export_zstd
	threads := 8
	listZstRes := adp.Execute(t.Context(), "job-fg-list", config.RunRequest{
		Mode:       "list",
		ListSpec:   "10",
		Format:     "bin",
		ExportBin:  true,
		ExportZstd: true,
		FibCPUGPU:  &config.FibCPUGPUOptions{Threads: &threads},
	}, runner.FibCPUGPUCUDA, sink)
	if listZstRes.Status != "succeeded" || !strings.HasSuffix(listZstRes.ExportFileID, ".fibc.zst") {
		t.Fatalf("list zstd unexpected result: %+v", listZstRes)
	}

	// 3. Doctor
	doc, err := adp.Doctor(t.Context())
	if err != nil || !doc.OK || doc.Host.MemoryMode100B != "ram" || len(doc.Checks) != 2 {
		t.Fatalf("Doctor unexpected: doc=%+v err=%v", doc, err)
	}

	// 4. Range + Stride + Stream + Calibrate
	rng, err := adp.RunRange(t.Context(), "job-fg-range", RangeRequest{Start: "0", End: "100", Format: "digest"}, sink)
	if err != nil || rng.Digest == nil || rng.Digest.XOR64 != "333619808cff5251" {
		t.Fatalf("RunRange unexpected: %+v err=%v", rng, err)
	}
	strd, err := adp.RunStride(t.Context(), "job-fg-stride", StrideRequest{Start: "0", End: "100", Step: "7", Format: "digest"}, sink)
	if err != nil || strd.Command != "stride" {
		t.Fatalf("RunStride unexpected: %+v err=%v", strd, err)
	}
	stm, err := adp.RunStream(t.Context(), "job-fg-stream", StreamRequest{Start: "0", End: "1000000000", Engine: "cuda", Format: "digest"}, sink)
	if err != nil || stm.Digest == nil || stm.Digest.XOR64 != "3842418d9a953901" || stm.CUDelta != 0 {
		t.Fatalf("RunStream unexpected: %+v err=%v", stm, err)
	}
	cal, err := adp.RunCalibrate(t.Context(), "job-fg-cal", CalibrateRequest{Engine: "auto"}, sink)
	if err != nil || cal.Thresholds == nil || cal.Thresholds.AutoCUDAMinN != "50000000" {
		t.Fatalf("RunCalibrate unexpected: %+v err=%v", cal, err)
	}

	// 5. Verify stderr phases emitted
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
	for _, want := range []string{"preflight", "compute", "challenge"} {
		if !slices.Contains(phases, want) {
			t.Errorf("missing SSE phase %q in %v", want, phases)
		}
	}
}
