package contracts_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func copyFileStrict(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if wErr := os.WriteFile(dst, raw, 0o600); wErr != nil {
		t.Fatalf("write %s: %v", dst, wErr)
	}
}

func copyCheckpointDir(t *testing.T, srcDir string) string {
	t.Helper()
	dstDir := t.TempDir()
	for _, name := range []string{"checkpoint.json", "state_a.fibc", "state_b.fibc"} {
		copyFileStrict(t, filepath.Join(srcDir, name), filepath.Join(dstDir, name))
	}
	return dstDir
}

func TestM2OOCParity7of7NominalAndCompact(t *testing.T) {
	t.Parallel()

	// Verify version output (when FIBTITAN_BIN is not externally linked with git-describe -ldflags,
	// assert default M2 milestone version 0.2.0-m2).
	verOut, verErr, verCode := runCLI(t, "version")
	if verCode != 0 || !strings.HasPrefix(verOut, "fibtitan ") {
		t.Fatalf("version = (%d, %q, stderr=%q), want exit 0 with fibtitan prefix", verCode, verOut, verErr)
	}
	if strings.TrimSpace(os.Getenv("FIBTITAN_BIN")) == "" && !strings.Contains(verOut, "0.2.0-m2") {
		t.Fatalf("default binary version = %q, want 0.2.0-m2", verOut)
	}

	// Verify doctor --json exposes valid io_backend_mode on all platforms.
	docOut, docErr, docCode := runCLI(t, "doctor", "--json")
	if docCode != 0 {
		t.Fatalf("doctor --json failed (%d): %s", docCode, docErr)
	}
	var docRep struct {
		IOBackendMode string `json:"io_backend_mode"`
		LocalCUCost   uint64 `json:"local_cu_cost"`
		OK            bool   `json:"ok"`
	}
	if err := json.Unmarshal([]byte(docOut), &docRep); err != nil {
		t.Fatalf("unmarshal doctor --json: %v", err)
	}
	switch docRep.IOBackendMode {
	case "io_uring_direct", "pread_pool_direct", "buffered_fadvise":
	default:
		t.Fatalf("doctor --json unexpected io_backend_mode=%q (ok=%v)", docRep.IOBackendMode, docRep.OK)
	}
	if !docRep.OK || docRep.LocalCUCost != 0 {
		t.Fatalf("doctor --json invalid status: %+v", docRep)
	}

	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	if cpuDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s (native C++20 M2 worker required for R3 OOC tests)", runtime.GOOS)
	}

	vectors := []struct {
		arg    string
		sha256 string
	}{
		{"0", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
		{"1", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
		{"2", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
		{"10", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
		{"93", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
		{"94", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
		{"1M", "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"},
	}

	tmpDir := t.TempDir()
	for _, compactMode := range []string{"off", "sb2", "sb3"} {
		for _, tc := range vectors {
			spillDir := filepath.Join(tmpDir, "spill_"+compactMode+"_"+tc.arg)
			if err := os.MkdirAll(spillDir, 0o700); err != nil {
				t.Fatalf("mkdir %s: %v", spillDir, err)
			}
			rep := runCalcJSON(t, 60*time.Second,
				"calc", tc.arg, "--engine", "cpu", "--worker-dir", cpuDir,
				"--leaf-limbs", "64", "--compact", compactMode,
				"--spill-dir", spillDir, "--punch-hole", "--json",
			)
			if rep.FIBCSHA256 != tc.sha256 {
				t.Errorf("R3 cpu %s F(%s) sha256 = %s, want %s", compactMode, tc.arg, rep.FIBCSHA256, tc.sha256)
			}
			if !rep.DiskReleased || rep.LocalCUCost != 0 {
				t.Errorf("R3 cpu %s F(%s) D-08/0-CU mismatch: disk_released=%v cu=%d", compactMode, tc.arg, rep.DiskReleased, rep.LocalCUCost)
			}
			if tc.arg == "1M" && rep.PeakDiskBytes == 0 {
				t.Errorf("R3 cpu %s F(1M) leaf=64 expected peak_disk_bytes > 0", compactMode)
			}
			assertSpillDirEmpty(t, "R3 cpu "+compactMode+" F("+tc.arg+")", spillDir)
		}
	}

	// Forced R3 on F(1M) with --leaf-limbs 1024 in sci (default) and sb2 modes, plus opt-in bin + verify.
	for _, compactMode := range []string{"off", "sb2"} {
		spill1024 := filepath.Join(tmpDir, "spill_1024_"+compactMode)
		if err := os.MkdirAll(spill1024, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", spill1024, err)
		}
		rep := runCalcJSON(t, 60*time.Second,
			"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
			"--leaf-limbs", "1024", "--compact", compactMode,
			"--spill-dir", spill1024, "--punch-hole", "--json",
		)
		if rep.FIBCSHA256 != "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab" {
			t.Errorf("F(1M) leaf=1024 %s sha256 = %s", compactMode, rep.FIBCSHA256)
		}
		if rep.PeakDiskBytes == 0 {
			t.Errorf("F(1M) leaf=1024 %s expected peak_disk_bytes > 0", compactMode)
		}
		assertSpillDirEmpty(t, "F(1M) leaf=1024 "+compactMode, spill1024)
	}

	// Opt-in bin mode with Merkle 1M + verify --challenge-primes 32.
	binSpill := filepath.Join(tmpDir, "spill_bin")
	if err := os.MkdirAll(binSpill, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", binSpill, err)
	}
	fibcOut := filepath.Join(tmpDir, "f1m_r3.fibc")
	binRep := runCalcJSON(t, 60*time.Second,
		"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--compact", "sb2",
		"--format", "bin", "-o", fibcOut,
		"--merkle-chunk", "1M", "--spill-dir", binSpill, "--punch-hole", "--json",
	)
	if binRep.FIBCSHA256 != "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab" {
		t.Errorf("R3 bin F(1M) sha256 = %s", binRep.FIBCSHA256)
	}
	assertSpillDirEmpty(t, "R3 bin F(1M)", binSpill)

	vOut, vErr, vCode := runCLI(t,
		"verify", fibcOut,
		"--challenge-primes", "32",
		"--merkle-chunk", "1M",
		"--merkle-root", binRep.Certificate.MerkleRootSHA256,
		"--verify-merkle-chunk", "0",
		"--json",
	)
	if vCode != 0 {
		t.Fatalf("verify R3 F(1M) .fibc failed (%d): %s", vCode, vErr)
	}
	var vRep m1VerifyResp
	if err := json.Unmarshal([]byte(vOut), &vRep); err != nil {
		t.Fatalf("unmarshal verify R3 F(1M): %v", err)
	}
	if vRep.Status != "VERIFIED_END_TO_END" || !vRep.Verified || !vRep.MerkleVerified ||
		vRep.ParentCassiniOK != nil || vRep.StepModOK != nil {
		t.Errorf("unexpected verify R3 F(1M) report: %+v", vRep)
	}
}

func TestM2OOCCPUvsCUDAParityR3(t *testing.T) {
	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	cudaDir := findNativeWorkerDir("fibtitan-cuda")
	if cpuDir == "" || cudaDir == "" {
		t.Skipf("native workers unavailable on %s (cpu=%q cuda=%q)", runtime.GOOS, cpuDir, cudaDir)
	}
	if !probeDoctorHasGPU(t, cudaDir) {
		t.Skip("CUDA GPU unavailable on host (skipping R3 CPU vs CUDA parity per PROTO-02)")
	}

	tmpDir := t.TempDir()
	for _, compactMode := range []string{"auto", "sb2"} {
		spillCPU := filepath.Join(tmpDir, "spill_cpu_"+compactMode)
		spillCUDA := filepath.Join(tmpDir, "spill_cuda_"+compactMode)
		if err := os.MkdirAll(spillCPU, 0o700); err != nil {
			t.Fatalf("mkdir spillCPU: %v", err)
		}
		if err := os.MkdirAll(spillCUDA, 0o700); err != nil {
			t.Fatalf("mkdir spillCUDA: %v", err)
		}

		cpuRep := runCalcJSON(t, 60*time.Second,
			"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
			"--leaf-limbs", "64", "--compact", compactMode,
			"--merkle-chunk", "16M", "--spill-dir", spillCPU, "--json",
		)
		cudaRep := runCalcJSON(t, 60*time.Second,
			"calc", "1M", "--engine", "cuda", "--worker-dir", cudaDir,
			"--leaf-limbs", "64", "--compact", compactMode,
			"--merkle-chunk", "16M", "--spill-dir", spillCUDA, "--json",
		)
		assertCalcParity(t, "R3 cpu vs cuda F(1M) "+compactMode, cpuRep, cudaRep)
		assertSpillDirEmpty(t, "R3 cpu "+compactMode, spillCPU)
		assertSpillDirEmpty(t, "R3 cuda "+compactMode, spillCUDA)
	}
}

func TestM2OOCListDAGZeroResidual(t *testing.T) {
	t.Parallel()

	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	if cpuDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s", runtime.GOOS)
	}

	spillDir := t.TempDir()
	stdout, stderr, code := runCLIWithTimeout(t, 60*time.Second,
		"list", "10,93,94,100K,100_005,300K",
		"--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--spill-dir", spillDir, "--json",
	)
	if code != 0 {
		t.Fatalf("R3 list failed (%d): %s", code, stderr)
	}
	var rep m1ListResp
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("unmarshal R3 list: %v", err)
	}
	if len(rep.Items) != 6 || !rep.DiskReleased || rep.LocalCUCost != 0 {
		t.Fatalf("unexpected R3 list report: items=%d disk_released=%v cu=%d", len(rep.Items), rep.DiskReleased, rep.LocalCUCost)
	}
	assertSpillDirEmpty(t, "R3 list cpu", spillDir)
}

func TestM2CheckpointAutoPurgeKeepResumeAndTamper(t *testing.T) {
	t.Parallel()

	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	if cpuDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s (native M2 worker required for checkpoint E2E)", runtime.GOOS)
	}

	const wantF1MSHA = "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"
	tmpDir := t.TempDir()
	privPath, pubPath := generateTestEd25519Files(t, tmpDir)

	// (a) Auto-purge checkpoint dir on success (default D-08).
	spill1 := filepath.Join(tmpDir, "spill1")
	ckpt1 := filepath.Join(tmpDir, "ckpt1")
	if err := os.MkdirAll(spill1, 0o700); err != nil {
		t.Fatalf("mkdir spill1: %v", err)
	}
	if err := os.MkdirAll(ckpt1, 0o700); err != nil {
		t.Fatalf("mkdir ckpt1: %v", err)
	}
	repAuto := runCalcJSON(t, 60*time.Second,
		"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--spill-dir", spill1,
		"--checkpoint-dir", ckpt1, "--checkpoint-policy", "half", "--json",
	)
	if repAuto.FIBCSHA256 != wantF1MSHA {
		t.Fatalf("auto-purge F(1M) sha = %s, want %s", repAuto.FIBCSHA256, wantF1MSHA)
	}
	assertSpillDirEmpty(t, "ckpt auto-purge spill1", spill1)
	assertSpillDirEmpty(t, "ckpt auto-purge ckpt1", ckpt1)

	// (b) --keep-checkpoints + --sign-key preserves signed checkpoint, then --resume --verify-pubkey succeeds & auto-purges.
	spill2 := filepath.Join(tmpDir, "spill2")
	ckptKeep := filepath.Join(tmpDir, "ckpt_keep")
	if err := os.MkdirAll(spill2, 0o700); err != nil {
		t.Fatalf("mkdir spill2: %v", err)
	}
	if err := os.MkdirAll(ckptKeep, 0o700); err != nil {
		t.Fatalf("mkdir ckptKeep: %v", err)
	}
	repKeep := runCalcJSON(t, 60*time.Second,
		"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--spill-dir", spill2,
		"--checkpoint-dir", ckptKeep, "--checkpoint-policy", "half",
		"--keep-checkpoints", "--sign-key", privPath, "--json",
	)
	if repKeep.FIBCSHA256 != wantF1MSHA {
		t.Fatalf("keep-checkpoints F(1M) sha = %s, want %s", repKeep.FIBCSHA256, wantF1MSHA)
	}
	assertSpillDirEmpty(t, "keep-checkpoints spill2", spill2)

	keptEntries, err := os.ReadDir(ckptKeep)
	if err != nil {
		t.Fatalf("read ckptKeep: %v", err)
	}
	if len(keptEntries) != 3 {
		t.Fatalf("expected exactly 3 kept checkpoint files (state_a, state_b, checkpoint.json), got %d", len(keptEntries))
	}

	// Copy to a fresh resume directory and verify --resume --verify-pubkey --require-ed25519 produces exact SHA-256 and purges D-08.
	resumeDir := copyCheckpointDir(t, ckptKeep)
	spill3 := filepath.Join(tmpDir, "spill3")
	if err := os.MkdirAll(spill3, 0o700); err != nil {
		t.Fatalf("mkdir spill3: %v", err)
	}
	repResume := runCalcJSON(t, 60*time.Second,
		"calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--spill-dir", spill3,
		"--resume", resumeDir, "--verify-pubkey", pubPath, "--require-ed25519", "--json",
	)
	if repResume.FIBCSHA256 != wantF1MSHA {
		t.Fatalf("resume F(1M) sha = %s, want %s", repResume.FIBCSHA256, wantF1MSHA)
	}
	assertSpillDirEmpty(t, "resume spill3", spill3)
	assertSpillDirEmpty(t, "resume auto-purged dir", resumeDir)

	// (c) Tampered checkpoints fail closed with exit 3 (ARC-07 / T2.7).
	flipDir := copyCheckpointDir(t, ckptKeep)
	stateA := filepath.Join(flipDir, "state_a.fibc")
	rawA, rErr := os.ReadFile(stateA)
	if rErr != nil {
		t.Fatalf("read state_a.fibc: %v", rErr)
	}
	rawA[len(rawA)-1] ^= 0x01
	if wErr := os.WriteFile(stateA, rawA, 0o600); wErr != nil {
		t.Fatalf("write mutated state_a.fibc: %v", wErr)
	}
	if _, _, code := runCLI(t, "calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir, "--leaf-limbs", "64", "--resume", flipDir); code != 3 {
		t.Errorf("tampered state_a.fibc exit = %d, want 3", code)
	}

	// Target mismatch -> exit 3.
	if _, _, code := runCLI(t, "calc", "1000001", "--engine", "cpu", "--worker-dir", cpuDir, "--leaf-limbs", "64", "--resume", ckptKeep); code != 3 {
		t.Errorf("target mismatch resume exit = %d, want 3", code)
	}

	// Tampered manifest_sha256 -> exit 3.
	badManifestDir := copyCheckpointDir(t, ckptKeep)
	mRaw, mErr := os.ReadFile(filepath.Join(badManifestDir, "checkpoint.json"))
	if mErr != nil {
		t.Fatalf("read checkpoint.json: %v", mErr)
	}
	var mMap map[string]any
	if uErr := json.Unmarshal(mRaw, &mMap); uErr != nil {
		t.Fatalf("unmarshal checkpoint.json: %v", uErr)
	}
	mMap["manifest_sha256"] = strings.Repeat("0", 64)
	mOut, _ := json.Marshal(mMap)
	if wErr := os.WriteFile(filepath.Join(badManifestDir, "checkpoint.json"), mOut, 0o600); wErr != nil {
		t.Fatalf("write bad manifest: %v", wErr)
	}
	if _, _, code := runCLI(t, "calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir, "--leaf-limbs", "64", "--resume", badManifestDir); code != 3 {
		t.Errorf("tampered manifest_sha256 exit = %d, want 3", code)
	}

	// Symlink state_a.fibc -> exit 3 (O_NOFOLLOW).
	if runtime.GOOS != "windows" {
		symDir := copyCheckpointDir(t, ckptKeep)
		symA := filepath.Join(symDir, "state_a.fibc")
		if rErr := os.Remove(symA); rErr != nil {
			t.Fatalf("remove symA: %v", rErr)
		}
		if sErr := os.Symlink(filepath.Join(ckptKeep, "state_a.fibc"), symA); sErr != nil {
			t.Fatalf("symlink state_a.fibc: %v", sErr)
		}
		if _, _, code := runCLI(t, "calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir, "--leaf-limbs", "64", "--resume", symDir); code != 3 {
			t.Errorf("symlink state_a.fibc exit = %d, want 3", code)
		}
	}

	// (d) Unsafe --checkpoint-dir -> exit 4 (EF-11).
	unsafeCkpt := "/mnt/g/ckpt"
	if runtime.GOOS == "windows" {
		unsafeCkpt = `G:\My Drive\ckpt`
	}
	if _, _, code := runCLI(t, "calc", "1M", "--engine", "cpu", "--worker-dir", cpuDir, "--checkpoint-dir", unsafeCkpt); code != 4 {
		t.Errorf("unsafe --checkpoint-dir exit = %d, want 4", code)
	}
}

func TestM2OOCTimeoutAndSignalExit5ZeroResidual(t *testing.T) {
	t.Parallel()

	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	if cpuDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s", runtime.GOOS)
	}

	// 1. Forced R3 timeout -> exit 5 and 0 residual files in --spill-dir.
	spillTimeout := t.TempDir()
	_, _, code := runCLIWithTimeout(t, 30*time.Second,
		"calc", "10M", "--engine", "cpu", "--worker-dir", cpuDir,
		"--leaf-limbs", "64", "--spill-dir", spillTimeout, "--timeout", "10ms",
	)
	if code != 5 {
		t.Errorf("R3 timeout exit = %d, want 5", code)
	}
	assertSpillDirEmpty(t, "R3 timeout spill", spillTimeout)

	// 2. Forced R3 SIGTERM on Unix/WSL2 -> 0 residual files in --spill-dir.
	if runtime.GOOS != "windows" {
		spillSig := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, resolvedBinPath,
			"calc", "10M", "--engine", "cpu", "--worker-dir", cpuDir,
			"--leaf-limbs", "64", "--spill-dir", spillSig,
		)
		if err := cmd.Start(); err != nil {
			t.Fatalf("start R3 SIGTERM target: %v", err)
		}
		time.Sleep(30 * time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGTERM)
		waitErr := cmd.Wait()
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) && exitErr.ExitCode() != 5 {
				t.Logf("R3 SIGTERM exit code = %d", exitErr.ExitCode())
			}
		}
		assertSpillDirEmpty(t, "R3 SIGTERM spill", spillSig)
	}
}
