// Package contracts_test runs black-box CLI contract tests against the compiled fibgpu binary.
package contracts_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var compiledBinary string

func TestMain(m *testing.M) {
	var tempDir string
	if envBin := os.Getenv("FIBGPU_BIN"); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			compiledBinary = envBin
		}
	}
	if compiledBinary == "" {
		var err error
		tempDir, err = os.MkdirTemp("", "fibgpu-contracts-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "contracts setup: %v\n", err)
			os.Exit(1)
		}
		binName := "fibgpu"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		target := filepath.Join(tempDir, binName)
		buildCmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", target, "../cmd/fibgpu")
		if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
			fmt.Fprintf(os.Stderr, "build fibgpu for contracts: %v\n%s\n", bErr, string(out))
			_ = os.RemoveAll(tempDir)
			os.Exit(1)
		}
		compiledBinary = target
	}

	code := m.Run()
	if tempDir != "" {
		_ = os.RemoveAll(tempDir)
	}
	os.Exit(code)
}

func runBinaryWithEnv(t *testing.T, extraEnv []string, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), compiledBinary, args...)
	if len(extraEnv) > 0 {
		cmd.Env = extraEnv
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %v failed unexpectedly: %v", args, err)
		}
	}
	return exitCode, outBuf.String(), errBuf.String()
}

func runBinary(t *testing.T, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	return runBinaryWithEnv(t, nil, args...)
}

// runBinaryNoADC isolates ADC credentials on both Linux/WSL and Windows (via WSLENV)
// so 0-CU contract tests never reach real Google Colab credentials, never probe GCE
// metadata (instant fail via nonexistent GOOGLE_APPLICATION_CREDENTIALS), and never
// provision a VM.
func runBinaryNoADC(t *testing.T, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	emptyGCloud := t.TempDir()
	const missingCreds = "/nonexistent/fibgpu-0cu-no-adc.json"
	base := os.Environ()
	env := make([]string, 0, len(base)+3)
	var existingWSL string
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(k, "CLOUDSDK_CONFIG") || strings.EqualFold(k, "GOOGLE_APPLICATION_CREDENTIALS") {
			continue
		}
		if runtime.GOOS == "windows" && strings.EqualFold(k, "WSLENV") {
			existingWSL = v
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"CLOUDSDK_CONFIG="+emptyGCloud,
		"GOOGLE_APPLICATION_CREDENTIALS="+missingCreds,
	)
	if runtime.GOOS == "windows" {
		wslEnv := "CLOUDSDK_CONFIG/p:GOOGLE_APPLICATION_CREDENTIALS"
		if existingWSL != "" {
			wslEnv = existingWSL + ":" + wslEnv
		}
		env = append(env, "WSLENV="+wslEnv)
	}
	return runBinaryWithEnv(t, env, args...)
}

func TestRootHelpAndVersionContract(t *testing.T) {
	t.Parallel()

	const expectedRootUsage = "" +
		"usage: fibgpu run [OPTIONS] N\n" +
		"       fibgpu list [OPTIONS] <N|A..B|n1,n2,...>\n" +
		"       fibgpu verify [OPTIONS] <file.fibc>\n" +
		"       fibgpu bench [OPTIONS] N [N...]\n" +
		"       fibgpu colab <status|usage|stop-all|doctor> [OPTIONS]\n" +
		"       fibgpu --help | -h\n" +
		"       fibgpu --version | -V\n"

	for _, flag := range []string{"--help", "-h"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 {
			t.Errorf("%s exit = %d, want 0 (stderr=%q)", flag, code, stderr)
		}
		if stdout != expectedRootUsage {
			t.Errorf("%s stdout mismatch:\ngot:  %q\nwant: %q", flag, stdout, expectedRootUsage)
		}
		if stderr != "" {
			t.Errorf("%s stderr = %q, want empty", flag, stderr)
		}
	}

	versionRe := regexp.MustCompile(`^fibgpu \S+ \(\S+\)\n$`)
	for _, flag := range []string{"--version", "-V"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 {
			t.Errorf("%s exit = %d, want 0", flag, code)
		}
		if !versionRe.MatchString(stdout) {
			t.Errorf("%s stdout = %q, want match %s", flag, stdout, versionRe.String())
		}
		if stderr != "" {
			t.Errorf("%s stderr = %q, want empty", flag, stderr)
		}
	}

	code, stdout, stderr := runBinary(t, "--version", "extra")
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibgpu: ") {
		t.Errorf("--version extra got code=%d stdout=%q stderr=%q, want code=2 empty stdout", code, stdout, stderr)
	}
}

