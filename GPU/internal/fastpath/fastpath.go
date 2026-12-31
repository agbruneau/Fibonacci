package fastpath

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/bits"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

const (
	r0MaxIndex             uint64 = 93
	r0LucasMaxIndex        uint64 = 92
	greedyMaxPrefix        uint64 = 92
	r0RAMBytes             uint64 = 4096
	r1MinRAMBytes          uint64 = 64 * 1024
	inprocProgressThrottle        = 200 * time.Millisecond
)

var (
	// ErrRAMBudgetExceeded is returned before allocation when estimated R1 RAM exceeds MaxRAMBytes (E-06).
	ErrRAMBudgetExceeded = errors.New("fastpath: RAM budget exceeded")
	// ErrInvalidDAGPlan is returned when ComputeDAG receives a malformed or out-of-order DAGPlan.
	ErrInvalidDAGPlan = errors.New("fastpath: invalid DAG plan")
	// ErrInvalidSequence is returned when Options.Sequence is outside {fib, lucas, pair}.
	ErrInvalidSequence = errors.New("fastpath: invalid sequence")
)

// Options configures single-target and DAG in-process evaluation.
type Options struct {
	Sequence        string
	SciPrecision    int
	ChallengePrimes int
	MaxRAMBytes     uint64
	EmitV11Stats    bool
	WriteFIBC       io.Writer
	// OnProgress, when non-nil, receives throttled (>= 200 ms) phase progress
	// callbacks (inproc_doubling and inproc_cert) during ComputeSingle.
	OnProgress func(phase string, step, total, elapsedMS uint64)
}

// DAGOp identifies the arithmetic operator for a Milestone DAG node.
type DAGOp string

const (
	// DAGOpSmall computes F(n) directly for n <= 93.
	DAGOpSmall DAGOp = "SMALL"
	// DAGOpDouble computes F(2k) from F(k) using Takahashi Go math/big 2-squares doubling.
	DAGOpDouble DAGOp = "DOUBLE"
	// DAGOpDoubleAdd1 computes F(2k+1) from F(k) using Takahashi Go math/big 2-squares doubling.
	DAGOpDoubleAdd1 DAGOp = "DOUBLE_ADD1"
	// DAGOpAddDelta advances from a predecessor node by Delta additive steps.
	DAGOpAddDelta DAGOp = "ADD_DELTA"
	// DAGOpTriple computes F(3k) from a predecessor node F(k).
	DAGOpTriple DAGOp = "TRIPLE"
)

// DAGNode describes one topologically ordered computation step decoupled from internal/dag.
type DAGNode struct {
	ID          int
	N           uint64
	Op          DAGOp
	ParentA     int
	ParentB     int
	Delta       uint64
	FreeParents []int
}

// DAGPlan holds a validated, topologically ordered multi-target DAG and output target mapping.
type DAGPlan struct {
	Nodes         []DAGNode
	TargetNodeIDs []int
}

// Result holds the verified output, digests, scientific notation, and sealed TitanCert for F(N) / L(N).
type Result struct {
	N                   uint64
	Sequence            string
	Regime              string
	Bitlen              uint64
	Limbs               uint64
	FIBCSHA256          string
	BoundarySHA256      string
	Sci                 string
	LucasBitlen         uint64
	LucasLimbs          uint64
	LUCCSHA256          string
	LucasBoundarySHA256 string
	LucasSci            string
	ElapsedMS           uint64
	RAMPeakBytes        uint64
	Certificate         oracle.TitanCertificate
}

type fibPair struct {
	n   uint64
	fn  *big.Int
	fn1 *big.Int
}

// EstimateR1RAMBytes returns the conservative pre-flight RAM estimate for in-process evaluation of F(n).
func EstimateR1RAMBytes(n uint64) uint64 {
	if n <= r0MaxIndex {
		return r0RAMBytes
	}
	bitlen := oracle.ExactBitlen(n)
	limbs := fibc.LimbsCount(bitlen)
	resBytes := satAdd64(fibc.HeaderSize, satMul64(limbs, 8))
	return max(r1MinRAMBytes, satMul64(resBytes, 6))
}

