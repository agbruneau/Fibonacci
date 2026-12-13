package fibc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"math/bits"
)

const (
	// FIBSMagic is the 4-byte ASCII magic header for FIBS v1 streams.
	FIBSMagic = "FIBS"
	// FIBSVersion is the canonical FIBS binary format version.
	FIBSVersion uint16 = 1
	// FIBSHeaderSize is the fixed 32-byte FIBS header size.
	FIBSHeaderSize = 32
	// FIBSBlockTerms is the fixed 64-term delta block width in FIBS v1.
	FIBSBlockTerms uint8 = 64

	fibsFlagU128Mantissa uint8 = 0x01
	fibsFlagSHA256Footer uint8 = 0x02
	fibsFlagDeltaBlocks  uint8 = 0x04
	fibsRequiredFlags    uint8 = fibsFlagSHA256Footer | fibsFlagDeltaBlocks
)

// FIBSHeader holds the decoded 32-byte FIBS v1 header.
type FIBSHeader struct {
	Version       uint16
	Precision     uint8
	Flags         uint8
	Start         uint64
	End           uint64
	MantissaBytes uint8
	BlockTerms    uint8
	StartExp10    uint64
}

// FIBSSummary holds validated metadata and footer verification for a FIBS v1 stream.
type FIBSSummary struct {
	Header         FIBSHeader
	Count          uint64
	SHA256Footer   string
	SHA256FooterOK bool
}

// ValidateFIBS streams and validates a canonical FIBS v1 stream including block delta masks,
// canonical mantissa ranges, and trailing 32-byte SHA-256 footer.
func ValidateFIBS(ctx context.Context, r io.Reader) (FIBSSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return FIBSSummary{}, err
	}

	var rawHdr [FIBSHeaderSize]byte
	if err := readExact(r, rawHdr[:]); err != nil {
		return FIBSSummary{}, err
	}
	hdr, count, err := parseAndValidateFIBSHeader(rawHdr)
	if err != nil {
		return FIBSSummary{}, err
	}

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])

	if bErr := validateFIBSBlocks(ctx, r, hasher, hdr, count); bErr != nil {
		return FIBSSummary{}, bErr
	}

	var footer [sha256.Size]byte
	if err := readExact(r, footer[:]); err != nil {
		return FIBSSummary{}, err
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return FIBSSummary{}, eofErr
	}

	computed := hasher.Sum(nil)
	if !bytes.Equal(footer[:], computed) {
		return FIBSSummary{}, fmt.Errorf("%w: FIBS SHA-256 footer mismatch", ErrInvalidFormat)
	}
	return FIBSSummary{
		Header:         hdr,
		Count:          count,
		SHA256Footer:   hex.EncodeToString(footer[:]),
		SHA256FooterOK: true,
	}, nil
}

func parseAndValidateFIBSHeader(raw [FIBSHeaderSize]byte) (FIBSHeader, uint64, error) {
	if string(raw[0:4]) != FIBSMagic {
		return FIBSHeader{}, 0, fmt.Errorf("%w: bad FIBS magic %x", ErrInvalidFormat, raw[0:4])
	}
	ver := binary.LittleEndian.Uint16(raw[4:6])
	if ver != FIBSVersion {
		return FIBSHeader{}, 0, fmt.Errorf("%w: unsupported FIBS version %d", ErrInvalidFormat, ver)
	}
	prec := raw[6]
	if prec < MinSciPrecision || prec > MaxSciPrecision {
		return FIBSHeader{}, 0, fmt.Errorf("%w: FIBS precision %d outside [1, 34]", ErrInvalidFormat, prec)
	}
	flags := raw[7]
	mantBytes := raw[24]
	blockTerms := raw[25]
	if err := validateFIBSFlagsAndSizes(prec, flags, mantBytes, blockTerms); err != nil {
		return FIBSHeader{}, 0, err
	}

	start := binary.LittleEndian.Uint64(raw[8:16])
	end := binary.LittleEndian.Uint64(raw[16:24])
	if start > end || (start == 0 && end == math.MaxUint64) {
		return FIBSHeader{}, 0, fmt.Errorf("%w: invalid FIBS range [%d..%d]", ErrInvalidFormat, start, end)
	}
	count := (end - start) + 1
	startExp10 := readUint48LE(raw[26:32])
	if start == 0 && startExp10 != 0 {
		return FIBSHeader{}, 0, fmt.Errorf("%w: FIBS start=0 must have start_exp10=0 (got %d)", ErrInvalidFormat, startExp10)
	}
	if start >= 7 && startExp10 == 0 {
		return FIBSHeader{}, 0, fmt.Errorf("%w: FIBS start=%d must have non-zero start_exp10", ErrInvalidFormat, start)
	}
	if startExp10 >= (uint64(1) << 40) {
		return FIBSHeader{}, 0, fmt.Errorf("%w: FIBS start_exp10=%d exceeds sci-stream bound", ErrInvalidFormat, startExp10)
	}
	if err := checkFIBSTotalSize(count, mantBytes); err != nil {
		return FIBSHeader{}, 0, err
	}

	return FIBSHeader{
		Version:       ver,
		Precision:     prec,
		Flags:         flags,
		Start:         start,
		End:           end,
		MantissaBytes: mantBytes,
		BlockTerms:    blockTerms,
		StartExp10:    startExp10,
	}, count, nil
}

