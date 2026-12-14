package colab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"
)

// Normative Compute Unit reference rates (CU/h), default --max-cu, and HardMaxCU caps (GM-COLAB-12).
const (
	RateCPUStandardPerHour = 0.08
	RateCPUHighMemPerHour  = 0.26
	RateT4PerHour          = 1.50
	RateL4PerHour          = 3.09
	RateA100PerHour        = 13.10
	RateG4PerHour          = 8.90
	RateH100PerHour        = 18.05

	DefaultMaxCUCPU1    = 0.05
	DefaultMaxCUCPUK23  = 0.15
	HardMaxCUCPU        = 0.50
	DefaultMaxCUT4      = 0.25
	HardMaxCUT4         = 1.00
	DefaultMaxCUL4      = 0.30
	HardMaxCUL4         = 1.50
	DefaultMaxCUA100    = 0.75
	HardMaxCUA100       = 2.50
	DefaultMaxCUG4      = 0.75
	HardMaxCUG4         = 2.50
	DefaultMaxCUH100    = 1.50
	HardMaxCUH100       = 4.00
	HardMaxCUHybridRoof = 5.00

	// MinProvisioningOverheadSec accounts for VM setup latency T_min = 60 s in est_cu (GM-COLAB-12).
	MinProvisioningOverheadSec = 60.0
)

// BudgetError describes a preflight (exit 4) or wall-clock breaker (exit 5) CU budget violation.
type BudgetError struct {
	Kind    error
	Message string
}

