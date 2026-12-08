package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

const maxParityN uint64 = 100_000_000

type verifyDeps struct {
	primeSource   io.Reader
	zstd          fibc.ZstdDecompressor
	analyze       func(ctx context.Context, r io.Reader, primes []uint64, dec fibc.ZstdDecompressor) (fibc.Summary, bool, error)
	resolveFibCPU func(explicit string) (string, error)
	crossCheck18  func(ctx context.Context, bin string, n uint64) (string, error)
	computeFull   func(ctx context.Context, bin string, n uint64) (*big.Int, error)
}

func defaultVerifyDeps() verifyDeps {
	adapter := oracle.FibCPUAdapter{}
	return verifyDeps{
		zstd:          fibc.NewDefaultZstdDecompressor(),
		analyze:       fibc.AnalyzeAuto,
		resolveFibCPU: oracle.ResolveFibCPUBin,
		crossCheck18:  adapter.CrossCheckLastDigits18,
		computeFull:   adapter.ComputeFullBigInt,
	}
}

func verifySubcommand(ctx context.Context, cfg VerifyConfig, streams IO) int {
	return verifyWithDeps(ctx, cfg, streams, defaultVerifyDeps())
}

func verifyWithDeps(ctx context.Context, cfg VerifyConfig, streams IO, deps verifyDeps) int {
	if ctx != nil && ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	start := time.Now()

	f, code, err := openVerifyFile(cfg.File)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return code
	}
	defer func() { _ = f.Close() }()

	input, preCode, preErr := preflightParityHeader(ctx, cfg.Parity, f)
	if preErr != nil {
		RenderError(streams.Err, preErr.Error())
		return preCode
	}

	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("verifying %s", cfg.File))
	}

	primes, pErr := oracle.DrawChallengePrimes(deps.primeSource)
	if pErr != nil {
		RenderError(streams.Err, pErr.Error())
		return ExitInfra
	}

	analyzeFn := deps.analyze
	if analyzeFn == nil {
		analyzeFn = fibc.AnalyzeAuto
	}
	sum, _, aErr := analyzeFn(ctx, input, primes[:], deps.zstd)
	if aErr != nil {
		errCode, msg := mapAnalyzeError(ctx, aErr)
		RenderError(streams.Err, msg)
		return errCode
	}

	if cfg.Parity && sum.N > maxParityN {
		RenderError(streams.Err, fmt.Sprintf("--parity is only supported for n <= %d (got %d)", maxParityN, sum.N))
		return ExitUsage
	}

	fileTop18, oCode, oErr := verifySummaryAgainstOracle(sum, primes)
	if oErr != nil {
		RenderError(streams.Err, oErr.Error())
		return oCode
	}

	fibcpuCross, parityOK, fgCode, fgErr := verifyWithFibCPU(ctx, cfg, deps, sum)
	if fgErr != nil {
		RenderError(streams.Err, fgErr.Error())
		return fgCode
	}

	res := VerifyResult{
		File:                 cfg.File,
		N:                    sum.N,
		Bitlen:               sum.Bitlen,
		NumLimbs:             sum.NumLimbs,
		SHA256:               sum.SHA256,
		Top18Digits:          fileTop18,
		Mod10e18:             sum.Mod10e18,
		Verified:             true,
		ChallengePrimesCount: oracle.ChallengePrimeCount,
		FibCPUCrossCheck:     fibcpuCross,
		ParityOK:             parityOK,
		VerifyMS:             float64(time.Since(start).Microseconds()) / 1000.0,
	}
	if wErr := RenderVerify(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func openVerifyFile(path string) (*os.File, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ExitUsage, fmt.Errorf("cannot open %q: %w", path, err)
	}
	info, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		return nil, ExitUsage, fmt.Errorf("cannot stat %q: %w", path, statErr)
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, ExitUsage, fmt.Errorf("verify path %q is a directory", path)
	}
	return f, ExitOK, nil
}

func preflightParityHeader(ctx context.Context, parity bool, r io.Reader) (io.Reader, int, error) {
	if !parity {
		return r, ExitOK, nil
	}
	var raw [fibc.HeaderSize]byte
	nRead, rErr := io.ReadFull(r, raw[:])
	if rErr != nil && !errors.Is(rErr, io.EOF) && !errors.Is(rErr, io.ErrUnexpectedEOF) {
		errCode, msg := mapAnalyzeError(ctx, fmt.Errorf("%w: %w", fibc.ErrReadIO, rErr))
		return nil, errCode, errors.New(msg)
	}
	if rErr == nil {
		if hdr, hErr := fibc.ValidateHeader(raw); hErr == nil && hdr.N > maxParityN {
			return nil, ExitUsage, fmt.Errorf("--parity is only supported for n <= %d (got %d)", maxParityN, hdr.N)
		}
	}
	if nRead > 0 {
		return io.MultiReader(bytes.NewReader(raw[:nRead]), r), ExitOK, nil
	}
	return r, ExitOK, nil
}

