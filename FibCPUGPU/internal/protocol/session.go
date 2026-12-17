package protocol

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
)

// Exit codes mirrored from ADR-0001 / CLI contract so protocol stays decoupled from internal/cli.
const (
	exitOK                = 0
	exitVerifyFailed      = 3
	exitInfra             = 4
	exitTimeoutOrCanceled = 5
)

// Config defines an IPC v3 worker session across calc, dag-list, range, stride, and stream modes.
type Config struct {
	Mode               string
	Targets            []uint64
	DAGPlan            *dag.Plan
	HasPlanFile        bool
	ExpectedPlanSHA256 string
	Start              uint64
	End                uint64
	Step               uint64
	Format             string
	Precision          int
	ExpectedEngine     string
	PrimeSource        io.Reader
	DestPath           string
	TempPath           string
	IPCOutPath         string
	PlanPath           string
	SpillPaths         []string
}

// VerifiedItem records per-milestone verification metrics in calc and dag-list modes.
type VerifiedItem struct {
	ItemIndex int
	N         uint64
	Bitlen    uint64
	NumLimbs  uint64
	StepOp    string
	SHA256    string
	Sci       string
	ComputeMS float64
	VerifyMS  float64
}

// Result summarizes the verified session and decoded DONE envelope.
type Result struct {
	Engine string
	Mode   string
	Items  []VerifiedItem
	Done   DoneMsg
}

// RunSession executes the strict IPC v3 state machine (Mode A stdout or Mode B --ipc-out)
// and commits TempPath -> DestPath atomically only after DONE validation succeeds.
func RunSession(ctx context.Context, cfg Config, workerOut io.Reader, workerIn io.WriteCloser) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	committed := false
	defer func() {
		if workerIn != nil {
			_ = workerIn.Close()
		}
		CleanupTempFiles(cfg.PlanPath, cfg.IPCOutPath)
		CleanupTempFiles(cfg.SpillPaths...)
		if !committed {
			CleanupTempFiles(cfg.TempPath)
		}
	}()

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	var res Result
	var err error
	if cfg.IPCOutPath != "" {
		res, err = runModeBSession(ctx, cfg, workerOut)
	} else {
		res, err = runModeASession(ctx, cfg, workerOut, workerIn)
	}
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, err
	}

	if cfg.DestPath != "" && cfg.TempPath != "" {
		if cErr := AtomicFileCommit(cfg.TempPath, cfg.DestPath); cErr != nil {
			return Result{}, cErr
		}
		committed = true
	}
	return res, nil
}

func runModeASession(ctx context.Context, cfg Config, workerOut io.Reader, workerIn io.WriteCloser) (Result, error) {
	br := bufio.NewReaderSize(workerOut, MaxLineBytes+1)
	initLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return Result{}, wrapCtxOrErr(ctx, err)
	}
	initMsg, err := DecodeInit(initLine)
	if err != nil {
		return Result{}, err
	}
	if vErr := validateInitAgainstConfig(cfg, initMsg); vErr != nil {
		return Result{}, vErr
	}

	if initMsg.Mode == ModeRange || initMsg.Mode == ModeStride || initMsg.Mode == ModeStream {
		doneMsg, dErr := readAndValidateStreamDone(ctx, br, cfg, initMsg)
		if dErr != nil {
			return Result{}, dErr
		}
		return Result{Engine: initMsg.Engine, Mode: initMsg.Mode, Done: doneMsg}, nil
	}

	items, doneMsg, err := runMilestoneLoop(ctx, br, workerIn, cfg, initMsg.ItemCount)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Engine: initMsg.Engine,
		Mode:   initMsg.Mode,
		Items:  items,
		Done:   doneMsg,
	}, nil
}

