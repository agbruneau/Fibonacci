// Package protocol implements the JSONL v4 Commit-Then-Challenge IPC between
// fibtitan and its allowlisted native workers (fibtitan-cpu, fibtitan-cuda).
//
// Threat model boundary:
//   - In default --format sci (D-08) mode, the worker purges the full binary
//     result without opening fibc_sha256 on disk; Commit-Then-Challenge defends
//     against Silent Data Corruption (SDC), GPU/NVMe bit-flips, and arithmetic
//     bugs (< 2^-992 for k=16, < 2^-1984 for k=32), NOT against a deliberately
//     Byzantine worker that answers O(log N) modular challenges without holding
//     the committed preimage.
//   - Defense against a Byzantine prover requires --format bin with full frame
//     verification (VERIFIED_END_TO_END) or CompareCerts against an independent
//     trusted engine.
package protocol

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

const (
	// ProtocolVersion is the normative IPC JSONL control protocol version.
	ProtocolVersion = 4
	// MaxLineBytes is the strict maximum control-line payload length (4096 bytes, E-12).
	MaxLineBytes = 4096
	// MaxStderrBytes is the strict ring-buffer cap on worker stderr capture (64 KiB, E-19).
	MaxStderrBytes = 64 * 1024
)

var (
	// ErrWorkerBinaryDisallowed indicates a worker executable outside the SEC-EXEC-01 allowlist.
	ErrWorkerBinaryDisallowed = errors.New("protocol: worker binary disallowed by SEC-EXEC-01")
	// ErrWorkerBinaryMissing indicates an allowlisted worker binary was not found on disk.
	ErrWorkerBinaryMissing = errors.New("protocol: worker binary not found")
	// ErrLineTooLong indicates a control line exceeded MaxLineBytes (E-12).
	ErrLineTooLong = errors.New("protocol: IPC control line exceeds 4096 bytes")
	// ErrProtocolViolation indicates malformed JSONL, version mismatch, or invalid state transition.
	ErrProtocolViolation = errors.New("protocol: IPC v4 protocol violation")
	// ErrWorkerError indicates an explicit ERROR message or non-zero exit from the native worker.
	ErrWorkerError = errors.New("protocol: native worker error")
	// ErrChallengeMismatch indicates a PROOF_ITEM residue failed verification against the oracle.
	ErrChallengeMismatch = errors.New("protocol: challenge residue mismatch")
	// ErrCommittedFileMismatch indicates the worker's .fibc.tmp file diverged from its commitment.
	ErrCommittedFileMismatch = errors.New("protocol: committed FIBC file verification mismatch")
)

// DAGNodePayload is the wire representation of a Milestone DAG node in INIT (E-10).
type DAGNodePayload struct {
	ID          int    `json:"id"`
	N           uint64 `json:"n"`
	Op          string `json:"op"`
	ParentA     int    `json:"parent_a"`
	ParentB     int    `json:"parent_b"`
	Delta       uint64 `json:"delta"`
	FreeParents []int  `json:"free_parents,omitempty"`
}

// DAGPayload transmits a precomputed Milestone DAG to native workers in INIT.
type DAGPayload struct {
	Nodes         []DAGNodePayload `json:"nodes"`
	TargetNodeIDs []int            `json:"target_node_ids"`
}

// InitMessage is the initial host-to-worker IPC v4 control message (PRD §5.1).
type InitMessage struct {
	Type             string      `json:"type"`
	ProtocolVersion  int         `json:"protocol_version"`
	Mode             string      `json:"mode"`
	Sequence         string      `json:"sequence,omitempty"`
	Targets          []uint64    `json:"targets"`
	Format           string      `json:"format"`
	SciPrecision     int         `json:"sci_precision"`
	PunchHole        bool        `json:"punch_hole"`
	LeafLimbs        uint64      `json:"leaf_limbs"`
	Regime           string      `json:"regime"`
	RAMBudgetBytes   uint64      `json:"ram_budget_bytes"`
	CompactMode      string      `json:"compact_mode"`
	OutputTmpPath    string      `json:"output_tmp_path,omitempty"`
	SpillDir         string      `json:"spill_dir,omitempty"`
	Threads          int         `json:"threads,omitempty"`
	MerkleChunkBytes uint64      `json:"merkle_chunk_bytes,omitempty"`
	CheckpointDir    string      `json:"checkpoint_dir,omitempty"`
	CheckpointPolicy string      `json:"checkpoint_policy,omitempty"`
	ResumePath       string      `json:"resume_path,omitempty"`
	KeepCheckpoints  bool        `json:"keep_checkpoints,omitempty"`
	DAG              *DAGPayload `json:"dag,omitempty"`
}

// ProgressMessage is an asynchronous worker-to-host telemetry update.
type ProgressMessage struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocol_version"`
	Phase           string `json:"phase"`
	Step            uint64 `json:"step"`
	TotalSteps      uint64 `json:"total_steps"`
	ElapsedMS       uint64 `json:"elapsed_ms"`
}

