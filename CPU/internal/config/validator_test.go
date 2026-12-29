package config

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
)

func TestValidateMemoryBudget_NoLimit(t *testing.T) {
	t.Parallel()
	report, err := ValidateMemoryBudget(AppConfig{N: 1_000_000, MemoryLimit: ""})
	if err != nil {
		t.Fatalf("expected nil error when no limit is set, got %v", err)
	}
	if report != (MemoryBudgetReport{}) {
		t.Errorf("expected zero-value report when no limit is set, got %+v", report)
	}
}

// TestValidateMemoryBudget_IndexTooLarge pins the addressable-heap refusal
// (audit 2026-11-07): it applies with no limit set, which is how
// `fibcalc -n 18446744073709551615` reached the arena allocation and panicked,
// and it wins over a limit too large to refuse anything on its own.
func TestValidateMemoryBudget_IndexTooLarge(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"", "18014398509481984K"} {
		for _, n := range []uint64{10_000_000_000_000_000, math.MaxUint64} {
			report, err := ValidateMemoryBudget(AppConfig{N: n, MemoryLimit: limit})
			var tooLarge IndexTooLargeError
			if !errors.As(err, &tooLarge) {
				t.Fatalf("N=%d limit=%q: expected IndexTooLargeError, got %T: %v", n, limit, err, err)
			}
			if tooLarge.N != n || tooLarge.EstimateBytes != report.Estimate.TotalBytes {
				t.Errorf("N=%d limit=%q: error = %+v, report estimate %d", n, limit, tooLarge, report.Estimate.TotalBytes)
			}
			if msg := tooLarge.Error(); !strings.Contains(msg, "256.0 TB") && !strings.Contains(msg, "4.0 GB") {
				t.Errorf("Error() = %q, should name the addressable ceiling", msg)
			}
		}
	}
}

func TestValidateMemoryBudget_ParseError(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"abc", "12X", "??G"} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			_, err := ValidateMemoryBudget(AppConfig{N: 1000, MemoryLimit: raw})
			if err == nil {
				t.Fatalf("expected parse error for limit %q, got nil", raw)
			}
			var perr MemoryLimitParseError
			if !errors.As(err, &perr) {
				t.Fatalf("expected MemoryLimitParseError, got %T: %v", err, err)
			}
			if perr.Raw != raw {
				t.Errorf("Raw = %q, want %q", perr.Raw, raw)
			}
			// Unwrap must expose the underlying parse failure for errors.Is/As.
			if perr.Unwrap() == nil {
				t.Error("Unwrap() = nil, want underlying cause")
			}
			if !strings.Contains(perr.Error(), raw) {
				t.Errorf("Error() = %q, should mention the offending value %q", perr.Error(), raw)
			}
		})
	}
}

func TestValidateMemoryBudget_ExceedsLimit(t *testing.T) {
	t.Parallel()
	const limitBytes = uint64(1 << 20) // "1M"
	report, err := ValidateMemoryBudget(AppConfig{N: 10_000_000, MemoryLimit: "1M"})
	if err == nil {
		t.Fatal("expected MemoryError for F(10M) under a 1M budget, got nil")
	}
	var merr apperrors.MemoryError
	if !errors.As(err, &merr) {
		t.Fatalf("expected apperrors.MemoryError, got %T: %v", err, err)
	}
	if merr.Limit != limitBytes || merr.Available != limitBytes {
		t.Errorf("Limit/Available = %d/%d, want both %d", merr.Limit, merr.Available, limitBytes)
	}
	if merr.Requested != report.Estimate.TotalBytes {
		t.Errorf("Requested = %d, want estimate total %d", merr.Requested, report.Estimate.TotalBytes)
	}
	// The report must stay usable on failure so callers can format the estimate.
	if report.LimitBytes != limitBytes || report.LimitRaw != "1M" {
		t.Errorf("report limit = %d/%q, want %d/%q", report.LimitBytes, report.LimitRaw, limitBytes, "1M")
	}
	if report.Estimate.TotalBytes <= limitBytes {
		t.Errorf("estimate %d should exceed limit %d", report.Estimate.TotalBytes, limitBytes)
	}
}

func TestValidateMemoryBudget_Fits(t *testing.T) {
	t.Parallel()
	const limitBytes = uint64(1 << 30) // "1G"
	report, err := ValidateMemoryBudget(AppConfig{N: 1000, MemoryLimit: "1G"})
	if err != nil {
		t.Fatalf("expected nil error for F(1000) under a 1G budget, got %v", err)
	}
	if report.LimitBytes != limitBytes || report.LimitRaw != "1G" {
		t.Errorf("report limit = %d/%q, want %d/%q", report.LimitBytes, report.LimitRaw, limitBytes, "1G")
	}
	if report.Estimate.TotalBytes == 0 || report.Estimate.TotalBytes > limitBytes {
		t.Errorf("estimate total = %d, want non-zero and within limit %d", report.Estimate.TotalBytes, limitBytes)
	}
}

