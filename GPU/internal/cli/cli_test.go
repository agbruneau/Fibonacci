package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/dag"
	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
	"github.com/agbruneau/Fib/GPU/internal/protocol"
	"github.com/agbruneau/Fib/GPU/internal/sysinfo"
)

func TestParseIndexStrictENGALL01(t *testing.T) {
	t.Parallel()

	valid := []struct {
		raw  string
		want uint64
	}{
		{"0", 0},
		{"10", 10},
		{"1_000_000", 1_000_000},
		{"1k", 1_000},
		{"1K", 1_000},
		{"1M", 1_000_000},
		{"250B", 250_000_000_000},
		{"250G", 250_000_000_000},
		{"1T", 1_000_000_000_000},
		{"2500000B", 2_500_000_000_000_000},
		{"2_500_000_000_000_000_000", 2_500_000_000_000_000_000},
	}
	for _, tc := range valid {
		got, err := ParseIndex(tc.raw)
		if err != nil {
			t.Errorf("ParseIndex(%q) failed: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseIndex(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	invalid := []string{
		"", " 10", "10 ", "-1", "+5", "00", "00010", "01K", "0K",
		"_10", "10_", "1__0", "10_K", "0x10", "1e9", "abc", "10Z",
		"2500000000000000001", "3_000_000T", "99999999999999T",
	}
	for _, raw := range invalid {
		if got, err := ParseIndex(raw); err == nil {
			t.Errorf("ParseIndex(%q) = %d, expected error", raw, got)
		}
	}
}

func TestParseFlagsAllSubcommandsAndEdgeCases(t *testing.T) {
	t.Parallel()

	// Boolean =false and =true forms (E-14).
	cmd, err := ParseArgs([]string{
		"calc", "94",
		"--json=false",
		"--punch-hole=false",
		"--keep-checkpoints=false",
		"--quiet=false",
		"--engine=inproc",
		"--precision=10",
		"--challenge-primes=32",
		"--compact=sb2",
		"--checkpoint-policy=half",
		"--threads=4",
		"--timeout=5s",
	})
	if err != nil {
		t.Fatalf("ParseArgs valid calc failed: %v", err)
	}
	if cmd.Subcommand != "calc" || cmd.Targets[0] != 94 || cmd.JSON || cmd.PunchHole || cmd.KeepCheckpoints || cmd.Quiet ||
		cmd.Engine != "inproc" || cmd.Precision != 10 || cmd.ChallengePrimes != 32 || cmd.Compact != "sb2" ||
		cmd.CheckpointPolicy != "half" || cmd.Threads != 4 || cmd.Timeout.Seconds() != 5 {
		t.Fatalf("unexpected parsed command: %+v", cmd)
	}

	// Auto-switch format to bin when -o *.fibc without explicit --format (E-14).
	cmdBin, err := ParseArgs([]string{"calc", "10", "-o", "out.fibc"})
	if err != nil {
		t.Fatalf("ParseArgs -o out.fibc failed: %v", err)
	}
	if cmdBin.Format != "bin" || cmdBin.Output != "out.fibc" {
		t.Errorf("expected auto format=bin, got format=%q out=%q", cmdBin.Format, cmdBin.Output)
	}

	// Flags before positional arguments (e.g. verify -q path).
	cmdVer, err := ParseArgs([]string{"verify", "-q", "contracts/fib_94.fibc", "--challenge-primes", "16"})
	if err != nil || cmdVer.Subcommand != "verify" || !cmdVer.Quiet || cmdVer.TargetPath != "contracts/fib_94.fibc" {
		t.Fatalf("verify -q parse failed: cmd=%+v err=%v", cmdVer, err)
	}

	// Merkle chunk valid powers of two.
	cmdMerkle, err := ParseArgs([]string{"calc", "10", "--merkle-chunk=16M", "--no-punch-hole", "--json"})
	if err != nil || cmdMerkle.MerkleChunkBytes != 16<<20 || cmdMerkle.PunchHole || !cmdMerkle.JSON {
		t.Fatalf("merkle chunk parse failed: cmd=%+v err=%v", cmdMerkle, err)
	}

	// Top-level aliases.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"version"}, "version"},
		{[]string{"-v"}, "version"},
		{[]string{"--version"}, "version"},
		{[]string{"help"}, "help"},
		{[]string{"-h"}, "help"},
		{[]string{"--help"}, "help"},
		{[]string{"doctor", "--json"}, "doctor"},
		{[]string{"plan", "1T", "--engine", "cuda"}, "plan"},
		{[]string{"list", "10,93,94"}, "list"},
	} {
		parsed, pErr := ParseArgs(tc.args)
		if pErr != nil || parsed.Subcommand != tc.want {
			t.Errorf("ParseArgs(%v) = (%+v, %v), want subcommand %q", tc.args, parsed, pErr, tc.want)
		}
	}

	// Reject invalid combinations.
	badCases := [][]string{
		{},
		{"unknown"},
		{"calc"},
		{"calc", "10", "20"},
		{"calc", "10", "--bad-flag"},
		{"calc", "10", "--challenge-primes", "8"},
		{"calc", "10", "--challenge-primes", "15"},
		{"calc", "10", "--challenge-primes", "33"},
		{"calc", "10", "--leaf-limbs", "1"},
		{"calc", "10", "--leaf-limbs", "31"},
		{"calc", "10", "--format", "bin"},
		{"calc", "10", "--format", "sci", "-o", "out.txt"},
		{"calc", "10", "-o", "out.txt"},
		{"calc", "10", "--format", "xml"},
		{"calc", "10", "--engine", "tpu"},
		{"calc", "10", "--compact", "sb4"},
		{"calc", "10", "--checkpoint-policy", "never"},
		{"calc", "10", "--merkle-chunk", "3M"},
		{"calc", "10", "--merkle-chunk", "512K"},
		{"calc", "10", "--precision", "0"},
		{"calc", "10", "--precision", "35"},
		{"calc", "10", "--threads", "-1"},
		{"calc", "10", "--threads", "4097"},
		{"calc", "10", "--timeout", "-1s"},
		{"calc", "10", "--timeout", "0s"},
		{"calc", "10", "--json=maybe"},
		{"calc", "10", "--engine"},
		{"list"},
		{"list", "10,,20"},
		{"verify"},
		{"plan"},
	}
	for _, args := range badCases {
		if _, bErr := ParseArgs(args); bErr == nil {
			t.Errorf("ParseArgs(%v) succeeded, expected error", args)
		}
	}

	// Help text includes required tokens (E-14).
	var helpBuf bytes.Buffer
	code := Run(context.Background(), []string{"help"}, &helpBuf, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("help exit code = %d, want 0", code)
	}
	helpText := helpBuf.String()
	for _, tok := range []string{"help", "--worker-dir", "<16..32>", "--keep-checkpoints", "--merkle-chunk"} {
		if !strings.Contains(helpText, tok) {
			t.Errorf("help output missing required token %q", tok)
		}
	}
}

func TestPlanCalcRoutingParityZeroProbe(t *testing.T) {
	t.Parallel()

	probeCalls := 0
	mockHost := &sysinfo.HostInfo{
		OS:              "linux",
		Arch:            "amd64",
		CPUCores:        8,
		RAMTotalBytes:   64 << 30,
		RAMAvailBytes:   50 << 30,
		SpillDir:        t.TempDir(),
		SpillFS:         "ext4",
		SpillFSSafe:     true,
		DiskFreeBytes:   447 << 30,
		DiskUsableBytes: 412 << 30,
		DiskProfile:     sysinfo.DiskProfileA,
	}
	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			probeCalls++
			return mockHost, nil
		},
		probeRAMFn: func() (uint64, uint64, error) {
			return 64 << 30, 50 << 30, nil
		},
	}

	// Zero probe calls on R0/R1 calc, list, plan, version, help.
	for _, args := range [][]string{
		{"calc", "10", "--json"},
		{"calc", "1000", "--json"},
		{"list", "10,93,94", "--json"},
		{"plan", "10", "--json"},
		{"plan", "50M", "--json"},
		{"version"},
		{"help"},
	} {
		var out, errOut bytes.Buffer
		if code := r.run(context.Background(), args, &out, &errOut); code != ExitOK {
			t.Fatalf("run(%v) code=%d stderr=%q", args, code, errOut.String())
		}
	}
	if probeCalls != 0 {
		t.Fatalf("expected 0 probe calls for R0/R1 paths, got %d", probeCalls)
	}

	// E-11 parity: plan 10 --leaf-limbs 64 and calc 10 --leaf-limbs 64 BOTH leave R0 and invoke probe.
	var planOut bytes.Buffer
	if code := r.run(context.Background(), []string{"plan", "10", "--leaf-limbs", "64", "--json"}, &planOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("plan 10 --leaf-limbs 64 failed with code %d", code)
	}
	var planRep sysinfo.ExecutionPlan
	if err := json.Unmarshal(planOut.Bytes(), &planRep); err != nil {
		t.Fatalf("unmarshal plan JSON: %v", err)
	}
	if planRep.Regime == "R0" || !planRep.ProbeInvoked {
		t.Errorf("expected plan 10 --leaf-limbs 64 to leave R0 and probe, got %+v", planRep)
	}
	if probeCalls != 1 {
		t.Errorf("expected 1 probe call after plan --leaf-limbs 64, got %d", probeCalls)
	}

	// calc 10 --leaf-limbs 64 also probes and fails with ExitRuntimeIO (worker missing) rather than running R0.
	if code := r.run(context.Background(), []string{"calc", "10", "--leaf-limbs", "64"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("calc 10 --leaf-limbs 64 without worker: code=%d, want %d", code, ExitRuntimeIO)
	}
	if probeCalls != 2 {
		t.Errorf("expected 2 probe calls after calc --leaf-limbs 64, got %d", probeCalls)
	}
}

