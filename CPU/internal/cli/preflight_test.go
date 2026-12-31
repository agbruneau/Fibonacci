package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/fib"
)

func TestPreflightMemoryBudget(t *testing.T) {
	t.Parallel()

	t.Run("no limit keeps MemoryLimitBytes zero and allows fit", func(t *testing.T) {
		t.Parallel()
		probes := preflightProbes{
			hostAvailMem: func(uint64) (uint64, error) { return 64 << 30, nil },
		}
		rep, err := validateMemoryBudget(AppConfig{N: 1000}, probes)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.LimitBytes != 0 {
			t.Errorf("LimitBytes = %d, want 0 when --memory-limit omitted", rep.LimitBytes)
		}
	})

	t.Run("IndexTooLargeError with and without limit", func(t *testing.T) {
		t.Parallel()
		for _, lim := range []string{"", "18014398509481984K"} {
			for _, n := range []uint64{10_000_000_000_000_000, math.MaxUint64} {
				rep, err := validateMemoryBudget(AppConfig{N: n, MemoryLimit: lim}, preflightProbes{})
				var tooLarge IndexTooLargeError
				if !errors.As(err, &tooLarge) {
					t.Fatalf("N=%d lim=%q: expected IndexTooLargeError, got %T: %v", n, lim, err, err)
				}
				if ErrorCodeFor(err) != ErrCodeUsage || ExitCodeFor(err) != ExitErrorConfig {
					t.Errorf("unexpected error/exit mapping: code=%s exit=%d", ErrorCodeFor(err), ExitCodeFor(err))
				}
				if tooLarge.EstimateBytes != rep.Estimate.TotalBytes {
					t.Errorf("estimate mismatch: %d vs %d", tooLarge.EstimateBytes, rep.Estimate.TotalBytes)
				}
			}
		}
	})

	t.Run("MemoryLimitParseError", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"abc", "12X", "??G"} {
			_, err := validateMemoryBudget(AppConfig{N: 1000, MemoryLimit: raw}, preflightProbes{})
			var perr MemoryLimitParseError
			if !errors.As(err, &perr) || perr.Unwrap() == nil {
				t.Fatalf("raw=%q: expected MemoryLimitParseError with cause, got %T: %v", raw, err, err)
			}
			if ErrorCodeFor(err) != ErrCodePreflightRAM || ExitCodeFor(err) != ExitErrorConfig {
				t.Errorf("raw=%q: code=%s exit=%d", raw, ErrorCodeFor(err), ExitCodeFor(err))
			}
		}
	})

	t.Run("exceeds explicit limit and host RAM", func(t *testing.T) {
		t.Parallel()
		rep, err := validateMemoryBudget(AppConfig{N: 10_000_000, MemoryLimit: "1M"}, preflightProbes{})
		var merr fib.MemoryError
		if !errors.As(err, &merr) || rep.LimitBytes != 1<<20 {
			t.Fatalf("expected MemoryError and 1M limit, got %v, rep=%+v", err, rep)
		}
		if ErrorCodeFor(err) != ErrCodePreflightRAM {
			t.Errorf("ErrorCodeFor = %s, want %s", ErrorCodeFor(err), ErrCodePreflightRAM)
		}

		hostProbes := preflightProbes{
			hostAvailMem: func(uint64) (uint64, error) { return 1 << 30, nil },
		}
		repHost, errHost := validateMemoryBudget(AppConfig{N: 100_000_000}, hostProbes)
		if !errors.As(errHost, &merr) || !strings.Contains(repHost.LimitRaw, "available host RAM") {
			t.Fatalf("host RAM guard failed: err=%v rep=%+v", errHost, repHost)
		}
	})

	t.Run("failing OS probe never blocks and list mode uses MaxN", func(t *testing.T) {
		t.Parallel()
		failProbe := preflightProbes{
			hostAvailMem: func(uint64) (uint64, error) { return 0, errors.New("probe failed") },
		}
		if _, err := validateMemoryBudget(AppConfig{N: 100_000_000}, failProbe); err != nil {
			t.Fatalf("failing probe should not block: %v", err)
		}

		smallHost := preflightProbes{
			hostAvailMem: func(uint64) (uint64, error) { return 512 << 20, nil },
		}
		_, err := validateMemoryBudget(AppConfig{List: "10,100000000"}, smallHost)
		var merr fib.MemoryError
		if !errors.As(err, &merr) {
			t.Fatalf("list MaxN should trigger host RAM guard, got %v", err)
		}
	})

	t.Run("algo all and sequence pair increase preflight memory envelope", func(t *testing.T) {
		t.Parallel()
		const n uint64 = 100_000_000
		estFast := estimateEffectiveMemory(AppConfig{N: n, Algo: "fast", Sequence: SequenceFib}, n)
		estAll := estimateEffectiveMemory(AppConfig{N: n, Algo: "all", Sequence: SequenceFib}, n)
		estPair := estimateEffectiveMemory(AppConfig{N: n, Algo: "fast", Sequence: SequencePair}, n)
		estList := estimateEffectiveMemory(AppConfig{List: "10,100000000", Algo: "all", Sequence: SequenceFib}, n)

		if estAll.TotalBytes <= estFast.TotalBytes {
			t.Fatalf("algo=all estimate (%d) must exceed algo=fast (%d)", estAll.TotalBytes, estFast.TotalBytes)
		}
		if estPair.TotalBytes <= estFast.TotalBytes {
			t.Fatalf("sequence=pair estimate (%d) must exceed sequence=fib (%d)", estPair.TotalBytes, estFast.TotalBytes)
		}
		if estList.TotalBytes != estFast.TotalBytes {
			t.Fatalf("list mode should stay single-algo: got %d, want %d", estList.TotalBytes, estFast.TotalBytes)
		}

		// Host RAM that fits single-algo fib must reject concurrent algo=all and sequence=pair.
		tightLimit := estFast.TotalBytes + 1024
		probes := preflightProbes{
			hostAvailMem: func(uint64) (uint64, error) { return tightLimit, nil },
		}
		if _, err := validateMemoryBudget(AppConfig{N: n, Algo: "fast", Sequence: SequenceFib}, probes); err != nil {
			t.Fatalf("single-algo fast should fit in tightLimit=%d, got %v", tightLimit, err)
		}
		var merr fib.MemoryError
		if _, err := validateMemoryBudget(AppConfig{N: n, Algo: "all", Sequence: SequenceFib}, probes); !errors.As(err, &merr) {
			t.Fatalf("concurrent algo=all must fail preflight under tightLimit=%d, got %v", tightLimit, err)
		}
		if _, err := validateMemoryBudget(AppConfig{N: n, Algo: "fast", Sequence: SequencePair}, probes); !errors.As(err, &merr) {
			t.Fatalf("sequence=pair must fail preflight under tightLimit=%d, got %v", tightLimit, err)
		}
	})

	t.Run("default probes smoke", func(t *testing.T) {
		t.Parallel()
		p := defaultPreflightProbes()
		if _, err := validateMemoryBudget(AppConfig{N: 1000}, p); err != nil {
			t.Fatalf("default memory probe on N=1000 failed: %v", err)
		}
		dir := t.TempDir()
		if free, err := p.availDisk(dir); err == nil && free == 0 {
			t.Log("disk free probe returned 0")
		}
		_ = p.sameVolume(dir, dir)
	})
}

