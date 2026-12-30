package e2e_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var (
	sharedBinPath  string
	sharedBuildErr error
)

func TestMain(m *testing.M) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run())
	}

	dir, err := os.MkdirTemp("", "fibcalc-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot create build dir: %v\n", err)
		os.Exit(1)
	}

	binName := "fibcalc_e2e_test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	sharedBinPath = filepath.Join(dir, binName)

	cmd := exec.Command("go", "build", "-o", sharedBinPath, "./cmd/fibcalc")
	cmd.Dir = filepath.Clean(filepath.Join("..", ".."))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	sharedBuildErr = cmd.Run()

	code := m.Run()
	if rmErr := os.RemoveAll(dir); rmErr != nil {
		fmt.Fprintf(os.Stderr, "e2e: cannot remove %s: %v\n", dir, rmErr)
	}
	os.Exit(code)
}

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e: skipped in -short mode")
	}
}

func buildBinary(t *testing.T) string {
	t.Helper()
	if sharedBuildErr != nil {
		t.Fatalf("failed to build ./cmd/fibcalc: %v", sharedBuildErr)
	}
	return sharedBinPath
}

func runCLI(t *testing.T, bin string, extraEnv []string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if len(extraEnv) > 0 {
		cmd.Env = append(cmd.Env, extraEnv...)
	}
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
	t.Fatalf("exec %s %v failed without exit code: %v\nstderr=%s", bin, args, err, errBuf.String())
	return "", "", -1
}

func TestE2EVersionAndHelp(t *testing.T) {
	t.Parallel()
	skipShort(t)
	bin := buildBinary(t)

	for _, flagArg := range []string{"--version", "-version", "-V"} {
		out, errOut, code := runCLI(t, bin, nil, flagArg)
		if code != 0 {
			t.Fatalf("%s failed: code=%d stderr=%s", flagArg, code, errOut)
		}
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) != 5 {
			t.Fatalf("%s line count = %d, want 5:\n%s", flagArg, len(lines), out)
		}
		for i, prefix := range []string{"fibcalc ", "  Commit:", "  Built:", "  Go version:", "  OS/Arch:"} {
			if !strings.HasPrefix(lines[i], prefix) {
				t.Errorf("%s line %d = %q, want prefix %q", flagArg, i, lines[i], prefix)
			}
		}
	}

	for _, helpArg := range []string{"--help", "-h"} {
		out, errOut, code := runCLI(t, bin, nil, helpArg)
		if code != 0 {
			t.Fatalf("%s failed: code=%d out=%s", helpArg, code, out)
		}
		combined := out + errOut
		for _, want := range []string{"Usage:", "Flags:", "-n ", "-algo ", "-sequence ", "-verify ", "-cert-out "} {
			if !strings.Contains(combined, want) {
				t.Errorf("%s missing %q:\n%s", helpArg, want, combined)
			}
		}
	}
}

