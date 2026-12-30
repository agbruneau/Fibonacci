package fibc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func FuzzInspectStream(f *testing.F) {
	// Seed 1: valid F(0) FIBC frame
	var b0 bytes.Buffer
	_ = WriteLimbs(&b0, 0, nil)
	f.Add(b0.Bytes())

	// Seed 2: valid F(94) FIBC + L(94) LUCC pair stream
	var bPair bytes.Buffer
	_ = WriteLimbs(&bPair, 94, []uint64{0x689d014b58f23b1f, 0x0000000000000001})
	_ = WriteLucasLimbs(&bPair, 94, []uint64{0x7b98f0a4b1234567, 0x0000000000000003})
	f.Add(bPair.Bytes())

	// Seed 3: concatenated FIBC frames
	var bMulti bytes.Buffer
	_ = WriteLimbs(&bMulti, 1, []uint64{1})
	_ = WriteLimbs(&bMulti, 93, []uint64{12200160415121876738})
	f.Add(bMulti.Bytes())

	// Seed 4: malformed / truncated headers
	f.Add([]byte("FIBC"))
	f.Add([]byte("LUCC\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))

	// Seed 5: oversized bitlen header (must fail without huge allocation)
	var bigHdr [HeaderSize]byte
	copy(bigHdr[0:4], Magic)
	binary.LittleEndian.PutUint32(bigHdr[4:8], Version)
	binary.LittleEndian.PutUint64(bigHdr[8:16], 1)
	binary.LittleEndian.PutUint64(bigHdr[16:24], MaxBitlen+1)
	f.Add(bigHdr[:])

	primes := []uint64{(1 << 63) - 25, (1 << 62) - 57, 1_000_000_007}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}

		// Single FIBC frame: if valid, round-trips cleanly and respects sentinel errors.
		if fs, err := InspectSingleFrame(bytes.NewReader(data), primes); err != nil {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("InspectSingleFrame non-sentinel error: %v", err)
			}
		} else if fs == nil || fs.Limbs != LimbsCount(fs.Bitlen) {
			t.Fatalf("InspectSingleFrame invalid summary: %+v", fs)
		}

		// Single LUCC frame: if valid, bitlen >= 1.
		if ls, err := InspectSingleLucasFrame(bytes.NewReader(data), primes); err != nil {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("InspectSingleLucasFrame non-sentinel error: %v", err)
			}
		} else if ls == nil || ls.Bitlen == 0 || ls.Limbs != LimbsCount(ls.Bitlen) {
			t.Fatalf("InspectSingleLucasFrame invalid summary: %+v", ls)
		}

		// Concatenated FIBC stream
		if cnt, err := InspectStream(bytes.NewReader(data), primes, nil); err != nil {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("InspectStream non-sentinel error: %v", err)
			}
		} else if cnt < 1 {
			t.Fatalf("InspectStream returned cnt=%d with nil error", cnt)
		}

		// Mixed FIBC/LUCC stream with Merkle
		if cnt, err := InspectMixedFrameStreamWithMerkle(bytes.NewReader(data), primes, MinMerkleChunkBytes, nil); err != nil {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("InspectMixedFrameStreamWithMerkle non-sentinel error: %v", err)
			}
		} else if cnt < 1 {
			t.Fatalf("InspectMixedFrameStreamWithMerkle returned cnt=%d with nil error", cnt)
		}
	})
}