func TestValidateMemoryBudget_HostRAMGuardWithoutFlag(t *testing.T) {
	// Not parallel: overrides package-level hostAvailableMemory hook.
	orig := hostAvailableMemory
	t.Cleanup(func() { hostAvailableMemory = orig })

	hostAvailableMemory = func() (uint64, error) {
		return 1 << 30, nil // 1 GiB available host RAM
	}

	// F(1e8) (~1.35 GiB) fits in both 32-bit (4 GiB) and 64-bit (256 TiB)
	// addressable heap, so it exercises the host RAM guard on every architecture.
	report, err := ValidateMemoryBudget(AppConfig{N: 100_000_000})
	var merr apperrors.MemoryError
	if !errors.As(err, &merr) {
		t.Fatalf("F(1e8) without --memory-limit: expected MemoryError, got %T: %v", err, err)
	}
	if !strings.Contains(report.LimitRaw, "available host RAM") {
		t.Errorf("LimitRaw = %q, expected available host RAM description", report.LimitRaw)
	}
	if merr.Requested <= merr.Available {
		t.Errorf("Requested (%d) should exceed Available (%d)", merr.Requested, merr.Available)
	}

	// F(1e15) (~236.8 TB) must also be rejected before allocation: by the host
	// RAM guard on 64-bit (addressable < 256 TB) and by IndexTooLargeError on
	// 32-bit (exceeds the 4 GiB addressable heap).
	const hugeN = uint64(1_000_000_000_000_000)
	_, hugeErr := ValidateMemoryBudget(AppConfig{N: hugeN})
	if memory.IsAddressable(memory.EstimateMemoryUsage(hugeN)) {
		var hugeMerr apperrors.MemoryError
		if !errors.As(hugeErr, &hugeMerr) {
			t.Fatalf("F(1e15) on 64-bit without --memory-limit: expected MemoryError, got %T: %v", hugeErr, hugeErr)
		}
	} else {
		var itl IndexTooLargeError
		if !errors.As(hugeErr, &itl) {
			t.Fatalf("F(1e15) on 32-bit without --memory-limit: expected IndexTooLargeError, got %T: %v", hugeErr, hugeErr)
		}
	}

	// Probe error degrades gracefully (no spurious refusal for small N).
	hostAvailableMemory = func() (uint64, error) {
		return 0, errors.New("probe unavailable")
	}
	if _, err := ValidateMemoryBudget(AppConfig{N: 1000}); err != nil {
		t.Fatalf("probe failure should not reject fitting N: %v", err)
	}
}

func TestValidateOutputDiskSpace(t *testing.T) {
	// Not parallel: overrides package-level availableDiskSpace hook.
	orig := availableDiskSpace
	t.Cleanup(func() { availableDiskSpace = orig })

	outPath := filepath.Join(t.TempDir(), "nested", "fib.fibc")

	availableDiskSpace = func(string) (uint64, error) {
		return 1024, nil // 1 KiB free
	}
	err := ValidateOutputDiskSpace(AppConfig{
		N:          10_000_000,
		Format:     FormatBin,
		OutputFile: outPath,
	})
	var derr DiskSpaceError
	if !errors.As(err, &derr) {
		t.Fatalf("expected DiskSpaceError, got %T: %v", err, err)
	}
	if derr.RequiredBytes <= derr.AvailableBytes {
		t.Errorf("RequiredBytes (%d) should exceed AvailableBytes (%d)", derr.RequiredBytes, derr.AvailableBytes)
	}
	if !strings.Contains(derr.Error(), "insufficient disk space") {
		t.Errorf("unexpected error text: %q", derr.Error())
	}

	// List range mode binary estimate also triggers disk guard when space is tiny.
	err = ValidateOutputDiskSpace(AppConfig{
		List:       "0..5000",
		Format:     FormatNone, // -o defaults to bin in list mode
		OutputFile: outPath,
	})
	if !errors.As(err, &derr) {
		t.Fatalf("list mode: expected DiskSpaceError, got %T: %v", err, err)
	}

	// Sufficient disk space passes cleanly.
	availableDiskSpace = func(string) (uint64, error) {
		return 1 << 40, nil // 1 TiB free
	}
	if err := ValidateOutputDiskSpace(AppConfig{
		N:          10_000_000,
		Format:     FormatBin,
		OutputFile: outPath,
	}); err != nil {
		t.Fatalf("unexpected error with 1 TiB free: %v", err)
	}
}

