package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

func TestWorkerHelpersAndEstimation(t *testing.T) {
	t.Parallel()

	if got := estimateSingleFIBCBytes(0); got != 24 {
		t.Fatalf("estimateSingleFIBCBytes(0) = %d, want 24", got)
	}
	if got := estimateSingleFIBCBytes(1000); got <= 24 {
		t.Fatalf("estimateSingleFIBCBytes(1000) = %d, want > 24", got)
	}
	if got := estimateSingleFIBCBytes(^uint64(0)); got < 1_000_000_000_000 {
		t.Fatalf("estimateSingleFIBCBytes(max) = %d, want > 1e12", got)
	}
	if got := estimateCalcPeakRAM(0); got != 4096 {
		t.Fatalf("estimateCalcPeakRAM(0) = %d, want 4096", got)
	}
	if got := estimateCalcPeakRAM(^uint64(0)); got < 1_000_000_000_000 {
		t.Fatalf("estimateCalcPeakRAM(max) = %d, want > 1e12", got)
	}
	if got := estimatedLimbs(0); got != 0 {
		t.Fatalf("estimatedLimbs(0) = %d, want 0", got)
	}
	if got := estimatedLimbs(1); got != 1 {
		t.Fatalf("estimatedLimbs(1) = %d, want 1", got)
	}
	if got := estimatedLimbs(2); got != 1 {
		t.Fatalf("estimatedLimbs(2) = %d, want 1", got)
	}
	if got := estimateRangePeakRAM(0, 1); got != 4096 {
		t.Fatalf("estimateRangePeakRAM(0) = %d, want 4096", got)
	}
	if got := estimateSingleFIBCBytes(1); got != 32 {
		t.Fatalf("estimateSingleFIBCBytes(1) = %d, want 32", got)
	}
	if got := findWorkerFallback("definitely_nonexistent_worker_binary_xyz"); got != "" {
		t.Fatalf("findWorkerFallback nonexistent = %q, want empty", got)
	}
	lookName := "sh"
	if runtime.GOOS == "windows" {
		lookName = "cmd.exe"
	}
	if got := findWorkerFallback(lookName); got == "" {
		t.Fatalf("findWorkerFallback(%q) = empty, want resolved PATH binary", lookName)
	}

	sCfg := buildRangeProtoConfig(RangeConfig{Start: 5, End: 25, Precision: 7}, true, 7)
	if sCfg.Mode != protocol.ModeStride || sCfg.Step != 7 {
		t.Fatalf("buildRangeProtoConfig unexpected: %+v", sCfg)
	}
	sArgs := buildRangeWorkerArgs(RangeConfig{Start: 5, End: 25, Format: FormatNone, Precision: 7, TileS: 1024, TileK: 256}, true, 7)
	if len(sArgs) == 0 || sArgs[0] != "stride" {
		t.Fatalf("buildRangeWorkerArgs unexpected: %v", sArgs)
	}

	var b boundedStderr
	long := strings.Repeat("x", maxWorkerStderrBytes+200)
	_, _ = b.Write([]byte("  hello  "))
	_, _ = b.Write([]byte(long))
	if got := b.String(); len(got) > maxWorkerStderrBytes {
		t.Fatalf("boundedStderr len=%d > %d", len(got), maxWorkerStderrBytes)
	}

	if code := extractProcessExitCode(nil); code != 0 {
		t.Fatalf("extractProcessExitCode(nil) = %d, want 0", code)
	}
	if code := extractProcessExitCode(errors.New("boom")); code != 4 {
		t.Fatalf("extractProcessExitCode(err) = %d, want 4", code)
	}

	specNative := cpuWorkerSpec{binPath: "fibcpugpu-cpu", useWSL: false}
	if got, err := translateWorkerPathArg(context.Background(), specNative, "foo.fibc"); err != nil || got != "foo.fibc" {
		t.Fatalf("translateWorkerPathArg native got (%q, %v)", got, err)
	}
	if got, err := translateWorkerPathArg(context.Background(), cpuWorkerSpec{useWSL: true}, ""); err != nil || got != "" {
		t.Fatalf("translateWorkerPathArg empty got (%q, %v)", got, err)
	}

	cmdNative := buildWorkerCmd(context.Background(), specNative, []string{"calc", "--n", "10"})
	if cmdNative.Path != "fibcpugpu-cpu" || len(cmdNative.Args) != 4 {
		t.Fatalf("buildWorkerCmd native unexpected: %+v", cmdNative.Args)
	}
	specWSL := cpuWorkerSpec{binPath: "/tmp/w", useWSL: true, wslExe: "wsl.exe"}
	cmdWSL := buildWorkerCmd(context.Background(), specWSL, []string{"calc", "--n", "10"})
	if cmdWSL.Path != "wsl.exe" || cmdWSL.Args[1] != "-e" {
		t.Fatalf("buildWorkerCmd wsl unexpected: %+v", cmdWSL.Args)
	}
}

