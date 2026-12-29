// This file provides a thread-safe LRU cache for FFT transform results.

package bigfft

import (
	"container/list"
	"context"
	"encoding/binary"
	"hash/maphash"
	"log/slog"
	"math"
	"math/big"
	"sync"
	"sync/atomic"
)

// ─────────────────────────────────────────────────────────────────────────────
// FFT Transform Cache
// ─────────────────────────────────────────────────────────────────────────────

// TransformCacheConfig holds configuration for the FFT transform cache.
type TransformCacheConfig struct {
	// MaxEntries is the maximum number of cached transforms.
	// Default: 256 entries
	MaxEntries int

	// MinBitLen is the minimum operand bit length to cache.
	// Smaller values don't benefit from caching.
	// Default: 100000 bits (~12KB)
	MinBitLen int

	// MaxBytes caps the total backing memory held by the cache. Zero means
	// unbounded, which is the historical behavior.
	//
	// MaxEntries alone is not a memory bound (audit M-08): an entry stores
	// K*(n+1) words, roughly twice the operand, so its size grows linearly
	// with the Fibonacci index while the entry count stays fixed.
	MaxBytes int

	// Enabled controls whether caching is active.
	// Default: true
	Enabled bool
}

// DefaultTransformCacheConfig returns the default cache configuration.
func DefaultTransformCacheConfig() TransformCacheConfig {
	return TransformCacheConfig{
		MaxEntries: 256,
		MinBitLen:  100000,
		MaxBytes:   0, // unbounded; fibonacci.configureFFTCache sizes it from n
		Enabled:    true,
	}
}

// cacheEntry holds a cached FFT transform result.
type cacheEntry struct {
	key     uint64     // 64-bit maphash key of input
	values  []fermat   // cached polValues.values (sub-slices of backing)
	backing []big.Word // contiguous storage for values; never recycled on eviction (E1-R4)
	k       uint       // FFT size parameter
	n       int        // coefficient length
}

// cacheLogInterval is the number of accesses between periodic cache stats logging.
const cacheLogInterval = 100

// TransformCache is a thread-safe LRU cache for FFT transforms.
// It caches the forward FFT transform results to avoid recomputation
// when the same values are multiplied repeatedly.
type TransformCache struct {
	mu        sync.RWMutex
	config    TransformCacheConfig
	entries   map[uint64]*list.Element
	lru       *list.List
	currBytes int // sum of len(entry.backing)*wordSize, guarded by mu
	hits      atomic.Uint64
	misses    atomic.Uint64
	evictions atomic.Uint64
	accesses  atomic.Uint64
	// logger is an atomic.Pointer so SetTransformCacheLogger does not race
	// with the hot-path read in logPeriodicStats when the logger is installed
	// while FFT work is in flight. A2-02.
	logger atomic.Pointer[slog.Logger]
}

// Config returns the current configuration of the transform cache.
func (tc *TransformCache) Config() TransformCacheConfig {
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	return tc.config
}

// cacheGate snapshots the (Enabled, MinBitLen) tuple under RLock. Hot-path
// readers (Get, Put, TransformCached*) must call this rather than reading
// tc.config fields directly, otherwise they race with
// SetTransformCacheConfig.
func (tc *TransformCache) cacheGate() (enabled bool, minBitLen int) {
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	return tc.config.Enabled, tc.config.MinBitLen
}

// NewTransformCache creates a new FFT transform cache with the given config.
func NewTransformCache(config TransformCacheConfig) *TransformCache {
	tc := &TransformCache{
		config:  config,
		entries: make(map[uint64]*list.Element),
		lru:     list.New(),
	}
	discard := slog.New(slog.DiscardHandler)
	tc.logger.Store(discard)
	return tc
}

// SetTransformCacheLogger installs the logger for the global FFT transform
// cache, which emits periodic hit/miss/eviction statistics.
//
// A nil logger restores the discarding default. Safe to call concurrently with
// FFT operations: the logger lives in an atomic.Pointer (A2-02).
func SetTransformCacheLogger(l *slog.Logger) {
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	cache := GetTransformCache()
	if cache.logger.Load() == l {
		return
	}
	cache.logger.Store(l)
}

