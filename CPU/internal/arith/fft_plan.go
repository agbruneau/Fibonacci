package arith

import (
	"context"
	"slices"
	"sync/atomic"
)

// FermatPlan precomputes Fermat FFT ring parameters (K=2^k, limb chunk m,
// residue modulus 2^(n*64)+1) for a target product limb span.
type FermatPlan struct {
	eng         *Engine
	targetLimbs int
	k           int
	m           int
	n           int
}

// NewFermatPlan creates a FermatPlan sized for products up to targetLimbs.
func (e *Engine) NewFermatPlan(targetLimbs int) (FermatPlan, error) {
	if e == nil || e.closed.Load() {
		return FermatPlan{}, ErrEngineClosed
	}
	if targetLimbs <= 0 {
		return FermatPlan{}, ErrInvalidFFTParams
	}
	k, m := fftParams64(int64(targetLimbs))
	n, err := valueSize(k, m)
	if err != nil {
		return FermatPlan{}, err
	}
	return FermatPlan{
		eng:         e,
		targetLimbs: targetLimbs,
		k:           k,
		m:           m,
		n:           n,
	}, nil
}

func (p FermatPlan) checkPlan(ctx context.Context) error {
	if p.eng == nil || p.eng.closed.Load() {
		return ErrEngineClosed
	}
	if p.k <= 0 || p.m <= 0 || p.n <= 0 {
		return ErrInvalidFFTParams
	}
	return p.eng.checkEntry(ctx)
}

func (p FermatPlan) checkValues(pv *PolValues, allowReadOnly bool) error {
	if pv == nil {
		return ErrInvalidFFTParams
	}
	if !allowReadOnly && pv.readOnly {
		return ErrInvalidFFTParams
	}
	if pv.K != p.k || pv.N != p.n || len(pv.Values) != 1<<p.k {
		return ErrShapeMismatch
	}
	return nil
}

func (p FermatPlan) resolveBump(bump *Bump) (use *Bump, release bool) {
	if bump != nil {
		return bump, false
	}
	return p.eng.AcquireBump(EstimateTransformBumpCapacity(p.targetLimbs)), true
}

func (p FermatPlan) finishInverse(ctx context.Context, dst Nat, rv *PolValues, bump *Bump, cancel *atomic.Bool) (Nat, error) {
	rp, err := rv.invTransformWithBumpCancel(p.eng, bump, cancel)
	if err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer rp.release()
	rp.m = p.m
	return rp.intTo(p.eng, dst), nil
}

