package arith

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

// EngineConfig configures an arithmetic Engine instance. Zero values select
// defaults; negative values disable the corresponding tier or cache.
type EngineConfig struct {
	Workers              int
	FFTThresholdBits     int
	FermatRecThreshold   int
	NTTThresholdLimbs    int
	NTTPlanCacheMaxBytes int
	ForcePureGo          bool
}

// MulOpts configures a single Engine.Mul or Engine.Sqr call.
type MulOpts struct {
	FFTThresholdBits int
	CompactNTT       bool
	ForceFFT         bool
	ForceNTT         bool
	FreeX            func()
	FreeY            func()
}

// Engine owns arithmetic execution resources (resolved kernels, pools, and
// worker budget) for a single calculation graph without global mutable state.
type Engine struct {
	cfg                 EngineConfig
	maxParallelFFTDepth int
	workersInUse        atomic.Int64
	closed              atomic.Bool
	arithOps            arithKernelTable
	nttOps              nttKernelTable
	nttPlans            *nttPlanCache
	pools               *scratchPools
}

// NewEngine constructs an Engine from cfg.
func NewEngine(cfg EngineConfig) *Engine {
	norm := normalizeEngineConfig(cfg)
	depth := max(3, bitLenPositive(norm.Workers-1))
	return &Engine{
		cfg:                 norm,
		maxParallelFFTDepth: depth,
		arithOps:            resolveArithKernels(norm.ForcePureGo),
		nttOps:              resolveNTTKernels(norm.ForcePureGo),
		nttPlans:            newNTTPlanCache(norm.NTTPlanCacheMaxBytes),
		pools:               newScratchPools(),
	}
}

func normalizeEngineConfig(cfg EngineConfig) EngineConfig {
	if cfg.Workers <= 0 {
		cfg.Workers = max(1, runtime.GOMAXPROCS(0))
	}
	cfg.FFTThresholdBits = normalizeTriState(cfg.FFTThresholdBits, DefaultFFTThresholdBits)
	cfg.FermatRecThreshold = normalizeTriState(cfg.FermatRecThreshold, DefaultFermatRecLimbs)
	cfg.NTTThresholdLimbs = normalizeTriState(cfg.NTTThresholdLimbs, DefaultNTTThresholdLimbs)
	cfg.NTTPlanCacheMaxBytes = normalizeTriState(cfg.NTTPlanCacheMaxBytes, DefaultNTTPlanCacheBytes)
	return cfg
}

func normalizeTriState(v, def int) int {
	if v == 0 {
		return def
	}
	if v < 0 {
		return ThresholdDisabled
	}
	return v
}

func bitLenPositive(v int) int {
	n := 0
	for v > 0 {
		v >>= 1
		n++
	}
	return n
}

// Workers returns the configured worker concurrency limit.
func (e *Engine) Workers() int {
	if e == nil {
		return 0
	}
	return e.cfg.Workers
}

// NTTThresholdLimbs returns the configured combined operand limb threshold for
// Tier 3 NTT, or ThresholdDisabled if disabled.
func (e *Engine) NTTThresholdLimbs() int {
	if e == nil {
		return 0
	}
	return e.cfg.NTTThresholdLimbs
}

// Close marks the Engine as closed and drains its internal scratch pools.
// Close is idempotent and safe for concurrent callers.
func (e *Engine) Close() error {
	if e == nil {
		return nil
	}
	if e.closed.Swap(true) {
		return nil
	}
	e.nttPlans.clear()
	e.pools.drain()
	return nil
}

// WarmForProductLimbs pre-populates standard scratch pools (<= 16M limbs) for
// an upcoming product of productLimbs limbs. Never pre-warms large (> 16M)
// pools.
func (e *Engine) WarmForProductLimbs(productLimbs int) {
	if e == nil || e.closed.Load() {
		return
	}
	e.pools.warmForProductLimbs(productLimbs)
}

// ReserveLargeCap installs a scoped 64-bit capacity hint for large-word pool
// acquisitions (> 16M limbs). Callers must invoke the returned release function.
func (e *Engine) ReserveLargeCap(productLimbs int) func() {
	if e == nil || e.closed.Load() {
		return noopRelease
	}
	return e.pools.reserveLargeCap(productLimbs)
}

// PurgeLargePools drains all cached > 16M limb buffers so GC can reclaim them.
func (e *Engine) PurgeLargePools() {
	if e == nil {
		return
	}
	e.pools.purgeLargePools()
}