// ComputeSingle evaluates F(n), L(n), or (F(n), L(n)) in-process and seals a TitanCertificate.
func ComputeSingle(ctx context.Context, n uint64, opts Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n > oracle.MaxSupportedIndex {
		return nil, fmt.Errorf("fastpath: index %d exceeds max %d", n, oracle.MaxSupportedIndex)
	}
	norm, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	estRAM := EstimateR1RAMBytes(n)
	if norm.Sequence == "pair" && n > r0LucasMaxIndex {
		estRAM = satMul64(estRAM, 2)
	}
	if norm.MaxRAMBytes > 0 && estRAM > norm.MaxRAMBytes {
		return nil, fmt.Errorf("%w: estimated %d bytes > budget %d bytes", ErrRAMBudgetExceeded, estRAM, norm.MaxRAMBytes)
	}

	start := time.Now()
	if norm.Sequence != "fib" {
		return computeLucasOrPairSingle(ctx, n, estRAM, start, norm)
	}
	if n <= r0MaxIndex {
		return computeR0Single(n, estRAM, start, norm)
	}
	return computeR1Single(ctx, n, estRAM, start, norm)
}

// ComputeDAG executes a topologically ordered multi-target DAG in-process, freeing non-target
// intermediate parents as specified by FreeParents, and returns results in TargetNodeIDs order.
func ComputeDAG(ctx context.Context, plan DAGPlan, opts Options) ([]*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	norm, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	maxN, err := validateDAGPlan(plan)
	if err != nil {
		return nil, err
	}
	estRAM := EstimateR1RAMBytes(maxN)
	if norm.Sequence == "pair" && maxN > r0LucasMaxIndex {
		estRAM = satMul64(estRAM, 2)
	}
	if norm.MaxRAMBytes > 0 && estRAM > norm.MaxRAMBytes {
		return nil, fmt.Errorf("%w: estimated %d bytes > budget %d bytes", ErrRAMBudgetExceeded, estRAM, norm.MaxRAMBytes)
	}

	start := time.Now()
	live, err := executeDAGNodes(ctx, plan.Nodes)
	if err != nil {
		return nil, err
	}

	results := make([]*Result, 0, len(plan.TargetNodeIDs))
	for _, tid := range plan.TargetNodeIDs {
		if cErr := ctx.Err(); cErr != nil {
			return nil, cErr
		}
		pair, ok := live[tid]
		if !ok {
			return nil, fmt.Errorf("%w: target node %d missing from live set", ErrInvalidDAGPlan, tid)
		}
		res, fErr := finalizeDAGPairResult(pair, estRAM, start, norm)
		if fErr != nil {
			return nil, fErr
		}
		results = append(results, res)
	}
	return results, nil
}

func finalizeDAGPairResult(pair fibPair, estRAM uint64, start time.Time, opts Options) (*Result, error) {
	cassiniOK := verifyPairCassiniModM1(pair.n, pair.fn, pair.fn1)
	if opts.Sequence == "fib" {
		return finalizeBigIntResult(pair.n, pair.fn, cassiniOK, estRAM, start, opts)
	}
	// L(n) = 2*F(n+1) - F(n) in O(L) linear time from the already-computed DAG pair.
	ln := new(big.Int).Lsh(pair.fn1, 1)
	ln.Sub(ln, pair.fn)
	regime := "R1"
	if pair.n <= r0LucasMaxIndex {
		regime = "R0"
	}
	if opts.Sequence == "lucas" {
		return buildSealedLucasResult(pair.n, regime, oracle.ExactBitlenLucas(pair.n), bigIntToLimbs(ln), cassiniOK, estRAM, start, opts)
	}
	return buildSealedPairResult(pair.n, regime, oracle.ExactBitlen(pair.n), bigIntToLimbs(pair.fn),
		oracle.ExactBitlenLucas(pair.n), bigIntToLimbs(ln), cassiniOK, estRAM, start, opts)
}

func normalizeOptions(opts Options) (Options, error) {
	switch opts.Sequence {
	case "", "fib":
		opts.Sequence = "fib"
	case "lucas", "pair":
	default:
		return Options{}, fmt.Errorf("%w: %q", ErrInvalidSequence, opts.Sequence)
	}
	if opts.SciPrecision == 0 {
		opts.SciPrecision = fibc.DefaultSciPrecision
	}
	if opts.SciPrecision < fibc.MinSciPrecision || opts.SciPrecision > fibc.MaxSciPrecision {
		return Options{}, fmt.Errorf("%w: precision %d not in [%d,%d]",
			fibc.ErrInvalidPrecision, opts.SciPrecision, fibc.MinSciPrecision, fibc.MaxSciPrecision)
	}
	if opts.ChallengePrimes == 0 {
		opts.ChallengePrimes = oracle.DefaultChallengePrimes
	}
	if opts.ChallengePrimes < oracle.MinChallengePrimes || opts.ChallengePrimes > oracle.MaxChallengePrimes {
		return Options{}, fmt.Errorf("fastpath: challenge primes %d not in [%d,%d]",
			opts.ChallengePrimes, oracle.MinChallengePrimes, oracle.MaxChallengePrimes)
	}
	return opts, nil
}

