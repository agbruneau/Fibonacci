package remoteprobe

import (
	"bytes"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Golden dimensional vectors from GPU/PRD.md section 2.4 (F(0)..F(10T)).
func TestExactSizingGoldenVectors(t *testing.T) {
	t.Parallel()

	vectors := []struct {
		n      uint64
		bitlen uint64
		limbs  uint64
	}{
		{0, 0, 0},
		{1, 1, 1},
		{2, 1, 1},
		{3, 2, 1},
		{10, 6, 1},
		{93, 64, 1},
		{94, 65, 2},
		{1_000_000, 694_241, 10_848},
		{50_000_000, 34_712_095, 542_377},
		{1_000_000_000, 694_241_913, 10_847_530},
		{10_000_000_000, 6_942_419_136, 108_475_299},
		{37_119_342_810, 25_769_803_584, 402_653_181},
		{100_000_000_000, 69_424_191_362, 1_084_752_991},
		{250_000_000_000, 173_560_478_407, 2_711_882_476},
		{500_000_000_000, 347_120_956_815, 5_423_764_951},
		{1_000_000_000_000, 694_241_913_630, 10_847_529_901},
		{1_500_000_000_000, 1_041_362_870_445, 16_271_294_851},
		{2_000_000_000_000, 1_388_483_827_261, 21_695_059_801},
		{2_420_000_000_000, 1_680_065_430_985, 26_251_022_360},
		{3_210_000_000_000, 2_228_516_542_754, 34_820_570_981},
		{4_000_000_000_000, 2_776_967_654_522, 43_390_119_602},
		{4_390_000_000_000, 3_047_722_000_838, 47_620_656_264},
		{10_000_000_000_000, 6_942_419_136_306, 108_475_299_005},
	}

	for _, tc := range vectors {
		gotBits := ExactBitlen(tc.n)
		gotLimbs := LimbsCount(gotBits)
		gotBytes := EstimateFIBCBytes(tc.n)
		wantBytes := 24 + 8*tc.limbs
		if gotBits != tc.bitlen || gotLimbs != tc.limbs || gotBytes != wantBytes {
			t.Errorf("F(%d): got (bits=%d, limbs=%d, bytes=%d), want (%d, %d, %d)",
				tc.n, gotBits, gotLimbs, gotBytes, tc.bitlen, tc.limbs, wantBytes)
		}
	}
}

// Live fibtitan plan --json parity restricted strictly to inproc N <= 50M (C4).
func TestLiveFibtitanPlanInprocParity(t *testing.T) {
	t.Parallel()

	binName := "fibtitan"
	if runtime.GOOS == "windows" {
		binName = "fibtitan.exe"
	}
	binPath := filepath.Join("..", "..", "..", "GPU", "build", binName)
	if _, err := os.Stat(binPath); err != nil {
		t.Skipf("prebuilt %s not present: %v", binPath, err)
	}

	for _, n := range []uint64{0, 93, 94, 1_000_000, 50_000_000} {
		out, err := exec.CommandContext(t.Context(), binPath, "plan", strconv.FormatUint(n, 10), "--json").Output()
		if err != nil {
			t.Fatalf("fibtitan plan %d --json failed: %v", n, err)
		}
		got, err := ParsePlanJSON(out)
		if err != nil {
			t.Fatalf("ParsePlanJSON(%d): %v", n, err)
		}
		if got.Bitlen != ExactBitlen(n) || got.Limbs != LimbsCount(ExactBitlen(n)) || got.ResultBytes != EstimateFIBCBytes(n) {
			t.Errorf("F(%d) live fibtitan plan mismatch: live=(%d,%d,%d) vs local=(%d,%d,%d)",
				n, got.Bitlen, got.Limbs, got.ResultBytes, ExactBitlen(n), LimbsCount(ExactBitlen(n)), EstimateFIBCBytes(n))
		}
	}
}

func TestCalibrateGPULeafLimbsAndNext15Smooth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		vram uint64
		want uint64
	}{
		{16 * giBBytes, DefaultGPULeafLimbs},
		{20 * giBBytes, DefaultGPULeafLimbs},
		{24 * giBBytes, 5 << 26},
		{40 * giBBytes, 1 << 29},
		{80 * giBBytes, 1 << 30},
		{96 * giBBytes, 5 << 28},
	}
	for _, tc := range cases {
		if got := CalibrateGPULeafLimbs(tc.vram); got != tc.want {
			t.Errorf("CalibrateGPULeafLimbs(%d) = %d, want %d", tc.vram, got, tc.want)
		}
	}

	got, err := Next15SmoothLen(10)
	if err != nil || got != MinConfigurableLeafLimbs {
		t.Errorf("Next15SmoothLen(10) = (%d, %v), want (%d, nil)", got, err, MinConfigurableLeafLimbs)
	}
	got, err = Next15SmoothLen(100)
	if err != nil || got != 120 {
		t.Errorf("Next15SmoothLen(100) = (%d, %v), want (120, nil)", got, err)
	}
	if _, err := Next15SmoothLen(Max15SmoothNTTLen + 1); !errors.Is(err, ErrInvalidNTTLen) {
		t.Errorf("Next15SmoothLen(max+1) err = %v, want ErrInvalidNTTLen", err)
	}
}

