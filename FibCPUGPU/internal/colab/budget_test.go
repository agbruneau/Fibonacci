package colab

import (
	"bytes"
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

func TestBudgetPreflightAndWallClockBreaker(t *testing.T) {
	t.Parallel()

	// 1. Full GM-COLAB-12 profile table checks + auto resolution (including stream >= 10M).
	cases := []struct {
		name        string
		opts        BudgetOptions
		wantAccel   string
		wantDefault float64
		wantHard    float64
	}{
		{"cpu_k1_std", BudgetOptions{Accelerator: "cpu", Workers: 1}, "cpu", 0.05, 0.50},
		{"cpu_k3_hm", BudgetOptions{Accelerator: "cpu", Workers: 3, HighMem: true}, "cpu", 0.15, 0.50},
		{"t4", BudgetOptions{Accelerator: "t4", Workers: 1}, "t4", 0.25, 1.00},
		{"l4", BudgetOptions{Accelerator: "l4", Workers: 1}, "l4", 0.30, 1.50},
		{"a100", BudgetOptions{Accelerator: "a100", Workers: 1}, "a100", 0.75, 2.50},
		{"g4", BudgetOptions{Accelerator: "g4", Workers: 1}, "g4", 0.75, 2.50},
		{"h100", BudgetOptions{Accelerator: "h100", Workers: 1}, "h100", 1.50, 4.00},
		{"auto_stream_10m", BudgetOptions{CommandKind: "stream", Accelerator: "auto", StreamCount: 10_000_000}, "l4", 0.30, 1.50},
		{"auto_calc_1m", BudgetOptions{CommandKind: "calc", Accelerator: "auto", MaxN: 1_000_000}, "cpu", 0.05, 0.50},
		{"auto_calc_250b", BudgetOptions{CommandKind: "calc", Accelerator: "auto", MaxN: 250_000_000_000}, "a100", 0.75, 2.50},
		{"hybrid_l4_3cpu", BudgetOptions{HybridMode: true, GPU: "l4", CPUWorkers: 3, HighMem: true}, "l4", 0.45, 2.00},
		{"hybrid_h100_3cpu_capped", BudgetOptions{HybridMode: true, GPU: "h100", CPUWorkers: 3}, "h100", 1.65, 4.50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prof, err := ResolveBudgetProfile(tc.opts)
			if err != nil {
				t.Fatalf("ResolveBudgetProfile err = %v", err)
			}
			if prof.ResolvedAccelerator != tc.wantAccel {
				t.Fatalf("resolved = %q, want %q", prof.ResolvedAccelerator, tc.wantAccel)
			}
			if math.Abs(prof.DefaultMaxCU-tc.wantDefault) > 1e-9 || math.Abs(prof.HardMaxCU-tc.wantHard) > 1e-9 {
				t.Fatalf("defaults/hard = (%.2f, %.2f), want (%.2f, %.2f)", prof.DefaultMaxCU, prof.HardMaxCU, tc.wantDefault, tc.wantHard)
			}
		})
	}

	// 2. Exceeding HardMaxCU or non-positive --max-cu -> ErrInvalidCommand (exit 2).
	if _, err := ResolveBudgetProfile(BudgetOptions{Accelerator: "l4", MaxCU: 1.51, MaxCUSet: true}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand above HardMaxCU, got %v", err)
	}
	if _, err := ResolveBudgetProfile(BudgetOptions{Accelerator: "cpu", MaxCU: 0, MaxCUSet: true}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for max_cu=0, got %v", err)
	}

	// 3. Exact est_cu = (60 s + T_compute_est) * profile_rate / 3600 formula.
	estA100 := EstimateJobCU(120.0, RateA100PerHour)
	wantA100 := (60.0 + 120.0) * 13.10 / 3600.0
	if math.Abs(estA100-wantA100) > 1e-9 {
		t.Fatalf("EstimateJobCU = %f, want %f", estA100, wantA100)
	}

	// 4. Preflight double guard: cu_balance < max_cu || est_cu > max_cu -> ErrBudgetPreflight (exit 4).
	profL4, _ := ResolveBudgetProfile(BudgetOptions{Accelerator: "l4", MaxCU: 0.30, MaxCUSet: true, TComputeEstS: 30})
	if err := CheckPreflightBudget(UsageInfo{Balance: 0.25}, profL4); !IsBudgetPreflight(err) {
		t.Fatalf("expected ErrBudgetPreflight on low balance, got %v", err)
	}
	profExpensive, _ := ResolveBudgetProfile(BudgetOptions{Accelerator: "a100", MaxCU: 0.50, MaxCUSet: true, TComputeEstS: 300})
	if err := CheckPreflightBudget(UsageInfo{Balance: 100.0}, profExpensive); !IsBudgetPreflight(err) {
		t.Fatalf("expected ErrBudgetPreflight when est_cu > max_cu, got %v", err)
	}
	if err := CheckPreflightBudget(UsageInfo{Balance: 10.0}, profL4); err != nil {
		t.Fatalf("unexpected preflight error when affordable: %v", err)
	}

	// 5. CheckWallClockBudget and live WallClockBreaker trip -> guard.Close() + exit 5.
	if proj, over := CheckWallClockBudget(300*time.Second, 0, RateA100PerHour, 1.0); !over || proj < 1.0 {
		t.Fatalf("expected CheckWallClockBudget trip at 300s A100 1.0 CU, got (%.4f, %v)", proj, over)
	}

	var closed atomic.Bool
	fakeGuard := closerFunc(func() error {
		closed.Store(true)
		return nil
	})
	var errBuf bytes.Buffer
	breaker := NewWallClockBreaker(0.0005, 0, 180.0, fakeGuard, &errBuf)
	breaker.pollInterval = 5 * time.Millisecond
	monCtx, stop := breaker.Start(context.Background())
	defer stop()

	select {
	case <-monCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("wall-clock breaker did not trip in time")
	}
	if !closed.Load() || !breaker.Tripped() || !IsBudgetWallClock(breaker.Err()) || breaker.Err().Error() == "" {
		t.Fatalf("breaker trip invalid: closed=%v tripped=%v err=%v", closed.Load(), breaker.Tripped(), breaker.Err())
	}

	// 6. Timer-triggered trip path (pollInterval larger than limitDur).
	var closedTimer atomic.Bool
	var errBufTimer bytes.Buffer
	timerBreaker := NewWallClockBreaker(0.0001, 0, 36000.0, closerFunc(func() error {
		closedTimer.Store(true)
		return nil
	}), &errBufTimer)
	timerBreaker.pollInterval = 10 * time.Second
	tCtx, tStop := timerBreaker.Start(context.Background())
	defer tStop()
	select {
	case <-tCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("timer-driven wall-clock breaker did not trip")
	}
	if !closedTimer.Load() || !timerBreaker.Tripped() {
		t.Fatalf("timer breaker trip invalid: closed=%v tripped=%v", closedTimer.Load(), timerBreaker.Tripped())
	}

	// 7. BudgetProfile & hybrid validation + ticker-driven trip & edge cases.
	for _, bad := range []BudgetOptions{
		{HybridMode: true, GPU: "cpu", CPUWorkers: 1},
		{HybridMode: true, GPU: "t4", CPUWorkers: 4},
		{HybridMode: true, GPU: "none", CPUWorkers: 0},
		{Accelerator: "t4", Workers: 2},
		{Accelerator: "cpu", Workers: 4},
	} {
		if _, rErr := ResolveBudgetProfile(bad); !errors.Is(rErr, ErrInvalidCommand) {
			t.Fatalf("expected ErrInvalidCommand for %+v, got %v", bad, rErr)
		}
	}
	if EstimateJobCU(-1, -5) != 0 || EstimateJobCU(math.NaN(), math.NaN()) != 0 || math.Abs(EstimateJobCU(-1, 3600.0)-60.0) > 1e-9 {
		t.Fatal("EstimateJobCU negative/NaN guard mismatch")
	}
	if p, ex := CheckWallClockBudget(0, 1, 1, 1); p != 0 || ex {
		t.Fatal("CheckWallClockBudget zero duration guard mismatch")
	}
	var fakeElapsed atomic.Int64
	var tickerErrBuf bytes.Buffer
	baseTime := time.Unix(1_700_000_000, 0)
	tickBreaker := NewWallClockBreaker(0.05, 360.0, 360.0, closerFunc(func() error { return nil }), &tickerErrBuf)
	tickBreaker.pollInterval = 2 * time.Millisecond
	tickBreaker.now = func() time.Time {
		return baseTime.Add(time.Duration(fakeElapsed.Load()) * time.Millisecond)
	}
	tkCtx, tkStop := tickBreaker.Start(context.Background())
	fakeElapsed.Store(2000) // 2s * 360/3600 = 0.20 CU >= 0.05 CU
	select {
	case <-tkCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("ticker wall-clock breaker did not trip")
	}
	tkStop()
	var nilBE *BudgetError
	if nilBE.Error() != "" || nilBE.Unwrap() != nil {
		t.Fatal("nil BudgetError methods mismatch")
	}
	be := &BudgetError{Kind: ErrBudgetPreflight, Message: "over budget"}
	if be.Error() != "over budget" || !errors.Is(be, ErrBudgetPreflight) {
		t.Fatalf("BudgetError mismatch: %q %v", be.Error(), be.Unwrap())
	}
	// Exercise timer.C -> b.trip() directly (frozen clock prevents ticker trip before timer fires).
	var timerOnlyClosed atomic.Bool
	timerOnly := NewWallClockBreaker(0.0001, 0, 36000.0, closerFunc(func() error {
		timerOnlyClosed.Store(true)
		return nil
	}), nil)
	timerOnly.now = func() time.Time { return baseTime }
	toCtx, toStop := timerOnly.Start(context.Background())
	<-toCtx.Done()
	toStop()
	if !timerOnlyClosed.Load() || !IsBudgetWallClock(timerOnly.Err()) {
		t.Fatalf("timer-only trip failed: closed=%v err=%v", timerOnlyClosed.Load(), timerOnly.Err())
	}
	var nilBreaker *WallClockBreaker
	nilBreaker.Stop()
	if nilBreaker.Tripped() || nilBreaker.Err() != nil {
		t.Fatal("nil WallClockBreaker mismatch")
	}
	zeroBreaker := NewWallClockBreaker(0, 0, 0, nil, nil)
	zCtx, zStop := zeroBreaker.Start(context.Background())
	if zeroBreaker.Tripped() || zeroBreaker.Err() != nil || zCtx == nil {
		t.Fatal("zero WallClockBreaker mismatch")
	}
	zStop()
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }
