package bigfft

import (
	"math/big"
	"sync"
	"testing"
)

// ─────────────────────────────────────────────────────────────────────────────
// TransformCache Unit Tests
// ─────────────────────────────────────────────────────────────────────────────

func TestNewTransformCache(t *testing.T) {
	t.Parallel()
	config := DefaultTransformCacheConfig()
	cache := NewTransformCache(config)

	if cache == nil {
		t.Fatal("NewTransformCache returned nil")
	}
	if cache.config.MaxEntries != 256 {
		t.Errorf("expected MaxEntries=256, got %d", cache.config.MaxEntries)
	}
	if cache.config.MinBitLen != 100000 {
		t.Errorf("expected MinBitLen=100000, got %d", cache.config.MinBitLen)
	}
	if !cache.config.Enabled {
		t.Error("expected Enabled=true")
	}
}

func TestGetTransformCache(t *testing.T) {
	cache1 := GetTransformCache()
	cache2 := GetTransformCache()

	if cache1 != cache2 {
		t.Error("GetTransformCache should return the same instance")
	}
}

func TestSetTransformCacheConfig(t *testing.T) {
	// Not parallel: mutates the global transform-cache singleton and restores
	// its prior configuration via t.Cleanup (ANOM-15).
	orig := GetTransformCache().Config()
	t.Cleanup(func() {
		SetTransformCacheConfig(orig)
		GetTransformCache().Clear()
	})
	t.Run("Set config with enabled cache", func(t *testing.T) {
		config := TransformCacheConfig{
			MaxEntries: 64,
			MinBitLen:  50000,
			Enabled:    true,
		}

		SetTransformCacheConfig(config)

		cache := GetTransformCache()
		cache.mu.Lock()
		defer cache.mu.Unlock()

		if cache.config.MaxEntries != config.MaxEntries {
			t.Errorf("Expected MaxEntries=%d, got %d", config.MaxEntries, cache.config.MaxEntries)
		}
		if cache.config.MinBitLen != config.MinBitLen {
			t.Errorf("Expected MinBitLen=%d, got %d", config.MinBitLen, cache.config.MinBitLen)
		}
		if cache.config.Enabled != config.Enabled {
			t.Errorf("Expected Enabled=%v, got %v", config.Enabled, cache.config.Enabled)
		}
	})

	t.Run("Set config with disabled cache clears entries", func(t *testing.T) {
		// First enable and add some entries using Put
		// Note: MinBitLen must be lower than testData size for Put to accept the entry
		// testData has 2000 words = 2000 * 64 bits = 128000 bits on 64-bit systems
		config1 := TransformCacheConfig{
			MaxEntries: 64,
			MinBitLen:  1000, // Low threshold to ensure our test data is accepted
			Enabled:    true,
		}
		SetTransformCacheConfig(config1)

		cache := GetTransformCache()
		// Add a real entry using Put
		// Need enough words to exceed MinBitLen (1000 bits = ~16 words on 64-bit)
		testData := make(nat, 2000) // 2000 words = 128000 bits on 64-bit
		testData[0] = big.Word(123)
		// N must match the coefficient length minus one: putByKey's A-05
		// shape guard silently rejects entries whose coefficients are not
		// exactly N+1 words. With the historical N=10 / 101-word mismatch
		// the Put was always dropped and this test only passed through
		// cache pollution from parallel neighbors.
		mockValues := PolValues{
			K:      16,
			N:      100,
			Values: make([]fermat, 16),
		}
		for i := range mockValues.Values {
			mockValues.Values[i] = make(fermat, 101) // exactly N+1 words
		}
		cache.Put(testData, mockValues)

		cache.mu.Lock()
		entryCount := len(cache.entries)
		cache.mu.Unlock()

		if entryCount == 0 {
			t.Error("Expected at least one entry before disabling")
		}

		// Now disable
		config2 := TransformCacheConfig{
			MaxEntries: 64,
			MinBitLen:  50000,
			Enabled:    false,
		}
		SetTransformCacheConfig(config2)

		cache.mu.Lock()
		entryCountAfter := len(cache.entries)
		bytesAfter := cache.currBytes
		cache.mu.Unlock()

		if entryCountAfter != 0 {
			t.Errorf("Expected cache to be cleared when disabled, got %d entries", entryCountAfter)
		}
		if bytesAfter != 0 {
			t.Errorf("Expected currBytes == 0 when disabled, got %d", bytesAfter)
		}
	})

	t.Run("Shrinking MaxEntries or MaxBytes evicts excess entries immediately", func(t *testing.T) {
		SetTransformCacheConfig(TransformCacheConfig{
			MaxEntries: 10,
			MinBitLen:  0,
			MaxBytes:   0,
			Enabled:    true,
		})
		cache := GetTransformCache()
		cache.Clear()

		makePV := func(v big.Word) PolValues {
			vals := make([]fermat, 4)
			for i := range vals {
				vals[i] = fermat{v, big.Word(i), 0}
			}
			return PolValues{K: 2, N: 2, Values: vals}
		}
		for i := 1; i <= 5; i++ {
			cache.putByKey(uint64(i), makePV(big.Word(i)))
		}
		if got := cache.Stats().Size; got != 5 {
			t.Fatalf("precondition: cache size = %d, want 5", got)
		}

		// Shrink MaxEntries to 2.
		SetTransformCacheConfig(TransformCacheConfig{
			MaxEntries: 2,
			MinBitLen:  0,
			MaxBytes:   0,
			Enabled:    true,
		})
		if got := cache.Stats().Size; got != 2 {
			t.Fatalf("after shrinking MaxEntries to 2: size = %d, want 2", got)
		}

		// Shrink MaxBytes to fit at most 1 entry (each entry = 4*3 words).
		oneEntryBytes := 4 * 3 * (_W / 8)
		SetTransformCacheConfig(TransformCacheConfig{
			MaxEntries: 2,
			MinBitLen:  0,
			MaxBytes:   oneEntryBytes,
			Enabled:    true,
		})
		if got := cache.Stats().Size; got != 1 || cache.Bytes() != oneEntryBytes {
			t.Fatalf("after shrinking MaxBytes to 1 entry: size=%d bytes=%d, want 1 and %d",
				got, cache.Bytes(), oneEntryBytes)
		}

		// MaxEntries <= 0 clears entries and rejects subsequent inserts.
		SetTransformCacheConfig(TransformCacheConfig{
			MaxEntries: 0,
			MinBitLen:  0,
			MaxBytes:   0,
			Enabled:    true,
		})
		cache.putByKey(99, makePV(99))
		if got := cache.Stats().Size; got != 0 || cache.Bytes() != 0 {
			t.Fatalf("MaxEntries=0 must keep cache empty, got size=%d bytes=%d", got, cache.Bytes())
		}
	})
}

