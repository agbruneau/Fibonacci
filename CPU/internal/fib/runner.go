package fib

import (
	"context"
	"log/slog"
	"math"
	"math/bits"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

// Runner executes Fibonacci and Lucas sequence calculations and streaming
// operations using a caller-owned arith.Engine without package-level pools.
type Runner struct {
	eng        *arith.Engine
	fastCache  atomic.Pointer[fastState]
	fastPool   sync.Pool
	matrixPool sync.Pool
}

// NewRunner returns a Runner bound to eng. If eng is nil, a default
// arith.Engine is created.
func NewRunner(eng *arith.Engine) *Runner {
	if eng == nil {
		eng = arith.NewEngine(arith.EngineConfig{})
	}
	r := &Runner{eng: eng}
	r.fastPool.New = func() any { return &fastState{} }
	r.matrixPool.New = func() any { return newMatrixState() }
	return r
}

// Engine returns the underlying arithmetic engine.
func (r *Runner) Engine() *arith.Engine {
	if r == nil {
		return nil
	}
	return r.eng
}

func (r *Runner) acquireFastState(n uint64) *fastState {
	if s := r.fastCache.Swap(nil); s != nil {
		s.reset()
		s.prepareForN(r.eng, n)
		return s
	}
	raw := r.fastPool.Get()
	s, ok := raw.(*fastState)
	if !ok || s == nil {
		s = &fastState{}
	}
	s.reset()
	s.prepareForN(r.eng, n)
	return s
}

func (r *Runner) releaseFastState(s *fastState) {
	if s == nil {
		return
	}
	finalizeFastStateReleaseTo(s, r.cacheOrPoolFast)
}

func (r *Runner) cacheOrPoolFast(s *fastState) {
	bumpOversized := s.bump != nil && s.bump.Cap() > maxCachedArenaLimbs
	if s.arena != nil && s.arenaCapLimbs <= maxCachedArenaLimbs && !bumpOversized && r.fastCache.CompareAndSwap(nil, s) {
		return
	}
	r.fastPool.Put(s)
}

func (r *Runner) acquireMatrixState() *matrixState {
	raw := r.matrixPool.Get()
	s, ok := raw.(*matrixState)
	if !ok || s == nil {
		s = newMatrixState()
	}
	s.reset()
	return s
}

func (r *Runner) releaseMatrixState(s *matrixState) {
	releaseMatrixStateTo(s, r.matrixPool.Put)
}

func (r *Runner) reserveLargeCapForN(n uint64) func() {
	if r == nil || r.eng == nil || bits.UintSize < 64 || n <= 1000 {
		return func() {}
	}
	limbsNeeded, _, _ := ArenaSizingForN(n)
	if limbsNeeded <= 0 || limbsNeeded > math.MaxInt-2*fftSafetyMarginLimbs {
		return func() {}
	}
	targetLimbs := limbsNeeded + 2*fftSafetyMarginLimbs
	if nttThresh := r.eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs > nttThresh {
		targetLimbs = nttThresh
	}
	bumpCap := arith.EstimateTransformBumpCapacity(targetLimbs)
	return r.eng.ReserveLargeCap(bumpCap)
}

func checkCalculateBudget(n, memLimitBytes uint64) error {
	ok, est := CanCalculate(n, memLimitBytes)
	if ok {
		return nil
	}
	if !IsAddressable(est) {
		return MemoryError{
			Requested:     est.TotalBytes,
			Available:     AddressableHeapBytes,
			Limit:         memLimitBytes,
			Unaddressable: true,
		}
	}
	return MemoryError{
		Requested:     est.TotalBytes,
		Available:     memLimitBytes,
		Limit:         memLimitBytes,
		Unaddressable: false,
	}
}

// Calculate computes F(n), L(n), or both according to opts.
// Entry checks run in strict order: Validate -> CanCalculate -> ctx.Err() -> compute.
func (r *Runner) Calculate(ctx context.Context, n uint64, opts Options, onProgress ProgressFunc) (Result, error) {
	if err := opts.Validate(); err != nil {
		return Result{}, err
	}
	if err := checkCalculateBudget(n, opts.MemoryLimitBytes); err != nil {
		return Result{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	normOpts := normalizeOptions(opts)
	logger := normOpts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	start := time.Now()
	var calcErr error
	defer func() {
		if logger.Enabled(ctx, slog.LevelDebug) {
			status := "success"
			if calcErr != nil {
				status = "error"
			}
			logger.LogAttrs(ctx, slog.LevelDebug, "calculation completed",
				slog.String("algo", string(normOpts.Algo)),
				slog.Uint64("n", n),
				slog.String("sequence", string(normOpts.Sequence)),
				slog.Float64("duration_seconds", time.Since(start).Seconds()),
				slog.String("status", status),
			)
		}
	}()

	if small, ok := trySmallSequence(normOpts.Sequence, n); ok {
		if onProgress != nil {
			onProgress(1.0)
		}
		return small, nil
	}

	gcCtrl := NewGCController(normOpts.GCMode, n, logger)
	var res Result
	calcErr = gcCtrl.WithGC(func() error {
		var err error
		if normOpts.Algo == AlgorithmMatrix {
			res, err = r.calculateMatrix(ctx, n, normOpts, onProgress)
			return err
		}
		res, err = r.calculateFast(ctx, n, normOpts, onProgress)
		return err
	})
	if calcErr != nil {
		return Result{}, calcErr
	}
	return res, nil
}

func trySmallSequence(seq Sequence, n uint64) (Result, bool) {
	switch seq {
	case SequenceFib:
		if n <= MaxFibUint64 {
			return Result{Fib: uint64ToNat(smallFibUint64(n))}, true
		}
	case SequenceLucas:
		if n <= MaxLucasUint64 {
			return Result{Lucas: uint64ToNat(smallLucasUint64(n))}, true
		}
	case SequencePair:
		if n <= MaxLucasUint64 {
			return Result{
				Fib:   uint64ToNat(smallFibUint64(n)),
				Lucas: uint64ToNat(smallLucasUint64(n)),
			}, true
		}
	}
	return Result{}, false
}