func TestLookupProfileAndPlanOffline(t *testing.T) {
	t.Parallel()

	for _, alias := range []string{"T4", "L4", "A100", "A100-40", "A100-80", "H100", "H100-80", "G4", "G4-96", "CPU", "none"} {
		if _, err := LookupProfile(alias); err != nil {
			t.Errorf("LookupProfile(%q) failed: %v", alias, err)
		}
	}
	if _, err := LookupProfile("TPU"); !errors.Is(err, ErrUnknownProfile) {
		t.Errorf("LookupProfile(TPU) err = %v, want ErrUnknownProfile", err)
	}

	// R0, R1, R2 on L4.
	p0, err := PlanOffline(OfflinePlanRequest{N: 93, ProfileName: "L4", Mode: "gpu"})
	if err != nil || !p0.Feasible || p0.Regime != "R0" {
		t.Fatalf("PlanOffline(93, L4) = (%+v, %v)", p0, err)
	}
	p1, err := PlanOffline(OfflinePlanRequest{N: 1_000_000, ProfileName: "L4", Mode: "gpu"})
	if err != nil || !p1.Feasible || p1.Regime != "R1" {
		t.Fatalf("PlanOffline(1M, L4) = (%+v, %v)", p1, err)
	}
	p10B, err := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, ProfileName: "L4", Mode: "cross-verify", RemoteFIBCVerify: true})
	if err != nil || !p10B.Feasible || p10B.Regime != "R2" || p10B.PeakDiskBytes != 0 {
		t.Fatalf("PlanOffline(10B, L4, cross-verify) = (%+v, %v)", p10B, err)
	}

	// F(10B) CPU RAM (~15.8 GiB) must be rejected on standard T4 (12.7 GiB) and pass with HighMem.
	if _, pErr := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, ProfileName: "T4", Mode: "cpu"}); !errors.Is(pErr, ErrInsufficientRAM) {
		t.Errorf("F(10B) on standard T4 CPU err = %v, want ErrInsufficientRAM", pErr)
	}
	pT4High, err := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, ProfileName: "T4", Mode: "cross-verify", HighMem: true})
	if err != nil || !pT4High.Feasible || len(pT4High.Warnings) == 0 {
		t.Errorf("F(10B) on T4 HighMem = (%+v, %v)", pT4High, err)
	}

	// A100-80 R3 100%_RAM at F(500B), and OOC disk spill at F(1T).
	p500B, err := PlanOffline(OfflinePlanRequest{N: 500_000_000_000, ProfileName: "A100-80", Mode: "gpu"})
	if err != nil || !p500B.Feasible || p500B.Regime != "R3" || p500B.PeakDiskBytes != 0 {
		t.Fatalf("PlanOffline(500B, A100-80) = (%+v, %v)", p500B, err)
	}
	p1T, err := PlanOffline(OfflinePlanRequest{N: 1_000_000_000_000, ProfileName: "A100-80", Mode: "gpu"})
	if err != nil || !p1T.Feasible || p1T.Regime != "R3" || p1T.PeakDiskBytes == 0 {
		t.Fatalf("PlanOffline(1T, A100-80) = (%+v, %v)", p1T, err)
	}

	// SB2x2 fallback when nominal spill exceeds usable /tmp (e.g. F(1.5T) on A100-80 -> disk rejected).
	if _, pErr := PlanOffline(OfflinePlanRequest{N: 1_500_000_000_000, ProfileName: "A100-80", Mode: "gpu"}); !errors.Is(pErr, ErrInsufficientDisk) {
		t.Errorf("F(1.5T) on A100-80 err = %v, want ErrInsufficientDisk", pErr)
	}

	// CPU profile HighMem R2/R3 paths.
	pCPU, err := PlanOffline(OfflinePlanRequest{N: 1_000_000_000, ProfileName: "CPU", Mode: "cpu", HighMem: true})
	if err != nil || !pCPU.Feasible {
		t.Fatalf("F(1B) on CPU HighMem = (%+v, %v)", pCPU, err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 150_000_000_000, ProfileName: "A100-80", Mode: "cpu"}); !errors.Is(err, ErrUnmeasuredRange) {
		t.Errorf("F(150B) CPU without --allow-unmeasured err = %v, want ErrUnmeasuredRange", err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 150_000_000_000, ProfileName: "A100-80", Mode: "cpu", AllowUnmeasured: true}); err != nil {
		t.Errorf("F(150B) CPU with --allow-unmeasured failed: %v", err)
	}

	// RAMOSMarginBytes (6 GiB) deduction in checkOfflineRAM: F(10B) CPU needs ~15.81 GiB,
	// so 20 GiB total (usable 14 GiB after 6 GiB OS reserve) must fail, while 23 GiB (usable 17 GiB) passes.
	if _, pErr := PlanOffline(OfflinePlanRequest{
		N:             10_000_000_000,
		ProfileName:   "CPU",
		Mode:          "cpu",
		RAMAvailBytes: 20 * giBBytes,
	}); !errors.Is(pErr, ErrInsufficientRAM) {
		t.Errorf("F(10B) CPU with 20 GiB RAM (14 GiB usable) err = %v, want ErrInsufficientRAM", pErr)
	}
	if pOK, pErr := PlanOffline(OfflinePlanRequest{
		N:             10_000_000_000,
		ProfileName:   "CPU",
		Mode:          "cpu",
		RAMAvailBytes: 23 * giBBytes,
	}); pErr != nil || !pOK.Feasible {
		t.Errorf("F(10B) CPU with 23 GiB RAM (17 GiB usable) = (%+v, %v)", pOK, pErr)
	}

	// Rejections: N >= 2T, N > MaxSupportedIndex, invalid mode, invalid profile, GPU RAM exceeded.
	if _, err := PlanOffline(OfflinePlanRequest{N: ColabStandardMaxIndex, ProfileName: "A100-80", Mode: "gpu"}); !errors.Is(err, ErrExceedsColabLimit) {
		t.Errorf("N=2T standard err = %v, want ErrExceedsColabLimit", err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: MaxSupportedIndex + 1, ProfileName: "L4", Mode: "gpu"}); !errors.Is(err, ErrInvalidIndex) {
		t.Errorf("N>max err = %v, want ErrInvalidIndex", err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 100, ProfileName: "L4", Mode: "bad"}); !errors.Is(err, ErrInvalidMode) {
		t.Errorf("bad mode err = %v, want ErrInvalidMode", err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 100, ProfileName: "bad", Mode: "gpu"}); !errors.Is(err, ErrUnknownProfile) {
		t.Errorf("bad profile err = %v, want ErrUnknownProfile", err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 2_000_000_000_000, ProfileName: "T4", Mode: "gpu", CustomRuntime: true}); err == nil {
		t.Error("expected F(2T) on T4 to be rejected for RAM/disk")
	}
}