// globalTransformCache is the package-level transform cache.
var globalTransformCache *TransformCache
var transformCacheOnce sync.Once

// GetTransformCache returns the global FFT transform cache.
func GetTransformCache() *TransformCache {
	transformCacheOnce.Do(func() {
		globalTransformCache = NewTransformCache(DefaultTransformCacheConfig())
	})
	return globalTransformCache
}

// cacheHashSeed is the process-wide maphash seed shared by computeCacheKey and
// computePolyKey so flat nat inputs and split Poly coefficient slices always
// produce bit-identical 64-bit keys while leveraging Go's hardware-accelerated
// hash/maphash instead of byte-by-byte FNV-1a (PERF-04, ANOM-08).
var cacheHashSeed = maphash.MakeSeed()

// evictOldestLocked removes the least-recently-used entry and updates
// currBytes and evictions. Caller must hold tc.mu.Lock().
func (tc *TransformCache) evictOldestLocked() bool {
	oldest := tc.lru.Back()
	if oldest == nil {
		return false
	}
	tc.lru.Remove(oldest)
	entry := oldest.Value.(*cacheEntry)
	delete(tc.entries, entry.key)
	tc.currBytes -= len(entry.backing) * (_W / 8)
	if tc.currBytes < 0 {
		tc.currBytes = 0
	}
	tc.evictions.Add(1)
	return true
}

// enforceLimitsLocked evicts oldest entries until both MaxEntries and MaxBytes
// invariants hold. Caller must hold tc.mu.Lock().
func (tc *TransformCache) enforceLimitsLocked() {
	if tc.config.MaxEntries <= 0 {
		tc.entries = make(map[uint64]*list.Element)
		tc.lru.Init()
		tc.currBytes = 0
		return
	}
	for tc.lru.Len() > 0 &&
		(tc.lru.Len() > tc.config.MaxEntries ||
			(tc.config.MaxBytes > 0 && tc.currBytes > tc.config.MaxBytes)) {
		if !tc.evictOldestLocked() {
			break
		}
	}
}

// SetTransformCacheConfig updates the global cache configuration.
// This should be called before any FFT operations for consistent behavior.
//
// An unchanged configuration is a no-op (audit TYP-02). Disabling the cache
// resets entries, LRU, and currBytes together (ANOM-15). Shrinking MaxEntries
// or MaxBytes immediately evicts excess entries (ANOM-15).
func SetTransformCacheConfig(config TransformCacheConfig) {
	cache := GetTransformCache()

	cache.mu.RLock()
	unchanged := cache.config == config
	cache.mu.RUnlock()
	if unchanged {
		return
	}

	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.config = config

	if !config.Enabled {
		cache.entries = make(map[uint64]*list.Element)
		cache.lru.Init()
		cache.currBytes = 0
		return
	}
	cache.enforceLimitsLocked()
}

// Domain separation tags preventing flat nat keys (Get/Put) and chunked
// polynomial keys (TransformCached*) from ever colliding in TransformCache.
const (
	cacheKeyDomainNat  uint64 = 0
	cacheKeyDomainPoly uint64 = 1
)

const cacheKeyBufSize = 4096

// cacheKeyBuilder accumulates a 64-bit hash/maphash digest using a 4 KiB
// stack-local batch buffer to minimize maphash.Hash.Write calls across
// chunked polynomial slices with zero heap allocations (PERF-04, ANOM-08).
type cacheKeyBuilder struct {
	h   maphash.Hash
	buf [cacheKeyBufSize]byte
	pos int
}

// init initializes a stack-local maphash.Hash in place with the shared process
// seed and mixes the domain tag and (k, n) transform shape header without
// copying the 4 KiB batch buffer by value.
func (b *cacheKeyBuilder) init(domain, k uint64, n int) {
	b.h.SetSeed(cacheHashSeed)
	binary.LittleEndian.PutUint64(b.buf[0:8], domain)
	binary.LittleEndian.PutUint64(b.buf[8:16], k)
	var nu uint64
	if n > 0 {
		nu = uint64(n)
	}
	binary.LittleEndian.PutUint64(b.buf[16:24], nu)
	b.pos = 24
}

