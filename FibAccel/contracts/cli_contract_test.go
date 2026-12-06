// Package contracts_test runs black-box CLI contract tests against the compiled fibaccel binary.
package contracts_test

import (
	"bytes"
	"context"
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
	if envBin := os.Getenv("FIBACCEL_BIN"); envBin != "" {
		if info, err := os.Stat(envBin); err == nil && !info.IsDir() {
			compiledBinary = envBin
		}
	}
	if compiledBinary == "" {
		var err error
		tempDir, err = os.MkdirTemp("", "fibaccel-contracts-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "contracts setup: %v\n", err)
			os.Exit(1)
		}
		binName := "fibaccel"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		target := filepath.Join(tempDir, binName)
		buildCmd := exec.CommandContext(context.Background(), "go", "build", "-trimpath", "-o", target, "../cmd/fibaccel")
		if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
			fmt.Fprintf(os.Stderr, "build fibaccel for contracts: %v\n%s\n", bErr, string(out))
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

func TestRootHelpAndVersionContract(t *testing.T) {
	t.Parallel()

	const expectedRootUsage = "" +
		"usage: fibaccel run [OPTIONS] N\n" +
		"       fibaccel verify [OPTIONS] <file.fibc>\n" +
		"       fibaccel bench [OPTIONS] N [N...]\n" +
		"       fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]\n" +
		"       fibaccel --help | -h\n" +
		"       fibaccel --version | -V\n"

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

	versionRe := regexp.MustCompile(`^fibaccel \S+ \(\S+\)\n$`)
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
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibaccel: ") {
		t.Errorf("--version extra got code=%d stdout=%q stderr=%q, want code=2 empty stdout", code, stdout, stderr)
	}
}

func TestHelpPriorityContract(t *testing.T) {
	t.Parallel()

	code, stdout, stderr := runBinary(t, "colab", "badaction", "--help")
	if code != 0 || !strings.Contains(stdout, "usage: fibaccel colab") || stderr != "" {
		t.Errorf("colab badaction --help got code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	for _, args := range [][]string{
		{"--bogus", "--help"},
		{"bad", "--help"},
		{"run", "--", "-h"},
	} {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}
}

func TestStrictNAndD2ConstraintsContract(t *testing.T) {
	t.Parallel()

	invalidN := []string{"", "+5", "-1", "1_000", "1,000", "0x10", "1e8", " 5 ", "\u0663", "18446744073709551616"}
	for _, nArg := range invalidN {
		code, stdout, stderr := runBinary(t, "run", "--", nArg)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibaccel: ") {
			t.Errorf("invalid N %q got code=%d stdout=%q stderr=%q, want code=2 empty stdout", nArg, code, stdout, stderr)
		}
	}

	code2Cases := [][]string{
		{"run", "--target", "local", "--colab-config", "/tmp/c", "10"},
		{"run", "--target", "colab", "--accelerator", "t4", "10"},
		{"run", "--target", "colab", "--accelerator", "T4", "--engine", "cuda-cufft", "10"},
		{"run", "--target", "colab", "--accelerator", "cpu", "--engine", "auto", "--remote-build", "10"},
		{"run", "--fibgo-bin", "/tmp/fibcalc", "--no-fibgo", "10"},
		{"bench", "--export-bin", "x.fibc", "10"},
		{"verify", "/path/that/does/not/exist.fibc"},
		{"verify", t.TempDir()},
		{"colab", "stop-all"},
	}
	for _, args := range code2Cases {
		c, out, errStr := runBinary(t, args...)
		if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
			t.Errorf("args %v got code=%d stdout=%q stderr=%q, want code=2 empty stdout", args, c, out, errStr)
		}
	}

	// Verify --parity --no-fibgo on an existing regular file must exit 2.
	existing := filepath.Join(t.TempDir(), "sample.fibc")
	if err := os.WriteFile(existing, []byte("FIBC"), 0o600); err != nil {
		t.Fatalf("create sample file: %v", err)
	}
	c, out, errStr := runBinary(t, "verify", "--parity", "--no-fibgo", existing)
	if c != 2 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
		t.Errorf("verify --parity --no-fibgo got code=%d stdout=%q stderr=%q", c, out, errStr)
	}

	// J0 GPU auto preflight exits 4 (0 CU).
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "A100", "10")
	if c != 4 || out != "" || !strings.HasPrefix(errStr, "fibaccel: ") {
		t.Errorf("GPU auto J0 got code=%d stdout=%q stderr=%q, want code=4", c, out, errStr)
	}

	// L4 --high-mem warning behavior with and without -q.
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "L4", "--high-mem", "10")
	if c != 4 || out != "" || !strings.Contains(errStr, "[fibaccel] warning:") {
		t.Errorf("L4 --high-mem got code=%d stdout=%q stderr=%q, want code=4 with warning", c, out, errStr)
	}
	c, out, errStr = runBinary(t, "run", "--target", "colab", "--accelerator", "L4", "--high-mem", "-q", "10")
	if c != 4 || out != "" || strings.Contains(errStr, "[fibaccel] warning:") {
		t.Errorf("L4 --high-mem -q got code=%d stdout=%q stderr=%q, want code=4 without warning", c, out, errStr)
	}
}

func TestClosedStderrBehaviorContract(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		cmd := exec.CommandContext(t.Context(), compiledBinary, "--version")
		cmd.Stderr = nil
		out, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(out), "fibaccel ") {
			t.Fatalf("closed stderr --version failed on windows: %v out=%q", err, string(out))
		}
		return
	}

	cmd := exec.CommandContext(t.Context(), "sh", "-c", `"$1" --version 2>&-`, "sh", compiledBinary)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("2>&- --version failed: %v", err)
	}
	if !strings.HasPrefix(string(out), "fibaccel ") || strings.Contains(string(out), "\r") {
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
		Top18    string `json:"top18_digits"`
		Mod18    string `json:"mod10e18"`
	}
	if uErr := json.Unmarshal(rawVectors, &vectors); uErr != nil {
		t.Fatalf("unmarshal vectors.json: %v", uErr)
	}
	if len(vectors) != 6 {
		t.Fatalf("expected 6 vectors, got %d", len(vectors))
	}

	for _, vec := range vectors {
		code, stdout, stderr := runBinary(t, "verify", "--no-fibgo", "--json", "-q", vec.File)
		if code != 0 || stderr != "" {
			t.Fatalf("verify %s got code=%d stderr=%q", vec.File, code, stderr)
		}
		var got map[string]any
		if jErr := json.Unmarshal([]byte(stdout), &got); jErr != nil {
			t.Fatalf("verify %s invalid JSON %q: %v", vec.File, stdout, jErr)
		}
		if got["schema_version"] != float64(1) || got["verified"] != true ||
			got["sha256"] != vec.SHA256 || got["top18_digits"] != vec.Top18 ||
			got["mod10e18"] != vec.Mod18 || got["challenge_primes_count"] != float64(8) ||
			got["fibgo_cross_check"] != nil || got["parity_ok"] != nil {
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
	cCode, cOut, cErr := runBinary(t, "verify", "--no-fibgo", corruptPath)
	cLines := strings.Split(strings.TrimSuffix(cErr, "\n"), "\n")
	if cCode != 3 || cOut != "" || !strings.HasPrefix(cLines[len(cLines)-1], "fibaccel: ") {
		t.Errorf("corrupt fib_94 got code=%d out=%q err=%q, want code=3 empty stdout", cCode, cOut, cErr)
	}

	lowFlipped := append([]byte(nil), raw94...)
	lowFlipped[24] ^= 0x01
	lowCorruptPath := filepath.Join(t.TempDir(), "corrupt_94_low.fibc")
	if wErr := os.WriteFile(lowCorruptPath, lowFlipped, 0o600); wErr != nil {
		t.Fatalf("write low corrupt file: %v", wErr)
	}
	lCode, lOut, lErr := runBinary(t, "verify", "--no-fibgo", "-q", lowCorruptPath)
	if lCode != 3 || lOut != "" || !strings.HasPrefix(lErr, "fibaccel: ") {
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
		zCode, zOut, zStdErr := runBinary(t, "verify", "--no-fibgo", "-q", zstPath)
		if zCode != 0 || zStdErr != "" || !strings.Contains(zOut, "sha256=f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b\n") {
			t.Errorf("verify zst got code=%d out=%q err=%q", zCode, zOut, zStdErr)
		}

		truncPath := filepath.Join(zstDir, "trunc.fibc.zst")
		if wErr := os.WriteFile(truncPath, compressed[:len(compressed)-3], 0o600); wErr != nil {
			t.Fatalf("write truncPath: %v", wErr)
		}
		tCode, tOut, _ := runBinary(t, "verify", "--no-fibgo", truncPath)
		if tCode != 3 || tOut != "" {
			t.Errorf("verify truncated zst got code=%d out=%q, want 3 empty stdout", tCode, tOut)
		}
	}

	// Live FibGo parity verification via read-only temp build of ../FibGo/cmd/fibcalc.
	fibGoDir, absErr := filepath.Abs(filepath.Join("..", "..", "FibGo"))
	if absErr == nil {
		if _, stErr := os.Stat(filepath.Join(fibGoDir, "go.mod")); stErr == nil {
			tmpFibcalc := filepath.Join(t.TempDir(), "fibcalc")
			if runtime.GOOS == "windows" {
				tmpFibcalc += ".exe"
			}
			bCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibGoDir, "-o", tmpFibcalc, "./cmd/fibcalc")
			if bOut, bErr := bCmd.CombinedOutput(); bErr != nil {
				t.Fatalf("build read-only fibcalc: %v\n%s", bErr, string(bOut))
			}
			pCode, pOut, pErr := runBinary(t, "verify", "--parity", "--fibgo-bin", tmpFibcalc, "--json", "-q", "fib_94.fibc")
			if pCode != 0 || pErr != "" {
				t.Fatalf("verify --parity fib_94 got code=%d out=%q err=%q", pCode, pOut, pErr)
			}
			var decoded map[string]any
			if jErr := json.Unmarshal([]byte(pOut), &decoded); jErr != nil {
				t.Fatalf("invalid parity JSON %q: %v", pOut, jErr)
			}
			if decoded["parity_ok"] != true || decoded["fibgo_cross_check"] != true {
				t.Errorf("expected parity_ok=true and fibgo_cross_check=true, got %v", decoded)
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
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "fibaccel: ") {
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
	if doc.SchemaVersion != 1 || doc.Action != "doctor" || len(doc.Checks) != 6 {
		t.Fatalf("unexpected colab doctor payload: %+v", doc)
	}
	wantIDs := []string{"wsl", "colab_cli", "ssh_key", "adc_scopes", "sessions_usage", "wsl_build_tools"}
	for i, wantID := range wantIDs {
		if doc.Checks[i].ID != wantID {
			t.Errorf("check[%d].ID = %q, want %q", i, doc.Checks[i].ID, wantID)
		}
	}
	if code == 4 && !strings.HasPrefix(stderr, "fibaccel: ") {
		t.Errorf("colab doctor exit 4 stderr = %q, want fibaccel: prefix", stderr)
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
