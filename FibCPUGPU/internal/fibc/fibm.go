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
	// FIBMMagic is the 4-byte ASCII magic header for FIBM v1 streams.
	FIBMMagic = "FIBM"
	// FIBMVersion is the canonical FIBM binary format version.
	FIBMVersion uint16 = 1
	// FIBMHeaderSize is the fixed 32-byte FIBM header size.
	FIBMHeaderSize = 32

	// ModIDCustom represents arbitrary uint64 moduli >= 2.
	ModIDCustom uint8 = 0
	// ModIDPow2_64 represents modulus 2^64.
	ModIDPow2_64 uint8 = 1
	// ModID1e9p7 represents modulus 10^9 + 7.
	ModID1e9p7 uint8 = 2
	// ModIDMers61 represents modulus 2^61 - 1.
	ModIDMers61 uint8 = 3
	// ModIDCRT2x32 represents packed dual 32-bit CRT residues (10^9+7 << 32 | 998244353).
	ModIDCRT2x32 uint8 = 4

	// ModVal1e9p7 is 1000000007.
	ModVal1e9p7 uint64 = 1_000_000_007
	// ModValMers61 is 2^61 - 1.
	ModValMers61 uint64 = (1 << 61) - 1
	// ModValCRT2x32 is 0x3b9aca073b800001 ((10^9+7) * 998244353 + ... wait canonical constant 4294967327063015425).
	ModValCRT2x32 uint64 = 0x3b9aca073b800001
	// ModValCRTSecond is 998244353.
	ModValCRTSecond uint64 = 998_244_353

	fibmStreamChunkWords = 8192
)

// FIBMHeader holds the decoded 32-byte FIBM v1 header.
type FIBMHeader struct {
	Version      uint16
	WordBytes    uint8
	ModulusID    uint8
	Start        uint64
	End          uint64
	ModulusValue uint64
}

// FIBMSummary holds validated metadata and SHA-256 footer check for a FIBM v1 stream.
type FIBMSummary struct {
	Header         FIBMHeader
	Count          uint64
	SHA256Footer   string
	SHA256FooterOK bool
}

// ValidateFIBM streams and validates a canonical FIBM v1 stream, enforcing strict word_bytes
// bijection, canonical residue bounds, and trailing 32-byte SHA-256 footer.
func ValidateFIBM(ctx context.Context, r io.Reader) (FIBMSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return FIBMSummary{}, err
	}

	var rawHdr [FIBMHeaderSize]byte
	if err := readExact(r, rawHdr[:]); err != nil {
		return FIBMSummary{}, err
	}
	hdr, count, err := parseAndValidateFIBMHeader(rawHdr)
	if err != nil {
		return FIBMSummary{}, err
	}

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])

	if rErr := validateFIBMResidues(ctx, r, hasher, hdr, count); rErr != nil {
		return FIBMSummary{}, rErr
	}

	var footer [sha256.Size]byte
	if err := readExact(r, footer[:]); err != nil {
		return FIBMSummary{}, err
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return FIBMSummary{}, eofErr
	}

	if !bytes.Equal(footer[:], hasher.Sum(nil)) {
		return FIBMSummary{}, fmt.Errorf("%w: FIBM SHA-256 footer mismatch", ErrInvalidFormat)
	}
	return FIBMSummary{
		Header:         hdr,
		Count:          count,
		SHA256Footer:   hex.EncodeToString(footer[:]),
		SHA256FooterOK: true,
	}, nil
}

func parseAndValidateFIBMHeader(raw [FIBMHeaderSize]byte) (FIBMHeader, uint64, error) {
	if string(raw[0:4]) != FIBMMagic {
		return FIBMHeader{}, 0, fmt.Errorf("%w: bad FIBM magic %x", ErrInvalidFormat, raw[0:4])
	}
	ver := binary.LittleEndian.Uint16(raw[4:6])
	if ver != FIBMVersion {
		return FIBMHeader{}, 0, fmt.Errorf("%w: unsupported FIBM version %d", ErrInvalidFormat, ver)
	}
	wordBytes := raw[6]
	modID := raw[7]
	start := binary.LittleEndian.Uint64(raw[8:16])
	end := binary.LittleEndian.Uint64(raw[16:24])
	modVal := binary.LittleEndian.Uint64(raw[24:32])

	if err := validateFIBMModulusBijection(wordBytes, modID, modVal); err != nil {
		return FIBMHeader{}, 0, err
	}
	if start > end || (start == 0 && end == math.MaxUint64) {
		return FIBMHeader{}, 0, fmt.Errorf("%w: invalid FIBM range [%d..%d]", ErrInvalidFormat, start, end)
	}
	count := (end - start) + 1
	hi, resBytes := bits.Mul64(count, uint64(wordBytes))
	if hi != 0 {
		return FIBMHeader{}, 0, fmt.Errorf("%w: FIBM residue byte size overflows uint64", ErrInvalidFormat)
	}
	if _, carry := bits.Add64(FIBMHeaderSize+sha256.Size, resBytes, 0); carry != 0 {
		return FIBMHeader{}, 0, fmt.Errorf("%w: FIBM total byte size overflows uint64", ErrInvalidFormat)
	}

	return FIBMHeader{
		Version:      ver,
		WordBytes:    wordBytes,
		ModulusID:    modID,
		Start:        start,
		End:          end,
		ModulusValue: modVal,
	}, count, nil
}