func computeR0Single(n, estRAM uint64, start time.Time, opts Options) (*Result, error) {
	fn := fibUint64(n)
	k := n / 2
	fk, fk1 := fibPairUint64(k)
	cassiniOK := checkCassiniModM1Uint64(k, fk, fk1)

	var limbs []uint64
	var bitlen uint64
	if n > 0 {
		limbs = []uint64{fn}
		bitlen = oracle.ExactBitlen(n)
	} else {
		limbs = []uint64{}
	}

	return buildSealedResult(n, "R0", bitlen, limbs, cassiniOK, estRAM, start, opts)
}

func computeR1Single(ctx context.Context, n, estRAM uint64, start time.Time, opts Options) (*Result, error) {
	k := n / 2
	fk, fk1, err := computePairTakahashiV3(ctx, k, start, opts.OnProgress)
	if err != nil {
		return nil, err
	}
	cassiniOK := verifyPairCassiniModM1(k, fk, fk1)

	// Unified 1-product Lucas final step:
	// L(k) = 2*F(k+1) - F(k), F(2k) = F(k)*L(k), F(2k+1) = F(k+1)*L(k) - (-1)^k.
	lk := new(big.Int).Lsh(fk1, 1)
	lk.Sub(lk, fk)

	var fn *big.Int
	if n&1 == 0 {
		fn = new(big.Int).Mul(fk, lk)
	} else {
		fn = new(big.Int).Mul(fk1, lk)
		one := big.NewInt(1)
		if k&1 == 0 {
			fn.Sub(fn, one)
		} else {
			fn.Add(fn, one)
		}
	}

	return finalizeBigIntResult(n, fn, cassiniOK, estRAM, start, opts)
}

func finalizeBigIntResult(n uint64, fn *big.Int, cassiniOK bool, estRAM uint64, start time.Time, opts Options) (*Result, error) {
	regime := "R1"
	if n <= r0MaxIndex {
		regime = "R0"
	}
	limbs := bigIntToLimbs(fn)
	bitlen := oracle.ExactBitlen(n)
	return buildSealedResult(n, regime, bitlen, limbs, cassiniOK, estRAM, start, opts)
}

func buildSealedResult(
	n uint64,
	regime string,
	bitlen uint64,
	limbs []uint64,
	cassiniOK bool,
	estRAM uint64,
	start time.Time,
	opts Options,
) (*Result, error) {
	writer := opts.WriteFIBC
	if writer == nil {
		writer = io.Discard
	}
	fibcSHA, err := fibc.WriteFrame(writer, n, bitlen, limbs)
	if err != nil {
		return nil, err
	}

	lowLimbs, topLimbs := extractBoundaryLimbs(limbs)
	limbCount := uint64(len(limbs))
	boundarySHA := fibc.BoundarySHA256(n, bitlen, limbCount, lowLimbs, topLimbs)

	sci, err := fibc.FormatScientificFromLimbs(bitlen, limbs, opts.SciPrecision)
	if err != nil {
		return nil, err
	}

	stepModOK := checkStepWitnesses(n, limbs)
	primes, err := oracle.DrawChallengePrimes(opts.ChallengePrimes)
	if err != nil {
		return nil, err
	}
	residues, err := computeAndVerifyResidues(n, limbs, primes)
	if err != nil {
		return nil, err
	}

	elapsedMS := durationToUint64MS(time.Since(start))
	cert := oracle.TitanCertificate{
		ProtocolVersion: oracle.ProtocolVersion,
		Engine:          "inproc",
		Regime:          regime,
		N:               n,
		Bitlen:          bitlen,
		Limbs:           limbCount,
		FIBCSHA256:      fibcSHA,
		BoundarySHA256:  boundarySHA,
		LowLimbs:        lowLimbs,
		TopLimbs:        topLimbs,
		Sci:             sci,
		SciPrecision:    opts.SciPrecision,
		ParentCassiniOK: cassiniOK,
		StepModOK:       stepModOK,
		ChallengePrimes: primes,
		Residues:        residues,
	}
	if opts.EmitV11Stats {
		var zeroDisk uint64
		var zeroCU uint64
		ramPeak := estRAM
		el := elapsedMS
		cert.CertVersion = oracle.CertVersionV11
		cert.PeakDiskBytes = &zeroDisk
		cert.RAMPeakBytes = &ramPeak
		cert.ElapsedMS = &el
		cert.LocalCUCost = &zeroCU
	} else {
		cert.CertVersion = oracle.CertVersionV1
	}
	if err := oracle.SealCert(&cert); err != nil {
		return nil, err
	}
	if opts.OnProgress != nil {
		opts.OnProgress("inproc_cert", 1, 1, durationToUint64MS(time.Since(start)))
	}

	return &Result{
		N:              n,
		Regime:         regime,
		Bitlen:         bitlen,
		Limbs:          limbCount,
		FIBCSHA256:     fibcSHA,
		BoundarySHA256: boundarySHA,
		Sci:            sci,
		ElapsedMS:      elapsedMS,
		RAMPeakBytes:   estRAM,
		Certificate:    cert,
	}, nil
}