// CommitItemMessage fixes a worker's result commitment prior to challenge sampling.
type CommitItemMessage struct {
	Type                  string   `json:"type"`
	ProtocolVersion       int      `json:"protocol_version"`
	ItemIndex             int      `json:"item_index"`
	N                     uint64   `json:"n"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	Sequence              string   `json:"sequence,omitempty"`
	Bitlen                uint64   `json:"bitlen"`
	Limbs                 uint64   `json:"limbs"`
	FIBCSHA256            string   `json:"fibc_sha256"`
	BoundarySHA256        string   `json:"boundary_sha256"`
	LowLimbs              []uint64 `json:"low_limbs"`
	TopLimbs              []uint64 `json:"top_limbs"`
	Sci                   string   `json:"sci"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256,omitempty"`
	LucasBitlen           uint64   `json:"lucas_bitlen,omitempty"`
	LucasLimbs            uint64   `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string   `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256,omitempty"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs,omitempty"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs,omitempty"`
	LucasSci              string   `json:"lucas_sci,omitempty"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       bool     `json:"lucas_identity_ok,omitempty"`
}

// ChallengeItemMessage delivers 16..32 freshly sampled 63-bit primes after COMMIT_ITEM.
type ChallengeItemMessage struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	ItemIndex       int      `json:"item_index"`
	Primes          []uint64 `json:"primes"`
}

// ProofItemMessage carries the worker's modular residues for CHALLENGE_ITEM.
type ProofItemMessage struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	ItemIndex       int      `json:"item_index"`
	Residues        []uint64 `json:"residues,omitempty"`
	LucasResidues   []uint64 `json:"lucas_residues,omitempty"`
}

// DoneMessage closes a successful worker session and reports peak resource telemetry.
type DoneMessage struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocol_version"`
	ItemsCompleted  int    `json:"items_completed"`
	PeakDiskBytes   uint64 `json:"peak_disk_bytes"`
	RAMPeakBytes    uint64 `json:"ram_peak_bytes,omitempty"`
	IOBackendMode   string `json:"io_backend_mode,omitempty"`
	TotalReadBytes  uint64 `json:"total_read_bytes,omitempty"`
	TotalWriteBytes uint64 `json:"total_write_bytes,omitempty"`
}

// ErrorMessage reports a fatal worker-side failure.
type ErrorMessage struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocol_version"`
	Message         string `json:"message"`
}

// CommittedResult holds one verified item and its sealed TitanCertificate from a worker session.
type CommittedResult struct {
	ItemIndex             int
	N                     uint64
	Engine                string
	Regime                string
	Sequence              string
	Bitlen                uint64
	Limbs                 uint64
	FIBCSHA256            string
	BoundarySHA256        string
	LowLimbs              []uint64
	TopLimbs              []uint64
	Sci                   string
	MerkleChunkBytes      uint64
	MerkleRootSHA256      string
	LucasBitlen           uint64
	LucasLimbs            uint64
	LUCCSHA256            string
	LucasBoundarySHA256   string
	LucasLowLimbs         []uint64
	LucasTopLimbs         []uint64
	LucasSci              string
	LucasMerkleRootSHA256 string
	LucasIdentityOK       bool
	Certificate           oracle.TitanCertificate
}

// SessionConfig configures an IPC v4 session over streams or a native worker subprocess.
type SessionConfig struct {
	WorkerBinaryPath string
	Init             InitMessage
	ChallengePrimes  int
	FinalOutputPath  string
	EmitV11Stats     bool
	ProgressWriter   io.Writer
	Quiet            bool
	RandReader       io.Reader
}

// SessionResult aggregates all verified items and session telemetry after DONE.
type SessionResult struct {
	Items           []CommittedResult
	PeakDiskBytes   uint64
	RAMPeakBytes    uint64
	IOBackendMode   string
	TotalReadBytes  uint64
	TotalWriteBytes uint64
	ElapsedMS       uint64
	StderrTail      string
}

type controlEnvelope struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocol_version"`
}

type pendingItem struct {
	commit        CommitItemMessage
	primes        []uint64
	residues      []uint64
	lucasResidues []uint64
}

type boundedRingBuffer struct {
	mu   sync.Mutex
	buf  []byte
	cap  int
	pos  int
	full bool
}

func newBoundedRingBuffer(capacity int) *boundedRingBuffer {
	return &boundedRingBuffer{
		buf: make([]byte, capacity),
		cap: capacity,
	}
}

func (b *boundedRingBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cap == 0 || len(p) == 0 {
		return len(p), nil
	}
	if len(p) >= b.cap {
		copy(b.buf, p[len(p)-b.cap:])
		b.pos = 0
		b.full = true
		return len(p), nil
	}
	first := min(len(p), b.cap-b.pos)
	copy(b.buf[b.pos:], p[:first])
	if first < len(p) {
		copy(b.buf[0:], p[first:])
	}
	nextPos := b.pos + len(p)
	if nextPos >= b.cap {
		b.full = true
		nextPos -= b.cap
	}
	b.pos = nextPos
	return len(p), nil
}

