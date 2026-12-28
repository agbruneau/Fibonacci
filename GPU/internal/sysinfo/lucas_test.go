package sysinfo

import (
	"errors"
	"testing"
)

func TestPlanExecutionLucasAndPair(t *testing.T) {
	t.Parallel()

	// R0 boundary for Lucas/pair is 92 (L(92) < 2^64, L(93) is 65 bits -> R1).
	p92, err := PlanExecution(PlanOptions{TargetN: 92, Sequence: "lucas", Engine: "inproc"}, nil)
	if err != nil {
		t.Fatalf("PlanExecution lucas 92 failed: %v", err)
	}
	if p92.Regime != "R0" || p92.Sequence != "lucas" || p92.Bitlen != 64 || p92.Limbs != 1 || p92.ResultBytes != 32 {
		t.Fatalf("unexpected lucas 92 plan: %+v", p92)
	}

	p93, err := PlanExecution(PlanOptions{TargetN: 93, Sequence: "lucas", Engine: "inproc"}, nil)
	if err != nil {
		t.Fatalf("PlanExecution lucas 93 failed: %v", err)
	}
	if p93.Regime != "R1" || p93.Bitlen != 65 || p93.Limbs != 2 || p93.ResultBytes != 40 {
		t.Fatalf("unexpected lucas 93 plan: %+v", p93)
	}

	p0, err := PlanExecution(PlanOptions{TargetN: 0, Sequence: "lucas", Engine: "inproc"}, nil)
	if err != nil || p0.Bitlen != 2 || p0.Limbs != 1 || p0.ResultBytes != 32 {
		t.Fatalf("unexpected lucas 0 plan: %+v err=%v", p0, err)
	}
	p1, err := PlanExecution(PlanOptions{TargetN: 1, Sequence: "lucas", Engine: "inproc"}, nil)
	if err != nil || p1.Bitlen != 1 || p1.Limbs != 1 || p1.ResultBytes != 32 {
		t.Fatalf("unexpected lucas 1 plan: %+v err=%v", p1, err)
	}

	// Pair doubles ResultBytes (FIBC + LUCC).
	pPair, err := PlanExecution(PlanOptions{TargetN: 93, Sequence: "pair", Engine: "inproc"}, nil)
	if err != nil {
		t.Fatalf("PlanExecution pair 93 failed: %v", err)
	}
	if pPair.Sequence != "pair" || pPair.ResultBytes != 32+40 {
		t.Fatalf("unexpected pair 93 plan: %+v", pPair)
	}

	// Native R2 pair adds second result buffer to PeakRAMBytes.
	host := &HostInfo{
		RAMAvailBytes:     45 << 30,
		DiskFreeBytes:     450 << 30,
		DiskUsableBytes:   415 << 30,
		SpillDir:          "/tmp",
		SpillFS:           "ext4",
		SpillFSSafe:       true,
		CPUWorkerPath:     "/usr/local/bin/fibtitan-cpu",
		GPUVRAMTotalBytes: 16 << 30,
	}
	r2Fib, err := PlanExecution(PlanOptions{TargetN: 100_000_000, Sequence: "fib", Engine: "cpu"}, host)
	if err != nil {
		t.Fatalf("PlanExecution R2 fib failed: %v", err)
	}
	r2Pair, err := PlanExecution(PlanOptions{TargetN: 100_000_000, Sequence: "pair", Engine: "cpu"}, host)
	if err != nil {
		t.Fatalf("PlanExecution R2 pair failed: %v", err)
	}
	if r2Pair.PeakRAMBytes <= r2Fib.PeakRAMBytes {
		t.Errorf("pair R2 PeakRAMBytes %d should exceed fib %d", r2Pair.PeakRAMBytes, r2Fib.PeakRAMBytes)
	}

	// Native R3 OOC pair accounts for extra fib slab disk footprint and rejects tight disk.
	r3Fib, err := PlanExecution(PlanOptions{
		TargetN: 1_000_000_000_000, Sequence: "fib", Engine: "cuda", LeafLimbsOverride: DefaultGPULeafLimbs, CompactMode: "off",
	}, host)
	if err != nil {
		t.Fatalf("PlanExecution R3 fib failed: %v", err)
	}
	r3Pair, err := PlanExecution(PlanOptions{
		TargetN: 1_000_000_000_000, Sequence: "pair", Engine: "cuda", LeafLimbsOverride: DefaultGPULeafLimbs, CompactMode: "off",
	}, host)
	if err != nil {
		t.Fatalf("PlanExecution R3 pair failed: %v", err)
	}
	if r3Pair.PeakDiskBytes <= r3Fib.PeakDiskBytes {
		t.Errorf("pair R3 PeakDiskBytes %d should exceed fib %d", r3Pair.PeakDiskBytes, r3Fib.PeakDiskBytes)
	}

	tightHost := *host
	tightHost.DiskFreeBytes = r3Fib.PeakDiskBytes + DiskSafetyMarginBytes + 1024
	if _, err := PlanExecution(PlanOptions{
		TargetN: 1_000_000_000_000, Sequence: "pair", Engine: "cuda", LeafLimbsOverride: DefaultGPULeafLimbs, CompactMode: "off",
	}, &tightHost); !errors.Is(err, ErrInsufficientDiskBudget) {
		t.Errorf("expected ErrInsufficientDiskBudget for tight pair R3 disk, got %v", err)
	}

	// Invalid sequence rejected.
	if _, err := PlanExecution(PlanOptions{TargetN: 10, Sequence: "tribonacci"}, nil); !errors.Is(err, ErrInvalidSequence) {
		t.Errorf("expected ErrInvalidSequence, got %v", err)
	}
}
