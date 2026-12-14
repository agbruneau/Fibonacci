// Package identities implements cross-module algebraic Fibonacci identity
// verification (recurrence, Cassini, doubling even/odd, divisibility) using
// exact *big.Int when bitlen <= 65536 and O(1)-RAM modular residues + Low64
// above 65536 bits (PRD FR-CONF-02, Q17).
package identities

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// Supported identity names (PRD FR-CONF-02).
const (
	IdentityRecurrence   = "recurrence"
	IdentityCassini      = "cassini"
	IdentityDoublingEven = "doubling_even"
	IdentityDoublingOdd  = "doubling_odd"
	IdentityDivisibility = "divisibility"
)

// Evaluation modes and FibGPU safety caps (PRD FR-CONF-02, Q17).
const (
	ModeExactBigInt = "exact_bigint"
	ModeModularO1   = "modular_o1"

	FibGPUExportThresholdN    uint64 = 10_000_000    // 10M
	DefaultMaxFibGPUIdentityN uint64 = 100_000_000   // 100M default cap
	OptInMaxFibGPUIdentityN   uint64 = 1_000_000_000 // 1B opt-in cap
)

// IdentityRequest specifies a cross-module algebraic identity verification job.
type IdentityRequest struct {
	Identity         string            `json:"identity"`
	N                string            `json:"n"`                     // uint64 decimal ASCII
	Multiplier       uint64            `json:"multiplier,omitempty"`  // m >= 1 for divisibility (default 2)
	Targets          []runner.TargetID `json:"targets"`               // assigned across terms
	AllowLargeFibGPU bool              `json:"allow_large_fibgpu"`    // opt-in for FibGPU N in (100M, 1B]
	TimeoutSec       int               `json:"timeout_sec,omitempty"` // optional per-job timeout
}

// TermVerification records the fetched term metadata and provenance.
type TermVerification struct {
	N              string          `json:"n"`
	TargetID       runner.TargetID `json:"target_id"`
	Bitlen         string          `json:"bitlen"`
	SHA256         string          `json:"sha256"`
	UsedTempExport bool            `json:"used_temp_export,omitempty"`
}

// IdentityResult summarizes the cross-module identity verification outcome.
type IdentityResult struct {
	Identity string             `json:"identity"`
	N        string             `json:"n"`
	Mode     string             `json:"mode"` // "exact_bigint" | "modular_o1"
	OK       bool               `json:"ok"`
	Detail   string             `json:"detail"`
	Terms    []TermVerification `json:"terms"`
	WallMS   float64            `json:"wall_ms"`
}

// TermData holds the validated FIBC data for one Fibonacci term.
type TermData struct {
	N              uint64
	TargetID       runner.TargetID
	Summary        fibc.FrameSummary
	Exact          *big.Int // populated only in ModeExactBigInt
	UsedTempExport bool
}

// TermFetcher produces a validated TermData for (target, n).
type TermFetcher func(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error)

// StreamRunner abstracts proc.RunStreamed for testing default subprocess fetching.
type StreamRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// Adapter evaluates algebraic Fibonacci identities across independent local targets (0 CU).
type Adapter struct {
	disc    *discovery.Service
	fs      *fibcapi.FileStore
	run     StreamRunner
	fetcher TermFetcher
}

// NewAdapter constructs an identities adapter using local subprocess execution.
func NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter {
	return &Adapter{
		disc: disc,
		fs:   fs,
		run:  proc.RunStreamed,
	}
}

// NewAdapterWithFetcher constructs an identities adapter with a custom TermFetcher seam.
func NewAdapterWithFetcher(disc *discovery.Service, fs *fibcapi.FileStore, fetcher TermFetcher) *Adapter {
	return &Adapter{
		disc:    disc,
		fs:      fs,
		run:     proc.RunStreamed,
		fetcher: fetcher,
	}
}

// NewAdapterWithRunner constructs an identities adapter with an injectable StreamRunner seam.
func NewAdapterWithRunner(disc *discovery.Service, fs *fibcapi.FileStore, run StreamRunner) *Adapter {
	if run == nil {
		run = proc.RunStreamed
	}
	return &Adapter{
		disc: disc,
		fs:   fs,
		run:  run,
	}
}