func (b *boundedRingBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.full {
		return b.cap
	}
	return b.pos
}

func (b *boundedRingBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.full {
		return string(b.buf[:b.pos])
	}
	out := make([]byte, b.cap)
	first := copy(out, b.buf[b.pos:])
	copy(out[first:], b.buf[:b.pos])
	return string(out)
}

// RunSessionStreams runs the IPC JSONL v4 Commit-Then-Challenge state machine over arbitrary I/O streams.
func RunSessionStreams(ctx context.Context, stdin io.Writer, stdout io.Reader, cfg SessionConfig) (*SessionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normCfg, err := normalizeSessionConfig(cfg)
	if err != nil {
		return nil, err
	}
	if stdin == nil || stdout == nil {
		return nil, fmt.Errorf("%w: nil IPC stream", ErrProtocolViolation)
	}

	start := time.Now()
	if wErr := writeInitLine(stdin, &normCfg.Init); wErr != nil {
		return nil, fmt.Errorf("protocol: write INIT: %w", wErr)
	}

	reader := bufio.NewReader(stdout)
	pending := make([]pendingItem, 0, len(normCfg.Init.Targets))

	for idx, targetN := range normCfg.Init.Targets {
		if cErr := ctx.Err(); cErr != nil {
			return nil, cErr
		}
		item, pErr := runSingleItemExchange(ctx, reader, stdin, idx, targetN, normCfg)
		if pErr != nil {
			return nil, pErr
		}
		pending = append(pending, item)
	}

	doneMsg, err := readDoneMessage(ctx, reader, normCfg)
	if err != nil {
		return nil, err
	}
	if doneMsg.ItemsCompleted != len(normCfg.Init.Targets) {
		return nil, fmt.Errorf("%w: DONE items_completed=%d != targets=%d",
			ErrProtocolViolation, doneMsg.ItemsCompleted, len(normCfg.Init.Targets))
	}

	elapsedMS := durationToUint64MS(time.Since(start))
	items, err := sealSessionItems(pending, doneMsg, elapsedMS, normCfg)
	if err != nil {
		return nil, err
	}

	return &SessionResult{
		Items:           items,
		PeakDiskBytes:   doneMsg.PeakDiskBytes,
		RAMPeakBytes:    doneMsg.RAMPeakBytes,
		IOBackendMode:   doneMsg.IOBackendMode,
		TotalReadBytes:  doneMsg.TotalReadBytes,
		TotalWriteBytes: doneMsg.TotalWriteBytes,
		ElapsedMS:       elapsedMS,
	}, nil
}

// RunWorkerProcess executes an allowlisted native worker (fibtitan-cpu or fibtitan-cuda) directly
// without any shell, runs the IPC v4 session, verifies committed .fibc.tmp in O(1) RAM, and
// atomically publishes FinalOutputPath while guaranteeing cleanup on failure or cancellation.
func RunWorkerProcess(ctx context.Context, cfg SessionConfig) (*SessionResult, error) {
	absBin, err := validateWorkerBinary(cfg.WorkerBinaryPath)
	if err != nil {
		return nil, err
	}
	normCfg, err := normalizeSessionConfig(cfg)
	if err != nil {
		return nil, err
	}

	tmpPath, err := prepareBinTmpPath(&normCfg)
	if err != nil {
		return nil, err
	}
	published := false
	defer func() {
		if tmpPath != "" && !published {
			_ = os.Remove(tmpPath)
		}
	}()

	res, err := executeWorkerCommand(ctx, absBin, normCfg)
	if err != nil {
		return nil, err
	}
	if tmpPath != "" {
		if pErr := verifyAndPublishBinOutput(tmpPath, normCfg.FinalOutputPath, res.Items); pErr != nil {
			return nil, pErr
		}
		published = true
	}
	return res, nil
}

func executeWorkerCommand(ctx context.Context, absBin string, cfg SessionConfig) (*SessionResult, error) {
	cmd := exec.CommandContext(ctx, absBin, "--stdio-v4")
	stderrBuf := newBoundedRingBuffer(MaxStderrBytes)
	cmd.Stderr = stderrBuf

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: open worker stdin: %w", ErrWorkerError, err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return nil, fmt.Errorf("%w: open worker stdout: %w", ErrWorkerError, err)
	}
	if startErr := cmd.Start(); startErr != nil {
		_ = stdinPipe.Close()
		return nil, fmt.Errorf("%w: start worker: %w", ErrWorkerError, startErr)
	}

	res, sessErr := RunSessionStreams(ctx, stdinPipe, stdoutPipe, cfg)
	_ = stdinPipe.Close()
	if sessErr != nil {
		killAndWait(cmd)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, sessErr
	}

	if waitErr := cmd.Wait(); waitErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		tail := strings.TrimSpace(stderrBuf.String())
		return nil, fmt.Errorf("%w: worker exited with %w (stderr: %s)", ErrWorkerError, waitErr, tail)
	}
	res.StderrTail = stderrBuf.String()
	return res, nil
}