func TestHelpPriorityContract(t *testing.T) {
	t.Parallel()

	code, stdout, stderr := runBinary(t, "colab", "badaction", "--help")
	if code != 0 || !strings.Contains(stdout, "usage: fibgpu colab") || stderr != "" {
		t.Errorf("colab badaction --help got code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	for _, args := range [][]string{
		{"--bogus", "--help"},
		{"bad", "--help"},
		{"run", "--", "-h"},
	} {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}
}

func TestStrictNAndD2ConstraintsContract(t *testing.T) {
	t.Parallel()

	invalidN := []string{"", "+5", "-1", "1_000", "1,000", "0x10", "1e8", " 5 ", "\u0663", "18446744073709551616"}
	for _, nArg := range invalidN {
		code, stdout, stderr := runBinary(t, "run", "--", nArg)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibgpu: ") {
			t.Errorf("invalid N %q got code=%d stdout=%q stderr=%q, want code=2 empty stdout", nArg, code, stdout, stderr)
		}
	}

	code2Cases := [][]string{
		{"run", "--target", "local", "--colab-config", "/tmp/c", "10"},
		{"run", "--target", "colab", "--accelerator", "t4", "10"},
		{"run", "--target", "colab", "--accelerator", "T4", "--engine", "cuda-cufft", "10"},
		{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "auto", "--remote-build", "10"},
		{"run", "--fibcpu-bin", "/tmp/fibcalc", "--no-fibcpu", "10"},
		{"bench", "--export-bin", "x.fibc", "10"},
		{"verify", "/path/that/does/not/exist.fibc"},
		{"verify", t.TempDir()},
		{"colab", "stop-all"},
	}
	for _, args := range code2Cases {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}

	// Verify --parity --no-fibcpu on an existing regular file must exit 2.
	existing := filepath.Join(t.TempDir(), "sample.fibc")
	if err := os.WriteFile(existing, []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("create sample file: %v", err)
	}
	c, out, errStr := runBinary(t, "verify", "--parity", "--no-fibcpu", existing)
	if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
		t.Errorf("verify --parity --no-fibcpu got code=%d stdout=%q stderr=%q", c, out, errStr)
	}

	// FM-12: verify --parity on a FIBC v1 file whose header has n > 10^8 (e.g. 10^11) must exit 2 statically without streaming limbs.
	var hdr100G [24]byte
	copy(hdr100G[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr100G[4:8], 1)
	binary.LittleEndian.PutUint64(hdr100G[8:16], 100_000_000_000)
	binary.LittleEndian.PutUint64(hdr100G[16:24], 69_424_191_362)
	hdr100GPath := filepath.Join(t.TempDir(), "fib_100g_hdr.fibc")
	if err := os.WriteFile(hdr100GPath, hdr100G[:], 0o600); err != nil {
		t.Fatalf("create hdr100G file: %v", err)
	}
	c, out, errStr = runBinary(t, "verify", "--parity", hdr100GPath)
	if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
		t.Errorf("verify --parity n=10^11 header got code=%d stdout=%q stderr=%q, want code=2 empty stdout", c, out, errStr)
	}

	// J2 GPU auto resolves to cuda-ntt (works on T4/L4/G4 without --allow-slow-fp64, exits 4 at 0 CU when preflight/worker missing);
	// explicit --engine cuda-cufft on slow-FP64 GPUs MUST still reject in code 2 without --allow-slow-fp64 (0 CU).
	for _, acc := range []string{"T4", "L4", "G4"} {
		c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", acc, "--engine", "cuda-cufft", "10")
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
			t.Errorf("explicit cuda-cufft on %s got code=%d stdout=%q stderr=%q, want code=2", acc, c, out, errStr)
		}
		c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", acc, "--engine", "cuda-cufft", "--remote-build", "10")
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
			t.Errorf("explicit cuda-cufft --remote-build on %s got code=%d stdout=%q stderr=%q, want code=2", acc, c, out, errStr)
		}
		// Auto (cuda-ntt) --remote-build on T4/L4/G4 passes static parse and exits 4 at 0 CU preflight.
		c, out, errStr = runBinaryNoADC(t, "run", "--target", "colab", "--accelerator", acc, "--remote-build", "--no-fibcpu", "-q", "10")
		if c != 4 || out != "" || !strings.HasPrefix(errStr, "fibgpu: ") {
			t.Errorf("auto cuda-ntt --remote-build on %s got code=%d out=%q stderr=%q, want exit=4", acc, c, out, errStr)
		}
	}

	// J2 A100 auto resolves to cuda-ntt and passes static parse (exits 4 on missing worker / Colab preflight at 0 CU).
	c, out, errStr = runBinaryNoADC(t, "run", "--target", "colab", "--accelerator", "A100", "10")
	a100Lines := strings.Split(strings.TrimSuffix(errStr, "\n"), "\n")
	if c != 4 || out != "" || !strings.HasPrefix(a100Lines[len(a100Lines)-1], "fibgpu: ") {
		t.Errorf("GPU auto J2 on A100 got code=%d stdout=%q stderr=%q, want code=4", c, out, errStr)
	}

	// FM-25: --remote-build on A100 (run and bench) passes static parse without requiring local build/fib_cuda and exits 4 at 0 CU when preflight fails.
	for _, args := range [][]string{
		{"run", "--target", "colab", "--accelerator", "A100", "--remote-build", "--no-fibcpu", "10"},
		{"bench", "--target", "colab", "--accelerator", "A100", "--remote-build", "--no-fibcpu", "10"},
	} {
		c, out, errStr = runBinaryNoADC(t, args...)
		rbLines := strings.Split(strings.TrimSuffix(errStr, "\n"), "\n")
		if c != 4 || out != "" || !strings.HasPrefix(rbLines[len(rbLines)-1], "fibgpu: ") {
			t.Errorf("%v got code=%d out=%q stderr=%q, want exit=4 empty stdout", args, c, out, errStr)
		}
	}

	// L4 --high-mem warning behavior with and without -q (both auto cuda-ntt and explicit cuda-cufft --allow-slow-fp64).
	c, out, errStr = runBinaryNoADC(t, "run", "--target", "colab", "--accelerator", "L4", "--high-mem", "10")
	if c != 4 || out != "" || !strings.Contains(errStr, "[fibgpu] warning:") {
		t.Errorf("L4 --high-mem auto got code=%d stdout=%q stderr=%q, want code=4 with warning", c, out, errStr)
	}
	c, out, errStr = runBinaryNoADC(t, "run", "--target", "colab", "--accelerator", "L4", "--engine", "cuda-cufft", "--high-mem", "--allow-slow-fp64", "--remote-build", "-q", "10")
	if c != 4 || out != "" || strings.Contains(errStr, "[fibgpu] warning:") {
		t.Errorf("L4 --high-mem cuda-cufft --allow-slow-fp64 --remote-build -q got code=%d stdout=%q stderr=%q, want code=4 without warning", c, out, errStr)
	}

	// Local --engine cuda-cufft and --engine cuda-ntt exit cleanly with code 4 on no-GPU host or missing build/fib_cuda.
	// Mask CUDA devices explicitly via CUDA_VISIBLE_DEVICES="" so this contract stays deterministic on GPU hosts too.
	noGPUEnv := envWithEmptyCUDA()
	for _, eng := range []string{"cuda-cufft", "cuda-ntt"} {
		c, out, errStr = runBinaryWithEnv(t, noGPUEnv, "run", "--target", "local", "--engine", eng, "--no-fibcpu", "10")
		errLines := strings.Split(strings.TrimSuffix(errStr, "\n"), "\n")
		if c != 4 || out != "" || !strings.HasPrefix(errLines[len(errLines)-1], "fibgpu: ") {
			t.Errorf("local %s without GPU got code=%d stdout=%q stderr=%q, want code=4 empty stdout", eng, c, out, errStr)
		}
	}
}

