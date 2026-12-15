package sysinfo

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRAMPolicyAndDiskGuard(t *testing.T) {
	// Test RAM policy thresholds 33 GiB / 23 GiB and --spill off under 29.4 GiB.
	const avail29_4 = uint64(29400) * GiB / 1000
	const avail33 = 33 * GiB
	const avail23 = 23 * GiB
	const avail22_9 = uint64(22900) * GiB / 1000

	mode, err := SelectRAMPolicy(avail33, "auto", 0)
	if err != nil || mode != MemoryModeRAM {
		t.Fatalf("33 GiB auto got (%q, %v), want (%q, nil)", mode, err, MemoryModeRAM)
	}

	mode, err = SelectRAMPolicy(avail29_4, "auto", 0)
	if err != nil || mode != MemoryModeSpillODirect {
		t.Fatalf("29.4 GiB auto got (%q, %v), want (%q, nil)", mode, err, MemoryModeSpillODirect)
	}

	mode, err = SelectRAMPolicy(avail23, "on", 0)
	if err != nil || mode != MemoryModeSpillODirect {
		t.Fatalf("23 GiB spill=on got (%q, %v), want (%q, nil)", mode, err, MemoryModeSpillODirect)
	}

	// --spill off under 29.4 GiB must fail with exit 4 tokens.
	_, err = SelectRAMPolicy(avail29_4, "off", 0)
	if !errors.Is(err, ErrHostRAMInsufficient) {
		t.Fatalf("29.4 GiB --spill off err = %v, want ErrHostRAMInsufficient", err)
	}
	msg := err.Error()
	for _, tok := range []string{"mem_available_bytes=", "required_bytes=", "max_supported_n=", "requested_bytes=", "free_bytes="} {
		if !strings.Contains(msg, tok) {
			t.Errorf("--spill off error %q missing token %q", msg, tok)
		}
	}

	// Below 23 GiB always fails for 100B auto or spill=on.
	for _, flag := range []string{"auto", "on", "off"} {
		_, err = SelectRAMPolicy(avail22_9, flag, 0)
		if !errors.Is(err, ErrHostRAMInsufficient) {
			t.Fatalf("22.9 GiB flag=%s err = %v, want ErrHostRAMInsufficient", flag, err)
		}
		for _, tok := range []string{"mem_available_bytes=", "required_bytes=", "max_supported_n=", "requested_bytes=", "free_bytes="} {
			if !strings.Contains(err.Error(), tok) {
				t.Errorf("22.9 GiB flag=%s missing token %q in %q", flag, tok, err.Error())
			}
		}
	}

	// Smaller N (< 23 GiB peak) obeys 1.15x peakNeeded rule.
	mode, err = SelectRAMPolicy(4*GiB, "auto", 2*GiB)
	if err != nil || mode != MemoryModeRAM {
		t.Fatalf("4 GiB for 2 GiB peak got (%q, %v), want ram", mode, err)
	}
	_, err = SelectRAMPolicy(2*GiB, "auto", 2*GiB)
	if !errors.Is(err, ErrHostRAMInsufficient) {
		t.Fatalf("2 GiB for 2 GiB peak (needs 2.3 GiB) err = %v", err)
	}

	// Linear scaling beyond 100B (ref100BPeak = limbsForFib(100B)*30).
	peak200B := limbsForFib(200_000_000_000) * 30
	mode, err = SelectRAMPolicy(52*GiB, "auto", peak200B)
	if err != nil || mode != MemoryModeSpillODirect {
		t.Fatalf("52 GiB for 200B auto got (%q, %v), want spill-odirect", mode, err)
	}
	peak250B := limbsForFib(250_000_000_000) * 30
	if _, err = SelectRAMPolicy(52*GiB, "auto", peak250B); !errors.Is(err, ErrHostRAMInsufficient) {
		t.Fatalf("52 GiB for 250B auto got err=%v, want ErrHostRAMInsufficient", err)
	}
	if _, err = SelectRAMPolicy(70*GiB, "off", peak250B); !errors.Is(err, ErrHostRAMInsufficient) {
		t.Fatalf("70 GiB for 250B --spill off got err=%v, want ErrHostRAMInsufficient", err)
	}
	if got := mulDivCeil64(10, 2, 0); got != math.MaxUint64 {
		t.Fatalf("mulDivCeil64 div0 = %d, want MaxUint64", got)
	}
	if got := mulDivCeil64(math.MaxUint64, math.MaxUint64, 1); got != math.MaxUint64 {
		t.Fatalf("mulDivCeil64 overflow = %d, want MaxUint64", got)
	}

	// Invalid spill flag must fail clearly.
	if _, sErr := SelectRAMPolicy(avail33, "bogus", 0); sErr == nil {
		t.Error("expected error for invalid spill flag")
	}
}