func verifyAndPublishBinOutput(tmpPath, finalPath string, items []CommittedResult) error {
	if err := verifyCommittedFIBCFile(tmpPath, items); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return fmt.Errorf("protocol: atomic rename to %s: %w", finalPath, err)
	}
	return nil
}

func validateWorkerBinary(workerPath string) (string, error) {
	trimmed := strings.TrimSpace(workerPath)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty worker path", ErrWorkerBinaryDisallowed)
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrWorkerBinaryDisallowed, err)
	}
	base := strings.ToLower(filepath.Base(absPath))
	switch base {
	case "fibtitan-cpu", "fibtitan-cuda", "fibtitan-cpu.exe", "fibtitan-cuda.exe":
	default:
		return "", fmt.Errorf("%w: %q", ErrWorkerBinaryDisallowed, base)
	}
	info, statErr := os.Stat(absPath)
	if statErr != nil || info.IsDir() {
		return "", fmt.Errorf("%w: %s", ErrWorkerBinaryMissing, absPath)
	}
	return absPath, nil
}

func prepareBinTmpPath(cfg *SessionConfig) (string, error) {
	if cfg.Init.Format != "bin" {
		return "", nil
	}
	if strings.TrimSpace(cfg.FinalOutputPath) == "" {
		return "", fmt.Errorf("%w: format bin requires FinalOutputPath", ErrProtocolViolation)
	}
	outAbs, err := filepath.Abs(cfg.FinalOutputPath)
	if err != nil {
		return "", fmt.Errorf("protocol: resolve output path: %w", err)
	}
	cfg.FinalOutputPath = outAbs
	dir := filepath.Dir(outAbs)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return "", fmt.Errorf("protocol: create output dir: %w", mkErr)
	}
	tmpPattern := ".fibtitan-*.fibc.tmp"
	if cfg.Init.Sequence == "lucas" {
		tmpPattern = ".fibtitan-*.lucc.tmp"
	}
	f, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return "", fmt.Errorf("protocol: create temp output: %w", err)
	}
	tmpPath := f.Name()
	if closeErr := f.Close(); closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("protocol: close temp output: %w", closeErr)
	}
	cfg.Init.OutputTmpPath = tmpPath
	return tmpPath, nil
}

func killAndWait(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
}

func normalizeSessionConfig(cfg SessionConfig) (SessionConfig, error) {
	if len(cfg.Init.Targets) == 0 {
		return SessionConfig{}, fmt.Errorf("%w: empty targets in INIT", ErrProtocolViolation)
	}
	if cfg.Init.SciPrecision == 0 {
		cfg.Init.SciPrecision = fibc.DefaultSciPrecision
	}
	if cfg.Init.SciPrecision < fibc.MinSciPrecision || cfg.Init.SciPrecision > fibc.MaxSciPrecision {
		return SessionConfig{}, fmt.Errorf("%w: invalid sci_precision %d", ErrProtocolViolation, cfg.Init.SciPrecision)
	}
	if cfg.ChallengePrimes == 0 {
		cfg.ChallengePrimes = oracle.DefaultChallengePrimes
	}
	if cfg.ChallengePrimes < oracle.MinChallengePrimes || cfg.ChallengePrimes > oracle.MaxChallengePrimes {
		return SessionConfig{}, fmt.Errorf("%w: challenge_primes %d not in [%d,%d]",
			ErrProtocolViolation, cfg.ChallengePrimes, oracle.MinChallengePrimes, oracle.MaxChallengePrimes)
	}
	if cfg.RandReader == nil {
		cfg.RandReader = rand.Reader
	}
	cfg.Init.Type = "INIT"
	cfg.Init.ProtocolVersion = ProtocolVersion
	if cfg.Init.Mode == "" {
		cfg.Init.Mode = "calc"
	}
	if cfg.Init.Format == "" {
		cfg.Init.Format = "sci"
	}
	if cfg.Init.CompactMode == "" {
		cfg.Init.CompactMode = "auto"
	}
	switch cfg.Init.Sequence {
	case "", "fib":
		cfg.Init.Sequence = ""
	case "lucas", "pair":
	default:
		return SessionConfig{}, fmt.Errorf("%w: invalid sequence %q", ErrProtocolViolation, cfg.Init.Sequence)
	}
	return cfg, nil
}