func TestFinalizeModeAOutcomeAndWSLPath(t *testing.T) {
	t.Parallel()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cCode, _ := finalizeModeAOutcome(canceledCtx, protocol.Result{}, errors.New("killed"), nil, "")
	if cCode != ExitCanceled {
		t.Fatalf("canceled finalizeModeAOutcome got %d, want ExitCanceled", cCode)
	}

	_, iCode, err := finalizeModeAOutcome(context.Background(), protocol.Result{}, errors.New("exit"), nil, "worker stderr")
	if iCode != ExitInfra || !strings.Contains(err.Error(), "worker stderr") {
		t.Fatalf("error finalizeModeAOutcome got (%d, %v)", iCode, err)
	}

	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("wsl.exe"); err == nil {
			spec, sErr := resolveCPUWorkerSpec(context.Background(), true)
			if sErr == nil && spec.useWSL {
				tmp := filepath.Join(t.TempDir(), "test.fibc")
				if wslP, tErr := translateWorkerPathArg(context.Background(), spec, tmp); tErr != nil || !strings.HasPrefix(wslP, "/") {
					t.Fatalf("translateWorkerPathArg WSL got (%q, %v)", wslP, tErr)
				}
				var out, errBuf bytes.Buffer
				if code := Run(context.Background(), []string{"calc", "10", "--spill", "on", "--json", "-q"}, strings.NewReader(""), &out, &errBuf); code != ExitOK {
					t.Fatalf("calc 10 --spill on (WSL2 delegate) failed: code=%d err=%q", code, errBuf.String())
				}
			}
		}
	}

	// Missing worker binary paths in runWorkerModeA / runWorkerModeB.
	badSpec := cpuWorkerSpec{binPath: filepath.Join(t.TempDir(), "missing_worker")}
	if _, cA, _ := runWorkerModeA(context.Background(), badSpec, []string{"calc", "--n", "1"}, protocol.Config{}, false); cA != ExitInfra {
		t.Fatalf("runWorkerModeA missing bin got %d, want ExitInfra", cA)
	}
	if _, cB, _ := runWorkerModeB(context.Background(), badSpec, []string{"range"}, protocol.Config{}, &bytes.Buffer{}, false); cB != ExitInfra {
		t.Fatalf("runWorkerModeB missing bin got %d, want ExitInfra", cB)
	}

	// runWorkerModeB canceled, EPIPE writer, and non-zero worker exit.
	if spec, err := resolveCPUWorkerSpec(context.Background(), false); err == nil {
		var outBuf bytes.Buffer
		ipcTmp, iErr := createReservedTempPath(filepath.Join(t.TempDir(), "ipc.jsonl"))
		if iErr != nil {
			t.Fatalf("createReservedTempPath failed: %v", iErr)
		}
		defer protocol.CleanupTempFiles(ipcTmp)

		// Bad worker flag -> worker exits non-zero (code 2 -> mapped ExitVerify=3).
		if _, code, _ := runWorkerModeB(context.Background(), spec, []string{"range", "--start", "10", "--end", "5", "--ipc-out", ipcTmp}, protocol.Config{}, &outBuf, false); code != ExitVerify {
			t.Fatalf("runWorkerModeB bad bounds got %d, want ExitVerify(3)", code)
		}

		// Canceled context before launch -> ExitCanceled(5).
		cCtx, cCancel := context.WithCancel(context.Background())
		cCancel()
		if _, code, _ := runWorkerModeB(cCtx, spec, []string{"range", "--start", "0", "--end", "10", "--format", "sci", "--ipc-out", ipcTmp}, protocol.Config{}, &outBuf, false); code != ExitCanceled {
			t.Fatalf("runWorkerModeB canceled got %d, want ExitCanceled(5)", code)
		}
		if _, code, _ := runWorkerModeA(cCtx, spec, []string{"calc", "--n", "10"}, protocol.Config{}, true); code != ExitCanceled {
			t.Fatalf("runWorkerModeA canceled got %d, want ExitCanceled(5)", code)
		}

		// Failing writer (EPIPE) -> ExitInfra(4).
		if _, code, _ := runWorkerModeB(context.Background(), spec, []string{"range", "--start", "0", "--end", "200", "--format", "sci", "--ipc-out", ipcTmp}, protocol.Config{}, failingWriter{err: errors.New("broken pipe")}, false); code != ExitInfra {
			t.Fatalf("runWorkerModeB EPIPE writer got %d, want ExitInfra(4)", code)
		}
		// Failing writer with zstd -> ExitInfra(4).
		if _, code, _ := runWorkerModeB(context.Background(), spec, []string{"range", "--start", "0", "--end", "200", "--format", "bin", "--ipc-out", ipcTmp}, protocol.Config{}, failingWriter{err: errors.New("broken pipe")}, true); code != ExitInfra {
			t.Fatalf("runWorkerModeB zstd EPIPE writer got %d, want ExitInfra(4)", code)
		}
	}

	// Internal runRange stride=true step==0 guard, valid stride=true, and commitCalc errors.
	var out, errBuf bytes.Buffer
	badStride := RangeConfig{CommonConfig: CommonConfig{Spill: SpillAuto}, Start: 0, End: 10, Step: 0, StepSet: true, Format: FormatNone, Precision: 7}
	if code := runRange(context.Background(), badStride, true, &out, &errBuf); code != ExitUsage {
		t.Fatalf("runRange stride step=0 got %d, want ExitUsage", code)
	}
	goodRange := RangeConfig{CommonConfig: CommonConfig{Spill: SpillAuto, JSON: true, Quiet: true}, Start: 0, End: 20, Step: 1, Format: FormatNone, Precision: 7, TileS: 1024, TileK: 256}
	if code := runRange(context.Background(), goodRange, false, &out, &errBuf); code != ExitOK {
		t.Fatalf("runRange 0..20 got %d err=%q, want ExitOK", code, errBuf.String())
	}
	missingDirFile := filepath.Join(t.TempDir(), "no_such_subdir", "out.sci")
	if code := commitCalcSci(missingDirFile, "5.5e+01", &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcSci missing dir got %d, want ExitInfra", code)
	}
	if code := commitCalcSci("", "5.5e+01", failingWriter{err: errors.New("epipe")}, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcSci stdout fail got %d, want ExitInfra", code)
	}
	if code := commitCalcBin(context.Background(), missingDirFile, false, filepath.Join(t.TempDir(), "missing.raw"), "", &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin missing file got %d, want ExitInfra", code)
	}
	if code := commitCalcBin(context.Background(), "", false, filepath.Join(t.TempDir(), "missing.raw"), "", &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin stdout missing raw got %d, want ExitInfra", code)
	}
	if code := commitCalcBin(context.Background(), missingDirFile, true, filepath.Join(t.TempDir(), "missing.raw"), missingDirFile, &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin zstd missing file got %d, want ExitInfra", code)
	}

	// Valid raw file -> commitCalcBin error paths (bad zstd dst / stdout broken pipe / bad commit dst).
	rawSrc := filepath.Join(t.TempDir(), "ok.raw")
	if wErr := os.WriteFile(rawSrc, []byte("FIBC_RAW_DATA"), 0o600); wErr != nil {
		t.Fatalf("write rawSrc: %v", wErr)
	}
	if code := commitCalcBin(context.Background(), "", false, rawSrc, "", failingWriter{err: errors.New("epipe")}, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin stdout epipe got %d, want ExitInfra", code)
	}
	if code := commitCalcBin(context.Background(), filepath.Join(t.TempDir(), "out.zst"), true, rawSrc, missingDirFile, &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin zst open err got %d, want ExitInfra", code)
	}
	if code := commitCalcBin(context.Background(), missingDirFile, false, rawSrc, "", &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin commit err got %d, want ExitInfra", code)
	}
	zstTmpOk, zErr := createReservedTempPath(filepath.Join(t.TempDir(), "ok.zst"))
	if zErr != nil {
		t.Fatalf("createReservedTempPath: %v", zErr)
	}
	defer protocol.CleanupTempFiles(zstTmpOk)
	if code := commitCalcBin(context.Background(), missingDirFile, true, rawSrc, zstTmpOk, &out, &errBuf); code != ExitInfra {
		t.Fatalf("commitCalcBin zst commit err got %d, want ExitInfra", code)
	}
	if sErr := streamWorkerStdout(context.Background(), strings.NewReader("payload"), failingWriter{err: errors.New("epipe")}, true); sErr == nil {
		t.Fatal("streamWorkerStdout zstd failing writer expected error")
	}

	// Test runWorkerModeA non-zero worker exit & emitCalcSummary/emitRangeSummary EPIPE.
	if spec, err := resolveCPUWorkerSpec(context.Background(), false); err == nil {
		if _, code, _ := runWorkerModeA(context.Background(), spec, []string{"calc", "--unknown-flag"}, protocol.Config{}, false); code == ExitOK {
			t.Fatal("runWorkerModeA unknown flag unexpectedly returned ExitOK")
		}
		var ipcDummy, dataDummy string
		if _, code, _ := executeRangeModeB(context.Background(), spec, RangeConfig{Start: 0, End: 5, Format: FormatBin, Output: missingDirFile}, []string{"range"}, &protocol.Config{}, &ipcDummy, &dataDummy, &out); code != ExitInfra {
			t.Fatalf("executeRangeModeB bad output dir got %d, want ExitInfra", code)
		}
		protocol.CleanupTempFiles(ipcDummy, dataDummy)
		if _, code, _ := executeRangeModeA(context.Background(), spec, RangeConfig{Start: 0, End: 5, Format: FormatBin, Output: missingDirFile}, true, []string{"range"}, protocol.Config{}, &dataDummy); code != ExitInfra {
			t.Fatalf("executeRangeModeA bad output dir got %d, want ExitInfra", code)
		}
		protocol.CleanupTempFiles(dataDummy)
	}

	// Excess disk budget rejections for calc --format bin (stdout, -o, and -o --zstd).
	for _, args := range [][]string{
		{"calc", "10000000000000000", "--format", "bin"},
		{"calc", "10000000000000000", "--format", "bin", "-o", filepath.Join(t.TempDir(), "huge.fibc")},
		{"calc", "10000000000000000", "--format", "bin", "--zstd", "-o", filepath.Join(t.TempDir(), "huge.fibc.zst")},
		{"calc", "100", "--format", "bin", "-o", filepath.Join(t.TempDir(), "ok.fibc")},
		{"calc", "100", "--format", "sci", "-o", filepath.Join(t.TempDir(), "ok.sci"), "--json"},
		{"range", "0..20", "--format", "sci", "-o", filepath.Join(t.TempDir(), "r.sci")},
		{"range", "0..20", "--format", "bin", "-o", filepath.Join(t.TempDir(), "r.fibc")},
	} {
		out.Reset()
		errBuf.Reset()
		got := Run(context.Background(), args, strings.NewReader(""), &out, &errBuf)
		if args[1] == "10000000000000000" {
			if got != ExitInfra {
				t.Fatalf("huge calc %v got %d, want ExitInfra", args, got)
			}
		} else if got != ExitOK {
			t.Fatalf("happy path %v got %d err=%q, want ExitOK", args, got, errBuf.String())
		}
	}

	// Non-canceled finalizeModeAOutcome permutations.
	if _, c, _ := finalizeModeAOutcome(context.Background(), protocol.Result{}, nil, protocol.ErrWorkerInfra, "stderr_msg"); c != ExitInfra {
		t.Fatalf("finalizeModeAOutcome infra err got %d, want ExitInfra", c)
	}
	if _, c, err := finalizeModeAOutcome(context.Background(), protocol.Result{}, nil, protocol.ErrUnexpectedWorkerEOF, "eof_stderr"); c != ExitVerify || !strings.Contains(err.Error(), "eof_stderr") {
		t.Fatalf("finalizeModeAOutcome unexpected EOF stderr got (%d, %v), want ExitVerify with stderr", c, err)
	}
	if _, c, _ := finalizeModeAOutcome(context.Background(), protocol.Result{}, errors.New("wait fail"), nil, ""); c != ExitInfra {
		t.Fatalf("finalizeModeAOutcome wait fail got %d, want ExitInfra", c)
	}

	// Excess RAM policy rejections on both Windows & WSL2 -> ExitInfra (4).
	if code := runCalc(context.Background(), CalcConfig{CommonConfig: CommonConfig{Spill: SpillOff}, N: 500_000_000_000, Precision: 7, Format: FormatNone}, &out, &errBuf); code != ExitInfra {
		t.Fatalf("runCalc 500B --spill off got %d, want ExitInfra", code)
	}
	if code := runRange(context.Background(), RangeConfig{CommonConfig: CommonConfig{Spill: SpillOff}, Start: 0, End: 500_000_000_000, Precision: 7, Format: FormatNone}, false, &out, &errBuf); code != ExitInfra {
		t.Fatalf("runRange 500B --spill off got %d, want ExitInfra", code)
	}

	// Summary EPIPE checks.
	dummyRes := protocol.Result{
		Engine: "cpu-c2",
		Items:  []protocol.VerifiedItem{{N: 10, Bitlen: 6, Sci: "5.500000e+01", SHA256: strings.Repeat("a", 64)}},
		Done: protocol.DoneMsg{
			Digest: &protocol.DigestSummary{Xor64: "0000000000000001", Sum64: "0000000000000002", IndexedMixXor64: "0000000000000003"},
		},
	}
	if code := emitCalcSummary(CalcConfig{Format: FormatNone}, "ram", "", dummyRes, time.Now(), failingWriter{err: errors.New("epipe")}, &errBuf); code != ExitInfra {
		t.Fatalf("emitCalcSummary text epipe got %d, want ExitInfra", code)
	}
	if code := emitRangeSummary(RangeConfig{Format: FormatDigest}, false, 1, "ram", dummyRes, time.Now(), failingWriter{err: errors.New("epipe")}, &errBuf); code != ExitInfra {
		t.Fatalf("emitRangeSummary digest text epipe got %d, want ExitInfra", code)
	}

	if _, err := resolveCPUWorkerSpec(context.Background(), false); err != nil {
		t.Fatalf("resolveCPUWorkerSpec(false) failed: %v", err)
	}
	_, _ = resolveCPUWorkerSpec(context.Background(), true)

	// Cover all platform/WSL branches of selectCPUWorkerSpec deterministically.
	emptyFind := func(string) string { return "" }
	okFind := func(name string) string { return "/bin/" + name }
	okLook := func(string) (string, error) { return `C:\Windows\System32\wsl.exe`, nil }
	errLook := func(string) (string, error) { return "", errors.New("missing wsl") }
	okWSL := func(_ context.Context, p string) (string, error) { return "/mnt/c" + p, nil }
	errWSL := func(context.Context, string) (string, error) { return "", errors.New("wslpath fail") }

	if _, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "linux", findBin: emptyFind}, false); err == nil {
		t.Fatal("expected error for missing linux worker")
	}
	if spec, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "linux", findBin: okFind}, false); err != nil || spec.binPath != "/bin/fibcpugpu-cpu" {
		t.Fatalf("linux fallback got (%+v, %v)", spec, err)
	}
	if _, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", findBin: emptyFind}, false); err == nil {
		t.Fatal("expected error for missing windows worker")
	}
	if spec, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", findBin: okFind}, false); err != nil || spec.useWSL {
		t.Fatalf("windows native fallback got (%+v, %v)", spec, err)
	}
	if _, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: errLook, findBin: okFind}, true); err == nil {
		t.Fatal("expected error for missing wsl.exe")
	}
	if _, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: okLook, findBin: emptyFind}, true); err == nil {
		t.Fatal("expected error for missing wsl fibcpugpu-cpu")
	}
	if _, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: okLook, findBin: okFind, toWSL: errWSL}, true); err == nil {
		t.Fatal("expected error for wslpath fail")
	}
	if spec, err := selectCPUWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: okLook, findBin: okFind, toWSL: okWSL}, true); err != nil || !spec.useWSL {
		t.Fatalf("windows wsl delegate got (%+v, %v)", spec, err)
	}

	// Cover CUDA and stream auto-routing selection paths deterministically without launching real GPU work.
	gpuPresent := func(context.Context) (string, uint64) { return "NVIDIA RTX 5080", 16 * sysinfo.GiB }
	gpuAbsent := func(context.Context) (string, uint64) { return "", 0 }

	if _, err := selectCUDAWorkerSpec(context.Background(), workerResolverDeps{goos: "linux", findBin: emptyFind}); err == nil {
		t.Fatal("expected error for missing fibcpugpu-cuda")
	}
	if spec, err := selectCUDAWorkerSpec(context.Background(), workerResolverDeps{goos: "linux", workers: sysinfo.WorkersInfo{CUDABin: "/opt/fibcpugpu-cuda", CUDAOK: true}, findBin: emptyFind}); err != nil || spec.useWSL || spec.binPath != "/opt/fibcpugpu-cuda" {
		t.Fatalf("linux cuda spec got (%+v, %v)", spec, err)
	}
	if spec, err := selectCUDAWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", findBin: okFind, lookExe: okLook, toWSL: okWSL}); err != nil || !spec.useWSL || !strings.HasSuffix(spec.binPath, "fibcpugpu-cuda") {
		t.Fatalf("windows cuda spec got (%+v, %v)", spec, err)
	}
	cmdCUDA := buildWorkerCmd(context.Background(), cpuWorkerSpec{binPath: "/opt/fibcpugpu-cuda"}, []string{"stream"})
	if cmdCUDA.Path != "/opt/fibcpugpu-cuda" || cmdCUDA.Args[0] != "./fibcpugpu-cuda" {
		t.Fatalf("buildWorkerCmd cuda unexpected: path=%q args=%v", cmdCUDA.Path, cmdCUDA.Args)
	}

	baseDeps := workerResolverDeps{
		goos:     "linux",
		workers:  sysinfo.WorkersInfo{CPUBin: "/bin/fibcpugpu-cpu", CPUOK: true, CUDABin: "/bin/fibcpugpu-cuda", CUDAOK: true},
		findBin:  okFind,
		probeGPU: gpuPresent,
	}
	// auto < 10^7 -> CPU
	if spec, _, code, _ := prepareStreamWithDeps(context.Background(), StreamConfig{CommonConfig: CommonConfig{Engine: EngineAuto}, Start: 0, End: 9_999_998, Format: FormatDigest}, baseDeps); code != ExitOK || spec.binPath != "/bin/fibcpugpu-cpu" {
		t.Fatalf("auto <10M got (%+v, code=%d), want CPU", spec, code)
	}
	// auto >= 10^7 + GPU + CUDAOK -> CUDA
	if spec, _, code, _ := prepareStreamWithDeps(context.Background(), StreamConfig{CommonConfig: CommonConfig{Engine: EngineAuto}, Start: 0, End: 9_999_999, Format: FormatDigest}, baseDeps); code != ExitOK || spec.binPath != "/bin/fibcpugpu-cuda" {
		t.Fatalf("auto >=10M + GPU got (%+v, code=%d), want CUDA", spec, code)
	}
	// cpu >= 10^7 -> CPU
	if spec, _, code, _ := prepareStreamWithDeps(context.Background(), StreamConfig{CommonConfig: CommonConfig{Engine: EngineCPU}, Start: 0, End: 9_999_999, Format: FormatDigest}, baseDeps); code != ExitOK || spec.binPath != "/bin/fibcpugpu-cpu" {
		t.Fatalf("explicit cpu >=10M got (%+v, code=%d), want CPU", spec, code)
	}
	// auto >= 10^7 without GPU -> fallback CPU
	noGPUDeps := baseDeps
	noGPUDeps.probeGPU = gpuAbsent
	if spec, _, code, _ := prepareStreamWithDeps(context.Background(), StreamConfig{CommonConfig: CommonConfig{Engine: EngineAuto}, Start: 0, End: 9_999_999, Format: FormatDigest}, noGPUDeps); code != ExitOK || spec.binPath != "/bin/fibcpugpu-cpu" {
		t.Fatalf("auto >=10M no GPU got (%+v, code=%d), want CPU fallback", spec, code)
	}
	// explicit --engine cuda when missing -> ExitInfra
	noCUDADeps := baseDeps
	noCUDADeps.workers.CUDAOK = false
	noCUDADeps.workers.CUDABin = ""
	noCUDADeps.findBin = emptyFind
	if _, _, code, msg := prepareStreamWithDeps(context.Background(), StreamConfig{CommonConfig: CommonConfig{Engine: EngineCUDA}, Start: 0, End: 10, Format: FormatDigest}, noCUDADeps); code != ExitInfra || msg == "" {
		t.Fatalf("cuda missing got code=%d msg=%q, want ExitInfra", code, msg)
	}
}