// computePairTakahashiV3 computes (F(k), F(k+1)) using a greedy uint64 prefix (<= 92)
// followed by the Takahashi Go math/big 2-squares V3 doubling recurrence (PRD §4.3).
func computePairTakahashiV3(
	ctx context.Context,
	k uint64,
	start time.Time,
	onProgress func(phase string, step, total, elapsedMS uint64),
) (fn, fn1 *big.Int, err error) {
	if k <= greedyMaxPrefix {
		a0, b0 := fibPairUint64(k)
		return new(big.Int).SetUint64(a0), new(big.Int).SetUint64(b0), nil
	}

	// Extract the longest top prefix m <= greedyMaxPrefix (92) so both F(m) and F(m+1) fit in uint64.
	var shift uint
	m := k
	for m > greedyMaxPrefix {
		m >>= 1
		shift++
	}
	a0, b0 := fibPairUint64(m)
	a := new(big.Int).SetUint64(a0)
	b := new(big.Int).SetUint64(b0)

	var sqA, sqB, twoB, threeA, f2m, f2m1 big.Int
	two := big.NewInt(2)
	three := big.NewInt(3)
	totalSteps := uint64(shift)
	var lastEmit time.Time
	emitted := false

	for step := shift; step > 0; step-- {
		if cErr := ctx.Err(); cErr != nil {
			return nil, nil, cErr
		}
		bitPos := step - 1
		doubleTakahashiV3(a, b, m&1 == 1, two, three, &sqA, &sqB, &twoB, &threeA, &f2m, &f2m1)
		if (k>>bitPos)&1 != 0 {
			a.Set(&f2m1)
			b.Add(&f2m1, &f2m)
			m = (m << 1) | 1
		} else {
			a.Set(&f2m)
			b.Set(&f2m1)
			m <<= 1
		}
		if onProgress != nil {
			done := uint64(shift - step + 1)
			now := time.Now()
			if !emitted || done == totalSteps || now.Sub(lastEmit) >= inprocProgressThrottle {
				onProgress("inproc_doubling", done, totalSteps, durationToUint64MS(now.Sub(start)))
				lastEmit = now
				emitted = true
			}
		}
	}
	return a, b, nil
}

// doubleTakahashiV3 computes F(2m) and F(2m+1) from (F(m), F(m+1)) with 2 squarings and no borrow.
func doubleTakahashiV3(
	a, b *big.Int,
	oddM bool,
	two, three *big.Int,
	sqA, sqB, twoB, threeA, f2m, f2m1 *big.Int,
) {
	sqA.Mul(a, a)
	sqB.Mul(b, b)
	f2m1.Add(sqB, sqA)

	twoB.Lsh(sqB, 1)
	threeA.Mul(sqA, three)
	if oddM {
		// m odd: F(2m) = (2B + 2) - 3A
		twoB.Add(twoB, two)
		f2m.Sub(twoB, threeA)
		return
	}
	// m even: F(2m) = 2B - (3A + 2)
	threeA.Add(threeA, two)
	f2m.Sub(twoB, threeA)
}