func TestParsersAndLiveVMValidation(t *testing.T) {
	t.Parallel()

	docRaw := []byte(`{"version":"0.2.0","os":"linux","arch":"amd64","ram_avail_bytes":55834574848,"spill_dir":"/tmp/fc","spill_fs":"overlay","spill_fs_safe":true,"disk_free_bytes":215822106624,"has_gpu":true,"gpu_name":"NVIDIA L4","ok":true,"error_code":""}`)
	doc, err := ParseDoctorJSON(docRaw)
	if err != nil || !doc.OK || doc.SpillFS != "overlay" {
		t.Fatalf("ParseDoctorJSON = (%+v, %v)", doc, err)
	}
	if _, pErr := ParseDoctorJSON(nil); pErr == nil {
		t.Error("expected empty doctor JSON error")
	}
	if _, pErr := ParseDoctorJSON(bytes.Repeat([]byte("a"), DefaultMaxCertBytes+1)); pErr == nil {
		t.Error("expected oversized doctor JSON error")
	}
	if _, pErr := ParseDoctorJSON([]byte("{bad")); pErr == nil {
		t.Error("expected malformed doctor JSON error")
	}

	planRaw := []byte(`{"n":10000000000,"sequence":"pair","regime":"R2","engine":"cuda","bitlen":6942419136,"limbs":108475299,"result_bytes":1735604832,"peak_ram_bytes":2603407248,"peak_disk_bytes":0,"estimated_tbw_gib":1.25,"ok":true}`)
	plan, err := ParsePlanJSON(planRaw)
	if err != nil || !plan.OK || plan.Regime != "R2" || plan.Sequence != "pair" || plan.EstimatedTBWGiB != 1.25 {
		t.Fatalf("ParsePlanJSON = (%+v, %v)", plan, err)
	}
	if _, pErr := ParsePlanJSON(nil); pErr == nil {
		t.Error("expected empty plan JSON error")
	}
	if _, pErr := ParsePlanJSON(bytes.Repeat([]byte("a"), DefaultMaxCertBytes+1)); pErr == nil {
		t.Error("expected oversized plan JSON error")
	}
	if _, pErr := ParsePlanJSON([]byte("{bad")); pErr == nil {
		t.Error("expected malformed plan JSON error")
	}

	extraRaw := []byte(`{"nvcc_version":"12.5","gxx_version":"11.4","make_present":true,"objdump_present":true,"readelf_present":true,"ldd_present":true,"nproc_count":12,"bash_present":true,"avx2":true,"bmi2":true,"dev_shm_bytes":27917287424,"tmp_fs_type":"overlayfs","tmp_free_bytes":215822106624,"io_uring_ok":true,"io_backend_mode":"io_uring_direct","punch_hole_ok":true,"gpu_compute_cap":"8.9","ram_avail_bytes":55834574848}`)
	extra, err := ParseExtraProbeJSON(extraRaw)
	if err != nil || !extra.AVX2 || !extra.BMI2 || extra.NprocCount != 12 || !extra.ReadelfPresent || extra.IOBackendMode != "io_uring_direct" {
		t.Fatalf("ParseExtraProbeJSON = (%+v, %v)", extra, err)
	}
	if _, err := ParseExtraProbeJSON(nil); err == nil {
		t.Error("expected empty extra JSON error")
	}
	if _, err := ParseExtraProbeJSON(bytes.Repeat([]byte("a"), DefaultMaxCertBytes+1)); err == nil {
		t.Error("expected oversized extra JSON error")
	}
	if _, err := ParseExtraProbeJSON([]byte("{bad")); err == nil {
		t.Error("expected malformed extra JSON error")
	}

	vm := &VMInfo{Doctor: doc, Plan: plan, Extra: extra}
	if err := ValidateVMForMode(vm, 10_000_000_000, "cross-verify", true, true, true); err != nil {
		t.Fatalf("ValidateVMForMode nominal failed: %v", err)
	}
	if err := ValidateVMForModeSeq(vm, 10_000_000_000, SequencePair, "cross-verify", true, true, true); err != nil {
		t.Fatalf("ValidateVMForModeSeq(pair) nominal failed: %v", err)
	}

	// Failure cases in ValidateVMForMode / ValidateVMForModeSeq.
	if err := ValidateVMForMode(nil, 100, "gpu", false, false, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("nil vm err = %v", err)
	}
	if err := ValidateVMForModeSeq(vm, 100, "bad-seq", "gpu", false, false, false); !errors.Is(err, ErrInvalidSequence) {
		t.Errorf("invalid sequence err = %v, want ErrInvalidSequence", err)
	}
	badFS := *extra
	badFS.TmpFSType = "fuse"
	if err := ValidateVMForMode(&VMInfo{Extra: &badFS}, 100, "gpu", false, false, false); !errors.Is(err, ErrUnsafeSpillFS) {
		t.Errorf("fuse tmp err = %v", err)
	}
	noShm := *extra
	noShm.DevShmBytes = 0
	if err := ValidateVMForMode(&VMInfo{Extra: &noShm}, 100, "gpu", false, false, false); !errors.Is(err, ErrMissingDevShm) {
		t.Errorf("zero devshm err = %v", err)
	}
	noAVX := *extra
	noAVX.AVX2 = false
	if err := ValidateVMForMode(&VMInfo{Extra: &noAVX}, 100, "gpu", true, false, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("no avx2 err = %v", err)
	}
	noMake := *extra
	noMake.MakePresent = false
	if err := ValidateVMForMode(&VMInfo{Extra: &noMake}, 100, "gpu", true, false, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("no make err = %v", err)
	}
	noNVCC := *extra
	noNVCC.NVCCVersion = ""
	if err := ValidateVMForMode(&VMInfo{Extra: &noNVCC}, 100, "gpu", true, true, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("no nvcc err = %v", err)
	}
	noReadelf := *extra
	noReadelf.ReadelfPresent = false
	noReadelf.LDDPresent = true
	if err := ValidateVMForMode(&VMInfo{Extra: &noReadelf}, 100, "gpu", true, false, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("x86_64 missing readelf (even with ldd=true) err = %v, want ErrMissingToolchain", err)
	}
	lowRAM := *extra
	lowRAM.RAMAvailBytes = 12 * giBBytes
	if err := ValidateVMForMode(&VMInfo{Extra: &lowRAM}, 10_000_000_000, "cpu", false, false, false); !errors.Is(err, ErrInsufficientRAM) {
		t.Errorf("low RAM F(10B) err = %v", err)
	}
	lowDisk := *extra
	lowDisk.TmpFreeBytes = 20 * giBBytes
	if err := ValidateVMForMode(&VMInfo{Extra: &lowDisk}, 10_000_000_000, "cross-verify", false, false, true); !errors.Is(err, ErrInsufficientDisk) {
		t.Errorf("low disk err = %v", err)
	}

	// Live vm.Plan.OK == false must fail closed with classified sentinel error.
	for _, tc := range []struct {
		name      string
		errorCode string
		reason    string
		want      error
	}{
		{"ram-code", "ERR_PREFLIGHT_RAM", "oom", ErrInsufficientRAM},
		{"disk-reason", "", "peak disk exceeds 35 GiB margin", ErrInsufficientDisk},
		{"spill-fs", "ERR_SPILL_FS", "forbidden filesystem", ErrUnsafeSpillFS},
		{"generic-reason", "", "invalid leaf limbs override", ErrPlanRejected},
		{"empty-reason", "", "", ErrPlanRejected},
	} {
		badPlan := *plan
		badPlan.OK = false
		badPlan.ErrorCode = tc.errorCode
		badPlan.Reason = tc.reason
		if err := ValidateVMForModeSeq(&VMInfo{Doctor: doc, Plan: &badPlan, Extra: extra}, 10_000_000_000, SequenceFib, "gpu", false, false, false); !errors.Is(err, tc.want) {
			t.Errorf("plan.OK=false (%s) err = %v, want %v", tc.name, err, tc.want)
		}
	}

	// Live vm.Plan.PeakRAMBytes check (R2 vs R3 with 6 GiB OS reserve).
	r2Plan := &EnginePlanReport{N: 10_000_000_000, Regime: "R2", PeakRAMBytes: 60 * giBBytes, OK: true}
	if err := ValidateVMForModeSeq(&VMInfo{Doctor: doc, Plan: r2Plan, Extra: extra}, 10_000_000_000, SequenceFib, "gpu", false, false, false); !errors.Is(err, ErrInsufficientRAM) {
		t.Errorf("live R2 PeakRAMBytes > ramAvail err = %v, want ErrInsufficientRAM", err)
	}
	// Doctor has 52 GiB RAMAvail (55834574848); R3 budget is 46 GiB -> 48 GiB PeakRAM must fail.
	r3Plan := &EnginePlanReport{N: 500_000_000_000, Regime: "R3", PeakRAMBytes: 48 * giBBytes, OK: true}
	if err := ValidateVMForModeSeq(&VMInfo{Doctor: doc, Plan: r3Plan, Extra: extra}, 500_000_000_000, SequenceFib, "gpu", false, false, false); !errors.Is(err, ErrInsufficientRAM) {
		t.Errorf("live R3 PeakRAMBytes > ramAvail-6GiB err = %v, want ErrInsufficientRAM", err)
	}

	// Sequence-aware remoteFIBCVerify disk sizing: pair requires ~2x FIBC bytes.
	// Choose free space so fib passes (FIBC + 35 GiB <= free) while pair fails (FIBC+LUCC + 35 GiB > free).
	const nPairDisk uint64 = 100_000_000_000
	fibFrame := EstimateFIBCBytes(nPairDisk)
	tightDiskExtra := *extra
	tightDiskExtra.RAMAvailBytes = 64 * giBBytes
	tightDiskExtra.TmpFreeBytes = DiskSafetyMarginBytes + fibFrame + 100*miBBytes
	if err := ValidateVMForModeSeq(&VMInfo{Extra: &tightDiskExtra}, nPairDisk, SequenceFib, "cross-verify", false, false, true); err != nil {
		t.Errorf("tight disk fib cross-verify failed unexpectedly: %v", err)
	}
	if err := ValidateVMForModeSeq(&VMInfo{Extra: &tightDiskExtra}, nPairDisk, SequencePair, "cross-verify", false, false, true); !errors.Is(err, ErrInsufficientDisk) {
		t.Errorf("tight disk pair cross-verify err = %v, want ErrInsufficientDisk", err)
	}
}

