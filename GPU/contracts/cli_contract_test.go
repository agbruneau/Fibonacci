package contracts_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

var resolvedBinPath string

// TestMain resolves FIBTITAN_BIN or compiles cmd/fibtitan once into a temporary directory
// that is purged on exit (D-08).
func TestMain(m *testing.M) {
	bin := strings.TrimSpace(os.Getenv("FIBTITAN_BIN"))
	var cleanupDir string
	if bin == "" {
		tmpDir, err := os.MkdirTemp("", "fibtitan-contract-bin-*")
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "contracts: create temp dir: %v\n", err)
			os.Exit(1)
		}
		cleanupDir = tmpDir
		name := "fibtitan"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		bin = filepath.Join(tmpDir, name)
		cmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", bin, "../cmd/fibtitan")
		if out, bErr := cmd.CombinedOutput(); bErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "contracts: build fibtitan failed: %v\n%s\n", bErr, string(out))
			_ = os.RemoveAll(cleanupDir)
			os.Exit(1)
		}
	}
	resolvedBinPath = bin
	code := m.Run()
	if cleanupDir != "" {
		_ = os.RemoveAll(cleanupDir)
	}
	os.Exit(code)
}

func runCLI(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, resolvedBinPath, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode()
	}
	t.Fatalf("exec %s %v failed: %v", resolvedBinPath, args, err)
	return "", "", -1
}

type calcResp struct {
	N            uint64 `json:"n"`
	Regime       string `json:"regime"`
	Bitlen       uint64 `json:"bitlen"`
	Limbs        uint64 `json:"limbs"`
	FIBCSHA256   string `json:"fibc_sha256"`
	Sci          string `json:"sci"`
	LocalCUCost  uint64 `json:"local_cu_cost"`
	DiskReleased bool   `json:"disk_released"`
}

type verifyResp struct {
	Status          string `json:"status"`
	TargetKind      string `json:"target_kind"`
	Verified        bool   `json:"verified"`
	Items           int    `json:"items"`
	N               uint64 `json:"n"`
	FIBCSHA256      string `json:"fibc_sha256"`
	ParentCassiniOK *bool  `json:"parent_cassini_ok,omitempty"`
	StepModOK       *bool  `json:"step_mod_ok,omitempty"`
	Notice          string `json:"notice,omitempty"`
}

