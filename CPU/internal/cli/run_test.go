package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/arith"
	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failure")
}

type customCoderErr struct{ code string }

func (e customCoderErr) Error() string     { return "custom: " + e.code }
func (e customCoderErr) ErrorCode() string { return e.code }

func TestErrorCodesAndExitMapping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		err      error
		wantCode string
		wantExit int
	}{
		{"nil", nil, ErrCodeOK, ExitSuccess},
		{"deadline", context.DeadlineExceeded, ErrCodeTimeout, ExitErrorTimeout},
		{"canceled", context.Canceled, ErrCodeCanceled, ExitErrorCanceled},
		{"unaddressable mem", fib.MemoryError{Unaddressable: true}, ErrCodeUsage, ExitErrorConfig},
		{"preflight mem", fib.MemoryError{Requested: 2, Available: 1, Limit: 1}, ErrCodePreflightRAM, ExitErrorConfig},
		{"invalid fib option", fib.InvalidOptionError{Field: "Algo", Message: "bad"}, ErrCodeUsage, ExitErrorConfig},
		{"config error", NewConfigError("bad flag"), ErrCodeUsage, ExitErrorConfig},
		{"disk space", DiskSpaceError{Path: "out", RequiredBytes: 20, AvailableBytes: 10}, ErrCodePreflightDisk, ExitErrorConfig},
		{"mem limit parse", MemoryLimitParseError{Raw: "x", Cause: errors.New("bad")}, ErrCodePreflightRAM, ExitErrorConfig},
		{"index too large", IndexTooLargeError{N: 10, EstimateBytes: 99}, ErrCodeUsage, ExitErrorConfig},
		{"verify failed coder", customCoderErr{code: ErrCodeVerifyFailed}, ErrCodeVerifyFailed, ExitErrorMismatch},
		{"generic io", errors.New("io boom"), ErrCodeRuntimeIO, ExitErrorGeneric},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ErrorCodeFor(tc.err); got != tc.wantCode {
				t.Errorf("ErrorCodeFor = %q, want %q", got, tc.wantCode)
			}
			if got := ExitCodeFor(tc.err); got != tc.wantExit {
				t.Errorf("ExitCodeFor = %d, want %d", got, tc.wantExit)
			}
		})
	}

	wrapped := wrapCalculationFailure(context.DeadlineExceeded, 1000, fib.Options{
		ParallelThreshold: 16384,
		FFTThreshold:      0,
		StrassenThreshold: 1024,
	})
	var ce CalculationError
	if !errors.As(wrapped, &ce) || !ce.HasDiagnostic() {
		t.Fatalf("expected CalculationError with diagnostic, got %v", wrapped)
	}
	diag := ce.FormatDiagnostic()
	for _, want := range []string{"n=1000", "parallel_bits=16384", "fft_bits=auto", "strassen_bits=1024", "mem_est="} {
		if !strings.Contains(diag, want) {
			t.Errorf("FormatDiagnostic() = %q, missing %q", diag, want)
		}
	}
	if got := calculationDiagnostic(errors.New("plain")); got != "" {
		t.Errorf("unexpected diagnostic for plain error: %q", got)
	}
	if (CalculationError{}).Error() != "calculation error" || (CalculationError{}).FormatDiagnostic() != "" {
		t.Error("zero CalculationError contract mismatch")
	}

	if msg := (MemoryLimitParseError{Raw: "xyz", Cause: errors.New("bad")}).Error(); !strings.Contains(msg, "xyz") {
		t.Errorf("MemoryLimitParseError.Error() = %q", msg)
	}
	if msg := (IndexTooLargeError{N: 99, EstimateBytes: 1 << 30}).Error(); !strings.Contains(msg, "F(99)") {
		t.Errorf("IndexTooLargeError.Error() = %q", msg)
	}
	if msg := (DiskSpaceError{Path: "out.bin", RequiredBytes: 2048, AvailableBytes: 512}).Error(); !strings.Contains(msg, "insufficient disk space") {
		t.Errorf("DiskSpaceError.Error() = %q", msg)
	}
}

func TestPaletteClockAndAtomicFile(t *testing.T) {
	t.Parallel()

	pNo := newPalette(true)
	if pNo.primary != "" || pNo.reset != "" {
		t.Errorf("newPalette(true) must disable ANSI: %+v", pNo)
	}

	stamp := nowStamp()
	if d := stamp.since(); d < 0 {
		t.Errorf("clockStamp.since() = %v, want >= 0", d)
	}

	tmpDir := t.TempDir()
	if err := writeAtomicFile("", func(io.Writer) error { return errors.New("unused") }); err != nil {
		t.Fatalf("empty path writeAtomicFile: %v", err)
	}

	failPath := filepath.Join(tmpDir, "nested", "fail.bin")
	boom := errors.New("write aborted")
	if err := writeAtomicFile(failPath, func(io.Writer) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("writeAtomicFile err = %v, want %v", err, boom)
	}
	if _, err := os.Stat(failPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed writeAtomicFile left target behind: %v", err)
	}

	okPath := filepath.Join(tmpDir, "nested", "ok.bin")
	if err := writeAtomicFile(okPath, func(w io.Writer) error {
		_, wErr := w.Write([]byte("hello"))
		return wErr
	}); err != nil {
		t.Fatalf("writeAtomicFile success path: %v", err)
	}
	raw, err := os.ReadFile(okPath)
	if err != nil || string(raw) != "hello" {
		t.Fatalf("read written atomic file: %q, err=%v", raw, err)
	}

	scopedPath := filepath.Join(tmpDir, "scoped", "prof.out")
	f, closeFn, err := createScopedFile(scopedPath)
	if err != nil {
		t.Fatalf("createScopedFile: %v", err)
	}
	if _, err := f.WriteString("data"); err != nil {
		t.Fatalf("write scoped file: %v", err)
	}
	if err := closeFn(); err != nil {
		t.Fatalf("close scoped file: %v", err)
	}
	if _, _, err := createScopedFile(""); err == nil {
		t.Error("createScopedFile(\"\") should error")
	}
}

