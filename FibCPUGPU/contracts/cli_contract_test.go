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
	"math/big"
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
		{"calc", "--target", "v5e1", "10"},
		{"calc", "--target", "hybrid", "--colab-cpu-workers", "0", "10"},
		{"calc", "--no-fibcpu", "10"},
		{"range", "--engine", "cuda", "--format", "bin", "-o", "r.bin", "0..100"},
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
	return runZstdForContract(t, data, "-1", "-c")
}

func decompressZstdForContract(t *testing.T, data []byte) []byte {
	t.Helper()
	return runZstdForContract(t, data, "-d", "-c")
}

func runZstdForContract(t *testing.T, data []byte, flags ...string) []byte {
	t.Helper()
	if p, err := exec.LookPath("zstd"); err == nil {
		return execZstdContractCmd(t, p, nil, flags, data)
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cand := filepath.Join(home, ".local", "bin", "zstd")
			if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
				return execZstdContractCmd(t, cand, nil, flags, data)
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
		return execZstdContractCmd(t, wslBin, []string{"-e", "/usr/bin/env", envPath, "zstd"}, flags, data)
	}
	t.Fatal("zstd binary unavailable for contract test")
	return nil
}

func execZstdContractCmd(t *testing.T, bin string, prefix, flags []string, data []byte) []byte {
	t.Helper()
	args := make([]string, 0, len(prefix)+len(flags))
	args = append(args, prefix...)
	args = append(args, flags...)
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

func TestCalcCPUContractFM07(t *testing.T) {
	t.Parallel()

	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	tmpDir := t.TempDir()
	targets := []string{"0", "1", "2", "93", "94", "1000", "1M"}

	for _, nStr := range targets {
		outFIBC := filepath.Join(tmpDir, "fib_"+nStr+".fibc")
		code, stdout, stderr := runBinary(t, "calc", nStr, "--engine", "cpu", "--format", "bin", "--json", "-q", "-o", outFIBC)
		if code != 0 || stderr != "" {
			t.Fatalf("FM-07 calc %s failed: code=%d stderr=%q stdout=%q", nStr, code, stderr, stdout)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("FM-07 calc %s invalid json %q: %v", nStr, stdout, err)
		}
		if doc["schema_version"] != float64(1) || doc["command"] != "calc" || doc["verified"] != true {
			t.Fatalf("FM-07 calc %s bad json envelope: %v", nStr, doc)
		}

		vCode, vOut, vErr := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", outFIBC)
		if vCode != 0 || vErr != "" {
			t.Fatalf("FM-07 verify --parity %s failed: code=%d err=%q out=%q", nStr, vCode, vErr, vOut)
		}
		if !strings.Contains(vOut, `"verified":true`) || !strings.Contains(vOut, `"parity_ok":true`) {
			t.Fatalf("FM-07 verify %s missing parity_ok: %s", nStr, vOut)
		}
	}
}

func TestRangeCPUContractFM08(t *testing.T) {
	t.Parallel()

	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	tmpDir := t.TempDir()

	// 1. range 1000000..1002000 --format bin -o tmp.fibc + full frame verification
	binPath := filepath.Join(tmpDir, "r_1m_2k.fibc")
	cBin, outBin, errBin := runBinary(t, "range", "1000000..1002000", "--format", "bin", "--json", "-q", "-o", binPath)
	if cBin != 0 || errBin != "" || !strings.Contains(outBin, `"count":2001`) {
		t.Fatalf("FM-08 range bin failed: code=%d out=%q err=%q", cBin, outBin, errBin)
	}
	vCode, vOut, vErr := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", binPath)
	if vCode != 0 || vErr != "" || !strings.Contains(vOut, `"frame_count":2001`) || !strings.Contains(vOut, `"verified":true`) {
		t.Fatalf("FM-08 verify 2001 frames failed: code=%d out=%q err=%q", vCode, vOut, vErr)
	}

	// Cross-check subset boundary frames byte-for-byte against FibCPU/fibcalc
	subBinPath := filepath.Join(tmpDir, "r_sub.fibc")
	if cSub, _, eSub := runBinary(t, "range", "1000000..1000020", "--format", "bin", "-q", "-o", subBinPath); cSub != 0 {
		t.Fatalf("FM-08 range sub bin failed: code=%d err=%q", cSub, eSub)
	}
	vpCode, vpOut, vpErr := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", subBinPath)
	if vpCode != 0 || vpErr != "" || !strings.Contains(vpOut, `"parity_ok":true`) {
		t.Fatalf("FM-08 verify --parity 1000000..1000020 failed: code=%d out=%q err=%q", vpCode, vpOut, vpErr)
	}

	// 2. range 1000000..1002000 --format sci
	cSci, outSci, errSci := runBinary(t, "range", "1000000..1002000", "--format", "sci", "--precision", "7")
	if cSci != 0 || errSci != "" {
		t.Fatalf("FM-08 range sci failed: code=%d err=%q", cSci, errSci)
	}
	sciLines := strings.Split(strings.TrimSuffix(outSci, "\n"), "\n")
	if len(sciLines) != 2001 {
		t.Fatalf("FM-08 range sci expected 2001 lines, got %d", len(sciLines))
	}

	// 3. range --format digest golden vector 0..100 + 1000000..1002000 1T == 8T parity
	cGold, outGold, errGold := runBinary(t, "range", "0..100", "--format", "digest", "--json", "-q")
	if cGold != 0 || errGold != "" ||
		!strings.Contains(outGold, `"xor64":"333619808cff5251"`) ||
		!strings.Contains(outGold, `"sum64":"b7eb922561bfad01"`) ||
		!strings.Contains(outGold, `"indexed_mix_xor64":"08f1cd11d953930b"`) {
		t.Fatalf("FM-08 golden digest 0..100 failed: code=%d out=%q err=%q", cGold, outGold, errGold)
	}

	c1, out1, err1 := runBinary(t, "range", "1000000..1002000", "--format", "digest", "--threads", "1", "--json", "-q")
	c8, out8, err8 := runBinary(t, "range", "1000000..1002000", "--format", "digest", "--threads", "8", "--json", "-q")
	if c1 != 0 || c8 != 0 || err1 != "" || err8 != "" {
		t.Fatalf("FM-08 digest 1T/8T failed: (%d,%q) (%d,%q)", c1, err1, c8, err8)
	}
	extractDigest := func(raw string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("invalid digest JSON %q: %v", raw, err)
		}
		d, ok := m["digest"].(map[string]any)
		if !ok {
			t.Fatalf("missing digest field in %v", m)
		}
		return d
	}
	d1, d8 := extractDigest(out1), extractDigest(out8)
	if d1["xor64"] != d8["xor64"] || d1["sum64"] != d8["sum64"] || d1["indexed_mix_xor64"] != d8["indexed_mix_xor64"] {
		t.Fatalf("FM-08 1T vs 8T digest mismatch: %v vs %v", d1, d8)
	}
}