func TestRunCalcVerifyAndHonestCertStatus(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	certPath := filepath.Join(tmpDir, "f94.cert.json")

	// 1. Default mode (D-08): calc 94 --cert-out --json -> no .fibc created, cert <= 4 KiB.
	var calcOut bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "94", "--cert-out", certPath, "--json"}, &calcOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 94 failed with code %d", code)
	}
	var calcRep CalcJSONReport
	if err := json.Unmarshal(calcOut.Bytes(), &calcRep); err != nil {
		t.Fatalf("unmarshal calc JSON: %v", err)
	}
	if !calcRep.DiskReleased || calcRep.LocalCUCost != 0 || calcRep.Sci != "1.974027e+19" {
		t.Errorf("unexpected calc report: %+v", calcRep)
	}
	certInfo, err := os.Stat(certPath)
	if err != nil {
		t.Fatalf("cert file missing: %v", err)
	}
	if certInfo.Size() > oracle.MaxCertJSONBytes {
		t.Errorf("cert file size %d > %d", certInfo.Size(), oracle.MaxCertJSONBytes)
	}

	// Verify .cert.json -> honest SEC-CERT-01 status (E-01).
	var verCertOut bytes.Buffer
	if code := Run(context.Background(), []string{"verify", certPath, "--json"}, &verCertOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("verify cert failed with code %d", code)
	}
	var verCertRep VerifyJSONReport
	if uErr := json.Unmarshal(verCertOut.Bytes(), &verCertRep); uErr != nil {
		t.Fatalf("unmarshal verify cert JSON: %v", uErr)
	}
	if verCertRep.Status != "CERT_CONSISTENT_NOT_E2E_PROOF" || verCertRep.TargetKind != "cert" || !verCertRep.Verified {
		t.Errorf("unexpected verify cert report: %+v", verCertRep)
	}
	if verCertRep.ParentCassiniOK == nil || !*verCertRep.ParentCassiniOK || verCertRep.StepModOK == nil || !*verCertRep.StepModOK {
		t.Errorf("expected parent_cassini_ok and step_mod_ok present on cert verify: %+v", verCertRep)
	}
	if !strings.Contains(verCertRep.Notice, ".fibc") {
		t.Errorf("expected SEC-CERT-01 notice mentioning .fibc, got %q", verCertRep.Notice)
	}

	// Reject oversized .cert.json (> 64 KiB, E-14).
	bigCert := filepath.Join(tmpDir, "huge.cert.json")
	if wErr := os.WriteFile(bigCert, bytes.Repeat([]byte{' '}, MaxCertFileBytes+16), 0o600); wErr != nil {
		t.Fatalf("write huge cert: %v", wErr)
	}
	if code := Run(context.Background(), []string{"verify", bigCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("oversized cert exit code = %d, want %d", code, ExitVerifyFail)
	}

	// 2. Opt-in bin mode: calc 94 --format bin -o f94.fibc --json + verify -> E2E proof, NO parent_cassini_ok/step_mod_ok (E-01).
	fibcPath := filepath.Join(tmpDir, "f94.fibc")
	if code := Run(context.Background(), []string{"calc", "94", "--format", "bin", "-o", fibcPath, "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 94 bin failed with code %d", code)
	}
	var verBinOut bytes.Buffer
	if code := Run(context.Background(), []string{"verify", fibcPath, "--json"}, &verBinOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("verify fibc failed with code %d", code)
	}
	rawVerBin := verBinOut.String()
	if strings.Contains(rawVerBin, "parent_cassini_ok") || strings.Contains(rawVerBin, "step_mod_ok") {
		t.Errorf("E-01 violation: .fibc verify must omit parent_cassini_ok and step_mod_ok, got %s", rawVerBin)
	}
	var verBinRep VerifyJSONReport
	if uErr := json.Unmarshal(verBinOut.Bytes(), &verBinRep); uErr != nil {
		t.Fatalf("unmarshal verify fibc JSON: %v", uErr)
	}
	if verBinRep.Status != "VERIFIED_END_TO_END" || verBinRep.TargetKind != "fibc" || !verBinRep.Verified {
		t.Errorf("unexpected verify fibc report: %+v", verBinRep)
	}

	// Corrupted .fibc -> ExitVerifyFail (3).
	rawBytes, rErr := os.ReadFile(fibcPath)
	if rErr != nil {
		t.Fatalf("read fibc: %v", rErr)
	}
	rawBytes[len(rawBytes)-1] ^= 0x01
	badFibc := filepath.Join(tmpDir, "bad.fibc")
	if wErr := os.WriteFile(badFibc, rawBytes, 0o600); wErr != nil {
		t.Fatalf("write bad fibc: %v", wErr)
	}
	if code := Run(context.Background(), []string{"verify", badFibc}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("corrupted fibc exit code = %d, want %d", code, ExitVerifyFail)
	}
}

