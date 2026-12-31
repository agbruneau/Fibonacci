package adapters_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

// TestHelperProcess serves as a fast self-contained child process for real
// RunProcess tests on Windows and Linux without spawning external shells.
func TestHelperProcess(t *testing.T) {
	idx := slices.Index(os.Args, "--")
	if idx < 0 || idx+1 >= len(os.Args) {
		return
	}
	switch os.Args[idx+1] {
	case "echo":
		fmt.Fprintln(os.Stdout, "hello-out")
		fmt.Fprintln(os.Stderr, "hello-err")
		os.Exit(0)
	case "exit3":
		fmt.Fprintln(os.Stderr, "verify mismatch")
		os.Exit(3)
	case "sleep":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "env":
		for _, kv := range os.Environ() {
			fmt.Fprintln(os.Stdout, kv)
		}
		os.Exit(0)
	}
}

func openArtifactsForTest(t *testing.T) *artifacts.Manager {
	t.Helper()
	mgr, err := artifacts.Open(t.TempDir(), "")
	if err != nil {
		t.Fatalf("artifacts.Open: %v", err)
	}
	t.Cleanup(func() {
		if cErr := mgr.Close(); cErr != nil {
			t.Errorf("artifacts.Close: %v", cErr)
		}
	})
	return mgr
}

func TestLineCapWriterAndProgressParser(t *testing.T) {
	t.Parallel()

	var streamed []string
	w := adapters.NewLineCapWriter(func(line string) {
		streamed = append(streamed, line)
	})
	_, _ = w.Write([]byte("first\r\nsecond"))
	w.Flush()
	if len(streamed) != 2 || streamed[0] != "first" || streamed[1] != "second" {
		t.Fatalf("unexpected lines: %v", streamed)
	}

	// Oversized line truncation.
	longLine := strings.Repeat("x", adapters.MaxLineBytes+50) + "\n"
	_, _ = w.Write([]byte(longLine))
	lines := w.Lines()
	if !strings.HasSuffix(lines[len(lines)-1], "...[truncated]") {
		t.Errorf("expected truncation suffix, got len=%d", len(lines[len(lines)-1]))
	}
	// Eviction beyond MaxRetainedLogBytes.
	chunk := strings.Repeat("a", 2048) + "\n"
	for range 200 {
		_, _ = w.Write([]byte(chunk))
	}
	if len(w.Joined()) > adapters.MaxRetainedLogBytes+4096 {
		t.Errorf("retained logs exceeded cap: %d", len(w.Joined()))
	}

	// Worker progress parser.
	phase, step, total, ms, ok := adapters.ParseWorkerProgressLine("[worker] phase=takahashi step=12/40 elapsed=345ms")
	if !ok || phase != "takahashi" || step != 12 || total != 40 || ms != 345 {
		t.Fatalf("ParseWorkerProgressLine failed: %q %d/%d %d %v", phase, step, total, ms, ok)
	}
	if _, _, _, _, ok := adapters.ParseWorkerProgressLine("random log line"); ok {
		t.Error("expected non-progress line to return ok=false")
	}
}

func TestNormalizeExitCodeMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		engine string
		code   int
		ctxErr error
		stderr string
		reason string
		want   string
	}{
		{domain.EngineCPU, 0, nil, "", "", domain.ErrCodeOK},
		{domain.EngineCPU, 1, nil, "io fail", "", domain.ErrCodeRuntimeIO},
		{domain.EngineCPU, 2, nil, "", "", domain.ErrCodeTimeout},
		{domain.EngineCPU, 3, nil, "", "", domain.ErrCodeVerifyFailed},
		{domain.EngineCPU, 4, nil, "memory-limit exceeded", "", domain.ErrCodePreflightRAM},
		{domain.EngineCPU, 4, nil, "insufficient disk space", "", domain.ErrCodePreflightDisk},
		{domain.EngineCPU, 4, nil, "bad flag", "", domain.ErrCodeUsage},
		{domain.EngineCPU, 130, nil, "", "", domain.ErrCodeCanceled},
		{domain.EngineCPU, -1, context.Canceled, "", "", domain.ErrCodeCanceled},
		{domain.EngineCPU, -1, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},

		{domain.EngineGPU, 0, nil, "", "", domain.ErrCodeOK},
		{domain.EngineGPU, 2, nil, "", "", domain.ErrCodeUsage},
		{domain.EngineGPU, 3, nil, "", "", domain.ErrCodeVerifyFailed},
		{domain.EngineGPU, 4, nil, "native worker not found", "", domain.ErrCodeBinaryMissing},
		{domain.EngineGPU, 4, nil, "spill fs 9p rejected", "", domain.ErrCodePreflightDisk},
		{domain.EngineGPU, 4, nil, "insufficient RAM", "", domain.ErrCodePreflightRAM},
		{domain.EngineGPU, 4, nil, "unknown io", "", domain.ErrCodeRuntimeIO},
		{domain.EngineGPU, 5, context.Canceled, "", "", domain.ErrCodeCanceled},
		{domain.EngineGPU, 5, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},

		{domain.EngineColab, 0, nil, "", "", domain.ErrCodeOK},
		{domain.EngineColab, 2, nil, "", "", domain.ErrCodeUsage},
		{domain.EngineColab, 3, nil, "", "", domain.ErrCodeVerifyFailed},
		{domain.EngineColab, 4, nil, "gcloud adc scope missing", "", domain.ErrCodeAuthColab},
		{domain.EngineColab, 4, nil, "quota exhausted", "", domain.ErrCodeQuotaColab},
		{domain.EngineColab, 4, nil, "requires --allow-unmeasured", "", domain.ErrCodeUnmeasuredRange},
		{domain.EngineColab, 4, nil, "nvcc toolchain missing", "", domain.ErrCodeToolchainMissing},
		{domain.EngineColab, 4, nil, "binary not found", "", domain.ErrCodeBinaryMissing},
		{domain.EngineColab, 4, nil, "/tmp disk full", "", domain.ErrCodePreflightDisk},
		{domain.EngineColab, 4, nil, "vm ram too low", "", domain.ErrCodePreflightRAM},
		{domain.EngineColab, 4, nil, "transport failed", "", domain.ErrCodeRuntimeIO},
		{domain.EngineColab, 5, context.Canceled, "", "", domain.ErrCodeCanceled},
		{domain.EngineColab, 5, nil, "", "", domain.ErrCodeTimeout},
		{"other", 1, context.Canceled, "", "", domain.ErrCodeCanceled},
		{"other", 1, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},
		{"other", 1, nil, "", "", domain.ErrCodeRuntimeIO},
	}

	for _, tc := range cases {
		got := adapters.NormalizeExitCode(tc.engine, tc.code, tc.ctxErr, tc.stderr, tc.reason)
		if got != tc.want {
			t.Errorf("NormalizeExitCode(%s, %d, %v, %q) = %q, want %q", tc.engine, tc.code, tc.ctxErr, tc.stderr, got, tc.want)
		}
	}
}

func TestArgBuildersEnforcePRDContracts(t *testing.T) {
	t.Parallel()

	// CPU single N: explicit -algo, -timeout, pure decimal -n, -merkle-chunk 16M, NO -d.
	cpuReq := domain.CreateJobRequestDTO{N: "100K", Precision: 12, ChallengePrimes: 20}
	cpuSpec := domain.TargetSpecDTO{
		TargetID:          domain.TargetCPUFibCalc,
		MemoryLimit:       "4G",
		GCControl:         "aggressive",
		Threshold:         1024,
		FFTThreshold:      2048,
		StrassenThreshold: 512,
	}
	cpuArgs := adapters.BuildFibCalcArgs(cpuReq, cpuSpec, 100000, "/tmp/c.cert.json", "")
	if slices.Contains(cpuArgs, "-d") {
		t.Errorf("fibcalc args must never include -d: %v", cpuArgs)
	}
	for _, retired := range []string{"-calibrate", "-auto-calibrate", "-calibration-profile"} {
		if slices.Contains(cpuArgs, retired) {
			t.Errorf("fibcalc args must never include retired flag %s: %v", retired, cpuArgs)
		}
	}
	for _, pair := range [][2]string{{"-algo", "fast"}, {"-n", "100000"}, {"-format", "sci"}, {"-merkle-chunk", "16M"}, {"-cert-out", "/tmp/c.cert.json"}, {"-strassen-threshold", "512"}} {
		idx := slices.Index(cpuArgs, pair[0])
		if idx < 0 || idx+1 >= len(cpuArgs) || cpuArgs[idx+1] != pair[1] {
			t.Errorf("expected %s %s in %v", pair[0], pair[1], cpuArgs)
		}
	}

	// CPU list & range modes: MUST NOT pass -cert-out and MUST canonicalize suffixes to strict base-10 decimal.
	listArgs := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{List: "0, 1, 1K"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 0, "/tmp/c.cert.json", "")
	if slices.Contains(listArgs, "-cert-out") {
		t.Errorf("fibcalc -list must not pass -cert-out: %v", listArgs)
	}
	if !containsPair(listArgs, "-list", "0,1,1000") {
		t.Errorf("fibcalc -list must canonicalize to strict decimal: %v", listArgs)
	}
	rangeArgs := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{Range: "10..1K"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 0, "/tmp/c.cert.json", "")
	if slices.Contains(rangeArgs, "-cert-out") || !containsPair(rangeArgs, "-range", "10..1000") {
		t.Errorf("fibcalc -range must omit -cert-out and canonicalize to strict decimal: %v", rangeArgs)
	}

	// GPU default D-08 vs opt-in export (-o NEVER combined with --format sci, NEVER -q).
	phFalse := false
	gpuArgsSci := adapters.BuildFibTitanArgs(
		domain.CreateJobRequestDTO{N: "100", Precision: 10, ChallengePrimes: 24},
		domain.TargetSpecDTO{TargetID: domain.TargetGPUCUDA, Compact: "sb2", LeafLimbs: "64", PunchHole: &phFalse, CheckpointPolicy: "half", KeepCheckpoints: true, Threads: 8},
		"calc", "100", "cuda",
		adapters.FibTitanRunPaths{SpillDir: "/var/tmp/fibcockpit/spill/j1", CertOutPath: "/mnt/c/c.cert.json"},
	)
	if slices.Contains(gpuArgsSci, "-q") || slices.Contains(gpuArgsSci, "-o") {
		t.Errorf("fibtitan D-08 must not pass -q or -o: %v", gpuArgsSci)
	}
	if !slices.Contains(gpuArgsSci, "--no-punch-hole") || !slices.Contains(gpuArgsSci, "--merkle-chunk") {
		t.Errorf("missing expected flags in %v", gpuArgsSci)
	}

	gpuArgsBin := adapters.BuildFibTitanArgs(
		domain.CreateJobRequestDTO{N: "100", ExportFIBC: true},
		domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc},
		"calc", "100", "inproc",
		adapters.FibTitanRunPaths{OutputPath: "/tmp/out.fibc", CertOutPath: "/tmp/c.cert.json"},
	)
	if slices.Contains(gpuArgsBin, "--format") {
		t.Errorf("fibtitan with -o must not combine --format sci: %v", gpuArgsBin)
	}

	// Colab args: --yes-spend-cu, --merkle-chunk 16M, --burn-rate, clamped timeout.
	rate := 2.0
	maxCU := 5.0
	colabArgs := adapters.BuildFibColabArgs(
		domain.CreateJobRequestDTO{N: "1M", TimeoutSec: 9999, Precision: 12, ChallengePrimes: 20},
		domain.TargetSpecDTO{
			TargetID:         domain.TargetColabCrossVerify,
			GPUTier:          "T4",
			ConfirmSpendCU:   true,
			MaxCU:            &maxCU,
			BurnRate:         &rate,
			FallbackTier:     true,
			FallbackCPU:      true,
			HighMem:          true,
			AllowUnmeasured:  true,
			RemoteFIBCVerify: true,
			ColabCheckpoint:  true,
			KeepSession:      true,
			CPUAlgo:          "fast",
			LeaseFile:        "leases.json",
		},
		1_000_000, "fc-ckp-abc", "/tmp/col.cert.json",
	)
	if !slices.Contains(colabArgs, "--yes-spend-cu") || !slices.Contains(colabArgs, "3000s") || !slices.Contains(colabArgs, "16M") {
		t.Errorf("unexpected colab args: %v", colabArgs)
	}

	// WSL supervised command uses python3 -I and embedded script (0 shell).
	wslBin, wslArgs := adapters.BuildWSLSupervisedCommand("", "/mnt/c/GPU/build/fibtitan", []string{"calc", "10"}, []string{"/var/tmp/fibcockpit/spill/j1"}, adapters.DefaultWSLGracePeriod)
	if wslBin != "wsl.exe" || !slices.Contains(wslArgs, "/usr/bin/python3") || !slices.Contains(wslArgs, "-I") || !strings.Contains(adapters.WSLSupervisorScript(), "os.killpg") {
		t.Errorf("unexpected WSL supervisor command: %s %v", wslBin, wslArgs)
	}
}

func TestRunProcessRealSubprocess(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	// Success run capturing stdout and stderr.
	var gotOut, gotErr []string
	res := adapters.RunProcess(t.Context(), adapters.ProcessSpec{
		Bin:           exe,
		Args:          []string{"-test.run=^TestHelperProcess$", "--", "echo"},
		Mode:          adapters.ProcessModeLocal,
		CaptureStdout: true,
		OnStdoutLine:  func(l string) { gotOut = append(gotOut, l) },
		OnStderrLine:  func(l string) { gotErr = append(gotErr, l) },
	})
	if res.ExitCode != 0 || res.Err != nil || !strings.Contains(string(res.Stdout), "hello-out") || !strings.Contains(res.Stderr, "hello-err") {
		t.Fatalf("unexpected echo result: %+v", res)
	}
	if len(gotOut) == 0 || len(gotErr) == 0 {
		t.Errorf("callbacks missed output: out=%v err=%v", gotOut, gotErr)
	}

	// Non-zero exit code propagation.
	res3 := adapters.RunProcess(t.Context(), adapters.ProcessSpec{
		Bin:  exe,
		Args: []string{"-test.run=^TestHelperProcess$", "--", "exit3"},
		Mode: adapters.ProcessModeLocal,
	})
	if res3.ExitCode != 3 {
		t.Errorf("expected exit 3, got %d (err=%v)", res3.ExitCode, res3.Err)
	}

	// Cancellation kills sleeping child cleanly.
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	resKill := adapters.RunProcess(ctx, adapters.ProcessSpec{
		Bin:  exe,
		Args: []string{"-test.run=^TestHelperProcess$", "--", "sleep"},
		Mode: adapters.ProcessModeLocal,
	})
	if resKill.ExitCode == 0 {
		t.Error("expected canceled sleep process to fail")
	}
}