func envWithEmptyCUDA() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || strings.EqualFold(k, "CUDA_VISIBLE_DEVICES") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "CUDA_VISIBLE_DEVICES=")
}

func TestClosedStderrBehaviorContract(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		cmd := exec.CommandContext(t.Context(), compiledBinary, "--version")
		cmd.Stderr = nil
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibgpu ") {
			t.Fatalf("closed stderr --version failed on windows: %v out=%q", err, string(out))
		}
		return
	}

	cmd := exec.CommandContext(t.Context(), "sh", "-c", `"$1" --version 2>&-`, "sh", compiledBinary)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("2>&- --version failed: %v", err)
	}
	if !strings.HasPrefix(string(out), "fibgpu ") || strings.Contains(string(out), "\r") {
		t.Errorf("unexpected 2>&- --version stdout: %q", string(out))
	}

	cmdErr := exec.CommandContext(t.Context(), "sh", "-c", `"$1" run -1 2>&-`, "sh", compiledBinary)
	outErr, runErr := cmdErr.Output()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 2 || len(outErr) != 0 {
		t.Errorf("2>&- run -1 got err=%v out=%q, want exit=2 empty stdout", runErr, string(outErr))
	}
}

func TestVerifyGoldenZstdParityAndCorruptionContract(t *testing.T) {
	t.Parallel()

	rawVectors, err := os.ReadFile("vectors.json")
	if err != nil {
		t.Fatalf("read vectors.json: %v", err)
	}
	var vectors []struct {
		File     string `json:"file"`
		N        uint64 `json:"n"`
		Bitlen   uint64 `json:"bitlen"`
		NumLimbs uint64 `json:"num_limbs"`
		SHA256   string `json:"sha256"`
		Sci      string `json:"sci"`
	}
	if uErr := json.Unmarshal(rawVectors, &vectors); uErr != nil {
		t.Fatalf("unmarshal vectors.json: %v", uErr)
	}
	if len(vectors) != 6 {
		t.Fatalf("expected 6 vectors, got %d", len(vectors))
	}

	for _, vec := range vectors {
		code, stdout, stderr := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", vec.File)
		if code != 0 || stderr != "" {
			t.Fatalf("verify %s got code=%d stderr=%q", vec.File, code, stderr)
		}
		var got map[string]any
		if jErr := json.Unmarshal([]byte(stdout), &got); jErr != nil {
			t.Fatalf("verify %s invalid JSON %q: %v", vec.File, stdout, jErr)
		}
		if got["schema_version"] != float64(2) || got["verified"] != true ||
			got["sha256"] != vec.SHA256 || got["sci"] != vec.Sci ||
			got["challenge_primes_count"] != float64(8) ||
			got["fibcpu_cross_check"] != nil || got["parity_ok"] != nil {
			t.Errorf("verify %s JSON mismatch: %v", vec.File, got)
		}
	}

	// Bit-flipped copy (both top limb bitlen mismatch and low limb residue mismatch) must exit 3 with empty stdout.
	raw94, err := os.ReadFile("fib_94.fibc")
	if err != nil {
		t.Fatalf("read fib_94.fibc: %v", err)
	}
	flipped := append([]byte(nil), raw94...)
	flipped[len(flipped)-1] ^= 0x80
	corruptPath := filepath.Join(t.TempDir(), "corrupt_94.fibc")
	if wErr := os.WriteFile(corruptPath, flipped, 0o600); wErr != nil {
		t.Fatalf("write corrupt file: %v", wErr)
	}
	cCode, cOut, cErr := runBinary(t, "verify", "--no-fibcpu", corruptPath)
	cLines := strings.Split(strings.TrimSuffix(cErr, "\n"), "\n")
	if cCode != 3 || cOut != "" || !strings.HasPrefix(cLines[len(cLines)-1], "fibgpu: ") {
		t.Errorf("corrupt fib_94 got code=%d out=%q err=%q, want code=3 empty stdout", cCode, cOut, cErr)
	}

	lowFlipped := append([]byte(nil), raw94...)
	lowFlipped[24] ^= 0x01
	lowCorruptPath := filepath.Join(t.TempDir(), "corrupt_94_low.fibc")
	if wErr := os.WriteFile(lowCorruptPath, lowFlipped, 0o600); wErr != nil {
		t.Fatalf("write low corrupt file: %v", wErr)
	}
	lCode, lOut, lErr := runBinary(t, "verify", "--no-fibcpu", "-q", lowCorruptPath)
	if lCode != 3 || lOut != "" || !strings.HasPrefix(lErr, "fibgpu: ") {
		t.Errorf("low-limb corrupt fib_94 -q got code=%d out=%q err=%q, want code=3 empty stdout", lCode, lOut, lErr)
	}

	// Zstd-wrapped verification + truncated zstd rejection when zstd binary exists.
	if _, lpErr := exec.LookPath("zstd"); lpErr == nil {
		zstdCmd := exec.CommandContext(t.Context(), "zstd", "-c", "fib_10.fibc")
		compressed, zErr := zstdCmd.Output()
		if zErr != nil {
			t.Fatalf("zstd -c fib_10.fibc: %v", zErr)
		}
		zstDir := t.TempDir()
		zstPath := filepath.Join(zstDir, "fib_10.fibc.zst")
		if wErr := os.WriteFile(zstPath, compressed, 0o600); wErr != nil {
			t.Fatalf("write zstPath: %v", wErr)
		}
		zCode, zOut, zStdErr := runBinary(t, "verify", "--no-fibcpu", "-q", zstPath)
		if zCode != 0 || zStdErr != "" || !strings.Contains(zOut, "sha256=f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b\n") {
			t.Errorf("verify zst got code=%d out=%q err=%q", zCode, zOut, zStdErr)
		}

		truncPath := filepath.Join(zstDir, "trunc.fibc.zst")
		if wErr := os.WriteFile(truncPath, compressed[:len(compressed)-3], 0o600); wErr != nil {
			t.Fatalf("write truncPath: %v", wErr)
		}
		tCode, tOut, _ := runBinary(t, "verify", "--no-fibcpu", truncPath)
		if tCode != 3 || tOut != "" {
			t.Errorf("verify truncated zst got code=%d out=%q, want 3 empty stdout", tCode, tOut)
		}
	}

	// Live FibCPU parity verification via read-only temp build of ../FibCPU/cmd/fibcalc.
	fibCPUDir, absErr := filepath.Abs(filepath.Join("..", "..", "FibCPU"))
	if absErr == nil {
		if _, stErr := os.Stat(filepath.Join(fibCPUDir, "go.mod")); stErr == nil {
			tmpFibcalc := filepath.Join(t.TempDir(), "fibcalc")
			if runtime.GOOS == "windows" {
				tmpFibcalc += ".exe"
			}
			bCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibCPUDir, "-o", tmpFibcalc, "./cmd/fibcalc")
			if bOut, bErr := bCmd.CombinedOutput(); bErr != nil {
				t.Fatalf("build read-only fibcalc: %v\n%s", bErr, string(bOut))
			}
			pCode, pOut, pErr := runBinary(t, "verify", "--parity", "--fibcpu-bin", tmpFibcalc, "--json", "-q", "fib_94.fibc")
			if pCode != 0 || pErr != "" {
				t.Fatalf("verify --parity fib_94 got code=%d out=%q err=%q", pCode, pOut, pErr)
			}
			var decoded map[string]any
			if jErr := json.Unmarshal([]byte(pOut), &decoded); jErr != nil {
				t.Fatalf("invalid parity JSON %q: %v", pOut, jErr)
			}
			if decoded["parity_ok"] != true || decoded["fibcpu_cross_check"] != true {
				t.Errorf("expected parity_ok=true and fibcpu_cross_check=true, got %v", decoded)
			}
		}
	}
}

