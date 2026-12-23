package fibonacci

import (
	"math"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// TestConfigureFFTCacheDefault verifies that configureFFTCache applies dynamic
// defaults and bounded MaxBytes when options are not specified (ANOM-06).
// Not parallel: mutates the process-global TransformCache configuration.
func TestConfigureFFTCacheDefault(t *testing.T) {
	orig := bigfft.GetTransformCache().Config()
	defer bigfft.SetTransformCacheConfig(orig)

	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
	}

	configureFFTCache(opts, 1_000_000)

	cfg := bigfft.GetTransformCache().Config()
	if !cfg.Enabled {
		t.Error("expected global transform cache to be enabled by default")
	}
	if cfg.MaxEntries < 64 || cfg.MaxEntries > 4096 {
		t.Errorf("MaxEntries = %d, want in [64, 4096]", cfg.MaxEntries)
	}
	if cfg.MaxBytes <= 0 || cfg.MaxBytes > FFTCacheMaxBytesCap {
		t.Errorf("MaxBytes = %d, want in (0, %d]", cfg.MaxBytes, FFTCacheMaxBytesCap)
	}
}

// TestConfigureFFTCacheCustom verifies that configureFFTCache applies custom
// configuration values when provided (ANOM-06).
// Not parallel: mutates the process-global TransformCache configuration.
func TestConfigureFFTCacheCustom(t *testing.T) {
	orig := bigfft.GetTransformCache().Config()
	defer bigfft.SetTransformCacheConfig(orig)

	enabled := true
	opts := Options{
		ParallelThreshold:  DefaultParallelThreshold,
		FFTThreshold:       DefaultFFTThreshold,
		FFTCacheMinBitLen:  50_000,
		FFTCacheMaxEntries: 256,
		FFTCacheEnabled:    &enabled,
	}

	configureFFTCache(opts, 1_000_000)

	cfg := bigfft.GetTransformCache().Config()
	if !cfg.Enabled {
		t.Error("expected cache Enabled=true")
	}
	if cfg.MinBitLen != 50_000 {
		t.Errorf("MinBitLen = %d, want 50000", cfg.MinBitLen)
	}
	if cfg.MaxEntries != 256 {
		t.Errorf("MaxEntries = %d, want 256", cfg.MaxEntries)
	}
}

// TestConfigureFFTCacheDisabled verifies that configureFFTCache can disable
// the cache when requested (ANOM-06).
// Not parallel: mutates the process-global TransformCache configuration.
func TestConfigureFFTCacheDisabled(t *testing.T) {
	orig := bigfft.GetTransformCache().Config()
	defer bigfft.SetTransformCacheConfig(orig)

	disabled := false
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
		FFTCacheEnabled:   &disabled,
	}

	configureFFTCache(opts, 1_000_000)

	cfg := bigfft.GetTransformCache().Config()
	if cfg.Enabled {
		t.Error("expected cache Enabled=false")
	}
}

// TestConfigureFFTCache_HugeNCapsMaxBytes verifies that huge n (including 10B
// and math.MaxUint64) caps MaxBytes at FFTCacheMaxBytesCap without uint64
// multiplication overflow (PERF-03, ANOM-03).
// Not parallel: mutates the process-global TransformCache configuration.
func TestConfigureFFTCache_HugeNCapsMaxBytes(t *testing.T) {
	orig := bigfft.GetTransformCache().Config()
	defer bigfft.SetTransformCacheConfig(orig)

	for _, n := range []uint64{1_000_000_000, 10_000_000_000, math.MaxUint64} {
		configureFFTCache(Options{}, n)
		cfg := bigfft.GetTransformCache().Config()
		if cfg.MaxBytes != FFTCacheMaxBytesCap {
			t.Errorf("n=%d: MaxBytes = %d, want cap %d", n, cfg.MaxBytes, FFTCacheMaxBytesCap)
		}
	}
}