func TestE2EGoldenValuesAndSequences(t *testing.T) {
	t.Parallel()
	skipShort(t)
	bin := buildBinary(t)

	cases := []struct {
		n    string
		seq  string
		algo string
		want string
	}{
		{"0", "fib", "fast", "0"},
		{"0", "fib", "matrix", "0"},
		{"0", "fib", "all", "0"},
		{"0", "lucas", "fast", "2.000000e+00"},
		{"0", "pair", "all", "0\n2.000000e+00"},
		{"10", "fib", "fast", "5.500000e+01"},
		{"10", "lucas", "matrix", "1.230000e+02"},
		{"10", "pair", "all", "5.500000e+01\n1.230000e+02"},
		{"70", "fib", "fast", "1.903925e+14"},
		{"70", "lucas", "fast", "4.257306e+14"},
		{"70", "pair", "matrix", "1.903925e+14\n4.257306e+14"},
		{"100", "fib", "fast", "3.542248e+20"},
		{"100", "lucas", "matrix", "7.920708e+20"},
		{"100", "pair", "all", "3.542248e+20\n7.920708e+20"},
		{"1000", "fib", "all", "4.346656e+208"},
		{"1000", "lucas", "fast", "9.719418e+208"},
		{"1000", "pair", "matrix", "4.346656e+208\n9.719418e+208"},
	}

	for _, tc := range cases {
		t.Run(tc.n+"_"+tc.seq+"_"+tc.algo, func(t *testing.T) {
			t.Parallel()
			out, errOut, code := runCLI(t, bin, nil, "-n", tc.n, "-sequence", tc.seq, "-algo", tc.algo, "-format", "sci", "-q")
			if code != 0 {
				t.Fatalf("code=%d stderr=%s", code, errOut)
			}
			got := strings.TrimSpace(strings.ReplaceAll(out, "\r\n", "\n"))
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Non-quiet -algo all comparison table and -d -c metadata checks.
	out, errOut, code := runCLI(t, bin, nil, "-n", "100", "-algo", "all", "-sequence", "pair", "-d", "-c")
	if code != 0 {
		t.Fatalf("-algo all non-quiet failed: code=%d stderr=%s", code, errOut)
	}
	for _, want := range []string{"Comparison Summary", "Fast Doubling", "Matrix Exponentiation", "Global Status: Success", "F(100)", "L(100)"} {
		if !strings.Contains(out, want) {
			t.Errorf("-algo all output missing %q:\n%s", want, out)
		}
	}
}

func TestE2EListRangeAndOutputFormats(t *testing.T) {
	t.Parallel()
	skipShort(t)
	bin := buildBinary(t)
	tmpDir := t.TempDir()

	// -list 5 -format sci -q
	out, errOut, code := runCLI(t, bin, nil, "-list", "5", "-format", "sci", "-q")
	if code != 0 {
		t.Fatalf("-list 5 failed: code=%d stderr=%s", code, errOut)
	}
	wantSci5 := "0\n1.000000e+00\n1.000000e+00\n2.000000e+00\n3.000000e+00\n5.000000e+00\n"
	if out != wantSci5 {
		t.Errorf("-list 5 sci = %q, want %q", out, wantSci5)
	}

	// -range 10..12 -format sci -precision 3 -q
	out, errOut, code = runCLI(t, bin, nil, "-range", "10..12", "-format", "sci", "-precision", "3", "-q")
	if code != 0 {
		t.Fatalf("-range 10..12 failed: code=%d stderr=%s", code, errOut)
	}
	if out != "5.50e+01\n8.90e+01\n1.44e+02\n" {
		t.Errorf("-range 10..12 sci = %q", out)
	}

	// -list 0,10,93 -format bin -q (24 + 32 + 32 = 88 bytes)
	cmd := exec.CommandContext(t.Context(), bin, "-list", "0,10,93", "-format", "bin", "-q")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	binOut, runErr := cmd.Output()
	if runErr != nil {
		t.Fatalf("-list 0,10,93 bin failed: %v", runErr)
	}
	if len(binOut) != 88 || string(binOut[:4]) != "FIBC" {
		t.Fatalf("unexpected FIBC stream len=%d magic=%q", len(binOut), string(binOut[:min(4, len(binOut))]))
	}

	// -list 0..5 -o <file> (default format none -> bin)
	listBinPath := filepath.Join(tmpDir, "list.fibc")
	out, errOut, code = runCLI(t, bin, nil, "-list", "0..5", "-o", listBinPath)
	if code != 0 {
		t.Fatalf("-list -o failed: code=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "format=bin") {
		t.Errorf("-list -o summary missing format=bin:\n%s", out)
	}
	savedBin, readErr := os.ReadFile(listBinPath)
	if readErr != nil || len(savedBin) < 24 || string(savedBin[:4]) != "FIBC" {
		t.Fatalf("saved list bin unexpected: len=%d err=%v", len(savedBin), readErr)
	}

	// -range 0..2 -sequence pair -format sci -o <file>
	rangeSciPath := filepath.Join(tmpDir, "range_pair.sci")
	_, errOut, code = runCLI(t, bin, nil, "-range", "0..2", "-sequence", "pair", "-format", "sci", "-precision", "3", "-o", rangeSciPath, "-q")
	if code != 0 {
		t.Fatalf("-range -o sci failed: code=%d stderr=%s", code, errOut)
	}
	savedSci, readErr := os.ReadFile(rangeSciPath)
	if readErr != nil || string(savedSci) != "0\n2.00e+00\n1.00e+00\n1.00e+00\n1.00e+00\n3.00e+00\n" {
		t.Fatalf("saved range pair sci = %q, err=%v", string(savedSci), readErr)
	}

	// -format bin stdout for single F(100) (40 bytes)
	cmdBin := exec.CommandContext(t.Context(), bin, "-n", "100", "-algo", "fast", "-format", "bin", "-q")
	cmdBin.Env = append(os.Environ(), "NO_COLOR=1")
	singleBin, singleErr := cmdBin.Output()
	if singleErr != nil {
		t.Fatalf("-format bin single failed: %v", singleErr)
	}
	if len(singleBin) != 40 || string(singleBin[:4]) != "FIBC" || binary.LittleEndian.Uint64(singleBin[8:16]) != 100 {
		t.Fatalf("unexpected FIBC single frame len=%d", len(singleBin))
	}

	// -q -format none explicit leaves stdout strictly empty
	out, errOut, code = runCLI(t, bin, nil, "-n", "10", "-algo", "fast", "-q", "-format", "none")
	if code != 0 || out != "" {
		t.Fatalf("-q -format none explicit must leave stdout empty: code=%d out=%q stderr=%s", code, out, errOut)
	}

	// -machine + -progress-stderr with N >= 1_000_000
	out, errOut, code = runCLI(t, bin, nil, "-n", "1000000", "-algo", "fast", "-q", "-machine", "-progress-stderr")
	if code != 0 {
		t.Fatalf("-machine -progress-stderr failed: code=%d stderr=%s", code, errOut)
	}
	if strings.TrimSpace(out) == "" || !strings.Contains(errOut, "[worker] phase=doubling") {
		t.Errorf("expected sci stdout and [worker] stderr progress; out=%q stderr=%q", out, errOut)
	}

	// -o metadata report (-format none)
	metaPath := filepath.Join(tmpDir, "f50.txt")
	_, errOut, code = runCLI(t, bin, nil, "-n", "50", "-algo", "fast", "-o", metaPath, "-c")
	if code != 0 {
		t.Fatalf("-o metadata failed: code=%d stderr=%s", code, errOut)
	}
	metaBytes, readErr := os.ReadFile(metaPath)
	if readErr != nil || !strings.Contains(string(metaBytes), "F(50) ≈ 1.258627e+10") {
		t.Fatalf("metadata report unexpected: %q err=%v", string(metaBytes), readErr)
	}
}

func TestE2ECryptoFullCycleAndCompare(t *testing.T) {
	t.Parallel()
	skipShort(t)
	bin := buildBinary(t)
	dir := t.TempDir()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	privPath := filepath.Join(dir, "ed25519.key")
	pubPath := filepath.Join(dir, "ed25519.pub")
	if wErr := os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())), 0o600); wErr != nil {
		t.Fatalf("write priv key: %v", wErr)
	}
	if wErr := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)), 0o600); wErr != nil {
		t.Fatalf("write pub key: %v", wErr)
	}

	// 1. Fib v1.1 signed bin + cert -> verify .fibc & .cert.json & compare-cert
	fBin := filepath.Join(dir, "f500.fibc")
	fCert := filepath.Join(dir, "f500.cert.json")
	_, errOut, code := runCLI(t, bin, nil,
		"-n", "500", "-algo", "fast", "-format", "bin",
		"-o", fBin, "-cert-out", fCert, "-sign-key", privPath, "-merkle-chunk", "16M", "-precision", "34",
	)
	if code != 0 {
		t.Fatalf("fib signed emit failed: code=%d stderr=%s", code, errOut)
	}
	out, errOut, code := runCLI(t, bin, nil,
		"-verify", fBin, "-merkle-chunk", "16M", "-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", fCert,
	)
	if code != 0 || !strings.Contains(out, "VERIFIED_END_TO_END:") || !strings.Contains(out, "CERT_COMPARE: MATCH") {
		t.Fatalf("fib verify+compare failed: code=%d out=%s stderr=%s", code, out, errOut)
	}
	out, errOut, code = runCLI(t, bin, nil, "-verify", fCert, "-verify-pubkey", pubPath, "-require-ed25519")
	if code != 0 || !strings.Contains(out, "CERT_CONSISTENT_NOT_E2E_PROOF:") || !strings.Contains(out, "ed25519_verified=true") {
		t.Fatalf("fib cert verify failed: code=%d out=%s stderr=%s", code, out, errOut)
	}

	// 2. Lucas v1.2 signed .lucc + cert
	lBin := filepath.Join(dir, "l500.lucc")
	lCert := filepath.Join(dir, "l500.cert.json")
	_, errOut, code = runCLI(t, bin, nil,
		"-n", "500", "-sequence", "lucas", "-algo", "fast", "-format", "bin",
		"-o", lBin, "-cert-out", lCert, "-sign-key", privPath, "-merkle-chunk", "16M",
	)
	if code != 0 {
		t.Fatalf("lucas signed emit failed: code=%d stderr=%s", code, errOut)
	}
	out, errOut, code = runCLI(t, bin, nil,
		"-verify", lBin, "-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", lCert,
	)
	if code != 0 || !strings.Contains(out, "VERIFIED_END_TO_END:") || !strings.Contains(out, "sequence=lucas") || !strings.Contains(out, "CERT_COMPARE: MATCH") {
		t.Fatalf("lucas verify+compare failed: code=%d out=%s stderr=%s", code, out, errOut)
	}

	// 3. Pair v1.2 signed pair + cert
	pBin := filepath.Join(dir, "p500.pair")
	pCert := filepath.Join(dir, "p500.cert.json")
	_, errOut, code = runCLI(t, bin, nil,
		"-n", "500", "-sequence", "pair", "-algo", "matrix", "-format", "bin",
		"-o", pBin, "-cert-out", pCert, "-sign-key", privPath, "-merkle-chunk", "16M",
	)
	if code != 0 {
		t.Fatalf("pair signed emit failed: code=%d stderr=%s", code, errOut)
	}
	out, errOut, code = runCLI(t, bin, nil,
		"-verify", pBin, "-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", pCert,
	)
	if code != 0 || !strings.Contains(out, "VERIFIED_END_TO_END:") || !strings.Contains(out, "sequence=pair") || !strings.Contains(out, "CERT_COMPARE: MATCH") {
		t.Fatalf("pair verify+compare failed: code=%d out=%s stderr=%s", code, out, errOut)
	}

	// 4. Mismatch comparison -> exit 3
	f501Cert := filepath.Join(dir, "f501.cert.json")
	_, errOut, code = runCLI(t, bin, nil, "-n", "501", "-algo", "fast", "-precision", "34", "-cert-out", f501Cert, "-q")
	if code != 0 {
		t.Fatalf("f501 emit failed: code=%d stderr=%s", code, errOut)
	}
	out, _, code = runCLI(t, bin, nil, "-verify", fCert, "-compare-cert", f501Cert)
	if code != 3 || !strings.Contains(out, "CERT_COMPARE: MISMATCH") {
		t.Fatalf("compare mismatch expected exit 3 + MISMATCH, got code=%d out=%s", code, out)
	}

	// 5. Wrong public key -> exit 3
	wrongPub, _, genErr := ed25519.GenerateKey(rand.Reader)
	if genErr != nil {
		t.Fatalf("GenerateKey wrongPub: %v", genErr)
	}
	wrongPubPath := filepath.Join(dir, "wrong.pub")
	if wErr := os.WriteFile(wrongPubPath, []byte(hex.EncodeToString(wrongPub)), 0o600); wErr != nil {
		t.Fatalf("write wrongPub: %v", wErr)
	}
	_, _, code = runCLI(t, bin, nil, "-verify", fCert, "-verify-pubkey", wrongPubPath, "-require-ed25519")
	if code != 3 {
		t.Fatalf("wrong pubkey expected exit 3, got %d", code)
	}
}