func TestColabSubcommandContract(t *testing.T) {
	t.Parallel()

	// Non-TTY colab stop-all without --yes must exit 2 with empty stdout even with --json.
	for _, args := range [][]string{
		{"colab", "stop-all"},
		{"colab", "stop-all", "--json"},
	} {
		code, stdout, stderr := runBinary(t, args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibgpu: ") {
			t.Errorf("%v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, code, stdout, stderr)
		}
	}

	// Zero-CU colab doctor --json emits structured 6-check report on exit 0 or 4.
	code, stdout, stderr := runBinary(t, "colab", "doctor", "--json", "-q")
	if code != 0 && code != 4 {
		t.Fatalf("colab doctor --json -q exit = %d (want 0 or 4), stderr=%q", code, stderr)
	}
	var doc struct {
		SchemaVersion int    `json:"schema_version"`
		Action        string `json:"action"`
		Checks        []struct {
			ID     string `json:"id"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("colab doctor invalid JSON %q: %v", stdout, err)
	}
	if doc.SchemaVersion != 2 || doc.Action != "doctor" || len(doc.Checks) != 6 {
		t.Fatalf("unexpected colab doctor payload: %+v", doc)
	}
	wantIDs := []string{"wsl", "colab_cli", "ssh_key", "adc_scopes", "sessions_usage", "wsl_build_tools"}
	for i, wantID := range wantIDs {
		if doc.Checks[i].ID != wantID {
			t.Errorf("check[%d].ID = %q, want %q", i, doc.Checks[i].ID, wantID)
		}
	}
	if code == 4 && !strings.HasPrefix(stderr, "fibgpu: ") {
		t.Errorf("colab doctor exit 4 stderr = %q, want fibgpu: prefix", stderr)
	}
	if code == 0 && stderr != "" {
		t.Errorf("colab doctor exit 0 -q stderr = %q, want empty", stderr)
	}

	// With --check-mcp, 7th check id must be colab-mcp.
	mCode, mOut, mErr := runBinary(t, "colab", "doctor", "--check-mcp", "--json", "-q")
	if mCode != 0 && mCode != 4 {
		t.Fatalf("colab doctor --check-mcp exit = %d, stderr=%q", mCode, mErr)
	}
	var mDoc struct {
		Checks []struct {
			ID string `json:"id"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(mOut), &mDoc); err != nil {
		t.Fatalf("colab doctor --check-mcp invalid JSON: %v", err)
	}
	if len(mDoc.Checks) != 7 || mDoc.Checks[6].ID != "colab-mcp" {
		t.Fatalf("expected 7 checks ending in colab-mcp, got %+v", mDoc.Checks)
	}
}

func TestLocalCPUFlintAndExportsContract(t *testing.T) {
	t.Parallel()

	flintName := "fib_flint"
	if runtime.GOOS == "windows" {
		flintName += ".exe"
	}
	flintBin := filepath.Join(filepath.Dir(compiledBinary), flintName)
	if info, err := os.Stat(flintBin); err != nil || info.IsDir() {
		t.Skip("build/fib_flint not built yet; exercised by make check-wsl")
	}

	fibCPUDir, absErr := filepath.Abs(filepath.Join("..", "..", "FibCPU"))
	if absErr != nil {
		t.Fatalf("resolve FibCPU dir: %v", absErr)
	}
	if _, stErr := os.Stat(filepath.Join(fibCPUDir, "go.mod")); stErr != nil {
		t.Skip("neighbor ../FibCPU unavailable")
	}
	tmpFibcalc := filepath.Join(t.TempDir(), "fibcalc")
	if runtime.GOOS == "windows" {
		tmpFibcalc += ".exe"
	}
	bCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibCPUDir, "-o", tmpFibcalc, "./cmd/fibcalc")
	if bOut, bErr := bCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build read-only fibcalc: %v\n%s", bErr, string(bOut))
	}

	// FM-17: local cpu-flint run across boundary values.
	for _, nArg := range []string{"0", "1", "2", "10", "93", "94", "1000"} {
		code, stdout, stderr := runBinary(t, "run", "--target", "local", "--engine", "cpu-flint", "--fibcpu-bin", tmpFibcalc, "--json", "-q", nArg)
		if code != 0 || stderr != "" {
			t.Fatalf("run n=%s got code=%d stderr=%q", nArg, code, stderr)
		}
		var got map[string]any
		if jErr := json.Unmarshal([]byte(stdout), &got); jErr != nil {
			t.Fatalf("run n=%s invalid JSON %q: %v", nArg, stdout, jErr)
		}
		if got["schema_version"] != float64(2) || got["verified"] != true ||
			got["cassini_ok"] != true || got["doubling_ok"] != true ||
			got["fibcpu_cross_check"] != true || got["challenge_primes_count"] != float64(8) ||
			got["cu_delta"] != float64(0) || got["accelerator"] != "local" || got["max_roe"] != nil {
			t.Errorf("run n=%s JSON mismatch: %v", nArg, got)
		}
	}

	// FM-18: --export-bin --zstd + verify --parity + fibcalc binary FIBC v1 parity.
	expDir := t.TempDir()
	outZst := filepath.Join(expDir, "fib_1000.fibc.zst")
	outRaw := filepath.Join(expDir, "fib_1000.fibc")
	rCode, _, rErr := runBinary(t, "run", "--target", "local", "--engine", "cpu-flint",
		"--fibcpu-bin", tmpFibcalc, "--export-bin", outZst, "--zstd", "-q", "1000")
	if rCode != 0 || rErr != "" {
		t.Fatalf("run export zstd n=1000 got code=%d stderr=%q", rCode, rErr)
	}
	vCode, vOut, vErr := runBinary(t, "verify", "--parity", "--fibcpu-bin", tmpFibcalc, "--json", "-q", outZst)
	if vCode != 0 || vErr != "" {
		t.Fatalf("verify --parity zst got code=%d err=%q", vCode, vErr)
	}
	var vJSON map[string]any
	if jErr := json.Unmarshal([]byte(vOut), &vJSON); jErr != nil || vJSON["parity_ok"] != true {
		t.Fatalf("verify --parity JSON mismatch: %q (%v)", vOut, jErr)
	}
	r2Code, _, r2Err := runBinary(t, "run", "--target", "local", "--engine", "cpu-flint",
		"--fibcpu-bin", tmpFibcalc, "--export-bin", outRaw, "-q", "1000")
	if r2Code != 0 || r2Err != "" {
		t.Fatalf("run export raw n=1000 got code=%d stderr=%q", r2Code, r2Err)
	}
	wantBin, fErr := exec.CommandContext(t.Context(), tmpFibcalc, "-n", "1000", "-algo", "fast", "-format", "bin", "-q").Output()
	if fErr != nil {
		t.Fatalf("fibcalc bin failed: %v", fErr)
	}
	gotBin, dErr := os.ReadFile(outRaw)
	if dErr != nil || !bytes.Equal(gotBin, wantBin) {
		t.Errorf("export-bin parity mismatch vs fibcalc (err=%v, got=%dB, want=%dB)", dErr, len(gotBin), len(wantBin))
	}

	// List subcommand contracts: range none/sci/bin+export-bin and arbitrary list.
	listBin := filepath.Join(expDir, "list_0_10.fibc")
	lCode, lOut, lErr := runBinary(t, "list", "--engine", "cpu-flint", "--format", "bin", "--export-bin", listBin, "--json", "-q", "0..10")
	if lCode != 0 || lErr != "" {
		t.Fatalf("list 0..10 --export-bin got code=%d stderr=%q", lCode, lErr)
	}
	var listJSON map[string]any
	if jErr := json.Unmarshal([]byte(lOut), &listJSON); jErr != nil ||
		listJSON["schema_version"] != float64(2) || listJSON["count"] != float64(11) ||
		listJSON["last_n"] != float64(10) || listJSON["last_sci"] != "5.500000e+01" {
		t.Fatalf("list 0..10 JSON mismatch: %q (%v)", lOut, jErr)
	}
	if rawListBin, rErr := os.ReadFile(listBin); rErr != nil || !bytes.HasPrefix(rawListBin, []byte("FIBC")) {
		t.Errorf("list --export-bin did not produce valid FIBC stream (err=%v)", rErr)
	}

	lsCode, lsOut, lsErr := runBinary(t, "list", "--engine", "cpu-flint", "--sci", "--precision", "4", "-q", "0,1,10,94")
	if lsCode != 0 || lsErr != "" || lsOut != "0\n1.000e+00\n5.500e+01\n1.974e+19\n" {
		t.Errorf("list 0,1,10,94 --sci --precision 4 got code=%d out=%q err=%q", lsCode, lsOut, lsErr)
	}

	// FM-19: fib_flint --decompress-zstd (valid vs truncated) and RAM pre-allocation guard.
	zstRaw, err := os.ReadFile(outZst)
	if err != nil {
		t.Fatalf("read outZst: %v", err)
	}
	decCmd := exec.CommandContext(t.Context(), flintBin, "--decompress-zstd")
	decCmd.Stdin = bytes.NewReader(zstRaw)
	decBytes, decErr := decCmd.Output()
	if decErr != nil || !bytes.HasPrefix(decBytes, []byte("FIBC")) {
		t.Fatalf("fib_flint --decompress-zstd failed: %v", decErr)
	}
	truncCmd := exec.CommandContext(t.Context(), flintBin, "--decompress-zstd")
	truncCmd.Stdin = bytes.NewReader(zstRaw[:len(zstRaw)-4])
	truncErr := truncCmd.Run()
	var truncExit *exec.ExitError
	if !errors.As(truncErr, &truncExit) || truncExit.ExitCode() != 3 {
		t.Errorf("truncated --decompress-zstd got err=%v, want exit 3", truncErr)
	}

	ramCmd := exec.CommandContext(t.Context(), compiledBinary, "run", "--target", "local", "--engine", "cpu-flint", "--no-fibcpu", "-q", "200000000000")
	ramCmd.Env = append(os.Environ(), "FIBGPU_TEST_MEM_AVAIL_BYTES=100000000000")
	var ramOut, ramErr bytes.Buffer
	ramCmd.Stdout = &ramOut
	ramCmd.Stderr = &ramErr
	ramRunErr := ramCmd.Run()
	var ramExit *exec.ExitError
	if !errors.As(ramRunErr, &ramExit) || ramExit.ExitCode() != 4 || ramOut.Len() != 0 || !strings.HasPrefix(ramErr.String(), "fibgpu: ") {
		t.Errorf("RAM guard got err=%v out=%q stderr=%q, want exit 4 empty stdout", ramRunErr, ramOut.String(), ramErr.String())
	}

	// FM-20: fib_flint rejects composite CHALLENGE in exit 2 without creating export file.
	badExport := filepath.Join(expDir, "should_not_exist.fibc")
	badChalCmd := exec.CommandContext(t.Context(), flintBin, "--n", "10", "--export-bin", badExport)
	badChalCmd.Stdin = strings.NewReader(
		`{"type":"CHALLENGE","protocol_version":2,"primes":["5764607523034234889","6123456789012345773","6891234567890123467","7234567890123456823","7789012345678901279","8123456789012345743","8567890123456789067","9123456789012345697"]}` + "\n",
	)
	badChalErr := badChalCmd.Run()
	var badChalExit *exec.ExitError
	if !errors.As(badChalErr, &badChalExit) || badChalExit.ExitCode() != 2 {
		t.Errorf("composite CHALLENGE got err=%v, want exit 2", badChalErr)
	}
	if _, stErr := os.Stat(badExport); !errors.Is(stErr, os.ErrNotExist) {
		t.Errorf("composite CHALLENGE created export file %s", badExport)
	}
}

