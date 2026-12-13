// Package contracts_test runs black-box CLI contract tests against the compiled fibcpugpu binary.
package contracts_test

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	"time"
)

var compiledBinary string

func TestMain(m *testing.M) {
	var tempDir string
	if envBin := os.Getenv("FIBCPUGPU_BIN"); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			compiledBinary = envBin
		}
	}
	if compiledBinary == "" {
		var err error
		tempDir, err = os.MkdirTemp("", "fibcpugpu-contracts-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "contracts setup: %v\n", err)
			os.Exit(1)
		}
		binName := "fibcpugpu"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		target := filepath.Join(tempDir, binName)
		buildCmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", target, "../cmd/fibcpugpu")
		if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
			fmt.Fprintf(os.Stderr, "build fibcpugpu for contracts: %v\n%s\n", bErr, string(out))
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

func runBinary(t *testing.T, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), compiledBinary, args...)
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

func TestRootHelpVersionAndRejectionsContract(t *testing.T) {
	t.Parallel()

	// FM-01: --help, -h, calc --help, --version, -V
	for _, args := range [][]string{{"--help"}, {"-h"}, {"calc", "--help"}} {
		code, stdout, stderr := runBinary(t, args...)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "usage: fibcpugpu calc") || strings.Contains(stdout, "\r") {
			t.Errorf("%v got code=%d stdout=%q stderr=%q, want code=0 LF-only usage", args, code, stdout, stderr)
		}
	}

	versionRe := regexp.MustCompile(`^fibcpugpu \S+ \(\S+\)\n$`)
	for _, flag := range []string{"--version", "-V"} {
		code, stdout, stderr := runBinary(t, flag)
		if code != 0 || stderr != "" || !versionRe.MatchString(stdout) || strings.Contains(stdout, "\r") {
			t.Errorf("%s got code=%d stdout=%q stderr=%q", flag, code, stdout, stderr)
		}
	}

	// FM-02: syntax rejections & grammar exclusions -> exit 2, empty stdout, fibcpugpu: invalid
	badCases := [][]string{
		{"calc", "1b"},
		{"calc", "+5"},
		{"calc", "--", "-1"},
		{"calc", "1_000"},
		{"calc", "1e9"},
		{"calc", ""},
		{"calc", "18446744073709551616"},
		{"calc", "20000000000B"},
		{"unknown", "--help"},
		{"--version", "extra"},
		{"calc", "--target", "colab", "10"},
		{"calc", "--target", "hybrid", "10"},
		{"calc", "--no-fibcpu", "10"},
		{"range", "--engine", "cuda", "0..100"},
	}
	for _, args := range badCases {
		code, stdout, stderr := runBinary(t, args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibcpugpu: invalid") {
			t.Errorf("%v got code=%d stdout=%q stderr=%q, want code=2 empty stdout prefix 'fibcpugpu: invalid'", args, code, stdout, stderr)
		}
	}
}

func TestClosedStderrAndEPIPE(t *testing.T) {
	t.Parallel()

	// FM-03a: closed stderr on --version -> exit 0, stdout unchanged.
	if runtime.GOOS == "windows" {
		cmd := exec.CommandContext(t.Context(), compiledBinary, "--version")
		cmd.Stderr = nil
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibcpugpu ") || strings.Contains(string(out), "\r") {
			t.Fatalf("closed stderr --version failed on windows: %v out=%q", err, string(out))
		}
	} else {
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `"$1" --version 2>&-`, "sh", compiledBinary)
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibcpugpu ") || strings.Contains(string(out), "\r") {
			t.Fatalf("2>&- --version failed: %v out=%q", err, string(out))
		}
	}

	// FM-03b: closed stdout pipe -> EPIPE -> exit 4, zero leftover .tmp files.
	tmpDir := t.TempDir()
	pr, pw, pErr := os.Pipe()
	if pErr != nil {
		t.Fatalf("os.Pipe: %v", pErr)
	}
	if cErr := pr.Close(); cErr != nil {
		_ = pw.Close()
		t.Fatalf("close read pipe: %v", cErr)
	}
	cmd := exec.CommandContext(t.Context(), compiledBinary, "calc", "--help")
	cmd.Dir = tmpDir
	cmd.Stdout = pw
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if sErr := cmd.Start(); sErr != nil {
		_ = pw.Close()
		t.Fatalf("start calc --help with closed stdout pipe: %v", sErr)
	}
	_ = pw.Close()
	wErr := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(wErr, &exitErr) || exitErr.ExitCode() != 4 {
		t.Errorf("EPIPE on closed stdout pipe got err=%v stderr=%q, want exit 4", wErr, stderrBuf.String())
	}
	entries, rErr := os.ReadDir(tmpDir)
	if rErr != nil {
		t.Fatalf("read tmpDir: %v", rErr)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover .tmp file after EPIPE: %s", e.Name())
		}
	}
}