func TestPaletteNO_COLOR(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	p := newPalette(false)
	if p.primary != "" || p.success != "" || p.reset != "" {
		t.Fatalf("NO_COLOR=\"\" must disable ANSI colors: %+v", p)
	}
}

func TestLockedTextFormatsAndProgress(t *testing.T) {
	t.Parallel()

	t.Run("metadata reports fib, zero, lucas, pair", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := writeMetadataReport(&buf, fib.Result{Fib: arith.Nat{55}}, SequenceFib, 10, 100*time.Millisecond, "Fast Doubling", 7)
		if err != nil {
			t.Fatalf("writeMetadataReport fib: %v", err)
		}
		got := buf.String()
		for _, want := range []string{
			"# Fibonacci Calculation Result\n",
			"# Generated: ",
			"# Algorithm: Fast Doubling\n",
			"# Duration: 100ms\n",
			"# N: 10\n",
			"# Bits: 6\n",
			"# Digits: 2\n",
			"# Scientific: 5.500000e+01\n",
			"\nF(10) ≈ 5.500000e+01\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("fib report missing %q:\n%s", want, got)
			}
		}

		buf.Reset()
		if err := writeMetadataReport(&buf, fib.Result{}, SequenceFib, 0, 0, "Fast Doubling", 7); err != nil {
			t.Fatalf("writeMetadataReport zero: %v", err)
		}
		if !strings.Contains(buf.String(), "F(0) = 0\n") {
			t.Errorf("zero report unexpected:\n%s", buf.String())
		}

		buf.Reset()
		if err := writeMetadataReport(&buf, fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}}, SequencePair, 10, time.Millisecond, "Fast Doubling", 7); err != nil {
			t.Fatalf("writeMetadataReport pair: %v", err)
		}
		pairStr := buf.String()
		for _, want := range []string{
			"# Lucas/Fibonacci Calculation Result\n",
			"# Sequence: pair\n",
			"# Fib Bits: 6\n",
			"# Lucas Bits: 7\n",
			"F(10) ≈ 5.500000e+01\n",
			"L(10) ≈ 1.230000e+02\n",
		} {
			if !strings.Contains(pairStr, want) {
				t.Errorf("pair report missing %q:\n%s", want, pairStr)
			}
		}
	})

	t.Run("verify and compare reports", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		vr := &cert.VerifyResult{
			Status:                cert.StatusVerifiedEndToEnd,
			TargetKind:            "pair",
			Sequence:              SequencePair,
			Items:                 2,
			N:                     10,
			Bitlen:                6,
			Limbs:                 1,
			FIBCSHA256:            strings.Repeat("a", 64),
			BoundarySHA256:        strings.Repeat("b", 64),
			Sci:                   "5.500000e+01",
			LucasBitlen:           7,
			LucasLimbs:            1,
			LUCCSHA256:            strings.Repeat("c", 64),
			LucasBoundarySHA256:   strings.Repeat("d", 64),
			LucasSci:              "1.230000e+02",
			LucasMerkleRootSHA256: strings.Repeat("e", 64),
			LucasIdentityOK:       true,
			ChallengePrimesCount:  16,
			MerkleChunkBytes:      16 << 20,
			MerkleRootSHA256:      strings.Repeat("f", 64),
			MerkleVerified:        true,
			Ed25519Verified:       true,
			VerifyDuration:        12 * time.Millisecond,
			Notice:                "ok",
		}
		if err := writeVerifyReport(&buf, vr); err != nil {
			t.Fatalf("writeVerifyReport pair: %v", err)
		}
		for _, want := range []string{
			"VERIFIED_END_TO_END: kind=pair items=2 N=10 bitlen=6 limbs=1",
			"sequence=pair lucas_bitlen=7 lucas_limbs=1",
			"merkle_chunk_bytes=16777216 merkle_root_sha256=",
			"ed25519_verified=true",
		} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("verify report missing %q:\n%s", want, buf.String())
			}
		}

		buf.Reset()
		vrLucas := &cert.VerifyResult{
			Status:                cert.StatusCertConsistentNotE2E,
			TargetKind:            "cert",
			Sequence:              SequenceLucas,
			Items:                 1,
			N:                     10,
			LucasBitlen:           7,
			LucasLimbs:            1,
			LUCCSHA256:            strings.Repeat("c", 64),
			LucasBoundarySHA256:   strings.Repeat("d", 64),
			LucasSci:              "1.230000e+02",
			LucasMerkleRootSHA256: strings.Repeat("e", 64),
			LucasIdentityOK:       true,
			ChallengePrimesCount:  16,
			MerkleChunkBytes:      16 << 20,
			VerifyDuration:        5 * time.Millisecond,
		}
		if err := writeVerifyReport(&buf, vrLucas); err != nil {
			t.Fatalf("writeVerifyReport lucas: %v", err)
		}
		if !strings.Contains(buf.String(), "CERT_CONSISTENT_NOT_E2E_PROOF: kind=cert sequence=lucas") {
			t.Errorf("lucas verify report unexpected:\n%s", buf.String())
		}

		buf.Reset()
		rep := &cert.CompareReport{
			Match:                 false,
			Sequence:              SequenceFib,
			N:                     10,
			Bitlen:                6,
			Limbs:                 1,
			M1:                    55,
			M2:                    55,
			SharedChallengePrimes: 16,
			LeftCert:              &cert.TitanCertificate{Engine: "fibcalc-fast-doubling", SciPrecision: 7, Sci: "5.500000e+01"},
			RightCert:             &cert.TitanCertificate{Engine: "fibcalc-matrix-exponentiation"},
			Diffs:                 []cert.Diff{{Field: "bitlen", Left: "6", Right: "7"}},
		}
		if err := writeCompareReport(&buf, rep); err != nil {
			t.Fatalf("writeCompareReport: %v", err)
		}
		wantCmp := "CERT_COMPARE: MISMATCH (fibcalc-fast-doubling vs fibcalc-matrix-exponentiation)"
		wantDiff := "  DIFF bitlen             left=6 right=7\n"
		if !strings.Contains(buf.String(), wantCmp) || !strings.Contains(buf.String(), wantDiff) {
			t.Errorf("compare report unexpected:\n%s", buf.String())
		}
	})

	t.Run("machine error, stderr worker progress, displayProgress, and O(1) indicators", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		writeMachineError(&buf, ErrCodeUsage, ExitErrorConfig, errors.New("bad\n  flag"))
		if got := buf.String(); got != "[error] code=ERR_USAGE exit=4 msg=bad flag\n" {
			t.Errorf("writeMachineError = %q", got)
		}

		// StderrProgressReporter with deterministic thread-safe fake clock
		var clockMu sync.Mutex
		now := time.Unix(1000, 0)
		rep := newStderrProgressReporterWithClock(1_000_000, 200*time.Millisecond, func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		})
		advanceClock := func(d time.Duration) {
			clockMu.Lock()
			now = now.Add(d)
			clockMu.Unlock()
		}
		ch := make(chan progressUpdate, 8)
		var wg sync.WaitGroup
		var progBuf bytes.Buffer
		wg.Add(1)
		go rep.DisplayProgress(&wg, ch, 1, &progBuf)

		ch <- progressUpdate{calcIndex: 0, value: 0.1}
		advanceClock(50 * time.Millisecond) // throttled
		ch <- progressUpdate{calcIndex: 0, value: 0.2}
		advanceClock(250 * time.Millisecond) // emitted
		ch <- progressUpdate{calcIndex: 0, value: 0.5}
		ch <- progressUpdate{calcIndex: 0, value: 1.0}
		close(ch)
		wg.Wait()

		lines := strings.Split(strings.TrimSuffix(progBuf.String(), "\n"), "\n")
		if len(lines) < 2 {
			t.Fatalf("expected >= 2 worker progress lines, got %q", progBuf.String())
		}
		if !strings.HasPrefix(lines[0], "[worker] phase=doubling step=") || !strings.Contains(lines[len(lines)-1], "step=20/20 elapsed=") {
			t.Errorf("unexpected worker lines:\n%s", progBuf.String())
		}

		// displayProgress multi-calculator
		ch2 := make(chan progressUpdate, 4)
		var uiBuf bytes.Buffer
		wg.Add(1)
		go displayProgress(&wg, ch2, 2, &uiBuf)
		ch2 <- progressUpdate{calcIndex: 0, value: 1.0}
		ch2 <- progressUpdate{calcIndex: 1, value: 1.0}
		close(ch2)
		wg.Wait()
		if !strings.Contains(uiBuf.String(), "Avg progress: 100.00%") {
			t.Errorf("displayProgress output unexpected: %q", uiBuf.String())
		}

		// O(1) indicators + writeDisplayResult
		var dispBuf bytes.Buffer
		err := writeDisplayResult(
			fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}},
			SequencePair, 10, 10*time.Millisecond, true, true, true, 7, palette{}, &dispBuf,
		)
		if err != nil {
			t.Fatalf("writeDisplayResult: %v", err)
		}
		for _, want := range []string{"Result binary size: 6 bits.", "Throughput (bits)", "Doubling steps", "Golden ratio deviation", "Parity", "F(10) ≈ 5.500000e+01", "L(10) ≈ 1.230000e+02"} {
			if !strings.Contains(dispBuf.String(), want) {
				t.Errorf("writeDisplayResult missing %q:\n%s", want, dispBuf.String())
			}
		}

		// F(0), lucas, large comma formatting, duration & rate tiers, and calculation status
		dispBuf.Reset()
		_ = writeDisplayResult(fib.Result{}, SequenceFib, 0, 0, true, true, true, 7, palette{}, &dispBuf)
		_ = writeDisplayResult(fib.Result{Lucas: arith.Nat{123}}, SequenceLucas, 10, time.Second, false, false, true, 7, palette{}, &dispBuf)
		if !strings.Contains(dispBuf.String(), "F(0) = 0") || !strings.Contains(dispBuf.String(), "L(10) ≈") {
			t.Errorf("F(0)/Lucas display unexpected:\n%s", dispBuf.String())
		}
		if formatNumberString("") != "" || formatNumberString("-1234567") != "-1,234,567" {
			t.Error("formatNumberString edge cases failed")
		}
		if formatExecutionDuration(-5*time.Millisecond) != "-5ms" || formatExecutionDuration(math.MinInt64) == "" || formatExecutionDuration(2*time.Second) != "2s" {
			t.Error("formatExecutionDuration edge cases failed")
		}
		if formatBitsPerSecond(math.NaN()) != "0 bit/s" || formatBitsPerSecond(2e9) != "2.00 Gbit/s" || formatBitsPerSecond(2e6) != "2.00 Mbit/s" || formatBitsPerSecond(2e3) != "2.00 Kbit/s" || formatBitsPerSecond(500) != "500 bit/s" {
			t.Error("formatBitsPerSecond tiers failed")
		}
		if formatDigitsPerSecond(math.Inf(1)) != "0 digits/s" || formatDigitsPerSecond(2e9) != "2.00 G digits/s" || formatDigitsPerSecond(2e6) != "2.00 M digits/s" || formatDigitsPerSecond(2e3) != "2.00 K digits/s" || formatDigitsPerSecond(50) != "50 digits/s" {
			t.Error("formatDigitsPerSecond tiers failed")
		}

		var statusBuf bytes.Buffer
		if c := writeCalculationStatus(&statusBuf, context.DeadlineExceeded, time.Second, palette{}); c != ExitErrorTimeout {
			t.Errorf("timeout status code = %d", c)
		}
		if c := writeCalculationStatus(&statusBuf, context.Canceled, time.Second, palette{}); c != ExitErrorCanceled {
			t.Errorf("canceled status code = %d", c)
		}
		if !strings.Contains(statusBuf.String(), "Timeout") || !strings.Contains(statusBuf.String(), "Canceled") {
			t.Errorf("statusBuf unexpected:\n%s", statusBuf.String())
		}

		// progressLine, formatETA, capETA, and progressAggregator ETA
		var plBuf bytes.Buffer
		pl := newProgressLine(&plBuf)
		pl.draw("hello world")
		pl.draw("hi")
		pl.clear()
		if !strings.Contains(plBuf.String(), "\r") {
			t.Error("progressLine did not write carriage return")
		}
		for d, want := range map[time.Duration]string{
			0:                             "calculating...",
			500 * time.Millisecond:        "< 1s",
			5 * time.Second:               "5s",
			2*time.Minute + 5*time.Second: "2m5s",
			2 * time.Minute:               "2m",
			1*time.Hour + 5*time.Minute:   "1h5m",
			1 * time.Hour:                 "1h",
		} {
			if got := formatETA(d); got != want {
				t.Errorf("formatETA(%v) = %q, want %q", d, got, want)
			}
		}
		if capETA(0, 0.5) != 0 || capETA(1e-9, 0.1) != maxETADuration {
			t.Error("capETA bounds failed")
		}
		agg := newProgressAggregator(1)
		agg.startTime = time.Now().Add(-time.Second)
		agg.lastUpdate = time.Now().Add(-200 * time.Millisecond)
		agg.update(progressUpdate{calcIndex: 0, value: 0.5})
		agg.lastUpdate = time.Now().Add(-200 * time.Millisecond)
		agg.update(progressUpdate{calcIndex: 0, value: 0.75})
		if agg.getETA() <= 0 {
			t.Errorf("expected positive ETA from aggregator, got %v", agg.getETA())
		}
	})
}