func TestSelectVRAMTierAndAll7Enums(t *testing.T) {
	tiers := AllVRAMTiers()
	if len(tiers) != 7 {
		t.Fatalf("AllVRAMTiers len = %d, want 7", len(tiers))
	}
	seen := make(map[VRAMTier]bool, len(tiers))
	for _, tier := range tiers {
		if seen[tier] {
			t.Fatalf("duplicate VRAM tier enum %q", tier)
		}
		seen[tier] = true
	}

	const (
		n10B  uint64 = 10_000_000_000
		n50B  uint64 = 50_000_000_000
		n100B uint64 = 100_000_000_000
		n250B uint64 = 250_000_000_000
		n500B uint64 = 500_000_000_000
	)

	// Verify exact parametric guard thresholds across 10B, 50B, 100B, 250B, 500B and all 7 tiers.
	checks := []struct {
		maxN   uint64
		tier   VRAMTier
		wantGB float64
	}{
		{n100B, VRAMTierC0Direct, 40.00},
		{n50B, VRAMTierC0Direct, 20.50},
		{n100B, VRAMTierC0Kara, 35.00},
		{n50B, VRAMTierC0Kara, 18.00},
		{n250B, VRAMTierCi2Buf, 60.50},
		{n100B, VRAMTierCiPlus, 15.50},
		{n100B, VRAMTierCiiB, 13.00},
		{n100B, VRAMTierCi, 11.00},
		{n500B, VRAMTierCi, 50.00},
		{n50B, VRAMTierCiiB, 6.85},
		{n50B, VRAMTierCi, 5.80},
		{n10B, VRAMTierCiiB, 1.90},
		{n10B, VRAMTierCi, 1.70},
	}
	for _, tc := range checks {
		got := ReqTierGuardBytes(tc.tier, tc.maxN)
		want := uint64(math.Round(tc.wantGB * float64(GiB)))
		tol := 64 * MiB
		if got+tol < want || want+tol < got {
			t.Errorf("ReqTierGuardBytes(%s, %d) = %.3f GiB (%d), want %.2f GiB (%d)",
				tc.tier, tc.maxN, float64(got)/float64(GiB), got, tc.wantGB, want)
		}
	}

	// V_budget = min(0.92*free, free - 1 GiB).
	// Free = 14.5 GiB -> V_budget = 13.34 GiB >= 11.0 GiB (C(i) precedes C(ii-b)) -> C(i) at 100B.
	tier, err := SelectVRAMTier(14500*GiB/1000, n100B)
	if err != nil || tier != VRAMTierCi {
		t.Fatalf("14.5 GiB at 100B got (%q, %v), want %q", tier, err, VRAMTierCi)
	}
	// Free = 15.0 GiB at 10B -> C(0-direct) (guard ~4.60 GiB <= 13.80 GiB).
	tier, err = SelectVRAMTier(15*GiB, n10B)
	if err != nil || tier != VRAMTierC0Direct {
		t.Fatalf("15.0 GiB at 10B got (%q, %v), want %q", tier, err, VRAMTierC0Direct)
	}
	// Free = 15.0 GiB at 25B -> C(0-direct) (guard ~10.50 GiB <= 13.80 GiB).
	tier, err = SelectVRAMTier(15*GiB, 25_000_000_000)
	if err != nil || tier != VRAMTierC0Direct {
		t.Fatalf("15.0 GiB at 25B got (%q, %v), want %q", tier, err, VRAMTierC0Direct)
	}
	// Free = 13.3 GiB -> V_budget = 12.236 GiB >= 11.0 GiB -> C(i) at 100B.
	tier, err = SelectVRAMTier(13300*GiB/1000, n100B)
	if err != nil || tier != VRAMTierCi {
		t.Fatalf("13.3 GiB at 100B got (%q, %v), want %q", tier, err, VRAMTierCi)
	}
	// Free = 2.5 GiB (2560 MiB) at 50B -> V_budget = 1.5 GiB < 5.80 -> C(iii).
	tier, err = SelectVRAMTier(2560*MiB, n50B)
	if err != nil || tier != VRAMTierCiii {
		t.Fatalf("2560 MiB at 50B got (%q, %v), want %q", tier, err, VRAMTierCiii)
	}
	// Free = 0 -> ErrVRAMInsufficient with structured tokens.
	_, err = SelectVRAMTier(0, n100B)
	if !errors.Is(err, ErrVRAMInsufficient) {
		t.Fatalf("0 VRAM got err = %v, want ErrVRAMInsufficient", err)
	}
	for _, tok := range []string{"max_supported_n=", "requested_bytes=", "free_bytes="} {
		if !strings.Contains(err.Error(), tok) {
			t.Errorf("0 VRAM error %q missing token %q", err.Error(), tok)
		}
	}
}