func TestValidateToolchainUnified(t *testing.T) {
	t.Parallel()

	x86OK := &ExtraVMProbe{
		Arch:           "x86_64",
		GXXVersion:     "g++ 13.3",
		NVCCVersion:    "12.6",
		MakePresent:    true,
		ObjdumpPresent: true,
		ReadelfPresent: true,
		NprocCount:     8,
		BashPresent:    true,
		AVX2:           true,
		BMI2:           true,
	}
	if !IsToolchainReady(x86OK, true) || !IsToolchainReady(x86OK, false) {
		t.Fatal("nominal x86_64 toolchain must be ready")
	}
	if err := ValidateToolchain(nil, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("ValidateToolchain(nil) err = %v, want ErrMissingToolchain", err)
	}

	// Mandatory readelf on x86_64 even when ldd is present.
	x86NoReadelf := *x86OK
	x86NoReadelf.ReadelfPresent = false
	x86NoReadelf.LDDPresent = true
	if err := ValidateToolchain(&x86NoReadelf, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("x86_64 without readelf err = %v, want ErrMissingToolchain", err)
	}
	if IsToolchainReady(&x86NoReadelf, false) {
		t.Error("IsToolchainReady must be false without readelf")
	}

	// Mandatory nproc > 0.
	x86ZeroNproc := *x86OK
	x86ZeroNproc.NprocCount = 0
	if err := ValidateToolchain(&x86ZeroNproc, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("nproc=0 err = %v, want ErrMissingToolchain", err)
	}

	// aarch64: CPU engine OK with readelf; CUDA fails closed with ErrCUDAAarch64Unsupported.
	armOK := &ExtraVMProbe{
		Arch:           "aarch64",
		GXXVersion:     "g++ 13.3",
		NVCCVersion:    "12.6",
		MakePresent:    true,
		ReadelfPresent: true,
		NprocCount:     16,
		BashPresent:    true,
	}
	if err := ValidateToolchain(armOK, false); err != nil {
		t.Fatalf("aarch64 CPU ValidateToolchain failed: %v", err)
	}
	if err := ValidateToolchain(armOK, true); !errors.Is(err, ErrCUDAAarch64Unsupported) {
		t.Errorf("aarch64 CUDA ValidateToolchain err = %v, want ErrCUDAAarch64Unsupported", err)
	}
	if IsToolchainReady(armOK, true) {
		t.Error("aarch64 CUDA IsToolchainReady must be false")
	}

	// aarch64 missing readelf (even with objdump=true) must fail.
	armNoReadelf := *armOK
	armNoReadelf.ReadelfPresent = false
	armNoReadelf.ObjdumpPresent = true
	if err := ValidateToolchain(&armNoReadelf, false); !errors.Is(err, ErrMissingToolchain) {
		t.Errorf("aarch64 missing readelf err = %v, want ErrMissingToolchain", err)
	}
}