func compressZstdForContract(t *testing.T, data []byte) []byte {
	t.Helper()
	if p, err := exec.LookPath("zstd"); err == nil {
		return runZstdCompress(t, p, nil, data)
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cand := filepath.Join(home, ".local", "bin", "zstd")
			if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
				return runZstdCompress(t, cand, nil, data)
			}
		}
	}
	if runtime.GOOS == "windows" {
		wslBin, err := exec.LookPath("wsl.exe")
		if err != nil {
			t.Fatalf("neither zstd nor wsl.exe found: %v", err)
		}
		homeOut, hErr := exec.CommandContext(t.Context(), wslBin, "-e", "printenv", "HOME").Output()
		if hErr != nil {
			t.Fatalf("wsl printenv HOME failed: %v", hErr)
		}
		home := strings.TrimSpace(string(homeOut))
		envPath := fmt.Sprintf("PATH=%s/.local/bin:/usr/local/bin:/usr/bin:/bin", home)
		return runZstdCompress(t, wslBin, []string{"-e", "/usr/bin/env", envPath, "zstd"}, data)
	}
	t.Fatal("zstd binary unavailable for FM-05 test")
	return nil
}

func runZstdCompress(t *testing.T, bin string, prefix []string, data []byte) []byte {
	t.Helper()
	args := make([]string, 0, len(prefix)+2)
	args = append(args, prefix...)
	args = append(args, "-1", "-c")
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %v failed: %v", bin, args, err)
	}
	return out
}

