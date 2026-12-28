package sysinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

const giB = uint64(1) << 30

func TestNext15SmoothLen(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   uint64
		want uint64
	}{
		{0, 32},
		{1, 32},
		{32, 32},
		{33, 40},
		{40, 40},
		{41, 48},
		{48, 48},
		{49, 60},
		{60, 60},
		{61, 64},
		{64, 64},
		{402_653_184, 402_653_184}, // 3 * 2^27
		{Max15SmoothNTTLen, Max15SmoothNTTLen},
	}
	for _, tc := range cases {
		got, err := Next15SmoothLen(tc.in)
		if err != nil {
			t.Errorf("Next15SmoothLen(%d) unexpected err: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Next15SmoothLen(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	if _, err := Next15SmoothLen(Max15SmoothNTTLen + 1); !errors.Is(err, ErrInvalidNTTLen) {
		t.Errorf("Next15SmoothLen(Max+1) err = %v, want %v", err, ErrInvalidNTTLen)
	}
}

func TestIsUnsafeSpillPath(t *testing.T) {
	t.Parallel()

	unsafeCases := []struct {
		path   string
		fsType string
	}{
		{`D:\tmp`, "FAT32"},
		{"/mnt/d", "vfat"},
		{"/mnt/d", "msdos"},
		{`G:\My Drive\fib`, "NTFS"},
		{`g:\fib`, "NTFS"},
		{"/mnt/g", "9p"},
		{"/mnt/g/fib", "9p"},
		{"/content/drive", "fuse.drivefs"},
	}
	for _, tc := range unsafeCases {
		unsafe, reason := IsUnsafeSpillPath(tc.path, tc.fsType)
		if !unsafe || reason == "" {
			t.Errorf("IsUnsafeSpillPath(%q, %q) = (%v, %q), want (true, non-empty)", tc.path, tc.fsType, unsafe, reason)
		}
	}

	safeCases := []struct {
		path   string
		fsType string
	}{
		{"/var/tmp/spill", "ext4"},
		{`C:\Temp`, "NTFS"},
		{"/mnt/c/Temp", "9p"},
	}
	for _, tc := range safeCases {
		unsafe, reason := IsUnsafeSpillPath(tc.path, tc.fsType)
		if unsafe {
			t.Errorf("IsUnsafeSpillPath(%q, %q) = (true, %q), want (false, \"\")", tc.path, tc.fsType, reason)
		}
	}
}

func TestProbeWSL2FailClosedMinMntC(t *testing.T) {
	t.Parallel()

	procVersion := []byte("Linux version 6.18.58.1-microsoft-standard-WSL2 (gcc 13.3.0)\n")
	if !isWSL2KernelVersion(procVersion) {
		t.Fatal("expected WSL2 kernel version to be detected")
	}
	if isWSL2KernelVersion([]byte("Linux version 6.8.0-generic (ubuntu)\n")) {
		t.Fatal("non-WSL2 kernel should not be detected as WSL2")
	}

	procMounts := []byte("/dev/sdd / ext4 rw,relatime,discard 0 0\n" +
		"C:\\134 /mnt/c 9p rw,noatime,aname=drvfs;path=C:\\134 0 0\n")
	mp, fsType := parseMountsForPath("/tmp/fibtitan", procMounts)
	if mp != "/" || fsType != "ext4" {
		t.Fatalf("parseMountsForPath(/tmp/fibtitan) = (%q, %q), want (\"/\", \"ext4\")", mp, fsType)
	}

	diskFree, mntCFree, err := resolveWSL2DiskFree("/tmp/fibtitan", fsType, true, func(p string) (uint64, error) {
		switch p {
		case "/tmp/fibtitan":
			return 939 * giB, nil
		case "/mnt/c":
			return 447 * giB, nil
		default:
			return 0, os.ErrNotExist
		}
	})
	if err != nil {
		t.Fatalf("resolveWSL2DiskFree happy path failed: %v", err)
	}
	if diskFree != 447*giB || mntCFree != 447*giB {
		t.Errorf("diskFree=%d mntCFree=%d, want %d/%d", diskFree, mntCFree, 447*giB, 447*giB)
	}
	usable := computeUsableDisk(diskFree)
	if usable != 412*giB {
		t.Errorf("usable=%d, want %d (412 GiB)", usable, 412*giB)
	}
	if profile := classifyDiskProfile(diskFree); profile != DiskProfileA {
		t.Errorf("profile=%q, want %q", profile, DiskProfileA)
	}
	if profile := classifyDiskProfile(515 * giB); profile != DiskProfileB {
		t.Errorf("profile(515 GiB)=%q, want %q", profile, DiskProfileB)
	}

	// Fail-closed when /mnt/c is unreachable (ENOENT).
	_, _, err = resolveWSL2DiskFree("/tmp/fibtitan", fsType, true, func(p string) (uint64, error) {
		if p == "/tmp/fibtitan" {
			return 939 * giB, nil
		}
		return 0, os.ErrNotExist
	})
	if !errors.Is(err, ErrInsufficientDiskBudget) {
		t.Errorf("resolveWSL2DiskFree with missing /mnt/c err = %v, want %v", err, ErrInsufficientDiskBudget)
	}

	// Fail-closed when /mnt/c reports 0 free bytes.
	_, _, err = resolveWSL2DiskFree("/tmp/fibtitan", fsType, true, func(p string) (uint64, error) {
		if p == "/tmp/fibtitan" {
			return 939 * giB, nil
		}
		return 0, nil
	})
	if !errors.Is(err, ErrInsufficientDiskBudget) {
		t.Errorf("resolveWSL2DiskFree with 0-byte /mnt/c err = %v, want %v", err, ErrInsufficientDiskBudget)
	}

	// Direct /mnt/c 9p path uses spillDir directly without double-min fail.
	mpC, fsC := parseMountsForPath("/mnt/c/Temp", procMounts)
	if mpC != "/mnt/c" || fsC != "9p" {
		t.Fatalf("parseMountsForPath(/mnt/c/Temp) = (%q, %q), want (\"/mnt/c\", \"9p\")", mpC, fsC)
	}
	diskFree9p, _, err := resolveWSL2DiskFree("/mnt/c/Temp", fsC, true, func(p string) (uint64, error) {
		return 447 * giB, nil
	})
	if err != nil || diskFree9p != 447*giB {
		t.Errorf("resolveWSL2DiskFree(9p) = (%d, %v), want (%d, nil)", diskFree9p, err, 447*giB)
	}
}

func TestProbeWindowsMissingDriveTerminates(t *testing.T) {
	t.Parallel()

	steps := 0
	_, err := resolveExistingAncestry(`Z:\nonexistent\deep\path`, func(_ string) (os.FileInfo, error) {
		steps++
		if steps > 64 {
			t.Fatal("resolveExistingAncestry did not terminate (infinite loop detected)")
		}
		return nil, os.ErrNotExist
	})
	if !errors.Is(err, ErrInsufficientDiskBudget) {
		t.Errorf("resolveExistingAncestry missing drive err = %v, want %v", err, ErrInsufficientDiskBudget)
	}

	// Valid existing directory resolves immediately.
	dir := t.TempDir()
	deep := filepath.Join(dir, "a", "b", "c")
	got, err := resolveExistingAncestry(deep, os.Stat)
	if err != nil {
		t.Fatalf("resolveExistingAncestry(%q) unexpected err: %v", deep, err)
	}
	if got != dir {
		t.Errorf("resolveExistingAncestry(%q) = %q, want %q", deep, got, dir)
	}

	// On Windows, also verify real probeVolumeOS terminates on an absent drive if Z: does not exist.
	if runtime.GOOS == "windows" {
		if _, zErr := os.Stat(`Z:\`); errors.Is(zErr, os.ErrNotExist) {
			if _, vErr := probeVolumeOS(`Z:\nonexistent\deep\path`); vErr == nil {
				t.Error("expected probeVolumeOS on missing Z: drive to return an error")
			}
		}
	}
}

func TestParseProcMeminfo(t *testing.T) {
	t.Parallel()

	sample := []byte("MemTotal:       53456896 kB\nMemFree:        48000000 kB\nMemAvailable:   52449280 kB\n")
	total, avail, err := parseProcMeminfo(sample)
	if err != nil {
		t.Fatalf("parseProcMeminfo failed: %v", err)
	}
	if total != 53456896*1024 || avail != 52449280*1024 {
		t.Errorf("got (%d, %d), want (%d, %d)", total, avail, 53456896*1024, 52449280*1024)
	}

	fallback := []byte("MemTotal: 1000 kB\nMemFree: 400 kB\nBuffers: 100 kB\nCached: 200 kB\n")
	total2, avail2, err := parseProcMeminfo(fallback)
	if err != nil || total2 != 1000*1024 || avail2 != 700*1024 {
		t.Errorf("fallback parseProcMeminfo = (%d, %d, %v), want (%d, %d, nil)", total2, avail2, err, 1000*1024, 700*1024)
	}

	if _, _, err := parseProcMeminfo([]byte("garbage\n")); err == nil {
		t.Error("expected error on invalid meminfo")
	}
}

func TestExactBitlenInternalPaliers(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n    uint64
		want uint64
	}{
		{0, 0},
		{1, 1},
		{2, 1},
		{3, 2},
		{10, 6},
		{93, 64},
		{94, 65},
		{1_000_000, 694_241},
		{37_119_342_810, 25_769_803_584},
		{1_000_000_000_000, 694_241_913_630},
		{2_000_000_000_000, 1_388_483_827_261},
		{10_000_000_000_000, 6_942_419_136_306},
		{2_408_300_925_696_033_696, 1_671_943_443_253_601_520},
		{2_500_000_000_000_000_000, 1_735_604_784_076_543_254},
	}
	for _, tc := range cases {
		if got := estimateBitlenExact(tc.n); got != tc.want {
			t.Errorf("estimateBitlenExact(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
}

func parentLimbsForN(n uint64) uint64 {
	bl := estimateBitlenExact(n)
	l := limbsCount(bl)
	return l/2 + 2
}

func TestSolveOptimalToomChainDescendingAndTotalCost(t *testing.T) {
	t.Parallel()

	// Profil A station reference: 50.98 GiB RAM, 447 GiB free (412 GiB usable), B_leaf = 1.50 GiB, GPUGarner = true.
	ram5098 := 5098 * giB / 100
	disk447 := 447 * giB
	disk412 := 412 * giB
	ram45 := 45 * giB

	// F(100B): 100%_RAM.
	plan100B, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(100_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "auto",
		GPUGarner:     true,
	})
	if err != nil {
		t.Fatalf("F(100B) SolveOptimalToomChain failed: %v", err)
	}
	if plan100B.RAMMode != "100%_RAM" || plan100B.PeakDiskBytes != 0 {
		t.Errorf("F(100B) = %+v, want RAMMode=100%%_RAM PeakDiskBytes=0", plan100B)
	}

	// Verify descending arity, RAM <= 45 GiB, Disk <= 412 GiB across Profil A paliers.
	paliersA := []uint64{
		250_000_000_000,
		500_000_000_000,
		1_000_000_000_000,
		1_500_000_000_000,
		2_000_000_000_000,
		2_420_000_000_000,
	}
	for _, n := range paliersA {
		p, pErr := SolveOptimalToomChain(ToomPlanRequest{
			OperandLimbs:  parentLimbsForN(n),
			LeafLimbs:     DefaultGPULeafLimbs,
			RAMAvailBytes: ram5098,
			PhysFreeBytes: disk447,
			CompactMode:   "auto",
			GPUGarner:     true,
		})
		if pErr != nil {
			t.Fatalf("N=%d failed under Profil A: %v", n, pErr)
		}
		for i := 1; i < len(p.Chain); i++ {
			if p.Chain[i-1] < p.Chain[i] {
				t.Errorf("N=%d chain %v is not non-increasing", n, p.Chain)
			}
		}
		if p.PeakRAMBytes > ram45 {
			t.Errorf("N=%d PeakRAMBytes=%d exceeds 45 GiB (%d)", n, p.PeakRAMBytes, ram45)
		}
		if p.PeakDiskBytes+p.CheckpointBytes > disk412 {
			t.Errorf("N=%d PeakDisk+Ckpt=%d exceeds 412 GiB (%d)", n, p.PeakDiskBytes+p.CheckpointBytes, disk412)
		}
	}

	// F(1T): FULL_RAM(L>=1), ~161.6 GiB, CheckpointBytes == 0 in "half".
	plan1T, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:     parentLimbsForN(1_000_000_000_000),
		LeafLimbs:        DefaultGPULeafLimbs,
		RAMAvailBytes:    ram5098,
		PhysFreeBytes:    disk447,
		CompactMode:      "auto",
		CheckpointPolicy: "half",
		GPUGarner:        true,
	})
	if err != nil {
		t.Fatalf("F(1T) failed: %v", err)
	}
	if plan1T.RAMMode != "FULL_RAM(L>=1)" {
		t.Errorf("F(1T) RAMMode=%q, want FULL_RAM(L>=1)", plan1T.RAMMode)
	}
	if plan1T.PeakDiskBytes < 160*giB || plan1T.PeakDiskBytes > 165*giB {
		t.Errorf("F(1T) PeakDiskBytes=%d, want ~161.6 GiB", plan1T.PeakDiskBytes)
	}
	if plan1T.CheckpointBytes != 0 {
		t.Errorf("F(1T) half CheckpointBytes=%d, want 0", plan1T.CheckpointBytes)
	}
	if !slices.Equal(plan1T.Chain, []int{6, 5}) {
		t.Errorf("F(1T) Chain=%v, want [6 5]", plan1T.Chain)
	}

	// F(2T): chooses [6, 5, 2] with HALF_RAM(acc_L1+L>=2) and PeakDisk <= 355 GiB.
	plan2T, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(2_000_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "auto",
		GPUGarner:     true,
	})
	if err != nil {
		t.Fatalf("F(2T) failed: %v", err)
	}
	if !slices.Equal(plan2T.Chain, []int{6, 5, 2}) {
		t.Errorf("F(2T) Chain=%v, want [6 5 2]", plan2T.Chain)
	}
	if plan2T.RAMMode != "HALF_RAM(acc_L1+L>=2)" {
		t.Errorf("F(2T) RAMMode=%q, want HALF_RAM(acc_L1+L>=2)", plan2T.RAMMode)
	}
	if plan2T.PeakDiskBytes > 355*giB {
		t.Errorf("F(2T) PeakDiskBytes=%d, want <= 355 GiB", plan2T.PeakDiskBytes)
	}

	// F(2T) forced --compact sb2 -> SB2+[6, 5], <= 285 GiB.
	plan2TSB2, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(2_000_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "sb2",
		GPUGarner:     true,
	})
	if err != nil {
		t.Fatalf("F(2T) sb2 failed: %v", err)
	}
	if plan2TSB2.CompactRoot != 2 || !slices.Equal(plan2TSB2.Chain, []int{6, 5}) || plan2TSB2.PeakDiskBytes > 285*giB {
		t.Errorf("F(2T) sb2 = %+v, want CompactRoot=2 Chain=[6 5] PeakDisk<=285 GiB", plan2TSB2)
	}

	// F(2.42T): switches to CompactRoot=2 (SB2x2), SB2+FULL_RAM(L>=2), <= 350 GiB without ckpt, +0.25*S in "half".
	op242 := parentLimbsForN(2_420_000_000_000)
	plan242, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  op242,
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "auto",
		GPUGarner:     true,
	})
	if err != nil {
		t.Fatalf("F(2.42T) failed: %v", err)
	}
	if plan242.CompactRoot != 2 || plan242.RAMMode != "SB2+FULL_RAM(L>=2)" || plan242.PeakDiskBytes > 350*giB {
		t.Errorf("F(2.42T) = %+v, want CompactRoot=2 SB2+FULL_RAM(L>=2) <= 350 GiB", plan242)
	}

	plan242Half, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:     op242,
		LeafLimbs:        DefaultGPULeafLimbs,
		RAMAvailBytes:    ram5098,
		PhysFreeBytes:    disk447,
		CompactMode:      "auto",
		CheckpointPolicy: "half",
		GPUGarner:        true,
	})
	if err != nil {
		t.Fatalf("F(2.42T) half failed: %v", err)
	}
	expectedHalfCkpt := (op242 * 16) / 4 // 0.25 * S(N)
	diff := int64(plan242Half.CheckpointBytes) - int64(expectedHalfCkpt)
	if diff < -1024 || diff > 1024 {
		t.Errorf("F(2.42T) half CheckpointBytes=%d, want ~%d (0.25*S)", plan242Half.CheckpointBytes, expectedHalfCkpt)
	}
	if plan242Half.PeakDiskBytes+plan242Half.CheckpointBytes > disk412 {
		t.Errorf("F(2.42T) half total disk %d > 412 GiB", plan242Half.PeakDiskBytes+plan242Half.CheckpointBytes)
	}

	// F(2.42T) with --compact off must fail under Profil A.
	if _, offErr := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  op242,
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "off",
		GPUGarner:     true,
	}); !errors.Is(offErr, ErrInsufficientDiskBudget) {
		t.Errorf("F(2.42T) compact=off err=%v, want %v", offErr, ErrInsufficientDiskBudget)
	}

	// F(4T): fails under Profil A (412 GiB), succeeds under Profil B (935 GiB free / 900 GiB usable)
	// with lower total cost than [6, 6, 3].
	op4T := parentLimbsForN(4_000_000_000_000)
	if _, aErr := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  op4T,
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "auto",
		GPUGarner:     true,
	}); !errors.Is(aErr, ErrInsufficientDiskBudget) {
		t.Errorf("F(4T) Profil A err=%v, want %v", aErr, ErrInsufficientDiskBudget)
	}

	plan4T, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  op4T,
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: 935 * giB,
		CompactMode:   "auto",
		GPUGarner:     true,
	})
	if err != nil {
		t.Fatalf("F(4T) Profil B failed: %v", err)
	}
	if slices.Equal(plan4T.Chain, []int{6, 6, 3}) {
		t.Errorf("F(4T) chose suboptimal [6 6 3] instead of lower total-cost chain")
	}
	cost663, ok := evaluateCandidate(ToomPlanRequest{
		OperandLimbs:  op4T,
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: 935 * giB,
		CompactMode:   "off",
		GPUGarner:     true,
		LeafSecSq:     0.59,
		LeafSecMul:    1.05,
		NVMeAggGBs:    3.0,
	}, 0, []int{6, 6, 3})
	if !ok {
		t.Fatal("expected [6,6,3] to be evaluable under Profil B for comparison")
	}
	if plan4T.EstimatedCostSec >= cost663.EstimatedCostSec {
		t.Errorf("F(4T) chosen cost %.2fs >= [6,6,3] cost %.2fs (chain=%v)",
			plan4T.EstimatedCostSec, cost663.EstimatedCostSec, plan4T.Chain)
	}

	// Sensitivity: GPUGarner = false (CPU-CRT VmHWM = 15 GiB): F(1T) stays FULL_RAM(L>=1), F(2T) drops to FULL_RAM(L>=2).
	plan1TNoGarner, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(1_000_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "auto",
		GPUGarner:     false,
	})
	if err != nil || plan1TNoGarner.RAMMode != "FULL_RAM(L>=1)" {
		t.Errorf("F(1T) GPUGarner=false = (%+v, %v), want FULL_RAM(L>=1)", plan1TNoGarner, err)
	}
	plan2TNoGarner, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(2_000_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: ram5098,
		PhysFreeBytes: disk447,
		CompactMode:   "off",
		GPUGarner:     false,
	})
	if err != nil || plan2TNoGarner.RAMMode != "FULL_RAM(L>=2)" {
		t.Errorf("F(2T) GPUGarner=false = (%+v, %v), want FULL_RAM(L>=2)", plan2TNoGarner, err)
	}
}

func TestSolveOptimalToomChainEdgeCases(t *testing.T) {
	t.Parallel()

	// Invalid leaf limbs.
	if _, err := SolveOptimalToomChain(ToomPlanRequest{OperandLimbs: 100, LeafLimbs: 16, RAMAvailBytes: 16 * giB}); !errors.Is(err, ErrInvalidLeafLimbs) {
		t.Errorf("small LeafLimbs err=%v, want %v", err, ErrInvalidLeafLimbs)
	}
	// Zero RAM.
	if _, err := SolveOptimalToomChain(ToomPlanRequest{OperandLimbs: 1000, LeafLimbs: 64, RAMAvailBytes: 0}); !errors.Is(err, ErrInsufficientRAMBudget) {
		t.Errorf("zero RAM err=%v, want %v", err, ErrInsufficientRAMBudget)
	}
	// Single leaf (OperandLimbs <= LeafLimbs).
	p, err := SolveOptimalToomChain(ToomPlanRequest{OperandLimbs: 64, LeafLimbs: 64, RAMAvailBytes: 16 * giB})
	if err != nil || p.EstimatedLeaves != 1 || p.RAMMode != "100%_RAM" {
		t.Errorf("single leaf = (%+v, %v), want 1 leaf 100%%_RAM", p, err)
	}
	// SB3 mode and IsSquare.
	pSB3, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:     parentLimbsForN(2_000_000_000_000),
		LeafLimbs:        DefaultGPULeafLimbs,
		RAMAvailBytes:    5098 * giB / 100,
		PhysFreeBytes:    447 * giB,
		CompactMode:      "sb3",
		CheckpointPolicy: "quarter",
		IsSquare:         true,
		GPUGarner:        true,
	})
	if err != nil || pSB3.CompactRoot != 3 || pSB3.RAMMode != "SB3+FULL_RAM(L>=2)" {
		t.Errorf("SB3 sq = (%+v, %v), want CompactRoot=3 SB3+FULL_RAM(L>=2)", pSB3, err)
	}
	// Invalid compact mode.
	if _, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  1000,
		LeafLimbs:     64,
		RAMAvailBytes: 16 * giB,
		PhysFreeBytes: 100 * giB,
		CompactMode:   "bogus",
	}); err == nil {
		t.Error("expected error on invalid CompactMode")
	}
}

func TestPlanExecutionParityE11AndInprocGuardE06(t *testing.T) {
	t.Parallel()

	// ShouldUseInproc parity.
	if !ShouldUseInproc("auto", 10, 0) {
		t.Error("expected auto N=10 leaf=0 to use inproc")
	}
	if !ShouldUseInproc("inproc", 1_000_000_000_000, 64) {
		t.Error("expected explicit inproc to use inproc")
	}
	if ShouldUseInproc("auto", 10, 64) {
		t.Error("expected auto N=10 leaf=64 to leave inproc (E-11)")
	}
	if ShouldUseInproc("auto", R1AutoMaxIndex+1, 0) {
		t.Error("expected auto N>50M to leave inproc")
	}
	if ShouldUseInproc("cpu", 10, 0) {
		t.Error("expected cpu N=10 to leave inproc")
	}

	// R0 with nil host: ProbeInvoked == false.
	pR0, err := PlanExecution(PlanOptions{TargetN: 10, Engine: "auto"}, nil)
	if err != nil {
		t.Fatalf("PlanExecution(R0) failed: %v", err)
	}
	if pR0.Regime != "R0" || pR0.ProbeInvoked || !pR0.OK || pR0.LocalCUCost != 0 {
		t.Errorf("pR0 = %+v, want R0 ProbeInvoked=false OK=true LocalCUCost=0", pR0)
	}

	// R1 with nil host: ProbeInvoked == false.
	pR1, err := PlanExecution(PlanOptions{TargetN: 1_000_000, Engine: "auto"}, nil)
	if err != nil {
		t.Fatalf("PlanExecution(R1) failed: %v", err)
	}
	if pR1.Regime != "R1" || pR1.ProbeInvoked || !pR1.OK {
		t.Errorf("pR1 = %+v, want R1 ProbeInvoked=false OK=true", pR1)
	}

	// E-11: auto N=10 with LeafLimbsOverride=64 MUST NOT stay in R0.
	hostA := &HostInfo{
		RAMTotalBytes:     51 * giB,
		RAMAvailBytes:     50 * giB,
		SpillDir:          "/var/tmp/spill",
		SpillFS:           "ext4",
		SpillFSSafe:       true,
		DiskFreeBytes:     447 * giB,
		DiskUsableBytes:   412 * giB,
		DiskProfile:       DiskProfileA,
		HasGPU:            true,
		GPUVRAMTotalBytes: 16 * giB,
	}
	pE11, err := PlanExecution(PlanOptions{TargetN: 10, Engine: "auto", LeafLimbsOverride: 64}, hostA)
	if err != nil {
		t.Fatalf("PlanExecution(E-11) failed: %v", err)
	}
	if pE11.Regime == "R0" || !pE11.ProbeInvoked {
		t.Errorf("E-11 violated: N=10 leaf=64 got Regime=%q ProbeInvoked=%v", pE11.Regime, pE11.ProbeInvoked)
	}

	// E-06: --engine inproc on 1T with 50 GiB RAM MUST reject with ErrInprocRAMExceeded.
	if _, e06Err := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "inproc"}, hostA); !errors.Is(e06Err, ErrInprocRAMExceeded) {
		t.Errorf("PlanExecution(1T, inproc) err = %v, want %v", e06Err, ErrInprocRAMExceeded)
	}

	// Unsafe spill path rejected in R3.
	badHost := *hostA
	badHost.SpillDir = `G:\My Drive\fib`
	if _, gErr := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "cuda"}, &badHost); !errors.Is(gErr, ErrSpillFilesystemRejected) {
		t.Errorf("PlanExecution(1T, G:) err = %v, want %v", gErr, ErrSpillFilesystemRejected)
	}

	// Zero DiskFreeBytes rejected fail-closed in R3.
	zeroDiskHost := *hostA
	zeroDiskHost.DiskFreeBytes = 0
	zeroDiskHost.DiskUsableBytes = 0
	if _, zErr := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "cuda"}, &zeroDiskHost); !errors.Is(zErr, ErrInsufficientDiskBudget) {
		t.Errorf("PlanExecution(1T, 0 disk) err = %v, want %v", zErr, ErrInsufficientDiskBudget)
	}

	// Invalid LeafLimbsOverride in [1..31] rejected.
	if _, lErr := PlanExecution(PlanOptions{TargetN: 10, Engine: "cpu", LeafLimbsOverride: 16}, hostA); !errors.Is(lErr, ErrInvalidLeafLimbs) {
		t.Errorf("PlanExecution(leaf=16) err = %v, want %v", lErr, ErrInvalidLeafLimbs)
	}

	// R3 valid plan on 1T Profil A.
	p1T, err := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "cuda", Format: "sci"}, hostA)
	if err != nil {
		t.Fatalf("PlanExecution(1T, cuda) failed: %v", err)
	}
	if p1T.Regime != "R3" || !p1T.OK || p1T.LeafLimbs != DefaultGPULeafLimbs || p1T.DiskProfile != DiskProfileA {
		t.Errorf("p1T = %+v", p1T)
	}
}

func TestCalibrateGPULeafLimbsDatacenter(t *testing.T) {
	t.Parallel()

	cases := []struct {
		vram uint64
		want uint64
	}{
		{0, 3 << 26},
		{16 * giB, 3 << 26}, // 1.50 GiB local RTX 5080
		{24 * giB, 5 << 26}, // 2.50 GiB L4
		{40 * giB, 1 << 29}, // 4.00 GiB A100 40G
		{80 * giB, 1 << 30}, // 8.00 GiB A100/H100 80G
		{96 * giB, 5 << 28}, // 10.00 GiB G4 96G
	}
	for _, tc := range cases {
		if got := CalibrateGPULeafLimbs(tc.vram); got != tc.want {
			t.Errorf("CalibrateGPULeafLimbs(%d GiB) = %d, want %d", tc.vram/giB, got, tc.want)
		}
	}
}

func TestProbeAndProbeRAMOnlyLive(t *testing.T) {
	t.Parallel()

	total, avail, err := ProbeRAMOnly()
	if err != nil {
		t.Fatalf("ProbeRAMOnly failed: %v", err)
	}
	if total == 0 || avail == 0 || avail > total {
		t.Errorf("ProbeRAMOnly = (total=%d, avail=%d), want 0 < avail <= total", total, avail)
	}

	spillDir := t.TempDir()
	host, err := Probe(context.Background(), spillDir, "")
	if err != nil {
		t.Fatalf("Probe(%q) failed: %v", spillDir, err)
	}
	if host.CPUCores < 1 || host.RAMTotalBytes == 0 || host.DiskFreeBytes == 0 {
		t.Errorf("unexpected Probe HostInfo: %+v", host)
	}
	if host.OS != runtime.GOOS || host.Arch != runtime.GOARCH {
		t.Errorf("Probe OS/Arch = %s/%s, want %s/%s", host.OS, host.Arch, runtime.GOOS, runtime.GOARCH)
	}

	// Default spillDir ("") uses os.TempDir().
	hostDef, err := Probe(context.Background(), "", "")
	if err != nil {
		t.Fatalf("Probe(default spillDir) failed: %v", err)
	}
	if hostDef.SpillDir == "" {
		t.Error("expected non-empty SpillDir when defaulting to os.TempDir()")
	}
}

func TestSysinfoAdditionalBranchesAndHelpers(t *testing.T) {
	t.Parallel()

	// Empty engine defaults to auto in ShouldUseInproc.
	if !ShouldUseInproc("", 10, 0) {
		t.Error("expected empty engine to behave as auto for N=10")
	}
	if ShouldUseInproc("", R1AutoMaxIndex+1, 0) {
		t.Error("expected empty engine to leave inproc for N > 50M")
	}

	// IsUnsafeSpillPath substring drivefs.
	if unsafe, _ := IsUnsafeSpillPath("/mnt/x", "custom-drivefs"); !unsafe {
		t.Error("expected drivefs substring to be rejected")
	}

	// PlanExecution with TargetN=0 (limbsCount(0)), TargetN > MaxSupportedIndex, host == nil.
	p0, err := PlanExecution(PlanOptions{TargetN: 0, Engine: "auto"}, nil)
	if err != nil || p0.Bitlen != 0 || p0.Limbs != 0 || p0.ResultBytes != 24 {
		t.Errorf("PlanExecution(0) = (%+v, %v)", p0, err)
	}
	if _, maxErr := PlanExecution(PlanOptions{TargetN: MaxSupportedIndex + 1}, nil); maxErr == nil {
		t.Error("expected error for TargetN > MaxSupportedIndex")
	}
	if _, nilErr := PlanExecution(PlanOptions{TargetN: 100_000_000, Engine: "cpu"}, nil); !errors.Is(nilErr, ErrInsufficientRAMBudget) {
		t.Errorf("PlanExecution(nil host) err = %v, want %v", nilErr, ErrInsufficientRAMBudget)
	}

	// PlanExecution R1 with N > 50M using live ProbeRAMOnly (nil host) on small feasible N.
	pInproc51M, err := PlanExecution(PlanOptions{TargetN: R1AutoMaxIndex + 1, Engine: "inproc"}, nil)
	if err != nil || pInproc51M.Regime != "R1" || !pInproc51M.OK {
		t.Errorf("PlanExecution(50M+1, inproc, nil host) = (%+v, %v)", pInproc51M, err)
	}

	// PlanExecution CPU engine in R2 and R3, auto fallback to CPU, DiskUsableBytes auto-derived.
	cpuHost := &HostInfo{
		RAMTotalBytes: 51 * giB,
		RAMAvailBytes: 50 * giB,
		SpillDir:      "/var/tmp/spill",
		SpillFS:       "ext4",
		SpillFSSafe:   true,
		DiskFreeBytes: 447 * giB,
		HasGPU:        false,
	}
	pCPUR2, err := PlanExecution(PlanOptions{TargetN: 100_000_000, Engine: "auto"}, cpuHost)
	if err != nil || pCPUR2.Engine != "cpu" || pCPUR2.Regime != "R2" || pCPUR2.DiskProfile != DiskProfileA {
		t.Errorf("pCPUR2 = (%+v, %v)", pCPUR2, err)
	}
	// R2 with N=0 forced on CPU exercises parentLimbs=1 path.
	pCPUR2Zero, err := PlanExecution(PlanOptions{TargetN: 0, Engine: "cpu"}, cpuHost)
	if err != nil || pCPUR2Zero.Regime != "R2" {
		t.Errorf("pCPUR2Zero = (%+v, %v)", pCPUR2Zero, err)
	}
	// R2 with insufficient RAM.
	tinyHost := &HostInfo{RAMAvailBytes: 1024, DiskFreeBytes: 447 * giB, SpillDir: "/tmp", SpillFS: "ext4"}
	if _, r2Err := PlanExecution(PlanOptions{TargetN: 100_000_000, Engine: "cpu"}, tinyHost); !errors.Is(r2Err, ErrInsufficientRAMBudget) {
		t.Errorf("tinyHost R2 err = %v, want %v", r2Err, ErrInsufficientRAMBudget)
	}
	// R3 compact modes (SB2, SB3, 100%_RAM via F(100B)).
	gpuHost := &HostInfo{
		RAMTotalBytes:     51 * giB,
		RAMAvailBytes:     5098 * giB / 100,
		SpillDir:          "/var/tmp/spill",
		SpillFS:           "ext4",
		DiskFreeBytes:     447 * giB,
		HasGPU:            true,
		GPUVRAMTotalBytes: 16 * giB,
	}
	p100B, err := PlanExecution(PlanOptions{TargetN: 100_000_000_000, Engine: "cuda"}, gpuHost)
	if err != nil || p100B.Strategy != "ooc-toom-ram" {
		t.Errorf("p100B = (%+v, %v), want ooc-toom-ram", p100B, err)
	}
	p2TSB2, err := PlanExecution(PlanOptions{TargetN: 2_000_000_000_000, Engine: "cuda", CompactMode: "sb2"}, gpuHost)
	if err != nil || p2TSB2.Strategy != "ooc-sb2-compact" {
		t.Errorf("p2TSB2 = (%+v, %v), want ooc-sb2-compact", p2TSB2, err)
	}
	p2TSB3, err := PlanExecution(PlanOptions{TargetN: 2_000_000_000_000, Engine: "cuda", CompactMode: "sb3"}, gpuHost)
	if err != nil || p2TSB3.Strategy != "ooc-sb3-compact" {
		t.Errorf("p2TSB3 = (%+v, %v), want ooc-sb3-compact", p2TSB3, err)
	}
	if _, p4Err := PlanExecution(PlanOptions{TargetN: 4_000_000_000_000, Engine: "cuda"}, gpuHost); !errors.Is(p4Err, ErrInsufficientDiskBudget) {
		t.Errorf("p4T Profil A err = %v, want %v", p4Err, ErrInsufficientDiskBudget)
	}

	// calibrateCPULeafLimbs clamping bounds.
	if got := calibrateCPULeafLimbs(0); got != 4096 {
		t.Errorf("calibrateCPULeafLimbs(0) = %d, want 4096", got)
	}
	if got := calibrateCPULeafLimbs(^uint64(0)); got != Max15SmoothNTTLen/2 {
		t.Errorf("calibrateCPULeafLimbs(max) = %d, want %d", got, Max15SmoothNTTLen/2)
	}

	// computeRAMBudget for small host <= 6 GiB, computeUsableDisk <= 35 GiB.
	if got := computeRAMBudget(4 * giB); got != 4*giB {
		t.Errorf("computeRAMBudget(4 GiB) = %d, want 4 GiB", got)
	}
	if got := computeUsableDisk(20 * giB); got != 0 {
		t.Errorf("computeUsableDisk(20 GiB) = %d, want 0", got)
	}

	// SolveOptimalToomChain checkpoint policies ("auto", "all", invalid) and baseRAM > ramBudget.
	if _, cpErr := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:     1000,
		LeafLimbs:        64,
		RAMAvailBytes:    16 * giB,
		PhysFreeBytes:    100 * giB,
		CheckpointPolicy: "bogus",
	}); cpErr == nil {
		t.Error("expected error for bogus CheckpointPolicy")
	}
	if _, ramErr := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:  parentLimbsForN(1_000_000_000_000),
		LeafLimbs:     DefaultGPULeafLimbs,
		RAMAvailBytes: 4 * giB,
		PhysFreeBytes: 447 * giB,
		GPUGarner:     true,
	}); !errors.Is(ramErr, ErrInsufficientRAMBudget) {
		t.Errorf("baseRAM > ramBudget err = %v, want %v", ramErr, ErrInsufficientRAMBudget)
	}
	if _, ok := computeCheckpointOverhead("auto", 2, 100*giB, 175*giB, 250*giB); !ok {
		t.Error("expected auto checkpoint half to fit")
	}
	if _, ok := computeCheckpointOverhead("auto", 2, 100*giB, 175*giB, 180*giB); ok {
		t.Error("expected auto checkpoint to fail when neither half nor quarter fits")
	}
	if got, ok := computeCheckpointOverhead("all", 2, 100*giB, 175*giB, 300*giB); !ok || got != 75*giB {
		t.Errorf("all ckpt = (%d, %v), want (%d, true)", got, ok, 75*giB)
	}
	if _, ok := computeCheckpointOverhead("invalid", 0, 100*giB, 0, 100*giB); ok {
		t.Error("expected invalid policy to return false")
	}

	// toomLevelRWFull / toomLevelRWHalf / estimateLeaves / isBetterPlan tie-breakers.
	for _, k := range []int{2, 3, 4, 5, 6, 99} {
		if toomLevelRWFull(k, false) <= 0 || toomLevelRWFull(k, true) <= 0 || toomLevelRWHalf(k) <= 0 {
			t.Errorf("non-positive RW for k=%d", k)
		}
		if smallPositiveUint64(k) == 0 || toomLeafFactor(k) == 0 {
			t.Errorf("zero arity helper for k=%d", k)
		}
	}
	if estimateLeaves(2, []int{4}, true) != 3*7 {
		t.Error("unexpected SB2 sq leaves")
	}
	if estimateLeaves(3, []int{4}, false) != 9*7 {
		t.Error("unexpected SB3 mul leaves")
	}
	a := ToomPlan{EstimatedCostSec: 100, PeakDiskBytes: 10, EstimatedLeaves: 5, PeakRAMBytes: 10}
	b := ToomPlan{EstimatedCostSec: 100, PeakDiskBytes: 20, EstimatedLeaves: 5, PeakRAMBytes: 10}
	if !isBetterPlan(a, b) {
		t.Error("expected smaller PeakDisk tie-breaker")
	}
	b.PeakDiskBytes = 10
	b.EstimatedLeaves = 8
	if !isBetterPlan(a, b) {
		t.Error("expected smaller EstimatedLeaves tie-breaker")
	}
	b.EstimatedLeaves = 5
	b.PeakRAMBytes = 20
	if !isBetterPlan(a, b) {
		t.Error("expected smaller PeakRAM tie-breaker")
	}

	// parseNvidiaSMIOutput valid and malformed lines.
	gpuName, totalV, freeV, ok := parseNvidiaSMIOutput([]byte("\nmalformed\nbad, x, y\nNVIDIA GeForce RTX 5080 Laptop GPU, 16303, 14692\n"))
	if !ok || gpuName != "NVIDIA GeForce RTX 5080 Laptop GPU" || totalV != 16303*miBBytes || freeV != 14692*miBBytes {
		t.Errorf("parseNvidiaSMIOutput = (%q, %d, %d, %v)", gpuName, totalV, freeV, ok)
	}
	if _, _, _, okEmpty := parseNvidiaSMIOutput([]byte("")); okEmpty {
		t.Error("expected empty nvidia-smi output to return ok=false")
	}

	// findWorkerBinary with a real executable file in temp workerDir.
	wdir := t.TempDir()
	binName := "fibtitan-cpu"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(wdir, binName)
	if wErr := os.WriteFile(binPath, []byte("stub"), 0o700); wErr != nil {
		t.Fatalf("write stub worker: %v", wErr)
	}
	found := findWorkerBinary("fibtitan-cpu", wdir)
	if found != binPath {
		t.Errorf("findWorkerBinary = %q, want %q", found, binPath)
	}
	if findWorkerBinary("nonexistent-fibtitan-worker-xyz", wdir) != "" {
		t.Error("expected missing worker binary to return empty path")
	}

	// parseProcMeminfo edge cases: avail > total, non-numeric, colonless lines.
	tot, av, err := parseProcMeminfo([]byte("no_colon\nBad: abc kB\nEmpty:\nMemTotal: 100 kB\nMemAvailable: 200 kB\n"))
	if err != nil || tot != 100*1024 || av != 100*1024 {
		t.Errorf("clamped meminfo = (%d, %d, %v)", tot, av, err)
	}

	// parseMountsForPath fallback when empty and unescaping spaces.
	mp, fs := parseMountsForPath("/some/path", []byte("short line\n"))
	if mp != "/" || fs != "" {
		t.Errorf("empty mounts = (%q, %q)", mp, fs)
	}

	// resolveWSL2DiskFree error and 0-byte non-WSL2 paths.
	if _, _, permErr := resolveWSL2DiskFree("/tmp", "ext4", false, func(string) (uint64, error) {
		return 0, os.ErrPermission
	}); !errors.Is(permErr, ErrInsufficientDiskBudget) {
		t.Errorf("statfs error = %v, want %v", permErr, ErrInsufficientDiskBudget)
	}
	if _, _, zeroErr := resolveWSL2DiskFree("/tmp", "ext4", false, func(string) (uint64, error) {
		return 0, nil
	}); !errors.Is(zeroErr, ErrInsufficientDiskBudget) {
		t.Errorf("0-byte non-WSL2 = %v, want %v", zeroErr, ErrInsufficientDiskBudget)
	}

	// Saturating arithmetic and division helpers.
	if satMul64(^uint64(0), 2) != ^uint64(0) {
		t.Error("satMul64 did not saturate")
	}
	if satAdd64(^uint64(0), 1) != ^uint64(0) {
		t.Error("satAdd64 did not saturate")
	}
	if ceilDiv(0, 5) != 0 || ceilDiv(5, 0) != 0 || ceilDiv(5, 2) != 3 {
		t.Error("ceilDiv mismatch")
	}
	if scaleRatioCeil(0, 2, 3) != 0 || scaleRatioCeil(^uint64(0), 2, 1) != ^uint64(0) || scaleRatioCeil(5, 1, 2) != 3 {
		t.Error("scaleRatioCeil mismatch")
	}
}

// TestSolveOptimalToomChainPRDMatrix locks 1:1 parity with C++20 engines/common/toom_ooc.hpp
// (test_solve_optimal_toom_chain_matches_go_and_prd) across all PRD §3.3 milestones (T2.5).
func TestSolveOptimalToomChainPRDMatrix(t *testing.T) {
	t.Parallel()

	ram5098 := 5098 * giB / 100
	disk447 := 447 * giB
	disk412 := 412 * giB
	disk1000 := 1000 * giB
	ram45 := 45 * giB

	type milestone struct {
		name             string
		n                uint64
		physFree         uint64
		compactMode      string
		checkpointPolicy string
		gpuGarner        bool
		wantRoot         int
		wantChain        []int
		wantRAMMode      string
		maxDiskGiB       uint64
	}

	cases := []milestone{
		{"100B", 100_000_000_000, disk447, "auto", "", true, 0, []int{3}, "100%_RAM", 0},
		{"250B", 250_000_000_000, disk447, "auto", "", true, 0, []int{3, 3}, "FULL_RAM(L>=1)", 41},
		{"500B", 500_000_000_000, disk447, "auto", "", true, 0, []int{4, 4}, "FULL_RAM(L>=1)", 82},
		{"1T_half", 1_000_000_000_000, disk447, "auto", "half", true, 0, []int{6, 5}, "FULL_RAM(L>=1)", 165},
		{"1.5T", 1_500_000_000_000, disk447, "auto", "", true, 0, []int{5, 4, 3}, "HALF_RAM(acc_L1+L>=2)", 268},
		{"2T_auto", 2_000_000_000_000, disk447, "auto", "", true, 0, []int{6, 5, 2}, "HALF_RAM(acc_L1+L>=2)", 355},
		{"2T_sb2", 2_000_000_000_000, disk447, "sb2", "", true, 2, []int{6, 5}, "SB2+FULL_RAM(L>=2)", 285},
		{"2.42T_auto", 2_420_000_000_000, disk447, "auto", "", true, 2, []int{6, 6}, "SB2+FULL_RAM(L>=2)", 350},
		{"3.21T_profB", 3_210_000_000_000, disk1000, "auto", "", true, 0, []int{6, 4, 4}, "FULL_RAM(L>=2)", 610},
		{"4T_profB_off", 4_000_000_000_000, disk1000, "off", "", true, 0, []int{5, 5, 5}, "FULL_RAM(L>=2)", 780},
		{"4T_profB_sb2", 4_000_000_000_000, disk1000, "sb2", "", true, 2, []int{6, 5, 2}, "SB2+HALF_RAM(acc_L2)", 605},
		{"4.39T_profB", 4_390_000_000_000, disk1000, "off", "", true, 0, []int{5, 5, 5}, "FULL_RAM(L>=2)", 855},
		{"1T_no_garner", 1_000_000_000_000, disk447, "auto", "", false, 0, []int{6, 5}, "FULL_RAM(L>=1)", 165},
		{"2T_no_garner", 2_000_000_000_000, disk447, "off", "", false, 0, []int{4, 4, 4}, "FULL_RAM(L>=2)", 405},
	}

	for _, tc := range cases {
		p, err := SolveOptimalToomChain(ToomPlanRequest{
			OperandLimbs:     parentLimbsForN(tc.n),
			LeafLimbs:        DefaultGPULeafLimbs,
			RAMAvailBytes:    ram5098,
			PhysFreeBytes:    tc.physFree,
			CompactMode:      tc.compactMode,
			CheckpointPolicy: tc.checkpointPolicy,
			GPUGarner:        tc.gpuGarner,
		})
		if err != nil {
			t.Fatalf("milestone %s failed: %v", tc.name, err)
		}
		if p.CompactRoot != tc.wantRoot {
			t.Errorf("%s: CompactRoot = %d, want %d", tc.name, p.CompactRoot, tc.wantRoot)
		}
		if !slices.Equal(p.Chain, tc.wantChain) {
			t.Errorf("%s: Chain = %v, want %v", tc.name, p.Chain, tc.wantChain)
		}
		if p.RAMMode != tc.wantRAMMode {
			t.Errorf("%s: RAMMode = %q, want %q", tc.name, p.RAMMode, tc.wantRAMMode)
		}
		if p.PeakRAMBytes > ram45 {
			t.Errorf("%s: PeakRAMBytes = %d exceeds 45 GiB", tc.name, p.PeakRAMBytes)
		}
		if p.PeakDiskBytes > tc.maxDiskGiB*giB {
			t.Errorf("%s: PeakDiskBytes = %d exceeds %d GiB", tc.name, p.PeakDiskBytes, tc.maxDiskGiB)
		}
		if tc.physFree == disk447 && p.PeakDiskBytes+p.CheckpointBytes > disk412 {
			t.Errorf("%s: PeakDisk+Ckpt = %d exceeds Profil A 412 GiB", tc.name, p.PeakDiskBytes+p.CheckpointBytes)
		}
	}
}

func TestIOBackendModeClassificationAndProbe(t *testing.T) {
	t.Parallel()

	// Sysctl parser edge cases.
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"0\n", 0},
		{"1\n", 1},
		{"2\n", 2},
		{"-1", 0},
		{"invalid", 0},
		{"", 0},
	} {
		if got := parseIoUringDisabledSysctl([]byte(tc.raw)); got != tc.want {
			t.Errorf("parseIoUringDisabledSysctl(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	// Decision tree covering O_DIRECT failure, seccomp ENOSYS/EPERM, sysctl=1/2, and root.
	cases := []struct {
		name           string
		oDirectOK      bool
		sysctlDisabled int
		isRoot         bool
		uringBlocked   bool
		want           string
	}{
		{"o_direct_einval", false, 0, false, false, IOBackendBufferedFadvise},
		{"o_direct_einval_and_blocked", false, 2, false, true, IOBackendBufferedFadvise},
		{"seccomp_eperm_o_direct_ok", true, 0, false, true, IOBackendPreadPoolDirect},
		{"sysctl_disabled_all", true, 2, true, false, IOBackendPreadPoolDirect},
		{"sysctl_disabled_unpriv", true, 1, false, false, IOBackendPreadPoolDirect},
		{"sysctl_1_root_allowed", true, 1, true, false, IOBackendIoUringDirect},
		{"full_io_uring_direct", true, 0, false, false, IOBackendIoUringDirect},
	}
	for _, tc := range cases {
		got := resolveIOBackendMode(tc.oDirectOK, tc.sysctlDisabled, tc.isRoot, tc.uringBlocked)
		if got != tc.want {
			t.Errorf("%s: resolveIOBackendMode = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Live probe under a fresh TempDir must return a valid mode and leave 0 residual files (D-08).
	tmpDir := t.TempDir()
	mode := probeIOBackendOS(tmpDir)
	switch mode {
	case IOBackendIoUringDirect, IOBackendPreadPoolDirect, IOBackendBufferedFadvise:
	default:
		t.Fatalf("unexpected live probeIOBackendOS mode %q", mode)
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", tmpDir, err)
	}
	if len(entries) != 0 {
		t.Errorf("D-08 violation: probeIOBackendOS left %d residual entries in %s", len(entries), tmpDir)
	}

	// Empty spillDir falls back cleanly without error.
	if emptyMode := probeIOBackendOS(""); emptyMode != IOBackendBufferedFadvise {
		t.Errorf("probeIOBackendOS(\"\") = %q, want %q", emptyMode, IOBackendBufferedFadvise)
	}
}

func TestExecutionPlanTBWAndCostProjections(t *testing.T) {
	t.Parallel()

	// R0/R1/R2 plans have zero projected TBW.
	for _, n := range []uint64{10, 1000} {
		p, err := PlanExecution(PlanOptions{TargetN: n, Engine: "inproc"}, nil)
		if err != nil {
			t.Fatalf("PlanExecution(%d) failed: %v", n, err)
		}
		if p.EstimatedTBWGiB != 0 || p.EstimatedRWFactor != 0 {
			t.Errorf("R0/R1 N=%d expected 0 TBW/RW, got tbw=%.2f rw=%.2f", n, p.EstimatedTBWGiB, p.EstimatedRWFactor)
		}
	}

	hostA := &HostInfo{
		RAMAvailBytes:     5098 * giB / 100,
		DiskFreeBytes:     447 * giB,
		DiskUsableBytes:   412 * giB,
		DiskProfile:       DiskProfileA,
		SpillDir:          "/var/tmp/fibtitan_spill",
		SpillFS:           "ext4",
		HasGPU:            true,
		GPUVRAMTotalBytes: 16 * giB,
	}
	// R2 direct: F(10B) fits in single leaf -> 0 TBW.
	pR2, err := PlanExecution(PlanOptions{TargetN: 10_000_000_000, Engine: "cuda", Format: "sci"}, hostA)
	if err != nil || pR2.Regime != "R2" || pR2.EstimatedTBWGiB != 0 {
		t.Fatalf("R2 F(10B) = (%+v, %v), want R2 with 0 TBW", pR2, err)
	}

	// Profil A (250B..2420B): positive cost/RW/TBW and cumulative sum <= 2500 GiB.
	var sumA float64
	for _, tc := range []struct {
		n       uint64
		compact string
	}{
		{250_000_000_000, "off"},
		{500_000_000_000, "off"},
		{1_000_000_000_000, "off"},
		{1_500_000_000_000, "off"},
		{2_000_000_000_000, "off"},
		{2_420_000_000_000, "sb2"},
	} {
		p, pErr := PlanExecution(PlanOptions{TargetN: tc.n, Engine: "cuda", Format: "sci", CompactMode: tc.compact}, hostA)
		if pErr != nil {
			t.Fatalf("Profil A N=%d failed: %v", tc.n, pErr)
		}
		if p.EstimatedCostSec <= 0 || p.EstimatedRWFactor <= 0 || p.EstimatedTBWGiB <= 0 {
			t.Errorf("Profil A N=%d expected positive projections, got cost=%.2f rw=%.2f tbw=%.2f",
				tc.n, p.EstimatedCostSec, p.EstimatedRWFactor, p.EstimatedTBWGiB)
		}
		sumA += p.EstimatedTBWGiB
	}
	if sumA <= 0 || sumA > 2500.0 {
		t.Errorf("Profil A cumulative TBW = %.2f GiB, want in (0, 2500]", sumA)
	}

	// Opt-in bin output adds FIBC result size to EstimatedTBWGiB.
	p1TSci, err := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "cuda", Format: "sci", CompactMode: "off"}, hostA)
	if err != nil {
		t.Fatalf("F(1T) sci failed: %v", err)
	}
	p1TBin, err := PlanExecution(PlanOptions{TargetN: 1_000_000_000_000, Engine: "cuda", Format: "bin", CompactMode: "off"}, hostA)
	if err != nil {
		t.Fatalf("F(1T) bin failed: %v", err)
	}
	if p1TBin.EstimatedTBWGiB <= p1TSci.EstimatedTBWGiB {
		t.Errorf("F(1T) bin TBW (%.2f) must exceed sci TBW (%.2f)", p1TBin.EstimatedTBWGiB, p1TSci.EstimatedTBWGiB)
	}

	// Profil B (3210B..4390B): requires >= 1000 GiB free and cumulative TBW > 2500 GiB.
	hostB := *hostA
	hostB.DiskFreeBytes = 1000 * giB
	hostB.DiskUsableBytes = 965 * giB
	hostB.DiskProfile = DiskProfileB
	var sumB float64
	for _, tc := range []struct {
		n       uint64
		compact string
	}{
		{3_210_000_000_000, "off"},
		{4_000_000_000_000, "sb2"},
		{4_390_000_000_000, "off"},
	} {
		p, pErr := PlanExecution(PlanOptions{TargetN: tc.n, Engine: "cuda", Format: "sci", CompactMode: tc.compact}, &hostB)
		if pErr != nil {
			t.Fatalf("Profil B N=%d failed: %v", tc.n, pErr)
		}
		sumB += p.EstimatedTBWGiB
	}
	if sumB <= 2500.0 {
		t.Errorf("Profil B cumulative TBW = %.2f GiB, expected > 2500 GiB requiring explicit raise", sumB)
	}
}
