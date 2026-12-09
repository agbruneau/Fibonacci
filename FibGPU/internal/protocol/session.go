package protocol

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

// Exit codes mirrored from PRD 5.4 so protocol stays decoupled from internal/cli.
const (
	exitOK                = 0
	exitVerifyFailed      = 3
	exitInfra             = 4
	exitTimeoutOrCanceled = 5
)

// Config defines commit-then-challenge session parameters using stdlib types only (ADR-0001 D1).
type Config struct {
	N              uint64
	Precision      int
	ExpectedEngine string
	FibCPUBin      string
	NoFibCPU       bool
	PrimeSource    io.Reader
	CrossCheckFn   func(ctx context.Context, n uint64) (string, error)
}

// Result contains the verified COMMIT and PROOF metrics produced by RunSession.
type Result struct {
	Engine               string
	N                    uint64
	Bitlen               uint64
	NumLimbs             uint64
	SHA256               string
	Sci                  string
	MaxROE               *float64
	ComputeMS            float64
	VerifyMS             float64
	CassiniOK            bool
	DoublingOK           bool
	ChallengePrimesCount int
	FibCPUCrossCheck     *bool
}

type expectedResiduePair struct {
	fn   uint64
	fnm1 uint64
}

type sessionPrecompute struct {
	oracleDone chan struct{}
	wantBitlen uint64
	wantSci    string
	binetErr   error

	hasPrimes bool
	primes    [oracle.ChallengePrimeCount]uint64
	wantPairs [oracle.ChallengePrimeCount]expectedResiduePair
	primesErr error

	fibDone      chan struct{}
	fibcpuSHA256 string
	fibcpuErr    error
	wg           sync.WaitGroup
}

func effectivePrecision(p int) int {
	if p == 0 {
		return oracle.DefaultSciPrecision
	}
	return p
}

func shouldRunFibCPU(cfg Config) bool {
	if cfg.NoFibCPU {
		return false
	}
	if cfg.CrossCheckFn != nil {
		return true
	}
	return cfg.N <= oracle.MaxFibCPUParityN
}

func startSessionPrecompute(ctx context.Context, cfg Config) *sessionPrecompute {
	sp := &sessionPrecompute{
		oracleDone: make(chan struct{}),
	}
	prec := effectivePrecision(cfg.Precision)

	sp.wg.Add(1)
	go func() {
		defer sp.wg.Done()
		defer close(sp.oracleDone)
		sp.wantBitlen, sp.wantSci, sp.binetErr = oracle.ExpectedBitLenAndSci(cfg.N, prec)
		if cfg.PrimeSource == nil {
			primes, pErr := oracle.DrawChallengePrimes(nil)
			sp.hasPrimes = true
			sp.primes = primes
			sp.primesErr = pErr
			if pErr == nil {
				for i, p := range primes {
					fn, fnm1 := oracle.FastDoublingModPairUint64(cfg.N, p)
					sp.wantPairs[i] = expectedResiduePair{fn: fn, fnm1: fnm1}
				}
			}
		}
	}()

	if shouldRunFibCPU(cfg) {
		sp.fibDone = make(chan struct{})
		sp.wg.Add(1)
		go func() {
			defer sp.wg.Done()
			defer close(sp.fibDone)
			sp.fibcpuSHA256, sp.fibcpuErr = runFibCPUCheck(ctx, cfg)
		}()
	}

	return sp
}

func (sp *sessionPrecompute) waitAll() {
	sp.wg.Wait()
}