// Error implements error.
func (e *BudgetError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap returns ErrBudgetPreflight or ErrBudgetWallClock.
func (e *BudgetError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Kind
}

// BudgetOptions configures profile resolution and --max-cu validation for colab or hybrid runs.
type BudgetOptions struct {
	HybridMode  bool
	CommandKind string
	Engine      string
	MaxN        uint64
	StreamCount uint64

	Accelerator   string // --accelerator for colab mode (may be "auto")
	Workers       int    // --workers for colab cpu mode (1..3)
	GPU           string // --colab-gpu for hybrid mode (none|t4|l4|a100|h100|g4)
	CPUWorkers    int    // --colab-cpu-workers for hybrid mode (0..3)
	HighMem       bool
	MaxCU         float64
	MaxCUSet      bool
	TComputeEstS  float64
	CURatePerHour float64
}

// BudgetProfile holds the resolved effective accelerators, CU/h rate, and budget limits.
type BudgetProfile struct {
	ResolvedAccelerator string
	ResolvedGPU         string
	CPUWorkers          int
	EffectiveRatePerHr  float64
	DefaultMaxCU        float64
	HardMaxCU           float64
	MaxCU               float64
	EstimatedCU         float64
}

// ResolveBudgetProfile resolves `--accelerator auto` before lookup, computes default/hard
// `--max-cu` bounds, and validates any user-supplied `--max-cu` against HardMaxCU (exit 2).
func ResolveBudgetProfile(opts BudgetOptions) (BudgetProfile, error) {
	if opts.HybridMode {
		return resolveHybridBudgetProfile(opts)
	}
	return resolveColabBudgetProfile(opts)
}

func resolveColabBudgetProfile(opts BudgetOptions) (BudgetProfile, error) {
	norm, err := NormalizeCLIAccelerator(opts.Accelerator, true, false)
	if err != nil {
		return BudgetProfile{}, err
	}
	resolved := norm
	if resolved == AccelAuto {
		resolved = ResolveAutoAccelerator(opts.CommandKind, opts.Engine, opts.MaxN, opts.StreamCount)
	}

	workers := opts.Workers
	if workers == 0 {
		workers = 1
	}
	if resolved != AccelCPU && workers != 1 {
		return BudgetProfile{}, fmt.Errorf("%w: --workers > 1 is only valid when resolved accelerator is cpu (got %s)", ErrInvalidCommand, resolved)
	}
	if workers < 1 || workers > MaxColabCPUWorkers {
		return BudgetProfile{}, fmt.Errorf("%w: --workers must be in [1, %d], got %d", ErrInvalidCommand, MaxColabCPUWorkers, workers)
	}

	var defMax, hardMax, rate float64
	if resolved == AccelCPU {
		defMax, hardMax, rate = cpuBudgetParams(workers, opts.HighMem)
	} else {
		var ok bool
		defMax, hardMax, rate, ok = gpuBudgetParams(resolved)
		if !ok {
			return BudgetProfile{}, fmt.Errorf("%w: unsupported accelerator %q", ErrInvalidCommand, resolved)
		}
	}

	maxCU, err := validateMaxCUValue(opts.MaxCU, opts.MaxCUSet, defMax, hardMax)
	if err != nil {
		return BudgetProfile{}, err
	}
	effRate := math.Max(rate, opts.CURatePerHour)
	estCU := EstimateJobCU(opts.TComputeEstS, rate)

	var gpu string
	cpuW := 0
	if resolved == AccelCPU {
		cpuW = workers
	} else {
		gpu = resolved
	}
	return BudgetProfile{
		ResolvedAccelerator: resolved,
		ResolvedGPU:         gpu,
		CPUWorkers:          cpuW,
		EffectiveRatePerHr:  effRate,
		DefaultMaxCU:        defMax,
		HardMaxCU:           hardMax,
		MaxCU:               maxCU,
		EstimatedCU:         estCU,
	}, nil
}

func resolveHybridBudgetProfile(opts BudgetOptions) (BudgetProfile, error) {
	gpu, err := NormalizeCLIAccelerator(opts.GPU, false, true)
	if err != nil {
		return BudgetProfile{}, err
	}
	if gpu == AccelCPU {
		return BudgetProfile{}, fmt.Errorf("%w: --colab-gpu must be none|t4|l4|a100|h100|g4, got cpu", ErrInvalidCommand)
	}
	if opts.CPUWorkers < 0 || opts.CPUWorkers > MaxColabCPUWorkers {
		return BudgetProfile{}, fmt.Errorf("%w: --colab-cpu-workers must be in [0, %d], got %d", ErrInvalidCommand, MaxColabCPUWorkers, opts.CPUWorkers)
	}
	if gpu == AccelNone && opts.CPUWorkers == 0 {
		return BudgetProfile{}, fmt.Errorf("%w: --target hybrid requires at least one Colab pillar (--colab-gpu or --colab-cpu-workers > 0)", ErrInvalidCommand)
	}

	var defGPU, hardGPU, rateGPU float64
	if gpu != AccelNone {
		var ok bool
		defGPU, hardGPU, rateGPU, ok = gpuBudgetParams(gpu)
		if !ok {
			return BudgetProfile{}, fmt.Errorf("%w: unsupported --colab-gpu %q", ErrInvalidCommand, gpu)
		}
	}

	var defCPU, hardCPU, rateCPU float64
	if opts.CPUWorkers > 0 {
		defCPU, hardCPU, rateCPU = cpuBudgetParams(opts.CPUWorkers, opts.HighMem)
	}

	defMax := defGPU + defCPU
	hardMax := math.Min(HardMaxCUHybridRoof, hardGPU+hardCPU)
	rate := rateGPU + rateCPU

	maxCU, err := validateMaxCUValue(opts.MaxCU, opts.MaxCUSet, defMax, hardMax)
	if err != nil {
		return BudgetProfile{}, err
	}
	return BudgetProfile{
		ResolvedAccelerator: gpu,
		ResolvedGPU:         gpu,
		CPUWorkers:          opts.CPUWorkers,
		EffectiveRatePerHr:  math.Max(rate, opts.CURatePerHour),
		DefaultMaxCU:        defMax,
		HardMaxCU:           hardMax,
		MaxCU:               maxCU,
		EstimatedCU:         EstimateJobCU(opts.TComputeEstS, rate),
	}, nil
}

func cpuBudgetParams(workers int, highMem bool) (defMax, hardMax, rate float64) {
	perWorker := RateCPUStandardPerHour
	if highMem {
		perWorker = RateCPUHighMemPerHour
	}
	defMax = DefaultMaxCUCPU1
	if workers > 1 {
		defMax = DefaultMaxCUCPUK23
	}
	return defMax, HardMaxCUCPU, perWorker * float64(workers)
}

func gpuBudgetParams(gpu string) (defMax, hardMax, rate float64, ok bool) {
	switch strings.ToLower(strings.TrimSpace(gpu)) {
	case AccelT4:
		return DefaultMaxCUT4, HardMaxCUT4, RateT4PerHour, true
	case AccelL4:
		return DefaultMaxCUL4, HardMaxCUL4, RateL4PerHour, true
	case AccelA100:
		return DefaultMaxCUA100, HardMaxCUA100, RateA100PerHour, true
	case AccelG4:
		return DefaultMaxCUG4, HardMaxCUG4, RateG4PerHour, true
	case AccelH100:
		return DefaultMaxCUH100, HardMaxCUH100, RateH100PerHour, true
	default:
		return 0, 0, 0, false
	}
}

func validateMaxCUValue(userMax float64, set bool, defMax, hardMax float64) (float64, error) {
	if !set {
		return defMax, nil
	}
	if math.IsNaN(userMax) || math.IsInf(userMax, 0) || userMax <= 0 {
		return 0, fmt.Errorf("%w: --max-cu must be > 0, got %v", ErrInvalidCommand, userMax)
	}
	if userMax > hardMax+1e-12 {
		return 0, fmt.Errorf("%w: --max-cu %.4f exceeds hard cap %.2f CU for profile", ErrInvalidCommand, userMax, hardMax)
	}
	return userMax, nil
}

// EstimateJobCU computes the preflight CU estimate: (60 s + T_compute_est) * profile_rate / 3600.
func EstimateJobCU(tComputeEstSec, profileRatePerHour float64) float64 {
	if tComputeEstSec < 0 || math.IsNaN(tComputeEstSec) || math.IsInf(tComputeEstSec, 0) {
		tComputeEstSec = 0
	}
	if profileRatePerHour <= 0 || math.IsNaN(profileRatePerHour) || math.IsInf(profileRatePerHour, 0) {
		return 0
	}
	return (MinProvisioningOverheadSec + tComputeEstSec) * profileRatePerHour / 3600.0
}

// CheckPreflightBudget verifies `cu_balance >= max_cu && est_cu <= max_cu` before any `colab new`.
// Failure returns a BudgetError wrapping ErrBudgetPreflight (CLI exit 4).
func CheckPreflightBudget(usage UsageInfo, profile BudgetProfile) error {
	if usage.Balance < profile.MaxCU {
		return &BudgetError{
			Kind: ErrBudgetPreflight,
			Message: fmt.Sprintf(
				"insufficient Colab CU balance %.4f < --max-cu %.4f (rate=%.2f/hr)",
				usage.Balance, profile.MaxCU, profile.EffectiveRatePerHr,
			),
		}
	}
	if profile.EstimatedCU > profile.MaxCU {
		return &BudgetError{
			Kind: ErrBudgetPreflight,
			Message: fmt.Sprintf(
				"estimated Colab cost %.4f CU exceeds --max-cu %.4f (rate=%.2f/hr)",
				profile.EstimatedCU, profile.MaxCU, profile.EffectiveRatePerHr,
			),
		}
	}
	return nil
}

// CheckWallClockBudget evaluates `elapsed * max(cu_rate, profile_rate) / 3600 >= max_cu`.
func CheckWallClockBudget(elapsed time.Duration, cuRatePerHour, profileRatePerHour, maxCU float64) (projectedCU float64, exceeded bool) {
	if elapsed <= 0 || maxCU <= 0 {
		return 0, false
	}
	effRate := math.Max(cuRatePerHour, profileRatePerHour)
	if effRate <= 0 || math.IsNaN(effRate) || math.IsInf(effRate, 0) {
		return 0, false
	}
	projectedCU = elapsed.Seconds() * effRate / 3600.0
	return projectedCU, projectedCU >= maxCU
}

// Closer models a ClusterGuard or SessionGuard closed when the wall-clock circuit breaker trips.
type Closer interface {
	Close() error
}

// WallClockBreaker enforces an internal real-time CU budget ceiling independent of `colab usage` ledger lag.
// When elapsed * max(cu_rate, profile_rate) / 3600 >= max_cu, it closes guard and cancels the job context (exit 5).
type WallClockBreaker struct {
	maxCU             float64
	cuRatePerHour     float64
	profileRatePerHr  float64
	guard             Closer
	errOut            io.Writer
	now               func() time.Time
	pollInterval      time.Duration
	startedAt         time.Time
	mu                sync.Mutex
	tripped           bool
	projectedCUAtTrip float64
	stopOnce          sync.Once
	doneCh            chan struct{}
}

// NewWallClockBreaker constructs a breaker armed with maxCU and rates.
func NewWallClockBreaker(maxCU, cuRatePerHour, profileRatePerHr float64, guard Closer, errOut io.Writer) *WallClockBreaker {
	return &WallClockBreaker{
		maxCU:            maxCU,
		cuRatePerHour:    cuRatePerHour,
		profileRatePerHr: profileRatePerHr,
		guard:            guard,
		errOut:           errOut,
		now:              time.Now,
		pollInterval:     250 * time.Millisecond,
		doneCh:           make(chan struct{}),
	}
}

// Start launches the wall-clock circuit breaker and returns a derived context canceled on trip
// plus a stop function to release timer resources cleanly.
func (b *WallClockBreaker) Start(parent context.Context) (monCtx context.Context, stop func()) {
	if parent == nil {
		parent = context.Background()
	}
	var cancel context.CancelFunc
	monCtx, cancel = context.WithCancel(parent)
	b.mu.Lock()
	b.startedAt = b.now()
	b.mu.Unlock()

	effRate := math.Max(b.cuRatePerHour, b.profileRatePerHr)
	if b.maxCU <= 0 || effRate <= 0 {
		return monCtx, func() {
			b.Stop()
			cancel()
		}
	}

	limitDur := time.Duration(b.maxCU * 3600.0 / effRate * float64(time.Second))
	if limitDur < time.Millisecond {
		limitDur = time.Millisecond
	}

	interval := b.pollInterval
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	if limitDur < interval {
		interval = limitDur
	}

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		timer := time.NewTimer(limitDur)
		defer timer.Stop()

		for {
			select {
			case <-monCtx.Done():
				return
			case <-b.doneCh:
				return
			case <-timer.C:
				b.trip(cancel)
				return
			case <-ticker.C:
				b.mu.Lock()
				elapsed := b.now().Sub(b.startedAt)
				b.mu.Unlock()
				if proj, exceeded := CheckWallClockBudget(elapsed, b.cuRatePerHour, b.profileRatePerHr, b.maxCU); exceeded {
					b.tripWithProjected(cancel, proj)
					return
				}
			}
		}
	}()

	return monCtx, func() {
		b.Stop()
		cancel()
		<-loopDone
	}
}