func TestRunnerDoctorPlanExecuteVerifyCompare(t *testing.T) {
	t.Parallel()
	art := openArtifactsForTest(t)
	tmpRepo := t.TempDir()

	// Seed a certificate for verify & compare tests.
	sampleCert := `{"cert_version":"1.1","protocol_version":4,"engine":"inproc","regime":"R0","n":94,"bitlen":65,"limbs":2,"fibc_sha256":"4ceedd99","boundary_sha256":"bbbb","low_limbs":[1,2],"top_limbs":[3],"sci":"1.974027e+19","sci_precision":7,"parent_cassini_ok":true,"step_mod_ok":true,"challenge_primes":[7],"residues":[3],"peak_disk_bytes":0,"ram_peak_bytes":4096,"elapsed_ms":5,"local_cu_cost":0,"merkle_chunk_bytes":16777216,"merkle_root_sha256":"mmmm","cert_sha256":"cccc"}`
	if err := art.WriteCert("left.cert.json", []byte(sampleCert)); err != nil {
		t.Fatal(err)
	}
	if err := art.WriteCert("right.cert.json", []byte(sampleCert)); err != nil {
		t.Fatal(err)
	}

	var capturedSpecs []adapters.ProcessSpec
	fakeExec := func(ctx context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		capturedSpecs = append(capturedSpecs, spec)
		if spec.OnStderrLine != nil && slices.Contains(spec.Args, "calc") {
			spec.OnStderrLine("[worker] phase=ntt step=2/4 elapsed=10ms")
		}
		switch {
		case slices.Contains(spec.Args, "doctor"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"os":"linux","cpu_cores":24,"ram_total_bytes":68000000000,"ram_avail_bytes":40000000000,"spill_dir":"/var/tmp","spill_fs":"ext4","disk_free_bytes":100000000000,"disk_profile":"B","wsl2":true,"wsl_mnt_c_free_bytes":90000000000,"has_gpu":true,"gpu_name":"RTX 5080","gpu_vram_total_bytes":17000000000,"gpu_vram_free_bytes":14000000000,"cuda_worker_path":"/mnt/c/GPU/build/fibtitan-cuda","ok":true}`),
			}
		case slices.Contains(spec.Args, "auth-check"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"colab_bin":"colab","colab_version":"0.2.0","auth_mode":"adc","email":"u@example.com","missing_scopes":[],"usage_balance_cu":42.5,"usage_rate_cu_hour":3.09,"active_assignments":1,"sessions":[{"name":"fc-1","endpoint":"m-1"}],"orphan_sessions":[{"name":"fc-orph","endpoint":"m-2","orphan":true}],"ok":true}`),
			}
		case slices.Contains(spec.Args, "plan") && slices.Contains(spec.Args, "--gpu-profile"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"n":"1000000","mode":"gpu","gpu_profile":"L4","gpu_tier":"L4","regime":"R1","derived_timeout_sec":"180","burn_rate_cu_hour":3.09,"burn_rate_measured":true,"estimated_max_cu":0.19,"feasible":true,"warnings":[]}`),
			}
		case slices.Contains(spec.Args, "plan") && slices.Contains(spec.Args, "999999999999"):
			// Simulate fibtitan plan exit 4 with empty stdout (D6 / CRIT-05).
			return adapters.ProcessResult{ExitCode: 4, Stderr: "insufficient disk space", Err: errors.New("exit 4")}
		case slices.Contains(spec.Args, "plan"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"n":100000,"regime":"R1","engine":"inproc","leaf_limbs":0,"toom_chain":[],"peak_ram_bytes":65536,"peak_disk_bytes":0,"ok":true}`),
			}
		case slices.Contains(spec.Args, "calc"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"n":94,"regime":"R2","engine":"cuda","bitlen":65,"limbs":2,"fibc_sha256":"4ceedd99","boundary_sha256":"bbbb","sci":"1.974027e+19","sci_precision":7,"peak_disk_bytes":0,"ram_peak_bytes":65536,"elapsed_ms":15,"local_cu_cost":0,"disk_released":true,"certificate":{"cert_version":"1.1","merkle_root_sha256":"mmmm"}}`),
			}
		case slices.Contains(spec.Args, "list") && !slices.Contains(spec.Args, "-algo"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"targets":[10,94],"engine":"inproc","regime":"R1","peak_disk_bytes":0,"ram_peak_bytes":65536,"elapsed_ms":7,"local_cu_cost":0,"disk_released":true,"items":[{"n":10,"bitlen":6,"limbs":1,"sci":"5.5e+1","sci_precision":7,"fibc_sha256":"aa","boundary_sha256":"bb","certificate":{"cert_version":"1.1","n":10,"bitlen":6,"limbs":1,"sci":"5.5e+1"}},{"n":94,"bitlen":65,"limbs":2,"sci":"1.974027e+19","sci_precision":7,"fibc_sha256":"cc","boundary_sha256":"dd","certificate":{"cert_version":"1.1","n":94,"bitlen":65,"limbs":2,"sci":"1.974027e+19"}}]}`),
			}
		case slices.Contains(spec.Args, "probe"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"session":"fc-ckp-1","gpu_tier":"L4","gpu_name":"NVIDIA L4","ram_total_bytes":"55000000000","elapsed_ms":"1200","ok":true}`),
			}
		case slices.Contains(spec.Args, "cross-verify") || (slices.Contains(spec.Args, "run") && slices.Contains(spec.Args, "--yes-spend-cu")):
			if ctx.Err() != nil {
				return adapters.ProcessResult{ExitCode: 5, Stderr: "canceled", Err: ctx.Err()}
			}
			return adapters.ProcessResult{
				Stdout: []byte(`{"command":"cross-verify","mode":"cross-verify","bitlen":"65","limbs":"2","session":"fc-ckp-1","gpu_tier":"L4","proof_status":"REMOTE_DUAL_ENGINE_AGREEMENT","sci":"1.974027e+19","sci_precision":7,"fibc_sha256":"4ceedd99","boundary_sha256":"bbbb","merkle_root_sha256":"mmmm","ed25519_verified":true,"elapsed_ms":"2500","remote_purged":true,"ok":true,"gpu":{"engine":"cuda","regime":"R2","peak_ram_bytes":"1000","peak_disk_bytes":"0"}}`),
			}
		case slices.Contains(spec.Args, "up"):
			return adapters.ProcessResult{Stdout: []byte(`{"action":"up","session":"fc-ckp-up","endpoint":"m-1","gpu_tier":"L4","url":"https://colab.local/m-1","ok":true}`)}
		case slices.Contains(spec.Args, "url"):
			return adapters.ProcessResult{Stdout: []byte(`{"action":"url","session":"fc-ckp-up","url":"https://colab.local/m-1","ok":true}`)}
		case slices.Contains(spec.Args, "stop"):
			return adapters.ProcessResult{Stdout: []byte(`{"action":"stop","stopped_sessions":["fc-ckp-up"],"sessions":[],"ok":true}`)}
		case slices.Contains(spec.Args, "verify") && slices.Contains(spec.Args, "--json"):
			return adapters.ProcessResult{Stdout: []byte(`{"status":"VERIFIED_END_TO_END","target_kind":"fibc","verified":true,"n":94,"bitlen":65,"limbs":2,"fibc_sha256":"4ceedd99","sci":"1.974027e+19","merkle_root_sha256":"mmmm","merkle_verified":true,"ed25519_verified":false,"verify_ms":4}`)}
		case slices.Contains(spec.Args, "-compare-cert"):
			return adapters.ProcessResult{Stdout: []byte("CERT_COMPARE: MATCH (inproc vs fibcalc)\n  n : 94\n")}
		case slices.Contains(spec.Args, "-verify"):
			return adapters.ProcessResult{Stdout: []byte("CERT_CONSISTENT_NOT_E2E_PROOF: kind=cert items=1 N=94 bitlen=65 limbs=2 fibc_sha256=4ceedd99\nboundary_sha256=bbbb sci=1.974027e+19 primes=16 verify_ms=3\nmerkle_chunk_bytes=16777216 merkle_root_sha256=mmmm merkle_verified=true\ned25519_verified=true\n")}
		case slices.Contains(spec.Args, "-algo"):
			if idx := slices.Index(spec.Args, "-cert-out"); idx >= 0 && idx+1 < len(spec.Args) {
				_ = os.WriteFile(spec.Args[idx+1], []byte(sampleCert), 0o600)
			}
			return adapters.ProcessResult{Stdout: []byte("1.974027e+19\n")}
		default:
			return adapters.ProcessResult{ExitCode: 1, Err: errors.New("unhandled mock spec")}
		}
	}

	runner := adapters.New(tmpRepo, art).WithTestConfig("linux", fakeExec, adapters.BinaryOverrides{
		FibCalcWSL:  "/fake/fibcalc",
		FibTitanWSL: "/fake/fibtitan",
		FibColabWSL: "/fake/fibcolab",
		WSLBin:      "wsl.exe",
	})

	// Doctor aggregates WSL/Linux + Colab orphan warning.
	doc := runner.Doctor(t.Context())
	if doc.LocalWSL == nil || !doc.LocalWSL.OK || doc.Colab == nil || len(doc.Colab.Orphans) != 1 || len(doc.Warnings) == 0 {
		t.Fatalf("unexpected Doctor result: %+v", doc)
	}

	// Plan happy path + D6 empty-stdout non-zero plan returning structured GPUPlanDTO.
	planOK, err := runner.Plan(t.Context(), domain.PlanRequestDTO{N: "100000"})
	if err != nil || planOK.CPU == nil || planOK.GPU == nil || !planOK.GPU.OK || planOK.Colab == nil || !planOK.Colab.OK {
		t.Fatalf("unexpected Plan OK result: %+v err=%v", planOK, err)
	}
	planFailGPU, err := runner.Plan(t.Context(), domain.PlanRequestDTO{N: "999999999999", Targets: []string{domain.TargetGPUCUDA}})
	if err != nil || planFailGPU.GPU == nil || planFailGPU.GPU.OK || planFailGPU.GPU.Feasible {
		t.Fatalf("expected HTTP-200 resilient GPUPlanDTO{ok:false}, got %+v err=%v", planFailGPU, err)
	}

	// Execute CPU single + list.
	cpuRes := runner.ExecuteTarget(t.Context(), "job_cpu1", domain.CreateJobRequestDTO{N: "94"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{})
	if cpuRes.Status != domain.JobStatusCompleted || cpuRes.CertArtifactID == "" || cpuRes.BoundarySHA256 != "bbbb" {
		t.Fatalf("unexpected CPU result: %+v", cpuRes)
	}
	cpuList := runner.ExecuteTarget(t.Context(), "job_cpu2", domain.CreateJobRequestDTO{List: "0,1,94"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{})
	if cpuList.Status != domain.JobStatusCompleted || cpuList.Sci != "1.974027e+19" {
		t.Fatalf("unexpected CPU list result: %+v", cpuList)
	}

	// Execute GPU calc with progress callback + GPU list with D11 unit cert splitting.
	var gotProgress bool
	gpuRes := runner.ExecuteTarget(t.Context(), "job_gpu1", domain.CreateJobRequestDTO{N: "94"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUCUDA}, adapters.ExecutionCallbacks{
		OnProgress: func(p domain.TargetProgressDTO) {
			if p.Phase == "ntt" && p.Step == 2 && p.Total == 4 {
				gotProgress = true
			}
		},
	})
	if gpuRes.Status != domain.JobStatusCompleted || !gotProgress || gpuRes.MerkleRootSHA256 != "mmmm" {
		t.Fatalf("unexpected GPU calc result: %+v progress=%v", gpuRes, gotProgress)
	}

	gpuList := runner.ExecuteTarget(t.Context(), "job_gpu2", domain.CreateJobRequestDTO{List: "10,94"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, adapters.ExecutionCallbacks{})
	if gpuList.Status != domain.JobStatusCompleted || len(gpuList.CertArtifactIDs) != 2 {
		t.Fatalf("expected 2 split unit certs from fibtitan list, got %+v", gpuList)
	}
	if _, err := art.ResolvePath(domain.ScopeCerts, "job_gpu2_n10.cert.json"); err != nil {
		t.Errorf("missing split cert job_gpu2_n10.cert.json: %v", err)
	}

	// Execute Colab probe + cross-verify + session up/url/stop.
	var colabSession string
	probeRes := runner.ExecuteTarget(t.Context(), "job_col1", domain.CreateJobRequestDTO{N: "0"}, domain.TargetSpecDTO{TargetID: domain.TargetColabProbe, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{
		OnColabSession: func(s string) { colabSession = s },
	})
	if probeRes.Status != domain.JobStatusCompleted || !strings.HasPrefix(colabSession, "fc-ckp-") {
		t.Fatalf("unexpected Colab probe result: %+v session=%q", probeRes, colabSession)
	}
	cvRes := runner.ExecuteTarget(t.Context(), "job_col2", domain.CreateJobRequestDTO{N: "94"}, domain.TargetSpecDTO{TargetID: domain.TargetColabCrossVerify, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if cvRes.Status != domain.JobStatusCompleted || cvRes.ProofStatus != domain.ProofRemoteDualEngine {
		t.Fatalf("unexpected Colab cross-verify result: %+v", cvRes)
	}
	noConsent := runner.ExecuteTarget(t.Context(), "job_col3", domain.CreateJobRequestDTO{N: "94"}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: false}, adapters.ExecutionCallbacks{})
	if noConsent.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("expected ERR_USAGE without confirm_spend_cu, got %+v", noConsent)
	}

	upResp := runner.ColabSessionUp(t.Context(), domain.ColabSessionUpRequestDTO{GPUTier: "L4", TTLSec: 600, MaxCU: 5, ConfirmSpendCU: true})
	if !upResp.OK || upResp.Session == "" {
		t.Fatalf("ColabSessionUp failed: %+v", upResp)
	}
	urlResp := runner.ColabSessionURL(t.Context(), "fc-ckp-up")
	if !urlResp.OK || urlResp.URL == "" {
		t.Fatalf("ColabSessionURL failed: %+v", urlResp)
	}
	stopResp := runner.ColabStop(t.Context(), domain.ColabStopRequestDTO{Scope: "orphans"})
	if !stopResp.OK || len(stopResp.Stopped) != 1 {
		t.Fatalf("ColabStop failed: %+v", stopResp)
	}

	// Verify (fibtitan JSON + fibcalc key=value with boundary_sha256) and CompareCerts (NO -q!).
	vTitan := runner.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "left.cert.json", Verifier: "fibtitan"})
	if !vTitan.OK || vTitan.Status != domain.ProofVerifiedEndToEnd || vTitan.Details == nil {
		t.Fatalf("VerifyArtifact fibtitan failed: %+v", vTitan)
	}
	vCalc := runner.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "left.cert.json", Verifier: "fibcalc"})
	if !vCalc.OK || vCalc.BoundarySHA256 != "bbbb" || vCalc.Ed25519Verified == nil || !*vCalc.Ed25519Verified {
		t.Fatalf("VerifyArtifact fibcalc failed: %+v", vCalc)
	}
	cmp := runner.CompareCerts(t.Context(), domain.CompareCertsRequestDTO{
		LeftScope: domain.ScopeCerts, LeftID: "left.cert.json",
		RightScope: domain.ScopeCerts, RightID: "right.cert.json",
	})
	if !cmp.Match || cmp.Status != "MATCH" {
		t.Fatalf("CompareCerts failed: %+v", cmp)
	}

	// Verify CRIT-03: CompareCerts invoked fibcalc with -verify, -compare-cert, -machine, and NEVER -q.
	foundCmp := false
	for _, sp := range capturedSpecs {
		if slices.Contains(sp.Args, "-compare-cert") {
			foundCmp = true
			if !slices.Contains(sp.Args, "-verify") || !slices.Contains(sp.Args, "-machine") || slices.Contains(sp.Args, "-q") {
				t.Errorf("CRIT-03 violation in compare-cert args: %v", sp.Args)
			}
		}
	}
	if !foundCmp {
		t.Error("did not capture compare-cert invocation")
	}

	// Windows WSL spill routing invariant (D1): verify /var/tmp/fibcockpit/spill/<job_id>, NEVER /mnt/c!
	winMockRepo := tmpRepo
	if filepath.VolumeName(winMockRepo) == "" {
		winMockRepo = "/fake/repo"
	}
	var wslSpecs []adapters.ProcessSpec
	winRunner := adapters.New(winMockRepo, art).WithTestConfig("windows", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		wslSpecs = append(wslSpecs, spec)
		return adapters.ProcessResult{
			Stdout: []byte(`{"n":100,"regime":"R2","engine":"cuda","bitlen":69,"limbs":2,"fibc_sha256":"aa","boundary_sha256":"bb","sci":"3.54e+20","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1"}}`),
		}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})
	_ = winRunner.ExecuteTarget(t.Context(), "job_wsl1", domain.CreateJobRequestDTO{N: "100"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUCUDA, CheckpointPolicy: "half"}, adapters.ExecutionCallbacks{})
	if len(wslSpecs) != 1 || wslSpecs[0].Mode != adapters.ProcessModeWSLSupervised {
		t.Fatalf("expected WSLSupervised mode for gpu:cuda on Windows, got %+v", wslSpecs)
	}
	spillIdx := slices.Index(wslSpecs[0].Args, "--spill-dir")
	if spillIdx < 0 || wslSpecs[0].Args[spillIdx+1] != "/var/tmp/fibcockpit/spill/job_wsl1" {
		t.Errorf("D1 violation: expected ext4 /var/tmp/fibcockpit/spill/job_wsl1, got args %v", wslSpecs[0].Args)
	}
}

func TestRunnerErrorBranchesAndEdgeCases(t *testing.T) {
	t.Parallel()
	art := openArtifactsForTest(t)
	tmpRepo := t.TempDir()
	if err := art.WriteCert("a.cert.json", []byte(`{"cert_version":"1.1","n":10,"boundary_sha256":"b1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := art.WriteCert("b.cert.json", []byte(`{"cert_version":"1.1","n":10,"boundary_sha256":"b2"}`)); err != nil {
		t.Fatal(err)
	}

	failExec := func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "-compare-cert") {
			return adapters.ProcessResult{
				ExitCode: 3,
				Stdout:   []byte("CERT_COMPARE: MISMATCH (a vs b)\n  DIFF fibc_sha256 left=aa right=bb\n"),
				Stderr:   "mismatch",
				Err:      errors.New("exit 3"),
			}
		}
		return adapters.ProcessResult{ExitCode: 4, Stderr: "process failure", Err: errors.New("exit 4")}
	}

	r := adapters.New(tmpRepo, art).WithTestConfig("windows", failExec, adapters.BinaryOverrides{WSLBin: "wsl.exe"})

	// Doctor on Windows exercises both LocalWindows and LocalWSL failure warnings + emptyColabStatus.
	doc := r.Doctor(t.Context())
	if doc.LocalWindows == nil || doc.LocalWindows.OK || doc.LocalWSL == nil || doc.LocalWSL.OK || len(doc.Warnings) < 2 {
		t.Fatalf("expected failing Windows+WSL doctor warnings, got %+v", doc)
	}

	// Plan edge cases: invalid N, CPU large N + NTT Compact warning, invalid cpu_algo, GPU inproc/cuda, Colab invalid profile & failure.
	if _, err := r.Plan(t.Context(), domain.PlanRequestDTO{N: "bad"}); err == nil {
		t.Error("expected Plan error on bad N")
	}
	pLarge, err := r.Plan(t.Context(), domain.PlanRequestDTO{
		N:          "2B",
		Targets:    []string{domain.TargetCPUFibCalc, domain.TargetGPUInproc, domain.TargetGPUCPU, domain.TargetColabCPU},
		CPUAlgo:    "matrix",
		GPUProfile: "INVALID",
		ColabMode:  "cpu",
		Compact:    "sb2",
	})
	if err != nil || pLarge.CPU == nil || !pLarge.CPU.OK || len(pLarge.CPU.Warnings) == 0 || !strings.Contains(pLarge.CPU.Warnings[0], "48G") || pLarge.Colab == nil || pLarge.Colab.OK {
		t.Fatalf("unexpected large plan: %+v err=%v", pLarge, err)
	}
	pBadAlgo, err := r.Plan(t.Context(), domain.PlanRequestDTO{
		N:       "100",
		Targets: []string{domain.TargetCPUFibCalc},
		CPUAlgo: "fft",
	})
	if err != nil || pBadAlgo.CPU == nil || pBadAlgo.CPU.OK || pBadAlgo.CPU.Feasible {
		t.Fatalf("expected structured infeasible CPUPlanDTO on retired algo fft, got %+v err=%v", pBadAlgo, err)
	}

	// Unsupported target ID.
	badTarget := r.ExecuteTarget(t.Context(), "j_bad", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: "nope"}, adapters.ExecutionCallbacks{})
	if badTarget.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("expected ERR_USAGE for unsupported target, got %+v", badTarget)
	}

	// CPU error branches: invalid N, retired algo (fft/gmp), non-zero exit, canceled exit, exportFIBC.
	if res := r.ExecuteTarget(t.Context(), "j_c1", domain.CreateJobRequestDTO{N: "bad"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{}); res.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("expected CPU bad N ERR_USAGE, got %+v", res)
	}
	for _, retiredAlgo := range []string{"fft", "gmp"} {
		if res := r.ExecuteTarget(t.Context(), "j_c_badalgo", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc, CPUAlgo: retiredAlgo}, adapters.ExecutionCallbacks{}); res.ErrorCode != domain.ErrCodeUsage {
			t.Errorf("expected CPU retired algo %q ERR_USAGE, got %+v", retiredAlgo, res)
		}
	}
	if res := r.ExecuteTarget(t.Context(), "j_c2", domain.CreateJobRequestDTO{N: "10", ExportFIBC: true}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "matrix"}, adapters.ExecutionCallbacks{}); res.Status != domain.JobStatusFailed {
		t.Errorf("expected CPU matrix failure, got %+v", res)
	}
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if res := r.ExecuteTarget(cancelCtx, "j_c3", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{}); res.Status != domain.JobStatusFailed && res.Status != domain.JobStatusCanceled {
		t.Errorf("expected failed/canceled CPU, got %+v", res)
	}

	// GPU error branches: invalid input, range expansion, exportFIBC, malformed JSON.
	if res := r.ExecuteTarget(t.Context(), "j_g1", domain.CreateJobRequestDTO{N: "bad"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, adapters.ExecutionCallbacks{}); res.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("expected GPU bad N ERR_USAGE, got %+v", res)
	}
	if res := r.ExecuteTarget(t.Context(), "j_g2", domain.CreateJobRequestDTO{Range: "1..3", ExportFIBC: true}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc, CheckpointPolicy: "all"}, adapters.ExecutionCallbacks{}); res.Status != domain.JobStatusFailed {
		t.Errorf("expected GPU range fail, got %+v", res)
	}

	rBadJSON := adapters.New(tmpRepo, art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{Stdout: []byte("{bad-json")}
	}, adapters.BinaryOverrides{})
	if res := rBadJSON.ExecuteTarget(t.Context(), "j_g3", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, adapters.ExecutionCallbacks{}); res.ErrorCode != domain.ErrCodeRuntimeIO {
		t.Errorf("expected malformed GPU calc JSON error, got %+v", res)
	}
	if res := rBadJSON.ExecuteTarget(t.Context(), "j_g4", domain.CreateJobRequestDTO{List: "1,2"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, adapters.ExecutionCallbacks{}); res.ErrorCode != domain.ErrCodeRuntimeIO {
		t.Errorf("expected malformed GPU list JSON error, got %+v", res)
	}

	// Colab failure + cancel safety-net stop + session error branches.
	var stopCalled bool
	rCol := adapters.New(tmpRepo, art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "stop") {
			stopCalled = true
		}
		return adapters.ProcessResult{ExitCode: 5, Stderr: "canceled", Err: context.Canceled}
	}, adapters.BinaryOverrides{})
	cRes := rCol.ExecuteTarget(cancelCtx, "j_col_c", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if !stopCalled || cRes.Status != domain.JobStatusCanceled {
		t.Errorf("expected cancel safety-net stop and canceled status, got stop=%v res=%+v", stopCalled, cRes)
	}
	if pRes := rCol.ExecuteTarget(cancelCtx, "j_col_p", domain.CreateJobRequestDTO{N: "0"}, domain.TargetSpecDTO{TargetID: domain.TargetColabProbe, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{}); pRes.Status != domain.JobStatusCanceled {
		t.Errorf("expected canceled probe, got %+v", pRes)
	}
	if up := r.ColabSessionUp(t.Context(), domain.ColabSessionUpRequestDTO{GPUTier: "L4", TTLSec: 60, ConfirmSpendCU: false}); up.OK {
		t.Error("expected session up failure without consent")
	}
	if up := r.ColabSessionUp(t.Context(), domain.ColabSessionUpRequestDTO{GPUTier: "L4", TTLSec: 60, MaxCU: 5, HighMem: true, AllowUnmeasured: true, LeaseFile: "l.json", ConfirmSpendCU: true}); up.OK {
		t.Error("expected session up failure from failing exec")
	}
	if u := r.ColabSessionURL(t.Context(), "BAD"); u.OK {
		t.Error("expected session URL validation error")
	}
	if u := r.ColabSessionURL(t.Context(), "fc-ckp-1"); u.OK {
		t.Error("expected session URL exec error")
	}
	if st := r.ColabStop(t.Context(), domain.ColabStopRequestDTO{Scope: "single", Session: "../bad"}); st.OK {
		t.Error("expected stop bad target error")
	}
	if st := r.ColabStop(t.Context(), domain.ColabStopRequestDTO{Scope: "bad"}); st.OK {
		t.Error("expected stop bad scope error")
	}
	if st := r.ColabStop(t.Context(), domain.ColabStopRequestDTO{Scope: "all"}); st.OK {
		t.Error("expected stop exec failure")
	}

	// Verify & Compare error branches + DIFF parsing.
	if v := r.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "bad"}); v.OK {
		t.Error("expected bad verifier failure")
	}
	if v := r.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "missing.cert.json", Verifier: "fibtitan"}); v.ErrorCode != domain.ErrCodeNotFound {
		t.Errorf("expected ERR_NOT_FOUND, got %+v", v)
	}
	chkIdx := uint64(0)
	if v := r.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "fibtitan", ChallengePrimes: 16, MerkleChunk: "16M", MerkleRoot: strings.Repeat("a", 64), VerifyMerkleChunk: &chkIdx, RequireEd25519: true}); v.OK {
		t.Error("expected failing fibtitan verify")
	}
	if v := r.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "fibcalc", ChallengePrimes: 16, MerkleChunk: "16M", MerkleRoot: strings.Repeat("a", 64), RequireEd25519: true}); v.OK {
		t.Error("expected failing fibcalc verify")
	}
	cmpMis := r.CompareCerts(t.Context(), domain.CompareCertsRequestDTO{LeftScope: domain.ScopeCerts, LeftID: "a.cert.json", RightScope: domain.ScopeCerts, RightID: "b.cert.json"})
	if cmpMis.Match || cmpMis.Status != "MISMATCH" || len(cmpMis.Diffs) != 1 || cmpMis.Diffs[0].Field != "fibc_sha256" {
		t.Fatalf("expected parsed MISMATCH diff, got %+v", cmpMis)
	}
	if cmpMiss := r.CompareCerts(t.Context(), domain.CompareCertsRequestDTO{LeftScope: domain.ScopeCerts, LeftID: "missing.cert.json", RightScope: domain.ScopeCerts, RightID: "b.cert.json"}); cmpMiss.ErrorCode != domain.ErrCodeNotFound {
		t.Errorf("expected left missing ERR_NOT_FOUND, got %+v", cmpMiss)
	}
	if cmpMissR := r.CompareCerts(t.Context(), domain.CompareCertsRequestDTO{LeftScope: domain.ScopeCerts, LeftID: "a.cert.json", RightScope: domain.ScopeCerts, RightID: "missing.cert.json"}); cmpMissR.ErrorCode != domain.ErrCodeNotFound {
		t.Errorf("expected right missing ERR_NOT_FOUND, got %+v", cmpMissR)
	}

	// Nil artifacts guard on Verify & Compare.
	rNilArt := adapters.New(tmpRepo, nil)
	if v := rNilArt.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "a.cert.json"}); v.ErrorCode != domain.ErrCodeRuntimeIO {
		t.Errorf("expected nil artifacts error on Verify, got %+v", v)
	}
	if c := rNilArt.CompareCerts(t.Context(), domain.CompareCertsRequestDTO{}); c.ErrorCode != domain.ErrCodeRuntimeIO {
		t.Errorf("expected nil artifacts error on Compare, got %+v", c)
	}

	// Real subprocess cancel in ProcessModeColabCooperative mode.
	exe, exeErr := os.Executable()
	if exeErr == nil {
		cCtx, cCancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
		defer cCancel()
		cProc := adapters.RunProcess(cCtx, adapters.ProcessSpec{
			Bin:         exe,
			Args:        []string{"-test.run=^TestHelperProcess$", "--", "sleep"},
			Mode:        adapters.ProcessModeColabCooperative,
			GracePeriod: 80 * time.Millisecond,
		})
		if cProc.ExitCode == 0 {
			t.Error("expected cooperative canceled sleep process to exit non-zero")
		}
	}

	// Additional binary fallback, OnLog callback, WSL resume/export, and doctor exit-non-zero JSON coverage.
	fbRepo := t.TempDir()
	for _, rel := range []string{"CPU/fibcalc.exe", "Colab/build/fibcolab"} {
		p := filepath.Join(fbRepo, filepath.FromSlash(rel))
		if mkErr := os.MkdirAll(filepath.Dir(p), 0o700); mkErr != nil {
			t.Fatal(mkErr)
		}
		if wErr := os.WriteFile(p, []byte("bin"), 0o600); wErr != nil {
			t.Fatal(wErr)
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	certDigest := sha256.Sum256([]byte("gpu-cpu-test-cert"))
	sigMsg := make([]byte, 0, len("FIBTITAN-SIG-V1")+len(pub)+len(certDigest))
	sigMsg = append(sigMsg, "FIBTITAN-SIG-V1"...)
	sigMsg = append(sigMsg, pub...)
	sigMsg = append(sigMsg, certDigest[:]...)
	validSigHex := hex.EncodeToString(ed25519.Sign(priv, sigMsg))
	validPubHex := hex.EncodeToString(pub)
	validHashHex := hex.EncodeToString(certDigest[:])

	var logCount int
	var emitForgedSig bool
	rFB := adapters.New(fbRepo, art).WithTestConfig("windows", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if spec.OnStdoutLine != nil {
			spec.OnStdoutLine("line-out")
		}
		if spec.OnStderrLine != nil {
			spec.OnStderrLine("line-err")
		}
		if slices.Contains(spec.Args, "doctor") {
			return adapters.ProcessResult{ExitCode: 4, Stdout: []byte(`{"os":"windows","ok":true}`), Stderr: "partial fail"}
		}
		if slices.Contains(spec.Args, "calc") {
			if emitForgedSig {
				return adapters.ProcessResult{Stdout: []byte(`{"n":10,"regime":"R2","engine":"cpu","bitlen":6,"limbs":1,"fibc_sha256":"aa","sci":"5.5e+1","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1","cert_sha256":"` + validHashHex + `","ed25519_pubkey":"` + validPubHex + `","ed25519_sig":"sig"}}`)}
			}
			return adapters.ProcessResult{Stdout: []byte(`{"n":10,"regime":"R2","engine":"cpu","bitlen":6,"limbs":1,"fibc_sha256":"aa","sci":"5.5e+1","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1","cert_sha256":"` + validHashHex + `","ed25519_pubkey":"` + validPubHex + `","ed25519_sig":"` + validSigHex + `"}}`)}
		}
		return adapters.ProcessResult{Stdout: []byte(`{"ok":true}`)}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})
	_ = rFB.Doctor(t.Context())
	_ = rFB.ColabStatus(t.Context())
	_ = rFB.ExecuteTarget(t.Context(), "j_fb1", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{
		OnLog: func(_, _ string) { logCount++ },
	})
	gCPU := rFB.ExecuteTarget(t.Context(), "j_fb2", domain.CreateJobRequestDTO{N: "10", ExportFIBC: true}, domain.TargetSpecDTO{TargetID: domain.TargetGPUCPU, Resume: "prev_job", CheckpointPolicy: "half"}, adapters.ExecutionCallbacks{
		OnLog: func(_, _ string) { logCount++ },
	})
	if gCPU.Status != domain.JobStatusCompleted || gCPU.Ed25519Verified == nil || !*gCPU.Ed25519Verified {
		t.Errorf("unexpected gpu:cpu valid Ed25519 result: %+v", gCPU)
	}
	emitForgedSig = true
	gCPUForged := rFB.ExecuteTarget(t.Context(), "j_fb3", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUCPU}, adapters.ExecutionCallbacks{})
	if gCPUForged.Status != domain.JobStatusCompleted || gCPUForged.Ed25519Verified == nil || *gCPUForged.Ed25519Verified {
		t.Errorf("expected forged Ed25519 signature to report Ed25519Verified=false, got: %+v", gCPUForged)
	}
	if logCount == 0 {
		t.Error("expected OnLog callback invocations")
	}
}

