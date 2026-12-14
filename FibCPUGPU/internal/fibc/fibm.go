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
	// ModValCRTSecond is 998244353 (low 32-bit modulus in ModIDCRT2x32).
	ModValCRTSecond uint64 = 998_244_353
	// ModValCRT2x32 packs (ModVal1e9p7 << 32) | ModValCRTSecond (0x3b9aca073b800001 / 4294967327063015425).
	ModValCRT2x32 uint64 = (ModVal1e9p7 << 32) | ModValCRTSecond

	fibmStreamChunkWords = 8192
)

type fibmCheckKind uint8

const (
	fibmCheckNone fibmCheckKind = iota
	fibmCheckCRT2x32
	fibmCheckU32
	fibmCheckU64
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
	if r == nil {
		return FIBMSummary{}, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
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
	if fErr := readExact(r, footer[:]); fErr != nil {
		return FIBMSummary{}, fErr
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return FIBMSummary{}, eofErr
	}

	var computed [sha256.Size]byte
	if !bytes.Equal(footer[:], hasher.Sum(computed[:0])) {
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
	switch modID {
	case ModIDPow2_64:
		return checkFixedFIBMModulus(modID, wordBytes, modVal, 8, 0, "modulus_value=0 word_bytes=8")
	case ModID1e9p7:
		return checkFixedFIBMModulus(modID, wordBytes, modVal, 4, ModVal1e9p7, "modulus_value=1000000007 word_bytes=4")
	case ModIDMers61:
		return checkFixedFIBMModulus(modID, wordBytes, modVal, 8, ModValMers61, "modulus_value=2^61-1 word_bytes=8")
	case ModIDCRT2x32:
		return checkFixedFIBMModulus(modID, wordBytes, modVal, 8, ModValCRT2x32, "crt2x32 modulus_value word_bytes=8")
	case ModIDCustom:
		return validateCustomFIBMModulus(wordBytes, modVal)
	default:
		return fmt.Errorf("%w: unknown FIBM modulus_id %d", ErrInvalidFormat, modID)
	}
}

func checkFixedFIBMModulus(modID, wordBytes uint8, modVal uint64, wantBytes uint8, wantVal uint64, desc string) error {
	if modVal != wantVal || wordBytes != wantBytes {
		return fmt.Errorf("%w: FIBM id=%d requires %s", ErrInvalidFormat, modID, desc)
	}
	return nil
}

func validateCustomFIBMModulus(wordBytes uint8, modVal uint64) error {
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

func classifyFIBMCheck(hdr FIBMHeader) fibmCheckKind {
	switch {
	case hdr.ModulusID == ModIDPow2_64 || (hdr.ModulusID == ModIDCustom && hdr.ModulusValue == math.MaxUint32+1):
		return fibmCheckNone
	case hdr.ModulusID == ModIDCRT2x32:
		return fibmCheckCRT2x32
	case hdr.WordBytes == 4:
		return fibmCheckU32
	default:
		return fibmCheckU64
	}
}

func validateFIBMResidues(ctx context.Context, r io.Reader, hasher io.Writer, hdr FIBMHeader, count uint64) error {
	wordBytes := int(hdr.WordBytes)
	bufCap := int(min(count, fibmStreamChunkWords)) * wordBytes
	buf := make([]byte, bufCap)
	kind := classifyFIBMCheck(hdr)

	remaining := count
	idx := uint64(0)
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := min(remaining, fibmStreamChunkWords)
		byteLen := int(batch) * wordBytes
		if err := readExact(r, buf[:byteLen]); err != nil {
			return err
		}
		_, _ = hasher.Write(buf[:byteLen])
		if kind != fibmCheckNone {
			if err := validateFIBMChunk(kind, buf[:byteLen], hdr.ModulusValue, hdr.Start+idx); err != nil {
				return err
			}
		}
		remaining -= batch
		idx += batch
	}
	return nil
}

func validateFIBMChunk(kind fibmCheckKind, raw []byte, modVal, startK uint64) error {
	switch kind {
	case fibmCheckCRT2x32:
		return validateFIBMChunkCRT2x32(raw, startK)
	case fibmCheckU32:
		return validateFIBMChunkU32(raw, modVal, startK)
	default:
		return validateFIBMChunkU64(raw, modVal, startK)
	}
}

func validateFIBMChunkCRT2x32(raw []byte, startK uint64) error {
	const maxLo = uint32(ModValCRTSecond)
	const maxHi = uint32(ModVal1e9p7)
	for off := 0; off < len(raw); off += 8 {
		lo := binary.LittleEndian.Uint32(raw[off : off+4])
		hi := binary.LittleEndian.Uint32(raw[off+4 : off+8])
		if hi >= maxHi || lo >= maxLo {
			return fmt.Errorf("%w: FIBM crt2x32 residue out of bounds at k=%d", ErrInvalidFormat, startK+uint64(off/8))
		}
	}
	return nil
}

func validateFIBMChunkU32(raw []byte, modVal, startK uint64) error {
	mod32 := uint32(modVal)
	for off := 0; off < len(raw); off += 4 {
		val := binary.LittleEndian.Uint32(raw[off : off+4])
		if val >= mod32 {
			return fmt.Errorf("%w: FIBM residue %d >= modulus %d at k=%d", ErrInvalidFormat, val, modVal, startK+uint64(off/4))
		}
	}
	return nil
}

func validateFIBMChunkU64(raw []byte, modVal, startK uint64) error {
	for off := 0; off < len(raw); off += 8 {
		val := binary.LittleEndian.Uint64(raw[off : off+8])
		if val >= modVal {
			return fmt.Errorf("%w: FIBM residue %d >= modulus %d at k=%d", ErrInvalidFormat, val, modVal, startK+uint64(off/8))
		}
	}
	return nil
}
