package contracts_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

type m1CertResp struct {
	CertVersion      string  `json:"cert_version"`
	N                uint64  `json:"n"`
	Bitlen           uint64  `json:"bitlen"`
	Limbs            uint64  `json:"limbs"`
	FIBCSHA256       string  `json:"fibc_sha256"`
	BoundarySHA256   string  `json:"boundary_sha256"`
	Sci              string  `json:"sci"`
	SciPrecision     int     `json:"sci_precision"`
	PeakDiskBytes    *uint64 `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes     *uint64 `json:"ram_peak_bytes,omitempty"`
	ElapsedMS        *uint64 `json:"elapsed_ms,omitempty"`
	LocalCUCost      *uint64 `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes uint64  `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256 string  `json:"merkle_root_sha256,omitempty"`
	Ed25519Pubkey    string  `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig       string  `json:"ed25519_sig,omitempty"`
}

type m1CalcResp struct {
	N              uint64     `json:"n"`
	Regime         string     `json:"regime"`
	Engine         string     `json:"engine"`
	Bitlen         uint64     `json:"bitlen"`
	Limbs          uint64     `json:"limbs"`
	FIBCSHA256     string     `json:"fibc_sha256"`
	BoundarySHA256 string     `json:"boundary_sha256"`
	Sci            string     `json:"sci"`
	SciPrecision   int        `json:"sci_precision"`
	PeakDiskBytes  uint64     `json:"peak_disk_bytes"`
	RAMPeakBytes   uint64     `json:"ram_peak_bytes"`
	LocalCUCost    uint64     `json:"local_cu_cost"`
	DiskReleased   bool       `json:"disk_released"`
	Certificate    m1CertResp `json:"certificate"`
}

type m1ListResp struct {
	Targets      []uint64     `json:"targets"`
	Engine       string       `json:"engine"`
	Regime       string       `json:"regime"`
	Items        []m1CalcResp `json:"items"`
	LocalCUCost  uint64       `json:"local_cu_cost"`
	DiskReleased bool         `json:"disk_released"`
}

type m1VerifyResp struct {
	Status           string `json:"status"`
	TargetKind       string `json:"target_kind"`
	Verified         bool   `json:"verified"`
	Items            int    `json:"items"`
	N                uint64 `json:"n"`
	FIBCSHA256       string `json:"fibc_sha256"`
	ParentCassiniOK  *bool  `json:"parent_cassini_ok,omitempty"`
	StepModOK        *bool  `json:"step_mod_ok,omitempty"`
	MerkleRootSHA256 string `json:"merkle_root_sha256,omitempty"`
	MerkleVerified   bool   `json:"merkle_verified"`
	Ed25519Verified  bool   `json:"ed25519_verified"`
}

type m1DoctorResp struct {
	HasGPU         bool   `json:"has_gpu"`
	GPUName        string `json:"gpu_name"`
	CPUWorkerPath  string `json:"cpu_worker_path"`
	CUDAWorkerPath string `json:"cuda_worker_path"`
}

func runCLIWithTimeout(t *testing.T, timeout time.Duration, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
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

func findNativeWorkerDir(workerName string) string {
	name := workerName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidates := []string{
		filepath.Dir(resolvedBinPath),
		filepath.Join("..", "build"),
	}
	for _, dir := range candidates {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		info, statErr := os.Stat(filepath.Join(absDir, name))
		if statErr == nil && !info.IsDir() {
			return absDir
		}
	}
	return ""
}

func probeDoctorHasGPU(t *testing.T, workerDir string) bool {
	t.Helper()
	stdout, stderr, code := runCLI(t, "doctor", "--worker-dir", workerDir, "--json")
	if code != 0 {
		t.Fatalf("doctor --json failed (%d): %s", code, stderr)
	}
	var doc m1DoctorResp
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v", err)
	}
	return doc.HasGPU
}

func assertSpillDirEmpty(t *testing.T, label, spillDir string) {
	t.Helper()
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("%s: read spill dir %s: %v", label, spillDir, err)
	}
	if len(entries) != 0 {
		t.Errorf("%s: expected 0 residual files (D-08), found %d in %s", label, len(entries), spillDir)
	}
}