func TestJ5UniversalProgressMerkleProofCheckpointsAndSSHArgs(t *testing.T) {
	t.Parallel()

	tmpRepo := t.TempDir()
	art, err := artifacts.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = art.Close() })

	// 1. CPU BuildFibCalcArgs includes -progress-stderr iff !isListOrRange && N >= 1M.
	args1M := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{N: "1M"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 1_000_000, "", "")
	if !slices.Contains(args1M, "-progress-stderr") {
		t.Errorf("expected -progress-stderr for N=1M, got %v", args1M)
	}
	argsSmall := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{N: "100"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 100, "", "")
	if slices.Contains(argsSmall, "-progress-stderr") {
		t.Errorf("did not expect -progress-stderr for N=100, got %v", argsSmall)
	}
	argsList := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{List: "1000000,2000000"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 0, "", "")
	if slices.Contains(argsList, "-progress-stderr") {
		t.Errorf("did not expect -progress-stderr for -list mode, got %v", argsList)
	}

	// 2. Universal [worker] progress emission across CPU, GPU, and Colab/SSH targets.
	var progressEvents []domain.TargetProgressDTO
	rProg := adapters.New(tmpRepo, art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if spec.OnStderrLine != nil {
			spec.OnStderrLine("[worker] phase=doubling step=10/20 elapsed=123ms")
		}
		if slices.Contains(spec.Args, "calc") {
			return adapters.ProcessResult{Stdout: []byte(`{"n":1000000,"regime":"R1","engine":"inproc","bitlen":694242,"limbs":10848,"fibc_sha256":"aa","sci":"1.95e+208987","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1"}}`)}
		}
		if slices.Contains(spec.Args, "--provider") {
			return adapters.ProcessResult{Stdout: []byte(`{"command":"run","mode":"gpu","bitlen":"694242","limbs":"10848","sci":"1.95e+208987","sci_precision":7,"fibc_sha256":"aa","proof_status":"REMOTE_CERT_CONSISTENT","ed25519_verified":true,"elapsed_ms":"200","remote_purged":true,"ok":true}`)}
		}
		return adapters.ProcessResult{Stdout: []byte("1.953282e+208987\n")}
	}, adapters.BinaryOverrides{})

	cb := adapters.ExecutionCallbacks{
		OnProgress: func(p domain.TargetProgressDTO) {
			progressEvents = append(progressEvents, p)
		},
	}
	_ = rProg.ExecuteTarget(t.Context(), "j_prog_cpu", domain.CreateJobRequestDTO{N: "1000000"}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, cb)
	_ = rProg.ExecuteTarget(t.Context(), "j_prog_gpu", domain.CreateJobRequestDTO{N: "1000000"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, cb)
	rate := 1.75
	maxUSD := 10.0
	sshRes := rProg.ExecuteTarget(t.Context(), "j_prog_ssh", domain.CreateJobRequestDTO{N: "1000000", TimeoutSec: 7200}, domain.TargetSpecDTO{
		TargetID:         domain.TargetColabGPU,
		Provider:         domain.ProviderSSH,
		SSHHost:          "10.0.0.42",
		SSHPort:          2222,
		SSHUser:          "ubuntu",
		SSHKey:           "/home/ubuntu/.ssh/id_ed25519",
		SSHKnownHosts:    "/home/ubuntu/.ssh/known_hosts",
		RemoteWorkDir:    "/var/tmp/fibcolab",
		HourlyRateUSD:    &rate,
		MaxUSD:           &maxUSD,
		ConfirmSpend:     true,
		GPUTier:          "A100",
		CheckpointPolicy: "auto",
		Resume:           "prev_run",
		FallbackCPU:      true,
		LeaseFile:        "leases.json",
	}, cb)
	if sshRes.Status != domain.JobStatusCompleted || !strings.HasPrefix(sshRes.Engine, "ssh-") {
		t.Fatalf("SSH executeColab failed: %+v", sshRes)
	}
	if len(progressEvents) != 3 {
		t.Fatalf("expected 3 universal progress events (CPU, GPU, SSH), got %d: %+v", len(progressEvents), progressEvents)
	}

	// Reject SSH execution without confirm_spend=true.
	sshNoConsent := rProg.ExecuteTarget(t.Context(), "j_ssh_no", domain.CreateJobRequestDTO{N: "100"}, domain.TargetSpecDTO{
		TargetID: domain.TargetColabGPU,
		Provider: domain.ProviderSSH,
		SSHHost:  "10.0.0.42",
	}, adapters.ExecutionCallbacks{})
	if sshNoConsent.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("SSH without confirm_spend expected ERR_USAGE, got %+v", sshNoConsent)
	}

	// BuildFibColabArgs for SSH emits --provider ssh, --yes-spend-usd, --timeout <= 43200s, and omits --yes-spend-cu.
	sshArgs := adapters.BuildFibColabArgs(domain.CreateJobRequestDTO{N: "1M", TimeoutSec: 90000}, domain.TargetSpecDTO{
		TargetID:         domain.TargetColabCrossVerify,
		Provider:         domain.ProviderSSH,
		SSHHost:          "10.0.0.42",
		SSHPort:          2222,
		SSHUser:          "ubuntu",
		SSHKey:           "/id",
		SSHKnownHosts:    "/kh",
		RemoteWorkDir:    "/mnt/nvme/fib",
		HourlyRateUSD:    &rate,
		MaxUSD:           &maxUSD,
		ConfirmSpend:     true,
		GPUTier:          "L4",
		CheckpointPolicy: "auto",
		Resume:           "ckpt1",
		FallbackCPU:      true,
		LeaseFile:        "/leases.json",
	}, 1_000_000, "fc-ssh-1", "/out.cert.json")
	for _, want := range []string{"cross-verify", "--provider", "ssh", "--ssh-host", "10.0.0.42", "--yes-spend-usd", "--timeout", "43200s", "--checkpoint-policy", "auto", "--resume"} {
		if !slices.Contains(sshArgs, want) {
			t.Errorf("BuildFibColabArgs(SSH) missing %q in %v", want, sshArgs)
		}
	}
	if slices.Contains(sshArgs, "--yes-spend-cu") {
		t.Errorf("BuildFibColabArgs(SSH) must not emit --yes-spend-cu: %v", sshArgs)
	}

	// 3. VerifyArtifact decodes merkle_proof into VerifyResponseDTO.MerkleProof.
	if wErr := art.WriteExport("sample.fibc", []byte("FIBC-stub")); wErr != nil {
		t.Fatal(wErr)
	}
	rVer := adapters.New(tmpRepo, art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{Stdout: []byte(`{"status":"VERIFIED_END_TO_END","verified":true,"n":94,"bitlen":65,"limbs":2,"fibc_sha256":"aa","sci":"1.97e+19","merkle_root_sha256":"bb","merkle_verified":true,"ed25519_verified":false,"verify_ms":5,"merkle_proof":{"chunk_index":0,"total_chunks":2,"chunk_bytes":1048576,"leaf_sha256":"11","root_sha256":"bb","siblings":[{"hash":"22","side":"right"}],"verified":true}}`)}
	}, adapters.BinaryOverrides{})
	idx0 := uint64(0)
	vResp := rVer.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{
		Scope:             domain.ScopeExports,
		ID:                "sample.fibc",
		Verifier:          "fibtitan",
		MerkleChunk:       "1M",
		VerifyMerkleChunk: &idx0,
	})
	if !vResp.OK || vResp.MerkleProof == nil || !vResp.MerkleProof.Verified || len(vResp.MerkleProof.Siblings) != 1 || vResp.MerkleProof.Siblings[0].Side != "right" {
		t.Fatalf("VerifyArtifact merkle_proof decode failed: %+v", vResp)
	}

	// 4. Local + WSL2 checkpoint inventory, resume_checkpoint_id wiring, and deletion.
	localCPDir, err := art.CreateCheckpointDir("ckpt_win_1")
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{"checkpoint_version":"fibtitan-ckpt-v1","target_n":1000000,"step_m":500000,"bit_index":18,"state_repr":"raw","state_a_sha256":"a","state_b_sha256":"b","parent_cassini_ok":true,"state_a_mod_m1":1,"state_a_mod_m2":2,"state_b_mod_m1":3,"state_b_mod_m2":4,"manifest_sha256":"m"}`
	if wErr := os.WriteFile(filepath.Join(localCPDir, "checkpoint.json"), []byte(manifest), 0o600); wErr != nil {
		t.Fatal(wErr)
	}

	var sawResumeArg string
	rCkpt := adapters.New(tmpRepo, art).WithTestConfig("windows", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "--list-checkpoints") {
			return adapters.ProcessResult{Stdout: []byte(`[{"id":"ckpt_wsl_1","target_n":2000000000000,"step_m":1000000000000,"size_bytes":4096,"created_at":"2026-12-28T13:00:00Z","signed_ed25519":true}]`)}
		}
		if slices.Contains(spec.Args, "--cleanup-only") {
			if slices.Contains(spec.Args, "/var/tmp/fibcockpit/checkpoints/ckpt_wsl_1") {
				return adapters.ProcessResult{Stdout: []byte(`{"deleted":true}`)}
			}
			return adapters.ProcessResult{Stdout: []byte(`{"deleted":false}`)}
		}
		for i := 0; i < len(spec.Args)-1; i++ {
			if spec.Args[i] == "--resume" {
				sawResumeArg = spec.Args[i+1]
			}
		}
		return adapters.ProcessResult{Stdout: []byte(`{"n":1000000,"regime":"R1","engine":"inproc","bitlen":694242,"limbs":10848,"fibc_sha256":"aa","sci":"1.95e+208987","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1"}}`)}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})

	listed, lErr := rCkpt.ListCheckpoints(t.Context())
	if lErr != nil || len(listed.Checkpoints) != 2 {
		t.Fatalf("ListCheckpoints merged = (%+v, %v), want 2", listed, lErr)
	}
	// Resume via resume_checkpoint_id on local inproc target passes local checkpoint path.
	_ = rCkpt.ExecuteTarget(t.Context(), "j_res_loc", domain.CreateJobRequestDTO{N: "1000000"}, domain.TargetSpecDTO{
		TargetID:           domain.TargetGPUInproc,
		ResumeCheckpointID: "ckpt_win_1",
	}, adapters.ExecutionCallbacks{})
	if sawResumeArg != localCPDir {
		t.Errorf("expected local --resume %q, got %q", localCPDir, sawResumeArg)
	}
	// Delete WSL checkpoint, then local checkpoint, then verify ErrNotFound + ErrInvalidID.
	if dErr := rCkpt.DeleteCheckpoint(t.Context(), "ckpt_wsl_1"); dErr != nil {
		t.Errorf("DeleteCheckpoint(ckpt_wsl_1) = %v", dErr)
	}
	if dErr := rCkpt.DeleteCheckpoint(t.Context(), "ckpt_win_1"); dErr != nil {
		t.Errorf("DeleteCheckpoint(ckpt_win_1) = %v", dErr)
	}
	if dErr := rCkpt.DeleteCheckpoint(t.Context(), "missing_id"); !errors.Is(dErr, artifacts.ErrNotFound) {
		t.Errorf("DeleteCheckpoint(missing) = %v, want ErrNotFound", dErr)
	}
	if dErr := rCkpt.DeleteCheckpoint(t.Context(), "../bad"); !errors.Is(dErr, artifacts.ErrInvalidID) {
		t.Errorf("DeleteCheckpoint(../bad) = %v, want ErrInvalidID", dErr)
	}
}

func TestJ6SequencePropagationLuccAndTitanCertV12(t *testing.T) {
	t.Parallel()

	// 1. CLI argument builders propagate -sequence / --sequence only when non-fib.
	cpuFib := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequenceFib}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 93, "", "")
	if slices.Contains(cpuFib, "-sequence") {
		t.Errorf("fib default should omit -sequence on fibcalc: %v", cpuFib)
	}
	cpuLucas := adapters.BuildFibCalcArgs(domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequenceLucas}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, 93, "", "")
	if !containsPair(cpuLucas, "-sequence", "lucas") {
		t.Errorf("expected -sequence lucas in fibcalc args: %v", cpuLucas)
	}
	gpuPair := adapters.BuildFibTitanArgs(domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequencePair}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, "calc", "93", "inproc", adapters.FibTitanRunPaths{})
	if !containsPair(gpuPair, "--sequence", "pair") {
		t.Errorf("expected --sequence pair in fibtitan args: %v", gpuPair)
	}
	colabLucas := adapters.BuildFibColabArgs(domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequenceLucas}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, 93, "fc-ckp-j6", "")
	if !containsPair(colabLucas, "--sequence", "lucas") {
		t.Errorf("expected --sequence lucas in fibcolab args: %v", colabLucas)
	}

	// 2. Plan validates sequence and forwards --sequence pair to GPU plan.
	var gpuPlanArgs []string
	rPlan := adapters.New(t.TempDir(), nil).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		gpuPlanArgs = spec.Args
		return adapters.ProcessResult{Stdout: []byte(`{"n":93,"regime":"R0","engine":"inproc","ok":true}`)}
	}, adapters.BinaryOverrides{FibTitanWSL: "/bin/fibtitan"})
	if _, err := rPlan.Plan(t.Context(), domain.PlanRequestDTO{N: "93", Sequence: "bogus"}); err == nil {
		t.Error("expected Plan to reject invalid sequence")
	}
	if _, err := rPlan.Plan(t.Context(), domain.PlanRequestDTO{N: "93", Sequence: domain.SequencePair, Targets: []string{domain.TargetGPUInproc}}); err != nil {
		t.Fatalf("Plan pair failed: %v", err)
	}
	if !containsPair(gpuPlanArgs, "--sequence", "pair") {
		t.Errorf("expected --sequence pair in fibtitan plan args: %v", gpuPlanArgs)
	}

	// 3. Execute CPU/GPU/Colab with sequence=lucas/pair decodes v1.2 fields and uses .lucc for lucas exports.
	art, err := artifacts.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = art.Close() })

	certV12 := `{"cert_version":"titancert-v1.2","protocol_version":4,"engine":"fibcalc-fast","regime":"CPU","sequence":"lucas","n":93,"lucas_bitlen":65,"lucas_limbs":2,"lucc_sha256":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd","lucas_boundary_sha256":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee","lucas_sci":"2.728039e+19","lucas_merkle_root_sha256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff","lucas_identity_ok":true,"cert_sha256":"1111111111111111111111111111111111111111111111111111111111111111"}`
	if wErr := art.WriteCert("job_j6_cpu_fibcalc.cert.json", []byte(certV12)); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := art.WriteExport("lucas_93.lucc", make([]byte, 40)); wErr != nil {
		t.Fatal(wErr)
	}

	rExec := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		switch {
		case strings.Contains(spec.Bin, "fibcalc") && slices.Contains(spec.Args, "-verify"):
			return adapters.ProcessResult{
				Stdout: []byte("CERT_CONSISTENT_NOT_E2E_PROOF: N=93 sequence=lucas lucas_bitlen=65 lucas_limbs=2 lucc_sha256=dd lucas_boundary_sha256=ee lucas_sci=2.728039e+19 lucas_merkle_root_sha256=ff lucas_identity_ok=true verify_ms=4\n"),
			}
		case strings.Contains(spec.Bin, "fibcalc"):
			return adapters.ProcessResult{Stdout: []byte("2.728039e+19\n")}
		case strings.Contains(spec.Bin, "fibtitan") && len(spec.Args) > 0 && spec.Args[0] == "verify":
			return adapters.ProcessResult{
				Stdout: []byte(`{"status":"VERIFIED_END_TO_END","target_kind":"lucc","sequence":"lucas","verified":true,"n":93,"lucas_bitlen":65,"lucas_limbs":2,"lucc_sha256":"dd","lucas_boundary_sha256":"ee","lucas_sci":"2.728039e+19","lucas_merkle_root_sha256":"ff","lucas_identity_ok":true,"merkle_verified":true,"ed25519_verified":false,"verify_ms":3}`),
			}
		case strings.Contains(spec.Bin, "fibtitan"):
			return adapters.ProcessResult{
				Stdout: []byte(`{"n":93,"regime":"R1","engine":"inproc","sequence":"lucas","lucas_bitlen":65,"lucas_limbs":2,"lucc_sha256":"dd","lucas_boundary_sha256":"ee","lucas_sci":"2.728039e+19","lucas_identity_ok":true,"disk_released":true,"certificate":{"cert_version":"titancert-v1.2","sequence":"lucas","lucas_merkle_root_sha256":"ff","lucas_identity_ok":true}}`),
			}
		default:
			return adapters.ProcessResult{
				Stdout: []byte(`{"ok":true,"sequence":"pair","bitlen":"64","limbs":"1","sci":"1.220016e+19","fibc_sha256":"aa","lucas_bitlen":"65","lucas_limbs":"2","lucas_sci":"2.728039e+19","lucc_sha256":"dd","lucas_boundary_sha256":"ee","lucas_merkle_root_sha256":"ff","lucas_identity_ok":true,"proof_status":"REMOTE_CERT_CONSISTENT","remote_purged":true,"elapsed_ms":"15"}`),
			}
		}
	}, adapters.BinaryOverrides{FibCalcWSL: "/bin/fibcalc", FibTitanWSL: "/bin/fibtitan", FibColabWSL: "/bin/fibcolab"})

	cpuRes := rExec.ExecuteTarget(t.Context(), "job_j6", domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequenceLucas, ExportFIBC: true}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{})
	if cpuRes.Status != domain.JobStatusCompleted || cpuRes.Sequence != domain.SequenceLucas || !strings.HasSuffix(cpuRes.FIBCArtifactID, ".lucc") || cpuRes.LucasSci != "2.728039e+19" || cpuRes.LucasIdentityOK == nil || !*cpuRes.LucasIdentityOK {
		t.Errorf("unexpected CPU lucas result: %+v", cpuRes)
	}

	// Fallback stdout parsing on CPU list mode for lucas and pair (no cert file emitted in list mode).
	rListSeq := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if containsPair(spec.Args, "-sequence", "pair") {
			return adapters.ProcessResult{Stdout: []byte("1.220016e+19\n2.728039e+19\n")}
		}
		return adapters.ProcessResult{Stdout: []byte("2.728039e+19\n")}
	}, adapters.BinaryOverrides{FibCalcWSL: "/bin/fibcalc"})
	cpuListLucas := rListSeq.ExecuteTarget(t.Context(), "job_j6_l", domain.CreateJobRequestDTO{List: "92,93", Sequence: domain.SequenceLucas}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{})
	if cpuListLucas.Status != domain.JobStatusCompleted || cpuListLucas.LucasSci != "2.728039e+19" {
		t.Errorf("unexpected CPU list lucas fallback: %+v", cpuListLucas)
	}
	cpuListPair := rListSeq.ExecuteTarget(t.Context(), "job_j6_p", domain.CreateJobRequestDTO{List: "93", Sequence: domain.SequencePair}, domain.TargetSpecDTO{TargetID: domain.TargetCPUFibCalc}, adapters.ExecutionCallbacks{})
	if cpuListPair.Status != domain.JobStatusCompleted || cpuListPair.Sci != "1.220016e+19" || cpuListPair.LucasSci != "2.728039e+19" {
		t.Errorf("unexpected CPU list pair fallback: %+v", cpuListPair)
	}

	gpuRes := rExec.ExecuteTarget(t.Context(), "job_j6", domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequenceLucas, ExportFIBC: true}, domain.TargetSpecDTO{TargetID: domain.TargetGPUInproc}, adapters.ExecutionCallbacks{})
	if gpuRes.Status != domain.JobStatusCompleted || gpuRes.Sequence != domain.SequenceLucas || !strings.HasSuffix(gpuRes.FIBCArtifactID, ".lucc") || gpuRes.LUCCSHA256 != "dd" || gpuRes.LucasIdentityOK == nil || !*gpuRes.LucasIdentityOK {
		t.Errorf("unexpected GPU lucas result: %+v", gpuRes)
	}

	colabRes := rExec.ExecuteTarget(t.Context(), "job_j6", domain.CreateJobRequestDTO{N: "93", Sequence: domain.SequencePair}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if colabRes.Status != domain.JobStatusCompleted || colabRes.Sequence != domain.SequencePair || colabRes.LUCCSHA256 != "dd" || colabRes.LucasIdentityOK == nil || !*colabRes.LucasIdentityOK {
		t.Errorf("unexpected Colab pair result: %+v", colabRes)
	}

	// 4. VerifyArtifact supports .lucc (fibtitan) and TitanCert v1.2 (fibcalc).
	verLucc := rExec.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeExports, ID: "lucas_93.lucc", Verifier: "fibtitan"})
	if !verLucc.OK || verLucc.Sequence != domain.SequenceLucas || verLucc.LUCCSHA256 != "dd" || verLucc.LucasSci != "2.728039e+19" || verLucc.LucasIdentityOK == nil || !*verLucc.LucasIdentityOK {
		t.Errorf("unexpected fibtitan verify .lucc result: %+v", verLucc)
	}
	verCert := rExec.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "job_j6_cpu_fibcalc.cert.json", Verifier: "fibcalc"})
	if !verCert.OK || verCert.Sequence != domain.SequenceLucas || verCert.LUCCSHA256 != "dd" || verCert.LucasBoundarySHA256 != "ee" || verCert.LucasIdentityOK == nil || !*verCert.LucasIdentityOK {
		t.Errorf("unexpected fibcalc verify v1.2 cert result: %+v", verCert)
	}
}

func containsPair(args []string, flag, val string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == val {
			return true
		}
	}
	return false
}

func TestNormalizeExitCode_CtxPriorityAndSignals(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		engine string
		code   int
		ctxErr error
		stderr string
		reason string
		want   string
	}{
		{"exit0_canceled", domain.EngineCPU, 0, context.Canceled, "", "", domain.ErrCodeCanceled},
		{"exit0_deadline", domain.EngineGPU, 0, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},
		{"exit0_colab_canceled", domain.EngineColab, 0, context.Canceled, "", "", domain.ErrCodeCanceled},
		{"exit3_cpu_canceled", domain.EngineCPU, 3, context.Canceled, "", "", domain.ErrCodeVerifyFailed},
		{"exit3_gpu_deadline", domain.EngineGPU, 3, context.DeadlineExceeded, "", "", domain.ErrCodeVerifyFailed},
		{"exit2_gpu_deadline", domain.EngineGPU, 2, context.DeadlineExceeded, "", "", domain.ErrCodeUsage},
		{"exit2_colab_canceled", domain.EngineColab, 2, context.Canceled, "", "", domain.ErrCodeUsage},
		{"exit137_oom_with_ctx", domain.EngineGPU, 137, context.DeadlineExceeded, "killed by oom-killer", "", domain.ErrCodePreflightRAM},
		{"exit137_oom_no_ctx", domain.EngineCPU, 137, nil, "Out of memory: Killed process", "", domain.ErrCodePreflightRAM},
		{"exit130_deadline", domain.EngineCPU, 130, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},
		{"exit143_deadline", domain.EngineGPU, 143, context.DeadlineExceeded, "", "", domain.ErrCodeTimeout},
		{"exit137_no_oom_deadline", domain.EngineColab, 137, context.DeadlineExceeded, "terminated", "", domain.ErrCodeTimeout},
		{"exit130_cpu_no_ctx", domain.EngineCPU, 130, nil, "", "", domain.ErrCodeCanceled},
		{"exit130_gpu_no_ctx", domain.EngineGPU, 130, nil, "", "", domain.ErrCodeCanceled},
		{"exit130_colab_no_ctx", domain.EngineColab, 130, nil, "", "", domain.ErrCodeCanceled},
		{"exit143_cpu_no_ctx", domain.EngineCPU, 143, nil, "", "", domain.ErrCodeCanceled},
		{"exit143_gpu_no_ctx", domain.EngineGPU, 143, nil, "", "", domain.ErrCodeCanceled},
		{"exit143_colab_no_ctx", domain.EngineColab, 143, nil, "", "", domain.ErrCodeCanceled},
		{"exit137_bare_cpu", domain.EngineCPU, 137, nil, "", "", domain.ErrCodeRuntimeIO},
		{"exit137_bare_gpu", domain.EngineGPU, 137, nil, "", "", domain.ErrCodeRuntimeIO},
		{"exit137_bare_colab", domain.EngineColab, 137, nil, "", "", domain.ErrCodeRuntimeIO},
		{"exit1_cpu_canceled", domain.EngineCPU, 1, context.Canceled, "", "", domain.ErrCodeCanceled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := adapters.NormalizeExitCode(tc.engine, tc.code, tc.ctxErr, tc.stderr, tc.reason)
			if got != tc.want {
				t.Errorf("NormalizeExitCode(%s, %d, %v, %q) = %q, want %q",
					tc.engine, tc.code, tc.ctxErr, tc.stderr, got, tc.want)
			}
		})
	}
}

func TestNormalizeExitCode_NoFalsePositives(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		engine string
		stderr string
		reject string
	}{
		{
			name:   "worker_progress_prefix_and_native_worker_error",
			engine: domain.EngineGPU,
			stderr: "[worker] phase=compute step=1/10 elapsed=5ms\nprotocol: native worker error",
			reject: domain.ErrCodeBinaryMissing,
		},
		{
			name:   "ram_substring_in_parameter_frame_program",
			engine: domain.EngineCPU,
			stderr: "invalid parameter frame in program",
			reject: domain.ErrCodePreflightRAM,
		},
		{
			name:   "space_and_tmp_substrings",
			engine: domain.EngineColab,
			stderr: "whitespace in /tmp/fibcolab-123",
			reject: domain.ErrCodePreflightDisk,
		},
		{
			name:   "auth_substring_in_author",
			engine: domain.EngineColab,
			stderr: "author metadata missing",
			reject: domain.ErrCodeAuthColab,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := adapters.NormalizeExitCode(tc.engine, 4, nil, tc.stderr, "")
			if got == tc.reject {
				t.Errorf("NormalizeExitCode(%s, 4, %q) = %q, false positive must not match", tc.engine, tc.stderr, got)
			}
		})
	}
}

func TestNormalizeExitCode_RealEngineSentinels(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		engine string
		exit   int
		stderr string
		want   string
	}{
		{"cpu_memory_error", domain.EngineCPU, 4, "memory error: requested 1 bytes, available 0 bytes (limit: 0)", domain.ErrCodePreflightRAM},
		{"cpu_memory_limit_parse", domain.EngineCPU, 4, `invalid memory limit "8GiB": unknown suffix`, domain.ErrCodePreflightRAM},
		{"cpu_disk_space_error", domain.EngineCPU, 4, `insufficient disk space for "/out.fibc": estimated output requires 10 GB, only 1 GB available`, domain.ErrCodePreflightDisk},
		{"gpu_ram_budget", domain.EngineGPU, 4, "sysinfo: insufficient host RAM budget", domain.ErrCodePreflightRAM},
		{"gpu_inproc_ram", domain.EngineGPU, 4, "sysinfo: inproc RAM requirement exceeds available memory", domain.ErrCodePreflightRAM},
		{"gpu_disk_budget", domain.EngineGPU, 4, "sysinfo: insufficient physical disk budget", domain.ErrCodePreflightDisk},
		{"gpu_spill_fs", domain.EngineGPU, 4, "sysinfo: spill filesystem or path rejected", domain.ErrCodePreflightDisk},
		{"gpu_worker_missing", domain.EngineGPU, 4, `protocol: worker binary not found: /build/fibtitan-cuda`, domain.ErrCodeBinaryMissing},
		{"gpu_worker_disallowed", domain.EngineGPU, 4, `protocol: worker binary disallowed by SEC-EXEC-01: "/tmp/evil"`, domain.ErrCodeBinaryMissing},
		{"colab_not_found", domain.EngineColab, 4, "colabcli: colab binary not found", domain.ErrCodeBinaryMissing},
		{"colab_auth_required", domain.EngineColab, 4, "colabcli: authentication or scopes invalid", domain.ErrCodeAuthColab},
		{"colab_quota_unavail", domain.EngineColab, 4, "colabcli: accelerator quota or capacity unavailable", domain.ErrCodeQuotaColab},
		{"colab_disk", domain.EngineColab, 4, "remoteprobe: insufficient /tmp disk space for 35 GiB safety margin", domain.ErrCodePreflightDisk},
		{"colab_ram", domain.EngineColab, 4, "remoteprobe: insufficient VM RAM for requested index and mode", domain.ErrCodePreflightRAM},
		{"colab_unmeasured", domain.EngineColab, 4, "remoteprobe: index exceeds measured CPU range (100B); pass --allow-unmeasured to proceed", domain.ErrCodeUnmeasuredRange},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := adapters.NormalizeExitCode(tc.engine, tc.exit, nil, tc.stderr, "")
			if got != tc.want {
				t.Errorf("NormalizeExitCode(%s, %d, %q) = %q, want %q", tc.engine, tc.exit, tc.stderr, got, tc.want)
			}
		})
	}
}

func TestNormalizeFailureCode_NeverOK(t *testing.T) {
	t.Parallel()

	// Direct NormalizeFailureCode guarantees non-OK even when exit=0 and ctxErr=nil.
	if got := adapters.NormalizeFailureCode(domain.EngineGPU, 0, nil, "", "", "", domain.ErrCodeVerifyFailed); got == domain.ErrCodeOK || got != domain.ErrCodeVerifyFailed {
		t.Errorf("NormalizeFailureCode fallback = %q, want %q", got, domain.ErrCodeVerifyFailed)
	}
	if got := adapters.NormalizeFailureCode(domain.EngineColab, 0, nil, domain.ErrCodeOK, "", "", ""); got == domain.ErrCodeOK || got == "" {
		t.Errorf("NormalizeFailureCode with OK structured code returned %q", got)
	}

	art := openArtifactsForTest(t)
	if err := art.WriteCert("x.cert.json", []byte(`{"cert_version":"1.1","n":10}`)); err != nil {
		t.Fatal(err)
	}

	// 1. !raw.Verified in verifyWithFibTitan with exit 0 -> ErrorCode != OK.
	rTitan := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{ExitCode: 0, Stdout: []byte(`{"status":"FAILED","verified":false}`)}
	}, adapters.BinaryOverrides{})
	vTitan := rTitan.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "x.cert.json", Verifier: "fibtitan"})
	if vTitan.OK || vTitan.ErrorCode == domain.ErrCodeOK || vTitan.ErrorCode == "" {
		t.Errorf("verifyWithFibTitan(!Verified) returned %+v", vTitan)
	}

	// 2. Empty stdout in verifyWithFibCalc with exit 0 -> OK=false and ErrorCode != OK.
	rCalc := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{ExitCode: 0, Stdout: nil}
	}, adapters.BinaryOverrides{})
	vCalc := rCalc.VerifyArtifact(t.Context(), domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "x.cert.json", Verifier: "fibcalc"})
	if vCalc.OK || vCalc.ErrorCode == domain.ErrCodeOK || vCalc.ErrorCode == "" {
		t.Errorf("verifyWithFibCalc(empty stdout) returned %+v", vCalc)
	}

	// 3. !raw.OK in colab probe & run with exit 0 -> ErrorCode != OK.
	rColab := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "probe") {
			return adapters.ProcessResult{ExitCode: 0, Stdout: []byte(`{"ok":false}`)}
		}
		return adapters.ProcessResult{ExitCode: 0, Stdout: []byte(`{"ok":false}`)}
	}, adapters.BinaryOverrides{})
	probeRes := rColab.ExecuteTarget(t.Context(), "j_p", domain.CreateJobRequestDTO{N: "0"}, domain.TargetSpecDTO{TargetID: domain.TargetColabProbe, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if probeRes.Status != domain.JobStatusFailed || probeRes.ErrorCode == domain.ErrCodeOK || probeRes.ErrorCode == "" {
		t.Errorf("colab probe !raw.OK returned %+v", probeRes)
	}
	runRes := rColab.ExecuteTarget(t.Context(), "j_r", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if runRes.Status != domain.JobStatusFailed || runRes.ErrorCode == domain.ErrCodeOK || runRes.ErrorCode == "" {
		t.Errorf("colab run !raw.OK returned %+v", runRes)
	}

	// 3b. Empty stdout or invalid JSON in colab probe & run with exit 0 -> fail-closed (ErrorCode != OK).
	for _, tc := range []struct {
		name   string
		stdout []byte
	}{
		{"empty_stdout", nil},
		{"invalid_json", []byte("{not-json")},
	} {
		rBadColab := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
			return adapters.ProcessResult{ExitCode: 0, Stdout: tc.stdout}
		}, adapters.BinaryOverrides{})
		pBad := rBadColab.ExecuteTarget(t.Context(), "j_p_"+tc.name, domain.CreateJobRequestDTO{N: "0"}, domain.TargetSpecDTO{TargetID: domain.TargetColabProbe, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
		if pBad.Status != domain.JobStatusFailed || pBad.ErrorCode != domain.ErrCodeRuntimeIO || pBad.ErrorMessage == "" {
			t.Errorf("colab probe (%s, exit=0) = %+v, want Failed/ERR_RUNTIME_IO with explicit message", tc.name, pBad)
		}
		rBad := rBadColab.ExecuteTarget(t.Context(), "j_r_"+tc.name, domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
		if rBad.Status != domain.JobStatusFailed || rBad.ErrorCode != domain.ErrCodeRuntimeIO || rBad.ErrorMessage == "" {
			t.Errorf("colab run (%s, exit=0) = %+v, want Failed/ERR_RUNTIME_IO with explicit message", tc.name, rBad)
		}
	}

	// 4. Invalid JSON in planGPU with exit 0 -> OK=false and non-OK warning code.
	rPlan := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{ExitCode: 0, Stdout: []byte("{not-json")}
	}, adapters.BinaryOverrides{})
	planResp, pErr := rPlan.Plan(t.Context(), domain.PlanRequestDTO{N: "100", Targets: []string{domain.TargetGPUInproc}})
	if pErr != nil || planResp.GPU == nil || planResp.GPU.OK || len(planResp.GPU.Warnings) == 0 || planResp.GPU.Warnings[0] == domain.ErrCodeOK {
		t.Errorf("planGPU(invalid JSON) returned %+v err=%v", planResp.GPU, pErr)
	}
}

func TestRunProcessSanitizesEnv(t *testing.T) {
	t.Setenv("FIBCALC_SEQUENCE", "lucas")
	t.Setenv("FIBTITAN_FOO", "1")
	t.Setenv("FIBCOLAB_BAR", "1")
	t.Setenv("UNRELATED_SECRET", "x")
	t.Setenv("FIBCOLAB_COLAB_BIN", "/opt/colab")
	t.Setenv("FIBCOLAB_SSH_BIN", "/usr/bin/ssh")

	base := append(os.Environ(), "=C:=C:\\secret", "NO_COLOR=1", "CLICOLOR_FORCE=1")
	sanitized := adapters.BuildSanitizedEnv(base, []string{"CUSTOM_EXTRA=yes"})

	envMap := make(map[string]string, len(sanitized))
	for _, kv := range sanitized {
		if strings.HasPrefix(kv, "=") {
			t.Errorf("Windows drive-dir entry leaked: %q", kv)
		}
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			envMap[strings.ToUpper(k)] = v
		}
	}

	for _, blocked := range []string{"FIBCALC_SEQUENCE", "FIBTITAN_FOO", "FIBCOLAB_BAR", "UNRELATED_SECRET", "NO_COLOR", "CLICOLOR_FORCE"} {
		if _, found := envMap[blocked]; found {
			t.Errorf("blocked/unrelated env var %s leaked into sanitized env", blocked)
		}
	}
	if envMap["GOTOOLCHAIN"] != "local" {
		t.Errorf("GOTOOLCHAIN = %q, want local", envMap["GOTOOLCHAIN"])
	}
	if _, ok := envMap["PATH"]; !ok {
		t.Error("expected PATH to be preserved")
	}
	if envMap["CUSTOM_EXTRA"] != "yes" {
		t.Errorf("CUSTOM_EXTRA = %q, want yes", envMap["CUSTOM_EXTRA"])
	}
	if envMap["FIBCOLAB_COLAB_BIN"] != "/opt/colab" || envMap["FIBCOLAB_SSH_BIN"] != "/usr/bin/ssh" {
		t.Errorf("expected FIBCOLAB_COLAB_BIN and FIBCOLAB_SSH_BIN preserved, got colab=%q ssh=%q", envMap["FIBCOLAB_COLAB_BIN"], envMap["FIBCOLAB_SSH_BIN"])
	}

	// Verify real RunProcess subprocess inherits sanitized env only.
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	res := adapters.RunProcess(t.Context(), adapters.ProcessSpec{
		Bin:           exe,
		Args:          []string{"-test.run=^TestHelperProcess$", "--", "env"},
		Mode:          adapters.ProcessModeLocal,
		ExtraEnv:      []string{"CUSTOM_EXTRA=yes"},
		CaptureStdout: true,
	})
	if res.ExitCode != 0 {
		t.Fatalf("env helper failed: exit=%d err=%v stderr=%s", res.ExitCode, res.Err, res.Stderr)
	}
	outStr := string(res.Stdout)
	for _, blocked := range []string{"FIBCALC_SEQUENCE=", "FIBTITAN_FOO=", "FIBCOLAB_BAR=", "UNRELATED_SECRET="} {
		if strings.Contains(outStr, blocked) {
			t.Errorf("child process saw %s in stdout", blocked)
		}
	}
	if !strings.Contains(outStr, "GOTOOLCHAIN=local") || !strings.Contains(outStr, "CUSTOM_EXTRA=yes") {
		t.Errorf("child process missing GOTOOLCHAIN=local or CUSTOM_EXTRA=yes")
	}
}

func TestColabStopCoversEveryLeaseStore(t *testing.T) {
	t.Parallel()

	art := openArtifactsForTest(t)
	leasesDir := filepath.Join(art.DataDir(), "leases")
	for _, name := range []string{"leases.json", "team.json", ".leases-123.tmp"} {
		if err := os.WriteFile(filepath.Join(leasesDir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var calls [][]string
	r := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		calls = append(calls, slices.Clone(spec.Args))
		return adapters.ProcessResult{Stdout: []byte(`{"action":"stop","stopped_sessions":["s1"],"sessions":[],"ok":true}`)}
	}, adapters.BinaryOverrides{})

	resp := r.ColabStop(t.Context(), domain.ColabStopRequestDTO{Scope: "orphans"})
	if !resp.OK {
		t.Fatalf("ColabStop(orphans) failed: %+v", resp)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 3 fibcolab stop invocations (default + 2 valid lease files), got %d: %v", len(calls), calls)
	}
	if slices.Contains(calls[0], "--lease-file") {
		t.Errorf("first invocation should target default lease store, got %v", calls[0])
	}
	want1 := filepath.Join(leasesDir, "leases.json")
	want2 := filepath.Join(leasesDir, "team.json")
	if !containsPair(calls[1], "--lease-file", want1) {
		t.Errorf("second invocation missing --lease-file %q: %v", want1, calls[1])
	}
	if !containsPair(calls[2], "--lease-file", want2) {
		t.Errorf("third invocation missing --lease-file %q: %v", want2, calls[2])
	}
	for _, c := range calls {
		if slices.Contains(c, filepath.Join(leasesDir, ".leases-123.tmp")) {
			t.Errorf("temp lease file .leases-123.tmp must be skipped: %v", c)
		}
	}
}

func TestRunnerResolvesConfinedStateFilePaths(t *testing.T) {
	t.Parallel()

	art := openArtifactsForTest(t)
	var seenColabArgs, seenSessionUpArgs []string
	r := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "up") {
			seenSessionUpArgs = slices.Clone(spec.Args)
			return adapters.ProcessResult{Stdout: []byte(`{"action":"up","session":"fc-ckp-1","ok":true}`)}
		}
		seenColabArgs = slices.Clone(spec.Args)
		return adapters.ProcessResult{Stdout: []byte(`{"ok":true,"bitlen":"6","limbs":"1","sci":"5.5e+1"}`)}
	}, adapters.BinaryOverrides{})

	colabRes := r.ExecuteTarget(t.Context(), "j_lease", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{
		TargetID:       domain.TargetColabGPU,
		GPUTier:        "L4",
		ConfirmSpendCU: true,
		LeaseFile:      "leases.json",
	}, adapters.ExecutionCallbacks{})
	if colabRes.Status != domain.JobStatusCompleted {
		t.Fatalf("Colab with LeaseFile failed: %+v", colabRes)
	}
	wantLease := filepath.Join(art.DataDir(), "leases", "leases.json")
	if !containsPair(seenColabArgs, "--lease-file", wantLease) {
		t.Errorf("expected --lease-file %q, got %v", wantLease, seenColabArgs)
	}

	upResp := r.ColabSessionUp(t.Context(), domain.ColabSessionUpRequestDTO{
		GPUTier:        "L4",
		TTLSec:         60,
		ConfirmSpendCU: true,
		LeaseFile:      "leases.json",
	})
	if !upResp.OK || !containsPair(seenSessionUpArgs, "--lease-file", wantLease) {
		t.Errorf("expected ColabSessionUp --lease-file %q, got resp=%+v args=%v", wantLease, upResp, seenSessionUpArgs)
	}

	// Reject traversal directly in ExecuteTarget even if caller bypassed API validator.
	badColab := r.ExecuteTarget(t.Context(), "j_bad_lease", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{
		TargetID:       domain.TargetColabGPU,
		GPUTier:        "L4",
		ConfirmSpendCU: true,
		LeaseFile:      "/tmp/leases.json",
	}, adapters.ExecutionCallbacks{})
	if badColab.ErrorCode != domain.ErrCodeUsage {
		t.Errorf("expected ERR_USAGE for absolute LeaseFile, got %+v", badColab)
	}
}

func resolveWSLPythonLauncher(t *testing.T) (bin string, prefixArgs []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("wsl.exe"); err != nil {
			t.Skip("wsl.exe not available on Windows")
		}
		chk := exec.CommandContext(t.Context(), "wsl.exe", "-e", "/usr/bin/python3", "--version")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Skipf("WSL /usr/bin/python3 unavailable: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return "wsl.exe", []string{"-e", "/usr/bin/python3", "-I"}
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available on host")
	}
	return py, []string{"-I"}
}

func TestWSLSupervisorGraceSecondsAndOuterMargin(t *testing.T) {
	t.Parallel()

	if adapters.DefaultWSLGracePeriod != 5*time.Second || adapters.WSLSupervisorOuterMargin != 3*time.Second {
		t.Fatalf("unexpected grace constants: default=%v margin=%v", adapters.DefaultWSLGracePeriod, adapters.WSLSupervisorOuterMargin)
	}

	// Verify BuildWSLSupervisedCommand clamping and emission before "--".
	cases := []struct {
		name  string
		grace time.Duration
		want  string
	}{
		{"colab_35s", 35 * time.Second, "35.0"},
		{"zero_default", 0, "5.0"},
		{"negative_default", -2 * time.Second, "5.0"},
		{"clamped_min", 500 * time.Millisecond, "1.0"},
		{"clamped_max", 200 * time.Second, "120.0"},
	}
	for _, tc := range cases {
		_, args := adapters.BuildWSLSupervisedCommand("", "/bin/true", []string{"arg1"}, nil, tc.grace)
		sepIdx := slices.Index(args, "--")
		graceIdx := slices.Index(args, "--grace-seconds")
		if sepIdx < 0 || graceIdx < 0 || graceIdx+1 >= sepIdx || args[graceIdx+1] != tc.want {
			t.Errorf("%s: expected --grace-seconds %s before -- in %v", tc.name, tc.want, args)
		}
	}

	// Real Python validation of --grace-seconds bounds and non-finite inputs.
	pyBin, pyPrefix := resolveWSLPythonLauncher(t)
	script := adapters.WSLSupervisorScript()
	for _, bad := range []string{"0.5", "121", "nan", "inf", "-inf", "abc"} {
		args := append(slices.Clone(pyPrefix), "-c", script, "--grace-seconds", bad, "--", "/bin/true")
		cmd := exec.CommandContext(t.Context(), pyBin, args...)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
			t.Errorf("--grace-seconds %s: got err=%v (exit=%v) out=%q, want exit 2", bad, err, exitErr, string(out))
		}
	}

	// Real end-to-end outerGrace > innerGrace check: target traps SIGTERM and sleeps 5s.
	// With GracePeriod=1s, innerGrace=1s and outerGrace=4s; Python escalates to SIGKILL
	// at ~1s (returning 128+9=137) before Go's 4s outer hard-kill fires.
	if runtime.GOOS == "windows" {
		cancelCtx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		spec := adapters.ProcessSpec{
			Bin:           "/bin/sh",
			Args:          []string{"-c", "trap '' TERM; sleep 5"},
			Mode:          adapters.ProcessModeWSLSupervised,
			GracePeriod:   1 * time.Second,
			CaptureStdout: true,
			WSLBinary:     pyBin,
		}
		res := adapters.RunProcess(cancelCtx, spec)
		if res.ExitCode != 137 {
			t.Errorf("expected wsl_supervisor SIGKILL exit 137 after 1s inner grace (< 4s outerGrace), got exit=%d err=%v stderr=%q",
				res.ExitCode, res.Err, res.Stderr)
		}
		return
	}

	// On Linux/WSL2 hosts, ProcessModeWSLSupervised is unused at runtime; verify
	// wsl_supervisor.py's stdin-EOF SIGTERM->SIGKILL escalation directly via python3.
	supArgs := append(slices.Clone(pyPrefix), "-c", script, "--grace-seconds", "1.0", "--", "/bin/sh", "-c", "trap '' TERM; sleep 5")
	supCmd := exec.CommandContext(t.Context(), pyBin, supArgs...)
	stdinPipe, pErr := supCmd.StdinPipe()
	if pErr != nil {
		t.Fatalf("stdin pipe: %v", pErr)
	}
	if sErr := supCmd.Start(); sErr != nil {
		_ = stdinPipe.Close()
		t.Fatalf("start wsl_supervisor.py: %v", sErr)
	}
	time.Sleep(250 * time.Millisecond)
	_ = stdinPipe.Close()
	wErr := supCmd.Wait()
	var supExitErr *exec.ExitError
	if !errors.As(wErr, &supExitErr) || supExitErr.ExitCode() != 137 {
		t.Errorf("expected wsl_supervisor.py SIGKILL exit 137 on stdin EOF after 1s grace, got err=%v", wErr)
	}
}

func TestWSLSupervisorRejectsIntermediateSymlinkAndReportsCleanupError(t *testing.T) {
	t.Parallel()

	pyBin, pyPrefix := resolveWSLPythonLauncher(t)
	script := adapters.WSLSupervisorScript()

	// Create unique /var/tmp/fibcockpit/test_sup_<id> in WSL/Linux and remove it on cleanup.
	tag := fmt.Sprintf("test_sup_%d", time.Now().UnixNano())
	baseDir := "/var/tmp/fibcockpit/" + tag
	outsideDir := "/var/tmp/" + tag + "_outside"
	t.Cleanup(func() {
		cleanPy := fmt.Sprintf("import shutil; shutil.rmtree(%q, ignore_errors=True); shutil.rmtree(%q, ignore_errors=True)", baseDir, outsideDir)
		args := append(slices.Clone(pyPrefix), "-c", cleanPy)
		_ = exec.CommandContext(context.Background(), pyBin, args...).Run()
	})

	// 1. Intermediate symlink rejection: /var/tmp/fibcockpit/<tag>/link -> outsideDir,
	//    probe /var/tmp/fibcockpit/<tag>/link/sub must return False and leave outsideDir intact.
	symlinkProbe := fmt.Sprintf(`
