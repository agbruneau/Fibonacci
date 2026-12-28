package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

type failAfterReader struct {
	data []byte
	pos  int
	err  error
}

func (f *failAfterReader) Read(p []byte) (int, error) {
	if f.pos < len(f.data) {
		n := copy(p, f.data[f.pos:])
		f.pos += n
		return n, nil
	}
	return 0, f.err
}

type failWriter struct {
	failAfter int
	written   int
}

func (f *failWriter) Write(p []byte) (int, error) {
	if f.written >= f.failAfter {
		return 0, errors.New("write error")
	}
	f.written += len(p)
	return len(p), nil
}

func TestLUCCGoldenVectorsAndStreaming(t *testing.T) {
	t.Parallel()

	// Canonical Lucas values:
	// L(0)=2 (2 bits, 1 limb, 32B), L(1)=1 (1 bit, 1 limb, 32B), L(2)=3 (2 bits, 1 limb, 32B),
	// L(10)=123 (7 bits, 1 limb, 32B), L(92)=16860207025497407047 (64 bits, 1 limb, 32B),
	// L(93)=27280388024614569596 (65 bits, 2 limbs, 40B).
	vectors := []struct {
		n       uint64
		bitlen  uint64
		limbs   []uint64
		wantLen int
	}{
		{0, 2, []uint64{2}, 32},
		{1, 1, []uint64{1}, 32},
		{2, 2, []uint64{3}, 32},
		{10, 7, []uint64{123}, 32},
		{92, 64, []uint64{16860207025497407047}, 32},
		{93, 65, []uint64{8833643950905017980, 1}, 40},
	}

	primes := []uint64{1000000007, (1 << 63) - 25}
	var multiBuf bytes.Buffer

	for _, tc := range vectors {
		var buf bytes.Buffer
		sha, err := WriteLucasFrame(&buf, tc.n, tc.bitlen, tc.limbs)
		if err != nil {
			t.Fatalf("WriteLucasFrame(L(%d)): %v", tc.n, err)
		}
		if buf.Len() != tc.wantLen {
			t.Fatalf("L(%d) frame len = %d, want %d", tc.n, buf.Len(), tc.wantLen)
		}
		rawSum := sha256.Sum256(buf.Bytes())
		if got := hex.EncodeToString(rawSum[:]); got != sha {
			t.Fatalf("L(%d) sha = %s, want %s", tc.n, sha, got)
		}
		// io.Discard fast-path parity.
		discardSHA, dErr := WriteLucasFrame(io.Discard, tc.n, tc.bitlen, tc.limbs)
		if dErr != nil || discardSHA != sha {
			t.Fatalf("WriteLucasFrame(io.Discard, L(%d)) = (%s, %v), want %s", tc.n, discardSHA, dErr, sha)
		}

		// InspectSingleLucasFrame round-trip.
		sum, err := InspectSingleLucasFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("InspectSingleLucasFrame(L(%d)): %v", tc.n, err)
		}
		if sum.N != tc.n || sum.Bitlen != tc.bitlen || sum.Limbs != uint64(len(tc.limbs)) || sum.LUCCSHA256 != sha {
			t.Errorf("L(%d) summary mismatch: %+v", tc.n, sum)
		}
		// PROTO-04 domain separation: BoundarySHA256 (FIBC) != LucasBoundarySHA256 (LUCC).
		fibBound := BoundarySHA256(tc.n, tc.bitlen, sum.Limbs, sum.LowLimbs, sum.TopLimbs)
		if fibBound == sum.LucasBoundarySHA256 {
			t.Errorf("PROTO-04 domain separation failed: FIBC and LUCC boundary hashes collided for L(%d)", tc.n)
		}

		multiBuf.Write(buf.Bytes())
	}

	// InspectLucasFrameStream over all 6 vectors.
	cnt, err := InspectLucasFrameStream(bytes.NewReader(multiBuf.Bytes()), primes, nil)
	if err != nil || cnt != len(vectors) {
		t.Fatalf("InspectLucasFrameStream = (%d, %v), want %d", cnt, err, len(vectors))
	}

	// InspectMixedFrameStream over bi-frame pair (FIBC F(10) + LUCC L(10)).
	var pairBuf bytes.Buffer
	fibSHA, err := WriteFrame(&pairBuf, 10, 6, []uint64{55})
	if err != nil {
		t.Fatal(err)
	}
	lucSHA, err := WriteLucasFrame(&pairBuf, 10, 7, []uint64{123})
	if err != nil {
		t.Fatal(err)
	}
	var seen []*MixedFrame
	mc, err := InspectMixedFrameStream(bytes.NewReader(pairBuf.Bytes()), primes, func(m *MixedFrame) error {
		seen = append(seen, m)
		return nil
	})
	if err != nil || mc != 2 || len(seen) != 2 {
		t.Fatalf("InspectMixedFrameStream = (%d, %v)", mc, err)
	}
	if seen[0].IsLucas || seen[0].Fib.FIBCSHA256 != fibSHA || !seen[1].IsLucas || seen[1].Lucas.LUCCSHA256 != lucSHA {
		t.Fatalf("pair frames mismatch: %+v %+v", seen[0], seen[1])
	}
}