// TryAcquireWorker attempts a non-blocking reservation of a helper worker slot
// within the Engine's worker budget. Returns false if the Engine is closed or
// all helper slots are already in use.
func (e *Engine) TryAcquireWorker() bool {
	if e == nil || e.closed.Load() {
		return false
	}
	limit := int64(e.cfg.Workers - 1)
	if limit <= 0 {
		return false
	}
	for {
		cur := e.workersInUse.Load()
		if cur >= limit {
			return false
		}
		if e.workersInUse.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

// ReleaseWorker returns a helper worker slot previously acquired via
// TryAcquireWorker.
func (e *Engine) ReleaseWorker() {
	if e == nil {
		return
	}
	e.workersInUse.Add(-1)
}

// Parallel2 executes fn1 and fn2 concurrently if a helper worker slot is
// available, falling back to sequential inline execution otherwise.
func (e *Engine) Parallel2(fn1, fn2 func() error) error {
	if !e.TryAcquireWorker() {
		if err := fn1(); err != nil {
			return err
		}
		return fn2()
	}

	var (
		wg       sync.WaitGroup
		err1     error
		err2     error
		panicVal any
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer e.ReleaseWorker()
		defer func() {
			if r := recover(); r != nil {
				panicVal = r
			}
		}()
		err2 = fn2()
	}()

	func() {
		defer wg.Wait()
		err1 = fn1()
	}()
	if panicVal != nil {
		panic(panicVal)
	}
	if err1 != nil {
		return err1
	}
	return err2
}

type workerOutcome struct {
	err      error
	panicVal any
}

func (e *Engine) launchWorker(wg *sync.WaitGroup, fn func() error, out *workerOutcome) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer e.ReleaseWorker()
		defer func() {
			if r := recover(); r != nil {
				out.panicVal = r
			}
		}()
		out.err = fn()
	}()
}

// Parallel3 executes fn1, fn2, and fn3 using up to two helper worker slots
// without blocking if workers are unavailable.
func (e *Engine) Parallel3(fn1, fn2, fn3 func() error) error {
	acq2 := e.TryAcquireWorker()
	acq3 := e.TryAcquireWorker()
	if !acq2 && !acq3 {
		return runSequential3(fn1, fn2, fn3)
	}

	var (
		wg         sync.WaitGroup
		err1       error
		out2, out3 workerOutcome
	)
	if acq2 {
		e.launchWorker(&wg, fn2, &out2)
	}
	if acq3 {
		e.launchWorker(&wg, fn3, &out3)
	}

	func() {
		defer wg.Wait()
		err1 = fn1()
		if !acq2 && err1 == nil {
			out2.err = fn2()
		}
		if !acq3 && err1 == nil && (acq2 || out2.err == nil) {
			out3.err = fn3()
		}
	}()

	repanicNonNil(out2.panicVal, out3.panicVal)
	return firstError(err1, out2.err, out3.err)
}

func runSequential3(fn1, fn2, fn3 func() error) error {
	if err := fn1(); err != nil {
		return err
	}
	if err := fn2(); err != nil {
		return err
	}
	return fn3()
}

func repanicNonNil(vals ...any) {
	for _, v := range vals {
		if v != nil {
			panic(v)
		}
	}
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// ParallelFor executes fn(lo, hi) over [0, total) in chunks of at least
// minChunk, stealing work across available Engine workers.
func (e *Engine) ParallelFor(total, minChunk int, fn func(lo, hi int)) {
	if total <= 0 || fn == nil {
		return
	}
	if minChunk < 1 {
		minChunk = 1
	}
	if total <= minChunk || e == nil || e.closed.Load() || e.cfg.Workers <= 1 {
		fn(0, total)
		return
	}

	helpers := e.acquireUpToHelpers((total + minChunk - 1) / minChunk)
	if helpers == 0 {
		fn(0, total)
		return
	}

	chunk := max(minChunk, (total+(helpers+1)*4-1)/((helpers+1)*4))
	var (
		next     atomic.Int64
		wg       sync.WaitGroup
		panicMu  sync.Mutex
		panicVal any
	)
	runLoop := func() {
		for {
			start := int(next.Add(int64(chunk))) - chunk
			if start >= total {
				return
			}
			fn(start, min(start+chunk, total))
		}
	}
	e.spawnForHelpers(&wg, helpers, runLoop, &panicMu, &panicVal)
	func() {
		defer wg.Wait()
		runLoop()
	}()
	if panicVal != nil {
		panic(panicVal)
	}
}

func (e *Engine) acquireUpToHelpers(numChunks int) int {
	maxHelpers := min(e.cfg.Workers-1, numChunks-1)
	helpers := 0
	for helpers < maxHelpers && e.TryAcquireWorker() {
		helpers++
	}
	return helpers
}

func (e *Engine) spawnForHelpers(wg *sync.WaitGroup, helpers int, runLoop func(), panicMu *sync.Mutex, panicVal *any) {
	for range helpers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer e.ReleaseWorker()
			defer func() {
				if r := recover(); r != nil {
					panicMu.Lock()
					if *panicVal == nil {
						*panicVal = r
					}
					panicMu.Unlock()
				}
			}()
			runLoop()
		}()
	}
}