func runModeBSession(ctx context.Context, cfg Config, workerOut io.Reader) (Result, error) {
	if cfg.Mode != ModeRange && cfg.Mode != ModeStride && cfg.Mode != ModeStream {
		return Result{}, fmt.Errorf("%w: --ipc-out Mode B valid only for range/stride/stream, got %q", ErrProtocolViolation, cfg.Mode)
	}
	if workerOut != nil {
		if _, err := io.Copy(io.Discard, workerOut); err != nil {
			return Result{}, wrapCtxOrErr(ctx, fmt.Errorf("%w: drain worker stdout: %w", ErrWorkerInfra, err))
		}
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}

	ipcData, err := os.ReadFile(cfg.IPCOutPath)
	if err != nil {
		return Result{}, fmt.Errorf("%w: read --ipc-out %s: %w", ErrWorkerInfra, cfg.IPCOutPath, err)
	}
	br := bufio.NewReaderSize(bytesReader(ipcData), MaxLineBytes+1)
	initLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return Result{}, err
	}
	initMsg, err := DecodeInit(initLine)
	if err != nil {
		return Result{}, err
	}
	if vErr := validateInitAgainstConfig(cfg, initMsg); vErr != nil {
		return Result{}, vErr
	}
	doneMsg, err := readAndValidateStreamDone(ctx, br, cfg, initMsg)
	if err != nil {
		return Result{}, err
	}
	return Result{Engine: initMsg.Engine, Mode: initMsg.Mode, Done: doneMsg}, nil
}

func bytesReader(data []byte) io.Reader {
	return &sliceReader{buf: data}
}

type sliceReader struct {
	buf []byte
	off int
}

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.off >= len(r.buf) {
		return 0, io.EOF
	}
	n := copy(p, r.buf[r.off:])
	r.off += n
	return n, nil
}

func validateInitAgainstConfig(cfg Config, initMsg InitMsg) error {
	if cfg.ExpectedEngine != "" && initMsg.Engine != cfg.ExpectedEngine {
		return fmt.Errorf("%w: expected engine %q, got %q", ErrProtocolViolation, cfg.ExpectedEngine, initMsg.Engine)
	}
	if cfg.Mode != "" && initMsg.Mode != cfg.Mode {
		return fmt.Errorf("%w: expected mode %q, got %q", ErrProtocolViolation, cfg.Mode, initMsg.Mode)
	}
	if cfg.ExpectedPlanSHA256 != "" && initMsg.PlanSHA256 != cfg.ExpectedPlanSHA256 {
		return fmt.Errorf("%w: plan_sha256 mismatch: got %q, want %q", ErrVerifyMismatch, initMsg.PlanSHA256, cfg.ExpectedPlanSHA256)
	}
	if initMsg.Mode == ModeCalc || initMsg.Mode == ModeDagList {
		if len(cfg.Targets) > 0 && initMsg.ItemCount != len(cfg.Targets) {
			return fmt.Errorf("%w: INIT item_count=%d != expected %d", ErrProtocolViolation, initMsg.ItemCount, len(cfg.Targets))
		}
		return nil
	}
	if initMsg.Mode == ModeRange || initMsg.Mode == ModeStride || initMsg.Mode == ModeStream {
		return validateInitRangeBounds(cfg, initMsg)
	}
	return nil
}

func validateInitRangeBounds(cfg Config, initMsg InitMsg) error {
	if initMsg.Start == nil || *initMsg.Start != cfg.Start || initMsg.End == nil || *initMsg.End != cfg.End {
		return fmt.Errorf("%w: INIT bounds mismatch (got start=%v end=%v, want %d..%d)",
			ErrProtocolViolation, initMsg.Start, initMsg.End, cfg.Start, cfg.End)
	}
	if (initMsg.Mode == ModeStride || cfg.Step > 0) && (initMsg.Step == nil || *initMsg.Step != cfg.Step) {
		return fmt.Errorf("%w: INIT step mismatch (got %v, want %d)", ErrProtocolViolation, initMsg.Step, cfg.Step)
	}
	return nil
}