func TestWSLHomeEnvAllowlistAndVRAMOverride(t *testing.T) {
	// Uses t.Setenv, so cannot run in parallel.
	okLook := func(string) (string, error) { return "wsl.exe", nil }
	errLook := func(string) (string, error) { return "", errors.New("missing") }
	okFind := func(string) string { return `C:\repo\build\fibcpugpu-cuda` }
	emptyFind := func(string) string { return "" }
	okWSL := func(_ context.Context, p string) (string, error) { return "/mnt/c" + p, nil }
	gpuPresent := func(context.Context) (string, uint64) { return "NVIDIA RTX 5080", 16 * sysinfo.GiB }
	noCUDADeps := workerResolverDeps{goos: "linux", findBin: emptyFind}

	// Cover WSL HOME resolution, /usr/bin/env building, safe env whitelist, and VRAM env override.
	wslHomeOK := func(context.Context, string) (string, error) { return "/home/tester", nil }
	wslHomeFail := func(context.Context, string) (string, error) { return "", errors.New("wsl stopped") }
	if _, err := selectWSLWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: okLook, findBin: okFind, toWSL: okWSL, probeWSLHome: wslHomeFail}, "", "fibcpugpu-cpu", "test"); err == nil {
		t.Fatal("expected error when probeWSLHome fails")
	}
	wslSpecHome, hErr := selectWSLWorkerSpec(context.Background(), workerResolverDeps{goos: "windows", lookExe: okLook, findBin: okFind, toWSL: okWSL, probeWSLHome: wslHomeOK}, "", "fibcpugpu-cuda", "test")
	if hErr != nil || wslSpecHome.wslHome != "/home/tester" {
		t.Fatalf("selectWSLWorkerSpec home got (%+v, %v)", wslSpecHome, hErr)
	}
	t.Setenv("FIBCPUGPU_TEST_FAULT", "tail_zero_bit")
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "bad;value")
	cmdEnv := buildWorkerCmd(context.Background(), wslSpecHome, []string{"calc", "--n", "10"})
	joined := strings.Join(cmdEnv.Args, " ")
	if !strings.Contains(joined, "/usr/bin/env") || !strings.Contains(joined, "HOME=/home/tester") || !strings.Contains(joined, "FIBCPUGPU_TEST_FAULT=tail_zero_bit") || strings.Contains(joined, "bad;value") {
		t.Fatalf("buildWorkerCmd WSL /usr/bin/env args unexpected: %v", cmdEnv.Args)
	}
	if !isSafeEnvToken("abc_123") || isSafeEnvToken("") || isSafeEnvToken("a;b") {
		t.Fatal("isSafeEnvToken validation failure")
	}
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "2048")
	if got := applyVRAMEnvOverride(16 * sysinfo.GiB); got != 2048*sysinfo.MiB {
		t.Fatalf("applyVRAMEnvOverride got %d, want %d", got, 2048*sysinfo.MiB)
	}
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "not_a_number")
	if got := applyVRAMEnvOverride(8 * sysinfo.GiB); got != 8*sysinfo.GiB {
		t.Fatalf("applyVRAMEnvOverride invalid got %d, want 8GiB", got)
	}
	if cudaRuntimeReady(context.Background(), noCUDADeps) {
		t.Fatal("cudaRuntimeReady expected false without binary")
	}
	if cudaRuntimeReady(context.Background(), workerResolverDeps{goos: "windows", workers: sysinfo.WorkersInfo{CUDAOK: true}, probeGPU: gpuPresent, lookExe: errLook}) {
		t.Fatal("cudaRuntimeReady expected false on Windows without wsl.exe")
	}
	if _, err := defaultProbeWSLHome(context.Background(), filepath.Join(t.TempDir(), "missing_wsl.exe")); err == nil {
		t.Fatal("defaultProbeWSLHome expected error for missing exe")
	}
	if gotEmpty, tErr := translateWorkerPathArg(context.Background(), cpuWorkerSpec{useWSL: true}, ""); tErr != nil || gotEmpty != "" {
		t.Fatalf("translateWorkerPathArg empty = (%q, %v)", gotEmpty, tErr)
	}
	if gotNative, tErr := translateWorkerPathArg(context.Background(), cpuWorkerSpec{useWSL: false}, "/tmp/a.fibc"); tErr != nil || gotNative != "/tmp/a.fibc" {
		t.Fatalf("translateWorkerPathArg native = (%q, %v)", gotNative, tErr)
	}
	if gotWSLSlash, tErr := translateWorkerPathArg(context.Background(), cpuWorkerSpec{useWSL: true}, "/tmp/a.fibc"); tErr != nil || gotWSLSlash != "/tmp/a.fibc" {
		t.Fatalf("translateWorkerPathArg WSL slash = (%q, %v)", gotWSLSlash, tErr)
	}
	argsWSL, aErr := buildCalcWorkerArgs(context.Background(), cpuWorkerSpec{useWSL: true}, CalcConfig{
		N: 100, Precision: 7, Format: FormatBin,
	}, sysinfo.MemoryModeSpillODirect, "/tmp/out.fibc")
	if aErr != nil || !strings.Contains(strings.Join(argsWSL, " "), "--spill on --spill-dir /tmp --out /tmp/out.fibc") {
		t.Fatalf("buildCalcWorkerArgs WSL got (%v, %v)", argsWSL, aErr)
	}
	_ = sysinfo.WorkersInfo{}
}