func TestHelpersAndOverflowSafety(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		tmpFS, spillFS, path string
		wantBad              bool
	}{
		{"ext4", "ext4", "/tmp/fc", false},
		{"overlayfs", "overlay", "/tmp/fc", false},
		{"ext4", "ext4", "/mnt/gpu-nvme/fibcolab", false},
		{"ext4", "ext4", "/mnt/gpu", false},
		{"ext4", "ext4", "/content/driver/tmp", false},
		{"ext4", "", "", false},
		{"vfat", "", "/tmp/fc", true},
		{"", "fuse.drivefs", "/tmp/fc", true},
		{"fuseblk", "", "/tmp/fc", true},
		{"ext4", "", "/content/drive", true},
		{"ext4", "", "/content/drive/", true},
		{"ext4", "", "/content/drive/MyDrive/spill", true},
		{"ext4", "", "/mnt/g", true},
		{"ext4", "", "/mnt/g/", true},
		{"ext4", "", "/mnt/g/spill", true},
		{"ext4", "", "/mnt//g//spill", true},
		{"ext4", "", "/mnt/other/../g/spill", true},
	} {
		bad, _ := IsUnsafeSpillFS(tc.tmpFS, tc.spillFS, tc.path)
		if bad != tc.wantBad {
			t.Errorf("IsUnsafeSpillFS(%q,%q,%q) = %t, want %t", tc.tmpFS, tc.spillFS, tc.path, bad, tc.wantBad)
		}
	}

	if NeedsComputeCapSelfTest("") {
		t.Error("empty compute cap should not trigger self-test")
	}
	if !NeedsComputeCapSelfTest("7.5") {
		t.Error("7.5 should require self-test")
	}
	if NeedsComputeCapSelfTest("8.9") {
		t.Error("8.9 should not require self-test")
	}
	if !NeedsComputeCapSelfTest("invalid") {
		t.Error("unparseable compute cap should conservatively require self-test")
	}

	if got := FormatCPUMemoryLimit(0); got != "" {
		t.Errorf("FormatCPUMemoryLimit(0) = %q", got)
	}
	if got := FormatCPUMemoryLimit(512); got != "512" {
		t.Errorf("FormatCPUMemoryLimit(512) = %q", got)
	}
	if got := FormatCPUMemoryLimit(4096); got != "4K" {
		t.Errorf("FormatCPUMemoryLimit(4096) = %q", got)
	}
	if got := FormatCPUMemoryLimit(52 * giBBytes); got != "53248M" || strings.Contains(got, "iB") {
		t.Errorf("FormatCPUMemoryLimit(52GiB) = %q", got)
	}

	if satMul64(math.MaxUint64, 2) != math.MaxUint64 {
		t.Error("satMul64 overflow did not saturate")
	}
	if satAdd64(math.MaxUint64, 1) != math.MaxUint64 {
		t.Error("satAdd64 overflow did not saturate")
	}
	if scaleSB2RatioCeil(0) != 0 || scaleSB2RatioCeil(math.MaxUint64) != math.MaxUint64 || scaleSB2RatioCeil(10) != 18 {
		t.Error("scaleSB2RatioCeil unexpected result")
	}
	if computeUsableDisk(10*giBBytes) != 0 {
		t.Error("computeUsableDisk below margin must be 0")
	}
	if computeRAMBudget(4*giBBytes) != 4*giBBytes || computeRAMBudget(20*giBBytes) != 14*giBBytes {
		t.Error("computeRAMBudget unexpected result")
	}
	if resolveProfileLeafLimbs(Profile{HasGPU: false, RAMAvailBytes: 1}) != 4096 {
		t.Error("CPU leaf floor did not clamp to 4096")
	}
	if resolveProfileLeafLimbs(Profile{HasGPU: false, RAMAvailBytes: math.MaxUint64}) != Max15SmoothNTTLen/2 {
		t.Error("CPU leaf ceiling did not clamp")
	}
	if resolveLiveRAMAvail(&VMInfo{}) != 0 || resolveLiveTmpFree(&VMInfo{}) != 0 {
		t.Error("empty VMInfo should return 0 RAM/disk")
	}
}