func (b *cacheKeyBuilder) flush() {
	if b.pos > 0 {
		_, _ = b.h.Write(b.buf[:b.pos])
		b.pos = 0
	}
}

// writeUint64 feeds an 8-byte little-endian integer into the batch buffer.
func (b *cacheKeyBuilder) writeUint64(v uint64) {
	if b.pos+8 > cacheKeyBufSize {
		b.flush()
	}
	binary.LittleEndian.PutUint64(b.buf[b.pos:b.pos+8], v)
	b.pos += 8
}

// writeNat feeds the words of data into the 4 KiB stack batch buffer before
// hashing (zero heap allocations, zero unsafe, endian-neutral).
func (b *cacheKeyBuilder) writeNat(data nat) {
	n := len(data)
	if n == 0 {
		return
	}
	i := 0
	for i < n {
		availWords := (cacheKeyBufSize - b.pos) >> 3
		if availWords == 0 {
			b.flush()
			availWords = cacheKeyBufSize >> 3
		}
		count := min(n-i, availWords)
		dst := b.buf[b.pos : b.pos+count*8]
		chunk := data[i : i+count]
		_ = dst[len(dst)-1]
		_ = chunk[count-1]
		j := 0
		pos := 0
		for ; j+3 < count; j += 4 {
			binary.LittleEndian.PutUint64(dst[pos:pos+8], uint64(chunk[j]))
			binary.LittleEndian.PutUint64(dst[pos+8:pos+16], uint64(chunk[j+1]))
			binary.LittleEndian.PutUint64(dst[pos+16:pos+24], uint64(chunk[j+2]))
			binary.LittleEndian.PutUint64(dst[pos+24:pos+32], uint64(chunk[j+3]))
			pos += 32
		}
		for ; j < count; j++ {
			binary.LittleEndian.PutUint64(dst[pos:pos+8], uint64(chunk[j]))
			pos += 8
		}
		b.pos += count * 8
		i += count
	}
}

// sum flushes any buffered bytes and returns the accumulated 64-bit hash.
func (b *cacheKeyBuilder) sum() uint64 {
	b.flush()
	return b.h.Sum64()
}

// computeCacheKey generates a 64-bit cache key from a flat nat slice using
// hardware-accelerated hash/maphash, domain-separated from polynomial keys
// (PERF-04, ANOM-08).
func computeCacheKey(data nat, k uint, n int) uint64 {
	var b cacheKeyBuilder
	b.init(cacheKeyDomainNat, uint64(k), n)
	b.writeUint64(uint64(len(data)))
	b.writeNat(data)
	return b.sum()
}

// computePolyKey generates a 64-bit cache key directly from polynomial
// metadata (M, len(A)) and length-delimited coefficient chunks. Including p.M
// and per-chunk boundaries ensures distinct polynomial splittings of the same
// integer never alias when valueSize rounds them to the same (k, n).
func computePolyKey(p *Poly, k uint, n int) uint64 {
	var b cacheKeyBuilder
	b.init(cacheKeyDomainPoly, uint64(k), n)
	var mu uint64
	if p.M > 0 {
		mu = uint64(p.M)
	}
	b.writeUint64(mu)
	b.writeUint64(uint64(len(p.A)))
	for _, a := range p.A {
		b.writeUint64(uint64(len(a)))
		b.writeNat(a)
	}
	return b.sum()
}

// Get retrieves a cached transform if available.
// Returns the PolValues and true if found, zero values and false otherwise.
// IMPORTANT: The returned PolValues references internal cache data and MUST NOT
// be modified. PolValues.Mul() and PolValues.Sqr() are safe as they create new
// result values without mutating the receiver.
func (tc *TransformCache) Get(data nat, k uint, n int) (PolValues, bool) {
	enabled, minBitLen := tc.cacheGate()
	if !enabled || int64(len(data))*int64(_W) < int64(minBitLen) {
		return PolValues{}, false
	}

	key := computeCacheKey(data, k, n)

	return tc.getByKey(key)
}