func runSingleItemExchange(
	ctx context.Context,
	reader *bufio.Reader,
	stdin io.Writer,
	idx int,
	targetN uint64,
	cfg SessionConfig,
) (pendingItem, error) {
	commit, err := readCommitMessage(ctx, reader, cfg)
	if err != nil {
		return pendingItem{}, err
	}
	if vErr := validateCommitMessage(&commit, idx, targetN, cfg.Init); vErr != nil {
		return pendingItem{}, vErr
	}

	primes, err := oracle.DrawChallengePrimesFrom(cfg.RandReader, cfg.ChallengePrimes)
	if err != nil {
		return pendingItem{}, fmt.Errorf("protocol: draw challenge primes: %w", err)
	}
	chal := ChallengeItemMessage{
		Type:            "CHALLENGE_ITEM",
		ProtocolVersion: ProtocolVersion,
		ItemIndex:       idx,
		Primes:          primes,
	}
	if wErr := writeJSONLine(stdin, chal); wErr != nil {
		return pendingItem{}, fmt.Errorf("protocol: write CHALLENGE_ITEM: %w", wErr)
	}

	proof, err := readProofMessage(ctx, reader, cfg)
	if err != nil {
		return pendingItem{}, err
	}
	if pErr := validateProofMessageForSeq(&proof, idx, targetN, primes, cfg.Init.Sequence); pErr != nil {
		return pendingItem{}, pErr
	}
	return pendingItem{
		commit:        commit,
		primes:        primes,
		residues:      proof.Residues,
		lucasResidues: proof.LucasResidues,
	}, nil
}

func readCommitMessage(ctx context.Context, reader *bufio.Reader, cfg SessionConfig) (CommitItemMessage, error) {
	raw, env, err := readNextNonProgress(ctx, reader, cfg)
	if err != nil {
		return CommitItemMessage{}, err
	}
	if env.Type != "COMMIT_ITEM" {
		return CommitItemMessage{}, fmt.Errorf("%w: expected COMMIT_ITEM, got %q", ErrProtocolViolation, env.Type)
	}
	var msg CommitItemMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return CommitItemMessage{}, fmt.Errorf("%w: decode COMMIT_ITEM: %w", ErrProtocolViolation, err)
	}
	return msg, nil
}

func readProofMessage(ctx context.Context, reader *bufio.Reader, cfg SessionConfig) (ProofItemMessage, error) {
	raw, env, err := readNextNonProgress(ctx, reader, cfg)
	if err != nil {
		return ProofItemMessage{}, err
	}
	if env.Type != "PROOF_ITEM" {
		return ProofItemMessage{}, fmt.Errorf("%w: expected PROOF_ITEM, got %q", ErrProtocolViolation, env.Type)
	}
	var msg ProofItemMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return ProofItemMessage{}, fmt.Errorf("%w: decode PROOF_ITEM: %w", ErrProtocolViolation, err)
	}
	return msg, nil
}

func readDoneMessage(ctx context.Context, reader *bufio.Reader, cfg SessionConfig) (DoneMessage, error) {
	raw, env, err := readNextNonProgress(ctx, reader, cfg)
	if err != nil {
		return DoneMessage{}, err
	}
	if env.Type != "DONE" {
		return DoneMessage{}, fmt.Errorf("%w: expected DONE, got %q", ErrProtocolViolation, env.Type)
	}
	var msg DoneMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return DoneMessage{}, fmt.Errorf("%w: decode DONE: %w", ErrProtocolViolation, err)
	}
	return msg, nil
}

func readNextNonProgress(ctx context.Context, reader *bufio.Reader, cfg SessionConfig) ([]byte, controlEnvelope, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, controlEnvelope{}, err
		}
		raw, err := readNextControlMsg(reader)
		if err != nil {
			if errors.Is(err, ErrLineTooLong) {
				return nil, controlEnvelope{}, err
			}
			return nil, controlEnvelope{}, fmt.Errorf("%w: read control message: %w", ErrProtocolViolation, err)
		}
		var env controlEnvelope
		if uErr := json.Unmarshal(raw, &env); uErr != nil {
			return nil, controlEnvelope{}, fmt.Errorf("%w: malformed JSON line: %w", ErrProtocolViolation, uErr)
		}
		if env.ProtocolVersion != ProtocolVersion {
			return nil, controlEnvelope{}, fmt.Errorf("%w: protocol_version %d != %d",
				ErrProtocolViolation, env.ProtocolVersion, ProtocolVersion)
		}
		switch env.Type {
		case "PROGRESS":
			if pErr := handleProgressLine(raw, cfg); pErr != nil {
				return nil, controlEnvelope{}, pErr
			}
		case "ERROR":
			var errMsg ErrorMessage
			if uErr := json.Unmarshal(raw, &errMsg); uErr != nil {
				return nil, controlEnvelope{}, fmt.Errorf("%w: decode ERROR: %w", ErrProtocolViolation, uErr)
			}
			return nil, controlEnvelope{}, fmt.Errorf("%w: %s", ErrWorkerError, errMsg.Message)
		default:
			return raw, env, nil
		}
	}
}