// Check executes a cross-module algebraic identity verification at 0 CU.
func (a *Adapter) Check(
	ctx context.Context,
	jobID string,
	req IdentityRequest,
	sink adapters.EventSink,
) (IdentityResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()

	n, err := parseStrictUint64(req.N)
	if err != nil {
		return IdentityResult{}, fmt.Errorf("identities: invalid n %q: %w", req.N, err)
	}

	identity := strings.ToLower(strings.TrimSpace(req.Identity))
	termNs, mult, err := requiredTerms(identity, n, req.Multiplier)
	if err != nil {
		return IdentityResult{}, err
	}

	targets := req.Targets
	if len(targets) == 0 {
		targets = []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.FibGPUFlint}
	}
	for _, t := range targets {
		if config.IsColabTarget(t) || !config.IsKnownTarget(t) {
			return IdentityResult{}, fmt.Errorf("identities: target %q is not an allowed local target", t)
		}
	}

	var maxTermN uint64
	for _, tn := range termNs {
		if tn > maxTermN {
			maxTermN = tn
		}
	}

	// Enforce temp-export identity caps (100M default, 1B opt-in; PRD FR-CONF-02 / Q17).
	usesTempExportCap := false
	for i := range termNs {
		tid := targets[i%len(targets)]
		if isLocalFibGPUTarget(tid) || isLocalFibCPUGPUTarget(tid) {
			usesTempExportCap = true
			break
		}
	}
	if usesTempExportCap {
		capN := DefaultMaxFibGPUIdentityN
		if req.AllowLargeFibGPU {
			capN = OptInMaxFibGPUIdentityN
		}
		if maxTermN > capN {
			return IdentityResult{}, fmt.Errorf("identities: max term N=%d exceeds GPU/temp-export cap %d (allow_large_fibgpu=%v)", maxTermN, capN, req.AllowLargeFibGPU)
		}
	}

	_, maxExpectedBits := fibc.ExpectedBitlenBounds(maxTermN)
	exactMode := maxExpectedBits <= fibcapi.MaxDecimalBitlen
	mode := ModeModularO1
	if exactMode {
		mode = ModeExactBigInt
	}

	if req.TimeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	fetcher := a.fetcher
	if fetcher == nil {
		fetcher = a.fetchTermSubprocess
	}

	terms := make([]TermData, len(termNs))
	termDTOs := make([]TermVerification, len(termNs))
	for i, tn := range termNs {
		target := targets[i%len(targets)]
		if sink != nil {
			sink.Publish(jobID, "target.phase", map[string]any{
				"job_id":    jobID,
				"target_id": target,
				"phase":     "compute",
				"detail":    fmt.Sprintf("fetching F(%d) for identity %s (%s)", tn, identity, mode),
			})
		}
		td, fErr := fetcher(ctx, target, tn, exactMode)
		if fErr != nil {
			return IdentityResult{}, fmt.Errorf("identities: fetch F(%d) via %s: %w", tn, target, fErr)
		}
		if td.Summary.N != tn {
			return IdentityResult{}, fmt.Errorf("identities: target %s returned F(%d), want F(%d)", target, td.Summary.N, tn)
		}
		terms[i] = td
		termDTOs[i] = TermVerification{
			N:              config.FormatUint64Decimal(tn),
			TargetID:       target,
			Bitlen:         config.FormatUint64Decimal(td.Summary.Bitlen),
			SHA256:         hex.EncodeToString(td.Summary.SHA256[:]),
			UsedTempExport: td.UsedTempExport,
		}
	}

	var ok bool
	var detail string
	if exactMode {
		ok, detail = evaluateExactIdentity(identity, n, mult, terms)
	} else {
		ok, detail = evaluateModularIdentity(identity, n, mult, terms)
	}

	return IdentityResult{
		Identity: identity,
		N:        config.FormatUint64Decimal(n),
		Mode:     mode,
		OK:       ok,
		Detail:   detail,
		Terms:    termDTOs,
		WallMS:   float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}

func requiredTerms(identity string, n, multiplier uint64) ([]uint64, uint64, error) {
	switch identity {
	case IdentityRecurrence:
		if n < 1 {
			return nil, 0, fmt.Errorf("identities: recurrence requires n >= 1")
		}
		return []uint64{n - 1, n, n + 1}, 0, nil
	case IdentityCassini:
		if n < 1 {
			return nil, 0, fmt.Errorf("identities: cassini requires n >= 1")
		}
		return []uint64{n - 1, n, n + 1}, 0, nil
	case IdentityDoublingEven:
		hi, twoN := bits.Mul64(n, 2)
		if hi != 0 {
			return nil, 0, fmt.Errorf("identities: 2*n overflows uint64")
		}
		return []uint64{n, n + 1, twoN}, 0, nil
	case IdentityDoublingOdd:
		hi, twoN := bits.Mul64(n, 2)
		twoNPlus1, carry := bits.Add64(twoN, 1, 0)
		if hi != 0 || carry != 0 {
			return nil, 0, fmt.Errorf("identities: 2*n+1 overflows uint64")
		}
		return []uint64{n, n + 1, twoNPlus1}, 0, nil
	case IdentityDivisibility:
		m := multiplier
		if m == 0 {
			m = 2
		}
		hi, mk := bits.Mul64(m, n)
		if hi != 0 {
			return nil, 0, fmt.Errorf("identities: m*n overflows uint64")
		}
		return []uint64{n, mk}, m, nil
	default:
		return nil, 0, fmt.Errorf("identities: unsupported identity %q", identity)
	}
}