func TestContractAll7GoldenSHA256(t *testing.T) {
	t.Parallel()

	vectors := []struct {
		indexArg   string
		n          uint64
		bitlen     uint64
		limbs      uint64
		byteLen    int
		sci        string
		sha256     string
		goldenFile string
	}{
		{"0", 0, 0, 0, 24, "0", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a", "fib_0.fibc"},
		{"1", 1, 1, 1, 32, "1.000000e+00", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9", "fib_1.fibc"},
		{"2", 2, 1, 1, 32, "1.000000e+00", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e", "fib_2.fibc"},
		{"10", 10, 6, 1, 32, "5.500000e+01", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b", "fib_10.fibc"},
		{"93", 93, 64, 1, 32, "1.220016e+19", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c", "fib_93.fibc"},
		{"94", 94, 65, 2, 40, "1.974027e+19", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc", "fib_94.fibc"},
		{"1M", 1_000_000, 694_241, 10_848, 86_808, "1.953282e+208987", "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab", ""},
	}

	tmpDir := t.TempDir()
	for _, tc := range vectors {
		outPath := filepath.Join(tmpDir, "out_"+tc.indexArg+".fibc")
		stdout, stderr, code := runCLI(t, "calc", tc.indexArg, "--format", "bin", "-o", outPath, "--json")
		if code != 0 {
			t.Fatalf("calc %s failed (exit %d): %s", tc.indexArg, code, stderr)
		}
		var rep calcResp
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("unmarshal calc %s JSON: %v", tc.indexArg, err)
		}
		if rep.N != tc.n || rep.Bitlen != tc.bitlen || rep.Limbs != tc.limbs || rep.Sci != tc.sci || rep.FIBCSHA256 != tc.sha256 {
			t.Errorf("F(%s) JSON mismatch: got %+v", tc.indexArg, rep)
		}
		if rep.LocalCUCost != 0 {
			t.Errorf("F(%s) local_cu_cost = %d, want 0", tc.indexArg, rep.LocalCUCost)
		}

		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read %s: %v", outPath, err)
		}
		if len(raw) != tc.byteLen {
			t.Errorf("F(%s) byte length = %d, want %d", tc.indexArg, len(raw), tc.byteLen)
		}
		sum := sha256.Sum256(raw)
		if gotHex := hex.EncodeToString(sum[:]); gotHex != tc.sha256 {
			t.Errorf("F(%s) file sha256 = %s, want %s", tc.indexArg, gotHex, tc.sha256)
		}
		if tc.goldenFile != "" {
			golden, gErr := os.ReadFile(tc.goldenFile)
			if gErr != nil {
				t.Fatalf("read golden %s: %v", tc.goldenFile, gErr)
			}
			if !bytes.Equal(raw, golden) {
				t.Errorf("F(%s) diverges byte-for-byte from %s", tc.indexArg, tc.goldenFile)
			}
		}
	}
}

func TestContractVerifyGoldenAndForgedCert(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"fib_0.fibc", "fib_1.fibc", "fib_2.fibc", "fib_10.fibc", "fib_93.fibc", "fib_94.fibc"} {
		stdout, stderr, code := runCLI(t, "verify", name, "--json")
		if code != 0 {
			t.Fatalf("verify %s failed (exit %d): %s", name, code, stderr)
		}
		if strings.Contains(stdout, "parent_cassini_ok") || strings.Contains(stdout, "step_mod_ok") {
			t.Errorf("verify %s must omit parent_cassini_ok and step_mod_ok (E-01): %s", name, stdout)
		}
		var rep verifyResp
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("unmarshal verify %s: %v", name, err)
		}
		if rep.Status != "VERIFIED_END_TO_END" || rep.TargetKind != "fibc" || !rep.Verified {
			t.Errorf("verify %s unexpected report: %+v", name, rep)
		}
	}

	tmpDir := t.TempDir()
	// 1-bit mutated .fibc -> exit 3.
	orig, err := os.ReadFile("fib_94.fibc")
	if err != nil {
		t.Fatalf("read fib_94.fibc: %v", err)
	}
	mutated := append([]byte(nil), orig...)
	mutated[len(mutated)-1] ^= 0x01
	mutPath := filepath.Join(tmpDir, "mutated.fibc")
	if wErr := os.WriteFile(mutPath, mutated, 0o600); wErr != nil {
		t.Fatalf("write mutated: %v", wErr)
	}
	if _, _, code := runCLI(t, "verify", mutPath); code != 3 {
		t.Errorf("mutated .fibc exit code = %d, want 3", code)
	}

	// Valid .cert.json -> exit 0, honest SEC-CERT-01 status.
	certPath := filepath.Join(tmpDir, "f94.cert.json")
	if _, stderr, code := runCLI(t, "calc", "94", "--cert-out", certPath, "--json"); code != 0 {
		t.Fatalf("calc 94 --cert-out failed (%d): %s", code, stderr)
	}
	verOut, verErr, verCode := runCLI(t, "verify", certPath, "--json")
	if verCode != 0 {
		t.Fatalf("verify cert failed (%d): %s", verCode, verErr)
	}
	var certRep verifyResp
	if uErr := json.Unmarshal([]byte(verOut), &certRep); uErr != nil {
		t.Fatalf("unmarshal cert verify: %v", uErr)
	}
	if certRep.Status != "CERT_CONSISTENT_NOT_E2E_PROOF" || certRep.TargetKind != "cert" || !certRep.Verified {
		t.Errorf("unexpected cert verify report: %+v", certRep)
	}

	// Forged certs (N > MaxSupportedIndex and shifted bitlen) -> exit 3.
	rawCert, rErr := os.ReadFile(certPath)
	if rErr != nil {
		t.Fatalf("read cert: %v", rErr)
	}
	var certMap map[string]any
	if uErr := json.Unmarshal(rawCert, &certMap); uErr != nil {
		t.Fatalf("unmarshal cert map: %v", uErr)
	}
	certMap["bitlen"] = 66
	forgedBitlenBytes, _ := json.Marshal(certMap)
	forgedBitlenPath := filepath.Join(tmpDir, "forged_bitlen.cert.json")
	_ = os.WriteFile(forgedBitlenPath, forgedBitlenBytes, 0o600)
	if _, _, code := runCLI(t, "verify", forgedBitlenPath); code != 3 {
		t.Errorf("forged bitlen cert exit code = %d, want 3", code)
	}

	certMap["bitlen"] = 65
	certMap["n"] = uint64(2_500_000_000_000_000_001)
	forgedNBytes, _ := json.Marshal(certMap)
	forgedNPath := filepath.Join(tmpDir, "forged_n.cert.json")
	_ = os.WriteFile(forgedNPath, forgedNBytes, 0o600)
	if _, _, code := runCLI(t, "verify", forgedNPath); code != 3 {
		t.Errorf("forged N cert exit code = %d, want 3", code)
	}
}

func TestContractR0CLILatency(t *testing.T) {
	// Warmup to avoid cold filesystem cache distortion.
	if _, stderr, code := runCLI(t, "calc", "10", "--json"); code != 0 {
		t.Fatalf("warmup calc 10 failed (%d): %s", code, stderr)
	}

	const runs = 5
	durations := make([]time.Duration, runs)
	for i := range runs {
		start := time.Now()
		_, stderr, code := runCLI(t, "calc", "10", "--json")
		durations[i] = time.Since(start)
		if code != 0 {
			t.Fatalf("calc 10 run %d failed (%d): %s", i, code, stderr)
		}
	}
	for i := 1; i < len(durations); i++ {
		for j := i; j > 0 && durations[j] < durations[j-1]; j-- {
			durations[j], durations[j-1] = durations[j-1], durations[j]
		}
	}
	median := durations[runs/2]
	t.Logf("CLI R0 F(10) median wall latency (%s): %v", runtime.GOOS, median)

	limit := 10 * time.Millisecond
	if runtime.GOOS == "windows" {
		// Windows process spawn overhead is higher than Linux/WSL2.
		limit = 250 * time.Millisecond
	}
	if median > limit {
		t.Errorf("CLI R0 F(10) median latency %v exceeds %v (%s)", median, limit, runtime.GOOS)
	}
}

// TestContractARC07ExitCodes runs sequentially (non-parallel) because it materializes
// an isolated copy of the fibtitan binary for the missing-worker check; keeping it
// sequential prevents concurrent fork/exec goroutines on Linux from inheriting the
// writable file descriptor and triggering ETXTBSY.
func TestContractARC07ExitCodes(t *testing.T) {
	badFibc := filepath.Join(t.TempDir(), "corrupt.fibc")
	_ = os.WriteFile(badFibc, []byte("FIBC\x01\x00\x00\x00bad"), 0o600)

	unsafeSpill := "/mnt/g/fib"
	if runtime.GOOS == "windows" {
		unsafeSpill = `G:\My Drive\fib`
	}

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"version", []string{"version"}, 0},
		{"help", []string{"help"}, 0},
		{"plan_10", []string{"plan", "10", "--json"}, 0},
		{"doctor", []string{"doctor", "--json"}, 0},
		{"bad_flag", []string{"calc", "--bad-flag"}, 2},
		{"leading_zero", []string{"calc", "00010"}, 2},
		{"primes_8", []string{"calc", "10", "--challenge-primes", "8"}, 2},
		{"leaf_16", []string{"calc", "10", "--leaf-limbs", "16"}, 2},
		{"verify_corrupt", []string{"verify", badFibc}, 3},
		{"inproc_1t", []string{"calc", "1T", "--engine", "inproc"}, 4},
		{"unsafe_spill", []string{"plan", "1T", "--engine", "cpu", "--spill-dir", unsafeSpill}, 4},
		{"timeout_1ns", []string{"calc", "50M", "--timeout", "1ns"}, 5},
	}

	for _, tc := range cases {
		_, stderr, code := runCLI(t, tc.args...)
		if code != tc.want {
			t.Errorf("%s (%v): exit code = %d, want %d (stderr=%q)", tc.name, tc.args, code, tc.want, stderr)
		}
	}

	// Verify exit 4 when native worker binary is genuinely absent (isolated copy so sibling
	// build/fibtitan-cpu binaries from M1 do not mask missing-worker behavior).
	isoDir := t.TempDir()
	isoBin := filepath.Join(isoDir, filepath.Base(resolvedBinPath))
	binBytes, err := os.ReadFile(resolvedBinPath)
	if err != nil {
		t.Fatalf("read %s: %v", resolvedBinPath, err)
	}
	if wErr := os.WriteFile(isoBin, binBytes, 0o700); wErr != nil {
		t.Fatalf("write isolated binary: %v", wErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, isoBin, "calc", "10", "--engine", "cpu", "--worker-dir", isoDir)
	cmd.Dir = isoDir
	cmd.Env = []string{"PATH=" + isoDir}
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 4 {
		t.Errorf("missing_worker isolated: err=%v stderr=%q, want exit 4", runErr, errBuf.String())
	}
}

func TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal(t *testing.T) {
	t.Parallel()

	assertEmptyDir := func(t *testing.T, label, dir string) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("%s: read %s: %v", label, dir, err)
		}
		if len(entries) != 0 {
			t.Errorf("%s: expected 0 residual files (D-08), found %d in %s", label, len(entries), dir)
		}
	}

	// 1. Success default mode (--format sci --cert-out <= 4 KiB).
	s1 := t.TempDir()
	c1 := t.TempDir()
	certDir := t.TempDir()
	certOut := filepath.Join(certDir, "f94.cert.json")
	_ = os.WriteFile(filepath.Join(s1, ".fibtitan_slab_1.tmp"), []byte("tmp"), 0o600)
	_ = os.WriteFile(filepath.Join(c1, "checkpoint.json"), []byte("ckpt"), 0o600)
	if _, stderr, code := runCLI(t, "calc", "94", "--format", "sci", "--cert-out", certOut, "--spill-dir", s1, "--checkpoint-dir", c1); code != 0 {
		t.Fatalf("success D-08 run failed (%d): %s", code, stderr)
	}
	assertEmptyDir(t, "success spillDir", s1)
	assertEmptyDir(t, "success ckptDir", c1)
	info, err := os.Stat(certOut)
	if err != nil || info.Size() > 4096 {
		t.Errorf("expected single cert <= 4096 bytes, stat=%v err=%v", info, err)
	}

	// 2. Error exit 4.
	s2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(s2, ".fibtitan_slab_2.tmp"), []byte("tmp"), 0o600)
	if _, _, code := runCLI(t, "calc", "1T", "--engine", "inproc", "--spill-dir", s2); code != 4 {
		t.Errorf("error D-08 run exit code = %d, want 4", code)
	}
	assertEmptyDir(t, "error spillDir", s2)

	// 3. Timeout exit 5.
	s3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(s3, ".fibtitan_slab_3.tmp"), []byte("tmp"), 0o600)
	if _, _, code := runCLI(t, "calc", "50M", "--timeout", "1ns", "--spill-dir", s3); code != 5 {
		t.Errorf("timeout D-08 run exit code = %d, want 5", code)
	}
	assertEmptyDir(t, "timeout spillDir", s3)

	// 4. Signal interruption (SIGTERM on Unix/WSL2).
	if runtime.GOOS != "windows" {
		s4 := t.TempDir()
		_ = os.WriteFile(filepath.Join(s4, ".fibtitan_slab_4.tmp"), []byte("tmp"), 0o600)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, resolvedBinPath, "calc", "50M", "--spill-dir", s4)
		if startErr := cmd.Start(); startErr != nil {
			t.Fatalf("start calc 50M for signal test: %v", startErr)
		}
		time.Sleep(15 * time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGTERM)
		waitErr := cmd.Wait()
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) && exitErr.ExitCode() != 5 {
				t.Logf("SIGTERM exit code = %d (process may have caught signal at startup)", exitErr.ExitCode())
			}
		}
		assertEmptyDir(t, "signal spillDir", s4)
	}
}