func handleProgressLine(raw []byte, cfg SessionConfig) error {
	var msg ProgressMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return fmt.Errorf("%w: decode PROGRESS: %w", ErrProtocolViolation, err)
	}
	if !cfg.Quiet && cfg.ProgressWriter != nil {
		_, _ = fmt.Fprintf(cfg.ProgressWriter, "[worker] phase=%s step=%d/%d elapsed=%dms\n",
			msg.Phase, msg.Step, msg.TotalSteps, msg.ElapsedMS)
	}
	return nil
}

func readNextControlMsg(r *bufio.Reader) ([]byte, error) {
	lr := io.LimitReader(r, MaxLineBytes+1)
	buf := make([]byte, 0, 256)
	var one [1]byte
	for {
		n, err := lr.Read(one[:])
		if n == 1 {
			if one[0] == '\n' {
				return bytes.TrimSuffix(buf, []byte{'\r'}), nil
			}
			if len(buf) >= MaxLineBytes {
				return nil, fmt.Errorf("%w: exceeds %d bytes", ErrLineTooLong, MaxLineBytes)
			}
			buf = append(buf, one[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(buf) == 0 {
					return nil, io.EOF
				}
				return bytes.TrimSuffix(buf, []byte{'\r'}), nil
			}
			return nil, err
		}
	}
}

func writeInitLine(w io.Writer, initMsg *InitMessage) error {
	data, err := json.Marshal(initMsg)
	if err != nil {
		return err
	}
	if len(data) > MaxLineBytes && initMsg.DAG != nil {
		// Omit INIT.dag when serialized INIT exceeds 4096 bytes; workers reconstruct
		// the identical deterministic Milestone DAG from INIT.targets (PLAN T1.10).
		initMsg.DAG = nil
		data, err = json.Marshal(initMsg)
		if err != nil {
			return err
		}
	}
	if len(data) > MaxLineBytes {
		return fmt.Errorf("%w: outgoing INIT %d > %d", ErrLineTooLong, len(data), MaxLineBytes)
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func writeJSONLine(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > MaxLineBytes {
		return fmt.Errorf("%w: outgoing line %d > %d", ErrLineTooLong, len(data), MaxLineBytes)
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func validateCommitMessage(c *CommitItemMessage, wantIdx int, wantN uint64, initMsg InitMessage) error {
	if c.ItemIndex != wantIdx || c.N != wantN {
		return fmt.Errorf("%w: commit (idx=%d,n=%d) != expected (%d,%d)",
			ErrProtocolViolation, c.ItemIndex, c.N, wantIdx, wantN)
	}
	if c.Engine == "" || c.Regime == "" {
		return fmt.Errorf("%w: empty engine or regime in COMMIT_ITEM", ErrProtocolViolation)
	}
	if !c.ParentCassiniOK || !c.StepModOK {
		return fmt.Errorf("%w: worker witness flags false (cassini=%t step=%t)",
			ErrProtocolViolation, c.ParentCassiniOK, c.StepModOK)
	}
	wantSeq := normalizeProtoSequence(initMsg.Sequence)
	if wantSeq != "fib" {
		return validateLucasOrPairCommit(c, wantN, wantSeq, initMsg)
	}
	if c.Sequence != "" && c.Sequence != "fib" {
		return fmt.Errorf("%w: unexpected sequence %q in fib COMMIT_ITEM", ErrProtocolViolation, c.Sequence)
	}
	return validateFibCommitFields(c, wantN, initMsg)
}

func validateFibCommitFields(c *CommitItemMessage, wantN uint64, initMsg InitMessage) error {
	wantBitlen := oracle.ExactBitlen(wantN)
	if c.Bitlen != wantBitlen {
		return fmt.Errorf("%w: commit bitlen %d != exact %d", ErrProtocolViolation, c.Bitlen, wantBitlen)
	}
	wantLimbs := fibc.LimbsCount(wantBitlen)
	if c.Limbs != wantLimbs {
		return fmt.Errorf("%w: commit limbs %d != expected %d", ErrProtocolViolation, c.Limbs, wantLimbs)
	}
	if !isLowerHex64(c.FIBCSHA256) || !isLowerHex64(c.BoundarySHA256) {
		return fmt.Errorf("%w: invalid hex digest in COMMIT_ITEM", ErrProtocolViolation)
	}
	return validateCommitBoundariesAndSci(c, wantN, initMsg)
}

func validateCommitBoundariesAndSci(c *CommitItemMessage, wantN uint64, initMsg InitMessage) error {
	wantWin := min(c.Limbs, fibc.BoundaryLimbWindow)
	if uint64(len(c.LowLimbs)) != wantWin || uint64(len(c.TopLimbs)) != wantWin {
		return fmt.Errorf("%w: boundary limbs window mismatch", ErrProtocolViolation)
	}
	wantBoundary := fibc.BoundarySHA256(c.N, c.Bitlen, c.Limbs, c.LowLimbs, c.TopLimbs)
	if c.BoundarySHA256 != wantBoundary {
		return fmt.Errorf("%w: boundary_sha256 mismatch", ErrProtocolViolation)
	}
	if len(c.LowLimbs) > 0 {
		wantLow := oracle.FastDoublingMod2Pow64W(wantN, len(c.LowLimbs))
		if !slices.Equal(c.LowLimbs, wantLow) {
			return fmt.Errorf("%w: low_limbs mismatch", ErrProtocolViolation)
		}
	}
	if err := oracle.VerifyTopLimbsBinet(wantN, c.Bitlen, c.TopLimbs); err != nil {
		return fmt.Errorf("%w: %w", ErrProtocolViolation, err)
	}
	exactIn := c.Limbs <= fibc.BoundaryLimbWindow
	derivedSci, err := fibc.FormatScientific61(c.Bitlen, c.TopLimbs, exactIn, initMsg.SciPrecision)
	if err != nil {
		return fmt.Errorf("%w: re-derive sci61: %w", ErrProtocolViolation, err)
	}
	if c.Sci != derivedSci {
		return fmt.Errorf("%w: commit sci %q != derived %q", ErrProtocolViolation, c.Sci, derivedSci)
	}
	if initMsg.MerkleChunkBytes > 0 {
		if c.MerkleChunkBytes != initMsg.MerkleChunkBytes || !isLowerHex64(c.MerkleRootSHA256) {
			return fmt.Errorf("%w: missing or invalid merkle commitment", ErrProtocolViolation)
		}
	}
	return nil
}

func validateProofMessage(p *ProofItemMessage, wantIdx int, wantN uint64, primes []uint64) error {
	return validateProofMessageForSeq(p, wantIdx, wantN, primes, "fib")
}

func validateProofMessageForSeq(p *ProofItemMessage, wantIdx int, wantN uint64, primes []uint64, seq string) error {
	if p.ItemIndex != wantIdx {
		return fmt.Errorf("%w: PROOF_ITEM index %d != %d", ErrProtocolViolation, p.ItemIndex, wantIdx)
	}
	wantSeq := normalizeProtoSequence(seq)
	if wantSeq != "fib" {
		return validateLucasOrPairProof(p, wantN, primes, wantSeq)
	}
	if len(p.Residues) != len(primes) {
		return fmt.Errorf("%w: PROOF_ITEM residues len %d != %d", ErrProtocolViolation, len(p.Residues), len(primes))
	}
	for i, prime := range primes {
		want, _ := oracle.FastDoublingModUint64(wantN, prime)
		if p.Residues[i] != want {
			return fmt.Errorf("%w: residue[%d] = %d != %d", ErrChallengeMismatch, i, p.Residues[i], want)
		}
	}
	return nil
}

func sealSessionItems(
	pending []pendingItem,
	done DoneMessage,
	elapsedMS uint64,
	cfg SessionConfig,
) ([]CommittedResult, error) {
	wantSeq := normalizeProtoSequence(cfg.Init.Sequence)
	if wantSeq != "fib" {
		return sealLucasOrPairSessionItems(pending, done, elapsedMS, cfg, wantSeq)
	}
	items := make([]CommittedResult, 0, len(pending))
	for i := range pending {
		it := &pending[i]
		c := it.commit
		cert := oracle.TitanCertificate{
			ProtocolVersion: ProtocolVersion,
			Engine:          c.Engine,
			Regime:          c.Regime,
			N:               c.N,
			Bitlen:          c.Bitlen,
			Limbs:           c.Limbs,
			FIBCSHA256:      c.FIBCSHA256,
			BoundarySHA256:  c.BoundarySHA256,
			LowLimbs:        c.LowLimbs,
			TopLimbs:        c.TopLimbs,
			Sci:             c.Sci,
			SciPrecision:    cfg.Init.SciPrecision,
			ParentCassiniOK: c.ParentCassiniOK,
			StepModOK:       c.StepModOK,
			ChallengePrimes: it.primes,
			Residues:        it.residues,
		}
		if cfg.EmitV11Stats || c.MerkleChunkBytes > 0 {
			peakDisk := done.PeakDiskBytes
			ramPeak := done.RAMPeakBytes
			el := elapsedMS
			var zeroCU uint64
			cert.CertVersion = oracle.CertVersionV11
			cert.PeakDiskBytes = &peakDisk
			cert.RAMPeakBytes = &ramPeak
			cert.ElapsedMS = &el
			cert.LocalCUCost = &zeroCU
			cert.MerkleChunkBytes = c.MerkleChunkBytes
			cert.MerkleRootSHA256 = c.MerkleRootSHA256
		} else {
			cert.CertVersion = oracle.CertVersionV1
		}
		if err := oracle.SealCert(&cert); err != nil {
			return nil, fmt.Errorf("%w: seal cert: %w", ErrProtocolViolation, err)
		}
		if err := oracle.VerifyCertCore(&cert); err != nil {
			return nil, fmt.Errorf("%w: verify sealed cert: %w", ErrProtocolViolation, err)
		}
		items = append(items, CommittedResult{
			ItemIndex:        c.ItemIndex,
			N:                c.N,
			Engine:           c.Engine,
			Regime:           c.Regime,
			Bitlen:           c.Bitlen,
			Limbs:            c.Limbs,
			FIBCSHA256:       c.FIBCSHA256,
			BoundarySHA256:   c.BoundarySHA256,
			LowLimbs:         c.LowLimbs,
			TopLimbs:         c.TopLimbs,
			Sci:              c.Sci,
			MerkleChunkBytes: c.MerkleChunkBytes,
			MerkleRootSHA256: c.MerkleRootSHA256,
			Certificate:      cert,
		})
	}
	return items, nil
}

func verifyCommittedFIBCFile(path string, items []CommittedResult) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%w: open dir: %w", ErrCommittedFileMismatch, err)
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return fmt.Errorf("%w: open committed file: %w", ErrCommittedFileMismatch, err)
	}
	defer func() { _ = f.Close() }()

	if len(items) > 0 && normalizeProtoSequence(items[0].Sequence) != "fib" {
		return verifyCommittedLucasOrPairFile(f, items)
	}
	if len(items) == 1 {
		return verifySingleCommittedFrame(f, items[0])
	}
	if anyItemHasMerkle(items) {
		return verifyMultiCommittedFramesWithMerkle(f, items)
	}

	idx := 0
	count, sErr := fibc.InspectFrameStream(f, nil, func(summary *fibc.FrameSummary) error {
		if idx >= len(items) {
			return fmt.Errorf("%w: extra frame at index %d", ErrCommittedFileMismatch, idx)
		}
		if cErr := compareSummaryToItem(summary, items[idx]); cErr != nil {
			return cErr
		}
		idx++
		return nil
	})
	if sErr != nil {
		return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, sErr)
	}
	if count != len(items) {
		return fmt.Errorf("%w: frame count %d != expected %d", ErrCommittedFileMismatch, count, len(items))
	}
	return nil
}

func verifySingleCommittedFrame(r io.Reader, item CommittedResult) error {
	var (
		mb      *fibc.MerkleBuilder
		inspect = r
	)
	if item.MerkleChunkBytes > 0 {
		var mErr error
		mb, mErr = fibc.NewMerkleBuilder(item.MerkleChunkBytes)
		if mErr != nil {
			return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, mErr)
		}
		inspect = io.TeeReader(r, mb)
	}
	summary, sErr := fibc.InspectSingleFrame(inspect, nil)
	if sErr != nil {
		return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, sErr)
	}
	if cErr := compareSummaryToItem(summary, item); cErr != nil {
		return cErr
	}
	if mb != nil {
		gotRoot, _, sumErr := mb.Sum()
		if sumErr != nil {
			return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, sumErr)
		}
		gotHex := hex.EncodeToString(gotRoot[:])
		if subtle.ConstantTimeCompare([]byte(gotHex), []byte(item.MerkleRootSHA256)) != 1 {
			return fmt.Errorf("%w: merkle_root_sha256 mismatch for N=%d", ErrCommittedFileMismatch, item.N)
		}
	}
	return nil
}