import json, os, sys
ns = {}
exec(%q, ns)
base = %q
outside = %q
os.makedirs(base, exist_ok=True)
os.makedirs(os.path.join(outside, "sub"), exist_ok=True)
link = os.path.join(base, "link")
os.symlink(outside, link)
target = link + "/sub"
allowed = ns["is_allowed_cleanup_path"](target)
deleted, errs = ns["safe_cleanup"]([target])
print(json.dumps({"allowed": allowed, "deleted": deleted, "errs": errs, "still_exists": os.path.isdir(os.path.join(outside, "sub"))}))
`, script, baseDir, outsideDir)

	args1 := append(slices.Clone(pyPrefix), "-c", symlinkProbe)
	out1, err1 := exec.CommandContext(t.Context(), pyBin, args1...).CombinedOutput()
	if err1 != nil {
		t.Fatalf("python symlink probe failed: %v\n%s", err1, out1)
	}
	var symRes struct {
		Allowed     bool     `json:"allowed"`
		Deleted     bool     `json:"deleted"`
		Errs        []string `json:"errs"`
		StillExists bool     `json:"still_exists"`
	}
	if jErr := json.Unmarshal(out1, &symRes); jErr != nil {
		t.Fatalf("decode symlink probe %q: %v", out1, jErr)
	}
	if symRes.Allowed || symRes.Deleted || !symRes.StillExists {
		t.Fatalf("intermediate symlink was not rejected safely: %+v", symRes)
	}

	// 2. safe_cleanup on an already-absent path: deleted=False, errors=[], exit=0 -> ErrNotFound preserved.
	absentPath := "/var/tmp/fibcockpit/checkpoints/absent_" + tag
	args2 := append(slices.Clone(pyPrefix), "-c", script, "--cleanup-dir", absentPath, "--cleanup-only")
	out2, err2 := exec.CommandContext(t.Context(), pyBin, args2...).CombinedOutput()
	if err2 != nil {
		t.Fatalf("--cleanup-only on absent path failed: %v\n%s", err2, out2)
	}
	var absentRes struct {
		Deleted bool     `json:"deleted"`
		Errors  []string `json:"errors"`
	}
	if jErr := json.Unmarshal(out2, &absentRes); jErr != nil {
		t.Fatalf("decode absent cleanup %q: %v", out2, jErr)
	}
	if absentRes.Deleted || len(absentRes.Errors) != 0 {
		t.Fatalf("expected {deleted:false, errors:[]}, got %+v", absentRes)
	}

	// 3. safe_cleanup on simulated OSError: deleted=False, non-empty errors, exit=1.
	osErrProbe := fmt.Sprintf(`