func TestSSHProviderPlanningARM64AndIOBackend(t *testing.T) {
	t.Parallel()

	// N = 4390B: rejected on standard Colab, feasible on SSH NVMe Profile B.
	if _, err := PlanOffline(OfflinePlanRequest{
		N:           4_390_000_000_000,
		ProfileName: "A100-80",
		Mode:        "gpu",
		Provider:    "colab",
	}); !errors.Is(err, ErrExceedsColabLimit) {
		t.Fatalf("N=4390B on colab err = %v, want ErrExceedsColabLimit", err)
	}

	pSSH, err := PlanOffline(OfflinePlanRequest{
		N:           4_390_000_000_000,
		ProfileName: "A100-80",
		Mode:        "gpu",
		Provider:    "ssh",
	})
	if err != nil || !pSSH.Feasible || pSSH.Regime != "R3" {
		t.Fatalf("N=4390B on ssh A100-80 = (%+v, %v), want feasible R3", pSSH, err)
	}

	// Explicit WorkFreeBytes and RAMAvailBytes overrides are still strictly enforced under ssh.
	if _, pErr := PlanOffline(OfflinePlanRequest{
		N:             4_390_000_000_000,
		ProfileName:   "A100-80",
		Mode:          "gpu",
		Provider:      "ssh",
		WorkFreeBytes: 300 * giBBytes,
		RAMAvailBytes: 256 * giBBytes,
	}); !errors.Is(pErr, ErrInsufficientDisk) {
		t.Errorf("N=4390B on ssh with 300 GiB disk err = %v, want ErrInsufficientDisk", pErr)
	}

	// aarch64 toolchain validation: succeeds without avx2/bmi2 when g++/make/readelf/nproc/bash are present.
	armExtra := &ExtraVMProbe{
		Arch:           "aarch64",
		GXXVersion:     "13.3.0",
		MakePresent:    true,
		ReadelfPresent: true,
		NprocCount:     16,
		BashPresent:    true,
		AVX2:           false,
		BMI2:           false,
		DevShmBytes:    16 * giBBytes,
		TmpFSType:      "ext4",
		TmpFreeBytes:   100 * giBBytes,
		WorkDir:        "/mnt/gpu-nvme/fibcolab",
		WorkFSType:     "ext4",
		WorkFreeBytes:  1024 * giBBytes,
	}
	if !IsARM64Arch("aarch64") || !IsARM64Arch("ARM64") || IsARM64Arch("x86_64") {
		t.Error("IsARM64Arch classification mismatch")
	}
	if vErr := ValidateVMForMode(&VMInfo{Extra: armExtra}, 1_000_000_000, "gpu", true, false, false); vErr != nil {
		t.Fatalf("aarch64 native build validation failed: %v", vErr)
	}
	if vErr := ValidateVMForMode(&VMInfo{Extra: armExtra}, 1_000_000_000, "gpu", true, true, false); !errors.Is(vErr, ErrCUDAAarch64Unsupported) {
		t.Errorf("aarch64 CUDA build err = %v, want ErrCUDAAarch64Unsupported", vErr)
	}
	if got := resolveLiveTmpFree(&VMInfo{Extra: armExtra}); got != 1024*giBBytes {
		t.Errorf("resolveLiveTmpFree(WorkFreeBytes) = %d, want 1024 GiB", got)
	}

	// aarch64 missing readelf must fail (even with objdump=true); x86_64 missing objdump must also fail.
	armMissing := *armExtra
	armMissing.ReadelfPresent = false
	armMissing.ObjdumpPresent = true
	if vErr := ValidateVMForMode(&VMInfo{Extra: &armMissing}, 1_000_000, "gpu", true, false, false); !errors.Is(vErr, ErrMissingToolchain) {
		t.Errorf("aarch64 missing readelf err = %v, want ErrMissingToolchain", vErr)
	}
	x86Missing := *armExtra
	x86Missing.Arch = "x86_64"
	x86Missing.AVX2 = true
	x86Missing.BMI2 = true
	x86Missing.ObjdumpPresent = false
	if vErr := ValidateVMForMode(&VMInfo{Extra: &x86Missing}, 1_000_000, "gpu", true, false, false); !errors.Is(vErr, ErrMissingToolchain) {
		t.Errorf("x86_64 missing objdump err = %v, want ErrMissingToolchain", vErr)
	}

	// Forbidden work_dir filesystem or mount paths rejected fail-closed (SEC-P5-03).
	for _, tc := range []struct {
		workFS  string
		workDir string
	}{
		{"vfat", "/var/tmp/fibcolab"},
		{"msdos", "/var/tmp/fibcolab"},
		{"fat32", "/var/tmp/fibcolab"},
		{"fuse.drivefs", "/var/tmp/fibcolab"},
		{"ext4", "/mnt/g/fibcolab"},
		{"ext4", "/content/drive/MyDrive/fibcolab"},
	} {
		badWork := *armExtra
		badWork.WorkFSType = tc.workFS
		badWork.WorkDir = tc.workDir
		if vErr := ValidateVMForMode(&VMInfo{Extra: &badWork}, 1_000_000, "gpu", false, false, false); !errors.Is(vErr, ErrUnsafeSpillFS) {
			t.Errorf("workFS=%q workDir=%q err = %v, want ErrUnsafeSpillFS", tc.workFS, tc.workDir, vErr)
		}
	}

	// IOBackendMode parsing, Doctor precedence, ExtraVMProbe fallback, and IOBackendWarning contract (EF-P5-02).
	if got := IOBackendWarning(nil); got != "" {
		t.Errorf("IOBackendWarning(nil) = %q, want empty", got)
	}
	if got := ResolveIOBackendMode(&VMInfo{}); got != "" {
		t.Errorf("ResolveIOBackendMode(empty) = %q, want empty", got)
	}
	for _, mode := range []string{"io_uring_direct", "pread_pool_direct", ""} {
		vm := &VMInfo{Doctor: &DoctorReport{IOBackendMode: mode}}
		if got := IOBackendWarning(vm); got != "" {
			t.Errorf("IOBackendWarning(%q) = %q, want empty", mode, got)
		}
	}
	docBuf, err := ParseDoctorJSON([]byte(`{"version":"0.2.0","os":"linux","arch":"arm64","io_backend_mode":"buffered_fadvise","ok":true}`))
	if err != nil || docBuf.IOBackendMode != "buffered_fadvise" {
		t.Fatalf("ParseDoctorJSON(io_backend_mode) = (%+v, %v)", docBuf, err)
	}
	if warn := IOBackendWarning(&VMInfo{Doctor: docBuf}); warn == "" || !strings.Contains(warn, "buffered_fadvise") {
		t.Errorf("IOBackendWarning(buffered_fadvise) = %q, want non-empty warning", warn)
	}

	// Fallback to ExtraVMProbe.IOBackendMode when Doctor is nil (e.g. `fibcolab probe`).
	extraOnlyVM := &VMInfo{Extra: &ExtraVMProbe{IOBackendMode: "BUFFERED_FADVISE"}}
	if got := ResolveIOBackendMode(extraOnlyVM); got != "buffered_fadvise" {
		t.Errorf("ResolveIOBackendMode(Extra fallback) = %q, want buffered_fadvise", got)
	}
	if warn := IOBackendWarning(extraOnlyVM); warn == "" {
		t.Error("IOBackendWarning(Extra buffered_fadvise) should be non-empty")
	}

	// Doctor overrides Extra when both are present.
	bothVM := &VMInfo{
		Doctor: &DoctorReport{IOBackendMode: "io_uring_direct"},
		Extra:  &ExtraVMProbe{IOBackendMode: "buffered_fadvise"},
	}
	if got := ResolveIOBackendMode(bothVM); got != "io_uring_direct" {
		t.Errorf("ResolveIOBackendMode(Doctor precedence) = %q, want io_uring_direct", got)
	}
}