func TestLocalBenchContract(t *testing.T) {
	t.Parallel()

	flintName := "fib_flint"
	if runtime.GOOS == "windows" {
		flintName += ".exe"
	}
	flintBin := filepath.Join(filepath.Dir(compiledBinary), flintName)
	if info, err := os.Stat(flintBin); err != nil || info.IsDir() {
		t.Skip("build/fib_flint not built yet; exercised by make check-wsl")
	}

	fibCPUDir, absErr := filepath.Abs(filepath.Join("..", "..", "FibCPU"))
	if absErr != nil {
		t.Fatalf("resolve FibCPU dir: %v", absErr)
	}
	if _, stErr := os.Stat(filepath.Join(fibCPUDir, "go.mod")); stErr != nil {
		t.Skip("neighbor ../FibCPU unavailable")
	}
	tmpFibcalc := filepath.Join(t.TempDir(), "fibcalc")
	if runtime.GOOS == "windows" {
		tmpFibcalc += ".exe"
	}
	bCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibCPUDir, "-o", tmpFibcalc, "./cmd/fibcalc")
	if bOut, bErr := bCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build read-only fibcalc: %v\n%s", bErr, string(bOut))
	}

	outDir := t.TempDir()
	outJSON := filepath.Join(outDir, "bench-local.json")
	code, stdout, stderr := runBinary(
		t,
		"bench",
		"--target", "local",
		"--warmup", "1",
		"--runs", "3",
		"--fibcpu-bin", tmpFibcalc,
		"--json",
		"--out", outJSON,
		"-q",
		"1000", "10000",
	)
	if code != 0 || stderr != "" {
		t.Fatalf("bench local JSON got code=%d stderr=%q", code, stderr)
	}

	var decoded struct {
		SchemaVersion int      `json:"schema_version"`
		Engine        string   `json:"engine"`
		Target        string   `json:"target"`
		Accelerator   string   `json:"accelerator"`
		Warmup        int      `json:"warmup"`
		Runs          int      `json:"runs"`
		CUBefore      *float64 `json:"cu_before"`
		CUAfter       *float64 `json:"cu_after"`
		CUDelta       float64  `json:"cu_delta"`
		Results       []struct {
			N         uint64 `json:"n"`
			Verified  bool   `json:"verified"`
			ComputeMS struct {
				Min    float64 `json:"min"`
				Median float64 `json:"median"`
				P95    float64 `json:"p95"`
				Max    float64 `json:"max"`
			} `json:"compute_ms"`
			WallMS struct {
				Min    float64 `json:"min"`
				Median float64 `json:"median"`
				P95    float64 `json:"p95"`
				Max    float64 `json:"max"`
			} `json:"wall_ms"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("bench local invalid JSON %q: %v", stdout, err)
	}
	if decoded.SchemaVersion != 2 || decoded.Engine != "cpu-flint" || decoded.Target != "local" ||
		decoded.Accelerator != "local" || decoded.Warmup != 1 || decoded.Runs != 3 ||
		decoded.CUBefore != nil || decoded.CUAfter != nil || decoded.CUDelta != 0 ||
		len(decoded.Results) != 2 {
		t.Fatalf("unexpected bench JSON payload: %+v", decoded)
	}
	for i, wantN := range []uint64{1000, 10000} {
		r := decoded.Results[i]
		if r.N != wantN || !r.Verified ||
			r.ComputeMS.Min > r.ComputeMS.Median || r.ComputeMS.Median > r.ComputeMS.P95 || r.ComputeMS.P95 > r.ComputeMS.Max ||
			r.WallMS.Min > r.WallMS.Median || r.WallMS.Median > r.WallMS.P95 || r.WallMS.P95 > r.WallMS.Max {
			t.Errorf("bench result[%d] invalid: %+v", i, r)
		}
	}

	rawOutJSON, err := os.ReadFile(outJSON)
	if err != nil || !strings.Contains(string(rawOutJSON), `"schema_version":2`) {
		t.Errorf("expected valid JSON in --out file %s (err=%v)", outJSON, err)
	}

	// Default --out audit text table without --json.
	outText := filepath.Join(outDir, "bench-local.txt")
	tCode, tOut, tErr := runBinary(
		t,
		"bench",
		"--target", "local",
		"--warmup", "0",
		"--runs", "2",
		"--fibcpu-bin", tmpFibcalc,
		"--out", outText,
		"-q",
		"1000",
	)
	if tCode != 0 || tErr != "" || !strings.Contains(tOut, "accelerator=local\n") || !strings.Contains(tOut, "n=1000 verified=true ") {
		t.Fatalf("bench local human got code=%d out=%q err=%q", tCode, tOut, tErr)
	}
	rawText, err := os.ReadFile(outText)
	if err != nil || !strings.Contains(string(rawText), "# FibGPU benchmark audit report\n") || strings.Contains(string(rawText), "\r") {
		t.Errorf("unexpected audit text file %s (err=%v): %q", outText, err, string(rawText))
	}
}