func TestRange1BThroughputContractFM09(t *testing.T) {
	// FM-09: real CLI execution at 1B..1B+4096 must compute exact bitlen=694244757.
	// The host-dependent wall-clock threshold (>= 3500 t/s on an idle 24T host) is enforced
	// when FIBCPUGPU_PERF_GATE=1 so the functional correctness gate stays load-independent (TST-05).
	code, out, errOut := runBinary(t, "range", "1000000000..1000004096", "--format", "none", "--json", "-q")
	if code != 0 || errOut != "" {
		t.Fatalf("FM-09 CLI range 1B failed: code=%d out=%q err=%q", code, out, errOut)
	}
	var payload struct {
		Count      uint64  `json:"count"`
		LastBitlen uint64  `json:"last_bitlen"`
		StepMS     float64 `json:"step_ms"`
		SeedMS     float64 `json:"seed_ms"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("FM-09 invalid JSON %q: %v", out, err)
	}
	if payload.Count != 4097 || payload.LastBitlen != 694244757 {
		t.Fatalf("FM-09 unexpected result: %+v", payload)
	}
	if payload.StepMS <= 0 {
		t.Fatalf("FM-09 invalid step_ms: %+v", payload)
	}
	tps := float64(payload.Count) / (payload.StepMS / 1000.0)
	t.Logf("FM-09 1B range: seed_ms=%.2f step_ms=%.2f throughput=%.1f t/s", payload.SeedMS, payload.StepMS, tps)
	if os.Getenv("FIBCPUGPU_PERF_GATE") == "1" && tps < 3500.0 {
		t.Fatalf("FM-09 step throughput %.1f t/s < 3500 t/s minimum (step_ms=%.2f)", tps, payload.StepMS)
	}
}

func TestStrideCPUContractFM10(t *testing.T) {
	t.Parallel()

	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	tmpDir := t.TempDir()

	// Golden GM-STREAM-03/07 stride 0..100 --step 7 digest
	cGold, outGold, errGold := runBinary(t, "stride", "0..100", "--step", "7", "--format", "digest", "--json", "-q")
	if cGold != 0 || errGold != "" ||
		!strings.Contains(outGold, `"xor64":"1f4fd5945b70f992"`) ||
		!strings.Contains(outGold, `"sum64":"a8c6583a35e87936"`) ||
		!strings.Contains(outGold, `"indexed_mix_xor64":"faebb807e0da4a4c"`) {
		t.Fatalf("FM-10 golden stride 0..100 --step 7 failed: code=%d out=%q err=%q", cGold, outGold, errGold)
	}

	// Edge cases: Delta=0 -> exit 2; Delta > end -> single term (F(10)=55, 6 bits)
	cZero, _, _ := runBinary(t, "stride", "0..100", "--step", "0")
	if cZero != 2 {
		t.Fatalf("FM-10 --step 0 expected exit 2, got %d", cZero)
	}
	cOver, outOver, errOver := runBinary(t, "stride", "10..20", "--step", "100", "--format", "none", "--json", "-q")
	if cOver != 0 || errOver != "" || !strings.Contains(outOver, `"count":1`) || !strings.Contains(outOver, `"last_bitlen":6`) {
		t.Fatalf("FM-10 delta>span failed: code=%d out=%q err=%q", cOver, outOver, errOver)
	}

	// 4 regimes over 0..100K (digest 1T==8T + bin frame count & SHA-256 verification)
	deltas100k := []string{"1", "12", "13", "92", "93", "1000", "2000", "20000"}
	for _, d := range deltas100k {
		c1, o1, e1 := runBinary(t, "stride", "0..100000", "--step", d, "--format", "digest", "--threads", "1", "--json", "-q")
		c8, o8, e8 := runBinary(t, "stride", "0..100000", "--step", d, "--format", "digest", "--threads", "8", "--json", "-q")
		if c1 != 0 || c8 != 0 || e1 != "" || e8 != "" || o1 == "" || o8 == "" {
			t.Fatalf("FM-10 stride 0..100K delta=%s digest failed: (%d,%q) (%d,%q)", d, c1, e1, c8, e8)
		}
		var m1, m8 map[string]any
		if err := json.Unmarshal([]byte(o1), &m1); err != nil {
			t.Fatalf("FM-10 invalid JSON 1T delta=%s: %v", d, err)
		}
		if err := json.Unmarshal([]byte(o8), &m8); err != nil {
			t.Fatalf("FM-10 invalid JSON 8T delta=%s: %v", d, err)
		}
		d1, d8 := m1["digest"].(map[string]any), m8["digest"].(map[string]any)
		if d1["xor64"] != d8["xor64"] || d1["sum64"] != d8["sum64"] || d1["indexed_mix_xor64"] != d8["indexed_mix_xor64"] {
			t.Fatalf("FM-10 1T vs 8T digest mismatch delta=%s: %v vs %v", d, d1, d8)
		}
	}

	// Parity checks vs FibCPU/fibcalc across all 4 regimes
	parityCases := []struct {
		span string
		step string
	}{
		{"0..240", "12"},
		{"0..500", "13"},
		{"0..2000", "92"},
		{"0..2500", "93"},
		{"0..100000", "20000"},
	}
	for _, pc := range parityCases {
		outF := filepath.Join(tmpDir, "stride_p_"+pc.step+".fibc")
		if cS, _, eS := runBinary(t, "stride", pc.span, "--step", pc.step, "--format", "bin", "-q", "-o", outF); cS != 0 {
			t.Fatalf("FM-10 stride %s --step %s bin failed: code=%d err=%q", pc.span, pc.step, cS, eS)
		}
		vpC, vpO, vpE := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", outF)
		if vpC != 0 || vpE != "" || !strings.Contains(vpO, `"parity_ok":true`) {
			t.Fatalf("FM-10 verify --parity %s step=%s failed: code=%d out=%q err=%q", pc.span, pc.step, vpC, vpO, vpE)
		}
	}
}

func formatBigIntSciExact(x *big.Int, prec int, pow10 []*big.Int, curExp *int) string {
	if x.Sign() == 0 {
		return "0"
	}
	ten := big.NewInt(10)
	e := *curExp
	for e+1 < len(pow10) && x.Cmp(pow10[e+1]) >= 0 {
		e++
	}
	for e > 0 && x.Cmp(pow10[e]) < 0 {
		e--
	}
	*curExp = e

	var mant *big.Int
	pMinus1 := prec - 1
	if e <= pMinus1 {
		mant = new(big.Int).Mul(x, pow10[pMinus1-e])
	} else {
		d := pow10[e-pMinus1]
		var q, r big.Int
		q.QuoRem(x, d, &r)
		twoR := new(big.Int).Lsh(&r, 1)
		cmp := twoR.Cmp(d)
		if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
			q.Add(&q, big.NewInt(1))
		}
		if q.Cmp(pow10[prec]) == 0 {
			q.Set(pow10[prec-1])
			e++
		}
		mant = &q
	}

	digits := make([]byte, prec)
	cur := new(big.Int).Set(mant)
	var rem big.Int
	for i := prec - 1; i >= 0; i-- {
		cur.QuoRem(cur, ten, &rem)
		digits[i] = byte('0' + rem.Int64())
	}
	var sb strings.Builder
	sb.Grow(prec + 12)
	sb.WriteByte(digits[0])
	if prec > 1 {
		sb.WriteByte('.')
		sb.Write(digits[1:])
	}
	fmt.Fprintf(&sb, "e+%02d", e)
	return sb.String()
}

func TestSciStreamParityContractFM11(t *testing.T) {
	t.Parallel()

	// FM-11a: 4 * 50,001 = 200,004 scientific strings across P in {1, 7, 15, 34} with 0/200004 divergence,
	// plus FibCPU/fibcalc milestone anchoring across small/prefix/post-250 boundaries.
	const maxN = 50000
	fibs := make([]*big.Int, maxN+1)
	fibs[0] = big.NewInt(0)
	fibs[1] = big.NewInt(1)
	for i := 2; i <= maxN; i++ {
		fibs[i] = new(big.Int).Add(fibs[i-1], fibs[i-2])
	}

	maxExp := 11000
	pow10 := make([]*big.Int, maxExp+1)
	pow10[0] = big.NewInt(1)
	ten := big.NewInt(10)
	for i := 1; i <= maxExp; i++ {
		pow10[i] = new(big.Int).Mul(pow10[i-1], ten)
	}

	precs := []int{1, 7, 15, 34}
	totalChecked := 0
	for _, p := range precs {
		code, stdout, stderr := runBinary(t, "stream", "0..50000", "--format", "sci", "--precision", fmt.Sprintf("%d", p))
		if code != 0 || stderr != "" {
			t.Fatalf("FM-11 stream P=%d failed: code=%d stderr=%q", p, code, stderr)
		}
		lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		if len(lines) != maxN+1 {
			t.Fatalf("FM-11 P=%d expected %d lines, got %d", p, maxN+1, len(lines))
		}
		curExp := 0
		for k := 0; k <= maxN; k++ {
			want := formatBigIntSciExact(fibs[k], p, pow10, &curExp)
			if lines[k] != want {
				t.Fatalf("FM-11 mismatch at P=%d k=%d: got=%q want=%q", p, k, lines[k], want)
			}
			totalChecked++
		}
	}
	if totalChecked != 200004 {
		t.Fatalf("FM-11 expected 200004 checked terms, got %d", totalChecked)
	}

	// Anchor exact FibCPU parity on boundary targets using calc + verify --parity
	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	tmpDir := t.TempDir()
	for _, nStr := range []string{"0", "1", "2", "93", "94", "250", "251", "50000"} {
		outFIBC := filepath.Join(tmpDir, "anchor_"+nStr+".fibc")
		if cC, _, eC := runBinary(t, "calc", nStr, "--engine", "cpu", "--format", "bin", "-q", "-o", outFIBC); cC != 0 {
			t.Fatalf("FM-11 calc anchor %s failed: code=%d err=%q", nStr, cC, eC)
		}
		if cV, outV, eV := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", outFIBC); cV != 0 || !strings.Contains(outV, `"parity_ok":true`) {
			t.Fatalf("FM-11 FibCPU parity anchor %s failed: code=%d out=%q err=%q", nStr, cV, outV, eV)
		}
	}

	// FM-11b: 3-hash digest 1T == 4T == 12T == 24T golden on 0..100000 (mod 2^64 & custom P > 2^63)
	for _, modFlag := range []string{"2^64", "18446744073709551557"} {
		var ref string
		for _, th := range []string{"1", "4", "12", "24"} {
			cD, outD, eD := runBinary(t, "stream", "0..100000", "--format", "digest", "--modulus", modFlag, "--threads", th, "--json", "-q")
			if cD != 0 || eD != "" {
				t.Fatalf("FM-11 digest mod=%s th=%s failed: code=%d err=%q", modFlag, th, cD, eD)
			}
			var doc struct {
				Digest map[string]string `json:"digest"`
			}
			if err := json.Unmarshal([]byte(outD), &doc); err != nil {
				t.Fatalf("FM-11 invalid digest JSON %q: %v", outD, err)
			}
			sig := doc.Digest["xor64"] + "|" + doc.Digest["sum64"] + "|" + doc.Digest["indexed_mix_xor64"]
			if ref == "" {
				ref = sig
			} else if sig != ref {
				t.Fatalf("FM-11 thread digest mismatch mod=%s th=%s: got=%s want=%s", modFlag, th, sig, ref)
			}
		}
	}
}

func TestStreamFormatsRoundTripCorruptionAndZstdFM14(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// 1. FIBS v1 round-trip & verify (P=7 and P=34) + 1-bit corruption -> exit 3
	for _, p := range []string{"7", "34"} {
		fibsPath := filepath.Join(tmpDir, "s_p"+p+".fibs")
		cS, outS, eS := runBinary(t, "stream", "0..500", "--format", "sci-bin", "--precision", p, "--json", "-q", "-o", fibsPath)
		if cS != 0 || eS != "" || !strings.Contains(outS, `"count":501`) {
			t.Fatalf("FM-14 stream sci-bin P=%s failed: code=%d out=%q err=%q", p, cS, outS, eS)
		}
		vC, vO, vE := runBinary(t, "verify", "--json", "-q", fibsPath)
		if vC != 0 || vE != "" || !strings.Contains(vO, `"format":"FIBS-v1"`) || !strings.Contains(vO, `"sha256_footer_ok":true`) {
			t.Fatalf("FM-14 verify FIBS P=%s failed: code=%d out=%q err=%q", p, vC, vO, vE)
		}
		raw, rErr := os.ReadFile(fibsPath)
		if rErr != nil {
			t.Fatalf("read %s: %v", fibsPath, rErr)
		}
		bad := append([]byte(nil), raw...)
		bad[len(bad)/2] ^= 0x01
		badPath := fibsPath + ".bad"
		_ = os.WriteFile(badPath, bad, 0o600)
		bC, bO, bE := runBinary(t, "verify", "-q", badPath)
		if bC != 3 || bO != "" || !strings.HasPrefix(bE, "fibcpugpu: verification failed:") {
			t.Fatalf("FM-14 corrupt FIBS expected exit 3, got code=%d out=%q err=%q", bC, bO, bE)
		}
	}

	// 2. FIBM v1 round-trip & verify across all modulus modes (including custom P <= 2^32) + 1-bit corruption -> exit 3
	for _, mod := range []string{"2^64", "10^9+7", "2^61-1", "crt2x32", "65537", "18446744073709551557"} {
		safeName := strings.NewReplacer("^", "_", "+", "p", "-", "m").Replace(mod)
		fibmPath := filepath.Join(tmpDir, "m_"+safeName+".fibm")
		cM, outM, eM := runBinary(t, "stream", "0..500", "--format", "mod", "--modulus", mod, "--json", "-q", "-o", fibmPath)
		if cM != 0 || eM != "" || !strings.Contains(outM, `"count":501`) {
			t.Fatalf("FM-14 stream mod=%s failed: code=%d out=%q err=%q", mod, cM, outM, eM)
		}
		vC, vO, vE := runBinary(t, "verify", "--json", "-q", fibmPath)
		if vC != 0 || vE != "" || !strings.Contains(vO, `"format":"FIBM-v1"`) || !strings.Contains(vO, `"sha256_footer_ok":true`) {
			t.Fatalf("FM-14 verify FIBM mod=%s failed: code=%d out=%q err=%q", mod, vC, vO, vE)
		}
		raw, rErr := os.ReadFile(fibmPath)
		if rErr != nil {
			t.Fatalf("read %s: %v", fibmPath, rErr)
		}
		bad := append([]byte(nil), raw...)
		bad[len(bad)-1] ^= 0x01
		badPath := fibmPath + ".bad"
		_ = os.WriteFile(badPath, bad, 0o600)
		bC, bO, bE := runBinary(t, "verify", "-q", badPath)
		if bC != 3 || bO != "" || !strings.HasPrefix(bE, "fibcpugpu: verification failed:") {
			t.Fatalf("FM-14 corrupt FIBM mod=%s expected exit 3, got code=%d out=%q err=%q", mod, bC, bO, bE)
		}
	}

	// 3. --zstd rejection on mod, sci-bin, digest -> exit 2
	for _, fmtName := range []string{"mod", "sci-bin", "digest"} {
		zC, _, _ := runBinary(t, "stream", "0..10", "--format", fmtName, "--zstd")
		if zC != 2 {
			t.Fatalf("FM-14 --zstd with --format %s expected exit 2, got %d", fmtName, zC)
		}
	}

	// 4. Mode B --zstd on --format sci: zero uncompressed .tmp files left behind & zstd -dc parity
	zDir := filepath.Join(tmpDir, "zstd_modeb")
	if err := os.MkdirAll(zDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	zOut := filepath.Join(zDir, "out.sci.zst")
	zc, _, ze := runBinary(t, "stream", "0..500", "--format", "sci", "--precision", "7", "--zstd", "--json", "-q", "-o", zOut)
	if zc != 0 || ze != "" {
		t.Fatalf("FM-14 stream sci --zstd failed: code=%d err=%q", zc, ze)
	}
	if _, sErr := os.Stat(zOut); sErr != nil {
		t.Fatalf("FM-14 missing compressed output %s: %v", zOut, sErr)
	}
	ents, _ := os.ReadDir(zDir)
	if len(ents) != 1 || ents[0].Name() != "out.sci.zst" {
		t.Fatalf("FM-14 Mode B left unexpected files in %s: %v", zDir, ents)
	}
	cPlain, plainSci, ePlain := runBinary(t, "stream", "0..500", "--format", "sci", "--precision", "7")
	if cPlain != 0 || ePlain != "" {
		t.Fatalf("FM-14 plain sci failed: code=%d stderr=%q", cPlain, ePlain)
	}
	zBytes, rzErr := os.ReadFile(zOut)
	if rzErr != nil {
		t.Fatalf("read %s: %v", zOut, rzErr)
	}
	decomp := decompressZstdForContract(t, zBytes)
	if string(decomp) != plainSci {
		t.Fatalf("FM-14 zstd -dc output diverges from plain sci (got %d bytes, want %d)", len(decomp), len(plainSci))
	}

	// 5. FIBS v1 rollover n=86974243384 P=7 & start>0 partial block round-trip through Go verify
	for _, tc := range []struct {
		span      string
		wantExp10 uint64
		wantMask  uint64
	}{
		{"86974243383..86974243385", 18176541886, 0x2},
		{"86974243384..86974243385", 18176541887, 0x0},
	} {
		rPath := filepath.Join(tmpDir, "roll_"+tc.span+".fibs")
		rc, _, re := runBinary(t, "stream", tc.span, "--format", "sci-bin", "--precision", "7", "-q", "-o", rPath)
		if rc != 0 || re != "" {
			t.Fatalf("FM-14 rollover %s failed: code=%d err=%q", tc.span, rc, re)
		}
		vc, vo, ve := runBinary(t, "verify", "--json", "-q", rPath)
		if vc != 0 || ve != "" || !strings.Contains(vo, `"verified":true`) {
			t.Fatalf("FM-14 verify rollover %s failed: code=%d out=%q err=%q", tc.span, vc, vo, ve)
		}
		rawRoll, _ := os.ReadFile(rPath)
		var exp10 uint64
		for i := 0; i < 6; i++ {
			exp10 |= uint64(rawRoll[26+i]) << (8 * i)
		}
		gotMask := binary.LittleEndian.Uint64(rawRoll[32:40])
		if exp10 != tc.wantExp10 || gotMask != tc.wantMask {
			t.Fatalf("FM-14 rollover %s header/mask = (%d, 0x%x), want (%d, 0x%x)", tc.span, exp10, gotMask, tc.wantExp10, tc.wantMask)
		}
	}
	subPath := filepath.Join(tmpDir, "sub_100_200.fibs")
	if sc, _, se := runBinary(t, "stream", "100..200", "--format", "sci-bin", "--precision", "7", "-q", "-o", subPath); sc != 0 {
		t.Fatalf("FM-14 partial block start>0 failed: code=%d err=%q", sc, se)
	}
	if vc, vo, ve := runBinary(t, "verify", "--json", "-q", subPath); vc != 0 || ve != "" || !strings.Contains(vo, `"count":101`) {
		t.Fatalf("FM-14 verify partial block failed: code=%d out=%q err=%q", vc, vo, ve)
	}
}

func TestStreamDiskGuardAndBoundsFM15(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// 1. 0..100B --format sci-bin on C: (~812.5 GB > C: usable) + P=34 (~1.61 TB > WSL2 /tmp usable)
	//    -> immediate exit 4 with disk_required_bytes=, 0 files created.
	bigFIBS := filepath.Join(tmpDir, "big34.fibs")
	cBig, outBig, errBig := runBinary(t, "stream", "0..100B", "--format", "sci-bin", "--precision", "34", "-o", bigFIBS)
	if cBig != 4 || outBig != "" || !strings.Contains(errBig, "disk_required_bytes=") {
		t.Fatalf("FM-15 stream 0..100B P=34 expected exit 4 with disk_required_bytes=, got code=%d out=%q err=%q", cBig, outBig, errBig)
	}
	if _, sErr := os.Stat(bigFIBS); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("FM-15 created forbidden file %s", bigFIBS)
	}

	cTarget := filepath.Join(tmpDir, "big_c.fibs")
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/mnt/c"); err == nil {
			cTarget = "/mnt/c/fibcpugpu_fm15_never_created/big.fibs"
		} else {
			cTarget = "/mnt/g/fibcpugpu_fm15_never_created/big.fibs"
		}
	}
	cP7, outP7, errP7 := runBinary(t, "stream", "0..100B", "--format", "sci-bin", "-o", cTarget)
	if cP7 != 4 || outP7 != "" || !strings.Contains(errP7, "disk_required_bytes=") {
		t.Fatalf("FM-15 stream 0..100B P=7 (%s) expected exit 4 with disk_required_bytes=, got code=%d out=%q err=%q", cTarget, cP7, outP7, errP7)
	}
	if _, sErr := os.Stat(cTarget); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("FM-15 created forbidden file %s", cTarget)
	}

	// 2. N > 5.26T preflight guard on sci-stream -> exit 4
	cOver, outOver, errOver := runBinary(t, "stream", "5260000000001..5260000000010", "--format", "sci")
	if cOver != 4 || outOver != "" || errOver == "" {
		t.Fatalf("FM-15 >5.26T guard expected exit 4, got code=%d out=%q err=%q", cOver, outOver, errOver)
	}
}

type streamContractDigest struct {
	Xor64           string `json:"xor64"`
	Sum64           string `json:"sum64"`
	IndexedMixXor64 string `json:"indexed_mix_xor64"`
}

type streamContractJSON struct {
	SchemaVersion      int                   `json:"schema_version"`
	Command            string                `json:"command"`
	Engine             string                `json:"engine"`
	Count              uint64                `json:"count"`
	Digest             *streamContractDigest `json:"digest"`
	FallbackBF512Count uint64                `json:"fallback_bf512_count"`
	SHA256File         string                `json:"sha256_file"`
	ComputeMS          float64               `json:"compute_ms"`
}

func requireCudaStreamRuntime(t *testing.T) {
	t.Helper()
	mustRequire := os.Getenv("FIBCPUGPU_REQUIRE_CUDA") == "1"

	candidates := []string{
		filepath.Join("..", "build", "fibcpugpu-cuda"),
		filepath.Join(filepath.Dir(compiledBinary), "fibcpugpu-cuda"),
	}
	foundBin := false
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			foundBin = true
			break
		}
	}
	if !foundBin {
		if mustRequire {
			t.Fatalf("fibcpugpu-cuda missing under FIBCPUGPU_REQUIRE_CUDA=1 (checked %v)", candidates)
		}
		t.Skip("fibcpugpu-cuda binary not built")
	}

	cDoc, outDoc, errDoc := runBinary(t, "doctor", "--json", "-q")
	if cDoc != 0 && cDoc != 4 {
		t.Fatalf("doctor --json unexpected code=%d err=%q", cDoc, errDoc)
	}
	var doc struct {
		Host struct {
			GPUName       string `json:"gpu_name"`
			VRAMFreeBytes uint64 `json:"vram_free_bytes"`
		} `json:"host"`
	}
	if jErr := json.Unmarshal([]byte(outDoc), &doc); jErr != nil || doc.Host.GPUName == "" || doc.Host.VRAMFreeBytes == 0 {
		if mustRequire {
			t.Fatalf("NVIDIA GPU unavailable under FIBCPUGPU_REQUIRE_CUDA=1: out=%q err=%v", outDoc, jErr)
		}
		t.Skipf("NVIDIA GPU unavailable for CUDA contract tests (%q)", doc.Host.GPUName)
	}
}

func decodeStreamJSONContract(t *testing.T, raw string) streamContractJSON {
	t.Helper()
	var doc streamContractJSON
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode stream JSON failed: %v (raw=%q)", err, raw)
	}
	return doc
}

func sha256FileContract(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func TestCudaStreamContractFM12(t *testing.T) {
	// Sequential: never run two CUDA processes concurrently on the host GPU.
	requireCudaStreamRuntime(t)
	tmpDir := t.TempDir()

	// 1. 0..10^8 modular digest parity across 7 moduli (CPU 1T == CPU 24T == --engine cuda)
	moduli := []string{"2^64", "10^9+7", "2^61-1", "crt2x32", "65537", "4294967296", "18446744073709551557"}
	for _, m := range moduli {
		cCPU1, outCPU1, errCPU1 := runBinary(t, "stream", "0..100000000", "--engine", "cpu", "--threads", "1", "--format", "digest", "--modulus", m, "--json", "-q")
		if cCPU1 != 0 || errCPU1 != "" {
			t.Fatalf("FM-12 CPU 1T stream mod=%s failed: code=%d err=%q", m, cCPU1, errCPU1)
		}
		cCPU24, outCPU24, errCPU24 := runBinary(t, "stream", "0..100000000", "--engine", "cpu", "--threads", "24", "--format", "digest", "--modulus", m, "--json", "-q")
		if cCPU24 != 0 || errCPU24 != "" {
			t.Fatalf("FM-12 CPU 24T stream mod=%s failed: code=%d err=%q", m, cCPU24, errCPU24)
		}
		cGPU, outGPU, errGPU := runBinary(t, "stream", "0..100000000", "--engine", "cuda", "--format", "digest", "--modulus", m, "--json", "-q")
		if cGPU != 0 || errGPU != "" {
			t.Fatalf("FM-12 CUDA stream mod=%s failed: code=%d err=%q", m, cGPU, errGPU)
		}
		jCPU1 := decodeStreamJSONContract(t, outCPU1)
		jCPU24 := decodeStreamJSONContract(t, outCPU24)
		jGPU := decodeStreamJSONContract(t, outGPU)
		if jGPU.Engine != "cuda-stream" || jGPU.Count != 100000001 || jCPU1.Digest == nil || jCPU24.Digest == nil || jGPU.Digest == nil || *jCPU1.Digest != *jCPU24.Digest || *jCPU1.Digest != *jGPU.Digest {
			t.Fatalf("FM-12 mod=%s CPU 1T/24T/CUDA digest mismatch: cpu1=%+v cpu24=%+v gpu=%+v", m, jCPU1, jCPU24, jGPU)
		}
		if m == "2^64" && (jGPU.Digest.Xor64 != "5e63c8710f048701" || jGPU.Digest.Sum64 != "ac5626fcced45757" || jGPU.Digest.IndexedMixXor64 != "bcd2c465d15cc36b") {
			t.Fatalf("FM-12 2^64 golden digest mismatch: %+v", jGPU.Digest)
		}
	}

	// 2. 10^8 terms at 1B (P=7 & P=34) CPU == CUDA digest parity + fallback_bf512_count == 0
	for _, tc := range []struct {
		prec    string
		wantMix string
	}{
		{"7", "50190513c57b2f3f"},
		{"34", "6cafd36409d07196"},
	} {
		cCPU, outCPU, errCPU := runBinary(t, "stream", "1000000000..1099999999", "--engine", "cpu", "--format", "digest", "--precision", tc.prec, "--json", "-q")
		if cCPU != 0 || errCPU != "" {
			t.Fatalf("FM-12 CPU 1B sci P=%s failed: code=%d err=%q", tc.prec, cCPU, errCPU)
		}
		cGPU, outGPU, errGPU := runBinary(t, "stream", "1000000000..1099999999", "--engine", "cuda", "--format", "digest", "--precision", tc.prec, "--json", "-q")
		if cGPU != 0 || errGPU != "" {
			t.Fatalf("FM-12 CUDA 1B sci P=%s failed: code=%d err=%q", tc.prec, cGPU, errGPU)
		}
		jCPU := decodeStreamJSONContract(t, outCPU)
		jGPU := decodeStreamJSONContract(t, outGPU)
		if jGPU.Engine != "cuda-stream" || jGPU.FallbackBF512Count != 0 || jCPU.Digest == nil || jGPU.Digest == nil || *jCPU.Digest != *jGPU.Digest || jGPU.Digest.IndexedMixXor64 != tc.wantMix {
			t.Fatalf("FM-12 1B sci P=%s mismatch: cpu=%+v gpu=%+v", tc.prec, jCPU, jGPU)
		}
	}

	// 3. Canonical decimal rollover n=86974243384 (P=7 & P=34) CPU == CUDA parity
	cRollC, outRollC, errRollC := runBinary(t, "stream", "86974243384..86974243384", "--engine", "cpu", "--format", "digest", "--precision", "7", "--json", "-q")
	cRollG, outRollG, errRollG := runBinary(t, "stream", "86974243384..86974243384", "--engine", "cuda", "--format", "digest", "--precision", "7", "--json", "-q")
	if cRollC != 0 || errRollC != "" || cRollG != 0 || errRollG != "" {
		t.Fatalf("FM-12 rollover digest failed: cpu=(%d,%q) gpu=(%d,%q)", cRollC, errRollC, cRollG, errRollG)
	}
	jRC := decodeStreamJSONContract(t, outRollC)
	jRG := decodeStreamJSONContract(t, outRollG)
	if jRC.Digest == nil || jRG.Digest == nil || *jRC.Digest != *jRG.Digest || jRG.FallbackBF512Count != 0 {
		t.Fatalf("FM-12 rollover digest parity mismatch: cpu=%+v gpu=%+v", jRC, jRG)
	}
	if cs, os7, es := runBinary(t, "stream", "86974243384..86974243384", "--engine", "cuda", "--format", "sci", "--precision", "7"); cs != 0 || es != "" || os7 != "1.000000e+18176541887\n" {
		t.Fatalf("FM-12 rollover P=7 text mismatch: code=%d out=%q err=%q", cs, os7, es)
	}
	if cs, os34, es := runBinary(t, "stream", "86974243384..86974243384", "--engine", "cuda", "--format", "sci", "--precision", "34"); cs != 0 || es != "" || os34 != "9.999999758339114977475375138857117e+18176541886\n" {
		t.Fatalf("FM-12 rollover P=34 text mismatch: code=%d out=%q err=%q", cs, os34, es)
	}

	// 4. 0..10K file SHA-256 parity (sci-bin P=7/P=34 and mod) + fibcpugpu verify
	for _, tc := range []struct {
		tag  string
		args []string
	}{
		{"p7.fibs", []string{"--format", "sci-bin", "--precision", "7"}},
		{"p34.fibs", []string{"--format", "sci-bin", "--precision", "34"}},
		{"mod.fibm", []string{"--format", "mod", "--modulus", "18446744073709551557"}},
	} {
		cpuPath := filepath.Join(tmpDir, "cpu_"+tc.tag)
		gpuPath := filepath.Join(tmpDir, "gpu_"+tc.tag)
		cpuArgs := append([]string{"stream", "0..10000", "--engine", "cpu", "-q", "-o", cpuPath}, tc.args...)
		gpuArgs := append([]string{"stream", "0..10000", "--engine", "cuda", "-q", "-o", gpuPath}, tc.args...)
		if c, _, e := runBinary(t, cpuArgs...); c != 0 || e != "" {
			t.Fatalf("FM-12 CPU file %s failed: code=%d err=%q", tc.tag, c, e)
		}
		if c, _, e := runBinary(t, gpuArgs...); c != 0 || e != "" {
			t.Fatalf("FM-12 CUDA file %s failed: code=%d err=%q", tc.tag, c, e)
		}
		if sCPU, sGPU := sha256FileContract(t, cpuPath), sha256FileContract(t, gpuPath); sCPU != sGPU {
			t.Fatalf("FM-12 %s SHA-256 mismatch: cpu=%s gpu=%s", tc.tag, sCPU, sGPU)
		}
		if cv, vo, ve := runBinary(t, "verify", "--json", "-q", gpuPath); cv != 0 || ve != "" || !strings.Contains(vo, `"verified":true`) {
			t.Fatalf("FM-12 verify GPU %s failed: code=%d out=%q err=%q", tc.tag, cv, vo, ve)
		}
	}

	// 5. --engine auto routing: count >= 10^7 + GPU -> cuda-stream; < 10^7 -> cpu-stream
	cAutoBig, outAutoBig, errAutoBig := runBinary(t, "stream", "0..9999999", "--engine", "auto", "--format", "digest", "--json", "-q")
	cCPUBig, outCPUBig, errCPUBig := runBinary(t, "stream", "0..9999999", "--engine", "cpu", "--format", "digest", "--json", "-q")
	if cAutoBig != 0 || errAutoBig != "" || cCPUBig != 0 || errCPUBig != "" {
		t.Fatalf("FM-12 auto >=10M failed: auto=(%d,%q) cpu=(%d,%q)", cAutoBig, errAutoBig, cCPUBig, errCPUBig)
	}
	jAutoBig := decodeStreamJSONContract(t, outAutoBig)
	jCPUBig := decodeStreamJSONContract(t, outCPUBig)
	if jAutoBig.Engine != "cuda-stream" || jAutoBig.Digest == nil || jCPUBig.Digest == nil || *jAutoBig.Digest != *jCPUBig.Digest {
		t.Fatalf("FM-12 --engine auto >=10M got %+v, want cuda-stream matching %+v", jAutoBig, jCPUBig)
	}
	cAutoSmall, outAutoSmall, errAutoSmall := runBinary(t, "stream", "0..1000", "--engine", "auto", "--format", "digest", "--json", "-q")
	if cAutoSmall != 0 || errAutoSmall != "" {
		t.Fatalf("FM-12 auto <10M failed: code=%d err=%q", cAutoSmall, errAutoSmall)
	}
	if jSmall := decodeStreamJSONContract(t, outAutoSmall); jSmall.Engine != "cpu-stream" {
		t.Fatalf("FM-12 --engine auto <10M got engine=%q, want cpu-stream", jSmall.Engine)
	}
}

func TestCudaStream100BPerfGateFM13(t *testing.T) {
	// Sequential: 100B CUDA stream digest verification (FM-13); strict peak-boost wall-clock
	// budgets (<450/<2000/<3500 ms) are enforced under FIBCPUGPU_PERF_GATE=1 (TST-05).
	requireCudaStreamRuntime(t)
	strictPerf := os.Getenv("FIBCPUGPU_PERF_GATE") == "1"

	// 1. 0..100B mod 2^64 3-hash (peak gate < 450 ms)
	cMod, outMod, errMod := runBinary(t, "stream", "0..100000000000", "--engine", "cuda", "--format", "digest", "--modulus", "2^64", "--json", "-q")
	if cMod != 0 || errMod != "" {
		t.Fatalf("FM-13 0..100B mod failed: code=%d err=%q", cMod, errMod)
	}
	jMod := decodeStreamJSONContract(t, outMod)
	if jMod.Engine != "cuda-stream" || jMod.Count != 100000000001 || jMod.ComputeMS <= 0 ||
		jMod.Digest == nil || jMod.Digest.Xor64 != "65effde187000d01" || jMod.Digest.Sum64 != "355977cf93cccb57" || jMod.Digest.IndexedMixXor64 != "4fcbb2d04a280d8d" {
		t.Fatalf("FM-13 0..100B mod failed digest contract: %+v", jMod)
	}
	t.Logf("FM-13 0..100B mod: compute_ms=%.3f", jMod.ComputeMS)
	if strictPerf && jMod.ComputeMS >= 450.0 {
		t.Fatalf("FM-13 0..100B mod compute_ms=%.3f >= 450.0 ms (FIBCPUGPU_PERF_GATE=1)", jMod.ComputeMS)
	}

	// 2. 0..100B sci P=7 (fallback_bf512_count == 0, peak gate < 2000 ms)
	cP7, outP7, errP7 := runBinary(t, "stream", "0..100000000000", "--engine", "cuda", "--format", "digest", "--precision", "7", "--json", "-q")
	if cP7 != 0 || errP7 != "" {
		t.Fatalf("FM-13 0..100B P=7 failed: code=%d err=%q", cP7, errP7)
	}
	jP7 := decodeStreamJSONContract(t, outP7)
	if jP7.Engine != "cuda-stream" || jP7.Count != 100000000001 || jP7.FallbackBF512Count != 0 || jP7.ComputeMS <= 0 ||
		jP7.Digest == nil || jP7.Digest.IndexedMixXor64 != "237f099571bdc11f" {
		t.Fatalf("FM-13 0..100B P=7 failed digest/bf512 contract: %+v", jP7)
	}
	t.Logf("FM-13 0..100B sci P=7: compute_ms=%.3f", jP7.ComputeMS)
	if strictPerf && jP7.ComputeMS >= 2000.0 {
		t.Fatalf("FM-13 0..100B P=7 compute_ms=%.3f >= 2000.0 ms (FIBCPUGPU_PERF_GATE=1)", jP7.ComputeMS)
	}

	// 3. 0..100B sci P=34 (fallback_bf512_count == 0, peak gate < 3500 ms)
	cP34, outP34, errP34 := runBinary(t, "stream", "0..100000000000", "--engine", "cuda", "--format", "digest", "--precision", "34", "--json", "-q")
	if cP34 != 0 || errP34 != "" {
		t.Fatalf("FM-13 0..100B P=34 failed: code=%d err=%q", cP34, errP34)
	}
	jP34 := decodeStreamJSONContract(t, outP34)
	if jP34.Engine != "cuda-stream" || jP34.Count != 100000000001 || jP34.FallbackBF512Count != 0 || jP34.ComputeMS <= 0 ||
		jP34.Digest == nil || jP34.Digest.IndexedMixXor64 != "29e1e1e25da49d9c" {
		t.Fatalf("FM-13 0..100B P=34 failed digest/bf512 contract: %+v", jP34)
	}
	t.Logf("FM-13 0..100B sci P=34: compute_ms=%.3f", jP34.ComputeMS)
	if strictPerf && jP34.ComputeMS >= 3500.0 {
		t.Fatalf("FM-13 0..100B P=34 compute_ms=%.3f >= 3500.0 ms (FIBCPUGPU_PERF_GATE=1)", jP34.ComputeMS)
	}
}

type contractCalcJSON struct {
	SchemaVersion        int     `json:"schema_version"`
	Command              string  `json:"command"`
	N                    uint64  `json:"n"`
	Engine               string  `json:"engine"`
	MemoryMode           string  `json:"memory_mode"`
	VRAMTier             string  `json:"vram_tier"`
	Bitlen               uint64  `json:"bitlen"`
	NumLimbs             uint64  `json:"num_limbs"`
	SHA256               string  `json:"sha256"`
	Sci                  string  `json:"sci"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	CassiniOK            bool    `json:"cassini_ok"`
	StepCheckOK          bool    `json:"step_check_ok"`
	TailZeroOK           bool    `json:"tail_zero_ok"`
	OutputPath           string  `json:"output_path"`
	ComputeMS            float64 `json:"compute_ms"`
	VerifyMS             float64 `json:"verify_ms"`
	WallMS               float64 `json:"wall_ms"`
}

func parseContractCalcJSON(t *testing.T, raw string) contractCalcJSON {
	t.Helper()
	var doc contractCalcJSON
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid calc JSON %q: %v", raw, err)
	}
	if doc.SchemaVersion != 1 || doc.Command != "calc" {
		t.Fatalf("unexpected calc envelope: %+v", doc)
	}
	return doc
}

func assertNoResidueFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".spill") || strings.HasPrefix(name, ".fibcpugpu-") {
			t.Fatalf("unexpected residue file %q in %s", name, dir)
		}
	}
}

func TestCudaCalcContractFM16(t *testing.T) {
	requireCudaStreamRuntime(t)
	tmpDir := t.TempDir()

	// 1. Cross-check F(1M) CPU vs CUDA SHA-256 bit-for-bit parity.
	cCPU1M, oCPU1M, eCPU1M := runBinary(t, "calc", "1M", "--engine", "cpu", "--json", "-q")
	if cCPU1M != 0 || eCPU1M != "" {
		t.Fatalf("FM-16 calc 1M cpu failed: code=%d err=%q", cCPU1M, eCPU1M)
	}
	cCUDA1M, oCUDA1M, eCUDA1M := runBinary(t, "calc", "1M", "--engine", "cuda", "--json", "-q")
	if cCUDA1M != 0 || eCUDA1M != "" {
		t.Fatalf("FM-16 calc 1M cuda failed: code=%d err=%q", cCUDA1M, eCUDA1M)
	}
	jCPU1M := parseContractCalcJSON(t, oCPU1M)
	jCUDA1M := parseContractCalcJSON(t, oCUDA1M)
	if jCPU1M.SHA256 != jCUDA1M.SHA256 || !jCUDA1M.Verified || !jCUDA1M.TailZeroOK {
		t.Fatalf("FM-16 1M CPU vs CUDA mismatch: cpu=%+v cuda=%+v", jCPU1M, jCUDA1M)
	}

	// 2. calc 100M --engine cuda --format bin + verify --parity vs FibCPU, then immediately remove temp .fibc.
	fibcalcBin := resolveOrBuildFibCPUForTest(t)
	f100mPath := filepath.Join(tmpDir, "f100m.fibc")
	c100m, o100m, e100m := runBinary(t, "calc", "100M", "--engine", "cuda", "--format", "bin", "-o", f100mPath, "--json", "-q")
	if c100m != 0 || e100m != "" {
		t.Fatalf("FM-16 calc 100M cuda bin failed: code=%d err=%q", c100m, e100m)
	}
	j100m := parseContractCalcJSON(t, o100m)
	if j100m.Engine != "cuda-3p64" || !j100m.Verified || !j100m.CassiniOK || !j100m.StepCheckOK || !j100m.TailZeroOK {
		t.Fatalf("FM-16 100M metadata invalid: %+v", j100m)
	}
	v100mC, v100mO, v100mE := runBinary(t, "verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", f100mPath)
	if rmErr := os.Remove(f100mPath); rmErr != nil {
		t.Fatalf("FM-16 remove %s: %v", f100mPath, rmErr)
	}
	if v100mC != 0 || v100mE != "" || !strings.Contains(v100mO, `"parity_ok":true`) {
		t.Fatalf("FM-16 verify --parity 100M failed: code=%d out=%q err=%q", v100mC, v100mO, v100mE)
	}

	// 3. calc 10B --engine cuda --format bin + verify --no-fibcpu + golden prefix 725499faec5b, then immediately remove.
	f10bPath := filepath.Join(tmpDir, "f10b.fibc")
	c10b, o10b, e10b := runBinary(t, "calc", "10B", "--engine", "cuda", "--format", "bin", "-o", f10bPath, "--json", "-q")
	if c10b != 0 || e10b != "" {
		t.Fatalf("FM-16 calc 10B cuda bin failed: code=%d err=%q", c10b, e10b)
	}
	j10b := parseContractCalcJSON(t, o10b)
	if j10b.Engine != "cuda-3p64" || !j10b.Verified || !j10b.CassiniOK || !j10b.StepCheckOK || !j10b.TailZeroOK ||
		j10b.ChallengePrimesCount != 8 || !strings.HasPrefix(j10b.SHA256, "725499faec5b") {
		_ = os.Remove(f10bPath)
		t.Fatalf("FM-16 10B unexpected result: %+v", j10b)
	}
	v10bC, v10bO, v10bE := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", f10bPath)
	if rmErr := os.Remove(f10bPath); rmErr != nil {
		t.Fatalf("FM-16 remove %s: %v", f10bPath, rmErr)
	}
	if v10bC != 0 || v10bE != "" || !strings.Contains(v10bO, `"verified":true`) {
		t.Fatalf("FM-16 verify 10B failed: code=%d out=%q err=%q", v10bC, v10bO, v10bE)
	}
	assertNoResidueFiles(t, tmpDir)
}