func mapAnalyzeError(ctx context.Context, err error) (code int, msg string) {
	if (ctx != nil && ctx.Err() != nil) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitTimeoutOrCanceled, err.Error()
	}
	if errors.Is(err, fibc.ErrInvalidFormat) {
		return ExitVerifyFailed, err.Error()
	}
	return ExitInfra, err.Error()
}

func verifySummaryAgainstOracle(sum fibc.Summary, primes [oracle.ChallengePrimeCount]uint64) (fileTop18 string, code int, err error) {
	wantBitlen, err := oracle.ExpectedBitLen(sum.N)
	if err != nil {
		return "", ExitInfra, err
	}
	if sum.Bitlen != wantBitlen {
		return "", ExitVerifyFailed, fmt.Errorf("bitlen mismatch for n=%d: got %d, want %d", sum.N, sum.Bitlen, wantBitlen)
	}

	wantTop18, err := oracle.Top18Digits(sum.N)
	if err != nil {
		return "", ExitInfra, err
	}
	fileTop18, err = oracle.Top18DigitsFromWindow(sum.Bitlen, sum.TopLimbs)
	if err != nil {
		return "", ExitInfra, err
	}
	if fileTop18 != wantTop18 {
		return "", ExitVerifyFailed, fmt.Errorf("top18_digits mismatch for n=%d: got %q, want %q", sum.N, fileTop18, wantTop18)
	}

	wantMod18 := oracle.FormatMod10e18(sum.N)
	if sum.Mod10e18 != wantMod18 {
		return "", ExitVerifyFailed, fmt.Errorf("mod10e18 mismatch for n=%d: got %q, want %q", sum.N, sum.Mod10e18, wantMod18)
	}

	if len(sum.Residues) != len(primes) {
		return "", ExitInfra, fmt.Errorf("internal residue count mismatch: got %d, want %d", len(sum.Residues), len(primes))
	}
	for i, p := range primes {
		wantFn := oracle.FastDoublingModUint64(sum.N, p)
		if sum.Residues[i] != wantFn {
			return "", ExitVerifyFailed, fmt.Errorf("challenge residue mismatch on prime[%d]=%d: got %d, want %d",
				i, p, sum.Residues[i], wantFn)
		}
	}
	return fileTop18, ExitOK, nil
}

func verifyWithFibCPU(ctx context.Context, cfg VerifyConfig, deps verifyDeps, sum fibc.Summary) (cross, parity *bool, code int, err error) {
	if cfg.NoFibCPU {
		return nil, nil, ExitOK, nil
	}

	bin, rErr := deps.resolveFibCPU(cfg.FibCPUBin)
	if rErr != nil {
		return nil, nil, ExitInfra, rErr
	}
	gotMod18, cErr := deps.crossCheck18(ctx, bin, sum.N)
	if cErr != nil {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, ExitTimeoutOrCanceled, cErr
		}
		return nil, nil, ExitInfra, cErr
	}
	if gotMod18 != sum.Mod10e18 {
		return nil, nil, ExitVerifyFailed, fmt.Errorf("FibCPU mod10e18 mismatch for n=%d: file=%q, fibcalc=%q", sum.N, sum.Mod10e18, gotMod18)
	}
	crossVal := true

	if !cfg.Parity {
		return &crossVal, nil, ExitOK, nil
	}

	fullVal, fErr := deps.computeFull(ctx, bin, sum.N)
	if fErr != nil {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, ExitTimeoutOrCanceled, fErr
		}
		return nil, nil, ExitInfra, fErr
	}
	wantSHA, _, _, sErr := fibc.SHA256FromBigInt(sum.N, fullVal)
	if sErr != nil {
		return nil, nil, ExitInfra, sErr
	}
	if wantSHA != sum.SHA256 {
		return nil, nil, ExitVerifyFailed, fmt.Errorf("FibCPU SHA-256 parity mismatch for n=%d: file=%s, fibcalc=%s", sum.N, sum.SHA256, wantSHA)
	}
	parityVal := true
	return &crossVal, &parityVal, ExitOK, nil
}