func TestTransformCachePutAndGet(t *testing.T) {
	t.Parallel()
	// Create a cache with low threshold for testing
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  64, // Low threshold for testing
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	// Create test data
	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	// Create mock PolValues. Shape contract [A-05]: each coefficient must
	// be exactly N+1 words, otherwise putByKey drops the entry.
	mockValues := PolValues{
		K:      4,
		N:      2,
		Values: []fermat{{1, 2, 3}, {4, 5, 6}},
	}

	// Put into cache
	cache.Put(testData, mockValues)

	// Get from cache
	result, found := cache.Get(testData, 4, 2)
	if !found {
		t.Fatal("expected to find cached value")
	}

	if result.K != mockValues.K {
		t.Errorf("expected K=%d, got %d", mockValues.K, result.K)
	}
	if result.N != mockValues.N {
		t.Errorf("expected N=%d, got %d", mockValues.N, result.N)
	}
	if len(result.Values) != len(mockValues.Values) {
		t.Errorf("expected %d values, got %d", len(mockValues.Values), len(result.Values))
	}
}

func TestTransformCacheMiss(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	// Try to get without putting first
	_, found := cache.Get(testData, 4, 100)
	if found {
		t.Error("expected cache miss for non-existent key")
	}
}

func TestTransformCacheEviction(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 3, // Small for testing eviction
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	// Add more entries than MaxEntries
	for i := 0; i < 5; i++ {
		testData := make(nat, 10)
		testData[0] = big.Word(i) // Different data for each entry

		mockValues := PolValues{
			K:      4,
			N:      2,
			Values: []fermat{{big.Word(i), 0, 0}},
		}
		cache.Put(testData, mockValues)
	}

	stats := cache.Stats()
	if stats.Size > config.MaxEntries {
		t.Errorf("cache size %d exceeds MaxEntries %d", stats.Size, config.MaxEntries)
	}
	if stats.Evictions == 0 {
		t.Error("expected evictions to occur")
	}
}