func TestPreflightOutputDiskSpace(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	outPath := filepath.Join(tmpDir, "nested", "out.fibc")
	certPath := filepath.Join(tmpDir, "cert.json")

	t.Run("estimates across sequences and list modes", func(t *testing.T) {
		t.Parallel()
		fibBin := estimateOutputBytes(AppConfig{N: 1000, Format: FormatBin, Sequence: SequenceFib, OutputFile: outPath})
		lucasBin := estimateOutputBytes(AppConfig{N: 0, Format: FormatBin, Sequence: SequenceLucas, OutputFile: outPath})
		pairBin := estimateOutputBytes(AppConfig{N: 1000, Format: FormatBin, Sequence: SequencePair, OutputFile: outPath})
		if fibBin != fib.EstimateFIBCBytes(1000) || lucasBin != 32 || pairBin != fib.EstimateFIBCBytes(1000)+fib.EstimateLUCCBytes(1000) {
			t.Errorf("unexpected single binary estimates: fib=%d lucas=%d pair=%d", fibBin, lucasBin, pairBin)
		}

		if got := estimateOutputBytes(AppConfig{N: 1000, Format: FormatSci, OutputFile: outPath}); got != 4096 {
			t.Errorf("single sci estimate = %d, want 4096", got)
		}

		listSciFib := estimateOutputBytes(AppConfig{List: "0..9", Format: FormatSci, Precision: 7, OutputFile: outPath})
		listSciPair := estimateOutputBytes(AppConfig{List: "0..9", Format: FormatSci, Precision: 7, Sequence: SequencePair, OutputFile: outPath})
		if listSciFib != 10*(7+16) || listSciPair != 2*listSciFib {
			t.Errorf("list sci estimates: fib=%d pair=%d", listSciFib, listSciPair)
		}

		listBinIndices := estimateOutputBytes(AppConfig{List: "0,10", Format: FormatBin, Sequence: SequencePair, OutputFile: outPath})
		wantIdx := fib.EstimateFIBCBytes(0) + fib.EstimateLUCCBytes(0) + fib.EstimateFIBCBytes(10) + fib.EstimateLUCCBytes(10)
		if listBinIndices != wantIdx {
			t.Errorf("list indices pair estimate = %d, want %d", listBinIndices, wantIdx)
		}

		listRangeLucas := estimateOutputBytes(AppConfig{Range: "0..5", Format: FormatNone, Sequence: SequenceLucas, OutputFile: outPath})
		if listRangeLucas != fib.EstimateFIBCRangeBytes(0, 5)+8 {
			t.Errorf("list range lucas estimate = %d", listRangeLucas)
		}
	})

	t.Run("cert-out summed on same volume and checked separately otherwise", func(t *testing.T) {
		t.Parallel()
		sameVolProbes := preflightProbes{
			availDisk:  func(string) (uint64, error) { return 8000, nil },
			sameVolume: func(string, string) bool { return true },
		}
		err := validateOutputDiskSpace(AppConfig{
			N:          100,
			Format:     FormatSci, // 4096 B + 6144 B = 10240 B > 8000 B
			OutputFile: outPath,
			CertOut:    certPath,
		}, sameVolProbes)
		var derr DiskSpaceError
		if !errors.As(err, &derr) || derr.RequiredBytes != 4096+6144 {
			t.Fatalf("expected combined DiskSpaceError (10240 B), got %v", err)
		}
		if ErrorCodeFor(err) != ErrCodePreflightDisk || ExitCodeFor(err) != ExitErrorConfig {
			t.Errorf("DiskSpaceError mapping: code=%s exit=%d", ErrorCodeFor(err), ExitCodeFor(err))
		}

		diffVolProbes := preflightProbes{
			availDisk:  func(string) (uint64, error) { return 8000, nil },
			sameVolume: func(string, string) bool { return false },
		}
		if err := validateOutputDiskSpace(AppConfig{
			N:          100,
			Format:     FormatSci, // 4096 <= 8000 and 6144 <= 8000
			OutputFile: outPath,
			CertOut:    certPath,
		}, diffVolProbes); err != nil {
			t.Fatalf("different volumes should pass independently: %v", err)
		}

		tinyDisk := preflightProbes{
			availDisk: func(string) (uint64, error) { return 1024, nil },
		}
		if err := validateOutputDiskSpace(AppConfig{CertOut: certPath}, tinyDisk); !errors.As(err, &derr) {
			t.Fatalf("cert-out alone should check 6144 B, got %v", err)
		}
	})

	t.Run("failing disk probe never blocks", func(t *testing.T) {
		t.Parallel()
		err := validateOutputDiskSpace(AppConfig{
			N:          10_000_000,
			Format:     FormatBin,
			OutputFile: outPath,
		}, preflightProbes{
			availDisk: func(string) (uint64, error) { return 0, errors.New("statfs failed") },
		})
		if err != nil {
			t.Fatalf("failing disk probe should not block: %v", err)
		}
	})
}