func TestCheckDiskBudgetStreamAndZstd(t *testing.T) {
	origProbe := volumeProbeFunc
	defer func() { volumeProbeFunc = origProbe }()

	volumes := map[string]volumeInfo{
		"C:": {FreeBytes: 500 * GiB, FSType: "NTFS", MountOrDrive: "C:"},
		"D:": {FreeBytes: 20 * GiB, FSType: "NTFS", MountOrDrive: "D:"},
		"G:": {FreeBytes: 64 * GiB, FSType: "FAT32", MountOrDrive: "G:", IsFAT32: true},
	}
	classify := func(p string) volumeInfo {
		clean := filepath.Clean(p)
		low := strings.ToLower(clean)
		switch {
		case strings.HasPrefix(low, "g:") || strings.HasPrefix(low, "/mnt/g"):
			return volumes["G:"]
		case strings.HasPrefix(low, "d:") || strings.HasPrefix(low, "/mnt/d"):
			return volumes["D:"]
		default:
			return volumes["C:"]
		}
	}
	volumeProbeFunc = func(p string) (volumeInfo, error) {
		return classify(p), nil
	}

	// 1. range 0..1B --format bin -> D_req without uint64 overflow, fails 10 GB safety cap immediately.
	req1B, err := EstimateRangeBinBytes(0, 1_000_000_000, 1)
	if err != nil {
		t.Fatalf("EstimateRangeBinBytes(0..1B) err = %v", err)
	}
	if req1B <= 10*GB || req1B < 1_000_000_000_000_000 {
		t.Fatalf("EstimateRangeBinBytes(0..1B) = %d, expected > 1 PB without wrap", req1B)
	}
	err = CheckDiskBudget(`C:\tmp\out.fibc`, req1B, true, false)
	if !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Fatalf("range 0..1B got err=%v, want ErrDiskBudgetExceeded", err)
	}
	for _, tok := range []string{"disk_required_bytes=", "requested_bytes="} {
		if !strings.Contains(err.Error(), tok) {
			t.Errorf("quadratic cap err %q missing %q", err.Error(), tok)
		}
	}

	// Massive range 0..100B overflows uint64 bytes cleanly without silent wrap to small number.
	req100BRange, r100Err := EstimateRangeBinBytes(0, 100_000_000_000, 1)
	if r100Err == nil && req100BRange < 10*GB {
		t.Fatalf("0..100B range wrapped to tiny %d", req100BRange)
	}

	// 2. --force-large bypasses 10 GB cap ONLY, NEVER R_safe or FAT32.
	err = CheckDiskBudget(`C:\tmp\out.fibc`, req1B, true, true)
	if !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Fatalf("forceLarge must not bypass R_safe: got %v", err)
	}
	for _, tok := range []string{"disk_required_bytes=", "disk_free_bytes=", "requested_bytes=", "free_bytes="} {
		if !strings.Contains(err.Error(), tok) {
			t.Errorf("R_safe err %q missing %q", err.Error(), tok)
		}
	}

	// Small range under R_safe passes with forceLarge=true, fails without forceLarge if > 10 GB.
	err = CheckDiskBudget(`C:\tmp\out.fibc`, 12*GB, true, false)
	if !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Fatalf("12 GB range without forceLarge should fail, got %v", err)
	}
	if okErr := CheckDiskBudget(`C:\tmp\out.fibc`, 12*GB, true, true); okErr != nil {
		t.Fatalf("12 GB range with forceLarge on 500 GiB free should pass, got %v", okErr)
	}

	// 3. FAT32 / G: / /mnt/g hard reject (> 4 GiB for -o, and ALWAYS for spill-dir), non-bypassable.
	for _, fatPath := range []string{`G:\x.fibc`, `/mnt/g/x.fibc`} {
		err = CheckDiskBudget(fatPath, 5*GiB, true, true)
		if !errors.Is(err, ErrFAT32Rejected) {
			t.Fatalf("%s >4GiB forceLarge got %v, want ErrFAT32Rejected", fatPath, err)
		}
	}
	if sErr := CheckSpillDir(`G:\spill`); !errors.Is(sErr, ErrFAT32Rejected) {
		t.Fatalf("G:\\spill got %v, want ErrFAT32Rejected", sErr)
	}
	if sErr := CheckSpillDir(`/mnt/g/spill`); !errors.Is(sErr, ErrFAT32Rejected) {
		t.Fatalf("/mnt/g/spill got %v, want ErrFAT32Rejected", sErr)
	}

	// 4. stream sizes: mod, sci-bin, sci with and without --zstd (/2.0 on sci only).
	modSz, err := EstimateStreamModBytes(100_000_000_001, 8)
	if err != nil || modSz != 64+100_000_000_001*8 {
		t.Fatalf("stream mod 100B size=(%d, %v)", modSz, err)
	}
	sciBinSz, err := EstimateStreamSciBinBytes(10_001, 16)
	wantSciBin := uint64(64 + 8*((10_001+63)/64) + 10_001*16)
	if err != nil || sciBinSz != wantSciBin {
		t.Fatalf("stream sci-bin size=(%d, %v), want %d", sciBinSz, err, wantSciBin)
	}
	sciPlain, err := EstimateStreamSciTextBytes(100_000_000_000, 100_000_000_001, 7, false)
	if err != nil {
		t.Fatalf("stream sci plain err=%v", err)
	}
	sciZstd, err := EstimateStreamSciTextBytes(100_000_000_000, 100_000_000_001, 7, true)
	if err != nil {
		t.Fatalf("stream sci zstd err=%v", err)
	}
	if sciZstd != sciPlain/2 {
		t.Fatalf("stream sci zstd=%d, want half of plain=%d", sciZstd, sciPlain)
	}

	// 5. Same-volume raw + zstd requires 2 * D_raw; cross-volume needs only 1 * D_raw on each.
	// Volume D has 20 GiB free -> R_safe = max(2 GiB, 4 GiB) = 4 GiB -> usable = 16 GiB.
	// rawBytes = 10 GiB (10.737 GB): fits once (10 <= 16), fails twice (20 > 16)!
	if pairErr := CheckDiskBudgetPair(`D:\raw.tmp`, `D:\out.fibc.zst`, 10*GiB, true, true); !errors.Is(pairErr, ErrDiskBudgetExceeded) {
		t.Fatalf("same-volume 2*10GiB on 16GiB usable got %v, want ErrDiskBudgetExceeded", pairErr)
	}
	if pairErr := CheckDiskBudgetPair(`D:\raw.tmp`, `C:\out.fibc.zst`, 10*GiB, true, true); pairErr != nil {
		t.Fatalf("cross-volume 10GiB D + 10GiB C got %v, want nil", pairErr)
	}
}