func TestExactBitlenLucasAndSequencePlanning(t *testing.T) {
	t.Parallel()

	lucasVectors := []struct {
		n      uint64
		bitlen uint64
		limbs  uint64
	}{
		{0, 2, 1},   // L(0) = 2
		{1, 1, 1},   // L(1) = 1
		{2, 2, 1},   // L(2) = 3
		{10, 7, 1},  // L(10) = 123
		{92, 64, 1}, // L(92) fits in uint64
		{93, 65, 2}, // L(93) spills to 2 limbs
		{1_000_000, 694_242, 10_848},
	}
	for _, tc := range lucasVectors {
		gotBits := ExactBitlenLucas(tc.n)
		gotLimbs := LimbsCount(gotBits)
		gotLUCC := EstimateLUCCBytes(tc.n)
		wantLUCC := 24 + 8*tc.limbs
		if gotBits != tc.bitlen || gotLimbs != tc.limbs || gotLUCC != wantLUCC {
			t.Errorf("L(%d): got (bits=%d, limbs=%d, bytes=%d), want (%d, %d, %d)",
				tc.n, gotBits, gotLimbs, gotLUCC, tc.bitlen, tc.limbs, wantLUCC)
		}
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", SequenceFib},
		{"fib", SequenceFib},
		{"LUCAS", SequenceLucas},
		{" pair ", SequencePair},
	} {
		got, err := NormalizeSequence(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeSequence(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
	if _, err := NormalizeSequence("tribonacci"); !errors.Is(err, ErrInvalidSequence) {
		t.Errorf("NormalizeSequence(tribonacci) err = %v, want ErrInvalidSequence", err)
	}

	if EstimateSequenceBytes(1_000_000, SequenceFib) != EstimateFIBCBytes(1_000_000) {
		t.Error("EstimateSequenceBytes(fib) mismatch")
	}
	if EstimateSequenceBytes(1_000_000, SequenceLucas) != EstimateLUCCBytes(1_000_000) {
		t.Error("EstimateSequenceBytes(lucas) mismatch")
	}
	if EstimateSequenceBytes(1_000_000, SequencePair) != EstimateFIBCBytes(1_000_000)+EstimateLUCCBytes(1_000_000) {
		t.Error("EstimateSequenceBytes(pair) mismatch")
	}

	// R0 boundary parity with GPU/internal/sysinfo/plan.go: N=92 is R0 for lucas/pair, N=93 is R1 for lucas/pair.
	for _, seq := range []string{SequenceLucas, SequencePair} {
		p92, err := PlanOffline(OfflinePlanRequest{N: 92, Sequence: seq, ProfileName: "L4", Mode: "gpu"})
		if err != nil || p92.Regime != "R0" {
			t.Errorf("PlanOffline(92, %s) = (%+v, %v), want R0", seq, p92, err)
		}
		p93, err := PlanOffline(OfflinePlanRequest{N: 93, Sequence: seq, ProfileName: "L4", Mode: "gpu"})
		if err != nil || p93.Regime != "R1" {
			t.Errorf("PlanOffline(93, %s) = (%+v, %v), want R1", seq, p93, err)
		}
	}

	// R2 pair RAM overhead (+ limbs*8) and R2 lucas planning.
	p10BFib, err := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, Sequence: SequenceFib, ProfileName: "L4", Mode: "gpu"})
	if err != nil || p10BFib.Regime != "R2" {
		t.Fatalf("PlanOffline(10B, fib) = (%+v, %v)", p10BFib, err)
	}
	p10BPair, err := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, Sequence: SequencePair, ProfileName: "L4", Mode: "gpu"})
	if err != nil || p10BPair.Regime != "R2" {
		t.Fatalf("PlanOffline(10B, pair) = (%+v, %v)", p10BPair, err)
	}
	wantPairR2RAM := p10BFib.PeakRAMBytes + p10BFib.Limbs*8
	if p10BPair.PeakRAMBytes != wantPairR2RAM {
		t.Errorf("R2 pair PeakRAMBytes = %d, want %d (fib %d + limbs*8)", p10BPair.PeakRAMBytes, wantPairR2RAM, p10BFib.PeakRAMBytes)
	}
	p10BLuc, err := PlanOffline(OfflinePlanRequest{N: 10_000_000_000, Sequence: SequenceLucas, ProfileName: "L4", Mode: "gpu"})
	if err != nil || p10BLuc.Regime != "R2" || p10BLuc.LucasLimbs == 0 {
		t.Fatalf("PlanOffline(10B, lucas) = (%+v, %v)", p10BLuc, err)
	}

	// R3 pair disk overhead (+ EstimateFIBCBytes(N)) and tight disk fail-closed rejection.
	p1TFib, err := PlanOffline(OfflinePlanRequest{
		N:             1_000_000_000_000,
		Sequence:      SequenceFib,
		ProfileName:   "A100-80",
		Mode:          "gpu",
		Provider:      "ssh",
		WorkFreeBytes: 500 * giBBytes,
	})
	if err != nil || p1TFib.Regime != "R3" || p1TFib.PeakDiskBytes == 0 {
		t.Fatalf("PlanOffline(1T, fib, ssh) = (%+v, %v)", p1TFib, err)
	}
	p1TPair, err := PlanOffline(OfflinePlanRequest{
		N:             1_000_000_000_000,
		Sequence:      SequencePair,
		ProfileName:   "A100-80",
		Mode:          "gpu",
		Provider:      "ssh",
		WorkFreeBytes: 500 * giBBytes,
	})
	if err != nil || p1TPair.Regime != "R3" {
		t.Fatalf("PlanOffline(1T, pair, ssh) = (%+v, %v)", p1TPair, err)
	}
	wantPairR3Disk := p1TFib.PeakDiskBytes + EstimateFIBCBytes(1_000_000_000_000)
	if p1TPair.PeakDiskBytes != wantPairR3Disk {
		t.Errorf("R3 pair PeakDiskBytes = %d, want %d (fib %d + FIBC slab)", p1TPair.PeakDiskBytes, wantPairR3Disk, p1TFib.PeakDiskBytes)
	}
	// On standard A100-80 (226 GiB /tmp, 191 GiB usable), 1T pair pushes disk over 191 GiB!
	if _, pairDiskErr := PlanOffline(OfflinePlanRequest{
		N:           1_000_000_000_000,
		Sequence:    SequencePair,
		ProfileName: "A100-80",
		Mode:        "gpu",
	}); !errors.Is(pairDiskErr, ErrInsufficientDisk) {
		t.Errorf("1T pair on standard A100-80 /tmp err = %v, want ErrInsufficientDisk", pairDiskErr)
	}

	pLuc, err := PlanOffline(OfflinePlanRequest{N: 1_000_000, Sequence: SequenceLucas, ProfileName: "L4", Mode: "gpu"})
	if err != nil || !pLuc.Feasible || pLuc.Sequence != SequenceLucas || pLuc.LucasBitlen != 694_242 || pLuc.LucasLimbs != 10_848 {
		t.Fatalf("PlanOffline(1M, lucas) = (%+v, %v)", pLuc, err)
	}
	pPair, err := PlanOffline(OfflinePlanRequest{N: 1_000_000, Sequence: SequencePair, ProfileName: "L4", Mode: "cross-verify"})
	if err != nil || !pPair.Feasible || pPair.Sequence != SequencePair || pPair.ResultBytes != EstimateFIBCBytes(1_000_000)+EstimateLUCCBytes(1_000_000) {
		t.Fatalf("PlanOffline(1M, pair) = (%+v, %v)", pPair, err)
	}
	if _, err := PlanOffline(OfflinePlanRequest{N: 100, Sequence: "invalid", ProfileName: "L4", Mode: "gpu"}); !errors.Is(err, ErrInvalidSequence) {
		t.Errorf("PlanOffline invalid sequence err = %v, want ErrInvalidSequence", err)
	}
}