func TestRunOutputMatrixAndAtomicCryptoRollback(t *testing.T) {
	t.Parallel()

	t.Run("output matrix none/bin/sci x -o x -q x FormatExplicit x fib/lucas/pair", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()

		// -q without -format emits sci\n (and F\nL\n for pair)
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-q"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || out.String() != "5.500000e+01\n" {
			t.Fatalf("-q implicit format: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-sequence", "pair", "-q"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || out.String() != "5.500000e+01\n1.230000e+02\n" {
			t.Fatalf("-q pair implicit: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		// -q -format none explicit leaves stdout strictly empty!
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-q", "-format", "none"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || out.Len() != 0 {
			t.Fatalf("-q -format none explicit must leave stdout empty: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		// -format bin to stdout for fib, lucas, pair
		out.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-format", "bin"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("-format bin fib code=%d err=%s", code, errBuf.String())
		}
		if n, limbs, err := fibc.ReadLimbs(bytes.NewReader(out.Bytes())); err != nil || n != 10 || len(limbs) != 1 || limbs[0] != 55 {
			t.Fatalf("FIBC stdout roundtrip failed: n=%d limbs=%v err=%v", n, limbs, err)
		}

		out.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-sequence", "lucas", "-format", "bin"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("-format bin lucas code=%d", code)
		}
		if n, limbs, err := fibc.ReadLucasLimbs(bytes.NewReader(out.Bytes())); err != nil || n != 10 || len(limbs) != 1 || limbs[0] != 123 {
			t.Fatalf("LUCC stdout roundtrip failed: n=%d limbs=%v err=%v", n, limbs, err)
		}

		// -format sci to stdout and -o with -format none/bin/sci
		out.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-format", "sci", "-precision", "4"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || out.String() != "5.500e+01\n" {
			t.Fatalf("-format sci stdout: code=%d out=%q", code, out.String())
		}

		metaPath := filepath.Join(tmpDir, "meta.txt")
		out.Reset()
		code = Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-o", metaPath}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || !strings.Contains(out.String(), "Result saved to:") {
			t.Fatalf("-o meta failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		metaBytes, err := os.ReadFile(metaPath)
		if err != nil || !strings.Contains(string(metaBytes), "F(10) ≈ 5.500000e+01") {
			t.Fatalf("meta file unexpected: %q err=%v", metaBytes, err)
		}
	})

	t.Run("1-pass crypto rollback on sign error and compare-cert rawStdout suppression", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()

		// Failing sign-key must leave neither -o nor -cert-out on disk.
		badBin := filepath.Join(tmpDir, "fail.fibc")
		badCert := filepath.Join(tmpDir, "fail.cert.json")
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), []string{
			"-n", "100", "-algo", "fast", "-format", "bin",
			"-o", badBin, "-cert-out", badCert, "-sign-key", filepath.Join(tmpDir, "missing.key"),
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitErrorMismatch {
			t.Fatalf("expected ExitErrorMismatch (3), got %d", code)
		}
		for _, p := range []string{badBin, badCert} {
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rollback failed: %s exists (%v)", p, err)
			}
		}

		// Valid Ed25519 key + 1-pass -cert-out + -o -format bin
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		privPath := filepath.Join(tmpDir, "ed25519.priv")
		pubPath := filepath.Join(tmpDir, "ed25519.pub")
		if err := os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())), 0o600); err != nil {
			t.Fatalf("write priv key: %v", err)
		}
		if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)), 0o600); err != nil {
			t.Fatalf("write pub key: %v", err)
		}

		okBin := filepath.Join(tmpDir, "ok.fibc")
		okCert := filepath.Join(tmpDir, "ok.cert.json")
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{
			"-n", "100", "-algo", "fast", "-format", "bin",
			"-o", okBin, "-cert-out", okCert, "-sign-key", privPath,
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("1-pass signed build failed: code=%d err=%s", code, errBuf.String())
		}

		// -compare-cert with -format sci (rawStdout=true) must NOT pollute stdout with CERT_COMPARE:
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{
			"-n", "100", "-algo", "fast", "-format", "sci",
			"-compare-cert", okCert, "-verify-pubkey", pubPath, "-require-ed25519",
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("compare-cert sci failed: code=%d err=%s", code, errBuf.String())
		}
		if strings.Contains(out.String(), "CERT_COMPARE:") {
			t.Errorf("CERT_COMPARE must be suppressed on rawStdout (-format sci):\n%s", out.String())
		}

		// -compare-cert with -format bin (rawStdout=true) must NOT pollute stdout with CERT_COMPARE:
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{
			"-n", "100", "-algo", "fast", "-format", "bin",
			"-compare-cert", okCert, "-verify-pubkey", pubPath, "-require-ed25519",
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("compare-cert bin failed: code=%d err=%s", code, errBuf.String())
		}
		if strings.Contains(out.String(), "CERT_COMPARE:") {
			t.Errorf("CERT_COMPARE must be suppressed on rawStdout (-format bin)")
		}

		// -cert-out + -o -format sci writes both separately
		sciOut := filepath.Join(tmpDir, "ok.sci")
		sciCert := filepath.Join(tmpDir, "ok_sci.cert.json")
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{
			"-n", "100", "-algo", "fast", "-format", "sci",
			"-o", sciOut, "-cert-out", sciCert,
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("cert-out + -o sci failed: code=%d err=%s", code, errBuf.String())
		}
		if _, err := os.Stat(sciOut); err != nil {
			t.Fatalf("missing sci output: %v", err)
		}

		// -progress-stderr with N >= 1_000_000 emits doubling + cert phases
		out.Reset()
		errBuf.Reset()
		cert1M := filepath.Join(tmpDir, "cert1m.json")
		code = Run(context.Background(), []string{
			"-n", "1000000", "-algo", "fast", "-q", "-progress-stderr", "-cert-out", cert1M,
		}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("1M progress-stderr failed: code=%d err=%s", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "[worker] phase=doubling") || !strings.Contains(errBuf.String(), "[worker] phase=cert step=1/1") {
			t.Errorf("expected doubling and cert worker progress lines in stderr:\n%s", errBuf.String())
		}
	})
}