func evaluateExactIdentity(identity string, n, mult uint64, terms []TermData) (bool, string) {
	for _, t := range terms {
		if t.Exact == nil {
			return false, fmt.Sprintf("missing exact big.Int for F(%d)", t.N)
		}
	}
	switch identity {
	case IdentityRecurrence:
		sum := new(big.Int).Add(terms[0].Exact, terms[1].Exact)
		if sum.Cmp(terms[2].Exact) == 0 {
			return true, fmt.Sprintf("exact F(%d) + F(%d) == F(%d)", n-1, n, n+1)
		}
		return false, fmt.Sprintf("recurrence mismatch for n=%d", n)

	case IdentityCassini:
		prod := new(big.Int).Mul(terms[0].Exact, terms[2].Exact)
		sq := new(big.Int).Mul(terms[1].Exact, terms[1].Exact)
		diff := new(big.Int).Sub(prod, sq)
		want := big.NewInt(1)
		if n%2 == 1 {
			want = big.NewInt(-1)
		}
		if diff.Cmp(want) == 0 {
			return true, fmt.Sprintf("exact Cassini F(%d)*F(%d) - F(%d)^2 == %s", n-1, n+1, n, want.String())
		}
		return false, fmt.Sprintf("Cassini mismatch for n=%d: got %s, want %s", n, diff.String(), want.String())

	case IdentityDoublingEven:
		// F(2n) = F(n) * (2*F(n+1) - F(n))
		twoFn1 := new(big.Int).Lsh(terms[1].Exact, 1)
		factor := new(big.Int).Sub(twoFn1, terms[0].Exact)
		rhs := new(big.Int).Mul(terms[0].Exact, factor)
		if rhs.Cmp(terms[2].Exact) == 0 {
			return true, fmt.Sprintf("exact doubling even F(%d) == F(%d)*(2*F(%d)-F(%d))", 2*n, n, n+1, n)
		}
		return false, fmt.Sprintf("doubling_even mismatch for n=%d", n)

	case IdentityDoublingOdd:
		// F(2n+1) = F(n)^2 + F(n+1)^2
		a2 := new(big.Int).Mul(terms[0].Exact, terms[0].Exact)
		b2 := new(big.Int).Mul(terms[1].Exact, terms[1].Exact)
		rhs := new(big.Int).Add(a2, b2)
		if rhs.Cmp(terms[2].Exact) == 0 {
			return true, fmt.Sprintf("exact doubling odd F(%d) == F(%d)^2 + F(%d)^2", 2*n+1, n, n+1)
		}
		return false, fmt.Sprintf("doubling_odd mismatch for n=%d", n)

	case IdentityDivisibility:
		fk := terms[0].Exact
		fmk := terms[1].Exact
		if fk.Sign() == 0 {
			if fmk.Sign() == 0 {
				return true, "exact divisibility F(0) | F(0)"
			}
			return false, "divisibility failed: F(0) does not divide non-zero value"
		}
		rem := new(big.Int).Mod(fmk, fk)
		if rem.Sign() == 0 {
			return true, fmt.Sprintf("exact divisibility F(%d) | F(%d) (m=%d)", n, mult*n, mult)
		}
		return false, fmt.Sprintf("divisibility mismatch: F(%d) does not divide F(%d)", n, mult*n)
	}
	return false, "unknown identity"
}