func TestE2ETimeoutAndConfigRejections(t *testing.T) {
	t.Parallel()
	skipShort(t)
	bin := buildBinary(t)

	timeoutN := "999999999"
	if strconv.IntSize == 32 {
		timeoutN = "100000000"
	}
	_, _, code := runCLI(t, bin, nil, "-n", timeoutN, "-timeout", "1ms")
	if code != 2 {
		t.Fatalf("timeout expected exit 2, got %d", code)
	}

	exit4Cases := [][]string{
		{"--tui"},
		{"--tui-theme", "dark"},
		{"--calibrate"},
		{"--auto-calibrate"},
		{"--calibration-profile", "profile.json"},
		{"--profile-max-age", "1h"},
		{"--completion", "bash"},
		{"--algo", "fft"},
		{"-algo", "nonexistent"},
		{"-n", "-1"},
		{"-n", "010"},
		{"-n", "0x10"},
		{"-n", "abc"},
		{"-precision", "0"},
		{"-challenge-primes", "0"},
		{"-list", "10..5"},
		{"100"},
	}

	for _, args := range exit4Cases {
		out, errOut, gotCode := runCLI(t, bin, nil, args...)
		if gotCode != 4 {
			t.Errorf("args %v: got exit %d, want 4 (out=%q err=%q)", args, gotCode, out, errOut)
		}
	}

	// -machine early error emission on stderr
	_, errOut, code := runCLI(t, bin, nil, "-machine", "--tui")
	if code != 4 || !strings.Contains(errOut, "[error] code=ERR_USAGE exit=4 msg=") {
		t.Fatalf("-machine --tui: code=%d stderr=%q", code, errOut)
	}

	// Env override priority and malformed env rejection
	out, errOut, code := runCLI(t, bin, []string{"FIBCALC_N=12"}, "-q")
	if code != 0 || strings.TrimSpace(out) != "1.440000e+02" {
		t.Fatalf("FIBCALC_N=12 failed: code=%d out=%q stderr=%s", code, out, errOut)
	}
	out, errOut, code = runCLI(t, bin, []string{"FIBCALC_N=12"}, "-n", "10", "-q")
	if code != 0 || strings.TrimSpace(out) != "5.500000e+01" {
		t.Fatalf("CLI override over FIBCALC_N failed: code=%d out=%q stderr=%s", code, out, errOut)
	}
	_, _, code = runCLI(t, bin, []string{"FIBCALC_N=010"}, "-q")
	if code != 4 {
		t.Fatalf("malformed FIBCALC_N=010 expected exit 4, got %d", code)
	}
}