func validateFIBMModulusBijection(wordBytes, modID uint8, modVal uint64) error {
	type fixedSpec struct {
		wantVal   uint64
		wantBytes uint8
		desc      string
	}
	fixed := map[uint8]fixedSpec{
		ModIDPow2_64: {0, 8, "modulus_value=0 word_bytes=8"},
		ModID1e9p7:   {ModVal1e9p7, 4, "modulus_value=1000000007 word_bytes=4"},
		ModIDMers61:  {ModValMers61, 8, "modulus_value=2^61-1 word_bytes=8"},
		ModIDCRT2x32: {ModValCRT2x32, 8, "crt2x32 modulus_value word_bytes=8"},
	}
	if spec, ok := fixed[modID]; ok {
		if modVal != spec.wantVal || wordBytes != spec.wantBytes {
			return fmt.Errorf("%w: FIBM id=%d requires %s", ErrInvalidFormat, modID, spec.desc)
		}
		return nil
	}
	if modID != ModIDCustom {
		return fmt.Errorf("%w: unknown FIBM modulus_id %d", ErrInvalidFormat, modID)
	}
	if modVal < 2 {
		return fmt.Errorf("%w: FIBM id=0 requires modulus_value >= 2 (got %d)", ErrInvalidFormat, modVal)
	}
	wantWord := uint8(4)
	if modVal > math.MaxUint32+1 {
		wantWord = 8
	}
	if wordBytes != wantWord {
		return fmt.Errorf("%w: FIBM id=0 modulus %d requires word_bytes=%d (got %d)", ErrInvalidFormat, modVal, wantWord, wordBytes)
	}
	return nil
}

func validateFIBMResidues(ctx context.Context, r io.Reader, hasher io.Writer, hdr FIBMHeader, count uint64) error {
	bufCap := int(min(count, fibmStreamChunkWords)) * int(hdr.WordBytes)
	buf := make([]byte, bufCap)
	remaining := count
	idx := uint64(0)

	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := min(remaining, fibmStreamChunkWords)
		byteLen := int(batch) * int(hdr.WordBytes)
		if err := readExact(r, buf[:byteLen]); err != nil {
			return err
		}
		_, _ = hasher.Write(buf[:byteLen])
		for i := uint64(0); i < batch; i++ {
			off := int(i) * int(hdr.WordBytes)
			var val uint64
			if hdr.WordBytes == 4 {
				val = uint64(binary.LittleEndian.Uint32(buf[off : off+4]))
			} else {
				val = binary.LittleEndian.Uint64(buf[off : off+8])
			}
			if err := validateFIBMResidue(hdr.ModulusID, hdr.ModulusValue, val, hdr.Start+idx+i); err != nil {
				return err
			}
		}
		remaining -= batch
		idx += batch
	}
	return nil
}

func validateFIBMResidue(modID uint8, modVal, val, k uint64) error {
	switch modID {
	case ModIDPow2_64:
		return nil
	case ModIDCRT2x32:
		hi := val >> 32
		lo := val & math.MaxUint32
		if hi >= ModVal1e9p7 || lo >= ModValCRTSecond {
			return fmt.Errorf("%w: FIBM crt2x32 residue out of bounds at k=%d", ErrInvalidFormat, k)
		}
		return nil
	default:
		if val >= modVal {
			return fmt.Errorf("%w: FIBM residue %d >= modulus %d at k=%d", ErrInvalidFormat, val, modVal, k)
		}
		return nil
	}
}