func evaluateModularIdentity(identity string, n, mult uint64, terms []TermData) (bool, string) {
	primes := fibc.DefaultPrimes[:]
	for _, t := range terms {
		if len(t.Summary.Residues) != len(primes) {
			return false, fmt.Sprintf("missing modular residues for F(%d)", t.N)
		}
		minB, maxB := fibc.ExpectedBitlenBounds(t.N)
		if t.Summary.Bitlen < minB || t.Summary.Bitlen > maxB {
			return false, fmt.Sprintf("Binet bitlen bound failed for F(%d): %d not in [%d,%d]", t.N, t.Summary.Bitlen, minB, maxB)
		}
	}

	switch identity {
	case IdentityRecurrence:
		if terms[0].Summary.Low64+terms[1].Summary.Low64 != terms[2].Summary.Low64 {
			return false, fmt.Sprintf("Low64 recurrence mismatch for n=%d", n)
		}
		for i, p := range primes {
			lhs := addMod64(terms[0].Summary.Residues[i], terms[1].Summary.Residues[i], p)
			if lhs != terms[2].Summary.Residues[i] {
				return false, fmt.Sprintf("modular recurrence mismatch mod prime[%d] for n=%d", i, n)
			}
		}
		return true, fmt.Sprintf("modular O(1) recurrence verified across 8 primes + Low64 for n=%d", n)

	case IdentityCassini:
		wantLow := uint64(1)
		if n%2 == 1 {
			wantLow = ^uint64(0) // -1 mod 2^64
		}
		gotLow := terms[0].Summary.Low64*terms[2].Summary.Low64 - terms[1].Summary.Low64*terms[1].Summary.Low64
		if gotLow != wantLow {
			return false, fmt.Sprintf("Low64 Cassini mismatch for n=%d", n)
		}
		for i, p := range primes {
			prod := mulMod64(terms[0].Summary.Residues[i], terms[2].Summary.Residues[i], p)
			sq := mulMod64(terms[1].Summary.Residues[i], terms[1].Summary.Residues[i], p)
			diff := subMod64(prod, sq, p)
			want := uint64(1)
			if n%2 == 1 {
				want = p - 1
			}
			if diff != want {
				return false, fmt.Sprintf("modular Cassini mismatch mod prime[%d] for n=%d", i, n)
			}
		}
		return true, fmt.Sprintf("modular O(1) Cassini verified across 8 primes + Low64 for n=%d", n)

	case IdentityDoublingEven:
		// F(2n) = F(n) * (2*F(n+1) - F(n))
		fnL, fn1L, f2nL := terms[0].Summary.Low64, terms[1].Summary.Low64, terms[2].Summary.Low64
		if fnL*(2*fn1L-fnL) != f2nL {
			return false, fmt.Sprintf("Low64 doubling_even mismatch for n=%d", n)
		}
		for i, p := range primes {
			fn := terms[0].Summary.Residues[i]
			fn1 := terms[1].Summary.Residues[i]
			f2n := terms[2].Summary.Residues[i]
			twoFn1 := addMod64(fn1, fn1, p)
			rhs := mulMod64(fn, subMod64(twoFn1, fn, p), p)
			if rhs != f2n {
				return false, fmt.Sprintf("modular doubling_even mismatch mod prime[%d] for n=%d", i, n)
			}
		}
		return true, fmt.Sprintf("modular O(1) doubling_even verified across 8 primes + Low64 for n=%d", n)

	case IdentityDoublingOdd:
		// F(2n+1) = F(n)^2 + F(n+1)^2
		fnL, fn1L, f2n1L := terms[0].Summary.Low64, terms[1].Summary.Low64, terms[2].Summary.Low64
		if fnL*fnL+fn1L*fn1L != f2n1L {
			return false, fmt.Sprintf("Low64 doubling_odd mismatch for n=%d", n)
		}
		for i, p := range primes {
			fn := terms[0].Summary.Residues[i]
			fn1 := terms[1].Summary.Residues[i]
			f2n1 := terms[2].Summary.Residues[i]
			rhs := addMod64(mulMod64(fn, fn, p), mulMod64(fn1, fn1, p), p)
			if rhs != f2n1 {
				return false, fmt.Sprintf("modular doubling_odd mismatch mod prime[%d] for n=%d", i, n)
			}
		}
		return true, fmt.Sprintf("modular O(1) doubling_odd verified across 8 primes + Low64 for n=%d", n)

	case IdentityDivisibility:
		for _, t := range terms {
			if err := fibc.VerifyResidues(t.N, primes, t.Summary.Residues); err != nil {
				return false, fmt.Sprintf("modular divisibility residue check failed: %v", err)
			}
		}
		if terms[0].Summary.Low64 != 0 && terms[1].Summary.Low64 != 0 {
			if bits.TrailingZeros64(terms[1].Summary.Low64) < bits.TrailingZeros64(terms[0].Summary.Low64) {
				return false, fmt.Sprintf("2-adic divisibility check failed for F(%d) | F(%d)", n, mult*n)
			}
		}
		for i := range primes {
			if terms[0].Summary.Residues[i] == 0 && terms[1].Summary.Residues[i] != 0 {
				return false, fmt.Sprintf("prime[%d] divides F(%d) but not F(%d)", i, n, mult*n)
			}
		}
		return true, fmt.Sprintf("modular O(1) divisibility verified (8 challenge primes + 2-adic Low64) for F(%d) | F(%d)", n, mult*n)
	}
	return false, "unknown identity"
}