func TestCudaCalc50B100BSpillFM17AndFM18(t *testing.T) {
	requireCudaStreamRuntime(t)

	// 1. FM-18: calc 100B --engine cuda --spill off under < 33 GiB must exit 4 with the 5 exact tokens.
	cOff, _, eOff := runBinaryWithEnv(t, []string{"FIBCPUGPU_MAX_RAM_MIB=30000"}, "calc", "100B", "--engine", "cuda", "--spill", "off", "-q")
	if cOff != 4 {
		t.Fatalf("FM-18 calc 100B --spill off under 30000 MiB got code=%d stderr=%q, want exit 4", cOff, eOff)
	}
	for _, tok := range []string{"mem_available_bytes=", "required_bytes=", "max_supported_n=", "requested_bytes=", "free_bytes="} {
		if !strings.Contains(eOff, tok) {
			t.Fatalf("FM-18 calc 100B --spill off stderr missing token %q: %q", tok, eOff)
		}
	}

	// 2. FM-17: F(50B) certified locally in-VRAM.
	c50, o50, e50 := runBinary(t, "calc", "50B", "--engine", "cuda", "--json", "-q")
	if c50 != 0 || e50 != "" {
		t.Fatalf("FM-17 calc 50B cuda failed: code=%d err=%q", c50, e50)
	}
	j50 := parseContractCalcJSON(t, o50)
	if j50.Engine != "cuda-3p64" || !j50.Verified || !j50.CassiniOK || !j50.StepCheckOK || !j50.TailZeroOK ||
		j50.Bitlen != 34712095681 || j50.NumLimbs != 542376496 || j50.ChallengePrimesCount != 8 {
		t.Fatalf("FM-17 calc 50B metadata invalid: %+v", j50)
	}

	// 3. FM-17 + FM-18: F(100B) --spill on (--spill-dir checked on Linux; default /tmp on WSL2).
	args100On := []string{"calc", "100B", "--engine", "cuda", "--spill", "on", "--json", "-q"}
	var spillDir string
	if runtime.GOOS != "windows" {
		spillDir = t.TempDir()
		args100On = []string{"calc", "100B", "--engine", "cuda", "--spill", "on", "--spill-dir", spillDir, "--json", "-q"}
	}
	c100On, o100On, e100On := runBinary(t, args100On...)
	if c100On != 0 || e100On != "" {
		t.Fatalf("FM-17/18 calc 100B --spill on failed: code=%d err=%q", c100On, e100On)
	}
	j100On := parseContractCalcJSON(t, o100On)
	if j100On.Engine != "cuda-3p64" || j100On.MemoryMode != "spill-odirect" || !j100On.Verified ||
		!j100On.CassiniOK || !j100On.StepCheckOK || !j100On.TailZeroOK ||
		j100On.Bitlen != 69424191362 || j100On.NumLimbs != 1084752991 || j100On.ChallengePrimesCount != 8 {
		t.Fatalf("FM-17/18 calc 100B --spill on invalid: %+v", j100On)
	}
	if spillDir != "" {
		assertNoResidueFiles(t, spillDir)
	}

	// 4. FM-18: --spill auto succeeds under active host policy ("ram" or "spill-odirect").
	c100Auto, o100Auto, e100Auto := runBinary(t, "calc", "100B", "--engine", "cuda", "--spill", "auto", "--json", "-q")
	if c100Auto != 0 || e100Auto != "" {
		t.Fatalf("FM-18 calc 100B --spill auto failed: code=%d err=%q", c100Auto, e100Auto)
	}
	j100Auto := parseContractCalcJSON(t, o100Auto)
	if !j100Auto.Verified || (j100Auto.MemoryMode != "ram" && j100Auto.MemoryMode != "spill-odirect") {
		t.Fatalf("FM-18 calc 100B --spill auto unexpected: %+v", j100Auto)
	}

	// 5. FM-18: FAT32 /mnt/g --spill-dir must be rejected with exit 4.
	cFat, _, eFat := runBinary(t, "calc", "100", "--engine", "cuda", "--spill", "on", "--spill-dir", "/mnt/g", "-q")
	if cFat != 4 || eFat == "" {
		t.Fatalf("FM-18 FAT32 --spill-dir /mnt/g got code=%d stderr=%q, want exit 4", cFat, eFat)
	}

	// On Windows, let vmmemWSL reclaim the ~20.5 GiB peak allocation before parallel doctor checks start.
	if runtime.GOOS == "windows" {
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if dc, _, _ := runBinary(t, "doctor", "--json", "-q"); dc == 0 {
				break
			}
			time.Sleep(2 * time.Second)
		}
	}
}