// getByKey retrieves a cached transform by precomputed key.
// The returned PolValues shares its backing data with the cache.
func (tc *TransformCache) getByKey(key uint64) (PolValues, bool) {
	tc.mu.RLock()
	elem, found := tc.entries[key]
	if !found {
		tc.mu.RUnlock()
		tc.misses.Add(1)
		tc.logPeriodicStats()
		return PolValues{}, false
	}

	// Snapshot immutable entry fields under RLock so the returned value
	// is consistent regardless of any concurrent eviction after RUnlock.
	entry := elem.Value.(*cacheEntry)
	pv := PolValues{
		K:      entry.k,
		N:      entry.n,
		Values: entry.values,
	}
	atFront := tc.lru.Front() == elem
	tc.mu.RUnlock()

	if !atFront {
		tc.mu.Lock()
		// Verify exact element identity in case key was evicted and
		// reinserted with a new list element between RUnlock and Lock (ANOM-15).
		if cur, stillPresent := tc.entries[key]; stillPresent && cur == elem {
			tc.lru.MoveToFront(elem)
		}
		tc.mu.Unlock()
	}

	tc.hits.Add(1)
	tc.logPeriodicStats()

	return pv, true
}

// logPeriodicStats logs cache statistics every cacheLogInterval accesses.
func (tc *TransformCache) logPeriodicStats() {
	count := tc.accesses.Add(1)
	if count%cacheLogInterval != 0 {
		return
	}
	hits := tc.hits.Load()
	misses := tc.misses.Load()
	total := hits + misses
	var hitRate float64
	if total > 0 {
		hitRate = float64(hits) / float64(total)
	}
	tc.mu.RLock()
	size := tc.lru.Len()
	tc.mu.RUnlock()
	tc.logger.Load().LogAttrs(context.Background(), slog.LevelDebug, "fft cache stats",
		slog.Uint64("hits", hits),
		slog.Uint64("misses", misses),
		slog.Float64("hit_rate", hitRate),
		slog.Int("size", size),
		slog.Uint64("evictions", tc.evictions.Load()),
	)
}

// Put stores a transform result in the cache.
func (tc *TransformCache) Put(data nat, pv PolValues) {
	enabled, minBitLen := tc.cacheGate()
	if !enabled || int64(len(data))*int64(_W) < int64(minBitLen) {
		return
	}

	key := computeCacheKey(data, pv.K, pv.N)

	tc.putByKey(key, pv)
}

// validateCacheEntryShape validates pv and returns its backing word count and
// byte size in int, guarding against malformed shapes ([A-05]) and 32-bit
// integer overflows (ANOM-15).
func validateCacheEntryShape(pv PolValues) (wordCount, entryBytes int, ok bool) {
	K := len(pv.Values)
	n := pv.N
	if n < 0 {
		return 0, 0, false
	}
	for _, v := range pv.Values {
		if len(v) != n+1 {
			return 0, 0, false
		}
	}
	n1 := int64(n) + 1
	if K > 0 && int64(K) > int64(math.MaxInt)/n1 {
		return 0, 0, false
	}
	wc64 := int64(K) * n1
	wordBytes := int64(_W / 8)
	if wc64 > int64(math.MaxInt)/wordBytes {
		return 0, 0, false
	}
	eb64 := wc64 * wordBytes
	return int(wc64), int(eb64), true
}

// canAcceptLocked reports whether an entry of entryBytes for key can be
// inserted under the current configuration and membership state. Caller must
// hold tc.mu.RLock() or tc.mu.Lock().
func (tc *TransformCache) canAcceptLocked(key uint64, entryBytes int) bool {
	if !tc.config.Enabled || tc.config.MaxEntries <= 0 {
		return false
	}
	if tc.config.MaxBytes > 0 && entryBytes > tc.config.MaxBytes {
		return false
	}
	_, found := tc.entries[key]
	return !found
}

// evictForInsertLocked evicts oldest entries until inserting entryBytes keeps
// both MaxEntries and MaxBytes bounds satisfied. Caller must hold tc.mu.Lock().
func (tc *TransformCache) evictForInsertLocked(entryBytes int) {
	for tc.lru.Len() > 0 &&
		(tc.lru.Len() >= tc.config.MaxEntries ||
			(tc.config.MaxBytes > 0 && int64(tc.currBytes)+int64(entryBytes) > int64(tc.config.MaxBytes))) {
		if !tc.evictOldestLocked() {
			break
		}
	}
}