// TestTransformCacheEvictionBackingNotRecycled pins the Audit-PRD E1-R4
// contract: putByKey NEVER salvages an evicted entry's backing buffer (a
// prior [R1.5] recycle optimisation opened a use-after-free window for
// callers still holding a PolValues returned by a previous Get()). The
// test asserts the invariant directly (evicted backing aliased by no live
// entry) and keeps a steady-state allocation upper bound on the put path.
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestTransformCacheEvictionBackingNotRecycled(t *testing.T) {
	const maxEntries = 4
	config := TransformCacheConfig{
		MaxEntries: maxEntries,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	// All entries share the same shape (K=8 coefficients of length n+1=33).
	// The backing buffer is K*(n+1) = 264 big.Words = 2112 bytes on 64-bit.
	const K, N = 8, 32

	makeValues := func(seed int) PolValues {
		vals := make([]fermat, K)
		for i := range vals {
			vals[i] = make(fermat, N+1)
			vals[i][0] = big.Word(seed*K + i)
		}
		return PolValues{K: 4, N: N, Values: vals}
	}

	// Pre-fill the cache to exactly MaxEntries with distinct keys.
	for i := 0; i < maxEntries; i++ {
		data := make(nat, 10)
		data[0] = big.Word(0xA000 + i)
		cache.Put(data, makeValues(i))
	}
	if got := cache.Stats().Size; got != maxEntries {
		t.Fatalf("pre-fill: expected size=%d, got %d", maxEntries, got)
	}

	// Counter so each AllocsPerRun iteration uses a fresh key (otherwise
	// putByKey short-circuits on the duplicate-key check and skips the
	// allocation path under test).
	counter := 0
	avg := testing.AllocsPerRun(50, func() {
		counter++
		data := make(nat, 10)
		data[0] = big.Word(0xB000 + counter)
		cache.Put(data, makeValues(counter))
	})

	// Allocations attributable to Put at steady state (cache full, all inserts
	// trigger eviction):
	//   1) the data slice we build outside cache.Put (counted by AllocsPerRun)
	//   2) PolValues.Values slice + each fermat backing (counted; built outside
	//      cache.Put as test fixture)
	//   3) cache-internal: cacheEntry struct, valuesCopy []fermat header, list
	//      element, and the fresh K*(n+1) big.Word backing mandated by E1-R4
	//      (evicted backings are never salvaged).
	//
	// Test fixture allocs (data + PolValues.Values + K fermats) = 1 + 1 + K = 10.
	// Cache-internal allocs ~= 4. Conservative ceiling: 16 allocs — an upper
	// bound on put-path cost, not a recycling probe (the E1-R4 invariant is
	// pinned directly below).
	const allocCeiling = 16.0
	if avg > allocCeiling {
		t.Errorf("Put at steady state: avg allocs/op = %.1f, want <= %.1f", avg, allocCeiling)
	}

	// E1-R4 pinning: the LRU-tail backing about to be evicted must NOT be
	// salvaged into the next entry — a caller still iterating over a
	// PolValues from a previous Get() would otherwise observe its words
	// being overwritten. Capture the doomed backing's address, insert one
	// more same-shape entry, then assert no live entry aliases it.
	cache.mu.Lock()
	oldest := cache.lru.Back()
	if oldest == nil {
		cache.mu.Unlock()
		t.Fatal("expected a full cache with an LRU tail")
	}
	evictedPtr := &oldest.Value.(*cacheEntry).backing[0]
	cache.mu.Unlock()

	probe := make(nat, 10)
	probe[0] = big.Word(0xC0DE)
	cache.Put(probe, makeValues(0xC0DE))

	cache.mu.Lock()
	for _, elem := range cache.entries {
		e := elem.Value.(*cacheEntry)
		if len(e.backing) > 0 && &e.backing[0] == evictedPtr {
			cache.mu.Unlock()
			t.Fatal("evicted backing recycled into a live entry (E1-R4 regression)")
		}
		if got := cap(e.backing); got != K*(N+1) {
			cache.mu.Unlock()
			t.Fatalf("expected backing cap = %d, got %d", K*(N+1), got)
		}
	}
	cache.mu.Unlock()

	// Sanity: evictions actually occurred.
	if ev := cache.Stats().Evictions; ev == 0 {
		t.Error("expected evictions during steady-state inserts")
	}
}

// TestTransformCacheEvictionAllocsFreshAllocWhenTooSmall verifies that a Put
// whose shape differs from the evicted entry gets a correctly-sized fresh
// backing (putByKey always allocates fresh — E1-R4; the cap must reflect the
// new entry's own K*(n+1), never an evicted buffer's).
func TestTransformCacheEvictionAllocsFreshAllocWhenTooSmall(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 2,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	// Fill with small entries.
	for i := 0; i < 2; i++ {
		data := make(nat, 10)
		data[0] = big.Word(i)
		small := PolValues{
			K: 4, N: 4,
			Values: []fermat{make(fermat, 5), make(fermat, 5)},
		}
		cache.Put(data, small)
	}

	// Insert a much larger entry — cannot reuse the small backings.
	bigData := make(nat, 10)
	bigData[0] = big.Word(0xDEAD)
	const bigK, bigN = 16, 64
	bigVals := make([]fermat, bigK)
	for i := range bigVals {
		bigVals[i] = make(fermat, bigN+1)
	}
	cache.Put(bigData, PolValues{K: 8, N: bigN, Values: bigVals})

	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, elem := range cache.entries {
		e := elem.Value.(*cacheEntry)
		if e.n == bigN {
			if cap(e.backing) < bigK*(bigN+1) {
				t.Errorf("large entry backing cap %d < required %d",
					cap(e.backing), bigK*(bigN+1))
			}
			return
		}
	}
	t.Fatal("large entry not found in cache")
}

func TestTransformCacheDisabled(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  64,
		Enabled:    false, // Disabled
	}
	cache := NewTransformCache(config)

	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      100,
		Values: []fermat{{1, 2, 3}},
	}

	// Put should be a no-op when disabled
	cache.Put(testData, mockValues)

	// Get should return false when disabled
	_, found := cache.Get(testData, 4, 100)
	if found {
		t.Error("expected cache miss when cache is disabled")
	}
}