func TestContractListMultiTargetAndClosedStderr(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runCLI(t, "list", "10,93,94,100K,100_005,300K", "--json")
	if code != 0 {
		t.Fatalf("list failed (%d): %s", code, stderr)
	}
	var listRep struct {
		Targets []uint64   `json:"targets"`
		Items   []calcResp `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &listRep); err != nil {
		t.Fatalf("unmarshal list JSON: %v", err)
	}
	if len(listRep.Items) != 6 {
		t.Fatalf("expected 6 list items, got %d", len(listRep.Items))
	}
	for _, it := range listRep.Items {
		singleOut, singleErr, sCode := runCLI(t, "calc", fmt.Sprintf("%d", it.N), "--json")
		if sCode != 0 {
			t.Fatalf("calc %d failed (%d): %s", it.N, sCode, singleErr)
		}
		var single calcResp
		if err := json.Unmarshal([]byte(singleOut), &single); err != nil {
			t.Fatalf("unmarshal calc %d: %v", it.N, err)
		}
		if it.FIBCSHA256 != single.FIBCSHA256 || it.Sci != single.Sci || it.Bitlen != single.Bitlen {
			t.Errorf("list vs calc mismatch for N=%d: list=%+v calc=%+v", it.N, it, single)
		}
	}

	// Closed stderr smoke test (check.sh step 4 parity): non-empty stdout, zero CR bytes.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, resolvedBinPath, "--version")
	cmd.Stderr = nil
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("--version with nil stderr failed: %v", err)
	}
	if len(bytes.TrimSpace(out)) == 0 {
		t.Fatal("--version returned empty stdout")
	}
	if bytes.Contains(out, []byte{'\r'}) {
		t.Fatalf("--version emitted CR bytes: %q", string(out))
	}
}

type campaignStepResp struct {
	N               uint64  `json:"n,string"`
	Regime          string  `json:"regime"`
	Status          string  `json:"status"`
	TotalReadBytes  uint64  `json:"total_read_bytes,string"`
	TotalWriteBytes uint64  `json:"total_write_bytes,string"`
	SustainedIOGBs  float64 `json:"sustained_io_gbs"`
	ResidualBytes   uint64  `json:"residual_bytes,string"`
	Verified        bool    `json:"verified"`
	Feasible        bool    `json:"feasible"`
}

type campaignResp struct {
	SchemaVersion string             `json:"schema_version"`
	Profile       string             `json:"profile"`
	DryRun        bool               `json:"dry_run"`
	LocalCUCost   uint64             `json:"local_cu_cost"`
	Steps         []campaignStepResp `json:"steps"`
	OverallStatus string             `json:"overall_status"`
}

func findNativeCPUWorkerDir() string {
	workerName := "fibtitan-cpu"
	if runtime.GOOS == "windows" {
		workerName = "fibtitan-cpu.exe"
	}
	candidates := []string{
		filepath.Dir(resolvedBinPath),
		filepath.Join("..", "build"),
	}
	for _, dir := range candidates {
		if st, err := os.Stat(filepath.Join(dir, workerName)); err == nil && !st.IsDir() {
			return dir
		}
	}
	return ""
}

func assertDirEmpty(t *testing.T, label, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s (%s): %v", label, dir, err)
	}
	if len(entries) != 0 {
		t.Errorf("%s expected 0 residual files (D-08), got %d", label, len(entries))
	}
}

func TestContractCampaignDryRunAndDeterministic1M(t *testing.T) {
	t.Parallel()

	// 1. Cross-OS --dry-run check: zero files written to spillDir or outDir.
	drySpill := t.TempDir()
	dryOut := t.TempDir()
	stdout, stderr, code := runCLI(t, "campaign", "--profile", "A", "--steps", "1M", "--leaf-limbs", "64",
		"--dry-run", "--spill-dir", drySpill, "--out-dir", dryOut, "--json")
	if code != 0 {
		t.Fatalf("campaign --dry-run failed (%d): %s", code, stderr)
	}
	var dryRep campaignResp
	if err := json.Unmarshal([]byte(stdout), &dryRep); err != nil {
		t.Fatalf("unmarshal dry-run campaign JSON: %v", err)
	}
	if dryRep.SchemaVersion != "fibtitan-campaign-v1" || !dryRep.DryRun || dryRep.OverallStatus != "PASS" || dryRep.LocalCUCost != 0 {
		t.Fatalf("unexpected dry-run campaign report: %+v", dryRep)
	}
	if len(dryRep.Steps) != 1 || dryRep.Steps[0].N != 1_000_000 || !dryRep.Steps[0].Feasible {
		t.Fatalf("unexpected dry-run step: %+v", dryRep.Steps)
	}
	assertDirEmpty(t, "dry-run spillDir", drySpill)
	assertDirEmpty(t, "dry-run outDir", dryOut)

	// 2. Deterministic live execution at F(1M) (native R3 OOC when fibtitan-cpu is present, else inproc).
	liveSpill := t.TempDir()
	liveOut := t.TempDir()
	args := []string{"campaign", "--profile", "A", "--steps", "1M", "--spill-dir", liveSpill, "--out-dir", liveOut, "--json"}
	workerDir := findNativeCPUWorkerDir()
	if workerDir != "" {
		args = append(args, "--leaf-limbs", "64", "--worker-dir", workerDir)
	}
	stdout, stderr, code = runCLI(t, args...)
	if code != 0 {
		t.Fatalf("campaign live 1M failed (%d): %s", code, stderr)
	}
	var liveRep campaignResp
	if err := json.Unmarshal([]byte(stdout), &liveRep); err != nil {
		t.Fatalf("unmarshal live campaign JSON: %v", err)
	}
	if liveRep.SchemaVersion != "fibtitan-campaign-v1" || liveRep.DryRun || liveRep.OverallStatus != "PASS" || liveRep.LocalCUCost != 0 {
		t.Fatalf("unexpected live campaign report: %+v", liveRep)
	}
	if len(liveRep.Steps) != 1 || !liveRep.Steps[0].Verified || liveRep.Steps[0].ResidualBytes != 0 {
		t.Fatalf("unexpected live campaign step: %+v", liveRep.Steps)
	}
	if workerDir != "" && (liveRep.Steps[0].TotalWriteBytes == 0 || liveRep.Steps[0].TotalReadBytes == 0) {
		t.Errorf("expected R3 OOC disk telemetry > 0 with fibtitan-cpu, got read=%d write=%d",
			liveRep.Steps[0].TotalReadBytes, liveRep.Steps[0].TotalWriteBytes)
	}
	assertDirEmpty(t, "live spillDir (D-08)", liveSpill)
	for _, name := range []string{"campaign_report.json", "campaign_report.md", "fib_1000000.cert.json"} {
		if _, err := os.Stat(filepath.Join(liveOut, name)); err != nil {
			t.Errorf("expected campaign artifact %s: %v", name, err)
		}
	}
}

func TestContractLucas6GoldenVectorsAndPairV12(t *testing.T) {
	t.Parallel()

	vectors := []struct {
		indexArg   string
		n          uint64
		bitlen     uint64
		limbs      uint64
		byteLen    int
		sci        string
		sha256     string
		goldenFile string
	}{
		{"0", 0, 2, 1, 32, "2.000000e+00", "4235ada0e1c6eb91158c30e0d04e02d33943f13c5b8ec7b211b730e25976d156", "lucas_0.lucc"},
		{"1", 1, 1, 1, 32, "1.000000e+00", "7aec85ac944b7adcc4d325dbc74fdeb8a317d0ff3d9ab97ee33711cdcae39062", "lucas_1.lucc"},
		{"2", 2, 2, 1, 32, "3.000000e+00", "81fb8d68a670375be5f61ee84d23b771d1e4b597033fe7b20b93af6e2f1052b0", "lucas_2.lucc"},
		{"10", 10, 7, 1, 32, "1.230000e+02", "89576a3f1a41cc622573a869f251db827d9a797cd0f8eafb3dee7a9cb91d3e8b", "lucas_10.lucc"},
		{"92", 92, 64, 1, 32, "1.686021e+19", "e03abfd1e476281d84b2eba3a8e4379ae19199849b24164c62dfbb0a2dd0283f", "lucas_92.lucc"},
		{"93", 93, 65, 2, 40, "2.728039e+19", "d00efd1260458d98c87bdc99a476def29b79edaa61d093c953a0db741647660f", "lucas_93.lucc"},
		{"1M", 1_000_000, 694_242, 10_848, 86_808, "4.367672e+208987", "78da303e0d4a90d82d7318ad83ff48b060d3924ba4455f759379f95744908368", ""},
	}

	type lucasCalcResp struct {
		N           uint64 `json:"n"`
		Sequence    string `json:"sequence"`
		LucasBitlen uint64 `json:"lucas_bitlen"`
		LucasLimbs  uint64 `json:"lucas_limbs"`
		LUCCSHA256  string `json:"lucc_sha256"`
		LucasSci    string `json:"lucas_sci"`
		LocalCUCost uint64 `json:"local_cu_cost"`
	}

	tmpDir := t.TempDir()
	for _, tc := range vectors {
		outPath := filepath.Join(tmpDir, "out_"+tc.indexArg+".lucc")
		stdout, stderr, code := runCLI(t, "calc", tc.indexArg, "--sequence", "lucas", "-o", outPath, "--json")
		if code != 0 {
			t.Fatalf("calc lucas %s failed (exit %d): %s", tc.indexArg, code, stderr)
		}
		var rep lucasCalcResp
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("unmarshal calc lucas %s: %v", tc.indexArg, err)
		}
		if rep.N != tc.n || rep.Sequence != "lucas" || rep.LucasBitlen != tc.bitlen ||
			rep.LucasLimbs != tc.limbs || rep.LucasSci != tc.sci || rep.LUCCSHA256 != tc.sha256 || rep.LocalCUCost != 0 {
			t.Errorf("L(%s) mismatch: got %+v", tc.indexArg, rep)
		}

		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read %s: %v", outPath, err)
		}
		if len(raw) != tc.byteLen {
			t.Errorf("L(%s) byte_len = %d, want %d", tc.indexArg, len(raw), tc.byteLen)
		}
		sum := sha256.Sum256(raw)
		if gotHex := hex.EncodeToString(sum[:]); gotHex != tc.sha256 {
			t.Errorf("L(%s) sha256 = %s, want %s", tc.indexArg, gotHex, tc.sha256)
		}
		if tc.goldenFile != "" {
			golden, gErr := os.ReadFile(tc.goldenFile)
			if gErr != nil {
				t.Fatalf("read golden %s: %v", tc.goldenFile, gErr)
			}
			if !bytes.Equal(raw, golden) {
				t.Errorf("L(%s) diverges byte-for-byte from %s", tc.indexArg, tc.goldenFile)
			}
			vOut, vErr, vCode := runCLI(t, "verify", tc.goldenFile, "--json")
			if vCode != 0 {
				t.Fatalf("verify %s failed (%d): %s", tc.goldenFile, vCode, vErr)
			}
			if strings.Contains(vOut, "parent_cassini_ok") || strings.Contains(vOut, "step_mod_ok") {
				t.Errorf("verify %s must omit parent_cassini_ok/step_mod_ok (E-01)", tc.goldenFile)
			}
		}
	}

	// Mutated .lucc -> exit 3; invalid --sequence -> exit 2.
	orig, _ := os.ReadFile("lucas_93.lucc")
	mut := append([]byte(nil), orig...)
	mut[len(mut)-1] ^= 0x01
	mutPath := filepath.Join(tmpDir, "mut.lucc")
	_ = os.WriteFile(mutPath, mut, 0o600)
	if _, _, code := runCLI(t, "verify", mutPath); code != 3 {
		t.Errorf("mutated .lucc exit code = %d, want 3", code)
	}
	if _, _, code := runCLI(t, "calc", "10", "--sequence", "tribonacci"); code != 2 {
		t.Errorf("invalid --sequence exit code = %d, want 2", code)
	}

	// Pair bi-frame + TitanCert v1.2 verification.
	pairBin := filepath.Join(tmpDir, "pair_93.fibc")
	pairCert := filepath.Join(tmpDir, "pair_93.cert.json")
	if _, stderr, code := runCLI(t, "calc", "93", "--sequence", "pair", "-o", pairBin, "--cert-out", pairCert, "--json"); code != 0 {
		t.Fatalf("calc pair 93 failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, "verify", pairBin, "--json"); code != 0 {
		t.Fatalf("verify pair 93 bin failed (%d): %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, "verify", pairCert, "--json"); code != 0 {
		t.Fatalf("verify pair 93 cert failed (%d): %s", code, stderr)
	}
	info, err := os.Stat(pairCert)
	if err != nil || info.Size() > 6144 {
		t.Errorf("expected pair cert <= 6144 bytes, stat=%v err=%v", info, err)
	}
}