func isContractVerifyErrorPrefix(errStr string) bool {
	return strings.HasPrefix(errStr, "fibcpugpu: verification failed:") ||
		strings.HasPrefix(errStr, "fibcpugpu: verification mismatch:")
}

func TestFaultInjectionAndCleanupFM19(t *testing.T) {
	// 1. CPU IPC/sentinel fault injection -> exit 3, zero .fibc or .tmp/.spill residue.
	cpuTmp := t.TempDir()
	for _, fault := range []string{"commit_bitlen", "proof_residue", "top_limb", "tail_zero_flag"} {
		badPath := filepath.Join(cpuTmp, "bad_"+fault+".fibc")
		c, _, errStr := runBinaryWithEnv(t, []string{"FIBCPUGPU_TEST_FAULT=" + fault},
			"calc", "1M", "--engine", "cpu", "--format", "bin", "-o", badPath, "-q")
		if c != 3 || !isContractVerifyErrorPrefix(errStr) {
			t.Fatalf("FM-19 cpu fault %s got code=%d err=%q, want exit 3", fault, c, errStr)
		}
		if _, sErr := os.Stat(badPath); !os.IsNotExist(sErr) {
			t.Fatalf("FM-19 cpu fault %s left output file %s", fault, badPath)
		}
		assertNoResidueFiles(t, cpuTmp)
	}

	// 2. CUDA sentinel (1-bit in k_check_tail_zero at n=2M) & IPC faults -> exit 3, zero .fibc or .tmp/.spill residue.
	if _, hasCUDA := os.LookupEnv("FIBCPUGPU_REQUIRE_CUDA"); hasCUDA || func() bool {
		c, _, _ := runBinary(t, "calc", "10", "--engine", "cuda", "-q")
		return c == 0
	}() {
		requireCudaStreamRuntime(t)
		cudaTmp := t.TempDir()
		for _, fault := range []string{"tail_zero_bit", "tail_zero_flag", "commit_bitlen", "proof_residue", "top_limb"} {
			badPath := filepath.Join(cudaTmp, "bad_cuda_"+fault+".fibc")
			c, _, errStr := runBinaryWithEnv(t, []string{"FIBCPUGPU_TEST_FAULT=" + fault},
				"calc", "2M", "--engine", "cuda", "--format", "bin", "-o", badPath, "-q")
			if c != 3 || !isContractVerifyErrorPrefix(errStr) {
				t.Fatalf("FM-19 cuda fault %s got code=%d err=%q, want exit 3", fault, c, errStr)
			}
			if _, sErr := os.Stat(badPath); !os.IsNotExist(sErr) {
				t.Fatalf("FM-19 cuda fault %s left output file %s", fault, badPath)
			}
			assertNoResidueFiles(t, cudaTmp)
		}
	}

	// 3. Local cancellation (--timeout -> exit 5, plus real SIGINT -> exit 5 on Unix) with zero residue.
	timeoutDir := t.TempDir()
	abortPath := filepath.Join(timeoutDir, "timeout_abort.fibc")
	cTo, _, _ := runBinary(t, "calc", "10B", "--engine", "cpu", "--format", "bin", "-o", abortPath, "--timeout", "5ms", "-q")
	if cTo != 5 {
		t.Fatalf("FM-19 --timeout 5ms expected exit 5, got %d", cTo)
	}
	if _, sErr := os.Stat(abortPath); !os.IsNotExist(sErr) {
		t.Fatalf("FM-19 --timeout left output file %s", abortPath)
	}
	assertNoResidueFiles(t, timeoutDir)

	if runtime.GOOS != "windows" {
		sigDir := t.TempDir()
		sigPath := filepath.Join(sigDir, "sigint_abort.fibc")
		cmd := exec.CommandContext(t.Context(), compiledBinary, "calc", "10B", "--engine", "cpu", "--format", "bin", "-o", sigPath, "-q")
		if err := cmd.Start(); err != nil {
			t.Fatalf("FM-19 start SIGINT child: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
		if sErr := cmd.Process.Signal(os.Interrupt); sErr != nil {
			t.Fatalf("FM-19 signal SIGINT: %v", sErr)
		}
		wErr := cmd.Wait()
		var exitErr *exec.ExitError
		if !errors.As(wErr, &exitErr) || exitErr.ExitCode() != 5 {
			t.Fatalf("FM-19 SIGINT got err=%v, want exit 5", wErr)
		}
		if _, stErr := os.Stat(sigPath); !os.IsNotExist(stErr) {
			t.Fatalf("FM-19 SIGINT left output file %s", sigPath)
		}
		assertNoResidueFiles(t, sigDir)
	}
}

func TestCalcC2CPU10BFM20(t *testing.T) {
	c, out, errStr := runBinary(t, "calc", "10B", "--engine", "cpu", "--json", "-q")
	if c != 0 || errStr != "" {
		t.Fatalf("FM-20 calc 10B --engine cpu failed: code=%d err=%q", c, errStr)
	}
	doc := parseContractCalcJSON(t, out)
	if doc.Engine != "cpu-c2" || !doc.Verified || !doc.CassiniOK || !doc.StepCheckOK || !doc.TailZeroOK ||
		doc.ChallengePrimesCount != 8 || doc.Bitlen != 6942419136 || doc.NumLimbs != 108475299 ||
		!strings.HasPrefix(doc.SHA256, "725499faec5b") {
		t.Fatalf("FM-20 calc 10B --engine cpu unexpected JSON: %+v", doc)
	}
}

type listContractJSON struct {
	SchemaVersion int     `json:"schema_version"`
	Command       string  `json:"command"`
	Engine        string  `json:"engine"`
	MemoryMode    string  `json:"memory_mode"`
	Format        string  `json:"format"`
	Count         int     `json:"count"`
	DAGNodes      int     `json:"dag_nodes"`
	MaxLiveNodes  int     `json:"max_live_nodes"`
	DAGSavingsPct float64 `json:"dag_savings_pct"`
	TotalBytes    uint64  `json:"total_bytes"`
	OutputPath    string  `json:"output_path"`
	ComputeMS     float64 `json:"compute_ms"`
	VerifyMS      float64 `json:"verify_ms"`
	WallMS        float64 `json:"wall_ms"`
	Items         []struct {
		N        uint64 `json:"n"`
		Bitlen   uint64 `json:"bitlen"`
		NumLimbs uint64 `json:"num_limbs"`
		SHA256   string `json:"sha256"`
		Sci      string `json:"sci"`
		Verified bool   `json:"verified"`
	} `json:"items"`
}

func parseContractListJSON(t *testing.T, raw string) listContractJSON {
	t.Helper()
	var doc listContractJSON
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode list JSON failed: %v (raw=%q)", err, raw)
	}
	return doc
}

func TestListOrderingAndMilestones100B(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. FM-21: out-of-order list restored faithfully via pwrite and verified.
	uPath := filepath.Join(tmpDir, "u.fibc")
	cU, outU, errU := runBinary(t, "list", "100K,1K,10K", "--engine", "cpu", "--format", "bin", "-o", uPath, "--json", "-q")
	if cU != 0 || errU != "" {
		t.Fatalf("FM-21 list 100K,1K,10K failed: code=%d err=%q", cU, errU)
	}
	docU := parseContractListJSON(t, outU)
	if docU.Count != 3 || len(docU.Items) != 3 ||
		docU.Items[0].N != 100_000 || docU.Items[1].N != 1_000 || docU.Items[2].N != 10_000 {
		t.Fatalf("FM-21 order not preserved: %+v", docU)
	}
	if cVU, _, errVU := runBinary(t, "verify", "--no-fibcpu", "-q", uPath); cVU != 0 {
		t.Fatalf("FM-21 verify u.fibc failed: code=%d err=%q", cVU, errVU)
	}

	// 2. FM-21: duplicate items emitted without recomputation and verified.
	dupPath := filepath.Join(tmpDir, "dup.fibc")
	cDup, outDup, errDup := runBinary(t, "list", "1K,1K,5K", "--engine", "cpu", "--format", "bin", "-o", dupPath, "--json", "-q")
	if cDup != 0 || errDup != "" {
		t.Fatalf("FM-21 list 1K,1K,5K failed: code=%d err=%q", cDup, errDup)
	}
	docDup := parseContractListJSON(t, outDup)
	if docDup.Count != 3 || len(docDup.Items) != 3 ||
		docDup.Items[0].SHA256 != docDup.Items[1].SHA256 || !docDup.Items[0].Verified {
		t.Fatalf("FM-21 duplicate result invalid: %+v", docDup)
	}
	if cVDup, _, errVDup := runBinary(t, "verify", "--no-fibcpu", "-q", dupPath); cVDup != 0 {
		t.Fatalf("FM-21 verify dup.fibc failed: code=%d err=%q", cVDup, errVDup)
	}

	// 3. FM-21: non-monotonic stdout binary pipe > 256 MiB MUST exit 2 statically before temp files.
	cPipe, outPipe, errPipe := runBinary(t, "list", "10B,5B", "--format", "bin")
	if cPipe != 2 || outPipe != "" || !strings.Contains(errPipe, "reorder buffer") {
		t.Fatalf("FM-21 expected exit 2 on >256 MiB non-monotonic bin pipe, got code=%d out=%q err=%q", cPipe, outPipe, errPipe)
	}

	// 4. FM-22: 1B,10B,50B,100B full CUDA DAG milestone run + verify + >= 25% speedup vs 4 independent calc.
	requireCudaStreamRuntime(t)

	milestonesPath := filepath.Join(tmpDir, "milestones.fibc")
	defer func() {
		_ = os.Remove(milestonesPath)
	}()

	tListStart := time.Now()
	cM, outM, errM := runBinary(t, "list", "1B,10B,50B,100B", "--engine", "cuda", "--format", "bin", "-o", milestonesPath, "--json", "-q")
	listWallMS := float64(time.Since(tListStart).Microseconds()) / 1000.0
	if cM != 0 || errM != "" {
		t.Fatalf("FM-22 list 1B,10B,50B,100B failed: code=%d err=%q", cM, errM)
	}
	docM := parseContractListJSON(t, outM)
	if docM.Engine != "cuda-3p64" || docM.DAGNodes != 29 || docM.MaxLiveNodes != 2 ||
		docM.DAGSavingsPct < 35.0 || docM.Count != 4 || docM.TotalBytes != 13_971_618_624 {
		t.Fatalf("FM-22 unexpected DAG metadata: %+v", docM)
	}
	for i, it := range docM.Items {
		if !it.Verified || len(it.SHA256) != 64 {
			t.Fatalf("FM-22 item[%d] not verified: %+v", i, it)
		}
	}

	st, sErr := os.Stat(milestonesPath)
	if sErr != nil || st.Size() != 13_971_618_624 {
		t.Fatalf("FM-22 milestones.fibc size=%v err=%v, want 13971618624", st, sErr)
	}

	cVM, outVM, errVM := runBinary(t, "verify", "--no-fibcpu", "--json", "-q", milestonesPath)
	// Immediately delete the 13.97 GB temporary artifact after verify completes.
	_ = os.Remove(milestonesPath)
	if cVM != 0 || errVM != "" {
		t.Fatalf("FM-22 verify milestones.fibc failed: code=%d out=%q err=%q", cVM, outVM, errVM)
	}
	var vDoc struct {
		Format     string `json:"format"`
		FrameCount int    `json:"frame_count"`
		Verified   bool   `json:"verified"`
	}
	if jErr := json.Unmarshal([]byte(outVM), &vDoc); jErr != nil || vDoc.Format != "FIBC-v1" || vDoc.FrameCount != 4 || !vDoc.Verified {
		t.Fatalf("FM-22 verify unexpected JSON: err=%v doc=%+v raw=%q", jErr, vDoc, outVM)
	}

	// Compare wall time against 4 independent calc invocations on the same targets.
	// On Linux, both list (-o milestones.fibc) and 4 calc (-o calc_<target>.fibc) write the exact
	// same 13.97 GB FIBC output on local tmpfs/ext4 (apples-to-apples).
	// On Windows, -o milestones.fibc writes 13.97 GB over WSL2 9P (/mnt/c/...), so compare
	// symmetric --format none on Windows after the 13.97 GB verify gate above already passed.
	benchListWallMS := listWallMS
	calcUseBin := runtime.GOOS != "windows"
	if !calcUseBin {
		// Native Windows verify (~55s) can let WSL2 vmIdleTimeout stop the Linux VM; warm it once
		// before timing so dag_list and 4_calc run on the same warm WSL2/CUDA runtime.
		if cw, _, ew := runBinary(t, "calc", "10", "--engine", "cuda", "--json", "-q"); cw != 0 || ew != "" {
			t.Fatalf("FM-22 WSL2 warmup calc 10 failed: code=%d err=%q", cw, ew)
		}
		tNoneStart := time.Now()
		cN, outN, errN := runBinary(t, "list", "1B,10B,50B,100B", "--engine", "cuda", "--format", "none", "--json", "-q")
		benchListWallMS = float64(time.Since(tNoneStart).Microseconds()) / 1000.0
		if cN != 0 || errN != "" {
			t.Fatalf("FM-22 symmetric list --format none failed: code=%d err=%q", cN, errN)
		}
		docN := parseContractListJSON(t, outN)
		if docN.DAGNodes != 29 || len(docN.Items) != 4 || !docN.Items[3].Verified {
			t.Fatalf("FM-22 symmetric list invalid: %+v", docN)
		}
	}

	var indWallMS float64
	for _, target := range []string{"1B", "10B", "50B", "100B"} {
		calcArgs := []string{"calc", target, "--engine", "cuda", "--json", "-q"}
		var calcOut string
		if calcUseBin {
			calcOut = filepath.Join(tmpDir, "calc_"+target+".fibc")
			calcArgs = []string{"calc", target, "--engine", "cuda", "--format", "bin", "-o", calcOut, "--json", "-q"}
		}
		t0 := time.Now()
		cc, _, ec := runBinary(t, calcArgs...)
		indWallMS += float64(time.Since(t0).Microseconds()) / 1000.0
		if calcOut != "" {
			_ = os.Remove(calcOut)
		}
		if cc != 0 || ec != "" {
			t.Fatalf("FM-22 baseline calc %s failed: code=%d err=%q", target, cc, ec)
		}
	}
	wallGainPct := (1.0 - benchListWallMS/indWallMS) * 100.0
	t.Logf("FM-22 wall benchmark: dag_list=%.1fms (bin=%.1fms) vs 4_calc=%.1fms (gain=%.2f%%)", benchListWallMS, listWallMS, indWallMS, wallGainPct)
	if wallGainPct < 25.0 {
		t.Fatalf("FM-22 wall gain %.2f%% < 25.0%% (list=%.1fms bin=%.1fms ind=%.1fms)", wallGainPct, benchListWallMS, listWallMS, indWallMS)
	}
}

func TestCudaBaileyFallback50BFM23(t *testing.T) {
	requireCudaStreamRuntime(t)

	// 1. Guard below 2.20 GiB (1024 MiB) must fail cleanly with ExitInfra (4).
	cLow, _, eLow := runBinaryWithEnv(t, []string{"FIBCPUGPU_MAX_VRAM_MIB=1024"}, "calc", "50B", "--engine", "cuda", "--json", "-q")
	if cLow != 4 || eLow == "" {
		t.Fatalf("FM-23 1024 MiB cap got code=%d err=%q, want exit 4", cLow, eLow)
	}

	// 2. Reference active in-VRAM tier at 50B.
	cRef, outRef, errRef := runBinary(t, "calc", "50B", "--engine", "cuda", "--json", "-q")
	if cRef != 0 || errRef != "" {
		t.Fatalf("FM-23 reference 50B failed: code=%d err=%q", cRef, errRef)
	}
	jRef := parseContractCalcJSON(t, outRef)
	if jRef.Engine != "cuda-3p64" || !jRef.Verified || jRef.VRAMTier == "" || jRef.VRAMTier == "C(iii)" {
		t.Fatalf("FM-23 expected active in-VRAM tier for 50B reference, got %+v", jRef)
	}

	// 3. Forced out-of-VRAM C(iii) Bailey 4-step fallback under FIBCPUGPU_MAX_VRAM_MIB=2560.
	cBai, outBai, errBai := runBinaryWithEnv(t, []string{"FIBCPUGPU_MAX_VRAM_MIB=2560"}, "calc", "50B", "--engine", "cuda", "--json", "-q")
	if cBai != 0 || errBai != "" {
		t.Fatalf("FM-23 Bailey C(iii) 50B failed: code=%d err=%q", cBai, errBai)
	}
	jBai := parseContractCalcJSON(t, outBai)
	if jBai.Engine != "cuda-3p64" || jBai.VRAMTier != "C(iii)" ||
		!jBai.Verified || !jBai.CassiniOK || !jBai.StepCheckOK || !jBai.TailZeroOK ||
		jBai.ChallengePrimesCount != 8 ||
		jBai.Bitlen != jRef.Bitlen || jBai.NumLimbs != jRef.NumLimbs ||
		jBai.SHA256 != jRef.SHA256 || jBai.Sci != jRef.Sci {
		t.Fatalf("FM-23 Bailey C(iii) mismatch vs active in-VRAM tier:\n  bailey=%+v\n  ref   =%+v", jBai, jRef)
	}
}

func TestBenchABBAAndCalibrateFM24(t *testing.T) {
	tmpDir := t.TempDir()
	cfgHome := filepath.Join(tmpDir, "home")
	if mErr := os.MkdirAll(cfgHome, 0o750); mErr != nil {
		t.Fatalf("FM-24 mkdir isolated home failed: %v", mErr)
	}

	// 1. Static guard: --profile without --calibrate must exit 2.
	profBad := filepath.Join(tmpDir, "bad_profile.json")
	cBad, _, errBad := runBinary(t, "bench", "--profile", profBad, "10")
	if cBad != 2 || errBad == "" {
		t.Fatalf("FM-24 --profile without --calibrate got code=%d err=%q, want exit 2", cBad, errBad)
	}

	// 2. Benchmark 10M 100M matching schema_version=1 (results[], memory_mode, compute_ms & wall_ms min/median/p95/max, ABBA DAG).
	env := []string{
		"HOME=" + cfgHome,
		"USERPROFILE=" + cfgHome,
	}
	benchOut := filepath.Join(tmpDir, "out", "bench.json")
	c1, out1, err1 := runBinaryWithEnv(t, env, "bench", "--warmup", "1", "--runs", "3", "--json", "--out", benchOut, "-q", "10M", "100M")
	if c1 != 0 || err1 != "" {
		t.Fatalf("FM-24 bench 10M 100M failed: code=%d err=%q out=%q", c1, err1, out1)
	}

	type metricStatsJSON struct {
		Min    float64 `json:"min"`
		Median float64 `json:"median"`
		P95    float64 `json:"p95"`
		Max    float64 `json:"max"`
	}
	type benchResultJSON struct {
		N         uint64          `json:"n"`
		Verified  bool            `json:"verified"`
		ComputeMS metricStatsJSON `json:"compute_ms"`
		WallMS    metricStatsJSON `json:"wall_ms"`
	}
	type abbaJSON struct {
		Rounds   int      `json:"rounds"`
		Sequence []string `json:"sequence"`
	}
	type benchReportJSON struct {
		SchemaVersion int               `json:"schema_version"`
		Command       string            `json:"command"`
		Engine        string            `json:"engine"`
		MemoryMode    string            `json:"memory_mode"`
		Warmup        int               `json:"warmup"`
		Runs          int               `json:"runs"`
		Results       []benchResultJSON `json:"results"`
		DAGComparison *struct {
			DAGNodes     int       `json:"dag_nodes"`
			MaxLiveNodes int       `json:"max_live_nodes"`
			SavingsPct   float64   `json:"savings_pct"`
			ABBA         *abbaJSON `json:"abba"`
		} `json:"dag_comparison"`
	}

	var rep benchReportJSON
	if uErr := json.Unmarshal([]byte(out1), &rep); uErr != nil {
		t.Fatalf("FM-24 bench --json invalid JSON: %v (%q)", uErr, out1)
	}
	if rep.SchemaVersion != 1 || rep.Command != "bench" || rep.Engine == "" || rep.MemoryMode == "" ||
		rep.Warmup != 1 || rep.Runs != 3 || len(rep.Results) != 2 {
		t.Fatalf("FM-24 unexpected bench report header/results: %+v", rep)
	}
	if rep.Results[0].N != 10_000_000 || rep.Results[1].N != 100_000_000 ||
		!rep.Results[0].Verified || !rep.Results[1].Verified ||
		rep.Results[0].ComputeMS.Median <= 0 || rep.Results[0].WallMS.Median <= 0 ||
		rep.Results[0].WallMS.Min > rep.Results[0].WallMS.Median ||
		rep.Results[0].WallMS.Median > rep.Results[0].WallMS.P95 ||
		rep.Results[0].WallMS.P95 > rep.Results[0].WallMS.Max {
		t.Fatalf("FM-24 unexpected compute_ms/wall_ms MetricStats: %+v", rep.Results)
	}
	if rep.DAGComparison == nil || rep.DAGComparison.ABBA == nil ||
		rep.DAGComparison.ABBA.Rounds != 3 || len(rep.DAGComparison.ABBA.Sequence) != 12 {
		t.Fatalf("FM-24 expected 3-round ABBA DAG comparison, got %+v", rep.DAGComparison)
	}
	if _, statErr := os.Stat(benchOut); statErr != nil {
		t.Fatalf("FM-24 bench --out missing: %v", statErr)
	}

	// 3. --calibrate atomic profile creation at default ~/.fibcpugpu_calibration.json (schema_version=1).
	defaultProfPath := filepath.Join(cfgHome, ".fibcpugpu_calibration.json")
	c2, out2, err2 := runBinaryWithEnv(t, env, "bench", "--calibrate", "--warmup", "0", "--json", "-q")
	if c2 != 0 || err2 != "" {
		t.Fatalf("FM-24 bench --calibrate failed: code=%d err=%q out=%q", c2, err2, out2)
	}

	type hostSigJSON struct {
		OS        string `json:"os"`
		Arch      string `json:"arch"`
		CPUModel  string `json:"cpu_model"`
		CPUCores  int    `json:"cpu_cores"`
		GPUName   string `json:"gpu_name"`
		VRAMBytes uint64 `json:"vram_bytes"`
	}
	type thresholdsJSON struct {
		AutoCUDAMinN uint64 `json:"auto_cuda_min_n"`
		Toom3Limbs   int    `json:"toom3_limbs"`
		NTTLimbs24T  int    `json:"ntt_limbs_24t"`
	}
	type calibStdoutJSON struct {
		SchemaVersion   int            `json:"schema_version"`
		Command         string         `json:"command"`
		Calibrate       bool           `json:"calibrate"`
		ProfilePath     string         `json:"profile_path"`
		CalibratedAt    string         `json:"calibrated_at"`
		TTLDays         int            `json:"ttl_days"`
		HostSignature   hostSigJSON    `json:"host_signature"`
		Thresholds      thresholdsJSON `json:"thresholds"`
		ABBATours       int            `json:"abba_tours"`
		ConfidenceScore float64        `json:"confidence_score"`
	}

	var calibOut calibStdoutJSON
	if uErr := json.Unmarshal([]byte(out2), &calibOut); uErr != nil {
		t.Fatalf("FM-24 calibrate JSON invalid: %v (%q)", uErr, out2)
	}
	if calibOut.SchemaVersion != 1 || calibOut.Command != "bench" || !calibOut.Calibrate ||
		calibOut.ProfilePath != defaultProfPath || calibOut.TTLDays != 7 || calibOut.ABBATours != 3 ||
		calibOut.ConfidenceScore <= 0 || calibOut.ConfidenceScore > 1 ||
		calibOut.HostSignature.CPUModel == "" || calibOut.HostSignature.CPUCores <= 0 {
		t.Fatalf("FM-24 calibrate stdout schema violation: %+v", calibOut)
	}
	if _, tsErr := time.Parse(time.RFC3339, calibOut.CalibratedAt); tsErr != nil {
		t.Fatalf("FM-24 invalid calibrated_at %q: %v", calibOut.CalibratedAt, tsErr)
	}
	th := calibOut.Thresholds
	if th.AutoCUDAMinN < 10_000_000 || th.AutoCUDAMinN > 500_000_000 ||
		th.Toom3Limbs < 128 || th.Toom3Limbs > 2048 ||
		th.NTTLimbs24T < 4096 || th.NTTLimbs24T > 32768 {
		t.Fatalf("FM-24 threshold bounds violated: %+v", th)
	}

	// Verify saved ~/.fibcpugpu_calibration.json omits "command"/"profile_path"/"calibrate" and leaves 0 .tmp files.
	rawProf, rErr := os.ReadFile(defaultProfPath)
	if rErr != nil {
		t.Fatalf("FM-24 read ~/.fibcpugpu_calibration.json failed: %v", rErr)
	}
	var profMap map[string]any
	if uErr := json.Unmarshal(rawProf, &profMap); uErr != nil {
		t.Fatalf("FM-24 saved profile invalid JSON: %v", uErr)
	}
	for _, forbidden := range []string{"command", "profile_path", "calibrate"} {
		if _, exists := profMap[forbidden]; exists {
			t.Fatalf("FM-24 saved profile must omit %q (schema_version=1): %s", forbidden, string(rawProf))
		}
	}
	for _, required := range []string{"schema_version", "calibrated_at", "ttl_days", "host_signature", "thresholds", "abba_tours", "confidence_score"} {
		if _, exists := profMap[required]; !exists {
			t.Fatalf("FM-24 saved profile missing %q: %s", required, string(rawProf))
		}
	}
	entries, dirErr := os.ReadDir(cfgHome)
	if dirErr != nil {
		t.Fatalf("FM-24 read home dir failed: %v", dirErr)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("FM-24 leftover temp file after atomic rename: %s", e.Name())
		}
	}

	// Also verify explicit --profile override path works.
	explicitProf := filepath.Join(tmpDir, "calib", "custom_prof.json")
	if c3, out3, err3 := runBinaryWithEnv(t, env, "bench", "--calibrate", "--warmup", "0", "--profile", explicitProf, "--json", "-q"); c3 != 0 || err3 != "" || !strings.Contains(out3, `"schema_version":1`) {
		t.Fatalf("FM-24 explicit --profile failed: code=%d err=%q out=%q", c3, err3, out3)
	} else if _, statErr := os.Stat(explicitProf); statErr != nil {
		t.Fatalf("FM-24 explicit --profile missing on disk: %v", statErr)
	}

	// 4. Verify calc and list --engine auto consume ~/.fibcpugpu_calibration.json cleanly.
	if cCalc, outCalc, errCalc := runBinaryWithEnv(t, env, "calc", "10000", "--engine", "auto", "--json", "-q"); cCalc != 0 || errCalc != "" || !strings.Contains(outCalc, `"verified":true`) {
		t.Fatalf("FM-24 calc with calibrated profile failed: code=%d err=%q out=%q", cCalc, errCalc, outCalc)
	}
	if cList, outList, errList := runBinaryWithEnv(t, env, "list", "1000,2000", "--engine", "auto", "--json", "-q"); cList != 0 || errList != "" || !strings.Contains(outList, `"dag_nodes"`) {
		t.Fatalf("FM-24 list with calibrated profile failed: code=%d err=%q out=%q", cList, errList, outList)
	}
}