func TestEstimateCPUMemoryBytes(t *testing.T) {
	t.Parallel()

	// F(10B) ~15.81 GiB (ADR-0017 D4 / ADR-0016 D2).
	const want10B uint64 = 16_973_106_240
	if got10B := EstimateCPUMemoryBytes(10_000_000_000); got10B != want10B {
		t.Errorf("EstimateCPUMemoryBytes(10B) = %d, want %d", got10B, want10B)
	}

	// F(18.55B) >= 28 GiB across the 1536 MiB NTT knee.
	if got1855 := EstimateCPUMemoryBytes(18_550_000_000); got1855 < 28*giBBytes {
		t.Errorf("EstimateCPUMemoryBytes(18.55B) = %d (< 28 GiB)", got1855)
	}

	// Monotonicity across 15B..200B.
	var prev uint64
	for _, n := range []uint64{15_000_000_000, 18_550_000_000, 18_560_000_000, 20_000_000_000, 50_000_000_000, 100_000_000_000, 200_000_000_000} {
		got := EstimateCPUMemoryBytes(n)
		if got < prev {
			t.Errorf("EstimateCPUMemoryBytes(%d) = %d < prev %d", n, got, prev)
		}
		prev = got
	}

	// F(50B) in [20, 32] GiB and F(100B) in [36, 40] GiB.
	if got50B := EstimateCPUMemoryBytes(50_000_000_000); got50B < 20*giBBytes || got50B > 32*giBBytes {
		t.Errorf("EstimateCPUMemoryBytes(50B) = %d, want in [20, 32] GiB", got50B)
	}
	if got100B := EstimateCPUMemoryBytes(100_000_000_000); got100B < 36*giBBytes || got100B > 40*giBBytes {
		t.Errorf("EstimateCPUMemoryBytes(100B) = %d, want in [36, 40] GiB", got100B)
	}
	got200BGiB := float64(EstimateCPUMemoryBytes(200_000_000_000)) / float64(giBBytes)
	if got200BGiB < 68.0 || got200BGiB > 70.0 {
		t.Errorf("EstimateCPUMemoryBytes(200B) = %.3f GiB, want ~68.91 GiB", got200BGiB)
	}
}

// FuzzPlanAndProbeJSON verifies panic-freedom and algebraic/bounds invariants
// across JSON probe parsers, spill-path validation, 128-bit sizing, and offline planning.
func FuzzPlanAndProbeJSON(f *testing.F) {
	f.Add([]byte(`{"ok":true,"io_backend_mode":"io_uring_direct","ram_avail_bytes":55834574848}`), uint64(93), uint8(0), uint8(0), uint8(0), "/mnt/gpu-nvme/fibcolab")
	f.Add([]byte(`{"n":1000000000,"sequence":"pair","regime":"R2","ok":false,"error_code":"ERR_PREFLIGHT_RAM"}`), uint64(1_000_000_000), uint8(1), uint8(1), uint8(1), "/mnt/g/spill")
	f.Add([]byte(`{"arch":"aarch64","readelf_present":true,"io_backend_mode":"buffered_fadvise"}`), uint64(1_000_000_000_000), uint8(3), uint8(2), uint8(2), "/content/drive/MyDrive")
	f.Add([]byte(`{invalid`), MaxSupportedIndex+1, uint8(6), uint8(0), uint8(0), "/content/driver/tmp")

	profiles := [...]string{"T4", "L4", "A100-40", "A100-80", "H100-80", "G4-96", "CPU"}
	modes := [...]string{"gpu", "cpu", "cross-verify"}
	seqs := [...]string{SequenceFib, SequenceLucas, SequencePair}

	f.Fuzz(func(t *testing.T, raw []byte, n uint64, profIdx, modeIdx, seqIdx uint8, spillPath string) {
		doc, docErr := ParseDoctorJSON(raw)
		plan, planErr := ParsePlanJSON(raw)
		extra, extraErr := ParseExtraProbeJSON(raw)

		if len(raw) == 0 || len(raw) > DefaultMaxCertBytes {
			if docErr == nil || planErr == nil || extraErr == nil {
				t.Fatalf("out-of-bounds JSON (len=%d) must be rejected", len(raw))
			}
		}

		vm := &VMInfo{Doctor: doc, Plan: plan, Extra: extra}
		_ = ResolveIOBackendMode(vm)
		_ = IOBackendWarning(vm)
		_ = IsToolchainReady(extra, profIdx%2 == 0)

		unsafe, _ := IsUnsafeSpillFS("", "", spillPath)
		if spillPath == "/mnt/gpu-nvme/fibcolab" && unsafe {
			t.Fatalf("/mnt/gpu-nvme/fibcolab must never be rejected")
		}

		if n <= MaxSupportedIndex {
			fibBits := ExactBitlen(n)
			lucBits := ExactBitlenLucas(n)
			if lucBits < fibBits || lucBits-fibBits > 2 {
				t.Fatalf("bitlen invariant violated at n=%d: fib=%d lucas=%d", n, fibBits, lucBits)
			}
		}

		if n <= Max15SmoothNTTLen {
			m, err := Next15SmoothLen(n)
			if err != nil || m < max(n, MinConfigurableLeafLimbs) || m > Max15SmoothNTTLen {
				t.Fatalf("Next15SmoothLen(%d) = (%d, %v)", n, m, err)
			}
		}

		off, err := PlanOffline(OfflinePlanRequest{
			N:           n,
			Sequence:    seqs[int(seqIdx)%len(seqs)],
			ProfileName: profiles[int(profIdx)%len(profiles)],
			Mode:        modes[int(modeIdx)%len(modes)],
			Provider:    "colab",
		})
		if n > MaxSupportedIndex {
			if !errors.Is(err, ErrInvalidIndex) {
				t.Fatalf("PlanOffline(n=%d > max) err = %v, want ErrInvalidIndex", n, err)
			}
			return
		}
		if err == nil {
			if off == nil || !off.Feasible {
				t.Fatalf("PlanOffline(n=%d) returned nil error with infeasible plan: %+v", n, off)
			}
			if off.Bitlen != ExactBitlen(n) || off.Limbs != LimbsCount(off.Bitlen) {
				t.Fatalf("PlanOffline(n=%d) sizing mismatch", n)
			}
		}
	})
}