func validateFIBSFlagsAndSizes(prec, flags, mantBytes, blockTerms uint8) error {
	if flags&0xF8 != 0 || (flags&fibsRequiredFlags) != fibsRequiredFlags {
		return fmt.Errorf("%w: invalid FIBS flags 0x%02x", ErrInvalidFormat, flags)
	}
	wantU128 := prec >= 19
	hasU128 := (flags & fibsFlagU128Mantissa) != 0
	if wantU128 != hasU128 {
		return fmt.Errorf("%w: FIBS u128 flag 0x%02x inconsistent with precision %d", ErrInvalidFormat, flags, prec)
	}
	wantMantBytes := uint8(8)
	if wantU128 {
		wantMantBytes = 16
	}
	if mantBytes != wantMantBytes {
		return fmt.Errorf("%w: FIBS mantissa_bytes %d != expected %d", ErrInvalidFormat, mantBytes, wantMantBytes)
	}
	if blockTerms != FIBSBlockTerms {
		return fmt.Errorf("%w: FIBS block_terms %d != 64", ErrInvalidFormat, blockTerms)
	}
	return nil
}

func checkFIBSTotalSize(count uint64, mantBytes uint8) error {
	blocks := (count-1)/64 + 1
	hiB, maskBytes := bits.Mul64(blocks, 8)
	hiM, mantTotal := bits.Mul64(count, uint64(mantBytes))
	if hiB != 0 || hiM != 0 {
		return fmt.Errorf("%w: FIBS payload size overflows uint64", ErrInvalidFormat)
	}
	s1, c1 := bits.Add64(FIBSHeaderSize+sha256.Size, maskBytes, 0)
	_, c2 := bits.Add64(s1, mantTotal, 0)
	if c1 != 0 || c2 != 0 {
		return fmt.Errorf("%w: FIBS total byte length overflows uint64", ErrInvalidFormat)
	}
	return nil
}

func validateFIBSBlocks(ctx context.Context, r io.Reader, hasher io.Writer, hdr FIBSHeader, count uint64) error {
	lowBound := pow10U128[hdr.Precision-1]
	highBound := pow10U128[hdr.Precision].sub(u128{lo: 1})
	var maskBuf [8]byte
	mantBuf := make([]byte, int(FIBSBlockTerms)*int(hdr.MantissaBytes))

	remaining := count
	blockIdx := uint64(0)
	globalTerm := uint64(0)

	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		t := min(remaining, uint64(FIBSBlockTerms))
		if err := readExact(r, maskBuf[:]); err != nil {
			return err
		}
		_, _ = hasher.Write(maskBuf[:])
		mask := binary.LittleEndian.Uint64(maskBuf[:])
		if blockIdx == 0 && (mask&1) != 0 {
			return fmt.Errorf("%w: FIBS block 0 bit 0 delta_exp10_mask must be 0", ErrInvalidFormat)
		}
		if t < 64 && (mask>>t) != 0 {
			return fmt.Errorf("%w: FIBS unused delta_exp10_mask bits non-zero", ErrInvalidFormat)
		}

		mantLen := int(t) * int(hdr.MantissaBytes)
		if err := readExact(r, mantBuf[:mantLen]); err != nil {
			return err
		}
		_, _ = hasher.Write(mantBuf[:mantLen])

		for j := uint64(0); j < t; j++ {
			k := hdr.Start + globalTerm + j
			q := readMantissa(mantBuf[int(j)*int(hdr.MantissaBytes):], hdr.MantissaBytes)
			if err := validateFIBSMantissa(k, q, lowBound, highBound); err != nil {
				return err
			}
		}
		remaining -= t
		globalTerm += t
		blockIdx++
	}
	return nil
}

func readMantissa(src []byte, mantBytes uint8) u128 {
	lo := binary.LittleEndian.Uint64(src[0:8])
	var hi uint64
	if mantBytes == 16 {
		hi = binary.LittleEndian.Uint64(src[8:16])
	}
	return u128{hi: hi, lo: lo}
}

func validateFIBSMantissa(k uint64, q, lowBound, highBound u128) error {
	if k == 0 {
		if q.hi != 0 || q.lo != 0 {
			return fmt.Errorf("%w: FIBS q_0 must be 0", ErrInvalidFormat)
		}
		return nil
	}
	if q.cmp(lowBound) < 0 || q.cmp(highBound) > 0 {
		return fmt.Errorf("%w: FIBS mantissa out of canonical range at k=%d", ErrInvalidFormat, k)
	}
	return nil
}

func readUint48LE(b []byte) uint64 {
	return uint64(b[0]) |
		(uint64(b[1]) << 8) |
		(uint64(b[2]) << 16) |
		(uint64(b[3]) << 24) |
		(uint64(b[4]) << 32) |
		(uint64(b[5]) << 40)
}