import os, shutil, sys
ns = {"__name__": "wsl_supervisor_test"}
exec(%q, ns)
target = %q
os.makedirs(target, exist_ok=True)
def fail_rmtree(p, *a, **kw):
    raise PermissionError(13, "Permission denied", p)
ns["shutil"].rmtree = fail_rmtree
sys.argv = ["wsl_supervisor.py", "--cleanup-dir", target, "--cleanup-only"]
sys.exit(ns["main"]())
`, script, baseDir+"/failtarget")
	args3 := append(slices.Clone(pyPrefix), "-c", osErrProbe)
	cmd3 := exec.CommandContext(t.Context(), pyBin, args3...)
	var stdout3, stderr3 strings.Builder
	cmd3.Stdout = &stdout3
	cmd3.Stderr = &stderr3
	err3 := cmd3.Run()
	var exitErr3 *exec.ExitError
	if !errors.As(err3, &exitErr3) || exitErr3.ExitCode() != 1 {
		t.Fatalf("expected exit 1 on OSError in safe_cleanup, got err=%v stdout=%q stderr=%q", err3, stdout3.String(), stderr3.String())
	}
	var failRes struct {
		Deleted bool     `json:"deleted"`
		Errors  []string `json:"errors"`
	}
	if jErr := json.Unmarshal([]byte(stdout3.String()), &failRes); jErr != nil {
		t.Fatalf("decode OSError cleanup stdout %q: %v", stdout3.String(), jErr)
	}
	if failRes.Deleted || len(failRes.Errors) == 0 {
		t.Fatalf("expected deleted=false and non-empty errors, got %+v", failRes)
	}

	// 4. Verify Runner.DeleteCheckpoint preserves ErrNotFound on absent WSL path
	//    and propagates an error (not ErrNotFound) on exit != 0 / non-empty errors.
	art := openArtifactsForTest(t)
	rAbsent := adapters.New(t.TempDir(), art).WithTestConfig("windows", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{ExitCode: 0, Stdout: []byte(`{"deleted":false,"errors":[]}`)}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})
	if dErr := rAbsent.DeleteCheckpoint(t.Context(), "absent_id"); !errors.Is(dErr, artifacts.ErrNotFound) {
		t.Errorf("DeleteCheckpoint(absent) = %v, want ErrNotFound", dErr)
	}

	rErr := adapters.New(t.TempDir(), art).WithTestConfig("windows", func(_ context.Context, _ adapters.ProcessSpec) adapters.ProcessResult {
		return adapters.ProcessResult{
			ExitCode: 1,
			Stdout:   []byte(`{"deleted":false,"errors":["wsl_supervisor: cleanup failed: Permission denied"]}`),
			Stderr:   "wsl_supervisor: cleanup failed: Permission denied",
			Err:      errors.New("exit status 1"),
		}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})
	dErr := rErr.DeleteCheckpoint(t.Context(), "locked_id")
	if dErr == nil || errors.Is(dErr, artifacts.ErrNotFound) || !strings.Contains(dErr.Error(), "Permission denied") {
		t.Errorf("DeleteCheckpoint(locked) = %v, want propagated cleanup error (not ErrNotFound)", dErr)
	}
}

func TestExtractStructuredErrorCodePriority(t *testing.T) {
	t.Parallel()

	// 1. JSON error_code overrides [error] code=... and stderr heuristic.
	got := adapters.ExtractStructuredErrorCode(
		[]byte(`{"ok":false,"error_code":"ERR_PREFLIGHT_RAM"}`),
		"[error] code=ERR_TIMEOUT exit=5\ninsufficient disk space",
	)
	if got != domain.ErrCodePreflightRAM {
		t.Errorf("JSON error_code should take priority: got %q, want %q", got, domain.ErrCodePreflightRAM)
	}

	// 2. [error] code=... overrides stderr heuristic (last valid line wins).
	got = adapters.ExtractStructuredErrorCode(
		[]byte("not json"),
		"[error] code=ERR_USAGE exit=2\n[error] code=ERR_CANCELED exit=130 msg=canceled\ninsufficient disk space",
	)
	if got != domain.ErrCodeCanceled {
		t.Errorf("[error] code=... should override heuristic: got %q, want %q", got, domain.ErrCodeCanceled)
	}

	// 3. Unknown codes outside canonical allowlist are ignored cleanly.
	got = adapters.ExtractStructuredErrorCode(
		[]byte(`{"ok":false,"error_code":"ERR_INVENTED_BY_ALIEN"}`),
		"[error] code=ERR_ALSO_UNKNOWN exit=4\n",
	)
	if got != "" {
		t.Errorf("unknown error codes must be ignored cleanly, got %q", got)
	}

	// 4. Unknown JSON error_code falls back to valid [error] code=... on stderr.
	got = adapters.ExtractStructuredErrorCode(
		[]byte(`{"ok":false,"error_code":"ERR_UNKNOWN"}`),
		"[error] code=ERR_AUTH_COLAB exit=4\n",
	)
	if got != domain.ErrCodeAuthColab {
		t.Errorf("expected fallback from unknown JSON code to stderr [error] code=ERR_AUTH_COLAB, got %q", got)
	}

	// 5. Fallback to stderr heuristic via NormalizeFailureCode when structured code is absent/unknown.
	norm := adapters.NormalizeFailureCode(
		domain.EngineGPU,
		4,
		nil,
		adapters.ExtractStructuredErrorCode([]byte(`{"ok":false,"error_code":"ERR_BOGUS"}`), "spill fs 9p rejected"),
		"spill fs 9p rejected",
		"",
		domain.ErrCodeRuntimeIO,
	)
	if norm != domain.ErrCodePreflightDisk {
		t.Errorf("expected fallback to stderr heuristic ERR_PREFLIGHT_DISK, got %q", norm)
	}
}

func TestB9B10B11WSLSupervisorCleanShutdownEnsureDirAndPlanWarnings(t *testing.T) {
	t.Parallel()

	// 1. B-10: planGPU and planColab NEVER return feasible=false with empty warnings or empty reason.
	rPlanFail := adapters.New(t.TempDir(), nil).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "--gpu-profile") {
			return adapters.ProcessResult{ExitCode: 4, Stdout: []byte(`{"n":"100","feasible":false}`), Stderr: "colab budget exceeded"}
		}
		return adapters.ProcessResult{ExitCode: 4, Stdout: []byte(`{"n":100,"regime":"R2","engine":"cuda","ok":true}`), Stderr: "worker exited non-zero"}
	}, adapters.BinaryOverrides{})
	pResp, err := rPlanFail.Plan(t.Context(), domain.PlanRequestDTO{N: "100", Targets: []string{domain.TargetGPUCUDA, domain.TargetColabGPU}})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if pResp.GPU == nil || pResp.GPU.Feasible || pResp.GPU.Reason == "" || len(pResp.GPU.Warnings) == 0 {
		t.Fatalf("B-10 GPU plan must emit non-empty reason & warnings on !feasible: %+v", pResp.GPU)
	}
	if pResp.Colab == nil || pResp.Colab.Feasible || pResp.Colab.Reason == "" || len(pResp.Colab.Warnings) == 0 {
		t.Fatalf("B-10 Colab plan must emit non-empty reason & warnings on !feasible: %+v", pResp.Colab)
	}

	// 2. #36 #1: multi-GPU list mode writes engine-prefixed certs; distinct Colab targets use distinct cert names.
	art := openArtifactsForTest(t)
	seenGPUPaths := make([]string, 0, 2)
	seenColabPaths := make([]string, 0, 2)
	rMulti := adapters.New(t.TempDir(), art).WithTestConfig("linux", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		if slices.Contains(spec.Args, "list") {
			return adapters.ProcessResult{Stdout: []byte(`{"targets":[10],"engine":"inproc","regime":"R1","disk_released":true,"items":[{"n":10,"bitlen":6,"limbs":1,"sci":"5.5e+1","sci_precision":7,"fibc_sha256":"aa","certificate":{"cert_version":"1.1","n":10}}]}`)}
		}
		if idx := slices.Index(spec.Args, "--cert-out"); idx >= 0 && idx+1 < len(spec.Args) {
			seenColabPaths = append(seenColabPaths, spec.Args[idx+1])
		}
		return adapters.ProcessResult{Stdout: []byte(`{"ok":true,"bitlen":"6","limbs":"1","sci":"5.5e+1","remote_purged":true}`)}
	}, adapters.BinaryOverrides{})
	multiReq := domain.CreateJobRequestDTO{
		List: "10",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetGPUInproc},
			{TargetID: domain.TargetGPUCPU},
		},
	}
	r1 := rMulti.ExecuteTarget(t.Context(), "job_mlist", multiReq, multiReq.Targets[0], adapters.ExecutionCallbacks{})
	r2 := rMulti.ExecuteTarget(t.Context(), "job_mlist", multiReq, multiReq.Targets[1], adapters.ExecutionCallbacks{})
	seenGPUPaths = append(seenGPUPaths, r1.CertArtifactID, r2.CertArtifactID)
	if r1.CertArtifactID == "" || r2.CertArtifactID == "" || r1.CertArtifactID == r2.CertArtifactID {
		t.Fatalf("#36 #1 multi-GPU list certs collided: %v", seenGPUPaths)
	}
	_ = rMulti.ExecuteTarget(t.Context(), "job_mcol", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	_ = rMulti.ExecuteTarget(t.Context(), "job_mcol", domain.CreateJobRequestDTO{N: "10"}, domain.TargetSpecDTO{TargetID: domain.TargetColabCPU, GPUTier: "L4", ConfirmSpendCU: true}, adapters.ExecutionCallbacks{})
	if len(seenColabPaths) != 2 || seenColabPaths[0] == seenColabPaths[1] {
		t.Fatalf("#36 #1 distinct Colab target certs collided: %v", seenColabPaths)
	}

	// 3. B-11: prepareWSLGPURun populates EnsureWSLDirs for spill + checkpoint directories.
	var sawEnsure []string
	rWinWSL := adapters.New(t.TempDir(), art).WithTestConfig("windows", func(_ context.Context, spec adapters.ProcessSpec) adapters.ProcessResult {
		sawEnsure = slices.Clone(spec.EnsureWSLDirs)
		return adapters.ProcessResult{Stdout: []byte(`{"n":100,"regime":"R2","engine":"cuda","bitlen":69,"limbs":2,"fibc_sha256":"aa","sci":"3.54e+20","sci_precision":7,"disk_released":true,"certificate":{"cert_version":"1.1"}}`)}
	}, adapters.BinaryOverrides{WSLBin: "wsl.exe"})
	if filepath.VolumeName(t.TempDir()) != "" {
		_ = rWinWSL.ExecuteTarget(t.Context(), "job_b11", domain.CreateJobRequestDTO{N: "100"}, domain.TargetSpecDTO{TargetID: domain.TargetGPUCUDA, CheckpointPolicy: "auto", KeepCheckpoints: true}, adapters.ExecutionCallbacks{})
		if !slices.Contains(sawEnsure, "/var/tmp/fibcockpit/spill/job_b11") || !slices.Contains(sawEnsure, "/var/tmp/fibcockpit/checkpoints/job_b11") {
			t.Fatalf("B-11 EnsureWSLDirs missing spill/checkpoints: %v", sawEnsure)
		}
	}

	// 4. Real Python B-9 (clean shutdown with 0 Fatal Python error) + B-11 (--ensure-dir creates missing parent/leaf & rejects outside path).
	pyBin, pyPrefix := resolveWSLPythonLauncher(t)
	script := adapters.WSLSupervisorScript()
	tag := fmt.Sprintf("test_b9_b11_%d", time.Now().UnixNano())
	ensureTarget := "/var/tmp/fibcockpit/checkpoints/" + tag
	t.Cleanup(func() {
		cleanPy := fmt.Sprintf("import shutil; shutil.rmtree(%q, ignore_errors=True)", ensureTarget)
		args := append(slices.Clone(pyPrefix), "-c", cleanPy)
		_ = exec.CommandContext(context.Background(), pyBin, args...).Run()
	})

	// Run --ensure-dir + fast command via real stdin pipe (B-9 + B-11).
	for i := range 3 {
		args := append(slices.Clone(pyPrefix), "-c", script,
			"--ensure-dir", ensureTarget,
			"--", "/usr/bin/python3", "-I", "-c", fmt.Sprintf("import os; assert os.path.isdir(%q); print('ok-%d')", ensureTarget, i))
		cmd := exec.CommandContext(t.Context(), pyBin, args...)
		stdinPipe, pErr := cmd.StdinPipe()
		if pErr != nil {
			t.Fatalf("stdin pipe: %v", pErr)
		}
		var outBuf, errBuf strings.Builder
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		if sErr := cmd.Start(); sErr != nil {
			_ = stdinPipe.Close()
			t.Fatalf("start wsl_supervisor run %d: %v", i, sErr)
		}
		wErr := cmd.Wait()
		_ = stdinPipe.Close()
		if wErr != nil || strings.Contains(errBuf.String(), "Fatal Python error") || !strings.Contains(outBuf.String(), fmt.Sprintf("ok-%d", i)) {
			t.Fatalf("B-9/B-11 run %d failed: err=%v stdout=%q stderr=%q", i, wErr, outBuf.String(), errBuf.String())
		}
	}

	// Disallowed --ensure-dir outside /var/tmp/fibcockpit/ must fail cleanly with exit 1.
	badArgs := append(slices.Clone(pyPrefix), "-c", script, "--ensure-dir", "/tmp/outside_escape", "--", "/bin/true")
	badOut, badErr := exec.CommandContext(t.Context(), pyBin, badArgs...).CombinedOutput()
	if badErr == nil || !strings.Contains(string(badOut), "disallowed ensure-dir") {
		t.Fatalf("B-11 disallowed --ensure-dir must fail: err=%v out=%q", badErr, string(badOut))
	}
}