func generateTestEd25519Files(t *testing.T, dir string) (privPath, pubPath string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 keypair: %v", err)
	}
	privPath = filepath.Join(dir, "m1_test.key")
	pubPath = filepath.Join(dir, "m1_test.pub")
	if wErr := os.WriteFile(privPath, priv.Seed(), 0o600); wErr != nil {
		t.Fatalf("write private key: %v", wErr)
	}
	if wErr := os.WriteFile(pubPath, pub, 0o600); wErr != nil {
		t.Fatalf("write public key: %v", wErr)
	}
	return privPath, pubPath
}

func runCalcJSON(t *testing.T, timeout time.Duration, args ...string) m1CalcResp {
	t.Helper()
	stdout, stderr, code := runCLIWithTimeout(t, timeout, args...)
	if code != 0 {
		t.Fatalf("fibtitan %v failed (exit %d): stderr=%s", args, code, stderr)
	}
	var rep m1CalcResp
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("unmarshal calc JSON for %v: %v (stdout=%q)", args, err, stdout)
	}
	return rep
}

func assertCalcParity(t *testing.T, label string, want, got m1CalcResp) {
	t.Helper()
	if got.N != want.N || got.Bitlen != want.Bitlen || got.Limbs != want.Limbs {
		t.Errorf("%s metadata mismatch: want (N=%d,bitlen=%d,limbs=%d), got (N=%d,bitlen=%d,limbs=%d)",
			label, want.N, want.Bitlen, want.Limbs, got.N, got.Bitlen, got.Limbs)
	}
	if got.FIBCSHA256 != want.FIBCSHA256 {
		t.Errorf("%s fibc_sha256 mismatch: want %s, got %s", label, want.FIBCSHA256, got.FIBCSHA256)
	}
	if got.BoundarySHA256 != want.BoundarySHA256 {
		t.Errorf("%s boundary_sha256 mismatch: want %s, got %s", label, want.BoundarySHA256, got.BoundarySHA256)
	}
	if got.Certificate.MerkleRootSHA256 != want.Certificate.MerkleRootSHA256 {
		t.Errorf("%s merkle_root_sha256 mismatch: want %s, got %s",
			label, want.Certificate.MerkleRootSHA256, got.Certificate.MerkleRootSHA256)
	}
	if got.Sci != want.Sci {
		t.Errorf("%s sci mismatch: want %q, got %q", label, want.Sci, got.Sci)
	}
	if got.LocalCUCost != 0 || !got.DiskReleased {
		t.Errorf("%s violated D-08/0-CU: local_cu_cost=%d disk_released=%v", label, got.LocalCUCost, got.DiskReleased)
	}
}