func TestEstimateOutputBytes_AllModes(t *testing.T) {
	t.Parallel()

	if got := EstimateOutputBytes(AppConfig{N: 100, Format: FormatBin}); got != 0 {
		t.Fatalf("empty OutputFile: got %d, want 0", got)
	}
	if got := EstimateOutputBytes(AppConfig{N: 100, Format: FormatSci, OutputFile: "out.sci"}); got != 4096 {
		t.Fatalf("single sci: got %d, want 4096", got)
	}
	if got := EstimateOutputBytes(AppConfig{N: 100, Format: FormatNone, OutputFile: "out.txt"}); got != 4096 {
		t.Fatalf("single none: got %d, want 4096", got)
	}
	if got, want := EstimateOutputBytes(AppConfig{N: 100, Format: FormatBin, OutputFile: "out.fibc"}), memory.EstimateFIBCBytes(100); got != want {
		t.Fatalf("single bin: got %d, want %d", got, want)
	}

	// List mode: invalid spec returns 0.
	if got := EstimateOutputBytes(AppConfig{List: "10..5", OutputFile: "out.fibc"}); got != 0 {
		t.Fatalf("invalid list spec: got %d, want 0", got)
	}
	// List mode scientific: exact count * (prec + 16).
	if got := EstimateOutputBytes(AppConfig{List: "0..9", Format: FormatSci, Precision: 7, OutputFile: "out.sci"}); got != 10*(7+16) {
		t.Fatalf("list sci: got %d, want %d", got, 10*(7+16))
	}
	// List mode scientific overflow saturation on full uint64 range.
	if got := EstimateOutputBytes(AppConfig{Range: "0..18446744073709551615", Format: FormatSci, Precision: 7, OutputFile: "out.sci"}); got != math.MaxUint64 {
		t.Fatalf("list sci overflow: got %d, want MaxUint64", got)
	}
	// List mode explicit indices binary: sum of EstimateFIBCBytes.
	wantIdx := memory.EstimateFIBCBytes(0) + memory.EstimateFIBCBytes(10) + memory.EstimateFIBCBytes(100)
	if got := EstimateOutputBytes(AppConfig{List: "0,10,100", Format: FormatBin, OutputFile: "out.fibc"}); got != wantIdx {
		t.Fatalf("list indices bin: got %d, want %d", got, wantIdx)
	}
	// List mode range binary: matches EstimateFIBCRangeBytes.
	wantRange := memory.EstimateFIBCRangeBytes(5, 50)
	if got := EstimateOutputBytes(AppConfig{Range: "5..50", Format: FormatBin, OutputFile: "out.fibc"}); got != wantRange {
		t.Fatalf("list range bin: got %d, want %d", got, wantRange)
	}
}

func TestErrorCodeForAllTypedErrors(t *testing.T) {
	t.Parallel()

	diskErr := DiskSpaceError{Path: "out.fibc", RequiredBytes: 100, AvailableBytes: 10}
	if got := diskErr.ErrorCode(); got != apperrors.ErrCodePreflightDisk {
		t.Errorf("DiskSpaceError.ErrorCode() = %q, want %q", got, apperrors.ErrCodePreflightDisk)
	}
	if got := apperrors.ErrorCodeFor(diskErr); got != apperrors.ErrCodePreflightDisk {
		t.Errorf("ErrorCodeFor(DiskSpaceError) = %q, want %q", got, apperrors.ErrCodePreflightDisk)
	}

	parseErr := MemoryLimitParseError{Raw: "bogus", Cause: errors.New("bad suffix")}
	if got := parseErr.ErrorCode(); got != apperrors.ErrCodePreflightRAM {
		t.Errorf("MemoryLimitParseError.ErrorCode() = %q, want %q", got, apperrors.ErrCodePreflightRAM)
	}
	if got := apperrors.ErrorCodeFor(parseErr); got != apperrors.ErrCodePreflightRAM {
		t.Errorf("ErrorCodeFor(MemoryLimitParseError) = %q, want %q", got, apperrors.ErrCodePreflightRAM)
	}

	tooLarge := IndexTooLargeError{N: math.MaxUint64, EstimateBytes: math.MaxUint64}
	if got := tooLarge.ErrorCode(); got != apperrors.ErrCodeUsage {
		t.Errorf("IndexTooLargeError.ErrorCode() = %q, want %q", got, apperrors.ErrCodeUsage)
	}
	if got := apperrors.ErrorCodeFor(tooLarge); got != apperrors.ErrCodeUsage {
		t.Errorf("ErrorCodeFor(IndexTooLargeError) = %q, want %q", got, apperrors.ErrCodeUsage)
	}
}

func TestHasMachineOutput(t *testing.T) {
	t.Setenv("FIBCALC_MACHINE_OUTPUT", "")

	cases := []struct {
		name string
		env  string
		args []string
		want bool
	}{
		{name: "short flag", args: []string{"-n", "10", "-machine"}, want: true},
		{name: "long flag", args: []string{"--machine", "-n", "10"}, want: true},
		{name: "equals true", args: []string{"-machine=true"}, want: true},
		{name: "equals false overrides", env: "1", args: []string{"-machine=false"}, want: false},
		{name: "after double dash ignored", args: []string{"-n", "10", "--", "-machine"}, want: false},
		{name: "env true", env: "true", args: []string{"-n", "10"}, want: true},
		{name: "env one", env: "1", args: nil, want: true},
		{name: "env false", env: "false", args: []string{"-n", "10"}, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FIBCALC_MACHINE_OUTPUT", tc.env)
			if got := HasMachineOutput(tc.args); got != tc.want {
				t.Errorf("HasMachineOutput(%v) [env=%q] = %v, want %v", tc.args, tc.env, got, tc.want)
			}
		})
	}
}