func TestProbeWorkersAndToWSLPath(t *testing.T) {
	ctx := context.Background()
	info := Probe(ctx)
	if info.CPUCores <= 0 || info.MemTotalBytes == 0 || info.MemAvailableBytes == 0 {
		t.Fatalf("Probe invalid host memory/cpu: %+v", info)
	}
	if info.OS != runtime.GOOS {
		t.Fatalf("Probe OS=%q, want %q", info.OS, runtime.GOOS)
	}
	if info.MemoryMode100B == "" {
		t.Fatal("Probe MemoryMode100B must not be empty")
	}

	w := ResolveWorkers(ctx)
	if w.CPUBin == "" && w.CUDABin == "" {
		// ResolveWorkers should still provide candidate paths cleanly without error.
		t.Logf("workers resolved cleanly (J0 pre-build): %+v", w)
	}

	wslP, ok := DrivePathToWSL(`C:\Github\Fibonacci\FibCPUGPU\build`)
	if !ok || wslP != "/mnt/c/Github/Fibonacci/FibCPUGPU/build" {
		t.Fatalf("DrivePathToWSL got (%q, %v)", wslP, ok)
	}

	if got, err := ToWSLPath(ctx, "/mnt/c/Github/Fibonacci/FibCPUGPU"); err != nil || got != "/mnt/c/Github/Fibonacci/FibCPUGPU" {
		t.Fatalf("ToWSLPath POSIX passthrough got (%q, %v)", got, err)
	}

	if err := CheckSpillDir(t.TempDir()); err != nil && !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Fatalf("CheckSpillDir(TempDir) unexpected error: %v", err)
	}
}