func TestTransformCacheBelowThreshold(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  10000, // High threshold
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	// Small data that's below threshold
	testData := make(nat, 10) // 640 bits on 64-bit system
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      100,
		Values: []fermat{{1, 2, 3}},
	}

	// Put should be a no-op for data below threshold
	cache.Put(testData, mockValues)

	// Get should return false for data below threshold
	_, found := cache.Get(testData, 4, 100)
	if found {
		t.Error("expected cache miss for data below MinBitLen threshold")
	}
}

func TestTransformCacheStats(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      2,
		Values: []fermat{{1, 2, 3}},
	}

	// Initial stats
	stats := cache.Stats()
	if stats.Hits != 0 || stats.Misses != 0 {
		t.Error("expected zero hits and misses initially")
	}

	// Miss
	cache.Get(testData, 4, 2)
	stats = cache.Stats()
	if stats.Misses != 1 {
		t.Errorf("expected 1 miss, got %d", stats.Misses)
	}

	// Put and hit
	cache.Put(testData, mockValues)
	cache.Get(testData, 4, 2)
	stats = cache.Stats()
	if stats.Hits != 1 {
		t.Errorf("expected 1 hit, got %d", stats.Hits)
	}
}

func TestTransformCacheClear(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 10,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      2,
		Values: []fermat{{1, 2, 3}},
	}

	cache.Put(testData, mockValues)
	cache.Get(testData, 4, 2)

	// Clear the cache
	cache.Clear()

	stats := cache.Stats()
	if stats.Size != 0 {
		t.Errorf("expected size=0 after Clear, got %d", stats.Size)
	}
	if stats.Hits != 0 || stats.Misses != 0 || stats.Evictions != 0 {
		t.Error("expected all stats to be zero after Clear")
	}

	// Verify entry is gone
	_, found := cache.Get(testData, 4, 2)
	if found {
		t.Error("expected cache miss after Clear")
	}
}