func validateDAGPlan(plan DAGPlan) (uint64, error) {
	if len(plan.Nodes) == 0 || len(plan.TargetNodeIDs) == 0 {
		return 0, fmt.Errorf("%w: empty nodes or target IDs", ErrInvalidDAGPlan)
	}
	var maxN uint64
	for i, node := range plan.Nodes {
		if node.ID != i {
			return 0, fmt.Errorf("%w: node index %d has ID %d", ErrInvalidDAGPlan, i, node.ID)
		}
		if node.N > oracle.MaxSupportedIndex {
			return 0, fmt.Errorf("%w: node %d index %d exceeds max", ErrInvalidDAGPlan, i, node.N)
		}
		if node.ParentA >= i || node.ParentB >= i {
			return 0, fmt.Errorf("%w: node %d parent violates topological order", ErrInvalidDAGPlan, i)
		}
		if node.N > maxN {
			maxN = node.N
		}
	}
	for _, tid := range plan.TargetNodeIDs {
		if tid < 0 || tid >= len(plan.Nodes) {
			return 0, fmt.Errorf("%w: target node ID %d out of range", ErrInvalidDAGPlan, tid)
		}
	}
	return maxN, nil
}

func executeDAGNodes(ctx context.Context, nodes []DAGNode) (map[int]fibPair, error) {
	live := make(map[int]fibPair, len(nodes))
	two := big.NewInt(2)
	three := big.NewInt(3)

	for _, node := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pair, err := evalDAGNode(node, live, two, three)
		if err != nil {
			return nil, err
		}
		live[node.ID] = pair
		for _, pid := range node.FreeParents {
			delete(live, pid)
		}
	}
	return live, nil
}

func evalDAGNode(node DAGNode, live map[int]fibPair, two, three *big.Int) (fibPair, error) {
	switch node.Op {
	case DAGOpSmall:
		if node.N > r0MaxIndex {
			return fibPair{}, fmt.Errorf("%w: SMALL node %d has N=%d > %d", ErrInvalidDAGPlan, node.ID, node.N, r0MaxIndex)
		}
		a, b := fibPairBigSmall(node.N)
		return fibPair{n: node.N, fn: a, fn1: b}, nil
	case DAGOpAddDelta:
		p, ok := live[node.ParentA]
		if !ok || node.Delta == 0 || p.n+node.Delta != node.N {
			return fibPair{}, fmt.Errorf("%w: invalid ADD_DELTA node %d", ErrInvalidDAGPlan, node.ID)
		}
		return evalAddDelta(p, node.Delta), nil
	case DAGOpDouble, DAGOpDoubleAdd1:
		p, ok := live[node.ParentA]
		wantN := p.n * 2
		if node.Op == DAGOpDoubleAdd1 {
			wantN++
		}
		if !ok || wantN != node.N {
			return fibPair{}, fmt.Errorf("%w: invalid %s node %d", ErrInvalidDAGPlan, node.Op, node.ID)
		}
		return evalDoublePair(p, node.Op == DAGOpDoubleAdd1, two, three), nil
	case DAGOpTriple:
		p, ok := live[node.ParentA]
		if !ok || p.n*3 != node.N {
			return fibPair{}, fmt.Errorf("%w: invalid TRIPLE node %d", ErrInvalidDAGPlan, node.ID)
		}
		return evalTriplePair(p, two, three), nil
	default:
		return fibPair{}, fmt.Errorf("%w: unknown op %q on node %d", ErrInvalidDAGPlan, node.Op, node.ID)
	}
}

func evalAddDelta(p fibPair, delta uint64) fibPair {
	a := new(big.Int).Set(p.fn)
	b := new(big.Int).Set(p.fn1)
	var next big.Int
	for range delta {
		next.Add(a, b)
		a.Set(b)
		b.Set(&next)
	}
	return fibPair{n: p.n + delta, fn: a, fn1: b}
}

func evalDoublePair(p fibPair, addOne bool, two, three *big.Int) fibPair {
	var sqA, sqB, twoB, threeA, f2m, f2m1 big.Int
	doubleTakahashiV3(p.fn, p.fn1, p.n&1 == 1, two, three, &sqA, &sqB, &twoB, &threeA, &f2m, &f2m1)
	if addOne {
		fn := new(big.Int).Set(&f2m1)
		fn1 := new(big.Int).Add(&f2m1, &f2m)
		return fibPair{n: p.n*2 + 1, fn: fn, fn1: fn1}
	}
	return fibPair{n: p.n * 2, fn: new(big.Int).Set(&f2m), fn1: new(big.Int).Set(&f2m1)}
}