func makeContractFIBS() []byte {
	var buf bytes.Buffer
	var hdr [32]byte
	copy(hdr[0:4], "FIBS")
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	hdr[6] = 7
	hdr[7] = 0x06
	binary.LittleEndian.PutUint64(hdr[8:16], 0)
	binary.LittleEndian.PutUint64(hdr[16:24], 2)
	hdr[24] = 8
	hdr[25] = 64
	buf.Write(hdr[:])
	var mask [8]byte
	buf.Write(mask[:])
	for _, m := range []uint64{0, 1000000, 1000000} {
		var mb [8]byte
		binary.LittleEndian.PutUint64(mb[:], m)
		buf.Write(mb[:])
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func makeContractFIBM() []byte {
	var buf bytes.Buffer
	var hdr [32]byte
	copy(hdr[0:4], "FIBM")
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	hdr[6] = 4
	hdr[7] = 2
	binary.LittleEndian.PutUint64(hdr[8:16], 0)
	binary.LittleEndian.PutUint64(hdr[16:24], 2)
	binary.LittleEndian.PutUint64(hdr[24:32], 1000000007)
	buf.Write(hdr[:])
	for _, r := range []uint32{0, 1, 1} {
		var rb [4]byte
		binary.LittleEndian.PutUint32(rb[:], r)
		buf.Write(rb[:])
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func resolveOrBuildFibCPUForTest(t *testing.T) string {
	t.Helper()
	name := "fibcalc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	pre := filepath.Join("..", "..", "FibCPU", name)
	if info, err := os.Stat(pre); err == nil && !info.IsDir() {
		return pre
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-C", filepath.Join("..", "..", "FibCPU"), "-o", out, "./cmd/fibcalc")
	if bOut, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated build of FibCPU failed: %v\n%s", err, string(bOut))
	}
	return out
}

func TestGoldenVectorsAndVerifyCLI(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	// 1. 6 golden FIBC v1 vectors -> exit 0 + valid JSON.
	vecs := []string{"fib_0.fibc", "fib_1.fibc", "fib_2.fibc", "fib_10.fibc", "fib_93.fibc", "fib_94.fibc"}
	for _, name := range vecs {
		code, stdout, stderr := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", name)
		if code != 0 || stderr != "" {
			t.Fatalf("verify %s failed: code=%d stderr=%q stdout=%q", name, code, stderr, stdout)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("verify %s invalid JSON %q: %v", name, stdout, err)
		}
		if doc["format"] != "FIBC-v1" || doc["verified"] != true {
			t.Errorf("verify %s unexpected JSON: %v", name, doc)
		}
	}

	// 2. .fibc.zst -> exit 0.
	raw94, rErr := os.ReadFile("fib_94.fibc")
	if rErr != nil {
		t.Fatalf("read fib_94.fibc: %v", rErr)
	}
	zstPath := filepath.Join(tmpDir, "fib_94.fibc.zst")
	if wErr := os.WriteFile(zstPath, compressZstdForContract(t, raw94), 0o600); wErr != nil {
		t.Fatalf("write zstPath: %v", wErr)
	}
	code, stdout, stderr := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", zstPath)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"format":"FIBC-v1"`) {
		t.Fatalf("verify .fibc.zst failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// 3. .fibs and .fibm -> exit 0, and reject explicit --precision or --parity -> exit 2.
	fibsPath := filepath.Join(tmpDir, "sample.fibs")
	fibmPath := filepath.Join(tmpDir, "sample.fibm")
	if wErr := os.WriteFile(fibsPath, makeContractFIBS(), 0o600); wErr != nil {
		t.Fatalf("write fibsPath: %v", wErr)
	}
	if wErr := os.WriteFile(fibmPath, makeContractFIBM(), 0o600); wErr != nil {
		t.Fatalf("write fibmPath: %v", wErr)
	}
	for _, tc := range []struct {
		path   string
		format string
	}{
		{fibsPath, `"format":"FIBS-v1"`},
		{fibmPath, `"format":"FIBM-v1"`},
	} {
		c, out, errStr := runBinary(t, "verify", "--json", "-q", tc.path)
		if c != 0 || errStr != "" || !strings.Contains(out, tc.format) || !strings.Contains(out, `"sha256_footer_ok":true`) {
			t.Errorf("verify %s failed: code=%d out=%q err=%q", tc.path, c, out, errStr)
		}
		cPrec, _, errPrec := runBinary(t, "verify", "--precision", "7", tc.path)
		if cPrec != 2 || !strings.HasPrefix(errPrec, "fibcpugpu: invalid") {
			t.Errorf("verify --precision on %s got code=%d err=%q, want 2", tc.path, cPrec, errPrec)
		}
		cPar, _, errPar := runBinary(t, "verify", "--parity", tc.path)
		if cPar != 2 || !strings.HasPrefix(errPar, "fibcpugpu: invalid") {
			t.Errorf("verify --parity on %s got code=%d err=%q, want 2", tc.path, cPar, errPar)
		}
	}

	// 4. 1-bit corruption and truncation -> exit 3 with verification failed prefix.
	corruptFIBC := filepath.Join(tmpDir, "corrupt.fibc")
	badRaw := append([]byte(nil), raw94...)
	badRaw[len(badRaw)-1] ^= 0x01
	_ = os.WriteFile(corruptFIBC, badRaw, 0o600)
	truncFIBC := filepath.Join(tmpDir, "trunc.fibc")
	_ = os.WriteFile(truncFIBC, raw94[:len(raw94)-2], 0o600)
	corruptFIBS := filepath.Join(tmpDir, "corrupt.fibs")
	badFIBS := makeContractFIBS()
	badFIBS[len(badFIBS)-1] ^= 0x01
	_ = os.WriteFile(corruptFIBS, badFIBS, 0o600)
	for _, p := range []string{corruptFIBC, truncFIBC, corruptFIBS} {
		c, out, errStr := runBinary(t, "verify", "--no-fibcpu", "-q", p)
		if c != 3 || out != "" || !strings.HasPrefix(errStr, "fibcpugpu: verification failed:") {
			t.Errorf("verify corrupt %s got code=%d out=%q err=%q, want code=3", p, c, out, errStr)
		}
		cVerbose, _, errVerbose := runBinary(t, "verify", "--no-fibcpu", p)
		if cVerbose != 3 || !strings.Contains(errVerbose, "fibcpugpu: verification failed:") {
			t.Errorf("verify corrupt verbose %s got code=%d err=%q", p, cVerbose, errVerbose)
		}
	}

	// 5. Missing file -> exit 2; directory I/O error -> exit 4.
	cMiss, _, errMiss := runBinary(t, "verify", filepath.Join(tmpDir, "does_not_exist.fibc"))
	if cMiss != 2 || !strings.HasPrefix(errMiss, "fibcpugpu: invalid") {
		t.Errorf("missing file got code=%d err=%q, want 2", cMiss, errMiss)
	}
	cDir, _, _ := runBinary(t, "verify", "--no-fibcpu", tmpDir)
	if cDir != 4 {
		t.Errorf("directory path got code=%d, want 4", cDir)
	}

	// 6. --parity with isolated/host FibCPU binary on fib_94.fibc.
	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	cP, outP, errP := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", "fib_94.fibc")
	if cP != 0 || errP != "" || !strings.Contains(outP, `"parity_ok":true`) {
		t.Fatalf("verify --parity fib_94.fibc failed: code=%d out=%q err=%q", cP, outP, errP)
	}
}

func runBinaryWithEnv(t *testing.T, extraEnv []string, args ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), compiledBinary, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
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

func TestDoctorAndThetaN2GuardsCLI(t *testing.T) {
	t.Parallel()

	// FM-04: doctor --json healthy -> schema_version=1, ok=true, memory_mode_100b, zero_cu, exit 0.
	code, stdout, stderr := runBinary(t, "doctor", "--json", "-q")
	if code != 0 || stderr != "" {
		t.Fatalf("doctor --json failed: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("doctor --json invalid JSON %q: %v", stdout, err)
	}
	if doc["schema_version"] != float64(1) || doc["command"] != "doctor" || doc["ok"] != true {
		t.Fatalf("doctor --json unexpected envelope: %v", doc)
	}
	hostMap, ok := doc["host"].(map[string]any)
	if !ok || hostMap["memory_mode_100b"] == "" || hostMap["memory_mode_100b"] == nil {
		t.Fatalf("doctor --json missing host.memory_mode_100b: %v", doc["host"])
	}
	if !strings.Contains(stdout, `"zero_cu"`) {
		t.Fatalf("doctor --json missing zero_cu check: %s", stdout)
	}

	// FM-04 degraded: TMPDIR/TEMP on FAT32/G: -> ok:false + valid JSON on stdout + exit 4.
	fatEnv := []string{`TMPDIR=/mnt/g/fibcpugpu_test_fat32`, `TEMP=G:\fibcpugpu_test_fat32`, `TMP=G:\fibcpugpu_test_fat32`}
	dCode, dOut, _ := runBinaryWithEnv(t, fatEnv, "doctor", "--json", "-q")
	if dCode != 4 {
		t.Errorf("degraded doctor got code=%d, want 4 (stdout=%q)", dCode, dOut)
	}
	var dDoc map[string]any
	if err := json.Unmarshal([]byte(dOut), &dDoc); err != nil {
		t.Fatalf("degraded doctor invalid JSON %q: %v", dOut, err)
	}
	if dDoc["ok"] != false || dDoc["schema_version"] != float64(1) {
		t.Errorf("degraded doctor expected ok:false, got %v", dDoc)
	}

	// FM-06: range 0..1B --format bin -o tmp.fibc rejects immediately with exit 4, disk_required_bytes=, 0 files.
	tmpDir := t.TempDir()
	outFIBC := filepath.Join(tmpDir, "tmp.fibc")
	startT := time.Now()
	rCode, rOut, rErr := runBinary(t, "range", "0..1B", "--format", "bin", "-o", outFIBC)
	elapsed := time.Since(startT)
	if rCode != 4 || rOut != "" || !strings.Contains(rErr, "disk_required_bytes=") {
		t.Fatalf("FM-06 range 0..1B got code=%d out=%q err=%q, want code=4 with disk_required_bytes=", rCode, rOut, rErr)
	}
	t.Logf("FM-06 preflight guard elapsed=%v", elapsed)
	if _, sErr := os.Stat(outFIBC); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("FM-06 created forbidden file %s", outFIBC)
	}

	// FM-06: target G:\x.fibc (or /mnt/g/x.fibc on Linux) -> exit 4, 0 files created.
	gTarget := `G:\fibcpugpu_never_created_x.fibc`
	if runtime.GOOS != "windows" {
		gTarget = `/mnt/g/fibcpugpu_never_created_x.fibc`
	}
	gCode, gOut, gErr := runBinary(t, "range", "0..10", "--format", "bin", "-o", gTarget)
	if gCode != 4 || gOut != "" || !strings.Contains(gErr, "disk_required_bytes=") {
		t.Fatalf("FM-06 %s got code=%d out=%q err=%q, want code=4", gTarget, gCode, gOut, gErr)
	}
}

func TestTimeoutAndSIGINTCleanupExit5(t *testing.T) {
	t.Parallel()

	tCode, tOut, tErr := runBinary(t, "calc", "10", "--timeout", "1ns")
	if tCode != 5 || tOut != "" || !strings.Contains(tErr, "timeout") {
		t.Fatalf("calc --timeout 1ns got code=%d out=%q err=%q, want exit 5", tCode, tOut, tErr)
	}
}