func TestTransformCacheConcurrency(t *testing.T) {
	t.Parallel()
	config := TransformCacheConfig{
		MaxEntries: 100,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	const numGoroutines = 10
	const numOperations = 100

	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	for g := 0; g < numGoroutines; g++ {
		go func(goroutineID int) {
			defer wg.Done()

			for i := 0; i < numOperations; i++ {
				testData := make(nat, 10)
				testData[0] = big.Word(goroutineID)
				testData[1] = big.Word(i % 10) // Some overlap

				mockValues := PolValues{
					K:      4,
					N:      1,
					Values: []fermat{{big.Word(goroutineID), big.Word(i)}},
				}

				// Mix of puts and gets
				if i%2 == 0 {
					cache.Put(testData, mockValues)
				} else {
					cache.Get(testData, 4, 1)
				}
			}
		}(g)
	}

	wg.Wait()

	// Just verify no panics occurred and stats are accessible
	stats := cache.Stats()
	t.Logf("Concurrency test stats: hits=%d, misses=%d, size=%d",
		stats.Hits, stats.Misses, stats.Size)
}

func TestComputeKeyConsistency(t *testing.T) {
	t.Parallel()
	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	key1 := computeCacheKey(testData, 4, 100)
	key2 := computeCacheKey(testData, 4, 100)

	if key1 != key2 {
		t.Error("computeCacheKey should return consistent results for same input")
	}
}

func TestComputeKeyDifferentParams(t *testing.T) {
	t.Parallel()
	testData := make(nat, 10)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	key1 := computeCacheKey(testData, 4, 100)
	key2 := computeCacheKey(testData, 5, 100) // Different k
	key3 := computeCacheKey(testData, 4, 200) // Different n

	if key1 == key2 {
		t.Error("different k values should produce different keys")
	}
	if key1 == key3 {
		t.Error("different n values should produce different keys")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Integration Tests
// ─────────────────────────────────────────────────────────────────────────────

// Not parallel: exercises the package-global transform cache.
func TestCachedTransformIntegration(t *testing.T) {
	// Verify that cached transforms produce correct results
	x := new(big.Int).SetInt64(12345678901234567)
	y := new(big.Int).SetInt64(98765432109876543)

	// First multiplication (populates cache if applicable)
	result1, err := Mul(x, y)
	if err != nil {
		t.Fatalf("first Mul failed: %v", err)
	}

	// Second multiplication (may use cache)
	result2, err := Mul(x, y)
	if err != nil {
		t.Fatalf("second Mul failed: %v", err)
	}

	if result1.Cmp(result2) != 0 {
		t.Error("cached and non-cached results should be equal")
	}

	// Verify against big.Int.Mul
	expected := new(big.Int).Mul(x, y)
	if result1.Cmp(expected) != 0 {
		t.Errorf("result mismatch: got %s, expected %s", result1, expected)
	}
}

func TestCachedSquareIntegration(t *testing.T) {
	x := new(big.Int).SetInt64(12345678901234567)

	// First squaring
	result1, err := Sqr(x)
	if err != nil {
		t.Fatalf("first Sqr failed: %v", err)
	}

	// Second squaring (may use cache)
	result2, err := Sqr(x)
	if err != nil {
		t.Fatalf("second Sqr failed: %v", err)
	}

	if result1.Cmp(result2) != 0 {
		t.Error("cached and non-cached results should be equal")
	}

	// Verify against big.Int.Mul
	expected := new(big.Int).Mul(x, x)
	if result1.Cmp(expected) != 0 {
		t.Errorf("result mismatch: got %s, expected %s", result1, expected)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Benchmarks
// ─────────────────────────────────────────────────────────────────────────────

func BenchmarkCacheHit(b *testing.B) {
	b.ReportAllocs()
	config := TransformCacheConfig{
		MaxEntries: 100,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 100)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      100,
		Values: make([]fermat, 16),
	}
	for i := range mockValues.Values {
		mockValues.Values[i] = make(fermat, 101)
	}

	cache.Put(testData, mockValues)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cache.Get(testData, 4, 100)
	}
}

// BenchmarkCacheHitParallel measures the contention of cache hits under
// concurrent load. This is the hot-path scenario targeted by R3.9: with a
// single hot key, every goroutine races on the same elem and would, under
// the old implementation, contend on the exclusive Lock used for
// MoveToFront. The R3.9 fast path detects "already at front" under RLock
// and skips the exclusive Lock entirely, dramatically reducing contention.
func BenchmarkCacheHitParallel(b *testing.B) {
	b.ReportAllocs()
	config := TransformCacheConfig{
		MaxEntries: 100,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 100)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	mockValues := PolValues{
		K:      4,
		N:      100,
		Values: make([]fermat, 16),
	}
	for i := range mockValues.Values {
		mockValues.Values[i] = make(fermat, 101)
	}

	cache.Put(testData, mockValues)

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			cache.Get(testData, 4, 100)
		}
	})
}

// BenchmarkTransformCache exposes the suite of micro-benchmarks for the
// transform cache hot path under a single canonical name (used by R3.9
// validation). It runs the parallel hit benchmark — the scenario where
// the optimization matters most.
func BenchmarkTransformCache(b *testing.B) {
	b.Run("HitParallel", BenchmarkCacheHitParallel)
	b.Run("Hit", BenchmarkCacheHit)
}

