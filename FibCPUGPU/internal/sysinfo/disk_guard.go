package sysinfo

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"strings"
)

type volumeInfo struct {
	FreeBytes    uint64
	FSType       string
	MountOrDrive string
	IsFAT32      bool
}

var volumeProbeFunc = probeVolumeOS

// EstimateRangeBinBytes computes the normative FIBC v1 stream byte requirement D_req without uint64 wraparound.
func EstimateRangeBinBytes(start, end, step uint64) (uint64, error) {
	if step == 0 || start > end {
		return 0, fmt.Errorf("%w: invalid range/step [%d..%d] step=%d", ErrDiskBudgetExceeded, start, end, step)
	}
	intervals := (end - start) / step
	m, carry := bits.Add64(intervals, 1, 0)
	if carry != 0 {
		return math.MaxUint64, nil
	}
	bPrime := start + intervals*step

	if bPrime < 1000 && m <= 2000 {
		var exact uint64
		for k := start; k <= bPrime; k += step {
			exact = satAdd64(exact, satAdd64(24, satMul64(8, exactSmallFibLimbs(k))))
			if k > end-step {
				break
			}
		}
		return exact, nil
	}

	// D_req = M*24 + 8 * ceil((M/2) * (((A + B')*log2(phi))/64 + 1))
	sumIdx := new(big.Int).Add(new(big.Int).SetUint64(start), new(big.Int).SetUint64(bPrime))
	log2PhiScaled := big.NewInt(6942419136306173) // scaled log2(phi) * 1e16
	c64Scaled := big.NewInt(640_000_000_000_000_000)
	den := big.NewInt(1_280_000_000_000_000_000) // 2 * 64 * 1e16

	inner := new(big.Int).Mul(sumIdx, log2PhiScaled)
	inner.Add(inner, c64Scaled)
	num := new(big.Int).Mul(new(big.Int).SetUint64(m), inner)
	num.Add(num, new(big.Int).Sub(den, big.NewInt(1)))
	limbs := new(big.Int).Div(num, den)

	total := new(big.Int).Mul(limbs, big.NewInt(8))
	hdr := new(big.Int).Mul(new(big.Int).SetUint64(m), big.NewInt(24))
	total.Add(total, hdr)
	if !total.IsUint64() {
		return math.MaxUint64, nil
	}
	return total.Uint64(), nil
}

func exactSmallFibLimbs(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	if n <= 93 {
		return 1
	}
	a, b := uint64(0), uint64(1)
	bigA, bigB := big.NewInt(0), big.NewInt(1)
	for i := uint64(2); i <= 93; i++ {
		a, b = b, a+b
	}
	bigA.SetUint64(a)
	bigB.SetUint64(b)
	var tmp big.Int
	for i := uint64(94); i <= n; i++ {
		tmp.Add(bigA, bigB)
		bigA.Set(bigB)
		bigB.Set(&tmp)
	}
	blInt := bigB.BitLen()
	if blInt <= 0 {
		return 1
	}
	bl := uint64(blInt)
	return (bl-1)/64 + 1
}

// EstimateStreamModBytes computes exact FIBM v1 output size: 64 + count * wordBytes.
func EstimateStreamModBytes(count uint64, wordBytes uint8) (uint64, error) {
	if wordBytes != 4 && wordBytes != 8 {
		return 0, fmt.Errorf("%w: invalid word_bytes=%d", ErrDiskBudgetExceeded, wordBytes)
	}
	payloadHi, payloadLo := bits.Mul64(count, uint64(wordBytes))
	if payloadHi != 0 {
		return math.MaxUint64, nil
	}
	total, c := bits.Add64(64, payloadLo, 0)
	if c != 0 {
		return math.MaxUint64, nil
	}
	return total, nil
}

// EstimateStreamSciBinBytes computes exact FIBS v1 output size: 64 + 8*ceil(count/64) + count*mantissaBytes.
func EstimateStreamSciBinBytes(count uint64, mantissaBytes uint8) (uint64, error) {
	if mantissaBytes != 8 && mantissaBytes != 16 {
		return 0, fmt.Errorf("%w: invalid mantissa_bytes=%d", ErrDiskBudgetExceeded, mantissaBytes)
	}
	blocks := count / 64
	if count%64 != 0 {
		blocks++
	}
	masks := satMul64(blocks, 8)
	mant := satMul64(count, uint64(mantissaBytes))
	return satAdd64(64, satAdd64(masks, mant)), nil
}