type failingWriter struct {
	err error
}

func (f failingWriter) Write(_ []byte) (int, error) {
	return 0, f.err
}

func TestBenchProfileAutoThresholdAndCLIHelpers(t *testing.T) {
	deps := workerResolverDeps{
		goos:         "linux",
		workers:      sysinfo.WorkersInfo{CUDAOK: true, CUDABin: "fibcpugpu-cuda"},
		findBin:      func(string) string { return "fibcpugpu-cuda" },
		probeGPU:     func(context.Context) (string, uint64) { return "RTX 5080", 16 * sysinfo.GiB },
		autoCUDAMinN: 250_000_000,
	}
	if got := resolveEngine(context.Background(), ActionCalc, EngineAuto, 150_000_000, 0, 0, deps); got != EngineCPU {
		t.Fatalf("auto engine below calibrated threshold got %q, want cpu", got)
	}
	if got := resolveEngine(context.Background(), ActionList, EngineAuto, 250_000_000, 0, 0, deps); got != EngineCUDA {
		t.Fatalf("auto engine at calibrated threshold got %q, want cuda", got)
	}

	args := appendCPUThresholdArgs([]string{"calc"}, EngineCPU, bench.Profile{
		Thresholds: bench.Thresholds{Toom3Limbs: 256, NTTLimbs24T: 4096},
	}, true)
	if strings.Join(args, " ") != "calc --toom3-limbs 256 --ntt-limbs 4096" {
		t.Fatalf("appendCPUThresholdArgs got %v", args)
	}
	if got := codeFromBenchErr(context.Background(), &benchExecError{code: ExitVerify, err: errors.New("bad digest")}); got != ExitVerify {
		t.Fatalf("codeFromBenchErr got %d, want ExitVerify", got)
	}
	if got := codeFromBenchErr(context.Background(), context.Canceled); got != ExitCanceled {
		t.Fatalf("codeFromBenchErr canceled got %d, want ExitCanceled", got)
	}

	// Verify buildListWorkerArgs forwards --spill-dir natively and via WSL translation + /tmp default.
	listArgsNat, laErr := buildListWorkerArgs(context.Background(), ListConfig{
		CommonConfig: CommonConfig{SpillDir: `/data/spill`},
		Precision:    7,
		Format:       FormatNone,
	}, cpuWorkerSpec{useWSL: false}, `/tmp/p.json`, "")
	if laErr != nil || !strings.Contains(strings.Join(listArgsNat, " "), "--spill-dir /data/spill") {
		t.Fatalf("buildListWorkerArgs native spill-dir got (%v, %v)", listArgsNat, laErr)
	}
	listArgsWSL, lwErr := buildListWorkerArgs(context.Background(), ListConfig{
		Precision: 7,
		Format:    FormatBin,
	}, cpuWorkerSpec{useWSL: true}, `/tmp/p.json`, `/tmp/out.fibc`)
	if lwErr != nil || !strings.Contains(strings.Join(listArgsWSL, " "), "--spill-dir /tmp") || !strings.Contains(strings.Join(listArgsWSL, " "), "--out /tmp/out.fibc") {
		t.Fatalf("buildListWorkerArgs WSL default spill-dir got (%v, %v)", listArgsWSL, lwErr)
	}

	cfgHome := t.TempDir()
	t.Setenv("HOME", cfgHome)
	t.Setenv("USERPROFILE", cfgHome)
	host := sysinfo.Probe(context.Background())
	prof := bench.DefaultProfile(hostSignatureFromSysinfo(host), time.Now().UTC())
	prof.Thresholds.AutoCUDAMinN = 50_000_000
	prof.ConfidenceScore = 0.92
	profPath, _ := bench.DefaultProfilePath()
	if err := bench.SaveProfileAtomic(profPath, prof); err != nil {
		t.Fatalf("SaveProfileAtomic failed: %v", err)
	}
	loaded, ok := loadCalibratedProfile(host)
	if !ok || loaded.Thresholds.AutoCUDAMinN != 50_000_000 {
		t.Fatalf("loadCalibratedProfile got (%+v, %v)", loaded, ok)
	}

	// Cover benchExecError, resolveBenchProfilePath, expectedWorkerEngine, emitBenchReport, renderBenchText, resolveBenchWorker, and buildBenchRunnerDeps.
	be := &benchExecError{code: ExitVerify, err: errors.New("verify boom")}
	if be.Error() != "verify boom" || !errors.Is(be, be.err) {
		t.Fatalf("benchExecError unexpected: %v %v", be.Error(), errors.Unwrap(be))
	}
	var errBuf strings.Builder
	if p, code := resolveBenchProfilePath(BenchConfig{Calibrate: true, Profile: "custom.json"}, &errBuf); p != "custom.json" || code != ExitOK {
		t.Fatalf("resolveBenchProfilePath custom got (%q, %d)", p, code)
	}
	if p, code := resolveBenchProfilePath(BenchConfig{Calibrate: true}, &errBuf); p == "" || code != ExitOK {
		t.Fatalf("resolveBenchProfilePath default got (%q, %d)", p, code)
	}
	if got := expectedWorkerEngine(EngineCUDA); got != "cuda-3p64" {
		t.Fatalf("expectedWorkerEngine(cuda) = %q", got)
	}
	if got := expectedWorkerEngine(EngineCPU); got != "cpu-c2" {
		t.Fatalf("expectedWorkerEngine(cpu) = %q", got)
	}

	wVal := 0
	rVal := 1
	ttlVal := prof.TTLDays
	toursVal := prof.ABBATours
	confVal := prof.ConfidenceScore
	thVal := prof.Thresholds
	hsVal := prof.HostSignature
	rep := bench.Report{
		SchemaVersion: SchemaVersion,
		Command:       "bench",
		Engine:        "cpu-c2",
		MemoryMode:    "ram",
		Warmup:        &wVal,
		Runs:          &rVal,
		Results: []bench.TargetResult{{
			N:         10,
			Verified:  true,
			ComputeMS: bench.MetricStats{Min: 0.5, Median: 0.8, P95: 1.0, Max: 1.1},
			WallMS:    bench.MetricStats{Min: 1.0, Median: 1.5, P95: 2.0, Max: 2.1},
		}},
		DAGComparison: &bench.DAGComparison{
			DAGNodes: 4, MaxLiveNodes: 2, SavingsPct: 25.0,
			ABBA: &bench.ABBAResult{GainPct: 30.0, Winner: "dag-list"},
		},
		Calibrate:       true,
		ProfilePath:     profPath,
		CalibratedAt:    prof.CalibratedAt,
		TTLDays:         &ttlVal,
		HostSignature:   &hsVal,
		Thresholds:      &thVal,
		ABBATours:       &toursVal,
		ConfidenceScore: &confVal,
	}
	var textOut strings.Builder
	if code := emitBenchReport(BenchConfig{CommonConfig: CommonConfig{Quiet: false}}, &rep, &textOut, &errBuf); code != ExitOK {
		t.Fatalf("emitBenchReport text got %d: %s", code, errBuf.String())
	}
	if !strings.Contains(textOut.String(), "calibrated_profile:") || !strings.Contains(textOut.String(), "abba_gain=30.00%") {
		t.Fatalf("renderBenchText output unexpected: %q", textOut.String())
	}
	if code := emitBenchReport(BenchConfig{CommonConfig: CommonConfig{JSON: true}}, &rep, failingWriter{err: errors.New("write json err")}, &errBuf); code != ExitInfra {
		t.Fatalf("emitBenchReport failing JSON writer got %d, want ExitInfra", code)
	}
	if code := emitBenchReport(BenchConfig{}, &rep, failingWriter{err: errors.New("write text err")}, &errBuf); code != ExitInfra {
		t.Fatalf("emitBenchReport failing text writer got %d, want ExitInfra", code)
	}

	noWorkers := workerResolverDeps{
		goos:     "linux",
		findBin:  func(string) string { return "" },
		probeGPU: func(context.Context) (string, uint64) { return "", 0 },
	}
	if _, _, err := resolveBenchWorker(context.Background(), BenchConfig{}, noWorkers, EngineCPU, 100); err == nil {
		t.Fatal("expected resolveBenchWorker CPU missing binary error")
	}
	if _, _, err := resolveBenchWorker(context.Background(), BenchConfig{}, noWorkers, EngineCUDA, 100); err == nil {
		t.Fatal("expected resolveBenchWorker CUDA missing binary error")
	}
	if _, _, err := resolveBenchWorker(context.Background(), BenchConfig{CommonConfig: CommonConfig{Spill: SpillOff}}, noWorkers, EngineCPU, 1_000_000_000_000); err == nil {
		t.Fatal("expected resolveBenchWorker RAM policy error on --spill off 1T")
	}

	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "1024")
	cudaFake := workerResolverDeps{
		goos:     "linux",
		workers:  sysinfo.WorkersInfo{CUDAOK: true, CUDABin: "fibcpugpu-cuda"},
		findBin:  func(string) string { return "fibcpugpu-cuda" },
		probeGPU: func(context.Context) (string, uint64) { return "RTX 5080", 16 * sysinfo.GiB },
	}
	if _, _, err := resolveBenchWorker(context.Background(), BenchConfig{}, cudaFake, EngineCUDA, 100_000_000_000); err == nil {
		t.Fatal("expected resolveBenchWorker 1024 MiB C(iii) guard error on 100B")
	}

	depsReal := defaultWorkerDeps(context.Background())
	runnerDeps := buildBenchRunnerDeps(BenchConfig{CommonConfig: CommonConfig{Engine: EngineCPU, Spill: SpillOff}}, depsReal, prof, true)
	if ms, mErr := runnerDeps.Probes.MeasureCPU(context.Background(), 1000, 256, 4096); mErr != nil || ms <= 0 {
		t.Fatalf("MeasureCPU probe failed: ms=%v err=%v", ms, mErr)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, mErr := runnerDeps.Probes.MeasureCPU(canceledCtx, 1000, 256, 4096); mErr == nil {
		t.Fatal("expected canceled MeasureCPU probe error")
	}
	if _, mErr := runnerDeps.Probes.MeasureCUDA(canceledCtx, 1000); mErr == nil {
		t.Fatal("expected canceled MeasureCUDA probe error")
	}

	if _, dErr := executeBenchDAGList(canceledCtx, BenchConfig{CommonConfig: CommonConfig{Engine: EngineCPU}}, depsReal, prof, true, []uint64{10, 20}); dErr == nil {
		t.Fatal("expected canceled executeBenchDAGList error")
	}
	if _, dErr := executeBenchDAGList(context.Background(), BenchConfig{}, noWorkers, prof, false, nil); dErr == nil {
		t.Fatal("expected empty targets executeBenchDAGList error")
	}
	if got := codeFromBenchErr(context.Background(), errors.New("generic err")); got != ExitInfra {
		t.Fatalf("codeFromBenchErr generic got %d, want ExitInfra", got)
	}
	_ = os.WriteFile(profPath, []byte("{corrupt"), 0o600)
	if _, okCorrupt := loadCalibratedProfile(host); okCorrupt {
		t.Fatal("expected loadCalibratedProfile(corrupt) false")
	}
}