func TestRunAlgoAllListAndVerify(t *testing.T) {
	t.Parallel()

	t.Run("--version, --help, and early parse error with -machine", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		if code := Run(context.Background(), []string{"--version"}, BuildInfo{Version: "1.2.3"}, &out, &errBuf); code != ExitSuccess || !strings.Contains(out.String(), "fibcalc 1.2.3") {
			t.Fatalf("--version failed: code=%d out=%q", code, out.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-h"}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || !strings.Contains(errBuf.String(), "Usage:") {
			t.Fatalf("-h failed: code=%d err=%q", code, errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-machine", "--tui"}, BuildInfo{}, &out, &errBuf); code != ExitErrorConfig || !strings.Contains(errBuf.String(), "[error] code=ERR_USAGE exit=4 msg=") {
			t.Fatalf("-machine --tui failed: code=%d err=%q", code, errBuf.String())
		}
	})

	t.Run("-algo all, -list/-range, and -verify", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()

		var out, errBuf bytes.Buffer
		code := Run(context.Background(), []string{"-n", "200", "-algo", "all", "-d", "-c"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("-algo all failed: code=%d err=%s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Comparison Summary") || !strings.Contains(out.String(), "Fast Doubling") || !strings.Contains(out.String(), "Matrix Exponentiation") {
			t.Errorf("-algo all output unexpected:\n%s", out.String())
		}

		// -list with -o and -format none defaults to bin, runs fast only, no -progress-stderr
		listBin := filepath.Join(tmpDir, "list.fibc")
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-list", "0..5", "-algo", "all", "-o", listBin, "-progress-stderr"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("-list -o failed: code=%d err=%s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "format=bin") || strings.Contains(errBuf.String(), "[worker]") {
			t.Errorf("-list output/stderr unexpected: out=%q err=%q", out.String(), errBuf.String())
		}

		// -range -sequence pair -format sci to stdout
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-range", "0..2", "-sequence", "pair", "-format", "sci", "-precision", "3"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("-range pair sci failed: code=%d err=%s", code, errBuf.String())
		}
		if out.String() != "0\n2.00e+00\n1.00e+00\n1.00e+00\n1.00e+00\n3.00e+00\n" {
			t.Errorf("-range pair sci stdout = %q", out.String())
		}

		// -verify on valid .fibc and missing file -> exit 3
		singleBin := filepath.Join(tmpDir, "f100.fibc")
		singleCert := filepath.Join(tmpDir, "f100.cert.json")
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-n", "100", "-algo", "fast", "-format", "bin", "-o", singleBin, "-cert-out", singleCert, "-q"}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess {
			t.Fatalf("build f100 failed: code=%d err=%s", code, errBuf.String())
		}

		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-verify", singleBin, "-compare-cert", singleCert}, BuildInfo{}, &out, &errBuf)
		if code != ExitSuccess || !strings.Contains(out.String(), "VERIFIED_END_TO_END:") || !strings.Contains(out.String(), "CERT_COMPARE: MATCH") {
			t.Fatalf("-verify -compare-cert failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), []string{"-verify", filepath.Join(tmpDir, "missing.fibc"), "-machine"}, BuildInfo{}, &out, &errBuf)
		if code != ExitErrorMismatch || !strings.Contains(errBuf.String(), "[error] code=ERR_VERIFY_FAILED exit=3") {
			t.Fatalf("-verify missing file: code=%d err=%q", code, errBuf.String())
		}
	})

	t.Run("mismatch, root error, and canceled context", func(t *testing.T) {
		t.Parallel()
		mismatchRes := []calcResult{
			{Name: "a", Res: fib.Result{Fib: arith.Nat{1}}},
			{Name: "b", Res: fib.Result{Fib: arith.Nat{2}}},
		}
		if !hasResultMismatch(mismatchRes) {
			t.Error("expected hasResultMismatch=true for divergent Fib")
		}
		lucasMismatch := []calcResult{
			{Name: "a", Res: fib.Result{Fib: arith.Nat{1}, Lucas: arith.Nat{3}}},
			{Name: "b", Res: fib.Result{Fib: arith.Nat{1}, Lucas: arith.Nat{4}}},
		}
		if !hasResultMismatch(lucasMismatch) {
			t.Error("expected hasResultMismatch=true for divergent Lucas")
		}
		var out, errBuf bytes.Buffer
		if code := presentSingle(mismatchRes, &mismatchRes[0], AppConfig{N: 1}, FormatNone, false, palette{}, &out, &errBuf); code != ExitErrorMismatch {
			t.Errorf("presentSingle mismatch code = %d, want 3", code)
		}

		_, rootErr := firstRootCalculationError([]calcResult{
			{Name: "a", Err: context.Canceled},
			{Name: "b", Err: context.DeadlineExceeded},
		})
		if !errors.Is(rootErr, context.DeadlineExceeded) {
			t.Errorf("firstRootCalculationError = %v, want DeadlineExceeded", rootErr)
		}

		// Canceled context produces ExitErrorCanceled (130) + Diagnostic:
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		out.Reset()
		errBuf.Reset()
		if code := Run(ctx, []string{"-n", "1000", "-algo", "fast"}, BuildInfo{}, &out, &errBuf); code != ExitErrorCanceled {
			t.Errorf("canceled Run = %d, want 130 (err=%s)", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "Diagnostic:") {
			t.Errorf("expected Diagnostic line on stderr:\n%s", errBuf.String())
		}
	})

	t.Run("preflight errors, list variants, pair/lucas certs, and compare mismatch", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()

		// Main smoke test
		if code := Main([]string{"--version"}, BuildInfo{}); code != ExitSuccess {
			t.Errorf("Main(--version) = %d, want 0", code)
		}

		// Preflight budget errors through Run
		for _, tc := range []struct {
			args []string
			code int
		}{
			{[]string{"-n", "10000000", "-memory-limit", "1M", "-machine"}, ExitErrorConfig},
			{[]string{"-n", "18446744073709551615", "-machine"}, ExitErrorConfig},
			{[]string{"-n", "10", "-memory-limit", "1G", "-algo", "fast", "-q"}, ExitSuccess},
		} {
			var o, e bytes.Buffer
			if got := Run(context.Background(), tc.args, BuildInfo{}, &o, &e); got != tc.code {
				t.Errorf("Run(%v) = %d, want %d (err=%s)", tc.args, got, tc.code, e.String())
			}
		}

		// List variants: none to stdout, sci to file, lucas/pair to file, matrix algo
		var out, errBuf bytes.Buffer
		if code := Run(context.Background(), []string{"-list", "1,3,5", "-algo", "matrix"}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || !strings.Contains(out.String(), "arbitrary list") {
			t.Errorf("list arbitrary none failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		listSciFile := filepath.Join(tmpDir, "list.sci")
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-list", "0..2", "-sequence", "lucas", "-format", "sci", "-o", listSciFile}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Errorf("list lucas sci to file failed: code=%d err=%q", code, errBuf.String())
		}
		listPairBin := filepath.Join(tmpDir, "list_pair.bin")
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-list", "0..2", "-sequence", "pair", "-format", "bin", "-o", listPairBin}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Errorf("list pair bin to file failed: code=%d err=%q", code, errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-list", "0..2", "-sequence", "lucas", "-format", "sci"}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || out.String() != "2.000000e+00\n1.000000e+00\n3.000000e+00\n" {
			t.Errorf("list lucas sci stdout failed: code=%d out=%q", code, out.String())
		}

		// Pair & Lucas certs + verify + compare mismatch
		pairBin := filepath.Join(tmpDir, "pair.bin")
		pairCert := filepath.Join(tmpDir, "pair.cert.json")
		lucasCert := filepath.Join(tmpDir, "lucas.cert.json")
		otherCert := filepath.Join(tmpDir, "other.cert.json")

		if code := Run(context.Background(), []string{"-n", "20", "-sequence", "pair", "-algo", "fast", "-format", "bin", "-o", pairBin, "-cert-out", pairCert}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Fatalf("pair cert failed: code=%d err=%q", code, errBuf.String())
		}
		if code := Run(context.Background(), []string{"-n", "20", "-sequence", "lucas", "-algo", "fast", "-cert-out", lucasCert}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Fatalf("lucas cert failed: code=%d err=%q", code, errBuf.String())
		}
		if code := Run(context.Background(), []string{"-n", "21", "-sequence", "pair", "-algo", "fast", "-cert-out", otherCert, "-q"}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Fatalf("other pair cert failed: code=%d err=%q", code, errBuf.String())
		}

		// Verify pair binary & lucas cert, then compare mismatch (N=20 vs N=21) -> exit 3
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-verify", pairBin}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || !strings.Contains(out.String(), "sequence=pair") {
			t.Errorf("verify pair bin failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-verify", lucasCert}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || !strings.Contains(out.String(), "sequence=lucas") {
			t.Errorf("verify lucas cert failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-verify", pairCert, "-compare-cert", otherCert, "-machine"}, BuildInfo{}, &out, &errBuf); code != ExitErrorMismatch || !strings.Contains(out.String(), "CERT_COMPARE: MISMATCH") {
			t.Errorf("compare mismatch expected exit 3: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-verify", pairCert, "-compare-cert", filepath.Join(tmpDir, "nope.cert.json")}, BuildInfo{}, &out, &errBuf); code != ExitErrorMismatch {
			t.Errorf("compare missing external cert expected exit 3, got %d", code)
		}

		// Display progress ticker path (non-quiet single run)
		out.Reset()
		errBuf.Reset()
		if code := Run(context.Background(), []string{"-n", "50", "-algo", "fast", "-d", "-v"}, BuildInfo{}, &out, &errBuf); code != ExitSuccess {
			t.Errorf("human UI run failed: code=%d err=%q", code, errBuf.String())
		}

		// Write error propagation on stdout
		if code := Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-q"}, BuildInfo{}, failingWriter{}, &errBuf); code != ExitErrorGeneric {
			t.Errorf("expected ExitErrorGeneric on failing stdout, got %d", code)
		}
		if code := Run(context.Background(), []string{"-verify", pairCert}, BuildInfo{}, failingWriter{}, &errBuf); code != ExitErrorGeneric {
			t.Errorf("expected ExitErrorGeneric on failing verify stdout, got %d", code)
		}
	})

	t.Run("additional branch coverage for display, progress, list, and errors", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()

		if formatThreshold(fib.ThresholdDisabled) != "disabled" {
			t.Error("formatThreshold(disabled)")
		}
		var emptyOut bytes.Buffer
		printExecutionMode(nil, palette{}, &emptyOut)
		if emptyOut.Len() != 0 {
			t.Error("printExecutionMode(nil) must write nothing")
		}
		if !strings.Contains((mismatchError{}).Error(), "inconsistency") {
			t.Error("mismatchError.Error()")
		}
		if newDiagnosticLogger("info", false, nil) == nil || newDiagnosticLogger("error", false, &emptyOut) == nil {
			t.Error("info/error log levels should return non-nil logger")
		}

		// Pair formatted output (bin & sci) and failing writers
		var pairBinBuf bytes.Buffer
		if err := writeFormattedOutput(&pairBinBuf, fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}}, 10, SequencePair, FormatBin, 7); err != nil {
			t.Fatalf("writeFormattedOutput pair bin: %v", err)
		}
		var pairSciBuf bytes.Buffer
		if err := writeFormattedOutput(&pairSciBuf, fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}}, 10, SequencePair, FormatSci, 4); err != nil {
			t.Fatalf("writeFormattedOutput pair sci: %v", err)
		}
		if pairSciBuf.String() != "5.500e+01\n1.230e+02\n" {
			t.Errorf("pair sci = %q", pairSciBuf.String())
		}
		for _, seq := range []string{SequenceFib, SequenceLucas, SequencePair} {
			for _, fmtMode := range []string{FormatBin, FormatSci} {
				if err := writeFormattedOutput(failingWriter{}, fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}}, 10, seq, fmtMode, 7); err == nil {
					t.Errorf("expected error writing %s/%s to failingWriter", seq, fmtMode)
				}
			}
		}

		// Write verify & compare reports to failingWriter
		vrSample := &cert.VerifyResult{
			Status: cert.StatusVerifiedEndToEnd, Sequence: SequencePair,
			MerkleRootSHA256: "a", LucasMerkleRootSHA256: "b", Ed25519Verified: true, Notice: "n",
		}
		if err := writeVerifyReport(failingWriter{}, vrSample); err == nil {
			t.Error("expected writeVerifyReport error")
		}
		vrSample.Sequence = SequenceLucas
		if err := writeVerifyReport(failingWriter{}, vrSample); err == nil {
			t.Error("expected writeLucasVerifyReport error")
		}
		if err := writeCompareReport(failingWriter{}, &cert.CompareReport{Match: true}); err == nil {
			t.Error("expected writeCompareReport error")
		}
		if certEngineOrDefault(nil, "fb") != "fb" {
			t.Error("certEngineOrDefault(nil)")
		}

		// Progress edge cases
		if newProgressAggregator(0) != nil {
			t.Error("newProgressAggregator(0) should be nil")
		}
		agg := newProgressAggregator(1)
		agg.update(progressUpdate{calcIndex: -1, value: 0.5})
		agg.update(progressUpdate{calcIndex: 0, value: math.NaN()})
		if progressBar(math.NaN(), 10) == "" || progressBar(2.0, 10) == "" || progressBar(0.5, 0) != "" {
			t.Error("progressBar edge cases failed")
		}
		if progressFractionToStep(0.5, 1) != 1 || progressFractionToStep(0, 1) != 0 || progressFractionToStep(0, 5) != 0 || progressFractionToStep(1, 5) != 5 || progressFractionToStep(0.001, 5) != 1 {
			t.Error("progressFractionToStep edge cases failed")
		}
		writeStderrWorkerProgress(nil, "doubling", 1, 1, -time.Millisecond)
		var wBuf bytes.Buffer
		writeStderrWorkerProgress(&wBuf, "doubling", 1, 1, -time.Millisecond)
		if !strings.Contains(wBuf.String(), "elapsed=0ms") {
			t.Errorf("negative elapsed should clamp to 0ms: %q", wBuf.String())
		}

		// Preflight saturation & Run memory-limit parse error + -q -o -format bin
		if satAddU64(math.MaxUint64, 1) != math.MaxUint64 || satMulU64(math.MaxUint64, 2) != math.MaxUint64 {
			t.Error("saturation helpers failed")
		}
		var out, errBuf bytes.Buffer
		if code := Run(context.Background(), []string{"-n", "10", "-memory-limit", "bad", "-machine"}, BuildInfo{}, &out, &errBuf); code != ExitErrorConfig {
			t.Errorf("bad memory-limit code = %d, want 4", code)
		}
		binOut := filepath.Join(tmpDir, "qbin.fibc")
		if code := Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-q", "-format", "bin", "-o", binOut}, BuildInfo{}, &out, &errBuf); code != ExitSuccess || out.Len() != 0 {
			t.Errorf("-q -format bin -o code=%d out=%q", code, out.String())
		}

		// Canceled list & list-to-file
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		if code := Run(cctx, []string{"-list", "0..10", "-algo", "fast"}, BuildInfo{}, &out, &errBuf); code != ExitErrorCanceled {
			t.Errorf("canceled list code = %d, want 130", code)
		}
		if code := Run(cctx, []string{"-list", "0..10", "-algo", "fast", "-o", filepath.Join(tmpDir, "cancel.bin")}, BuildInfo{}, &out, &errBuf); code != ExitErrorCanceled {
			t.Errorf("canceled list-to-file code = %d, want 130", code)
		}

		// writeAtomicFile / createScopedFile / validatePreflight disk error / displayProgress ticker
		blocker := filepath.Join(tmpDir, "file_blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		if err := writeAtomicFile(filepath.Join(blocker, "child.bin"), func(io.Writer) error { return nil }); err == nil {
			t.Error("expected writeAtomicFile error when parent is a file")
		}
		if _, _, err := createScopedFile(filepath.Join(blocker, "child.prof")); err == nil {
			t.Error("expected createScopedFile error when parent is a file")
		}
		if code := validatePreflight(&AppConfig{N: 10, Format: FormatSci, OutputFile: filepath.Join(tmpDir, "disk.sci")}, preflightProbes{
			availDisk: func(string) (uint64, error) { return 100, nil },
		}, false, &out, &errBuf); code != ExitErrorConfig {
			t.Errorf("validatePreflight disk error code = %d, want 4", code)
		}
		if err := writeDisplayResult(fib.Result{Fib: arith.Nat{55}, Lucas: arith.Nat{123}}, SequencePair, 10, time.Millisecond, true, true, true, 7, palette{}, failingWriter{}); err == nil {
			t.Error("expected writeDisplayResult failingWriter error")
		}
		if err := writeCompareReport(&emptyOut, &cert.CompareReport{
			Match: true, Sequence: SequencePair, N: 10, Bitlen: 6, Limbs: 1, LucasBitlen: 7, LucasLimbs: 1,
			LeftCert: &cert.TitanCertificate{
				FIBCSHA256: "a", BoundarySHA256: "b", MerkleRootSHA256: "c", SciPrecision: 7, Sci: "5.5e+01",
				LUCCSHA256: "d", LucasBoundarySHA256: "e", LucasMerkleRootSHA256: "f", LucasSci: "1.2e+02",
			},
		}); err != nil {
			t.Errorf("writeCompareReport pair: %v", err)
		}
		if code := Run(context.Background(), []string{"-n", "10", "-algo", "fast", "-o", filepath.Join(blocker, "bad.txt")}, BuildInfo{}, &out, &errBuf); code != ExitErrorGeneric {
			t.Errorf("saveSingleResultFile error code = %d, want 1", code)
		}
		if code := Run(context.Background(), []string{"-list", "0..2", "-algo", "fast", "-o", filepath.Join(blocker, "badlist.bin")}, BuildInfo{}, &out, &errBuf); code != ExitErrorGeneric {
			t.Errorf("runListToFile error code = %d, want 1", code)
		}
	})
}
