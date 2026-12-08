package protocol

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"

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
	Top18Digits          string
	Mod10e18             string
	MaxROE               *float64
	ComputeMS            float64
	VerifyMS             float64
	CassiniOK            bool
	DoublingOK           bool
	ChallengePrimesCount int
	FibCPUCrossCheck     *bool
}

// RunSession executes the complete COMMIT -> CHALLENGE -> PROOF handshake against a worker.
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

	br := bufio.NewReaderSize(workerOut, MaxLineBytes+1)
	commitLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return Result{}, err
	}
	commit, err := DecodeCommit(commitLine)
	if err != nil {
		return Result{}, err
	}
	fibcpuCross, err := prevalidateCommit(ctx, cfg, commit)
	if err != nil {
		return Result{}, err
	}

	primes, err := oracle.DrawChallengePrimes(cfg.PrimeSource)
	if err != nil {
		return Result{}, fmt.Errorf("%w: draw challenge primes: %w", ErrWorkerInfra, err)
	}
	proof, err := exchangeChallengeAndProof(ctx, br, workerIn, closeIn, primes)
	if err != nil {
		return Result{}, err
	}
	if err := verifyProofAgainstOracle(cfg.N, primes, proof); err != nil {
		return Result{}, err
	}
	if err := assertNoTrailingStdout(br); err != nil {
		return Result{}, err
	}

	return Result{
		Engine:               commit.Engine,
		N:                    commit.N,
		Bitlen:               commit.Bitlen,
		NumLimbs:             commit.NumLimbs,
		SHA256:               commit.SHA256,
		Top18Digits:          commit.Top18Digits,
		Mod10e18:             commit.Mod10e18,
		MaxROE:               commit.MaxROE,
		ComputeMS:            commit.ComputeMS,
		VerifyMS:             proof.VerifyMS,
		CassiniOK:            proof.CassiniOK,
		DoublingOK:           proof.DoublingOK,
		ChallengePrimesCount: oracle.ChallengePrimeCount,
		FibCPUCrossCheck:     fibcpuCross,
	}, nil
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

func prevalidateCommit(ctx context.Context, cfg Config, commit CommitMessage) (*bool, error) {
	if cfg.ExpectedEngine != "" && commit.Engine != cfg.ExpectedEngine {
		return nil, fmt.Errorf("%w: expected engine %q, got %q", ErrProtocolViolation, cfg.ExpectedEngine, commit.Engine)
	}
	if commit.N != cfg.N {
		return nil, fmt.Errorf("%w: COMMIT n=%d != requested n=%d", ErrVerifyMismatch, commit.N, cfg.N)
	}

	wantBitlen, err := oracle.ExpectedBitLen(cfg.N)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	if commit.Bitlen != wantBitlen {
		return nil, fmt.Errorf("%w: COMMIT bitlen=%d != expected %d", ErrVerifyMismatch, commit.Bitlen, wantBitlen)
	}

	var wantLimbs uint64
	if wantBitlen > 0 {
		wantLimbs = (wantBitlen-1)/64 + 1
	}
	if commit.NumLimbs != wantLimbs {
		return nil, fmt.Errorf("%w: COMMIT num_limbs=%d != expected %d", ErrVerifyMismatch, commit.NumLimbs, wantLimbs)
	}

	wantTop18, err := oracle.Top18Digits(cfg.N)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	if commit.Top18Digits != wantTop18 {
		return nil, fmt.Errorf("%w: COMMIT top18_digits=%q != expected %q", ErrVerifyMismatch, commit.Top18Digits, wantTop18)
	}

	wantMod18 := oracle.FormatMod10e18(cfg.N)
	if commit.Mod10e18 != wantMod18 {
		return nil, fmt.Errorf("%w: COMMIT mod10e18=%q != expected %q", ErrVerifyMismatch, commit.Mod10e18, wantMod18)
	}

	if cfg.NoFibCPU {
		return nil, nil
	}

	fibcpuMod18, err := runFibCPUCheck(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if fibcpuMod18 != commit.Mod10e18 {
		return nil, fmt.Errorf("%w: COMMIT mod10e18=%q != FibCPU %q", ErrVerifyMismatch, commit.Mod10e18, fibcpuMod18)
	}
	ok := true
	return &ok, nil
}

func runFibCPUCheck(ctx context.Context, cfg Config) (string, error) {
	if cfg.CrossCheckFn != nil {
		digits, err := cfg.CrossCheckFn(ctx, cfg.N)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
		}
		return digits, nil
	}
	bin, err := oracle.ResolveFibCPUBin(cfg.FibCPUBin)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	digits, err := (oracle.FibCPUAdapter{}).CrossCheckLastDigits18(ctx, bin, cfg.N)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %w", ErrWorkerInfra, err)
	}
	return digits, nil
}

func verifyProofAgainstOracle(n uint64, primes [oracle.ChallengePrimeCount]uint64, proof ProofMessage) error {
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
		wantFn, wantFnm1 := oracle.FastDoublingModPairUint64(n, p)
		if gotFn != wantFn || gotFnm1 != wantFnm1 {
			return fmt.Errorf("%w: residue mismatch on prime[%d]=%d (got=(%d,%d), want=(%d,%d))",
				ErrVerifyMismatch, i, p, gotFn, gotFnm1, wantFn, wantFnm1)
		}
	}
	return nil
}

func assertNoTrailingStdout(br *bufio.Reader) error {
	b, err := br.ReadByte()
	if err == nil {
		return fmt.Errorf("%w: stray trailing byte 0x%02x after PROOF", ErrProtocolViolation, b)
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return fmt.Errorf("%w: trailing read error: %w", ErrWorkerInfra, err)
}