func TestApplyRAMAndVRAMEnvOverrides(t *testing.T) {
	t.Setenv("FIBCPUGPU_MAX_RAM_MIB", "")
	if got := applyRAMEnvOverride(40 * sysinfo.GiB); got != 40*sysinfo.GiB {
		t.Fatalf("empty FIBCPUGPU_MAX_RAM_MIB got %d, want 40 GiB", got)
	}
	t.Setenv("FIBCPUGPU_MAX_RAM_MIB", "invalid")
	if got := applyRAMEnvOverride(40 * sysinfo.GiB); got != 40*sysinfo.GiB {
		t.Fatalf("invalid FIBCPUGPU_MAX_RAM_MIB got %d, want 40 GiB", got)
	}
	t.Setenv("FIBCPUGPU_MAX_RAM_MIB", "0")
	if got := applyRAMEnvOverride(40 * sysinfo.GiB); got != 40*sysinfo.GiB {
		t.Fatalf("zero FIBCPUGPU_MAX_RAM_MIB got %d, want 40 GiB", got)
	}
	t.Setenv("FIBCPUGPU_MAX_RAM_MIB", "30000")
	if got := applyRAMEnvOverride(40 * sysinfo.GiB); got != 30000*sysinfo.MiB {
		t.Fatalf("30000 MiB cap got %d, want %d", got, 30000*sysinfo.MiB)
	}
	if got := applyRAMEnvOverride(20 * sysinfo.GiB); got != 20*sysinfo.GiB {
		t.Fatalf("cap > avail got %d, want 20 GiB", got)
	}
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "4096")
	if got := applyVRAMEnvOverride(16 * sysinfo.GiB); got != 4096*sysinfo.MiB {
		t.Fatalf("4096 MiB vram cap got %d, want %d", got, 4096*sysinfo.MiB)
	}
}