// EstimateStreamSciTextBytes estimates ASCII scientific stream bytes (divided by 2 only when zstd=true).
func EstimateStreamSciTextBytes(end, count uint64, precision int, zstd bool) (uint64, error) {
	if precision < 1 || precision > 34 {
		return 0, fmt.Errorf("%w: invalid sci precision %d", ErrDiskBudgetExceeded, precision)
	}
	e10 := estimateExp10(end)
	dExp := uint64(2)
	if e10 >= 10 {
		dExp = uint64(len(fmt.Sprintf("%d", e10)))
		if dExp < 2 {
			dExp = 2
		}
	}
	perTerm := uint64(precision) + 3 + dExp
	if precision >= 2 {
		perTerm++
	}
	total := satMul64(count, perTerm)
	if zstd {
		total /= 2
	}
	return total, nil
}

func estimateExp10(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	// floor(n * log10(phi)) using fixed-point 2089876402499787 / 1e16.
	hi, lo := bits.Mul64(n, 2089876402499787)
	if hi == 0 {
		return lo / 10_000_000_000_000_000
	}
	prod := new(big.Int).Mul(new(big.Int).SetUint64(n), big.NewInt(2089876402499787))
	q := prod.Div(prod, big.NewInt(10_000_000_000_000_000))
	if !q.IsUint64() {
		return math.MaxUint64
	}
	return q.Uint64()
}

// CheckDiskBudget enforces the 10 GB quadratic range cap, FAT32/G: hard block, and R_safe disk reserve.
func CheckDiskBudget(targetPath string, reqBytes uint64, isRangeOrStride, forceLarge bool) error {
	if isRangeOrStride && !forceLarge && reqBytes > MaxLocalBinBytes {
		return fmt.Errorf(
			"%w: quadratic range guard: disk_required_bytes=%d requested_bytes=%d exceeds 10 GB safety cap (use --force-large or switch to 'fibcpugpu stream')",
			ErrDiskBudgetExceeded, reqBytes, reqBytes,
		)
	}

	if targetPath == "" {
		return nil
	}
	return checkVolumeDiskBudget(targetPath, reqBytes, isRangeOrStride)
}

// CheckDiskBudgetPair enforces disk budget across paired raw+zstd outputs (requiring 2*rawBytes when sharing one volume).
func CheckDiskBudgetPair(rawPath, zstPath string, rawBytes uint64, isRangeOrStride, forceLarge bool) error {
	if isRangeOrStride && !forceLarge && rawBytes > MaxLocalBinBytes {
		return fmt.Errorf(
			"%w: quadratic range guard: disk_required_bytes=%d requested_bytes=%d exceeds 10 GB safety cap (use --force-large or switch to 'fibcpugpu stream')",
			ErrDiskBudgetExceeded, rawBytes, rawBytes,
		)
	}
	rawVol, err := probeCheckedVolume(rawPath, rawBytes, false)
	if err != nil {
		return err
	}
	zstVol, err := probeCheckedVolume(zstPath, rawBytes, false)
	if err != nil {
		return err
	}

	if sameVolumeInfo(rawPath, zstPath, rawVol, zstVol) {
		return enforceFreeSpace(rawPath, satMul64(rawBytes, 2), rawVol.FreeBytes)
	}
	if err := enforceFreeSpace(rawPath, rawBytes, rawVol.FreeBytes); err != nil {
		return err
	}
	return enforceFreeSpace(zstPath, rawBytes, zstVol.FreeBytes)
}

func checkVolumeDiskBudget(targetPath string, reqBytes uint64, enforceFATOnSmallMissing bool) error {
	vol, err := probeCheckedVolume(targetPath, reqBytes, enforceFATOnSmallMissing)
	if err != nil {
		return err
	}
	return enforceFreeSpace(targetPath, reqBytes, vol.FreeBytes)
}