// Forward transforms x into the evaluation domain of p.
// Callers must invoke (*PolValues).Release when done with the returned view.
func (p FermatPlan) Forward(ctx context.Context, x Nat, bump *Bump) (*PolValues, error) {
	if err := p.checkPlan(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	maxLimbs := p.m << p.k
	if len(x) > maxLimbs {
		return nil, ErrShapeMismatch
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	ba, owned := p.resolveBump(bump)
	if owned {
		defer ba.Release()
	}

	xp := p.eng.polyFromNatPooled(x, p.k, p.m)
	defer xp.release()

	pv, err := xp.transformWithBumpCancel(p.eng, p.n, ba, cancel)
	if err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return &pv, nil
}

// SqrInverseInPlace squares pv pointwise in place and transforms back into dst.
// Rejects read-only PolValues views with ErrInvalidFFTParams.
func (p FermatPlan) SqrInverseInPlace(ctx context.Context, dst Nat, pv *PolValues, bump *Bump) (Nat, error) {
	if err := p.checkPlan(ctx); err != nil {
		return nil, err
	}
	if err := p.checkValues(pv, false); err != nil {
		return nil, err
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	ba, owned := p.resolveBump(bump)
	if owned {
		defer ba.Release()
	}

	if err := p.eng.runPointwiseSqrSlices(pv.Values, pv.Values, p.n, ba, cancel); err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return p.finishInverse(ctx, dst, pv, ba, cancel)
}

// MulInverse multiplies a and b pointwise into a pooled intermediate and
// transforms back into dst without mutating a or b.
func (p FermatPlan) MulInverse(ctx context.Context, dst Nat, a, b *PolValues, bump *Bump) (Nat, error) {
	if err := p.checkPlan(ctx); err != nil {
		return nil, err
	}
	if err := p.checkValues(a, true); err != nil {
		return nil, err
	}
	if err := p.checkValues(b, true); err != nil {
		return nil, err
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	ba, owned := p.resolveBump(bump)
	if owned {
		defer ba.Release()
	}

	rv, err := a.mulWithBumpCancel(p.eng, b, ba, cancel)
	if err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer rv.Release()
	return p.finishInverse(ctx, dst, &rv, ba, cancel)
}

// MulInverseInPlace multiplies a and b pointwise into a in place and
// transforms back into dst. Rejects read-only a with ErrInvalidFFTParams.
func (p FermatPlan) MulInverseInPlace(ctx context.Context, dst Nat, a, b *PolValues, bump *Bump) (Nat, error) {
	if err := p.checkPlan(ctx); err != nil {
		return nil, err
	}
	if err := p.checkValues(a, false); err != nil {
		return nil, err
	}
	if err := p.checkValues(b, true); err != nil {
		return nil, err
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	ba, owned := p.resolveBump(bump)
	if owned {
		defer ba.Release()
	}

	if err := p.eng.runPointwiseMulSlices(a.Values, a.Values, b.Values, p.n, ba, cancel); err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return p.finishInverse(ctx, dst, a, ba, cancel)
}

const localFFTCacheInlineCap = 14

type localFFTEntry struct {
	ptr *uint64
	n   int
	key Nat
	val *PolValues
}

func (e localFFTEntry) matches(ptr *uint64, x Nat) bool {
	if e.n != len(x) {
		return false
	}
	if e.n == 0 {
		return true
	}
	if e.ptr == ptr {
		return true
	}
	return slices.Equal(e.key, x)
}

// LocalFFTCache caches forward transforms within a single sequential algorithm
// step using inline stack storage for up to 14 entries without mutex locks.
type LocalFFTCache struct {
	plan     FermatPlan
	bump     *Bump
	inline   [localFFTCacheInlineCap]localFFTEntry
	count    int
	overflow []localFFTEntry
}

// NewLocalFFTCache creates a LocalFFTCache bound to plan and optional bump.
func NewLocalFFTCache(plan FermatPlan, bump *Bump) LocalFFTCache {
	return LocalFFTCache{
		plan: plan,
		bump: bump,
	}
}

// Get returns a cached read-only forward transform of x, computing and caching
// it on a miss. Callers must treat the input slice x as immutable for the
// lifetime of the cache and must not pass the returned view to *InPlace methods.
func (c *LocalFFTCache) Get(ctx context.Context, x Nat) (*PolValues, error) {
	if c == nil {
		return nil, ErrInvalidFFTParams
	}
	x = Trim(x)
	var ptr *uint64
	if len(x) > 0 {
		ptr = &x[0]
	}
	for i := range c.count {
		if c.inline[i].matches(ptr, x) {
			return c.inline[i].val, nil
		}
	}
	for i := range c.overflow {
		if c.overflow[i].matches(ptr, x) {
			return c.overflow[i].val, nil
		}
	}

	pv, err := c.plan.Forward(ctx, x, c.bump)
	if err != nil {
		return nil, err
	}
	pv.readOnly = true
	entry := localFFTEntry{
		ptr: ptr,
		n:   len(x),
		key: x,
		val: pv,
	}
	if c.count < len(c.inline) {
		c.inline[c.count] = entry
		c.count++
	} else {
		c.overflow = append(c.overflow, entry)
	}
	return pv, nil
}

// Release releases all cached PolValues back to the Engine pools.
// Safe to call multiple times.
func (c *LocalFFTCache) Release() {
	if c == nil {
		return
	}
	for i := range c.count {
		if v := c.inline[i].val; v != nil {
			v.readOnly = false
			v.Release()
		}
		c.inline[i] = localFFTEntry{}
	}
	c.count = 0
	for i := range c.overflow {
		if v := c.overflow[i].val; v != nil {
			v.readOnly = false
			v.Release()
		}
		c.overflow[i] = localFFTEntry{}
	}
	c.overflow = nil
}