// RunSession executes the complete COMMIT -> CHALLENGE -> PROOF handshake against a worker.
// Independent oracle checks, FibCPU cross-check, and default challenge prime draws overlap
// with the worker's COMMIT phase while strictly preserving commit-then-challenge ordering.
func RunSession(ctx context.Context, cfg Config, workerOut io.Reader, workerIn io.WriteCloser) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	inClosed := false
	closeIn := func() error {
		if inClosed {
			return nil
		}
		inClosed = true
		return workerIn.Close()
	}
	defer func() { _ = closeIn() }()

	bgCtx, bgCancel := context.WithCancel(ctx)
	pre := startSessionPrecompute(bgCtx, cfg)
	defer func() {
		bgCancel()
		pre.waitAll()
	}()

	br := bufio.NewReaderSize(workerOut, MaxLineBytes+1)
	commitLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, err
	}
	commit, err := DecodeCommit(commitLine)
	if err != nil {
		return Result{}, err
	}
	fibcpuCross, err := prevalidateCommit(cfg, commit, pre)
	if err != nil {
		return Result{}, err
	}

	primes, wantPairs, err := resolveChallengePrimes(cfg, pre)
	if err != nil {
		return Result{}, err
	}
	proof, err := exchangeChallengeAndProof(ctx, br, workerIn, closeIn, primes)
	if err != nil {
		return Result{}, err
	}
	if err := verifyProofAgainstExpected(primes, wantPairs, proof); err != nil {
		return Result{}, err
	}
	if err := assertNoTrailingStdout(ctx, br); err != nil {
		return Result{}, err
	}

	return Result{
		Engine:               commit.Engine,
		N:                    commit.N,
		Bitlen:               commit.Bitlen,
		NumLimbs:             commit.NumLimbs,
		SHA256:               commit.SHA256,
		Sci:                  commit.Sci,
		MaxROE:               commit.MaxROE,
		ComputeMS:            commit.ComputeMS,
		VerifyMS:             proof.VerifyMS,
		CassiniOK:            proof.CassiniOK,
		DoublingOK:           proof.DoublingOK,
		ChallengePrimesCount: oracle.ChallengePrimeCount,
		FibCPUCrossCheck:     fibcpuCross,
	}, nil
}

func resolveChallengePrimes(cfg Config, pre *sessionPrecompute) ([oracle.ChallengePrimeCount]uint64, [oracle.ChallengePrimeCount]expectedResiduePair, error) {
	<-pre.oracleDone
	if pre.hasPrimes {
		if pre.primesErr != nil {
			return pre.primes, pre.wantPairs, fmt.Errorf("%w: draw challenge primes: %w", ErrWorkerInfra, pre.primesErr)
		}
		return pre.primes, pre.wantPairs, nil
	}
	primes, err := oracle.DrawChallengePrimes(cfg.PrimeSource)
	if err != nil {
		return primes, [oracle.ChallengePrimeCount]expectedResiduePair{}, fmt.Errorf("%w: draw challenge primes: %w", ErrWorkerInfra, err)
	}
	var pairs [oracle.ChallengePrimeCount]expectedResiduePair
	for i, p := range primes {
		fn, fnm1 := oracle.FastDoublingModPairUint64(cfg.N, p)
		pairs[i] = expectedResiduePair{fn: fn, fnm1: fnm1}
	}
	return primes, pairs, nil
}

func exchangeChallengeAndProof(
	ctx context.Context,
	br *bufio.Reader,
	workerIn io.WriteCloser,
	closeIn func() error,
	primes [oracle.ChallengePrimeCount]uint64,
) (ProofMessage, error) {
	challengeBytes, err := EncodeChallenge(primes)
	if err != nil {
		return ProofMessage{}, err
	}
	if _, wErr := workerIn.Write(challengeBytes); wErr != nil {
		if ctx.Err() != nil {
			return ProofMessage{}, ctx.Err()
		}
		return ProofMessage{}, fmt.Errorf("%w: write CHALLENGE: %w", ErrWorkerInfra, wErr)
	}
	if cErr := closeIn(); cErr != nil && ctx.Err() != nil {
		return ProofMessage{}, ctx.Err()
	}
	proofLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		if ctx.Err() != nil {
			return ProofMessage{}, ctx.Err()
		}
		return ProofMessage{}, err
	}
	return DecodeProof(proofLine)
}

// MapWorkerExit translates worker process exit status and protocol outcome into
// canonical fibgpu exit codes (PRD 5.4, ADR-0001 D6).
func MapWorkerExit(workerExitCode int, canceledOrTimedOut bool, protoErr error) int {
	if canceledOrTimedOut || errors.Is(protoErr, context.Canceled) || errors.Is(protoErr, context.DeadlineExceeded) {
		return exitTimeoutOrCanceled
	}
	if errors.Is(protoErr, ErrWorkerInfra) {
		return exitInfra
	}
	if workerExitCode == 4 {
		return exitInfra
	}
	if workerExitCode == 2 || workerExitCode == 3 {
		return exitVerifyFailed
	}
	if errors.Is(protoErr, ErrVerifyMismatch) || errors.Is(protoErr, ErrProtocolViolation) {
		return exitVerifyFailed
	}
	if workerExitCode == 0 && protoErr == nil {
		return exitOK
	}
	if workerExitCode == 0 {
		return exitVerifyFailed
	}
	return exitInfra
}