func TestLUCCNegativeGuardsPROTO04(t *testing.T) {
	t.Parallel()

	// 1. bitlen == 0 and bitlen > MaxBitlen rejected on EncodeLucasHeader / DecodeLucasHeader.
	if _, err := EncodeLucasHeader(0, 0); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("EncodeLucasHeader(0, 0) = %v, want ErrInvalidFormat", err)
	}
	if _, err := EncodeLucasHeader(10, MaxBitlen+1); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("EncodeLucasHeader(10, MaxBitlen+1) = %v, want ErrInvalidFormat", err)
	}
	if _, err := DecodeLucasHeader([]byte("LUCC")); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("short LUCC header err = %v", err)
	}
	fibHdr, _ := EncodeHeader(10, 6)
	if _, err := DecodeLucasHeader(fibHdr[:]); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("PROTO-04: FIBC magic accepted by DecodeLucasHeader: %v", err)
	}
	badVer := [HeaderSize]byte{}
	copy(badVer[0:4], LucasMagic)
	binary.LittleEndian.PutUint32(badVer[4:8], 2)
	binary.LittleEndian.PutUint64(badVer[16:24], 2)
	if _, err := DecodeLucasHeader(badVer[:]); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad LUCC version err = %v", err)
	}
	zeroBitHdr := [HeaderSize]byte{}
	copy(zeroBitHdr[0:4], LucasMagic)
	binary.LittleEndian.PutUint32(zeroBitHdr[4:8], LucasVersion)
	if _, err := DecodeLucasHeader(zeroBitHdr[:]); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("PROTO-04: LUCC bitlen=0 accepted: %v", err)
	}

	// 2. WriteLucasFrame error paths (nil writer, limb count, unnormalized top limb, write error).
	if _, err := WriteLucasFrame(nil, 0, 2, []uint64{2}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("nil writer err = %v", err)
	}
	if _, err := WriteLucasFrame(io.Discard, 0, 0, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bitlen 0 write err = %v", err)
	}
	if _, err := WriteLucasFrame(io.Discard, 10, 7, []uint64{123, 0}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("extra zero limb write err = %v", err)
	}
	if _, err := WriteLucasFrame(io.Discard, 10, 7, []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("top limb bitlen mismatch err = %v", err)
	}
	if _, err := WriteLucasFrame(&failWriter{failAfter: 0}, 10, 7, []uint64{123}); err == nil {
		t.Error("expected header write error")
	}
	if _, err := WriteLucasFrame(&failWriter{failAfter: HeaderSize}, 10, 7, []uint64{123}); err == nil {
		t.Error("expected body write error")
	}

	// 3. InspectSingleLucasFrame negative witnesses: nil reader, bad prime, trailing bytes, truncated, FIBC confusion, read IO err.
	var validBuf bytes.Buffer
	_, _ = WriteLucasFrame(&validBuf, 10, 7, []uint64{123})
	validBytes := validBuf.Bytes()

	if _, err := InspectSingleLucasFrame(nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("nil reader err = %v", err)
	}
	if _, err := InspectSingleLucasFrame(bytes.NewReader(validBytes), []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad prime err = %v", err)
	}
	if _, err := InspectSingleLucasFrame(bytes.NewReader(validBytes[:10]), nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated header err = %v", err)
	}
	if _, err := InspectSingleLucasFrame(bytes.NewReader(validBytes[:HeaderSize+4]), nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated body err = %v", err)
	}
	withExtra := append(append([]byte{}, validBytes...), 0x00)
	if _, err := InspectSingleLucasFrame(bytes.NewReader(withExtra), nil); !errors.Is(err, ErrTrailingBytes) {
		t.Errorf("trailing bytes err = %v, want ErrTrailingBytes", err)
	}
	if _, err := InspectSingleLucasFrame(&failAfterReader{data: validBytes, err: errors.New("boom")}, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("trailing read IO err = %v, want ErrReadIO", err)
	}
	var fibBuf bytes.Buffer
	_, _ = WriteFrame(&fibBuf, 10, 6, []uint64{55})
	if _, err := InspectSingleLucasFrame(bytes.NewReader(fibBuf.Bytes()), nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("PROTO-04: FIBC accepted by InspectSingleLucasFrame: %v", err)
	}

	// 4. InspectLucasFrameStream and InspectMixedFrameStream negative cases.
	if _, err := InspectLucasFrameStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("nil lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("empty lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(validBytes[:5]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(&failAfterReader{err: errors.New("io")}, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("io lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(validBytes), []uint64{1}, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad prime lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(fibBuf.Bytes()), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("fibc in lucas stream err = %v", err)
	}
	if _, err := InspectLucasFrameStream(bytes.NewReader(validBytes[:HeaderSize+4]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated body lucas stream err = %v", err)
	}
	stopErr := errors.New("stop")
	if _, err := InspectLucasFrameStream(bytes.NewReader(validBytes), nil, func(*LucasFrameSummary) error { return stopErr }); !errors.Is(err, stopErr) {
		t.Errorf("callback error propagation = %v", err)
	}

	if _, err := InspectMixedFrameStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("nil mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("empty mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader([]byte("BAD")), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(&failAfterReader{err: errors.New("io")}, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("io mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(validBytes), []uint64{1}, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad prime mixed stream err = %v", err)
	}
	badMagic := make([]byte, HeaderSize)
	copy(badMagic[0:4], "NOPE")
	if _, err := InspectMixedFrameStream(bytes.NewReader(badMagic), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("unknown magic mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(fibBuf.Bytes()[:HeaderSize+2]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated fib mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(validBytes[:HeaderSize+2]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated lucas mixed stream err = %v", err)
	}
	badFibHdr := make([]byte, HeaderSize)
	copy(badFibHdr[0:4], Magic)
	if _, err := InspectMixedFrameStream(bytes.NewReader(badFibHdr), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad fib header mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(zeroBitHdr[:]), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad lucas header mixed stream err = %v", err)
	}
	if _, err := InspectMixedFrameStream(bytes.NewReader(validBytes), nil, func(*MixedFrame) error { return stopErr }); !errors.Is(err, stopErr) {
		t.Errorf("mixed callback error propagation = %v", err)
	}
}