func BenchmarkCacheMiss(b *testing.B) {
	b.ReportAllocs()
	config := TransformCacheConfig{
		MaxEntries: 100,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	testData := make(nat, 100)
	for i := range testData {
		testData[i] = big.Word(i + 1)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cache.Get(testData, 4, 100)
	}
}

func BenchmarkCachePut(b *testing.B) {
	b.ReportAllocs()
	config := TransformCacheConfig{
		MaxEntries: 1000,
		MinBitLen:  64,
		Enabled:    true,
	}
	cache := NewTransformCache(config)

	mockValues := PolValues{
		K:      4,
		N:      100,
		Values: make([]fermat, 16),
	}
	for i := range mockValues.Values {
		mockValues.Values[i] = make(fermat, 101)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testData := make(nat, 100)
		testData[0] = big.Word(i)
		cache.Put(testData, mockValues)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Hash domain separation, chunk-boundary & regression tests (PERF-04, ANOM-08)
//
// computeCacheKey (domain 0) and computePolyKey (domain 1) stream through
// cacheKeyBuilder with explicit domain tags, p.M, and per-chunk length
// delimiters so flat nat keys, distinct chunk widths m1 != m2 sharing (k, n),
// and jagged polynomials with identical word streams never collide.
// ─────────────────────────────────────────────────────────────────────────────

func flattenPoly(p *Poly) nat {
	total := 0
	for _, a := range p.A {
		total += len(a)
	}
	flat := make(nat, 0, total)
	for _, a := range p.A {
		flat = append(flat, a...)
	}
	return flat
}

func TestComputeKeyDomainSeparationAndChunkBoundaries(t *testing.T) {
	t.Parallel()

	makePoly := func(m int, coeffs [][]big.Word) *Poly {
		p := &Poly{M: m, A: make([]nat, len(coeffs))}
		for i, c := range coeffs {
			p.A[i] = nat(c)
		}
		return p
	}

	// (a) Domain separation: computeCacheKey(flatten(p)) != computePolyKey(p)
	// even when both observe the exact same underlying word sequence.
	t.Run("domain separation between flat nat and Poly", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			poly *Poly
			k    uint
			n    int
		}{
			{"empty_poly", makePoly(0, nil), 0, 0},
			{"single_empty_coeff", makePoly(1, [][]big.Word{{}}), 1, 1},
			{"single_zero", makePoly(1, [][]big.Word{{0}}), 1, 1},
			{"uniform_small", makePoly(3, [][]big.Word{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}}), 3, 27},
			{"jagged", makePoly(4, [][]big.Word{{0xdeadbeef}, {}, {1, 2, 3, 4}, {^big.Word(0)}}), 5, 200},
			{"large_polyFromNat", func() *Poly {
				data := make(nat, 4096)
				for i := range data {
					data[i] = big.Word(uint64(i)*0x9E3779B97F4A7C15 + 1)
				}
				p := polyFromNat(data, 8, 16)
				return &p
			}(), 8, 36},
		}
		for _, tc := range cases {
			flat := flattenPoly(tc.poly)
			keyFlat := computeCacheKey(flat, tc.k, tc.n)
			keyPoly := computePolyKey(tc.poly, tc.k, tc.n)
			if keyFlat == keyPoly {
				t.Errorf("%s: domain collision between computeCacheKey and computePolyKey (%#x)", tc.name, keyFlat)
			}
			// Stability: repeated calls produce identical keys.
			if got := computePolyKey(tc.poly, tc.k, tc.n); got != keyPoly {
				t.Errorf("%s: computePolyKey not deterministic: %#x != %#x", tc.name, got, keyPoly)
			}
			if got := computeCacheKey(flat, tc.k, tc.n); got != keyFlat {
				t.Errorf("%s: computeCacheKey not deterministic: %#x != %#x", tc.name, got, keyFlat)
			}
		}
	})

	// (b) Distinct keys when m1 != m2 at identical (k, n) for the same integer x:
	// pins the exact (k=10, m=22/23, n=48) and (k=12, m=43/45, n=96) collision pairs.
	t.Run("distinct keys for m1 != m2 at same (k, n)", func(t *testing.T) {
		t.Parallel()
		pairs := []struct {
			k      uint
			m1, m2 int
			n      int
			words  int
		}{
			{k: 10, m1: 22, m2: 23, n: 48, words: 11_264},
			{k: 12, m1: 43, m2: 45, n: 96, words: 90_000},
		}
		for _, pair := range pairs {
			if _W == 64 {
				if v1 := valueSize(pair.k, pair.m1, 2); v1 != pair.n {
					t.Fatalf("precondition: valueSize(%d,%d,2)=%d, want %d", pair.k, pair.m1, v1, pair.n)
				}
				if v2 := valueSize(pair.k, pair.m2, 2); v2 != pair.n {
					t.Fatalf("precondition: valueSize(%d,%d,2)=%d, want %d", pair.k, pair.m2, v2, pair.n)
				}
			}
			x := makeBigInt(77+pair.m1, pair.words)
			p1 := PolyFromInt(x, pair.k, pair.m1)
			p2 := PolyFromInt(x, pair.k, pair.m2)
			k1 := computePolyKey(&p1, pair.k, pair.n)
			k2 := computePolyKey(&p2, pair.k, pair.n)
			if k1 == k2 {
				t.Errorf("key collision for same x at (k=%d, n=%d) with m1=%d vs m2=%d: %#x",
					pair.k, pair.n, pair.m1, pair.m2, k1)
			}
		}
	})

	// (c) Distinct keys for jagged polynomials with identical flattenPoly output.
	t.Run("distinct keys for jagged polys with identical flattening", func(t *testing.T) {
		t.Parallel()
		p1 := makePoly(0, [][]big.Word{{1, 2}, {3, 4}})
		p2 := makePoly(0, [][]big.Word{{1}, {2, 3, 4}})
		p3 := makePoly(0, [][]big.Word{{1, 2}, {}, {3, 4}})
		p4 := makePoly(0, [][]big.Word{{1, 2, 3, 4}})

		flat1 := flattenPoly(p1)
		for idx, p := range []*Poly{p2, p3, p4} {
			f := flattenPoly(p)
			if len(f) != len(flat1) {
				t.Fatalf("precondition: jagged poly %d flatten len mismatch", idx)
			}
			for j := range flat1 {
				if f[j] != flat1[j] {
					t.Fatalf("precondition: jagged poly %d flatten word %d mismatch", idx, j)
				}
			}
		}

		keys := []uint64{
			computePolyKey(p1, 4, 16),
			computePolyKey(p2, 4, 16),
			computePolyKey(p3, 4, 16),
			computePolyKey(p4, 4, 16),
		}
		for i := 0; i < len(keys); i++ {
			for j := i + 1; j < len(keys); j++ {
				if keys[i] == keys[j] {
					t.Errorf("jagged poly %d and %d collided on key %#x", i, j, keys[i])
				}
			}
		}
	})
}