func (b *WallClockBreaker) trip(cancel context.CancelFunc) {
	b.mu.Lock()
	elapsed := b.now().Sub(b.startedAt)
	b.mu.Unlock()
	proj, _ := CheckWallClockBudget(elapsed, b.cuRatePerHour, b.profileRatePerHr, b.maxCU)
	if proj < b.maxCU {
		proj = b.maxCU
	}
	b.tripWithProjected(cancel, proj)
}

func (b *WallClockBreaker) tripWithProjected(cancel context.CancelFunc, proj float64) {
	b.mu.Lock()
	if b.tripped {
		b.mu.Unlock()
		return
	}
	b.tripped = true
	b.projectedCUAtTrip = proj
	b.mu.Unlock()

	if b.errOut != nil {
		_, _ = fmt.Fprintf(b.errOut,
			"[fibcpugpu] warning: Colab wall-clock circuit breaker tripped (projected=%.4f CU >= max_cu=%.4f CU); stopping VMs\n",
			proj, b.maxCU)
	}
	if b.guard != nil {
		_ = b.guard.Close()
	}
	cancel()
}

// Stop halts the background monitoring goroutine without tripping the breaker.
func (b *WallClockBreaker) Stop() {
	if b == nil {
		return
	}
	b.stopOnce.Do(func() {
		close(b.doneCh)
	})
}

// Tripped reports whether the wall-clock circuit breaker triggered.
func (b *WallClockBreaker) Tripped() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tripped
}

// Err returns a BudgetError wrapping ErrBudgetWallClock if the breaker tripped, or nil.
func (b *WallClockBreaker) Err() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	tripped := b.tripped
	proj := b.projectedCUAtTrip
	b.mu.Unlock()
	if !tripped {
		return nil
	}
	return &BudgetError{
		Kind:    ErrBudgetWallClock,
		Message: fmt.Sprintf("Colab wall-clock budget exceeded (projected=%.4f CU >= max_cu=%.4f CU)", proj, b.maxCU),
	}
}

// IsBudgetPreflight reports whether err is a preflight CU budget error (exit 4).
func IsBudgetPreflight(err error) bool {
	return errors.Is(err, ErrBudgetPreflight)
}

// IsBudgetWallClock reports whether err is a wall-clock circuit-breaker trip (exit 5).
func IsBudgetWallClock(err error) bool {
	return errors.Is(err, ErrBudgetWallClock)
}