var noopStopBool = func() bool { return false }

func bindCancelToken(ctx context.Context) (*atomic.Bool, func() bool, error) {
	if ctx == nil || ctx.Done() == nil {
		return nil, noopStopBool, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, noopStopBool, err
	}
	var canceled atomic.Bool
	stop := context.AfterFunc(ctx, func() {
		canceled.Store(true)
	})
	return &canceled, stop, nil
}

func (e *Engine) resolveFFTThresholdBits(opts MulOpts) int {
	if opts.FFTThresholdBits == 0 {
		return e.cfg.FFTThresholdBits
	}
	if opts.FFTThresholdBits < 0 {
		return ThresholdDisabled
	}
	return opts.FFTThresholdBits
}

func (e *Engine) checkEntry(ctx context.Context) error {
	if e == nil || e.closed.Load() {
		return ErrEngineClosed
	}
	if ctx != nil && ctx != context.Background() && ctx.Done() != nil {
		return ctx.Err()
	}
	return nil
}

func (e *Engine) nttShouldActivate(combinedLimbs int) bool {
	return e.cfg.NTTThresholdLimbs > 0 && combinedLimbs >= e.cfg.NTTThresholdLimbs
}

// Mul computes dst = x * y using Tier 1 schoolbook/Karatsuba, Tier 2 Fermat
// FFT, or Tier 3 3-prime NTT according to opts and EngineConfig.
// FreeX and FreeY, if provided, are invoked at most once.
func (e *Engine) Mul(ctx context.Context, dst, x, y Nat, opts MulOpts) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	y = Trim(y)
	if len(x) == 0 || len(y) == 0 {
		invokeFreeOnce(opts.FreeX)
		invokeFreeOnce(opts.FreeY)
		return dst[:0], nil
	}
	if aliases(dst, x) || aliases(dst, y) {
		dst = nil
	}
	if opts.ForceNTT || e.nttShouldActivate(len(x)+len(y)) {
		return e.MulNTTFinal(ctx, dst, x, y, opts.FreeX, opts.FreeY, opts.CompactNTT)
	}
	thresh := e.resolveFFTThresholdBits(opts)
	if opts.ForceFFT || (thresh > 0 && x.BitLen() > thresh && y.BitLen() > thresh) {
		res, err := e.fftmulTo(ctx, dst, x, y, opts.CompactNTT)
		if err != nil {
			return nil, err
		}
		invokeFreeOnce(opts.FreeX)
		invokeFreeOnce(opts.FreeY)
		return res, nil
	}
	res := e.mulTier1(dst, x, y)
	invokeFreeOnce(opts.FreeX)
	invokeFreeOnce(opts.FreeY)
	return res, nil
}

// Sqr computes dst = x * x using Tier 1 squaring/Karatsuba, Tier 2 Fermat FFT,
// or Tier 3 3-prime NTT according to opts and EngineConfig.
// FreeX and FreeY, if provided, are invoked at most once.
func (e *Engine) Sqr(ctx context.Context, dst, x Nat, opts MulOpts) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	if len(x) == 0 {
		invokeFreeOnce(opts.FreeX)
		invokeFreeOnce(opts.FreeY)
		return dst[:0], nil
	}
	if aliases(dst, x) {
		dst = nil
	}
	if opts.ForceNTT || e.nttShouldActivate(2*len(x)) {
		res, err := e.SqrNTT(ctx, dst, x, opts.FreeX)
		if err != nil {
			return nil, err
		}
		invokeFreeOnce(opts.FreeY)
		return res, nil
	}
	thresh := e.resolveFFTThresholdBits(opts)
	if opts.ForceFFT || (thresh > 0 && x.BitLen() > thresh) {
		res, err := e.fftsqrTo(ctx, dst, x)
		if err != nil {
			return nil, err
		}
		invokeFreeOnce(opts.FreeX)
		invokeFreeOnce(opts.FreeY)
		return res, nil
	}
	res := e.sqrTier1(dst, x)
	invokeFreeOnce(opts.FreeX)
	invokeFreeOnce(opts.FreeY)
	return res, nil
}

func invokeFreeOnce(fn func()) {
	if fn != nil {
		fn()
	}
}