// putByKey stores a transform result in the cache by precomputed key.
//
// Validation, backing allocation, and copying happen OUTSIDE tc.mu.Lock() so
// readers are never blocked during multi-megabyte copies (PERF-16).
// Concurrency contract (E1-R4): evicted entries' backing buffers are never
// recycled into new entries, preventing use-after-free aliasing.
func (tc *TransformCache) putByKey(key uint64, pv PolValues) {
	wordCount, entryBytes, ok := validateCacheEntryShape(pv)
	if !ok {
		return
	}

	tc.mu.RLock()
	accept := tc.canAcceptLocked(key, entryBytes)
	tc.mu.RUnlock()
	if !accept {
		return
	}

	// Allocate and copy backing storage outside the write lock (PERF-16).
	K := len(pv.Values)
	n := pv.N
	backing := make([]big.Word, wordCount)
	valuesCopy := make([]fermat, K)
	for i, v := range pv.Values {
		valuesCopy[i] = fermat(backing[i*(n+1) : (i+1)*(n+1)])
		copy(valuesCopy[i], v)
	}

	entry := &cacheEntry{
		key:     key,
		values:  valuesCopy,
		backing: backing,
		k:       pv.K,
		n:       pv.N,
	}

	tc.mu.Lock()
	defer tc.mu.Unlock()
	if !tc.canAcceptLocked(key, entryBytes) {
		return
	}

	tc.evictForInsertLocked(entryBytes)
	elem := tc.lru.PushFront(entry)
	tc.entries[key] = elem
	tc.currBytes += entryBytes
}

// Bytes returns the total backing memory currently held by the cache.
func (tc *TransformCache) Bytes() int {
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	return tc.currBytes
}

// CacheStats returns cache statistics.
type CacheStats struct {
	Hits      uint64
	Misses    uint64
	Evictions uint64
	Size      int
	HitRate   float64
}

// Stats returns current cache statistics.
func (tc *TransformCache) Stats() CacheStats {
	tc.mu.RLock()
	size := tc.lru.Len()
	tc.mu.RUnlock()

	hits := tc.hits.Load()
	misses := tc.misses.Load()
	total := hits + misses

	var hitRate float64
	if total > 0 {
		hitRate = float64(hits) / float64(total)
	}

	return CacheStats{
		Hits:      hits,
		Misses:    misses,
		Evictions: tc.evictions.Load(),
		Size:      size,
		HitRate:   hitRate,
	}
}

// Clear removes all entries from the cache and resets all counters.
func (tc *TransformCache) Clear() {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	tc.entries = make(map[uint64]*list.Element)
	tc.lru.Init()
	tc.currBytes = 0
	tc.hits.Store(0)
	tc.misses.Store(0)
	tc.evictions.Store(0)
	tc.accesses.Store(0)
}

// ─────────────────────────────────────────────────────────────────────────────
// Cached Transform Functions
// ─────────────────────────────────────────────────────────────────────────────

// polyBitLen estimates the total bit length of polynomial coefficients in
// int64 so 32-bit targets never wrap on large operands (ANOM-15).
func polyBitLen(p *Poly) int64 {
	var totalWords int64
	for _, a := range p.A {
		totalWords += int64(len(a))
	}
	if totalWords > math.MaxInt64/int64(_W) {
		return math.MaxInt64
	}
	return totalWords * int64(_W)
}

// TransformCached is like Transform but uses the global cache.
func (p *Poly) TransformCached(n int) (PolValues, error) {
	cache := GetTransformCache()

	enabled, minBitLen := cache.cacheGate()
	if !enabled || polyBitLen(p) < int64(minBitLen) {
		return p.Transform(n)
	}

	key := computePolyKey(p, p.K, n)
	if cached, found := cache.getByKey(key); found {
		return cached, nil
	}

	pv, err := p.Transform(n)
	if err != nil {
		return PolValues{}, err
	}

	cache.putByKey(key, pv)
	return pv, nil
}

// TransformCachedWithBump is like TransformWithBump but uses the global cache.
func (p *Poly) TransformCachedWithBump(n int, ba *BumpAllocator) (PolValues, error) {
	return p.TransformCachedWithBumpContext(context.Background(), n, ba)
}