func TestM1SevenGoldenVectorsInprocVsCPU(t *testing.T) {
	t.Parallel()

	workerDir := findNativeWorkerDir("fibtitan-cpu")
	if workerDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s (native C++20 worker required for M1 parity)", runtime.GOOS)
	}

	vectors := []struct {
		arg    string
		n      uint64
		sha256 string
		sci    string
	}{
		{"0", 0, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a", "0"},
		{"1", 1, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9", "1.000000e+00"},
		{"2", 2, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e", "1.000000e+00"},
		{"10", 10, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b", "5.500000e+01"},
		{"93", 93, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c", "1.220016e+19"},
		{"94", 94, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc", "1.974027e+19"},
		{"1M", 1_000_000, "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab", "1.953282e+208987"},
	}

	tmpDir := t.TempDir()
	privPath, pubPath := generateTestEd25519Files(t, tmpDir)

	for _, tc := range vectors {
		spillInproc := filepath.Join(tmpDir, "spill_inproc_"+tc.arg)
		spillCPU := filepath.Join(tmpDir, "spill_cpu_"+tc.arg)
		if err := os.MkdirAll(spillInproc, 0o700); err != nil {
			t.Fatalf("mkdir spillInproc: %v", err)
		}
		if err := os.MkdirAll(spillCPU, 0o700); err != nil {
			t.Fatalf("mkdir spillCPU: %v", err)
		}
		certInproc := filepath.Join(tmpDir, "inproc_"+tc.arg+".cert.json")
		certCPU := filepath.Join(tmpDir, "cpu_"+tc.arg+".cert.json")

		inprocRep := runCalcJSON(t, 60*time.Second,
			"calc", tc.arg, "--engine", "inproc",
			"--merkle-chunk", "16M", "--sign-key", privPath,
			"--cert-out", certInproc, "--spill-dir", spillInproc, "--json",
		)
		cpuRep := runCalcJSON(t, 60*time.Second,
			"calc", tc.arg, "--engine", "cpu", "--worker-dir", workerDir,
			"--merkle-chunk", "16M", "--sign-key", privPath,
			"--cert-out", certCPU, "--spill-dir", spillCPU, "--json",
		)

		if cpuRep.FIBCSHA256 != tc.sha256 || cpuRep.Sci != tc.sci || cpuRep.N != tc.n {
			t.Errorf("F(%s) cpu golden mismatch: got sha=%s sci=%s n=%d", tc.arg, cpuRep.FIBCSHA256, cpuRep.Sci, cpuRep.N)
		}
		assertCalcParity(t, "inproc vs cpu F("+tc.arg+")", inprocRep, cpuRep)
		if cpuRep.Certificate.CertVersion != "titancert-v1.1" ||
			cpuRep.Certificate.MerkleChunkBytes != 16<<20 ||
			len(cpuRep.Certificate.MerkleRootSHA256) != 64 ||
			len(cpuRep.Certificate.Ed25519Sig) != 128 {
			t.Errorf("F(%s) cpu TitanCert v1.1 fields incomplete: %+v", tc.arg, cpuRep.Certificate)
		}
		if info, sErr := os.Stat(certCPU); sErr != nil || info.Size() > 4096 {
			t.Errorf("F(%s) cert size check failed: stat=%v err=%v", tc.arg, info, sErr)
		}

		assertSpillDirEmpty(t, "inproc F("+tc.arg+")", spillInproc)
		assertSpillDirEmpty(t, "cpu F("+tc.arg+")", spillCPU)

		verOut, verErr, verCode := runCLI(t, "verify", certCPU, "--verify-pubkey", pubPath, "--require-ed25519", "--json")
		if verCode != 0 {
			t.Fatalf("verify cpu cert F(%s) failed (%d): %s", tc.arg, verCode, verErr)
		}
		var verRep m1VerifyResp
		if err := json.Unmarshal([]byte(verOut), &verRep); err != nil {
			t.Fatalf("unmarshal verify cert F(%s): %v", tc.arg, err)
		}
		if verRep.Status != "CERT_CONSISTENT_NOT_E2E_PROOF" || !verRep.Verified || !verRep.Ed25519Verified || verRep.MerkleVerified {
			t.Errorf("F(%s) unexpected verify cert report: %+v", tc.arg, verRep)
		}
	}

	// Verify opt-in .fibc produced by fibtitan-cpu including O(log C) RFC 6962 Merkle chunk proof.
	fibcPath := filepath.Join(tmpDir, "cpu_1m.fibc")
	binRep := runCalcJSON(t, 60*time.Second,
		"calc", "1M", "--engine", "cpu", "--worker-dir", workerDir,
		"--format", "bin", "-o", fibcPath, "--merkle-chunk", "16M", "--json",
	)
	verBinOut, verBinErr, verBinCode := runCLI(t,
		"verify", fibcPath,
		"--merkle-chunk", "16M",
		"--merkle-root", binRep.Certificate.MerkleRootSHA256,
		"--verify-merkle-chunk", "0",
		"--json",
	)
	if verBinCode != 0 {
		t.Fatalf("verify cpu F(1M) .fibc failed (%d): %s", verBinCode, verBinErr)
	}
	var verBinRep m1VerifyResp
	if err := json.Unmarshal([]byte(verBinOut), &verBinRep); err != nil {
		t.Fatalf("unmarshal verify F(1M) .fibc: %v", err)
	}
	if verBinRep.Status != "VERIFIED_END_TO_END" || !verBinRep.MerkleVerified ||
		verBinRep.ParentCassiniOK != nil || verBinRep.StepModOK != nil {
		t.Errorf("unexpected verify F(1M) .fibc report: %+v", verBinRep)
	}
}

func TestM1CrossEngineParityCPUvsCUDA(t *testing.T) {
	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	cudaDir := findNativeWorkerDir("fibtitan-cuda")
	if cpuDir == "" || cudaDir == "" {
		t.Skipf("native workers unavailable on %s (cpu=%q cuda=%q)", runtime.GOOS, cpuDir, cudaDir)
	}
	if !probeDoctorHasGPU(t, cudaDir) {
		t.Skip("CUDA GPU unavailable on host (skipping CPU vs CUDA parity per PROTO-02)")
	}

	tmpDir := t.TempDir()
	cases := []struct {
		indexArg      string
		precision     int
		compareInproc bool
	}{
		{"1M", 7, true},
		{"1M", 34, true},
		{"10M", 7, true},
		{"10_000_001", 7, true},
		{"100M", 7, false},
		{"100M", 34, false},
		{"100_000_001", 7, false},
		{"1B", 7, false},
	}

	for _, tc := range cases {
		tag := tc.indexArg + "_p" + strconv.Itoa(tc.precision)
		spillCPU := filepath.Join(tmpDir, "spill_cpu_"+tag)
		spillCUDA := filepath.Join(tmpDir, "spill_cuda_"+tag)
		if err := os.MkdirAll(spillCPU, 0o700); err != nil {
			t.Fatalf("mkdir spillCPU: %v", err)
		}
		if err := os.MkdirAll(spillCUDA, 0o700); err != nil {
			t.Fatalf("mkdir spillCUDA: %v", err)
		}

		cpuRep := runCalcJSON(t, 120*time.Second,
			"calc", tc.indexArg, "--engine", "cpu", "--worker-dir", cpuDir,
			"--precision", strconv.Itoa(tc.precision),
			"--merkle-chunk", "16M", "--spill-dir", spillCPU, "--json",
		)
		cudaRep := runCalcJSON(t, 120*time.Second,
			"calc", tc.indexArg, "--engine", "cuda", "--worker-dir", cudaDir,
			"--precision", strconv.Itoa(tc.precision),
			"--merkle-chunk", "16M", "--spill-dir", spillCUDA, "--json",
		)

		assertCalcParity(t, "cpu vs cuda "+tag, cpuRep, cudaRep)
		assertSpillDirEmpty(t, "cpu "+tag, spillCPU)
		assertSpillDirEmpty(t, "cuda "+tag, spillCUDA)

		if tc.compareInproc {
			inprocRep := runCalcJSON(t, 60*time.Second,
				"calc", tc.indexArg, "--engine", "inproc",
				"--precision", strconv.Itoa(tc.precision),
				"--merkle-chunk", "16M", "--json",
			)
			assertCalcParity(t, "inproc vs cuda "+tag, inprocRep, cudaRep)
		}
	}
}

func TestM1ListDAGParityAcrossEngines(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	runList := func(engine, workerDir string) m1ListResp {
		spillDir := filepath.Join(tmpDir, "spill_list_"+engine)
		if err := os.MkdirAll(spillDir, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", spillDir, err)
		}
		args := []string{
			"list", "10,93,94,100K,100_005,300K",
			"--engine", engine,
			"--merkle-chunk", "16M",
			"--spill-dir", spillDir,
			"--json",
		}
		if workerDir != "" {
			args = append(args, "--worker-dir", workerDir)
		}
		stdout, stderr, code := runCLIWithTimeout(t, 60*time.Second, args...)
		if code != 0 {
			t.Fatalf("list engine=%s failed (%d): %s", engine, code, stderr)
		}
		var rep m1ListResp
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("unmarshal list engine=%s: %v", engine, err)
		}
		if len(rep.Items) != 6 {
			t.Fatalf("list engine=%s items=%d, want 6", engine, len(rep.Items))
		}
		assertSpillDirEmpty(t, "list "+engine, spillDir)
		return rep
	}

	inprocRep := runList("inproc", "")

	cpuDir := findNativeWorkerDir("fibtitan-cpu")
	if cpuDir == "" {
		t.Skipf("fibtitan-cpu worker unavailable on %s (skipping worker list DAG parity)", runtime.GOOS)
	}
	cpuRep := runList("cpu", cpuDir)
	for i := range inprocRep.Items {
		assertCalcParity(t, "list inproc vs cpu item["+strconv.Itoa(i)+"]", inprocRep.Items[i], cpuRep.Items[i])
	}

	cudaDir := findNativeWorkerDir("fibtitan-cuda")
	if cudaDir != "" && probeDoctorHasGPU(t, cudaDir) {
		cudaRep := runList("cuda", cudaDir)
		for i := range inprocRep.Items {
			assertCalcParity(t, "list inproc vs cuda item["+strconv.Itoa(i)+"]", inprocRep.Items[i], cudaRep.Items[i])
		}
	}
}