func runMilestoneLoop(
	ctx context.Context,
	br *bufio.Reader,
	workerIn io.WriteCloser,
	cfg Config,
	itemCount int,
) ([]VerifiedItem, DoneMsg, error) {
	prec := cfg.Precision
	if prec == 0 {
		prec = 7
	}
	rng := cfg.PrimeSource
	if rng == nil {
		rng = rand.Reader
	}

	items := make([]VerifiedItem, 0, itemCount)
	for idx := 0; idx < itemCount; idx++ {
		item, err := exchangeMilestone(ctx, br, workerIn, rng, prec, cfg.Targets, cfg.DAGPlan, idx)
		if err != nil {
			return nil, DoneMsg{}, err
		}
		items = append(items, item)
	}

	if err := workerIn.Close(); err != nil && ctx.Err() != nil {
		return nil, DoneMsg{}, ctx.Err()
	}

	doneLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return nil, DoneMsg{}, wrapCtxOrErr(ctx, err)
	}
	doneMsg, err := DecodeDone(doneLine)
	if err != nil {
		return nil, DoneMsg{}, err
	}
	if doneMsg.ItemsVerified != itemCount {
		return nil, DoneMsg{}, fmt.Errorf("%w: DONE items_verified=%d, want %d", ErrVerifyMismatch, doneMsg.ItemsVerified, itemCount)
	}
	if err := assertNoTrailingOutput(ctx, br); err != nil {
		return nil, DoneMsg{}, err
	}
	return items, doneMsg, nil
}

func readAndVerifyCommitItem(
	ctx context.Context,
	br *bufio.Reader,
	prec int,
	targets []uint64,
	dagPlan *dag.Plan,
	idx int,
) (CommitItemMsg, error) {
	commitLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return CommitItemMsg{}, wrapCtxOrErr(ctx, err)
	}
	commitMsg, err := DecodeCommitItem(commitLine)
	if err != nil {
		return CommitItemMsg{}, err
	}
	if commitMsg.ItemIndex != idx {
		return CommitItemMsg{}, fmt.Errorf("%w: COMMIT_ITEM item_index=%d, want %d", ErrProtocolViolation, commitMsg.ItemIndex, idx)
	}
	if idx < len(targets) && commitMsg.N != targets[idx] {
		return CommitItemMsg{}, fmt.Errorf("%w: COMMIT_ITEM n=%d, want %d", ErrVerifyMismatch, commitMsg.N, targets[idx])
	}
	if dErr := verifyCommitAgainstDAGPlan(commitMsg, dagPlan); dErr != nil {
		return CommitItemMsg{}, dErr
	}
	if vErr := verifyCommitAgainstOracle(commitMsg, prec); vErr != nil {
		return CommitItemMsg{}, vErr
	}
	return commitMsg, nil
}