func TestCLIDefaultModePurgesSpillAndCheckpoints(t *testing.T) {
	t.Parallel()

	spillDir := t.TempDir()
	ckptDir := t.TempDir()

	// Seed simulated temporary slab and checkpoint files.
	if err := os.WriteFile(filepath.Join(spillDir, ".fibtitan_slab_test.tmp"), []byte("slab"), 0o600); err != nil {
		t.Fatalf("seed slab: %v", err)
	}
	for _, name := range []string{"state_a.fibc", "state_b.fibc", "checkpoint.json", ".fibtitan.lock"} {
		if err := os.WriteFile(filepath.Join(ckptDir, name), []byte("ckpt"), 0o600); err != nil {
			t.Fatalf("seed ckpt %s: %v", name, err)
		}
	}

	if code := Run(context.Background(), []string{"calc", "94", "--spill-dir", spillDir, "--checkpoint-dir", ckptDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 94 with spill/ckpt failed with code %d", code)
	}

	spillEntries, err := os.ReadDir(spillDir)
	if err != nil || len(spillEntries) != 0 {
		t.Errorf("expected 0 residual files in spillDir (D-08), got %v (err=%v)", spillEntries, err)
	}
	ckptEntries, err := os.ReadDir(ckptDir)
	if err != nil || len(ckptEntries) != 0 {
		t.Errorf("expected 0 residual files in ckptDir after success (D-08), got %v (err=%v)", ckptEntries, err)
	}

	// With --keep-checkpoints, checkpoint files are preserved while spill temp files are still purged.
	if wErr := os.WriteFile(filepath.Join(spillDir, ".fibtitan_slab_test2.tmp"), []byte("slab"), 0o600); wErr != nil {
		t.Fatalf("seed slab2: %v", wErr)
	}
	if wErr := os.WriteFile(filepath.Join(ckptDir, "checkpoint.json"), []byte("keep"), 0o600); wErr != nil {
		t.Fatalf("seed keep ckpt: %v", wErr)
	}
	if code := Run(context.Background(), []string{"calc", "94", "--spill-dir", spillDir, "--checkpoint-dir", ckptDir, "--keep-checkpoints"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 94 --keep-checkpoints failed with code %d", code)
	}
	spillEntries2, _ := os.ReadDir(spillDir)
	if len(spillEntries2) != 0 {
		t.Errorf("expected spillDir purged even with --keep-checkpoints, got %v", spillEntries2)
	}
	ckptEntries2, _ := os.ReadDir(ckptDir)
	if len(ckptEntries2) != 1 || ckptEntries2[0].Name() != "checkpoint.json" {
		t.Errorf("expected checkpoint.json preserved with --keep-checkpoints, got %v", ckptEntries2)
	}
}

func TestRunExitCodesARC07(t *testing.T) {
	t.Parallel()

	// ExitOK (0) & normative M2 default version (PLAN.md T2.8 / PRD §7.2).
	if Version != "0.2.0-m2" {
		t.Errorf("Version = %q, want %q", Version, "0.2.0-m2")
	}
	var verOut bytes.Buffer
	if code := Run(context.Background(), []string{"version"}, &verOut, &bytes.Buffer{}); code != ExitOK || !strings.Contains(verOut.String(), Version) {
		t.Errorf("version: code=%d out=%q", code, verOut.String())
	}

	// ExitUsage (2)
	if code := Run(context.Background(), []string{"calc", "00010"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitUsage {
		t.Errorf("bad index: code=%d, want %d", code, ExitUsage)
	}

	// ExitVerifyFail (3)
	badCert := filepath.Join(t.TempDir(), "bad.cert.json")
	if err := os.WriteFile(badCert, []byte(`{"cert_version":"titancert-v1","n":10}`), 0o600); err != nil {
		t.Fatalf("write bad cert: %v", err)
	}
	if code := Run(context.Background(), []string{"verify", badCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("bad cert: code=%d, want %d", code, ExitVerifyFail)
	}

	// ExitRuntimeIO (4): inproc RAM exceeded (E-06) & unsafe spill dir G:\
	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return &sysinfo.HostInfo{
				RAMTotalBytes:   64 << 30,
				RAMAvailBytes:   50 << 30,
				SpillDir:        `G:\My Drive\fib`,
				SpillFS:         "NTFS",
				DiskFreeBytes:   447 << 30,
				DiskUsableBytes: 412 << 30,
				IOBackendMode:   sysinfo.IOBackendPreadPoolDirect,
			}, nil
		},
		probeRAMFn: func() (uint64, uint64, error) {
			return 64 << 30, 50 << 30, nil
		},
	}
	if code := r.run(context.Background(), []string{"calc", "1T", "--engine", "inproc"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("inproc 1T E-06: code=%d, want %d", code, ExitRuntimeIO)
	}
	if code := r.run(context.Background(), []string{"plan", "1T", "--engine", "cpu", "--spill-dir", `G:\My Drive\fib`}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("unsafe spill dir G:\\: code=%d, want %d", code, ExitRuntimeIO)
	}

	// ExitTimeout (5): canceled context or expired timeout.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := Run(cctx, []string{"calc", "1000"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitTimeout {
		t.Errorf("canceled context: code=%d, want %d", code, ExitTimeout)
	}
	if code := Run(context.Background(), []string{"calc", "50M", "--timeout", "1ns"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitTimeout {
		t.Errorf("expired timeout: code=%d, want %d", code, ExitTimeout)
	}

	// Doctor JSON reports local_cu_cost=0.
	var docOut bytes.Buffer
	if code := r.run(context.Background(), []string{"doctor", "--json"}, &docOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("doctor --json failed: code=%d", code)
	}
	var docRep DoctorJSONReport
	if err := json.Unmarshal(docOut.Bytes(), &docRep); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v", err)
	}
	if docRep.LocalCUCost != 0 || !docRep.OK || docRep.IOBackendMode != sysinfo.IOBackendPreadPoolDirect {
		t.Errorf("unexpected doctor report: %+v", docRep)
	}

	// Also verify multi-frame list bin + verify end-to-end.
	listDir := t.TempDir()
	listOut := filepath.Join(listDir, "list.fibc")
	listCert := filepath.Join(listDir, "list.cert.json")
	if code := Run(context.Background(), []string{"list", "10,93,94,1000,1005,3000", "--format", "bin", "-o", listOut, "--cert-out", listCert, "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("list bin failed with code %d", code)
	}
	var verListOut bytes.Buffer
	if code := Run(context.Background(), []string{"verify", listOut, "--json"}, &verListOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("verify list.fibc failed with code %d", code)
	}
	var verListRep VerifyJSONReport
	if err := json.Unmarshal(verListOut.Bytes(), &verListRep); err != nil {
		t.Fatalf("unmarshal verify list JSON: %v", err)
	}
	if verListRep.Items != 6 || verListRep.Status != "VERIFIED_END_TO_END" {
		t.Errorf("unexpected verify list report: %+v", verListRep)
	}

	// Non-JSON outputs for doctor, plan, calc, list, verify.
	for _, args := range [][]string{
		{"doctor"},
		{"plan", "10"},
		{"calc", "10"},
		{"calc", "10", "--format", "none"},
		{"list", "10,94"},
		{"verify", listOut},
	} {
		if code := r.run(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
			t.Errorf("text output run(%v) failed with code %d", args, code)
		}
	}

	// Classify error directly to ensure all branches work.
	if classifyError(errors.New("generic runtime io")) != ExitRuntimeIO {
		t.Error("expected ExitRuntimeIO for generic error")
	}
	if classifyError(fibc.ErrInvalidFormat) != ExitVerifyFail {
		t.Error("expected ExitVerifyFail for fibc.ErrInvalidFormat")
	}
}

func TestWorkerDispatchFallbackAndEdgeCases(t *testing.T) {
	t.Parallel()

	spillDir := t.TempDir()
	var capturedCfgs []protocol.SessionConfig
	mockHost := &sysinfo.HostInfo{
		OS:                "linux",
		Arch:              "amd64",
		CPUCores:          16,
		RAMTotalBytes:     64 << 30,
		RAMAvailBytes:     50 << 30,
		SpillDir:          spillDir,
		SpillFS:           "ext4",
		SpillFSSafe:       true,
		DiskFreeBytes:     447 << 30,
		DiskUsableBytes:   412 << 30,
		DiskProfile:       sysinfo.DiskProfileA,
		HasGPU:            true,
		GPUName:           "RTX 5080",
		GPUVRAMTotalBytes: 16 << 30,
		CPUWorkerPath:     "/mock/fibtitan-cpu",
		CUDAWorkerPath:    "", // Trigger E-09 auto fallback cuda -> cpu
	}

	makeMockResult := func(cfg protocol.SessionConfig) *protocol.SessionResult {
		items := make([]protocol.CommittedResult, len(cfg.Init.Targets))
		for i, n := range cfg.Init.Targets {
			var zeroDisk, zeroCU, ramPeak, elapsed uint64 = 8192, 0, 1 << 20, 12
			bitlen := oracle.ExactBitlen(n)
			limbs := fibc.LimbsCount(bitlen)
			low := oracle.FastDoublingMod2Pow64W(n, int(min(limbs, fibc.BoundaryLimbWindow)))
			primes, _ := oracle.DrawChallengePrimes(16)
			residues := make([]uint64, len(primes))
			for j, p := range primes {
				residues[j], _ = oracle.FastDoublingModUint64(n, p)
			}
			cert := oracle.TitanCertificate{
				CertVersion:     oracle.CertVersionV11,
				ProtocolVersion: oracle.ProtocolVersion,
				Engine:          "cpu",
				Regime:          cfg.Init.Regime,
				N:               n,
				Bitlen:          bitlen,
				Limbs:           limbs,
				FIBCSHA256:      strings.Repeat("a", 64),
				BoundarySHA256:  fibc.BoundarySHA256(n, bitlen, limbs, low, low),
				LowLimbs:        low,
				TopLimbs:        low,
				Sci:             "1.974027e+19",
				SciPrecision:    7,
				ParentCassiniOK: true,
				StepModOK:       true,
				ChallengePrimes: primes,
				Residues:        residues,
				PeakDiskBytes:   &zeroDisk,
				RAMPeakBytes:    &ramPeak,
				ElapsedMS:       &elapsed,
				LocalCUCost:     &zeroCU,
			}
			_ = oracle.SealCert(&cert)
			items[i] = protocol.CommittedResult{
				ItemIndex:      i,
				N:              n,
				Engine:         "cpu",
				Regime:         cfg.Init.Regime,
				Bitlen:         bitlen,
				Limbs:          limbs,
				FIBCSHA256:     cert.FIBCSHA256,
				BoundarySHA256: cert.BoundarySHA256,
				Sci:            cert.Sci,
				Certificate:    cert,
			}
		}
		return &protocol.SessionResult{
			Items:         items,
			PeakDiskBytes: 8192,
			RAMPeakBytes:  1 << 20,
			ElapsedMS:     12,
		}
	}

	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return mockHost, nil
		},
		probeRAMFn: func() (uint64, uint64, error) {
			return 64 << 30, 50 << 30, nil
		},
		runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
			capturedCfgs = append(capturedCfgs, cfg)
			return makeMockResult(cfg), nil
		},
	}

	// 1. calc via native worker with E-09 fallback cuda -> cpu and real Ed25519 key + valid checkpoint.
	_, workerPriv, _ := ed25519.GenerateKey(rand.Reader)
	workerKeyPath := filepath.Join(t.TempDir(), "worker.key")
	_ = os.WriteFile(workerKeyPath, workerPriv.Seed(), 0o600)
	workerResumeDir := makeValidTestCheckpointDir(t, 94, 47, 1, nil)
	var calcOut bytes.Buffer
	code := r.run(context.Background(), []string{
		"calc", "94",
		"--leaf-limbs", "64",
		"--merkle-chunk=16MiB",
		"--sign-key", workerKeyPath,
		"--resume", workerResumeDir,
		"--worker-dir", "/mock",
		"--json",
	}, &calcOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("worker calc fallback failed: code=%d", code)
	}
	if len(capturedCfgs) != 1 || capturedCfgs[0].WorkerBinaryPath != "/mock/fibtitan-cpu" || capturedCfgs[0].Init.LeafLimbs != 64 {
		t.Fatalf("unexpected captured calc worker config: %+v", capturedCfgs)
	}

	// 2. list via native worker (verifies mapDAGToProtocol + ListJSONReport).
	var listOut bytes.Buffer
	code = r.run(context.Background(), []string{
		"list", "10,94,1000",
		"--engine", "cpu",
		"--leaf-limbs", "64",
		"--json",
	}, &listOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("worker list failed: code=%d", code)
	}
	if len(capturedCfgs) != 2 || capturedCfgs[1].Init.DAG == nil || len(capturedCfgs[1].Init.DAG.TargetNodeIDs) != 3 {
		t.Fatalf("expected DAG payload in worker list INIT, got %+v", capturedCfgs[1].Init.DAG)
	}

	// 3. Explicit CUDA selection when CUDAWorkerPath is set.
	cudaHost := *mockHost
	cudaHost.CUDAWorkerPath = "/mock/fibtitan-cuda"
	rCUDA := &runner{
		probeFn:    func(context.Context, string, string) (*sysinfo.HostInfo, error) { return &cudaHost, nil },
		probeRAMFn: r.probeRAMFn,
		runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
			if cfg.WorkerBinaryPath != "/mock/fibtitan-cuda" {
				t.Errorf("expected cuda worker, got %q", cfg.WorkerBinaryPath)
			}
			return makeMockResult(cfg), nil
		},
	}
	if c := rCUDA.run(context.Background(), []string{"calc", "94", "--engine", "cuda", "--leaf-limbs", "64"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitOK {
		t.Fatalf("cuda worker calc failed: code=%d", c)
	}

	// 4. Worker failure and probe failures.
	rFail := &runner{
		probeFn:    func(context.Context, string, string) (*sysinfo.HostInfo, error) { return nil, errors.New("probe boom") },
		probeRAMFn: func() (uint64, uint64, error) { return 0, 0, errors.New("ram probe boom") },
		runWorkerFn: func(context.Context, protocol.SessionConfig) (*protocol.SessionResult, error) {
			return nil, protocol.ErrWorkerError
		},
	}
	for _, args := range [][]string{
		{"doctor"},
		{"plan", "1T", "--engine", "cpu"},
		{"calc", "1T", "--engine", "cpu"},
		{"calc", "1T", "--engine", "inproc"},
		{"list", "1T", "--engine", "inproc"},
		{"list", "1T", "--engine", "cpu"},
	} {
		if c := rFail.run(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitRuntimeIO {
			t.Errorf("rFail.run(%v) = %d, want %d", args, c, ExitRuntimeIO)
		}
	}

	rZeroRAM := &runner{
		probeFn:    r.probeFn,
		probeRAMFn: func() (uint64, uint64, error) { return 0, 0, nil },
	}
	if c := rZeroRAM.run(context.Background(), []string{"calc", "1T", "--engine", "inproc"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitRuntimeIO {
		t.Errorf("zero RAM inproc = %d, want %d", c, ExitRuntimeIO)
	}

	// 5. Additional parser, verify, and helper edge cases.
	for _, args := range [][]string{
		{"calc", "10", "--help"},
		{"calc", "10", "--merkle-chunk=0", "--json=true", "--quiet=1", "--punch-hole=0"},
		{"calc", "10", "--merkle-chunk=16777216"},
	} {
		if _, pErr := ParseArgs(args); pErr != nil {
			t.Errorf("ParseArgs(%v) unexpected error: %v", args, pErr)
		}
	}
	for _, args := range [][]string{
		{"version", "extra"},
		{"doctor", "extra"},
		{"calc", "10", "--merkle-chunk="},
		{"calc", "10", "--merkle-chunk=badM"},
		{"calc", "10", "--merkle-chunk=badMiB"},
		{"calc", "10", "--merkle-chunk=bad"},
		{"calc", "10", "--leaf-limbs=bad"},
		{"calc", "999999999999999999999999999"},
	} {
		if _, pErr := ParseArgs(args); pErr == nil {
			t.Errorf("ParseArgs(%v) succeeded, expected error", args)
		}
	}

	// Nil stdout/stderr, verify quiet text mode, verify cert text notice, verify missing file.
	if c := Run(context.Background(), []string{"version"}, nil, nil); c != ExitOK {
		t.Errorf("Run with nil writers failed: %d", c)
	}
	tmpDir := t.TempDir()
	certFile := filepath.Join(tmpDir, "c.cert.json")
	if c := Run(context.Background(), []string{"calc", "10", "--cert-out", certFile}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitOK {
		t.Fatalf("calc 10 --cert-out failed: %d", c)
	}
	var certTextOut bytes.Buffer
	if c := Run(context.Background(), []string{"verify", certFile}, &certTextOut, &bytes.Buffer{}); c != ExitOK || !strings.Contains(certTextOut.String(), "notice:") {
		t.Errorf("verify cert text: code=%d out=%q", c, certTextOut.String())
	}
	var quietVerOut bytes.Buffer
	if c := Run(context.Background(), []string{"verify", "-q", certFile}, &quietVerOut, &bytes.Buffer{}); c != ExitOK || quietVerOut.Len() != 0 {
		t.Errorf("verify -q cert: code=%d out=%q", c, quietVerOut.String())
	}
	if c := Run(context.Background(), []string{"verify", filepath.Join(tmpDir, "missing.fibc")}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("verify missing file: code=%d, want %d", c, ExitVerifyFail)
	}

	// Forged FIBC frame with wrong bitlen / wrong value.
	var forged bytes.Buffer
	_, _ = fibc.WriteFrame(&forged, 10, 6, []uint64{54}) // F(10)=55, forged=54
	forgedPath := filepath.Join(tmpDir, "forged.fibc")
	_ = os.WriteFile(forgedPath, forged.Bytes(), 0o600)
	if c := Run(context.Background(), []string{"verify", forgedPath}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("verify forged fibc: code=%d, want %d", c, ExitVerifyFail)
	}

	// Partial .tmp inside checkpoint dir is purged even on failed run, while committed checkpoint.json remains.
	ckptDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(ckptDir, "checkpoint.json.tmp"), []byte("partial"), 0o600)
	_ = os.WriteFile(filepath.Join(ckptDir, "checkpoint.json"), []byte("committed"), 0o600)
	purgeRunArtifacts(t.TempDir(), ckptDir, false, false)
	if _, err := os.Stat(filepath.Join(ckptDir, "checkpoint.json.tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Error("expected partial .tmp purged in ckptDir on failure")
	}
	if _, err := os.Stat(filepath.Join(ckptDir, "checkpoint.json")); err != nil {
		t.Error("expected committed checkpoint.json preserved on failure for --resume")
	}
	if durationToUint64MS(-time.Second) != 0 {
		t.Error("expected 0 for negative duration")
	}
}

func TestFallbackCudaToCpuReplansGeometry(t *testing.T) {
	t.Parallel()

	mockHost := &sysinfo.HostInfo{
		OS:                "linux",
		Arch:              "amd64",
		CPUCores:          24,
		RAMTotalBytes:     50 << 30,
		RAMAvailBytes:     40 << 30,
		SpillDir:          t.TempDir(),
		SpillFS:           "ext4",
		SpillFSSafe:       true,
		DiskFreeBytes:     447 << 30,
		DiskUsableBytes:   412 << 30,
		DiskProfile:       sysinfo.DiskProfileA,
		HasGPU:            true,
		GPUName:           "RTX 5080",
		GPUVRAMTotalBytes: 16 << 30,
		CPUWorkerPath:     "/mock/fibtitan-cpu",
		CUDAWorkerPath:    "",
	}
	var gotCfg protocol.SessionConfig
	r := &runner{
		probeFn:    func(context.Context, string, string) (*sysinfo.HostInfo, error) { return mockHost, nil },
		probeRAMFn: func() (uint64, uint64, error) { return 50 << 30, 40 << 30, nil },
		runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
			gotCfg = cfg
			return &protocol.SessionResult{
				Items: []protocol.CommittedResult{{
					N:              100_000_000,
					Engine:         "cpu",
					Regime:         cfg.Init.Regime,
					Bitlen:         oracle.ExactBitlen(100_000_000),
					Limbs:          fibc.LimbsCount(oracle.ExactBitlen(100_000_000)),
					FIBCSHA256:     strings.Repeat("a", 64),
					BoundarySHA256: strings.Repeat("b", 64),
					Sci:            "1.000000e+20",
				}},
			}, nil
		},
	}

	if code := r.run(context.Background(), []string{"calc", "100M", "--engine", "auto", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("auto fallback calc 100M failed: code=%d", code)
	}
	if gotCfg.WorkerBinaryPath != "/mock/fibtitan-cpu" {
		t.Errorf("expected cpu worker binary, got %q", gotCfg.WorkerBinaryPath)
	}
	// E-05/E-09: CPU fallback must NOT inherit DefaultGPULeafLimbs (3<<26 = 201,326,592);
	// for 40 GiB RAMAvail, CPU leaf is floor((40 GiB / 128) * 45 / 100) = 150,994,944.
	if gotCfg.Init.LeafLimbs == sysinfo.DefaultGPULeafLimbs {
		t.Errorf("fallback inherited GPU leaf_limbs %d instead of re-planning for CPU", gotCfg.Init.LeafLimbs)
	}
}

func TestCLICalcVerifyTitanCertV11MerkleEd25519(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	privPath := filepath.Join(tmpDir, "test.key")
	pubPath := filepath.Join(tmpDir, "test.pub")
	if wErr := os.WriteFile(privPath, priv.Seed(), 0o600); wErr != nil {
		t.Fatalf("write priv key: %v", wErr)
	}
	if wErr := os.WriteFile(pubPath, pub, 0o600); wErr != nil {
		t.Fatalf("write pub key: %v", wErr)
	}

	// (a) Default D-08 mode: calc 1M --merkle-chunk 16M --sign-key <priv> --cert-out <cert> --json
	certPath := filepath.Join(tmpDir, "f1m.cert.json")
	var calcOut bytes.Buffer
	code := Run(context.Background(), []string{
		"calc", "1M",
		"--merkle-chunk", "16M",
		"--sign-key", privPath,
		"--cert-out", certPath,
		"--json",
	}, &calcOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("calc 1M v1.1 signed failed: code=%d", code)
	}
	var calcRep CalcJSONReport
	if uErr := json.Unmarshal(calcOut.Bytes(), &calcRep); uErr != nil {
		t.Fatalf("unmarshal calcRep: %v", uErr)
	}
	if calcRep.Certificate.CertVersion != oracle.CertVersionV11 ||
		calcRep.Certificate.MerkleChunkBytes != fibc.DefaultMerkleChunkBytes ||
		len(calcRep.Certificate.MerkleRootSHA256) != 64 ||
		len(calcRep.Certificate.Ed25519Pubkey) != 64 ||
		len(calcRep.Certificate.Ed25519Sig) != 128 {
		t.Fatalf("unexpected v1.1 signed cert fields: %+v", calcRep.Certificate)
	}
	if stat, sErr := os.Stat(certPath); sErr != nil || stat.Size() > oracle.MaxCertJSONBytes {
		t.Fatalf("cert file size check failed: stat=%v err=%v", stat, sErr)
	}

	// Verify .cert.json with --verify-pubkey: CERT_CONSISTENT_NOT_E2E_PROOF, ed25519_verified=true, merkle_verified=false.
	var verCertOut bytes.Buffer
	code = Run(context.Background(), []string{"verify", certPath, "--verify-pubkey", pubPath, "--json"}, &verCertOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("verify signed cert failed: code=%d", code)
	}
	var verCertRep VerifyJSONReport
	if uErr := json.Unmarshal(verCertOut.Bytes(), &verCertRep); uErr != nil {
		t.Fatalf("unmarshal verCertRep: %v", uErr)
	}
	if verCertRep.Status != "CERT_CONSISTENT_NOT_E2E_PROOF" || !verCertRep.Ed25519Verified || verCertRep.MerkleVerified ||
		verCertRep.ParentCassiniOK == nil || !*verCertRep.ParentCassiniOK ||
		verCertRep.StepModOK == nil || !*verCertRep.StepModOK {
		t.Errorf("unexpected verify signed cert report: %+v", verCertRep)
	}

	// Wrong public key must fail with ExitVerifyFail (3).
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherPubPath := filepath.Join(tmpDir, "other.pub")
	_ = os.WriteFile(otherPubPath, otherPub, 0o600)
	if c := Run(context.Background(), []string{"verify", certPath, "--pubkey", otherPubPath}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("wrong pubkey exit code = %d, want %d", c, ExitVerifyFail)
	}

	// Unsigned cert with --require-ed25519 must fail with ExitVerifyFail (3).
	unsignedCert := filepath.Join(tmpDir, "unsigned.cert.json")
	if c := Run(context.Background(), []string{"calc", "94", "--cert-out", unsignedCert}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitOK {
		t.Fatalf("calc 94 unsigned failed: %d", c)
	}
	if c := Run(context.Background(), []string{"verify", unsignedCert, "--require-ed25519"}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("unsigned cert with --require-ed25519 exit code = %d, want %d", c, ExitVerifyFail)
	}

	// On POSIX, overly permissive private key (0644) must fail closed.
	if runtime.GOOS != "windows" {
		badPermKey := filepath.Join(tmpDir, "world.key")
		_ = os.WriteFile(badPermKey, priv.Seed(), 0o644)
		_ = os.Chmod(badPermKey, 0o644)
		if c := Run(context.Background(), []string{"calc", "94", "--sign-ed25519", badPermKey}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
			t.Errorf("0644 private key exit code = %d, want %d", c, ExitVerifyFail)
		}
	}

	// (b) Opt-in bin mode: verify <fibc> --merkle-chunk 16M --json recomputes root, omits cassini/step, merkle_verified=false.
	fibcPath := filepath.Join(tmpDir, "f1m.fibc")
	cert2Path := filepath.Join(tmpDir, "f1m_bin.cert.json")
	code = Run(context.Background(), []string{
		"calc", "1M",
		"--format", "bin",
		"-o", fibcPath,
		"--merkle-chunk", "16M",
		"--sign-ed25519", privPath,
		"--cert-out", cert2Path,
		"--json",
	}, &bytes.Buffer{}, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("calc 1M bin signed failed: code=%d", code)
	}

	var verBinOut bytes.Buffer
	code = Run(context.Background(), []string{"verify", fibcPath, "--merkle-chunk", "16M", "--json"}, &verBinOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("verify fibc --merkle-chunk failed: code=%d", code)
	}
	var verBinRep VerifyJSONReport
	if uErr := json.Unmarshal(verBinOut.Bytes(), &verBinRep); uErr != nil {
		t.Fatalf("unmarshal verBinRep: %v", uErr)
	}
	if verBinRep.Status != "VERIFIED_END_TO_END" || verBinRep.ParentCassiniOK != nil || verBinRep.StepModOK != nil ||
		verBinRep.MerkleRootSHA256 != calcRep.Certificate.MerkleRootSHA256 || verBinRep.MerkleVerified {
		t.Errorf("unexpected verify fibc --merkle-chunk report: %+v", verBinRep)
	}

	// (c) Verify O(log C) chunk inclusion proof against expected Merkle root -> merkle_verified=true.
	var verProofOut bytes.Buffer
	code = Run(context.Background(), []string{
		"verify", fibcPath,
		"--merkle-chunk", "16M",
		"--verify-merkle-chunk", "0",
		"--merkle-root", calcRep.Certificate.MerkleRootSHA256,
		"--json",
	}, &verProofOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("verify fibc chunk inclusion proof failed: code=%d", code)
	}
	var verProofRep VerifyJSONReport
	if uErr := json.Unmarshal(verProofOut.Bytes(), &verProofRep); uErr != nil {
		t.Fatalf("unmarshal verProofRep: %v", uErr)
	}
	if !verProofRep.MerkleVerified || verProofRep.Status != "VERIFIED_END_TO_END" {
		t.Errorf("expected merkle_verified=true, got %+v", verProofRep)
	}

	// Wrong expected Merkle root or out-of-range chunk index -> ExitVerifyFail (3).
	if c := Run(context.Background(), []string{
		"verify", fibcPath, "--merkle-chunk", "16M", "--merkle-root", strings.Repeat("0", 64),
	}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("wrong --merkle-root exit code = %d, want %d", c, ExitVerifyFail)
	}
	if c := Run(context.Background(), []string{
		"verify", fibcPath, "--merkle-chunk", "16M", "--verify-merkle-chunk", "99",
	}, &bytes.Buffer{}, &bytes.Buffer{}); c != ExitVerifyFail {
		t.Errorf("oob --verify-merkle-chunk exit code = %d, want %d", c, ExitVerifyFail)
	}

	// (d) list inproc with --merkle-chunk and --sign-key signs every target certificate.
	listCertPath := filepath.Join(tmpDir, "list_signed.cert.json")
	var listOut bytes.Buffer
	code = Run(context.Background(), []string{
		"list", "10,94",
		"--merkle-chunk", "1M",
		"--sign-key", privPath,
		"--cert-out", listCertPath,
		"--json",
	}, &listOut, &bytes.Buffer{})
	if code != ExitOK {
		t.Fatalf("list signed failed: code=%d", code)
	}
	var listRep ListJSONReport
	if uErr := json.Unmarshal(listOut.Bytes(), &listRep); uErr != nil {
		t.Fatalf("unmarshal listRep: %v", uErr)
	}
	for i := range listRep.Items {
		c := &listRep.Items[i].Certificate
		if c.MerkleChunkBytes != fibc.MinMerkleChunkBytes || len(c.MerkleRootSHA256) != 64 || len(c.Ed25519Sig) != 128 {
			t.Errorf("list item[%d] missing Merkle/Ed25519 fields: %+v", i, c)
		}
		if vErr := oracle.VerifyCertV11(c, oracle.VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); vErr != nil {
			t.Errorf("list item[%d] VerifyCertV11 failed: %v", i, vErr)
		}
	}
}

func TestCLIMerkleAndEd25519ErrorPathsAndEdgeCases(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	// Parse validation for --merkle-root and --verify-merkle-chunk.
	for _, args := range [][]string{
		{"verify", "a.fibc", "--merkle-root", "short"},
		{"verify", "a.fibc", "--merkle-root", strings.Repeat("!", 64)},
		{"verify", "a.fibc", "--merkle-root", strings.Repeat("g", 64)},
		{"verify", "a.fibc", "--verify-merkle-chunk", "not-a-num"},
		{"verify", "a.fibc", "--verify-merkle-chunk", "-1"},
	} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("ParseArgs(%v) expected error, got nil", args)
		}
	}

	// Default --merkle-chunk to 16 MiB when --verify-merkle-chunk or --merkle-root is set without --merkle-chunk.
	cmdAutoChunk, err := ParseArgs([]string{"verify", "a.fibc", "--verify-merkle-chunk", "0"})
	if err != nil || cmdAutoChunk.MerkleChunkBytes != fibc.DefaultMerkleChunkBytes {
		t.Fatalf("expected auto 16 MiB merkle chunk, got cmd=%+v err=%v", cmdAutoChunk, err)
	}
	cmdAutoRoot, err := ParseArgs([]string{"verify", "a.fibc", "--merkle-root", strings.Repeat("A", 64)})
	if err != nil || cmdAutoRoot.MerkleChunkBytes != fibc.DefaultMerkleChunkBytes || cmdAutoRoot.ExpectedMerkleRoot != strings.Repeat("a", 64) {
		t.Fatalf("expected auto 16 MiB merkle chunk and lowercase root for --merkle-root, got cmd=%+v err=%v", cmdAutoRoot, err)
	}

	// list 0,10,94 with --merkle-chunk (0-limb F(0) frame) in both default sci and bin modes.
	binList := filepath.Join(tmpDir, "list01094.fibc")
	var listSciOut bytes.Buffer
	if code := Run(context.Background(), []string{"list", "0,10,94", "--merkle-chunk", "1M", "--json"}, &listSciOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("list 0,10,94 --merkle-chunk 1M failed: %d", code)
	}
	if code := Run(context.Background(), []string{"list", "0,10,94", "--format", "bin", "-o", binList, "--merkle-chunk", "1M", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("list 0,10,94 bin --merkle-chunk 1M failed: %d", code)
	}

	// perFrameMerkleCollector: 1-byte split writes, corrupt header, invalid chunk size, attachPerFrameMerkle mismatch.
	rawList, rErr := os.ReadFile(binList)
	if rErr != nil {
		t.Fatalf("read %s: %v", binList, rErr)
	}
	col := newPerFrameMerkleCollector(fibc.MinMerkleChunkBytes)
	for i := range rawList {
		if _, wErr := col.Write(rawList[i : i+1]); wErr != nil {
			t.Fatalf("split write at byte %d: %v", i, wErr)
		}
	}
	if len(col.roots) != 3 {
		t.Fatalf("expected 3 per-frame merkle roots, got %d", len(col.roots))
	}
	badCol := newPerFrameMerkleCollector(fibc.MinMerkleChunkBytes)
	if _, wErr := badCol.Write(make([]byte, fibc.HeaderSize)); wErr == nil {
		t.Error("expected error on corrupt header in perFrameMerkleCollector")
	}
	invalidChunkCol := newPerFrameMerkleCollector(123)
	if _, wErr := invalidChunkCol.Write(rawList[:fibc.HeaderSize]); wErr == nil {
		t.Error("expected error on invalid chunk size in perFrameMerkleCollector")
	}
	if mErr := attachPerFrameMerkle(nil, fibc.MinMerkleChunkBytes, []string{"a"}); !errors.Is(mErr, errVerifyIntegrity) {
		t.Errorf("attachPerFrameMerkle mismatch err = %v, want errVerifyIntegrity", mErr)
	}

	// verifyCertStream: missing --verify-pubkey, tampered sci, oversized cert, unknown field.
	validCert := filepath.Join(tmpDir, "f94.cert.json")
	if code := Run(context.Background(), []string{"calc", "94", "--cert-out", validCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 94 failed: %d", code)
	}
	if code := Run(context.Background(), []string{"verify", validCert, "--verify-pubkey", filepath.Join(tmpDir, "missing.pub")}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("missing --verify-pubkey exit = %d, want %d", code, ExitVerifyFail)
	}
	certBytes, _ := os.ReadFile(validCert)
	var certObj oracle.TitanCertificate
	_ = json.Unmarshal(certBytes, &certObj)
	certObj.Sci = "9.999999e+19"
	_ = oracle.SealCert(&certObj)
	badSciCert := filepath.Join(tmpDir, "bad_sci.cert.json")
	badSciRaw, _ := json.Marshal(&certObj)
	_ = os.WriteFile(badSciCert, badSciRaw, 0o600)
	if code := Run(context.Background(), []string{"verify", badSciCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("tampered sci cert exit = %d, want %d", code, ExitVerifyFail)
	}
	oversizedCert := filepath.Join(tmpDir, "oversized.cert.json")
	_ = os.WriteFile(oversizedCert, bytes.Repeat([]byte{' '}, MaxCertFileBytes+16), 0o600)
	if code := Run(context.Background(), []string{"verify", oversizedCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("oversized cert exit = %d, want %d", code, ExitVerifyFail)
	}
	unknownFieldCert := filepath.Join(tmpDir, "unknown.cert.json")
	_ = os.WriteFile(unknownFieldCert, []byte(`{"unknown_field":1}`), 0o600)
	if code := Run(context.Background(), []string{"verify", unknownFieldCert}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("unknown field cert exit = %d, want %d", code, ExitVerifyFail)
	}

	// verifySingleFrameMath error branches.
	primes, _ := oracle.DrawChallengePrimes(16)
	badFrames := []*fibc.FrameSummary{
		{N: oracle.MaxSupportedIndex + 1},
		{N: 10, Bitlen: 99},
		{N: 10, Bitlen: 6, LowLimbs: []uint64{999}},
		{N: 10, Bitlen: 6, LowLimbs: []uint64{55}, TopLimbs: []uint64{999}},
		{N: 10, Bitlen: 6, LowLimbs: []uint64{55}, TopLimbs: []uint64{55}, Residues: make([]uint64, len(primes))},
	}
	for i, fs := range badFrames {
		if vErr := verifySingleFrameMath(fs, primes); !errors.Is(vErr, errVerifyIntegrity) {
			t.Errorf("badFrames[%d] err = %v, want errVerifyIntegrity", i, vErr)
		}
	}

	// verifyFIBCChunkInclusion error on missing path / missing file.
	if _, vErr := verifyFIBCChunkInclusion(filepath.Join(tmpDir, "no_such_dir", "missing.fibc"), fibc.MinMerkleChunkBytes, 0, [32]byte{}); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("verifyFIBCChunkInclusion missing dir err = %v", vErr)
	}
	if _, vErr := verifyFIBCChunkInclusion(filepath.Join(tmpDir, "missing.fibc"), fibc.MinMerkleChunkBytes, 0, [32]byte{}); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("verifyFIBCChunkInclusion missing file err = %v", vErr)
	}

	// purgeSpillDir: keeps subdirs & normal files, removes all temp patterns.
	spillDir := filepath.Join(tmpDir, "spill")
	subDir := filepath.Join(spillDir, "nested")
	_ = os.MkdirAll(subDir, 0o700)
	_ = os.WriteFile(filepath.Join(spillDir, ".fibtitan_slab_0.tmp"), []byte("a"), 0o600)
	_ = os.WriteFile(filepath.Join(spillDir, ".fibtitan-abc.tmp"), []byte("b"), 0o600)
	_ = os.WriteFile(filepath.Join(spillDir, "out.fibc.tmp"), []byte("c"), 0o600)
	_ = os.WriteFile(filepath.Join(spillDir, "keep.txt"), []byte("d"), 0o600)
	purgeSpillDir(spillDir)
	purgeSpillDir(filepath.Join(tmpDir, "nonexistent_spill"))
	entries, _ := os.ReadDir(spillDir)
	if len(entries) != 2 {
		t.Errorf("purgeSpillDir expected 2 surviving entries (nested + keep.txt), got %d", len(entries))
	}

	// writeBytesAtomically error when parent path is a regular file.
	blockerFile := filepath.Join(tmpDir, "not_a_dir")
	_ = os.WriteFile(blockerFile, []byte("x"), 0o600)
	if wErr := writeBytesAtomically(filepath.Join(blockerFile, "out.cert.json"), []byte("{}")); wErr == nil {
		t.Error("expected writeBytesAtomically error when parent is a regular file")
	}

	// resolveNativePlanAndWorker error branches (probe error + missing worker).
	rProbeErr := &runner{
		probeFn: func(_ context.Context, _, _ string) (*sysinfo.HostInfo, error) {
			return nil, errors.New("probe boom")
		},
	}
	if code := rProbeErr.run(context.Background(), []string{"calc", "10", "--engine", "cpu"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("probe error exit = %d, want %d", code, ExitRuntimeIO)
	}
	rNoWorker := &runner{
		probeFn: func(_ context.Context, _, _ string) (*sysinfo.HostInfo, error) {
			return &sysinfo.HostInfo{
				RAMTotalBytes:   32 << 30,
				RAMAvailBytes:   24 << 30,
				SpillDir:        tmpDir,
				SpillFSSafe:     true,
				DiskFreeBytes:   100 << 30,
				DiskUsableBytes: 80 << 30,
			}, nil
		},
	}
	if code := rNoWorker.run(context.Background(), []string{"calc", "10", "--engine", "cpu"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("missing worker exit = %d, want %d", code, ExitRuntimeIO)
	}

	// classifyError coverage across ARC-07 codes.
	if got := classifyError(context.DeadlineExceeded); got != ExitTimeout {
		t.Errorf("classifyError(DeadlineExceeded) = %d, want %d", got, ExitTimeout)
	}
	if got := classifyError(dag.ErrTooManyTargets); got != ExitUsage {
		t.Errorf("classifyError(ErrTooManyTargets) = %d, want %d", got, ExitUsage)
	}
	if got := classifyError(oracle.ErrEd25519SignatureInvalid); got != ExitVerifyFail {
		t.Errorf("classifyError(ErrEd25519SignatureInvalid) = %d, want %d", got, ExitVerifyFail)
	}
	if got := classifyError(errors.New("generic io")); got != ExitRuntimeIO {
		t.Errorf("classifyError(generic) = %d, want %d", got, ExitRuntimeIO)
	}
}

func makeValidTestCheckpointDir(t *testing.T, targetN, stepM, bitIdx uint64, priv ed25519.PrivateKey) string {
	t.Helper()
	dir := t.TempDir()

	writeState := func(filename string, n uint64) (shaHex string, modM1, modM2 uint64) {
		p := filepath.Join(dir, filename)
		var out bytes.Buffer
		if code := Run(context.Background(), []string{"calc", formatUint64(n), "--format", "bin", "-o", p, "--json"}, &out, &bytes.Buffer{}); code != ExitOK {
			t.Fatalf("generate state %s (N=%d) failed: %d", filename, n, code)
		}
		var rep CalcJSONReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal state %s: %v", filename, err)
		}
		m1, _ := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM1)
		m2, _ := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM2)
		return rep.FIBCSHA256, m1, m2
	}

	shaA, aM1, aM2 := writeState("state_a.fibc", stepM)
	shaB, bM1, bM2 := writeState("state_b.fibc", stepM+1)

	m := CheckpointManifest{
		CheckpointVersion: CheckpointVersionV1,
		TargetN:           targetN,
		StepM:             stepM,
		BitIndex:          bitIdx,
		StateRepr:         "pair_F_Fp1",
		StateASHA256:      shaA,
		StateBSHA256:      shaB,
		ParentCassiniOK:   true,
		StateAModM1:       aM1,
		StateAModM2:       aM2,
		StateBModM1:       bM1,
		StateBModM2:       bM2,
	}
	m.ManifestSHA256 = ComputeCheckpointManifestSHA256(&m)
	if len(priv) > 0 {
		if err := SignCheckpointManifestEd25519(&m, priv); err != nil {
			t.Fatalf("sign checkpoint manifest: %v", err)
		}
	}
	raw, err := json.MarshalIndent(&m, "", "  ")
	if err != nil {
		t.Fatalf("marshal checkpoint manifest: %v", err)
	}
	if wErr := os.WriteFile(filepath.Join(dir, "checkpoint.json"), append(raw, '\n'), 0o600); wErr != nil {
		t.Fatalf("write checkpoint.json: %v", wErr)
	}
	return dir
}

func formatUint64(n uint64) string {
	var b [20]byte
	if n == 0 {
		return "0"
	}
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestCLICheckpointResumeFailClosedAndEd25519DomainSeparation(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	privPath := filepath.Join(tmpDir, "ckpt.key")
	pubPath := filepath.Join(tmpDir, "ckpt.pub")
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherPubPath := filepath.Join(tmpDir, "other.pub")
	_ = os.WriteFile(privPath, priv.Seed(), 0o600)
	_ = os.WriteFile(pubPath, pub, 0o600)
	_ = os.WriteFile(otherPubPath, otherPub, 0o600)

	// 1. Valid signed checkpoint passes ValidateResumeCheckpointDir and requires exact domain.
	signedDir := makeValidTestCheckpointDir(t, 1000, 500, 1, priv)
	m, err := ValidateResumeCheckpointDir(signedDir, 1000, pubPath, true)
	if err != nil || m.TargetN != 1000 || m.StepM != 500 {
		t.Fatalf("ValidateResumeCheckpointDir(valid signed) = (%+v, %v)", m, err)
	}

	// Wrong verify pubkey -> ExitVerifyFail (3).
	if _, wErr := ValidateResumeCheckpointDir(signedDir, 1000, otherPubPath, true); !errors.Is(wErr, oracle.ErrEd25519SignatureInvalid) {
		t.Errorf("wrong pubkey err = %v, want ErrEd25519SignatureInvalid", wErr)
	}
	// Missing verify pubkey file -> errVerifyIntegrity.
	if _, mErr := ValidateResumeCheckpointDir(signedDir, 1000, filepath.Join(tmpDir, "no.pub"), false); !errors.Is(mErr, errVerifyIntegrity) {
		t.Errorf("missing pubkey file err = %v, want errVerifyIntegrity", mErr)
	}

	// 2. Unsigned checkpoint: accepted without pubkey/require, rejected when --verify-pubkey or --require-ed25519 set.
	unsignedDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	if _, uErr := ValidateResumeCheckpointDir(unsignedDir, 1000, "", false); uErr != nil {
		t.Fatalf("unsigned checkpoint without require failed: %v", uErr)
	}
	if _, rErr := ValidateResumeCheckpointDir(unsignedDir, 1000, pubPath, false); !errors.Is(rErr, oracle.ErrEd25519SignatureRequired) {
		t.Errorf("unsigned checkpoint with pubkey err = %v, want ErrEd25519SignatureRequired", rErr)
	}
	if _, rErr := ValidateResumeCheckpointDir(unsignedDir, 1000, "", true); !errors.Is(rErr, oracle.ErrEd25519SignatureRequired) {
		t.Errorf("unsigned checkpoint with require err = %v, want ErrEd25519SignatureRequired", rErr)
	}

	// SignCheckpointFileIfPresent signs unsigned checkpoint.json atomically and passes verify.
	if sErr := SignCheckpointFileIfPresent(unsignedDir, priv); sErr != nil {
		t.Fatalf("SignCheckpointFileIfPresent failed: %v", sErr)
	}
	if _, vErr := ValidateResumeCheckpointDir(unsignedDir, 1000, pubPath, true); vErr != nil {
		t.Fatalf("ValidateResumeCheckpointDir after SignCheckpointFileIfPresent failed: %v", vErr)
	}
	// SignCheckpointFileIfPresent is a no-op when dir has no checkpoint.json or empty args.
	if sErr := SignCheckpointFileIfPresent(t.TempDir(), priv); sErr != nil {
		t.Errorf("SignCheckpointFileIfPresent empty dir err = %v", sErr)
	}
	if sErr := SignCheckpointFileIfPresent("", nil); sErr != nil {
		t.Errorf("SignCheckpointFileIfPresent blank args err = %v", sErr)
	}

	// 3. Cross-domain signature forged with TitanCert domain "FIBTITAN-SIG-V1" MUST fail (SEC-CERT-03).
	crossDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	rawCross, _ := os.ReadFile(filepath.Join(crossDir, "checkpoint.json"))
	var crossM CheckpointManifest
	_ = json.Unmarshal(rawCross, &crossM)
	forgedMsg := make([]byte, 0, len(oracle.SigDomainV1)+len(pub)+32)
	forgedMsg = append(forgedMsg, oracle.SigDomainV1...)
	forgedMsg = append(forgedMsg, pub...)
	digestHexBytes, _ := hex.DecodeString(crossM.ManifestSHA256)
	forgedMsg = append(forgedMsg, digestHexBytes...)
	crossM.Ed25519Pubkey = hex.EncodeToString(pub)
	crossM.Ed25519Sig = hex.EncodeToString(ed25519.Sign(priv, forgedMsg))
	crossBytes, _ := json.Marshal(&crossM)
	_ = os.WriteFile(filepath.Join(crossDir, "checkpoint.json"), crossBytes, 0o600)
	if code := Run(context.Background(), []string{"calc", "1000", "--resume", crossDir, "--verify-pubkey", pubPath}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("cross-domain checkpoint signature exit = %d, want %d", code, ExitVerifyFail)
	}

	// 4. All fail-closed mutations return ExitVerifyFail (3).
	mutateJSON := func(t *testing.T, fn func(*CheckpointManifest)) string {
		t.Helper()
		d := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
		b, _ := os.ReadFile(filepath.Join(d, "checkpoint.json"))
		var cm CheckpointManifest
		_ = json.Unmarshal(b, &cm)
		fn(&cm)
		nb, _ := json.Marshal(&cm)
		_ = os.WriteFile(filepath.Join(d, "checkpoint.json"), nb, 0o600)
		return d
	}

	mutatedDirs := []struct {
		name string
		dir  string
	}{
		{"bad_version", mutateJSON(t, func(c *CheckpointManifest) { c.CheckpointVersion = "v0" })},
		{"target_mismatch", mutateJSON(t, func(c *CheckpointManifest) { c.TargetN = 1001 })},
		{"step_m_mismatch", mutateJSON(t, func(c *CheckpointManifest) { c.StepM = 499 })},
		{"unsupported_repr", mutateJSON(t, func(c *CheckpointManifest) { c.StateRepr = "pair_F_L" })},
		{"unknown_repr", mutateJSON(t, func(c *CheckpointManifest) { c.StateRepr = "weird" })},
		{"cassini_false", mutateJSON(t, func(c *CheckpointManifest) { c.ParentCassiniOK = false })},
		{"bad_hex", mutateJSON(t, func(c *CheckpointManifest) { c.StateASHA256 = "nothex" })},
		{"manifest_tamper", mutateJSON(t, func(c *CheckpointManifest) { c.ManifestSHA256 = strings.Repeat("0", 64) })},
		{"partial_pubkey_only", mutateJSON(t, func(c *CheckpointManifest) { c.Ed25519Pubkey = strings.Repeat("a", 64) })},
		{"partial_sig_only", mutateJSON(t, func(c *CheckpointManifest) { c.Ed25519Sig = strings.Repeat("b", 128) })},
		{"bad_ed25519_hex", mutateJSON(t, func(c *CheckpointManifest) {
			c.Ed25519Pubkey = strings.Repeat("z", 64)
			c.Ed25519Sig = strings.Repeat("b", 128)
		})},
		{"bad_witness_m1", mutateJSON(t, func(c *CheckpointManifest) {
			c.StateAModM1 ^= 1
			c.ManifestSHA256 = ComputeCheckpointManifestSHA256(c)
		})},
	}
	for _, tc := range mutatedDirs {
		if code := Run(context.Background(), []string{"calc", "1000", "--resume", tc.dir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
			t.Errorf("mutation %s exit = %d, want %d", tc.name, code, ExitVerifyFail)
		}
	}

	// 1-bit flip in state_a.fibc -> ExitVerifyFail (3).
	flipDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	stateABytes, _ := os.ReadFile(filepath.Join(flipDir, "state_a.fibc"))
	stateABytes[len(stateABytes)-1] ^= 0x01
	_ = os.WriteFile(filepath.Join(flipDir, "state_a.fibc"), stateABytes, 0o600)
	if code := Run(context.Background(), []string{"calc", "1000", "--resume", flipDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("1-bit flipped state_a.fibc exit = %d, want %d", code, ExitVerifyFail)
	}

	// Symlink state_a.fibc -> ExitVerifyFail (3) on POSIX.
	if runtime.GOOS != "windows" {
		symDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
		targetCopy := filepath.Join(tmpDir, "ext_state_a.fibc")
		origA, _ := os.ReadFile(filepath.Join(symDir, "state_a.fibc"))
		_ = os.WriteFile(targetCopy, origA, 0o600)
		_ = os.Remove(filepath.Join(symDir, "state_a.fibc"))
		if sErr := os.Symlink(targetCopy, filepath.Join(symDir, "state_a.fibc")); sErr == nil {
			if code := Run(context.Background(), []string{"calc", "1000", "--resume", symDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
				t.Errorf("symlink state_a.fibc exit = %d, want %d", code, ExitVerifyFail)
			}
		}
	}

	// Unsafe checkpoint-dir & resume path -> ExitRuntimeIO (4) (EF-11).
	unsafeDir := "/mnt/g/ckpt"
	if runtime.GOOS == "windows" {
		unsafeDir = `G:\My Drive\ckpt`
	}
	if code := Run(context.Background(), []string{"calc", "94", "--checkpoint-dir", unsafeDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("unsafe --checkpoint-dir exit = %d, want %d", code, ExitRuntimeIO)
	}
	if code := Run(context.Background(), []string{"calc", "94", "--resume", unsafeDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("unsafe --resume exit = %d, want %d", code, ExitRuntimeIO)
	}
	if code := Run(context.Background(), []string{"list", "10,94", "--checkpoint-dir", unsafeDir}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitRuntimeIO {
		t.Errorf("list unsafe --checkpoint-dir exit = %d, want %d", code, ExitRuntimeIO)
	}

	// 5. Mock worker resume auto-purges --resume dir on success, and signs checkpoint on --keep-checkpoints.
	resumePurgeDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	resumeKeepDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	mockHost := &sysinfo.HostInfo{
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		CPUCores:        4,
		RAMTotalBytes:   16 << 30,
		RAMAvailBytes:   12 << 30,
		SpillDir:        tmpDir,
		SpillFS:         "ext4",
		SpillFSSafe:     true,
		DiskFreeBytes:   200 << 30,
		DiskUsableBytes: 165 << 30,
		DiskProfile:     sysinfo.DiskProfileA,
		CPUWorkerPath:   "/mock/fibtitan-cpu",
	}
	mockRunner := &runner{
		probeFn:    func(context.Context, string, string) (*sysinfo.HostInfo, error) { return mockHost, nil },
		probeRAMFn: func() (uint64, uint64, error) { return 16 << 30, 12 << 30, nil },
		runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
			var res protocol.SessionResult
			var out bytes.Buffer
			if c := Run(context.Background(), []string{"calc", "1000", "--json"}, &out, &bytes.Buffer{}); c != ExitOK {
				return nil, errors.New("mock calc 1000 failed")
			}
			var rep CalcJSONReport
			_ = json.Unmarshal(out.Bytes(), &rep)
			res.Items = []protocol.CommittedResult{{
				N:              1000,
				Engine:         "cpu",
				Regime:         cfg.Init.Regime,
				Bitlen:         rep.Bitlen,
				Limbs:          rep.Limbs,
				FIBCSHA256:     rep.FIBCSHA256,
				BoundarySHA256: rep.BoundarySHA256,
				Sci:            rep.Sci,
				Certificate:    rep.Certificate,
			}}
			return &res, nil
		},
	}

	if code := mockRunner.run(context.Background(), []string{"calc", "1000", "--engine", "cpu", "--resume", resumePurgeDir, "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("mock resume auto-purge failed: code=%d", code)
	}
	if entries, _ := os.ReadDir(resumePurgeDir); len(entries) != 0 {
		t.Errorf("expected resume dir auto-purged to 0 files (D-08), got %d", len(entries))
	}

	if code := mockRunner.run(context.Background(), []string{
		"calc", "1000", "--engine", "cpu", "--resume", resumeKeepDir,
		"--keep-checkpoints", "--sign-key", privPath, "--json",
	}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("mock resume keep-checkpoints+sign failed: code=%d", code)
	}
	if _, vErr := ValidateResumeCheckpointDir(resumeKeepDir, 1000, pubPath, true); vErr != nil {
		t.Errorf("kept checkpoint should be Ed25519-signed under FIBTITAN-CKPT-SIG-V1: %v", vErr)
	}

	// 6. Additional checkpoint edge cases for complete branch coverage.
	if sErr := SignCheckpointManifestEd25519(nil, priv); !errors.Is(sErr, errVerifyIntegrity) {
		t.Errorf("nil manifest err = %v", sErr)
	}
	if sErr := SignCheckpointManifestEd25519(&CheckpointManifest{}, ed25519.PrivateKey{1, 2, 3}); !errors.Is(sErr, oracle.ErrInvalidEd25519Key) {
		t.Errorf("short priv key err = %v", sErr)
	}
	badDigestM := &CheckpointManifest{ManifestSHA256: strings.Repeat("0", 64)}
	if sErr := SignCheckpointManifestEd25519(badDigestM, priv); !errors.Is(sErr, errVerifyIntegrity) {
		t.Errorf("mismatched manifest digest before sign err = %v", sErr)
	}
	emptyDigestM := &CheckpointManifest{CheckpointVersion: CheckpointVersionV1, TargetN: 10, StepM: 5, BitIndex: 1}
	if sErr := SignCheckpointManifestEd25519(emptyDigestM, priv); sErr != nil || emptyDigestM.ManifestSHA256 == "" {
		t.Errorf("auto-filled digest sign failed: err=%v m=%+v", sErr, emptyDigestM)
	}

	// SignCheckpointFileIfPresent on non-existent dir, regular file as dir, and corrupt JSON.
	if sErr := SignCheckpointFileIfPresent(filepath.Join(tmpDir, "no_such_ckpt_dir"), priv); sErr != nil {
		t.Errorf("SignCheckpointFileIfPresent missing dir err = %v", sErr)
	}
	fileAsDir := filepath.Join(tmpDir, "file_not_dir")
	_ = os.WriteFile(fileAsDir, []byte("x"), 0o600)
	if sErr := SignCheckpointFileIfPresent(fileAsDir, priv); sErr == nil {
		t.Error("expected error when SignCheckpointFileIfPresent targets regular file")
	}
	corruptJSONDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(corruptJSONDir, "checkpoint.json"), []byte("{not-json"), 0o600)
	if sErr := SignCheckpointFileIfPresent(corruptJSONDir, priv); sErr == nil {
		t.Error("expected error on corrupt checkpoint.json in SignCheckpointFileIfPresent")
	}

	// ValidateResumeCheckpointDir on missing dir, regular file, missing state_b, oversized JSON, unknown field, bad state_b, wrong state_a index.
	if _, vErr := ValidateResumeCheckpointDir(filepath.Join(tmpDir, "absent_resume"), 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("absent resume dir err = %v", vErr)
	}
	if _, vErr := ValidateResumeCheckpointDir(fileAsDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("file as resume dir err = %v", vErr)
	}
	missingBDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	_ = os.Remove(filepath.Join(missingBDir, "state_b.fibc"))
	if _, vErr := ValidateResumeCheckpointDir(missingBDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("missing state_b err = %v", vErr)
	}
	oversizedCkptDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	_ = os.WriteFile(filepath.Join(oversizedCkptDir, "checkpoint.json"), bytes.Repeat([]byte{' '}, MaxCheckpointJSONBytes+8), 0o600)
	if _, vErr := ValidateResumeCheckpointDir(oversizedCkptDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("oversized checkpoint.json err = %v", vErr)
	}
	unknownCkptDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	_ = os.WriteFile(filepath.Join(unknownCkptDir, "checkpoint.json"), []byte(`{"extra_field":1}`), 0o600)
	if _, vErr := ValidateResumeCheckpointDir(unknownCkptDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("unknown field checkpoint.json err = %v", vErr)
	}
	badStateBDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	sbRaw, _ := os.ReadFile(filepath.Join(badStateBDir, "state_b.fibc"))
	sbRaw[len(sbRaw)-1] ^= 0x01
	_ = os.WriteFile(filepath.Join(badStateBDir, "state_b.fibc"), sbRaw, 0o600)
	if _, vErr := ValidateResumeCheckpointDir(badStateBDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("corrupt state_b err = %v", vErr)
	}
	wrongIdxDir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	_ = Run(context.Background(), []string{"calc", "10", "--format", "bin", "-o", filepath.Join(wrongIdxDir, "state_a.fibc")}, &bytes.Buffer{}, &bytes.Buffer{})
	if _, vErr := ValidateResumeCheckpointDir(wrongIdxDir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("wrong index in state_a err = %v", vErr)
	}
	corruptStateADir := makeValidTestCheckpointDir(t, 1000, 500, 1, nil)
	_ = os.WriteFile(filepath.Join(corruptStateADir, "state_a.fibc"), []byte("NOT_FIBC"), 0o600)
	if _, vErr := ValidateResumeCheckpointDir(corruptStateADir, 1000, "", false); !errors.Is(vErr, errVerifyIntegrity) {
		t.Errorf("invalid FIBC state_a err = %v", vErr)
	}

	// checkCassiniModM1 odd k and wraparound branches + isLowerHexN edge cases.
	f501M1, _ := oracle.FastDoublingModUint64(501, oracle.StepWitnessPrimeM1)
	f502M1, _ := oracle.FastDoublingModUint64(502, oracle.StepWitnessPrimeM1)
	if !checkCassiniModM1(501, f501M1, f502M1) {
		t.Error("checkCassiniModM1(501) expected true")
	}
	if checkCassiniModM1(2, 10, 3) {
		t.Error("checkCassiniModM1(2, 10, 3) expected false")
	}
	if isLowerHexN("abc", 4) || isLowerHexN("abgz", 4) || isLowerHexN("ab!0", 4) {
		t.Error("isLowerHexN accepted invalid input")
	}
}

func TestDefaultCalcListTimeout120mAndOverride(t *testing.T) {
	t.Parallel()

	if DefaultCalcTimeout != 120*time.Minute {
		t.Fatalf("DefaultCalcTimeout = %v, want 120m (7200s)", DefaultCalcTimeout)
	}

	for _, args := range [][]string{
		{"calc", "10"},
		{"list", "10,94"},
	} {
		cmd, err := ParseArgs(args)
		if err != nil {
			t.Fatalf("ParseArgs(%v) failed: %v", args, err)
		}
		if cmd.Timeout != DefaultCalcTimeout {
			t.Errorf("ParseArgs(%v).Timeout = %v, want %v", args, cmd.Timeout, DefaultCalcTimeout)
		}
	}

	cmdCalcOverride, err := ParseArgs([]string{"calc", "10", "--timeout", "30s"})
	if err != nil || cmdCalcOverride.Timeout != 30*time.Second {
		t.Fatalf("calc override = (%+v, %v), want 30s", cmdCalcOverride, err)
	}
	cmdListOverride, err := ParseArgs([]string{"list", "10,94", "--timeout", "4h"})
	if err != nil || cmdListOverride.Timeout != 4*time.Hour {
		t.Fatalf("list override = (%+v, %v), want 4h", cmdListOverride, err)
	}

	for _, args := range [][]string{
		{"doctor"},
		{"plan", "10"},
		{"verify", "a.fibc"},
		{"version"},
		{"help"},
	} {
		cmd, pErr := ParseArgs(args)
		if pErr != nil {
			t.Fatalf("ParseArgs(%v) failed: %v", args, pErr)
		}
		if cmd.Timeout != 0 {
			t.Errorf("ParseArgs(%v).Timeout = %v, want 0", args, cmd.Timeout)
		}
	}

	var helpOut bytes.Buffer
	if code := Run(context.Background(), []string{"help"}, &helpOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("help exit code = %d, want 0", code)
	}
	if !strings.Contains(helpOut.String(), "default: 120m") {
		t.Errorf("help text missing 'default: 120m': %s", helpOut.String())
	}
}

func TestRunCalcWorkerPropagatesDiskTelemetry(t *testing.T) {
	t.Parallel()

	var baselineOut bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "1000", "--json"}, &baselineOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("baseline calc 1000 failed: code=%d", code)
	}
	var baseline CalcJSONReport
	if err := json.Unmarshal(baselineOut.Bytes(), &baseline); err != nil {
		t.Fatalf("unmarshal baseline: %v", err)
	}

	mockHost := &sysinfo.HostInfo{
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		CPUCores:        8,
		RAMTotalBytes:   64 << 30,
		RAMAvailBytes:   50 << 30,
		SpillDir:        t.TempDir(),
		SpillFS:         "ext4",
		SpillFSSafe:     true,
		DiskFreeBytes:   500 << 30,
		DiskUsableBytes: 465 << 30,
		DiskProfile:     sysinfo.DiskProfileA,
		CPUWorkerPath:   "/mock/fibtitan-cpu",
		IOBackendMode:   sysinfo.IOBackendPreadPoolDirect,
	}

	makeRunner := func(elapsedMS uint64) *runner {
		return &runner{
			probeFn:    func(context.Context, string, string) (*sysinfo.HostInfo, error) { return mockHost, nil },
			probeRAMFn: func() (uint64, uint64, error) { return 64 << 30, 50 << 30, nil },
			runWorkerFn: func(_ context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error) {
				return &protocol.SessionResult{
					PeakDiskBytes:   2 << 20,
					RAMPeakBytes:    32 << 20,
					TotalReadBytes:  3_000_000_000,
					TotalWriteBytes: 1_500_000_000,
					IOBackendMode:   sysinfo.IOBackendPreadPoolDirect,
					ElapsedMS:       elapsedMS,
					Items: []protocol.CommittedResult{{
						N:              1000,
						Engine:         "cpu",
						Regime:         cfg.Init.Regime,
						Bitlen:         baseline.Bitlen,
						Limbs:          baseline.Limbs,
						FIBCSHA256:     baseline.FIBCSHA256,
						BoundarySHA256: baseline.BoundarySHA256,
						Sci:            baseline.Sci,
						Certificate:    baseline.Certificate,
					}},
				}, nil
			},
		}
	}

	var out bytes.Buffer
	if code := makeRunner(1000).run(context.Background(), []string{"calc", "1000", "--engine", "cpu", "--json"}, &out, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("worker calc failed: code=%d", code)
	}
	var rep CalcJSONReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal worker calc JSON: %v", err)
	}
	if rep.TotalReadBytes != 3_000_000_000 || rep.TotalWriteBytes != 1_500_000_000 || rep.IOBackendMode != sysinfo.IOBackendPreadPoolDirect {
		t.Errorf("telemetry mismatch: %+v", rep)
	}
	if rep.SustainedIOGBs < 4.49 || rep.SustainedIOGBs > 4.51 {
		t.Errorf("SustainedIOGBs = %f, want 4.5", rep.SustainedIOGBs)
	}

	// elapsed_ms == 0 -> sustained_io_gbs == 0.0 (no Inf/NaN).
	var outZero bytes.Buffer
	if code := makeRunner(0).run(context.Background(), []string{"calc", "1000", "--engine", "cpu", "--json"}, &outZero, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("worker calc elapsed=0 failed: code=%d", code)
	}
	var repZero CalcJSONReport
	if err := json.Unmarshal(outZero.Bytes(), &repZero); err != nil {
		t.Fatalf("unmarshal worker calc zero JSON: %v", err)
	}
	if repZero.SustainedIOGBs != 0 {
		t.Errorf("elapsed=0 SustainedIOGBs = %f, want 0", repZero.SustainedIOGBs)
	}
}

func TestInprocProgressStderrAndStructuredMerkleProof(t *testing.T) {
	t.Parallel()

	// 1. Inproc N >= 1M emits [worker] inproc_doubling + inproc_cert on stderr with clean JSON stdout.
	var out1M, err1M bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "1M", "--json"}, &out1M, &err1M); code != ExitOK {
		t.Fatalf("calc 1M --json failed: code=%d stderr=%s", code, err1M.String())
	}
	var calc1M CalcJSONReport
	if uErr := json.Unmarshal(out1M.Bytes(), &calc1M); uErr != nil {
		t.Fatalf("stdout must stay pure JSON: %v\nraw=%s", uErr, out1M.String())
	}
	if !strings.Contains(err1M.String(), "[worker] phase=inproc_doubling step=") ||
		!strings.Contains(err1M.String(), "[worker] phase=inproc_cert step=1/1 elapsed=") {
		t.Errorf("missing expected [worker] inproc lines on stderr:\n%s", err1M.String())
	}

	// Quiet mode and N < 1M suppress inproc stderr progress lines.
	var errQuiet bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "1M", "--quiet", "--json"}, &bytes.Buffer{}, &errQuiet); code != ExitOK {
		t.Fatalf("calc 1M --quiet failed: code=%d", code)
	}
	if strings.Contains(errQuiet.String(), "[worker]") {
		t.Errorf("--quiet must suppress [worker] stderr lines: %q", errQuiet.String())
	}
	var errSmall bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "94", "--json"}, &bytes.Buffer{}, &errSmall); code != ExitOK {
		t.Fatalf("calc 94 failed: code=%d", code)
	}
	if strings.Contains(errSmall.String(), "[worker]") {
		t.Errorf("N < 1M must not emit [worker] stderr lines: %q", errSmall.String())
	}

	// 2. Single-chunk FIBC structured merkle_proof JSON (siblings must serialize as [] not null).
	tmpDir := t.TempDir()
	singlePath := filepath.Join(tmpDir, "f1m.fibc")
	if code := Run(context.Background(), []string{"calc", "1M", "-o", singlePath, "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 1M -o failed: code=%d", code)
	}
	var verSingleOut bytes.Buffer
	if code := Run(context.Background(), []string{
		"verify", singlePath, "--merkle-chunk", "16M", "--verify-merkle-chunk", "0", "--json",
	}, &verSingleOut, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("verify single-chunk merkle proof failed: code=%d", code)
	}
	if !strings.Contains(verSingleOut.String(), `"siblings": []`) {
		t.Errorf("single-chunk merkle_proof.siblings must serialize as [], got:\n%s", verSingleOut.String())
	}
	var singleRep VerifyJSONReport
	if uErr := json.Unmarshal(verSingleOut.Bytes(), &singleRep); uErr != nil {
		t.Fatalf("unmarshal singleRep: %v", uErr)
	}
	if singleRep.MerkleProof == nil || singleRep.MerkleProof.ChunkIndex != 0 ||
		singleRep.MerkleProof.TotalChunks != 1 || singleRep.MerkleProof.ChunkBytes != fibc.DefaultMerkleChunkBytes ||
		len(singleRep.MerkleProof.LeafSHA256) != 64 || singleRep.MerkleProof.LeafSHA256 != singleRep.MerkleProof.RootSHA256 ||
		!singleRep.MerkleProof.Verified || len(singleRep.MerkleProof.Siblings) != 0 {
		t.Errorf("unexpected single-chunk merkle_proof: %+v", singleRep.MerkleProof)
	}

	// 3. Multi-chunk FIBC (F(15M) ~1.30 MiB -> 2 chunks at 1 MiB) verifies sides ("right" / "left") + negative witnesses.
	multiPath := filepath.Join(tmpDir, "f15m.fibc")
	if code := Run(context.Background(), []string{"calc", "15M", "-o", multiPath, "--merkle-chunk", "1M", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("calc 15M -o failed: code=%d", code)
	}
	for _, tc := range []struct {
		idx      string
		wantSide string
	}{
		{"0", "right"},
		{"1", "left"},
	} {
		var vOut bytes.Buffer
		if code := Run(context.Background(), []string{
			"verify", multiPath, "--merkle-chunk", "1M", "--verify-merkle-chunk", tc.idx, "--json",
		}, &vOut, &bytes.Buffer{}); code != ExitOK {
			t.Fatalf("verify multi-chunk idx=%s failed: code=%d", tc.idx, code)
		}
		var rep VerifyJSONReport
		if uErr := json.Unmarshal(vOut.Bytes(), &rep); uErr != nil {
			t.Fatalf("unmarshal multi rep: %v", uErr)
		}
		if rep.MerkleProof == nil || rep.MerkleProof.TotalChunks != 2 || !rep.MerkleProof.Verified ||
			len(rep.MerkleProof.Siblings) != 1 || rep.MerkleProof.Siblings[0].Side != tc.wantSide ||
			len(rep.MerkleProof.Siblings[0].Hash) != 64 || rep.MerkleProof.RootSHA256 != rep.MerkleRootSHA256 {
			t.Errorf("multi-chunk idx=%s unexpected merkle_proof: %+v", tc.idx, rep.MerkleProof)
		}
	}

	// PROTO-04 negative witnesses: out-of-range chunk index and 1-byte tampered FIBC -> ExitVerifyFail (3).
	if code := Run(context.Background(), []string{
		"verify", multiPath, "--merkle-chunk", "1M", "--verify-merkle-chunk", "2", "--json",
	}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("oob chunk index exit = %d, want %d", code, ExitVerifyFail)
	}
	tampered, rErr := os.ReadFile(multiPath)
	if rErr != nil {
		t.Fatalf("read multiPath: %v", rErr)
	}
	tampered[len(tampered)-1] ^= 0x01
	tamperedPath := filepath.Join(tmpDir, "f15m_tampered.fibc")
	if wErr := os.WriteFile(tamperedPath, tampered, 0o600); wErr != nil {
		t.Fatalf("write tamperedPath: %v", wErr)
	}
	if code := Run(context.Background(), []string{
		"verify", tamperedPath, "--merkle-chunk", "1M", "--verify-merkle-chunk", "0", "--json",
	}, &bytes.Buffer{}, &bytes.Buffer{}); code != ExitVerifyFail {
		t.Errorf("tampered fibc verify exit = %d, want %d", code, ExitVerifyFail)
	}
}

func TestGPUClassifyErrorCodeAndJSONErrorReport(t *testing.T) {
	t.Parallel()

	// EX-B10.1: ExitTimeout == 5 preserved while ClassifyErrorCode distinguishes Canceled vs DeadlineExceeded.
	if got := classifyError(context.Canceled); got != ExitTimeout {
		t.Errorf("classifyError(Canceled) = %d, want %d", got, ExitTimeout)
	}
	if got := classifyError(context.DeadlineExceeded); got != ExitTimeout {
		t.Errorf("classifyError(DeadlineExceeded) = %d, want %d", got, ExitTimeout)
	}
	if got := ClassifyErrorCode(context.Canceled); got != ErrCodeCanceled {
		t.Errorf("ClassifyErrorCode(Canceled) = %q, want %q", got, ErrCodeCanceled)
	}
	if got := ClassifyErrorCode(context.DeadlineExceeded); got != ErrCodeTimeout {
		t.Errorf("ClassifyErrorCode(DeadlineExceeded) = %q, want %q", got, ErrCodeTimeout)
	}
	if got := ClassifyErrorCode(protocol.ErrWorkerBinaryMissing); got != ErrCodeBinaryMissing {
		t.Errorf("ClassifyErrorCode(ErrWorkerBinaryMissing) = %q, want %q", got, ErrCodeBinaryMissing)
	}
	if got := ClassifyErrorCode(sysinfo.ErrInsufficientRAMBudget); got != ErrCodePreflightRAM {
		t.Errorf("ClassifyErrorCode(ErrInsufficientRAMBudget) = %q, want %q", got, ErrCodePreflightRAM)
	}
	if got := ClassifyErrorCode(sysinfo.ErrSpillFilesystemRejected); got != ErrCodePreflightDisk {
		t.Errorf("ClassifyErrorCode(ErrSpillFilesystemRejected) = %q, want %q", got, ErrCodePreflightDisk)
	}
	if got := ClassifyErrorCode(errVerifyIntegrity); got != ErrCodeVerifyFailed {
		t.Errorf("ClassifyErrorCode(errVerifyIntegrity) = %q, want %q", got, ErrCodeVerifyFailed)
	}

	// Early ParseArgs failure with --json emits ErrorJSONReport on stdout + [error] line on stderr.
	var parseOut, parseErr bytes.Buffer
	if code := Run(context.Background(), []string{"calc", "10", "--unknown-flag", "--json"}, &parseOut, &parseErr); code != ExitUsage {
		t.Fatalf("ParseArgs failure exit = %d, want %d", code, ExitUsage)
	}
	var errRep ErrorJSONReport
	if err := json.Unmarshal(parseOut.Bytes(), &errRep); err != nil {
		t.Fatalf("unmarshal ErrorJSONReport: %v (raw=%q)", err, parseOut.String())
	}
	if errRep.OK || errRep.ErrorCode != ErrCodeUsage || errRep.ExitCode != ExitUsage || errRep.Error == "" {
		t.Errorf("unexpected ErrorJSONReport: %+v", errRep)
	}
	if !strings.Contains(parseErr.String(), "[error] code=ERR_USAGE exit=2") {
		t.Errorf("stderr missing [error] line, got %q", parseErr.String())
	}

	// plan --json failure emits ExecutionPlan with ok:false and error_code + [error] line on stderr.
	r := &runner{
		probeFn: func(context.Context, string, string) (*sysinfo.HostInfo, error) {
			return &sysinfo.HostInfo{
				OS:            "linux",
				Arch:          "amd64",
				RAMAvailBytes: 1 << 20, // too small for R2/R3
				DiskFreeBytes: 1 << 30,
				SpillDir:      t.TempDir(),
				SpillFS:       "ext4",
				SpillFSSafe:   true,
			}, nil
		},
	}
	var planOut, planErr bytes.Buffer
	if code := r.run(context.Background(), []string{"plan", "1B", "--engine", "cpu", "--json"}, &planOut, &planErr); code != ExitRuntimeIO {
		t.Fatalf("plan failure exit = %d, want %d", code, ExitRuntimeIO)
	}
	var planRep sysinfo.ExecutionPlan
	if err := json.Unmarshal(planOut.Bytes(), &planRep); err != nil {
		t.Fatalf("unmarshal plan failure JSON: %v (raw=%q)", err, planOut.String())
	}
	if planRep.OK || planRep.ErrorCode != ErrCodePreflightRAM {
		t.Errorf("unexpected planRep: ok=%t error_code=%q", planRep.OK, planRep.ErrorCode)
	}
	if !strings.Contains(planErr.String(), "[error] code=ERR_PREFLIGHT_RAM exit=4") {
		t.Errorf("stderr missing [error] line for plan failure, got %q", planErr.String())
	}

	// Early dispatch failure (e.g., verify missing file with --json) emits ErrorJSONReport on stdout + [error] on stderr.
	var verOut, verErr bytes.Buffer
	if code := Run(context.Background(), []string{"verify", filepath.Join(t.TempDir(), "missing.fibc"), "--json"}, &verOut, &verErr); code != ExitVerifyFail {
		t.Fatalf("verify missing exit = %d, want %d", code, ExitVerifyFail)
	}
	var verErrRep ErrorJSONReport
	if err := json.Unmarshal(verOut.Bytes(), &verErrRep); err != nil {
		t.Fatalf("unmarshal verify ErrorJSONReport: %v (raw=%q)", err, verOut.String())
	}
	if verErrRep.OK || verErrRep.ErrorCode != ErrCodeVerifyFailed || verErrRep.ExitCode != ExitVerifyFail {
		t.Errorf("unexpected verify ErrorJSONReport: %+v", verErrRep)
	}
	if !strings.Contains(verErr.String(), "[error] code=ERR_VERIFY_FAILED exit=3") {
		t.Errorf("stderr missing [error] line for verify failure, got %q", verErr.String())
	}
}