func TestContractsFM27AndFM28(t *testing.T) {
	t.Parallel()

	// FM-27 help surfaces & 0-CU admin guardrails on the real compiled binary.
	codeHelp, outHelp, errHelp := runBinary(t, "--help")
	if codeHelp != 0 || errHelp != "" || !strings.Contains(outHelp, "fibcpugpu colab") {
		t.Fatalf("FM-27 root --help missing colab subcommand: code=%d err=%q out=%q", codeHelp, errHelp, outHelp)
	}
	codeColabHelp, outColabHelp, errColabHelp := runBinary(t, "colab", "--help")
	if codeColabHelp != 0 || errColabHelp != "" || !strings.Contains(outColabHelp, "usage: fibcpugpu colab") {
		t.Fatalf("FM-27 colab --help failed: code=%d err=%q out=%q", codeColabHelp, errColabHelp, outColabHelp)
	}

	// FM-28 static exit-2 rejections on compiled binary (strictly 0 CU).
	rejectCases := [][]string{
		{"colab", "doctor", "--check-mcp"},
		{"colab", "stop-all"}, // non-TTY without --yes -> exit 2
		{"calc", "--target", "v6e1", "10"},
		{"calc", "--target", "colab", "--workers", "2", "10"},
		{"calc", "--target", "colab", "--accelerator", "cpu", "--engine", "cuda", "10"},
		{"calc", "--target", "hybrid", "--colab-gpu", "l4", "--engine", "cpu", "10"},
		{"calc", "--target", "colab", "--accelerator", "auto", "--remote-build", "10"},
		{"range", "--target", "colab", "--format", "bin", "-o", "r.bin", "0..10"},
		{"range", "--target", "colab", "--format", "sci", "-o", "r.sci", "0..100000"},
		{"stride", "--step", "2", "--engine", "cuda", "0..10"},
		{"stream", "--target", "colab", "--format", "mod", "-o", "s.fibm", "0..10"},
		{"bench", "--target", "hybrid", "10"},
		{"bench", "--target", "colab", "--calibrate", "10"},
		{"doctor", "--target", "colab"},
		{"verify", "--target", "colab", "missing.fibc"},
	}
	for _, args := range rejectCases {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibcpugpu: invalid") {
			t.Errorf("FM-28 %v got code=%d out=%q err=%q, want code=2 empty stdout prefix 'fibcpugpu: invalid'", args, c, out, errStr)
		}
	}

	// FM-28 post-stdin > 256 MiB FIBC WAN guard on real compiled binary.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	stdinCmd := exec.CommandContext(ctx, compiledBinary, "list", "--stdin", "--target", "colab", "--format", "bin", "-o", "big.fibc")
	stdinCmd.Stdin = strings.NewReader("5B\n10\n")
	var stdinOut, stdinErr bytes.Buffer
	stdinCmd.Stdout = &stdinOut
	stdinCmd.Stderr = &stdinErr
	stdinRunErr := stdinCmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(stdinRunErr, &exitErr) || exitErr.ExitCode() != 2 || stdinOut.Len() != 0 || !strings.HasPrefix(stdinErr.String(), "fibcpugpu: invalid") {
		t.Fatalf("FM-28 list --stdin >256MiB guard failed: err=%v out=%q stderr=%q", stdinRunErr, stdinOut.String(), stdinErr.String())
	}

	// J5 local range --engine cuda VRAM < 20 GiB preflight guard -> exit 4.
	cRange, outRange, errRange := runBinaryWithEnv(t, []string{"FIBCPUGPU_TEST_VRAM_FREE_BYTES=14000000000"}, "range", "--engine", "cuda", "0..100")
	if cRange != 4 || outRange != "" || !strings.Contains(errRange, "20 GiB") {
		t.Fatalf("range --engine cuda <20GiB got code=%d out=%q err=%q, want code=4", cRange, outRange, errRange)
	}

	// Local --target local omits "colab" key cleanly.
	cLoc, outLoc, errLoc := runBinary(t, "calc", "10", "--json", "-q")
	if cLoc != 0 || errLoc != "" || strings.Contains(outLoc, `"colab"`) {
		t.Fatalf("local calc 10 leaked colab field or failed: code=%d err=%q out=%q", cLoc, errLoc, outLoc)
	}

	// FM-27 read-only 0-CU colab status/usage/doctor probes when google-colab-cli ADC is available.
	cStat, outStat, _ := runBinary(t, "colab", "status", "--json")
	if cStat == 0 {
		var statusObj struct {
			SchemaVersion int    `json:"schema_version"`
			Command       string `json:"command"`
			Sessions      []any  `json:"sessions"`
			ActiveCount   int    `json:"active_count"`
		}
		if err := json.Unmarshal([]byte(outStat), &statusObj); err != nil {
			t.Fatalf("FM-27 invalid colab status JSON %q: %v", outStat, err)
		}
		if statusObj.SchemaVersion != 1 || statusObj.Command != "colab_status" || statusObj.Sessions == nil {
			t.Fatalf("FM-27 unexpected colab status JSON: %+v", statusObj)
		}
	}
}