func exchangeMilestone(
	ctx context.Context,
	br *bufio.Reader,
	workerIn io.WriteCloser,
	rng io.Reader,
	prec int,
	targets []uint64,
	dagPlan *dag.Plan,
	idx int,
) (VerifiedItem, error) {
	commitMsg, cErr := readAndVerifyCommitItem(ctx, br, prec, targets, dagPlan, idx)
	if cErr != nil {
		return VerifiedItem{}, cErr
	}

	primes, pErr := oracle.SampleChallengePrimesFrom(rng, oracle.ChallengePrimeCount)
	if pErr != nil || len(primes) != oracle.ChallengePrimeCount {
		return VerifiedItem{}, fmt.Errorf("%w: draw challenge primes: %v", ErrWorkerInfra, pErr)
	}
	var primeArr [oracle.ChallengePrimeCount]uint64
	copy(primeArr[:], primes)
	chBytes, eErr := EncodeChallengeItem(idx, primeArr)
	if eErr != nil {
		return VerifiedItem{}, eErr
	}
	if _, wErr := workerIn.Write(chBytes); wErr != nil {
		return VerifiedItem{}, wrapCtxOrErr(ctx, fmt.Errorf("%w: write CHALLENGE_ITEM: %w", ErrWorkerInfra, wErr))
	}

	proofLine, rErr := ReadBoundedJSONLine(br)
	if rErr != nil {
		return VerifiedItem{}, wrapCtxOrErr(ctx, rErr)
	}
	proofMsg, dErr := DecodeProofItem(proofLine)
	if dErr != nil {
		return VerifiedItem{}, dErr
	}
	if proofMsg.ItemIndex != idx {
		return VerifiedItem{}, fmt.Errorf("%w: PROOF_ITEM item_index=%d, want %d", ErrProtocolViolation, proofMsg.ItemIndex, idx)
	}
	if vErr := verifyProofAgainstOracle(commitMsg.N, primeArr, proofMsg); vErr != nil {
		return VerifiedItem{}, vErr
	}

	return VerifiedItem{
		ItemIndex: idx,
		N:         commitMsg.N,
		Bitlen:    commitMsg.Bitlen,
		NumLimbs:  commitMsg.NumLimbs,
		StepOp:    commitMsg.StepOp,
		SHA256:    commitMsg.SHA256,
		Sci:       commitMsg.Sci,
		ComputeMS: commitMsg.ComputeMS,
		VerifyMS:  proofMsg.VerifyMS,
	}, nil
}

func verifyCommitAgainstDAGPlan(commit CommitItemMsg, dagPlan *dag.Plan) error {
	dagBL, err := dag.PredictedBitlen(commit.N)
	if err != nil {
		return fmt.Errorf("%w: dag bitlen: %w", ErrWorkerInfra, err)
	}
	if commit.Bitlen != dagBL {
		return fmt.Errorf("%w: COMMIT_ITEM bitlen=%d != dag predicted_bitlen %d", ErrVerifyMismatch, commit.Bitlen, dagBL)
	}
	if dagPlan == nil {
		return nil
	}
	for i := range dagPlan.Nodes {
		node := &dagPlan.Nodes[i]
		if node.IsTarget && node.N == commit.N {
			if commit.Bitlen != node.ExpectedBitlen {
				return fmt.Errorf("%w: COMMIT_ITEM bitlen=%d != plan predicted_bitlen %d", ErrVerifyMismatch, commit.Bitlen, node.ExpectedBitlen)
			}
			return nil
		}
	}
	return fmt.Errorf("%w: COMMIT_ITEM n=%d not marked target in DAG plan", ErrVerifyMismatch, commit.N)
}

func verifyCommitAgainstOracle(commit CommitItemMsg, prec int) error {
	wantBL, wantSci, err := oracle.ExpectedBitLenAndSci(commit.N, prec)
	if err != nil {
		return fmt.Errorf("%w: binet oracle: %w", ErrWorkerInfra, err)
	}
	if commit.Bitlen != wantBL {
		return fmt.Errorf("%w: COMMIT_ITEM bitlen=%d != expected %d", ErrVerifyMismatch, commit.Bitlen, wantBL)
	}
	var wantLimbs uint64
	if wantBL > 0 {
		wantLimbs = (wantBL-1)/64 + 1
	}
	if commit.NumLimbs != wantLimbs {
		return fmt.Errorf("%w: COMMIT_ITEM num_limbs=%d != expected %d", ErrVerifyMismatch, commit.NumLimbs, wantLimbs)
	}
	if commit.Sci != wantSci {
		return fmt.Errorf("%w: COMMIT_ITEM sci=%q != expected %q", ErrVerifyMismatch, commit.Sci, wantSci)
	}
	return nil
}