func (a *Adapter) fetchTermSubprocess(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
	if isLocalFibGPUTarget(target) {
		return a.fetchFibGPUTerm(ctx, target, n, exactMode)
	}
	if isLocalFibCPUGPUTarget(target) {
		return a.fetchFibCPUGPUTerm(ctx, target, n, exactMode)
	}
	return a.fetchRawStdoutTerm(ctx, target, n, exactMode)
}

func (a *Adapter) fetchFibCPUGPUTerm(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
	if a.fs == nil {
		return TermData{}, errors.New("FileStore required to stage FibCPUGPU -o .fibc in tmp/")
	}
	if a.disc == nil {
		return TermData{}, errors.New("discovery service required to locate FibCPUGPU binary")
	}

	engine := "cpu"
	if target == runner.FibCPUGPUCUDA {
		engine = "cuda"
	}

	tmpFile, tmpPath, err := a.fs.CreateTemp(".fibc")
	if err != nil {
		return TermData{}, fmt.Errorf("create confined tmp export: %w", err)
	}
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	binPath, ok := a.disc.ResolveTargetBinary(target)
	if !ok {
		return TermData{}, fmt.Errorf("FibCPUGPU binary missing for %s", target)
	}

	subArgs := []string{
		"calc",
		"--engine", engine,
		"--format", "bin",
		"-o", tmpPath,
		"--json",
		"-q",
		strconv.FormatUint(n, 10),
	}
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}

	execRes, runErr := a.run(ctx, spec, nil, nil)
	if runErr != nil || execRes.ExitCode != 0 {
		return TermData{}, fmt.Errorf("fibcpugpu exit %d: %s", execRes.ExitCode, execRes.StderrTail)
	}

	f, err := os.Open(tmpPath)
	if err != nil {
		return TermData{}, fmt.Errorf("open staged FibCPUGPU export: %w", err)
	}
	defer func() { _ = f.Close() }()

	td, err := decodeTermFromReader(f, target, exactMode)
	if err != nil {
		return TermData{}, err
	}
	td.UsedTempExport = true
	return td, nil
}