// TestTransformCacheMixedMParity verifies that TransformCached,
// TransformCachedWithBump, Mul, and Sqr never suffer cross-M cache corruption
// when the same integer x is transformed under two distinct chunk widths
// m1 != m2 sharing the exact same (k, n).
//
// Not parallel: configures and inspects the global TransformCache.
func TestTransformCacheMixedMParity(t *testing.T) {
	cache := GetTransformCache()
	origCfg := cache.Config()
	t.Cleanup(func() {
		SetTransformCacheConfig(origCfg)
		cache.Clear()
	})
	SetTransformCacheConfig(TransformCacheConfig{
		MaxEntries: 128,
		MinBitLen:  0,
		MaxBytes:   0,
		Enabled:    true,
	})
	cache.Clear()

	// Part 1: Direct TransformCached & TransformCachedWithBump on (k=10, m=22 vs 23).
	const (
		k  uint = 10
		m1 int  = 22
		m2 int  = 23
	)
	n1 := valueSize(k, m1, 2)
	n2 := valueSize(k, m2, 2)
	x := makeBigInt(314, 11_264) // 2*11264 = 22528 words -> k=10, m_sqr=23 on 64-bit
	y := makeBigInt(271, 10_240) // 11264+10240 = 21504 words -> k=10, m_mul=22 on 64-bit

	p1 := PolyFromInt(x, k, m1)
	p2 := PolyFromInt(x, k, m2)
	ba := AcquireBumpAllocator(EstimateTransformBumpCapacity(2 * len(x.Bits())))
	defer ReleaseBumpAllocator(ba)

	// Populate cache with m1, then transform the exact same x with m2.
	pv1Cached, err := p1.TransformCachedWithBump(n1, ba)
	if err != nil {
		t.Fatalf("p1.TransformCachedWithBump failed: %v", err)
	}
	defer pv1Cached.Release()

	pv2Cached, err := p2.TransformCachedWithBump(n2, ba)
	if err != nil {
		t.Fatalf("p2.TransformCachedWithBump failed: %v", err)
	}
	defer pv2Cached.Release()

	pv1Ref, err := p1.Transform(n1)
	if err != nil {
		t.Fatalf("p1.Transform failed: %v", err)
	}
	defer pv1Ref.Release()
	pv2Ref, err := p2.Transform(n2)
	if err != nil {
		t.Fatalf("p2.Transform failed: %v", err)
	}
	defer pv2Ref.Release()

	assertSamePolValues(t, &pv1Cached, &pv1Ref)
	assertSamePolValues(t, &pv2Cached, &pv2Ref)

	// Also exercise non-bump TransformCached on the cached entries.
	pv2Hit, err := p2.TransformCached(n2)
	if err != nil {
		t.Fatalf("p2.TransformCached failed: %v", err)
	}
	defer pv2Hit.Release()
	assertSamePolValues(t, &pv2Hit, &pv2Ref)

	// Part 2: End-to-end Mul(x, y) followed by Sqr(x) through the global cache
	// (reproduces the exact k=10, n=48, m_mul=22 vs m_sqr=23 collision on 64-bit).
	cache.Clear()
	gotMul, err := Mul(x, y)
	if err != nil {
		t.Fatalf("Mul(x, y) failed: %v", err)
	}
	wantMul := new(big.Int).Mul(x, y)
	if gotMul.Cmp(wantMul) != 0 {
		t.Fatalf("Mul(x, y) mismatch: got bitlen=%d, want %d", gotMul.BitLen(), wantMul.BitLen())
	}

	gotSqr, err := Sqr(x)
	if err != nil {
		t.Fatalf("Sqr(x) failed: %v", err)
	}
	wantSqr := new(big.Int).Mul(x, x)
	if gotSqr.Cmp(wantSqr) != 0 {
		t.Fatalf("Sqr(x) corrupted after cached Mul(x, y): got bitlen=%d, want %d", gotSqr.BitLen(), wantSqr.BitLen())
	}
}