func verifyProofAgainstOracle(n uint64, primes [oracle.ChallengePrimeCount]uint64, proof ProofItemMsg) error {
	if !proof.CassiniOK {
		return fmt.Errorf("%w: PROOF_ITEM cassini_ok=false", ErrVerifyMismatch)
	}
	if !proof.StepCheckOK {
		return fmt.Errorf("%w: PROOF_ITEM step_check_ok=false", ErrVerifyMismatch)
	}
	if !proof.TailZeroOK {
		return fmt.Errorf("%w: PROOF_ITEM tail_zero_ok=false", ErrVerifyMismatch)
	}
	for i, p := range primes {
		gotFn, err := ParseStrictUint64String(proof.FnModP[i])
		if err != nil {
			return fmt.Errorf("%w: invalid fn_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		gotFnm1, err := ParseStrictUint64String(proof.Fnm1ModP[i])
		if err != nil {
			return fmt.Errorf("%w: invalid fnm1_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		wantFn, wantFnm1 := oracle.FastDoublingModPairUint64(n, p)
		if gotFn != wantFn || gotFnm1 != wantFnm1 {
			return fmt.Errorf("%w: modular challenge residue mismatch on prime[%d]=%d", ErrVerifyMismatch, i, p)
		}
	}
	return nil
}

func readAndValidateStreamDone(ctx context.Context, br *bufio.Reader, cfg Config, initMsg InitMsg) (DoneMsg, error) {
	doneLine, err := ReadBoundedJSONLine(br)
	if err != nil {
		return DoneMsg{}, wrapCtxOrErr(ctx, err)
	}
	doneMsg, err := DecodeDone(doneLine)
	if err != nil {
		return DoneMsg{}, err
	}
	if err := validateStreamDonePayload(cfg, initMsg, doneMsg); err != nil {
		return DoneMsg{}, err
	}
	if err := assertNoTrailingOutput(ctx, br); err != nil {
		return DoneMsg{}, err
	}
	return doneMsg, nil
}

func validateStreamDonePayload(cfg Config, initMsg InitMsg, doneMsg DoneMsg) error {
	if doneMsg.Count == nil || *doneMsg.Count == 0 {
		return fmt.Errorf("%w: DONE count must be > 0 for %s", ErrProtocolViolation, initMsg.Mode)
	}
	switch initMsg.Mode {
	case ModeRange, ModeStride:
		step := resolveStreamStep(cfg, initMsg)
		lastN := *initMsg.Start + ((*initMsg.End-*initMsg.Start)/step)*step
		wantBL, err := oracle.PredictedBitlenBinet(lastN)
		if err != nil {
			return fmt.Errorf("%w: binet last_bitlen: %w", ErrWorkerInfra, err)
		}
		if doneMsg.LastBitlen == nil || *doneMsg.LastBitlen != wantBL {
			return fmt.Errorf("%w: DONE last_bitlen mismatch (want %d)", ErrVerifyMismatch, wantBL)
		}
	case ModeStream:
		wantCount := (*initMsg.End - *initMsg.Start) + 1
		if *doneMsg.Count != wantCount {
			return fmt.Errorf("%w: DONE stream count=%d, want %d", ErrVerifyMismatch, *doneMsg.Count, wantCount)
		}
	}
	return nil
}

func resolveStreamStep(cfg Config, initMsg InitMsg) uint64 {
	if initMsg.Step != nil && *initMsg.Step >= 1 {
		return *initMsg.Step
	}
	if cfg.Step >= 1 {
		return cfg.Step
	}
	return 1
}

func assertNoTrailingOutput(ctx context.Context, br *bufio.Reader) error {
	extra, err := ReadBoundedJSONLine(br)
	if errors.Is(err, ErrUnexpectedWorkerEOF) {
		return nil
	}
	if err != nil {
		return wrapCtxOrErr(ctx, err)
	}
	return fmt.Errorf("%w: unexpected trailing JSONL line (%d bytes) after DONE", ErrProtocolViolation, len(extra))
}

func wrapCtxOrErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// MapWorkerExit translates worker exit codes and protocol outcomes into normative CLI exit codes.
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