func TestDiagnosticLoggerAndProfiling(t *testing.T) {
	t.Parallel()

	if l := newDiagnosticLogger("off", false, &bytes.Buffer{}); l != nil {
		t.Fatal("off log level must return nil logger")
	}

	var textBuf bytes.Buffer
	tl := newDiagnosticLogger("debug", false, &textBuf)
	tl.Info("hello", "k", 1)
	if !strings.Contains(textBuf.String(), "level=INFO") || !strings.Contains(textBuf.String(), "time=") {
		t.Errorf("unexpected text log output: %q", textBuf.String())
	}

	var jsonBuf bytes.Buffer
	jl := newDiagnosticLogger("warn", true, &jsonBuf)
	jl.Warn("alert", "n", 10)
	var decoded map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(jsonBuf.Bytes()), &decoded); err != nil {
		t.Fatalf("machine log is not valid JSON: %v (%q)", err, jsonBuf.String())
	}
	if _, hasTime := decoded["time"]; hasTime {
		t.Errorf("machine JSON log must omit time key: %v", decoded)
	}

	tmpDir := t.TempDir()
	cpuProf := filepath.Join(tmpDir, "cpu.pprof")
	memProf := filepath.Join(tmpDir, "mem.pprof")
	var errBuf bytes.Buffer
	stop := startProfiling(AppConfig{CPUProfile: cpuProf, MemProfile: memProf}, &errBuf)
	stop()
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected profiling error: %s", errBuf.String())
	}
	for _, p := range []string{cpuProf, memProf} {
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			t.Errorf("expected non-empty profile %s, err=%v", p, err)
		}
	}

	// Non-fatal on impossible profile path.
	blocker := filepath.Join(tmpDir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	errBuf.Reset()
	stopBad := startProfiling(AppConfig{
		CPUProfile: filepath.Join(blocker, "cpu.pprof"),
		MemProfile: filepath.Join(blocker, "mem.pprof"),
	}, &errBuf)
	stopBad()
	if !strings.Contains(errBuf.String(), "cannot create") {
		t.Errorf("expected non-fatal diagnostic in errBuf, got %q", errBuf.String())
	}
}