func (a *Adapter) fetchFibGPUTerm(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
	if a.fs == nil {
		return TermData{}, errors.New("FileStore required to stage FibGPU --export-bin in tmp/")
	}
	if a.disc == nil {
		return TermData{}, errors.New("discovery service required to locate FibGPU binary")
	}

	engine := "cpu-flint"
	switch target {
	case runner.FibGPUCudaNTT:
		engine = "cuda-ntt"
	case runner.FibGPUCudaCuFFT:
		engine = "cuda-cufft"
	}

	tmpFile, tmpPath, err := a.fs.CreateTemp(".fibc")
	if err != nil {
		return TermData{}, fmt.Errorf("create confined tmp export: %w", err)
	}
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	cliExportPath := tmpPath
	useWSL := a.disc.UseWSLForFibGPU()
	if useWSL {
		cliExportPath = runner.ToWSLPath(tmpPath)
	}

	subArgs := []string{
		"run",
		"--target", "local",
		"--engine", engine,
		"--no-fibcpu",
		"--export-bin", cliExportPath,
		"--json",
		strconv.FormatUint(n, 10),
	}

	binPath, ok := a.disc.ResolveTargetBinary(target)
	if !ok {
		return TermData{}, fmt.Errorf("FibGPU binary missing for %s", target)
	}
	var spec proc.CommandSpec
	if useWSL {
		wslBin := binPath
		if !strings.HasPrefix(wslBin, "/") {
			wslBin = runner.ToWSLPath(binPath)
		}
		spec = proc.CommandSpec{
			Bin:         "wsl",
			Args:        append([]string{"-e", wslBin}, subArgs...),
			IsWSL:       true,
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	} else {
		spec = proc.CommandSpec{
			Bin:         binPath,
			Args:        subArgs,
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	}

	execRes, runErr := a.run(ctx, spec, nil, nil)
	if runErr != nil || execRes.ExitCode != 0 {
		return TermData{}, fmt.Errorf("fibgpu exit %d: %s", execRes.ExitCode, execRes.StderrTail)
	}

	f, err := os.Open(tmpPath)
	if err != nil {
		return TermData{}, fmt.Errorf("open staged FibGPU export: %w", err)
	}
	defer func() { _ = f.Close() }()

	td, err := decodeTermFromReader(f, target, exactMode)
	if err != nil {
		return TermData{}, err
	}
	td.UsedTempExport = true
	return td, nil
}

func (a *Adapter) fetchRawStdoutTerm(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
	if a.disc == nil {
		return TermData{}, errors.New("discovery service required to locate target binary")
	}
	binPath, ok := a.disc.ResolveTargetBinary(target)
	if !ok {
		return TermData{}, fmt.Errorf("binary missing for %s", target)
	}

	nStr := strconv.FormatUint(n, 10)
	var spec proc.CommandSpec
	switch target {
	case runner.FibCPUFast, runner.FibCPUMatrix, runner.FibCPUFFT, runner.FibCPUAll, config.TargetFibCPUGMP:
		algo := strings.TrimPrefix(string(target), "fibcpu:")
		spec = proc.CommandSpec{
			Bin:         binPath,
			Args:        []string{"-n", nStr, "-algo", algo, "-format", "bin", "-machine"},
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	case runner.PolyGo, runner.PolyRust:
		spec = proc.CommandSpec{
			Bin:         binPath,
			Args:        []string{"--format", "bin", nStr},
			Dir:         filepath.Join(a.disc.RepoRoot(), "FibPolyglotte"),
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	case runner.PolyTS:
		spec = proc.CommandSpec{
			Bin:         "node",
			Args:        []string{binPath, "--format", "bin", nStr},
			Dir:         filepath.Join(a.disc.RepoRoot(), "FibPolyglotte"),
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	case runner.PolyPy:
		spec = proc.CommandSpec{
			Bin:         "python",
			Args:        []string{"-I", "-S", binPath, "--format", "bin", nStr},
			Dir:         filepath.Join(a.disc.RepoRoot(), "FibPolyglotte"),
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	case runner.FibCPUGPUCPU:
		spec = proc.CommandSpec{
			Bin:         binPath,
			Args:        []string{"range", "--engine", "cpu", "--format", "bin", "-q", nStr + ".." + nStr},
			GracePeriod: proc.DefaultLocalGracePeriod,
		}
	default:
		return TermData{}, fmt.Errorf("unsupported target %q", target)
	}

	var td TermData
	var decodeErr error
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			td, decodeErr = decodeTermFromReader(r, target, exactMode)
			return decodeErr
		},
		nil,
	)
	if runErr != nil || execRes.ExitCode != 0 {
		if decodeErr != nil {
			return TermData{}, decodeErr
		}
		return TermData{}, fmt.Errorf("%s exit %d: %s", target, execRes.ExitCode, execRes.StderrTail)
	}
	return td, nil
}

func decodeTermFromReader(r io.Reader, target runner.TargetID, exactMode bool) (TermData, error) {
	if exactMode {
		n, val, sum, err := fibc.ReadBigInt(r)
		if err != nil {
			return TermData{}, err
		}
		return TermData{
			N:        n,
			TargetID: target,
			Summary:  sum,
			Exact:    val,
		}, nil
	}
	sum, err := fibc.ValidateFrame(r, fibc.DefaultPrimes[:])
	if err != nil {
		return TermData{}, err
	}
	return TermData{
		N:        sum.N,
		TargetID: target,
		Summary:  sum,
	}, nil
}

func isLocalFibGPUTarget(t runner.TargetID) bool {
	return t == runner.FibGPUFlint || t == runner.FibGPUCudaNTT || t == runner.FibGPUCudaCuFFT
}

func isLocalFibCPUGPUTarget(t runner.TargetID) bool {
	return t == runner.FibCPUGPUCPU || t == runner.FibCPUGPUCUDA
}

func parseStrictUint64(s string) (uint64, error) {
	if len(s) == 0 {
		return 0, errors.New("empty integer")
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("must match ^[0-9]+$")
		}
	}
	return strconv.ParseUint(s, 10, 64)
}

func addMod64(a, b, m uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

func subMod64(a, b, m uint64) uint64 {
	if a >= b {
		return a - b
	}
	return m - (b - a)
}

func mulMod64(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}