func probeCheckedVolume(targetPath string, reqBytes uint64, enforceFATOnSmallMissing bool) (volumeInfo, error) {
	vol, err := volumeProbeFunc(targetPath)
	if isGDrivePath(targetPath) || isGDrivePath(vol.MountOrDrive) {
		return vol, formatFAT32Error(targetPath, reqBytes, vol.FreeBytes)
	}
	if isFAT32PathOrVol(targetPath, vol) && (reqBytes > FAT32MaxFileBytes || (err != nil && enforceFATOnSmallMissing)) {
		return vol, formatFAT32Error(targetPath, reqBytes, vol.FreeBytes)
	}
	if err != nil {
		return vol, fmt.Errorf(
			"%w: cannot probe target disk %s: disk_required_bytes=%d disk_free_bytes=0 requested_bytes=%d free_bytes=0 (%v)",
			ErrDiskBudgetExceeded, targetPath, reqBytes, reqBytes, err,
		)
	}
	return vol, nil
}

func enforceFreeSpace(targetPath string, reqBytes, freeBytes uint64) error {
	rSafe := maxUint64(freeBytes/10, MinSafetyReserveBytes)
	usable := uint64(0)
	if freeBytes > rSafe {
		usable = freeBytes - rSafe
	}
	if reqBytes > usable {
		return fmt.Errorf(
			"%w: insufficient free space for %s (disk_required_bytes=%d, disk_free_bytes=%d, requested_bytes=%d, free_bytes=%d)",
			ErrDiskBudgetExceeded, targetPath, reqBytes, freeBytes, reqBytes, freeBytes,
		)
	}
	return nil
}

// CheckSpillDir rejects FAT32/G: spill paths and checks the 16 GiB free space requirement.
func CheckSpillDir(dir string) error {
	if dir == "" {
		dir = defaultSpillDir()
	}
	vol, err := volumeProbeFunc(dir)
	if isFAT32PathOrVol(dir, vol) {
		return formatFAT32Error(dir, SpillMinFreeBytes, vol.FreeBytes)
	}
	if err != nil {
		return fmt.Errorf(
			"%w: spill dir %s unavailable: disk_required_bytes=%d disk_free_bytes=0 requested_bytes=%d free_bytes=0 (%v)",
			ErrSpillDirInvalid, dir, SpillMinFreeBytes, SpillMinFreeBytes, err,
		)
	}
	if vol.FreeBytes < SpillMinFreeBytes {
		return fmt.Errorf(
			"%w: spill dir %s requires >= 16 GiB free (disk_required_bytes=%d, disk_free_bytes=%d, requested_bytes=%d, free_bytes=%d)",
			ErrDiskBudgetExceeded, dir, SpillMinFreeBytes, vol.FreeBytes, SpillMinFreeBytes, vol.FreeBytes,
		)
	}
	return nil
}

func formatFAT32Error(path string, reqBytes, freeBytes uint64) error {
	return fmt.Errorf(
		"%w: path %s uses FAT32/G: which is forbidden (disk_required_bytes=%d, disk_free_bytes=%d, requested_bytes=%d, free_bytes=%d)",
		ErrFAT32Rejected, path, reqBytes, freeBytes, reqBytes, freeBytes,
	)
}

func isFAT32PathOrVol(path string, vol volumeInfo) bool {
	if vol.IsFAT32 || isFAT32FSType(vol.FSType) {
		return true
	}
	return isGDrivePath(path) || isGDrivePath(vol.MountOrDrive)
}

func isFAT32FSType(fs string) bool {
	switch strings.ToLower(strings.TrimSpace(fs)) {
	case "fat32", "vfat", "msdos", "fat":
		return true
	default:
		return false
	}
}

func isGDrivePath(p string) bool {
	low := strings.ToLower(filepath.ToSlash(strings.TrimSpace(p)))
	if strings.HasPrefix(low, "g:") {
		return true
	}
	return low == "/mnt/g" || strings.HasPrefix(low, "/mnt/g/")
}

func sameVolumeInfo(p1, p2 string, v1, v2 volumeInfo) bool {
	if v1.MountOrDrive != "" && v2.MountOrDrive != "" {
		return strings.EqualFold(v1.MountOrDrive, v2.MountOrDrive)
	}
	return strings.EqualFold(filepath.VolumeName(p1), filepath.VolumeName(p2))
}

func nearestExistingDir(path string) string {
	cur := filepath.Clean(path)
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if info.IsDir() {
				return cur
			}
			return filepath.Dir(cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func maxUint64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