func TestSysinfoEdgeCasesAndAllGuards(t *testing.T) {
	// Exercise all 7 VRAM tiers, VBudget boundary cases, and saturating arithmetic.
	for _, tier := range AllVRAMTiers() {
		if got := ReqTierGuardBytes(tier, 100_000_000_000); got == 0 {
			t.Errorf("ReqTierGuardBytes(%s, 100B) = 0", tier)
		}
	}
	if got := VBudgetBytes(0); got != 0 {
		t.Errorf("VBudgetBytes(0) = %d", got)
	}
	if got := VBudgetBytes(2 * GiB); got != GiB {
		t.Errorf("VBudgetBytes(2GiB) = %d, want 1 GiB", got)
	}
	if got := applyVRAMGuardMargin(math.MaxUint64); got != math.MaxUint64 {
		t.Errorf("applyVRAMGuardMargin(MaxUint64) = %d", got)
	}
	if got := satMul64(math.MaxUint64, 2); got != math.MaxUint64 {
		t.Errorf("satMul64 overflow = %d", got)
	}
	if got := satAdd64(math.MaxUint64, 1); got != math.MaxUint64 {
		t.Errorf("satAdd64 overflow = %d", got)
	}
	if got := mulAddSafety15Pct(math.MaxUint64); got != math.MaxUint64 {
		t.Errorf("mulAddSafety15Pct overflow = %d", got)
	}
	if got := EstimateMaxSupportedNFromRAM(0, false); got != 0 {
		t.Errorf("EstimateMaxSupportedNFromRAM(0) = %d", got)
	}
	if got := EstimateMaxSupportedNFromRAM(1, true); got != 93 {
		t.Errorf("EstimateMaxSupportedNFromRAM(1) = %d, want 93", got)
	}
	if p := ProbeForPaths(context.Background(), "", ""); p.CPUCores <= 0 {
		t.Error("ProbeForPaths empty fallback invalid")
	}
	if p := nearestExistingDir(filepath.Join(t.TempDir(), "missing", "child.fibc")); p == "" {
		t.Error("nearestExistingDir returned empty")
	}
	if d := defaultSpillDir(); d == "" {
		t.Error("defaultSpillDir returned empty")
	}
	if got := limbsForFib(0); got != 0 {
		t.Errorf("limbsForFib(0) = %d", got)
	}
	if got := limbsForFib(2); got != 1 {
		t.Errorf("limbsForFib(2) = %d", got)
	}
	if got := next5Smooth(100); got != 1024 {
		t.Errorf("next5Smooth(100) = %d, want 1024", got)
	}

	// Small ranges (0..10 and 0..200) + invalid bounds + stream estimator error edges.
	smallBytes, err := EstimateRangeBinBytes(0, 10, 1)
	if err != nil || smallBytes == 0 {
		t.Fatalf("EstimateRangeBinBytes(0..10) = (%d, %v)", smallBytes, err)
	}
	medBytes, err := EstimateRangeBinBytes(90, 200, 10)
	if err != nil || medBytes == 0 {
		t.Fatalf("EstimateRangeBinBytes(90..200 step 10) = (%d, %v)", medBytes, err)
	}
	if _, eErr := EstimateRangeBinBytes(10, 5, 1); eErr == nil {
		t.Error("expected error for start > end")
	}
	if got, eErr := EstimateRangeBinBytes(0, math.MaxUint64, 1); eErr != nil || got != math.MaxUint64 {
		t.Errorf("0..MaxUint64 got (%d, %v), want (MaxUint64, nil)", got, eErr)
	}
	if _, eErr := EstimateStreamModBytes(10, 3); eErr == nil {
		t.Error("expected error for invalid wordBytes=3")
	}
	if got, eErr := EstimateStreamModBytes(math.MaxUint64, 8); eErr != nil || got != math.MaxUint64 {
		t.Errorf("mod overflow got (%d, %v)", got, eErr)
	}
	if _, eErr := EstimateStreamSciBinBytes(10, 12); eErr == nil {
		t.Error("expected error for invalid mantissaBytes=12")
	}
	if _, eErr := EstimateStreamSciTextBytes(100, 10, 0, false); eErr == nil {
		t.Error("expected error for precision=0")
	}
	if e10 := estimateExp10(0); e10 != 0 {
		t.Errorf("estimateExp10(0)=%d", e10)
	}
	if e10 := estimateExp10(100_000_000_000); e10 < 20_898_700_000 {
		t.Errorf("estimateExp10(100B)=%d", e10)
	}

	// ParseProcMeminfo both with MemAvailable and fallback MemFree+Buffers+Cached.
	tot, avail := parseProcMeminfo([]byte("MemTotal: 1048576 kB\nMemAvailable: 524288 kB\n"))
	if tot != 1048576*KiB || avail != 524288*KiB {
		t.Errorf("parseProcMeminfo got (%d, %d)", tot, avail)
	}
	_, availFB := parseProcMeminfo([]byte("MemTotal: 1048576 kB\nMemFree: 100 kB\nBuffers: 200 kB\nCached: 300 kB\n"))
	if availFB != 600*KiB {
		t.Errorf("parseProcMeminfo fallback got %d, want %d", availFB, 600*KiB)
	}

	// DrivePathToWSL and ToWSLPath edges.
	if _, ok := DrivePathToWSL("relative/path"); ok {
		t.Error("expected false for relative path")
	}
	if got, ok := DrivePathToWSL("D:"); !ok || got != "/mnt/d/" {
		t.Errorf("DrivePathToWSL(D:) = (%q, %v)", got, ok)
	}
	if _, tErr := ToWSLPath(context.Background(), ""); tErr == nil {
		t.Error("expected error for empty ToWSLPath")
	}
	if runtime.GOOS == "windows" {
		if wslOut, wErr := ToWSLPath(context.Background(), `C:\Github\Fibonacci\FibCPUGPU`); wErr != nil || !strings.HasPrefix(wslOut, "/mnt/c/") {
			t.Errorf("ToWSLPath Windows real path = (%q, %v)", wslOut, wErr)
		}
	}

	// Probe error seams in CheckDiskBudget / CheckDiskBudgetPair / CheckSpillDir.
	origProbe := volumeProbeFunc
	defer func() { volumeProbeFunc = origProbe }()

	if err = CheckDiskBudget("", 100, true, false); err != nil {
		t.Errorf("empty target small budget err=%v", err)
	}

	volumeProbeFunc = func(string) (volumeInfo, error) {
		return volumeInfo{}, errors.New("probe failure")
	}
	if err = CheckDiskBudget(`C:\out.fibc`, 100, false, false); !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Errorf("probe error budget got %v", err)
	}
	if err = CheckSpillDir(`C:\spill`); !errors.Is(err, ErrSpillDirInvalid) {
		t.Errorf("probe error spill got %v", err)
	}
	if err = CheckDiskBudgetPair(`C:\raw.tmp`, `C:\out.zst`, 100, false, false); !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Errorf("probe error pair got %v", err)
	}

	volumeProbeFunc = func(string) (volumeInfo, error) {
		return volumeInfo{FreeBytes: 8 * GiB, FSType: "ext4", MountOrDrive: "/"}, nil
	}
	if err = CheckSpillDir("/tmp"); !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Errorf("low spill space got %v", err)
	}
	if err = CheckDiskBudgetPair(`D:\raw.tmp`, `D:\out.zst`, 12*GB, true, false); !errors.Is(err, ErrDiskBudgetExceeded) {
		t.Errorf("pair >10GB without forceLarge got %v", err)
	}
	volumeProbeFunc = func(p string) (volumeInfo, error) {
		if strings.Contains(p, "fat") {
			return volumeInfo{FreeBytes: 64 * GiB, FSType: "vfat", IsFAT32: true}, nil
		}
		return volumeInfo{FreeBytes: 64 * GiB, FSType: "NTFS"}, nil
	}
	if err = CheckDiskBudgetPair(`C:\fat.tmp`, `D:\ok.zst`, 5*GiB, true, true); !errors.Is(err, ErrFAT32Rejected) {
		t.Errorf("pair fat raw got %v", err)
	}
	if err = CheckDiskBudgetPair(`D:\ok.tmp`, `C:\fat.zst`, 5*GiB, true, true); !errors.Is(err, ErrFAT32Rejected) {
		t.Errorf("pair fat zst got %v", err)
	}

	// Filesystem helpers, sameVolume fallback, and worker discovery in CWD build/.
	for _, fs := range []string{"fat32", "vfat", "msdos", "fat"} {
		if !isFAT32FSType(fs) {
			t.Errorf("isFAT32FSType(%q) = false", fs)
		}
	}
	if isFAT32FSType("ext4") {
		t.Error("isFAT32FSType(ext4) = true")
	}
	if !sameVolumeInfo(`C:\a`, `C:\b`, volumeInfo{}, volumeInfo{}) {
		t.Error("sameVolumeInfo VolumeName fallback failed")
	}
	if err = fmtPathErr("bad"); err == nil {
		t.Error("expected fmtPathErr non-nil")
	}
	if p := nearestExistingDir(t.TempDir()); p == "" {
		t.Error("nearestExistingDir(TempDir) empty")
	}

	workTmp := t.TempDir()
	buildDir := filepath.Join(workTmp, "build")
	if mErr := os.MkdirAll(buildDir, 0o750); mErr != nil {
		t.Fatalf("mkdir buildDir: %v", mErr)
	}
	cpuBinName := "fibcpugpu-cpu"
	if runtime.GOOS == "windows" {
		cpuBinName += ".exe"
	}
	if wErr1 := os.WriteFile(filepath.Join(buildDir, cpuBinName), []byte("stub"), 0o700); wErr1 != nil {
		t.Fatalf("write stub cpu worker: %v", wErr1)
	}
	if wErr2 := os.WriteFile(filepath.Join(buildDir, "fibcpugpu-cuda"), []byte("stub"), 0o700); wErr2 != nil {
		t.Fatalf("write stub cuda worker: %v", wErr2)
	}
	t.Chdir(workTmp)
	resolved := ResolveWorkers(context.Background())
	if !resolved.CPUOK || !strings.HasSuffix(resolved.CPUBin, cpuBinName) || !resolved.CUDAOK {
		t.Errorf("ResolveWorkers in CWD/build failed: %+v", resolved)
	}
	if mode, sErr := SelectRAMPolicy(33*GiB, "", 0); sErr != nil || mode != MemoryModeRAM {
		t.Errorf("empty spillFlag got (%q, %v)", mode, sErr)
	}
	if got, tErr := ToWSLPath(context.Background(), "relative/path.fibc"); tErr != nil || got != "relative/path.fibc" {
		if runtime.GOOS != "windows" {
			t.Errorf("ToWSLPath relative non-Windows = (%q, %v)", got, tErr)
		}
	}
	if name, vram := parseNvidiaSMIOutput([]byte("badline\nbad,xyz\nNVIDIA GeForce RTX 5080 Laptop GPU, 15000\n")); name == "" || vram != 15000*MiB {
		t.Errorf("parseNvidiaSMIOutput got (%q, %d)", name, vram)
	}
	var nilCtx context.Context
	if p := ProbeForPaths(nilCtx, ".", ""); p.CPUCores <= 0 {
		t.Error("ProbeForPaths(nil) failed")
	}
	if rw := ResolveWorkers(nilCtx); rw.CPUBin == "" {
		t.Log("ResolveWorkers(nil) ok")
	}
	if p := Probe(nilCtx); p.CPUCores <= 0 {
		t.Error("Probe(nil) failed")
	}
	if runtime.GOOS == "windows" {
		if got, _ := ToWSLPath(context.Background(), `build\sub`); got == "" {
			t.Error("ToWSLPath relative path returned empty")
		}
		if _, pErr := probeVolumeOS(`Z:\nonexistent_fibcpugpu_drive_999\out.fibc`); pErr == nil {
			t.Log("Z: unexpectedly exists")
		}
	}

	if got := next5Smooth(math.MaxUint64 - 10); got != math.MaxUint64 {
		t.Errorf("next5Smooth near MaxUint64 = %d", got)
	}
	if got := mulPermille(math.MaxUint64/10, 1030); got == 0 {
		t.Error("mulPermille large overflow check failed")
	}
	if got := ceilToStep(0, 10); got != 0 {
		t.Errorf("ceilToStep(0,10)=%d", got)
	}
	if got := ceilToStep(100, 10); got != 100 {
		t.Errorf("ceilToStep(100,10)=%d", got)
	}
	if got := ceilToStep(101, 10); got != 110 {
		t.Errorf("ceilToStep(101,10)=%d", got)
	}
	if got := roundNearestStep(101, 10); got != 100 {
		t.Errorf("roundNearestStep(101,10)=%d", got)
	}
	if got := roundNearestStep(0, 10); got != 0 {
		t.Errorf("roundNearestStep(0,10)=%d", got)
	}
	if _, err = SelectVRAMTier(10*GiB, 93); err != nil {
		t.Errorf("SelectVRAMTier(10GiB, 93) failed: %v", err)
	}
	if p := Probe(context.Background()); p.CPUCores <= 0 {
		t.Error("Probe failed")
	}
	if _, bErr := SelectVRAMTier(2700*MiB, 10_000_000_000); bErr != nil {
		t.Errorf("SelectVRAMTier(2700 MiB, 10B) failed: %v", bErr)
	}
	if _, bErr := SelectVRAMTier(2*GiB, 10_000_000_000); bErr != nil {
		t.Errorf("SelectVRAMTier(2 GiB, 10B) failed: %v", bErr)
	}
	if _, mErr := EstimateStreamModBytes(10, 4); mErr != nil {
		t.Errorf("EstimateStreamModBytes(10,4) err=%v", mErr)
	}
	if _, aErr := EstimateStreamSciBinBytes(10, 8); aErr != nil {
		t.Errorf("EstimateStreamSciBinBytes(10,8) err=%v", aErr)
	}
	totBad, availBad := parseProcMeminfo([]byte("NoColon\nEmpty:\nBad: notnum kB\n"))
	if totBad != 0 || availBad != 0 {
		t.Errorf("parseProcMeminfo malformed got (%d, %d)", totBad, availBad)
	}

	if _, ok := DrivePathToWSL(`1:\bad`); ok {
		t.Error("expected false for numeric drive letter")
	}
	if got, ok := DrivePathToWSL(`C:sub\file`); !ok || got != "/mnt/c/sub/file" {
		t.Errorf("DrivePathToWSL relative-to-drive = (%q, %v)", got, ok)
	}
	if got := satMul64(3, 7); got != 21 {
		t.Errorf("satMul64(3,7)=%d", got)
	}
	t.Setenv("PATH", "")
	_, _ = findNvidiaSMI()
	_, _ = findWorkerBinary("definitely_missing_worker_xyz")
	_, _ = probeGPU(context.Background())
	_, _ = ProbeGPU(nilCtx)
	_, _ = ProbeGPU(context.Background())
	if okW, availW := probeWSLRuntime(context.Background(), true); !okW || availW != 0 {
		t.Errorf("probeWSLRuntime(alreadyWSL=true) got (%v, %d), want (true, 0)", okW, availW)
	}
	_, _ = probeWSLRuntime(context.Background(), false)
	if _, eErr := ToWSLPath(context.Background(), ""); eErr == nil {
		t.Error("ToWSLPath empty path expected error")
	}
	if pSlash, sErr := ToWSLPath(nilCtx, "/tmp/test.fibc"); sErr != nil || pSlash != "/tmp/test.fibc" {
		t.Errorf("ToWSLPath slash = (%q, %v)", pSlash, sErr)
	}
	if pDrv, dErr := ToWSLPath(context.Background(), `C:\tmp\test.fibc`); dErr != nil || !strings.HasPrefix(pDrv, "/mnt/c/") {
		t.Errorf("ToWSLPath drive = (%q, %v)", pDrv, dErr)
	}
	if name, freeB, totB := parseNvidiaSMIDetails([]byte("NVIDIA GeForce RTX 5080 Laptop GPU, 14000, 16303\n")); name == "" || freeB != 14000*MiB || totB != 16303*MiB {
		t.Errorf("parseNvidiaSMIDetails unexpected: name=%q free=%d tot=%d", name, freeB, totB)
	}
	if cpu := probeCPUModel(); cpu == "" {
		t.Error("probeCPUModel returned empty string")
	}
}