func evalTriplePair(p fibPair, two, three *big.Int) fibPair {
	// From (F(k), F(k+1)), double to (F(2k), F(2k+1)), then combine without borrow:
	// F(3k)   = F(2k)*(F(k+1) - F(k)) + F(2k+1)*F(k)
	// F(3k+1) = F(2k+1)*F(k+1) + F(2k)*F(k)
	dbl := evalDoublePair(p, false, two, three)
	diff := new(big.Int).Sub(p.fn1, p.fn)
	t1 := new(big.Int).Mul(dbl.fn, diff)
	t2 := new(big.Int).Mul(dbl.fn1, p.fn)
	f3k := new(big.Int).Add(t1, t2)

	u1 := new(big.Int).Mul(dbl.fn1, p.fn1)
	u2 := new(big.Int).Mul(dbl.fn, p.fn)
	f3k1 := new(big.Int).Add(u1, u2)
	return fibPair{n: p.n * 3, fn: f3k, fn1: f3k1}
}

func fibUint64(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	var a, b uint64 = 0, 1
	for i := uint64(1); i < n; i++ {
		a, b = b, a+b
	}
	return b
}

func fibPairUint64(n uint64) (fn, fn1 uint64) {
	var a, b uint64 = 0, 1
	for range n {
		a, b = b, a+b
	}
	return a, b
}

func fibPairBigSmall(n uint64) (fn, fn1 *big.Int) {
	if n <= greedyMaxPrefix {
		a0, b0 := fibPairUint64(n)
		return new(big.Int).SetUint64(a0), new(big.Int).SetUint64(b0)
	}
	// n == 93: F(93) fits in uint64, F(94) = F(93) + F(92) needs 65 bits.
	f92, f93 := fibPairUint64(greedyMaxPrefix)
	a := new(big.Int).SetUint64(f93)
	b := new(big.Int).Add(a, new(big.Int).SetUint64(f92))
	return a, b
}

func bigIntToLimbs(x *big.Int) []uint64 {
	words := x.Bits()
	if len(words) == 0 {
		return []uint64{}
	}
	if bits.UintSize != 64 {
		return wordsToLimbs32(words)
	}
	limbs := make([]uint64, len(words))
	for i, w := range words {
		limbs[i] = uint64(w)
	}
	return limbs
}

func wordsToLimbs32(words []big.Word) []uint64 {
	numLimbs := (len(words) + 1) / 2
	limbs := make([]uint64, numLimbs)
	for i := range numLimbs {
		lo := uint64(words[2*i]) & 0xffffffff
		var hi uint64
		if 2*i+1 < len(words) {
			hi = uint64(words[2*i+1]) & 0xffffffff
		}
		limbs[i] = lo | (hi << 32)
	}
	return limbs
}

func extractBoundaryLimbs(limbs []uint64) (lowLimbs, topLimbs []uint64) {
	if len(limbs) == 0 {
		return []uint64{}, []uint64{}
	}
	win := min(len(limbs), fibc.BoundaryLimbWindow)
	lowLimbs = make([]uint64, win)
	copy(lowLimbs, limbs[:win])
	topLimbs = make([]uint64, win)
	copy(topLimbs, limbs[len(limbs)-win:])
	return lowLimbs, topLimbs
}

func reduceLimbsMod64(limbs []uint64, mod uint64) uint64 {
	if len(limbs) == 0 {
		return 0
	}
	if mod >= (1<<62) && mod < (1<<63) && mod&1 == 1 {
		return reduceLimbsMont63(limbs, mod)
	}
	var acc uint64
	for i := len(limbs) - 1; i >= 0; i-- {
		_, acc = bits.Div64(acc, limbs[i], mod)
	}
	return acc
}

func reduceWordMod63(w, p, p2 uint64) uint64 {
	if w >= p2 {
		w -= p2
	}
	if w >= p {
		w -= p
	}
	return w
}