func verifyMultiCommittedFramesWithMerkle(r io.Reader, items []CommittedResult) error {
	for i := range items {
		item := items[i]
		frameSize, err := fibc.FrameByteSize(item.Bitlen)
		if err != nil || frameSize > math.MaxInt64 {
			return fmt.Errorf("%w: invalid frame size for N=%d", ErrCommittedFileMismatch, item.N)
		}
		lr := io.LimitReader(r, int64(frameSize))
		if vErr := verifySingleCommittedFrame(lr, item); vErr != nil {
			return vErr
		}
	}
	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: unexpected trailing data after %d frames", ErrCommittedFileMismatch, len(items))
	}
	return nil
}

func anyItemHasMerkle(items []CommittedResult) bool {
	for i := range items {
		if items[i].MerkleChunkBytes > 0 {
			return true
		}
	}
	return false
}

func compareSummaryToItem(s *fibc.FrameSummary, item CommittedResult) error {
	if s.N != item.N || s.Bitlen != item.Bitlen || s.Limbs != item.Limbs {
		return fmt.Errorf("%w: frame metadata mismatch for N=%d", ErrCommittedFileMismatch, item.N)
	}
	if s.FIBCSHA256 != item.FIBCSHA256 {
		return fmt.Errorf("%w: frame fibc_sha256 mismatch for N=%d", ErrCommittedFileMismatch, item.N)
	}
	if s.BoundarySHA256 != item.BoundarySHA256 {
		return fmt.Errorf("%w: frame boundary_sha256 mismatch for N=%d", ErrCommittedFileMismatch, item.N)
	}
	return nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

func durationToUint64MS(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return uint64(d / time.Millisecond)
}
