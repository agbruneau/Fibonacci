package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

const maxParityN uint64 = 100_000_000

var errParityLimitExceeded = errors.New("parity limit exceeded")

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
		resolveFibCPU: oracle.ResolveFibCPUBin,
		crossCheck18:  adapter.CrossCheckLastDigits18,
		computeFull:   adapter.ComputeFullBigInt,
	}
}

func verifySubcommand(ctx context.Context, cfg VerifyConfig, streams IO) int {
	return verifyWithDeps(ctx, cfg, streams, defaultVerifyDeps())
}

type speculativeFibCPU struct {
	n          uint64
	withParity bool
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	crossDone  chan struct{}
	fullDone   chan struct{}
	gotMod18   string
	crossErr   error
	fullVal    *big.Int
	fullErr    error
}

func startSpeculativeFibCPU(ctx context.Context, withParity bool, deps verifyDeps, bin string, n uint64) *speculativeFibCPU {
	parCtx, parCancel := context.WithCancel(ctx)
	s := &speculativeFibCPU{
		n:          n,
		withParity: withParity,
		cancel:     parCancel,
		crossDone:  make(chan struct{}),
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(s.crossDone)
		s.gotMod18, s.crossErr = deps.crossCheck18(parCtx, bin, n)
		if s.crossErr != nil {
			parCancel()
		}
	}()
	if withParity {
		s.fullDone = make(chan struct{})
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer close(s.fullDone)
			s.fullVal, s.fullErr = deps.computeFull(parCtx, bin, n)
			if s.fullErr != nil {
				parCancel()
			}
		}()
	}
	return s
}

func (s *speculativeFibCPU) abortAndWait() {
	if s == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
}

func maybeStartSpeculativeFibCPU(
	ctx context.Context,
	cfg VerifyConfig,
	deps verifyDeps,
	hasPeekHdr bool,
	peekHdr fibc.Header,
) *speculativeFibCPU {
	if cfg.NoFibCPU || !hasPeekHdr || deps.resolveFibCPU == nil || deps.crossCheck18 == nil {
		return nil
	}
	if cfg.Parity && deps.computeFull == nil {
		return nil
	}
	bin, err := deps.resolveFibCPU(cfg.FibCPUBin)
	if err != nil {
		return nil
	}
	return startSpeculativeFibCPU(ctx, cfg.Parity, deps, bin, peekHdr.N)
}

func verifyWithDeps(ctx context.Context, cfg VerifyConfig, streams IO, deps verifyDeps) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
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

	input, peekHdr, hasPeekHdr, preCode, preErr := peekVerifyHeader(ctx, cfg.Parity, f)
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

	spec := maybeStartSpeculativeFibCPU(ctx, cfg, deps, hasPeekHdr, peekHdr)
	if spec != nil {
		defer func() { spec.abortAndWait() }()
	}

	sum, aErr := runVerifyAnalyze(ctx, cfg.Parity, input, primes[:], deps)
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

	fibcpuCross, parityOK, fgCode, fgErr := verifyWithFibCPU(ctx, cfg, deps, sum, spec)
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

func runVerifyAnalyze(ctx context.Context, parity bool, input io.Reader, primes []uint64, deps verifyDeps) (fibc.Summary, error) {
	if deps.analyze != nil {
		sum, _, err := deps.analyze(ctx, input, primes, deps.zstd)
		return sum, err
	}
	var onHeader func(fibc.Header) error
	if parity {
		onHeader = func(hdr fibc.Header) error {
			if hdr.N > maxParityN {
				return fmt.Errorf("%w: --parity is only supported for n <= %d (got %d)", errParityLimitExceeded, maxParityN, hdr.N)
			}
			return nil
		}
	}
	sum, _, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, input, primes, deps.zstd, onHeader)
	return sum, err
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
	input, _, _, code, err := peekVerifyHeader(ctx, true, r)
	return input, code, err
}

func peekVerifyHeader(ctx context.Context, parity bool, r io.Reader) (input io.Reader, hdr fibc.Header, valid bool, code int, err error) {
	var raw [fibc.HeaderSize]byte
	nRead, rErr := io.ReadFull(r, raw[:])
	if rErr != nil && !errors.Is(rErr, io.EOF) && !errors.Is(rErr, io.ErrUnexpectedEOF) {
		errCode, msg := mapAnalyzeError(ctx, fmt.Errorf("%w: %w", fibc.ErrReadIO, rErr))
		return nil, fibc.Header{}, false, errCode, errors.New(msg)
	}
	if rErr == nil {
		if parsed, hErr := fibc.ValidateHeader(raw); hErr == nil {
			if parity && parsed.N > maxParityN {
				return nil, fibc.Header{}, false, ExitUsage, fmt.Errorf("--parity is only supported for n <= %d (got %d)", maxParityN, parsed.N)
			}
			hdr = parsed
			valid = true
		}
	}
	if nRead > 0 {
		if rs, ok := r.(io.ReadSeeker); ok {
			if _, sErr := rs.Seek(-int64(nRead), io.SeekCurrent); sErr == nil {
				return r, hdr, valid, ExitOK, nil
			}
		}
		return io.MultiReader(bytes.NewReader(raw[:nRead]), r), hdr, valid, ExitOK, nil
	}
	return r, hdr, valid, ExitOK, nil
}