// TransformCachedWithBumpContext is like TransformCachedWithBump but honors ctx
// cancellation before and during the underlying forward transform.
func (p *Poly) TransformCachedWithBumpContext(ctx context.Context, n int, ba *BumpAllocator) (PolValues, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return PolValues{}, err
		}
	}
	cache := GetTransformCache()

	enabled, minBitLen := cache.cacheGate()
	if !enabled || polyBitLen(p) < int64(minBitLen) {
		return p.TransformWithBumpContext(ctx, n, ba)
	}

	key := computePolyKey(p, p.K, n)
	if cached, found := cache.getByKey(key); found {
		return cached, nil
	}

	pv, err := p.TransformWithBumpContext(ctx, n, ba)
	if err != nil {
		return PolValues{}, err
	}

	cache.putByKey(key, pv)
	return pv, nil
}

// MulCached multiplies p and q using cached transforms when beneficial.
func (p *Poly) MulCached(q *Poly) (Poly, error) {
	n := valueSize(p.K, p.M, 2)

	pv, err := p.TransformCached(n)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	qv, err := q.TransformCached(n)
	if err != nil {
		return Poly{}, err
	}
	defer qv.Release()

	rv, err := pv.Mul(&qv)
	if err != nil {
		return Poly{}, err
	}
	// Release pv/qv immediately before InvTransform allocates output storage so
	// peak pool footprint drops by 2x PolValues (PERF-16). Deferred releases
	// remain idempotent guards for panic/error unwinding.
	pv.Release()
	qv.Release()
	defer rv.Release()

	r, err := rv.InvTransform()
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}

// MulCachedWithBump multiplies p and q using cached transforms and bump allocator.
func (p *Poly) MulCachedWithBump(q *Poly, ba *BumpAllocator) (Poly, error) {
	return p.MulCachedWithBumpContext(context.Background(), q, ba)
}

// MulCachedWithBumpContext multiplies p and q using cached transforms and bump
// allocator while honoring ctx cancellation across forward and inverse passes.
func (p *Poly) MulCachedWithBumpContext(ctx context.Context, q *Poly, ba *BumpAllocator) (Poly, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Poly{}, err
		}
	}
	n := valueSize(p.K, p.M, 2)

	pv, err := p.TransformCachedWithBumpContext(ctx, n, ba)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	qv, err := q.TransformCachedWithBumpContext(ctx, n, ba)
	if err != nil {
		return Poly{}, err
	}
	defer qv.Release()

	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Poly{}, ctxErr
		}
	}

	rv, err := pv.MulWithBump(&qv, ba)
	if err != nil {
		return Poly{}, err
	}
	pv.Release()
	qv.Release()
	defer rv.Release()

	r, err := rv.InvTransformWithBumpContext(ctx, ba)
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}

// SqrCached computes p*p using cached transform when beneficial.
func (p *Poly) SqrCached() (Poly, error) {
	n := valueSize(p.K, p.M, 2)

	pv, err := p.TransformCached(n)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	rv, err := pv.Sqr()
	if err != nil {
		return Poly{}, err
	}
	pv.Release()
	defer rv.Release()

	r, err := rv.InvTransform()
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}

// SqrCachedWithBump computes p*p using cached transform and bump allocator.
func (p *Poly) SqrCachedWithBump(ba *BumpAllocator) (Poly, error) {
	return p.SqrCachedWithBumpContext(context.Background(), ba)
}

// SqrCachedWithBumpContext computes p*p using cached transform and bump
// allocator while honoring ctx cancellation across forward and inverse passes.
func (p *Poly) SqrCachedWithBumpContext(ctx context.Context, ba *BumpAllocator) (Poly, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Poly{}, err
		}
	}
	n := valueSize(p.K, p.M, 2)

	pv, err := p.TransformCachedWithBumpContext(ctx, n, ba)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Poly{}, ctxErr
		}
	}

	rv, err := pv.SqrWithBump(ba)
	if err != nil {
		return Poly{}, err
	}
	pv.Release()
	defer rv.Release()

	r, err := rv.InvTransformWithBumpContext(ctx, ba)
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}