func reduceLimbsMont63(limbs []uint64, p uint64) uint64 {
	p2 := p << 1
	nInv := montNegInv64(p)
	_, r1 := bits.Div64(1, 0, p)
	_, r2 := bits.Div64(r1, 0, p)
	r3 := montMul63(r2, r2, p, nInv)

	var acc0, acc1 uint64
	i := len(limbs)
	for i >= 2 {
		w0 := reduceWordMod63(limbs[i-1], p, p2)
		w1 := reduceWordMod63(limbs[i-2], p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		i -= 2
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if i == 1 {
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(limbs[0], p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func reduceBigWordsModM1(words []big.Word) uint64 {
	if len(words) == 0 {
		return 0
	}
	if bits.UintSize != 64 {
		return reduceBigWords32ModM1(words)
	}
	const p = oracle.StepWitnessPrimeM1
	const p2 = p << 1
	nInv := montNegInv64(p)
	_, r1 := bits.Div64(1, 0, p)
	_, r2 := bits.Div64(r1, 0, p)
	r3 := montMul63(r2, r2, p, nInv)

	var acc0, acc1 uint64
	i := len(words)
	for i >= 2 {
		w0 := reduceWordMod63(uint64(words[i-1]), p, p2)
		w1 := reduceWordMod63(uint64(words[i-2]), p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		i -= 2
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if i == 1 {
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(uint64(words[0]), p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func reduceBigWords32ModM1(words []big.Word) uint64 {
	const p = oracle.StepWitnessPrimeM1
	const p2 = p << 1
	nInv := montNegInv64(p)
	_, r1 := bits.Div64(1, 0, p)
	_, r2 := bits.Div64(r1, 0, p)
	var acc uint64
	for i := (len(words)+1)/2 - 1; i >= 0; i-- {
		w := uint64(words[2*i]) & 0xffffffff
		if 2*i+1 < len(words) {
			w |= (uint64(words[2*i+1]) & 0xffffffff) << 32
		}
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(w, p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func montNegInv64(p uint64) uint64 {
	inv := p
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	return -inv
}

func montMul63(a, b, p, nInv uint64) uint64 {
	tHi, tLo := bits.Mul64(a, b)
	m := tLo * nInv
	mpHi, mpLo := bits.Mul64(m, p)
	_, c := bits.Add64(tLo, mpLo, 0)
	u := tHi + mpHi + c
	if u >= p {
		u -= p
	}
	return u
}

func verifyPairCassiniModM1(k uint64, fk, fk1 *big.Int) bool {
	if k == 0 {
		return fk.Sign() == 0 && fk1.Cmp(big.NewInt(1)) == 0
	}
	a := reduceBigWordsModM1(fk.Bits())
	b := reduceBigWordsModM1(fk1.Bits())
	return checkCassiniModM1Uint64(k, a, b)
}

func checkCassiniModM1Uint64(k, fk, fk1 uint64) bool {
	m1 := oracle.StepWitnessPrimeM1
	a := fk % m1
	b := fk1 % m1
	if k == 0 {
		return a == 0 && b == 1
	}
	// F(k+1)*(F(k+1)-F(k)) - F(k)^2 == (-1)^k (mod M1)
	diff := subMod64(b, a, m1)
	lhs := subMod64(mulMod64(b, diff, m1), mulMod64(a, a, m1), m1)
	rhs := uint64(1)
	if k&1 == 1 {
		rhs = m1 - 1
	}
	return lhs == rhs
}

func checkStepWitnesses(n uint64, limbs []uint64) bool {
	m1 := oracle.StepWitnessPrimeM1
	m2 := oracle.StepWitnessPrimeM2
	wantM1, _ := oracle.FastDoublingModUint64(n, m1)
	wantM2, _ := oracle.FastDoublingModUint64(n, m2)
	return reduceLimbsMod64(limbs, m1) == wantM1 && reduceLimbsMod64(limbs, m2) == wantM2
}

func computeAndVerifyResidues(n uint64, limbs, primes []uint64) ([]uint64, error) {
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		got := reduceLimbsMod64(limbs, p)
		want, _ := oracle.FastDoublingModUint64(n, p)
		if got != want {
			return nil, fmt.Errorf("fastpath: internal modular verification mismatch at prime index %d", i)
		}
		residues[i] = got
	}
	return residues, nil
}

func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

func subMod64(a, b, mod uint64) uint64 {
	if a >= b {
		return a - b
	}
	return mod - (b - a)
}

func satMul64(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

func satAdd64(a, b uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return math.MaxUint64
	}
	return sum
}

func durationToUint64MS(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return uint64(d / time.Millisecond)
}