func prevalidateCommit(cfg Config, commit CommitMessage, pre *sessionPrecompute) (*bool, error) {
	if cfg.ExpectedEngine != "" && commit.Engine != cfg.ExpectedEngine {
		return nil, fmt.Errorf("%w: expected engine %q, got %q", ErrProtocolViolation, cfg.ExpectedEngine, commit.Engine)
	}
	if commit.N != cfg.N {
		return nil, fmt.Errorf("%w: COMMIT n=%d != requested n=%d", ErrVerifyMismatch, commit.N, cfg.N)
	}

	<-pre.oracleDone
	if pre.binetErr != nil {
		return nil, fmt.Errorf("%w: %w", ErrWorkerInfra, pre.binetErr)
	}
	if commit.Bitlen != pre.wantBitlen {
		return nil, fmt.Errorf("%w: COMMIT bitlen=%d != expected %d", ErrVerifyMismatch, commit.Bitlen, pre.wantBitlen)
	}

	var wantLimbs uint64
	if pre.wantBitlen > 0 {
		wantLimbs = (pre.wantBitlen-1)/64 + 1
	}
	if commit.NumLimbs != wantLimbs {
		return nil, fmt.Errorf("%w: COMMIT num_limbs=%d != expected %d", ErrVerifyMismatch, commit.NumLimbs, wantLimbs)
	}
	if commit.Sci != pre.wantSci {
		return nil, fmt.Errorf("%w: COMMIT sci=%q != expected %q", ErrVerifyMismatch, commit.Sci, pre.wantSci)
	}

	if pre.fibDone == nil {
		return nil, nil
	}

	<-pre.fibDone
	if pre.fibcpuErr != nil {
		return nil, pre.fibcpuErr
	}
	if pre.fibcpuSHA256 != commit.SHA256 {
		return nil, fmt.Errorf("%w: COMMIT sha256=%q != FibCPU %q", ErrVerifyMismatch, commit.SHA256, pre.fibcpuSHA256)
	}
	ok := true
	return &ok, nil
}

func runFibCPUCheck(ctx context.Context, cfg Config) (string, error) {
	if cfg.CrossCheckFn != nil {
		shaHex, err := cfg.CrossCheckFn(ctx, cfg.N)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
		}
		return shaHex, nil
	}
	bin, err := oracle.ResolveFibCPUBin(cfg.FibCPUBin)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	shaHex, err := (oracle.FibCPUAdapter{}).ComputeFIBCSHA256(ctx, bin, cfg.N)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	return shaHex, nil
}

func verifyProofAgainstExpected(
	primes [oracle.ChallengePrimeCount]uint64,
	wantPairs [oracle.ChallengePrimeCount]expectedResiduePair,
	proof ProofMessage,
) error {
	if !proof.CassiniOK {
		return fmt.Errorf("%w: worker reported cassini_ok=false", ErrVerifyMismatch)
	}
	if !proof.DoublingOK {
		return fmt.Errorf("%w: worker reported doubling_ok=false", ErrVerifyMismatch)
	}
	for i, p := range primes {
		gotFn, err := ParseStrictUint64String(proof.FnModP[i])
		if err != nil {
			return fmt.Errorf("%w: fn_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		gotFnm1, err := ParseStrictUint64String(proof.Fnm1ModP[i])
		if err != nil {
			return fmt.Errorf("%w: fnm1_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		want := wantPairs[i]
		if gotFn != want.fn || gotFnm1 != want.fnm1 {
			return fmt.Errorf("%w: residue mismatch on prime[%d]=%d (got=(%d,%d), want=(%d,%d))",
				ErrVerifyMismatch, i, p, gotFn, gotFnm1, want.fn, want.fnm1)
		}
	}
	return nil
}

func assertNoTrailingStdout(ctx context.Context, br *bufio.Reader) error {
	b, err := br.ReadByte()
	if err == nil {
		return fmt.Errorf("%w: stray trailing byte 0x%02x after PROOF", ErrProtocolViolation, b)
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: trailing read error: %w", ErrWorkerInfra, err)
}