func mapAnalyzeError(ctx context.Context, err error) (code int, msg string) {
	if errors.Is(err, errParityLimitExceeded) {
		return ExitUsage, err.Error()
	}
	if (ctx != nil && ctx.Err() != nil) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitTimeoutOrCanceled, err.Error()
	}
	if errors.Is(err, fibc.ErrInvalidFormat) {
		return ExitVerifyFailed, err.Error()
	}
	return ExitInfra, err.Error()
}

func verifySummaryAgainstOracle(sum fibc.Summary, primes [oracle.ChallengePrimeCount]uint64) (fileTop18 string, code int, err error) {
	wantBitlen, wantTop18, err := oracle.ExpectedBitLenAndTop18(sum.N)
	if err != nil {
		return "", ExitInfra, err
	}
	if sum.Bitlen != wantBitlen {
		return "", ExitVerifyFailed, fmt.Errorf("bitlen mismatch for n=%d: got %d, want %d", sum.N, sum.Bitlen, wantBitlen)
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

func verifyWithFibCPU(
	ctx context.Context,
	cfg VerifyConfig,
	deps verifyDeps,
	sum fibc.Summary,
	spec *speculativeFibCPU,
) (cross, parity *bool, code int, err error) {
	if cfg.NoFibCPU {
		return nil, nil, ExitOK, nil
	}

	activeSpec := spec
	if activeSpec == nil || activeSpec.n != sum.N || activeSpec.withParity != cfg.Parity {
		bin, rErr := deps.resolveFibCPU(cfg.FibCPUBin)
		if rErr != nil {
			return nil, nil, ExitInfra, rErr
		}
		activeSpec = startSpeculativeFibCPU(ctx, cfg.Parity, deps, bin, sum.N)
		defer func() { activeSpec.abortAndWait() }()
	}

	if code, err = checkSpecCross(ctx, activeSpec, sum); err != nil {
		activeSpec.abortAndWait()
		return nil, nil, code, err
	}
	crossVal := true

	if !cfg.Parity {
		return &crossVal, nil, ExitOK, nil
	}

	if code, err = checkSpecParity(ctx, activeSpec, sum); err != nil {
		activeSpec.abortAndWait()
		return nil, nil, code, err
	}
	parityVal := true
	return &crossVal, &parityVal, ExitOK, nil
}

func checkSpecCross(ctx context.Context, activeSpec *speculativeFibCPU, sum fibc.Summary) (int, error) {
	<-activeSpec.crossDone
	if activeSpec.crossErr != nil {
		if ctx.Err() != nil {
			return ExitTimeoutOrCanceled, activeSpec.crossErr
		}
		// If computeFull failed first and canceled parCtx, surface computeFull's root error.
		if activeSpec.withParity && errors.Is(activeSpec.crossErr, context.Canceled) {
			<-activeSpec.fullDone
			if activeSpec.fullErr != nil && !errors.Is(activeSpec.fullErr, context.Canceled) {
				return ExitInfra, activeSpec.fullErr
			}
		}
		return ExitInfra, activeSpec.crossErr
	}
	if activeSpec.gotMod18 != sum.Mod10e18 {
		return ExitVerifyFailed, fmt.Errorf("FibCPU mod10e18 mismatch for n=%d: file=%q, fibcalc=%q", sum.N, sum.Mod10e18, activeSpec.gotMod18)
	}
	return ExitOK, nil
}

func checkSpecParity(ctx context.Context, activeSpec *speculativeFibCPU, sum fibc.Summary) (int, error) {
	<-activeSpec.fullDone
	if activeSpec.fullErr != nil {
		if ctx.Err() != nil {
			return ExitTimeoutOrCanceled, activeSpec.fullErr
		}
		return ExitInfra, activeSpec.fullErr
	}
	wantSHA, _, _, sErr := fibc.SHA256FromBigInt(sum.N, activeSpec.fullVal)
	if sErr != nil {
		return ExitInfra, sErr
	}
	if wantSHA != sum.SHA256 {
		return ExitVerifyFailed, fmt.Errorf("FibCPU SHA-256 parity mismatch for n=%d: file=%s, fibcalc=%s", sum.N, sum.SHA256, wantSHA)
	}
	return ExitOK, nil
}