func BenchmarkComputeCacheKey(b *testing.B) {
	data := make(nat, 108_476) // F(10M) word count
	for i := range data {
		data[i] = big.Word(uint64(i)*0x9E3779B97F4A7C15 + 1)
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for i := 0; i < b.N; i++ {
		sink ^= computeCacheKey(data, 12, 112)
	}
	_ = sink
}

func BenchmarkComputePolyKey(b *testing.B) {
	data := make(nat, 108_476)
	for i := range data {
		data[i] = big.Word(uint64(i)*0x9E3779B97F4A7C15 + 1)
	}
	p := polyFromNat(data, 12, 27)
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for i := 0; i < b.N; i++ {
		sink ^= computePolyKey(&p, 12, 112)
	}
	_ = sink
}

// TestTransformCacheMaxBytes pins audit M-08: MaxEntries alone is not a memory
// bound, because an entry holds K*(n+1) words and therefore grows with the
// Fibonacci index while the entry count stays fixed. Nothing frees the cache
// between calculations in a long-lived process.
func TestTransformCacheMaxBytes(t *testing.T) {
	t.Parallel()

	const (
		n             = 3 // 4 words per coefficient value
		k        uint = 2 // K = 4 values per entry
		perEntry      = (1 << k) * (n + 1) * (_W / 8)
	)

	newEntry := func(seed big.Word) PolValues {
		values := make([]fermat, 1<<k)
		for i := range values {
			v := make(fermat, n+1)
			v[0] = seed + big.Word(i)
			values[i] = v
		}
		return PolValues{K: k, N: n, Values: values}
	}

	t.Run("evicts to stay within the byte budget", func(t *testing.T) {
		t.Parallel()
		// Room for exactly two entries; MaxEntries is deliberately far higher
		// so the byte bound is the only thing that can stop the growth.
		tc := NewTransformCache(TransformCacheConfig{
			MaxEntries: 1000,
			MinBitLen:  0,
			MaxBytes:   2 * perEntry,
			Enabled:    true,
		})

		for i := 0; i < 20; i++ {
			tc.putByKey(uint64(i), newEntry(big.Word(i*100+1)))
			if got := tc.Bytes(); got > 2*perEntry {
				t.Fatalf("after %d puts: cache holds %d bytes, budget is %d", i+1, got, 2*perEntry)
			}
		}
		if got := tc.Stats().Size; got != 2 {
			t.Errorf("Size = %d, want 2 (the byte budget, not MaxEntries=1000)", got)
		}
		if tc.Stats().Evictions == 0 {
			t.Error("expected the byte bound to have evicted something")
		}
	})

	t.Run("rejects an entry larger than the whole budget", func(t *testing.T) {
		t.Parallel()
		tc := NewTransformCache(TransformCacheConfig{
			MaxEntries: 1000,
			MinBitLen:  0,
			MaxBytes:   perEntry / 2,
			Enabled:    true,
		})

		tc.putByKey(1, newEntry(7))

		if got := tc.Stats().Size; got != 0 {
			t.Errorf("Size = %d, want 0: an entry that cannot fit must be dropped, not stored", got)
		}
		if got := tc.Bytes(); got != 0 {
			t.Errorf("Bytes = %d, want 0", got)
		}
	})

	t.Run("zero MaxBytes keeps the historical unbounded behavior", func(t *testing.T) {
		t.Parallel()
		tc := NewTransformCache(TransformCacheConfig{
			MaxEntries: 1000,
			MinBitLen:  0,
			MaxBytes:   0,
			Enabled:    true,
		})

		for i := 0; i < 20; i++ {
			tc.putByKey(uint64(i), newEntry(big.Word(i*100+1)))
		}
		if got := tc.Stats().Size; got != 20 {
			t.Errorf("Size = %d, want 20: MaxBytes=0 must not bound anything", got)
		}
	})

	t.Run("Clear resets the byte counter", func(t *testing.T) {
		t.Parallel()
		tc := NewTransformCache(TransformCacheConfig{MaxEntries: 10, MinBitLen: 0, Enabled: true})
		tc.putByKey(1, newEntry(3))
		if tc.Bytes() == 0 {
			t.Fatal("precondition: the entry should have been stored")
		}
		tc.Clear()
		if got := tc.Bytes(); got != 0 {
			t.Errorf("Bytes after Clear = %d, want 0", got)
		}
	})
}
