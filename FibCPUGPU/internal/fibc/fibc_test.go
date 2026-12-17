package fibc_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

func nilContext() context.Context {
	return nil
}

func bigFibValue(n int) *big.Int {
	a, b := big.NewInt(0), big.NewInt(1)
	for range n {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

// bigIntTopLimbs returns up to maxKeep most-significant 64-bit limbs of v in
// little-endian limb order using big-endian byte conversion (portable across
// 32-bit and 64-bit architectures). Passing maxKeep <= 0 returns all limbs.
func bigIntTopLimbs(v *big.Int, maxKeep int) []uint64 {
	if v == nil || v.Sign() <= 0 {
		return nil
	}
	be := v.Bytes()
	totalLimbs := (len(be) + 7) / 8
	keep := totalLimbs
	if maxKeep > 0 && keep > maxKeep {
		keep = maxKeep
	}
	out := make([]uint64, keep)
	for i := range keep {
		limbIdx := totalLimbs - keep + i
		hiEnd := len(be) - limbIdx*8
		loStart := max(0, hiEnd-8)
		var limb uint64
		for _, b := range be[loStart:hiEnd] {
			limb = (limb << 8) | uint64(b)
		}
		out[i] = limb
	}
	return out
}

// oracleSciFromBigInt formats a non-negative big.Int in canonical half-to-even
// scientific notation using exact base-10 string rounding as an independent oracle.
func oracleSciFromBigInt(v *big.Int, precision int) string {
	if v.Sign() == 0 {
		return "0"
	}
	digits := v.String()
	exp := len(digits) - 1
	mant := make([]byte, precision)
	if len(digits) <= precision {
		copy(mant, digits)
		for i := len(digits); i < precision; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant, digits[:precision])
		next := digits[precision]
		restAllZero := strings.TrimLeft(digits[precision+1:], "0") == ""
		roundUp := next > '5' || (next == '5' && (!restAllZero || (mant[precision-1]-'0')%2 == 1))
		if roundUp {
			carry := true
			for i := precision - 1; i >= 0 && carry; i-- {
				if mant[i] == '9' {
					mant[i] = '0'
				} else {
					mant[i]++
					carry = false
				}
			}
			if carry {
				mant[0] = '1'
				for i := 1; i < precision; i++ {
					mant[i] = '0'
				}
				exp++
			}
		}
	}
	var b strings.Builder
	b.Grow(precision + 24)
	b.WriteByte(mant[0])
	if precision > 1 {
		b.WriteByte('.')
		b.Write(mant[1:])
	}
	fmt.Fprintf(&b, "e+%02d", exp)
	return b.String()
}

func makeTestFIBS(t *testing.T, precision uint8, start, startExp10 uint64, deltaMasks []uint64, mantissas [][2]uint64) []byte {
	t.Helper()
	var buf bytes.Buffer
	var mantBytes uint8 = 8
	var flags uint8 = 0x02 | 0x04
	if precision >= 19 {
		mantBytes = 16
		flags |= 0x01
	}
	count := uint64(len(mantissas))
	end := start + count - 1
	var hdr [fibc.FIBSHeaderSize]byte
	copy(hdr[0:4], fibc.FIBSMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], fibc.FIBSVersion)
	hdr[6] = precision
	hdr[7] = flags
	binary.LittleEndian.PutUint64(hdr[8:16], start)
	binary.LittleEndian.PutUint64(hdr[16:24], end)
	hdr[24] = mantBytes
	hdr[25] = fibc.FIBSBlockTerms
	for i := range 6 {
		hdr[26+i] = byte(startExp10 >> (8 * i))
	}
	buf.Write(hdr[:])

	numBlocks := int((count + 63) / 64)
	for bIdx := range numBlocks {
		var mask uint64
		if bIdx < len(deltaMasks) {
			mask = deltaMasks[bIdx]
		}
		var mb [8]byte
		binary.LittleEndian.PutUint64(mb[:], mask)
		buf.Write(mb[:])
		loIdx := bIdx * 64
		hiIdx := min(loIdx+64, len(mantissas))
		for i := loIdx; i < hiIdx; i++ {
			var q [16]byte
			binary.LittleEndian.PutUint64(q[0:8], mantissas[i][0])
			binary.LittleEndian.PutUint64(q[8:16], mantissas[i][1])
			buf.Write(q[:mantBytes])
		}
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func makeTestFIBM(t *testing.T, id, wordBytes uint8, start, end, modVal uint64, residues []uint64) []byte {
	t.Helper()
	var buf bytes.Buffer
	var hdr [fibc.FIBMHeaderSize]byte
	copy(hdr[0:4], fibc.FIBMMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], fibc.FIBMVersion)
	hdr[6] = wordBytes
	hdr[7] = id
	binary.LittleEndian.PutUint64(hdr[8:16], start)
	binary.LittleEndian.PutUint64(hdr[16:24], end)
	binary.LittleEndian.PutUint64(hdr[24:32], modVal)
	buf.Write(hdr[:])
	for _, r := range residues {
		if wordBytes == 4 {
			var b4 [4]byte
			binary.LittleEndian.PutUint32(b4[:], uint32(r))
			buf.Write(b4[:])
		} else {
			var b8 [8]byte
			binary.LittleEndian.PutUint64(b8[:], r)
			buf.Write(b8[:])
		}
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func mustEncodeFIBC(t *testing.T, n uint64, val *big.Int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := fibc.WriteFIBCFrame(&buf, n, val); err != nil {
		t.Fatalf("WriteFIBCFrame(%d) err=%v", n, err)
	}
	return buf.Bytes()
}

func bigIntModUint64(v *big.Int, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	mod := new(big.Int).SetUint64(m)
	return new(big.Int).Mod(v, mod).Uint64()
}

type errTestReader struct {
	err error
}

func (e *errTestReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

type errTestWriter struct {
	err error
}

func (e *errTestWriter) Write(_ []byte) (int, error) {
	return 0, e.err
}

type failAfterNWriter struct {
	written int
	limit   int
	err     error
}

func (w *failAfterNWriter) Write(p []byte) (int, error) {
	if w.written >= w.limit {
		return 0, w.err
	}
	rem := w.limit - w.written
	if len(p) <= rem {
		w.written += len(p)
		return len(p), nil
	}
	w.written += rem
	return rem, w.err
}

type zeroThenEOFReader struct {
	step int
}

func (r *zeroThenEOFReader) Read(_ []byte) (int, error) {
	r.step++
	if r.step == 1 {
		return 0, nil
	}
	return 0, io.EOF
}

type zeroThenByteReader struct {
	step int
}

func (r *zeroThenByteReader) Read(p []byte) (int, error) {
	r.step++
	if r.step == 1 {
		return 0, nil
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 0xAA
	return 1, nil
}

type zeroThenErrReader struct {
	step int
	err  error
}

func (r *zeroThenErrReader) Read(_ []byte) (int, error) {
	r.step++
	if r.step == 1 {
		return 0, nil
	}
	return 0, r.err
}

type alwaysZeroReader struct{}

func (*alwaysZeroReader) Read(_ []byte) (int, error) {
	return 0, nil
}

type cancelAfterNReadsReader struct {
	r      io.Reader
	limit  int
	reads  int
	cancel context.CancelFunc
}

func (c *cancelAfterNReadsReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.reads++
	if c.reads >= c.limit && c.cancel != nil {
		c.cancel()
	}
	return n, err
}

type customSeeker struct {
	data          []byte
	pos           int64
	seekStartCall int
	seekErrAt     int
	seekErr       error
	seekEndErr    error
	seekEndSize   *int64
	wrongStartOff *int64
	wrongDataOff  *int64
	readErrAtData error
}

func (s *customSeeker) Read(p []byte) (int, error) {
	if s.readErrAtData != nil && s.pos >= fibc.HeaderSize {
		return 0, s.readErrAtData
	}
	if s.pos >= int64(len(s.data)) {
		return 0, io.EOF
	}
	n := copy(p, s.data[s.pos:])
	s.pos += int64(n)
	return n, nil
}

func (s *customSeeker) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		if s.seekEndErr != nil {
			return 0, s.seekEndErr
		}
		if s.seekEndSize != nil {
			return *s.seekEndSize, nil
		}
		s.pos = int64(len(s.data)) + offset
		return s.pos, nil
	}
	s.seekStartCall++
	if s.seekErrAt == s.seekStartCall && s.seekErr != nil {
		return 0, s.seekErr
	}
	s.pos = offset
	if s.seekStartCall == 1 && s.wrongStartOff != nil {
		return *s.wrongStartOff, nil
	}
	if s.seekStartCall == 2 && s.wrongDataOff != nil {
		return *s.wrongDataOff, nil
	}
	return s.pos, nil
}

func TestFIBCValidationAndCorruption(t *testing.T) {
	t.Parallel()

	primes := []uint64{1_000_000_007, 2_305_843_009_213_693_951, 18_446_744_069_414_584_321}
	for _, n := range []uint64{0, 1, 93, 94, 200} {
		val := bigFibValue(int(n))
		raw := mustEncodeFIBC(t, n, val)
		wantLen, lenErr := fibc.ExpectedByteLen(uint64(val.BitLen()))
		if lenErr != nil || uint64(len(raw)) != wantLen {
			t.Fatalf("ExpectedByteLen(n=%d) got (%d, %v), actual len=%d", n, wantLen, lenErr, len(raw))
		}

		sum, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(raw), primes, nil)
		if err != nil {
			t.Fatalf("ValidateFIBCFrame(%d) err=%v", n, err)
		}
		wantHash := sha256.Sum256(raw)
		if sum.N != n || sum.Bitlen != uint64(val.BitLen()) || sum.NumLimbs != fibc.LimbsCount(sum.Bitlen) || sum.SHA256 != hex.EncodeToString(wantHash[:]) {
			t.Fatalf("summary mismatch for n=%d: %+v", n, sum)
		}
		for i, p := range primes {
			if got, want := sum.Residues[i], bigIntModUint64(val, p); got != want {
				t.Errorf("n=%d residue mod %d = %d, want %d", n, p, got, want)
			}
		}
		sci, sErr := fibc.FormatScientificFromTopLimbs(sum.Bitlen, sum.TopLimbs, 7)
		if sErr != nil {
			t.Fatalf("FormatScientificFromTopLimbs(%d) err=%v", n, sErr)
		}
		if wantSci := oracleSciFromBigInt(val, 7); sci != wantSci {
			t.Errorf("F(%d) P=7 got %q, want %q", n, sci, wantSci)
		}

		// Corrupt every magic byte (0..3) and version byte (4..7).
		for off := range 8 {
			corrupt := append([]byte(nil), raw...)
			corrupt[off] ^= 0x01
			if _, cErr := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(corrupt), primes, nil); !errors.Is(cErr, fibc.ErrInvalidFormat) {
				t.Errorf("n=%d corrupt header byte %d err=%v, want ErrInvalidFormat", n, off, cErr)
			}
		}
		// Truncate 1 byte and append 1 trailing byte.
		if _, tErr := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(raw[:len(raw)-1]), primes, nil); !errors.Is(tErr, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d truncated err=%v, want ErrInvalidFormat", n, tErr)
		}
		trail := append(append([]byte(nil), raw...), 0x00)
		if _, trErr := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(trail), primes, nil); !errors.Is(trErr, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d trailing err=%v, want ErrInvalidFormat", n, trErr)
		}
	}

	// ExpectedByteLen & header MaxBitlen (2^61) boundary checks (ARC-03).
	maxLen, maxErr := fibc.ExpectedByteLen(fibc.MaxBitlen)
	if maxErr != nil || maxLen != fibc.HeaderSize+8*fibc.LimbsCount(fibc.MaxBitlen) {
		t.Errorf("ExpectedByteLen(MaxBitlen) got (%d, %v)", maxLen, maxErr)
	}
	if _, err := fibc.ExpectedByteLen(fibc.MaxBitlen + 1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ExpectedByteLen(MaxBitlen+1) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ExpectedByteLen(math.MaxUint64); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ExpectedByteLen(MaxUint64) err=%v, want ErrInvalidFormat", err)
	}
	if hdrAtMax, err := fibc.EncodeHeader(1, fibc.MaxBitlen); err != nil {
		t.Errorf("EncodeHeader(1, MaxBitlen) unexpected err=%v", err)
	} else if parsed, vErr := fibc.ValidateHeader(hdrAtMax); vErr != nil || parsed.Bitlen != fibc.MaxBitlen {
		t.Errorf("ValidateHeader(MaxBitlen) got (%+v, %v)", parsed, vErr)
	}
	for _, over := range []uint64{fibc.MaxBitlen + 1, math.MaxUint64} {
		if _, err := fibc.EncodeHeader(1, over); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("EncodeHeader(1, %d) err=%v, want ErrInvalidFormat", over, err)
		}
		var overHdr [fibc.HeaderSize]byte
		copy(overHdr[0:4], fibc.Magic)
		binary.LittleEndian.PutUint32(overHdr[4:8], fibc.Version)
		binary.LittleEndian.PutUint64(overHdr[8:16], 1)
		binary.LittleEndian.PutUint64(overHdr[16:24], over)
		if _, err := fibc.ValidateHeader(overHdr); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("ValidateHeader(bitlen=%d) err=%v, want ErrInvalidFormat", over, err)
		}
		if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(overHdr[:]), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("ValidateFIBCFrame(bitlen=%d) err=%v, want ErrInvalidFormat", over, err)
		}
	}

	// Zero top limb & non-minimal bitlen padding on F(94).
	raw94 := mustEncodeFIBC(t, 94, bigFibValue(94))
	zeroTop := append([]byte(nil), raw94...)
	for i := len(zeroTop) - 8; i < len(zeroTop); i++ {
		zeroTop[i] = 0
	}
	if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(zeroTop), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("zero top limb err=%v, want ErrInvalidFormat", err)
	}
	badBitlen := append([]byte(nil), raw94...)
	binary.LittleEndian.PutUint64(badBitlen[16:24], 66)
	if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(badBitlen), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("bitlen mismatch err=%v, want ErrInvalidFormat", err)
	}

	// Header invariant bitlen == 0 iff n == 0.
	if _, err := fibc.EncodeHeader(0, 1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("EncodeHeader(0, 1) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.EncodeHeader(1, 0); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("EncodeHeader(1, 0) err=%v, want ErrInvalidFormat", err)
	}
	var badHdr [fibc.HeaderSize]byte
	copy(badHdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(badHdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(badHdr[8:16], 1)
	binary.LittleEndian.PutUint64(badHdr[16:24], 0)
	if _, err := fibc.ValidateHeader(badHdr); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateHeader(n=1, bitlen=0) err=%v, want ErrInvalidFormat", err)
	}

	// WriteFIBCFrame invalid inputs and write failure paths.
	if err := fibc.WriteFIBCFrame(&bytes.Buffer{}, 1, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteFIBCFrame(nil val) err=%v, want ErrInvalidFormat", err)
	}
	if err := fibc.WriteFIBCFrame(&bytes.Buffer{}, 1, big.NewInt(-1)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteFIBCFrame(negative) err=%v, want ErrInvalidFormat", err)
	}
	if err := fibc.WriteFIBCFrame(&bytes.Buffer{}, 0, big.NewInt(1)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteFIBCFrame(n=0, val=1) err=%v, want ErrInvalidFormat", err)
	}
	writeErr := errors.New("write boom")
	if err := fibc.WriteFIBCFrame(&errTestWriter{err: writeErr}, 94, bigFibValue(94)); !errors.Is(err, writeErr) {
		t.Errorf("WriteFIBCFrame header write fail got %v, want %v", err, writeErr)
	}
	if err := fibc.WriteFIBCFrame(&failAfterNWriter{limit: 24, err: writeErr}, 94, bigFibValue(94)); !errors.Is(err, writeErr) {
		t.Errorf("WriteFIBCFrame limb write fail got %v, want %v", err, writeErr)
	}
	hugeVal := new(big.Int).Lsh(big.NewInt(1), 5000*64)
	if err := fibc.WriteFIBCFrame(&failAfterNWriter{limit: 33000, err: writeErr}, 12345, hugeVal); !errors.Is(err, writeErr) {
		t.Errorf("WriteFIBCFrame mid-flush fail got %v, want %v", err, writeErr)
	}
}

func TestFIBCStreamTruncationBoundaries(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f0 := mustEncodeFIBC(t, 0, big.NewInt(0))
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))

	// C1 CRITICAL #1: multi-frame stream truncated right after frame 2's 24-byte header (0 limb bytes -> io.EOF).
	truncAfterHdr2 := append(append([]byte(nil), f0...), f94[:fibc.HeaderSize]...)
	_, err := fibc.ValidateFIBCStream(ctx, bytes.NewReader(truncAfterHdr2), []uint64{1_000_000_007})
	if !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Fatalf("multi-frame truncated after frame-2 header: got err=%v, want ErrInvalidFormat (NEVER nil)", err)
	}
	if errors.Is(err, io.EOF) {
		t.Errorf("truncated stream error must not wrap io.EOF: %v", err)
	}

	// C1 CRITICAL #2: multi-frame stream truncated mid-header of frame 2 (10 bytes -> io.ErrUnexpectedEOF).
	truncMidHdr2 := append(append([]byte(nil), f0...), f94[:10]...)
	if _, err2 := fibc.ValidateFIBCStream(ctx, bytes.NewReader(truncMidHdr2), []uint64{1_000_000_007}); !errors.Is(err2, fibc.ErrInvalidFormat) || errors.Is(err2, io.EOF) {
		t.Errorf("multi-frame truncated mid-header2 got err=%v", err2)
	}

	// C1 CRITICAL #3: multi-frame stream truncated exactly on a 256 KiB chunk boundary (32768*8 bytes).
	const chunkBytes = 32768 * 8
	multiChunkVal := new(big.Int).Lsh(big.NewInt(1), 32768*64) // 32769 limbs -> 2 chunks
	multiChunkFrame := mustEncodeFIBC(t, 777777, multiChunkVal)
	truncOnChunkBoundary := append(append([]byte(nil), f0...), multiChunkFrame[:fibc.HeaderSize+chunkBytes]...)
	_, chunkErr := fibc.ValidateFIBCStream(ctx, bytes.NewReader(truncOnChunkBoundary), []uint64{1_000_000_007})
	if !errors.Is(chunkErr, fibc.ErrInvalidFormat) {
		t.Fatalf("multi-frame truncated on 256 KiB chunk boundary: got err=%v, want ErrInvalidFormat (NEVER nil)", chunkErr)
	}
	if errors.Is(chunkErr, io.EOF) {
		t.Errorf("chunk-boundary truncation must not wrap io.EOF: %v", chunkErr)
	}

	// C1 CRITICAL #4: single-frame truncated at byte 24 must report truncated frame, NOT "empty FIBC stream".
	_, singleTruncErr := fibc.ValidateFIBCStream(ctx, bytes.NewReader(f94[:fibc.HeaderSize]), nil)
	if !errors.Is(singleTruncErr, fibc.ErrInvalidFormat) {
		t.Fatalf("single-frame truncated at byte 24: got err=%v, want ErrInvalidFormat", singleTruncErr)
	}
	if strings.Contains(singleTruncErr.Error(), "empty FIBC stream") {
		t.Errorf("single-frame truncated at byte 24 misreported as empty stream: %v", singleTruncErr)
	}
	if !strings.Contains(singleTruncErr.Error(), "truncated") {
		t.Errorf("single-frame truncated at byte 24 missing truncated detail: %v", singleTruncErr)
	}

	// Truly empty stream reports "empty FIBC stream".
	_, emptyErr := fibc.ValidateFIBCStream(ctx, bytes.NewReader(nil), nil)
	if !errors.Is(emptyErr, fibc.ErrInvalidFormat) || !strings.Contains(emptyErr.Error(), "empty FIBC stream") {
		t.Errorf("empty stream got err=%v, want ErrInvalidFormat (empty FIBC stream)", emptyErr)
	}
}

func TestReadErrNoDoubleWrap(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f0 := mustEncodeFIBC(t, 0, big.NewInt(0))
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))

	classified := []struct {
		name string
		err  error
	}{
		{"ErrInvalidFormat", fibc.ErrInvalidFormat},
		{"ErrZstdUnavailable", fibc.ErrZstdUnavailable},
		{"context.Canceled", context.Canceled},
		{"context.DeadlineExceeded", context.DeadlineExceeded},
	}

	for _, tc := range classified {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			er := &errTestReader{err: tc.err}

			// ValidateFIBCFrame header read.
			if _, err := fibc.ValidateFIBCFrame(ctx, er, nil, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBCFrame header err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// ValidateFIBCFrame limb chunk read.
			chunkR := io.MultiReader(bytes.NewReader(f94[:fibc.HeaderSize]), er)
			if _, err := fibc.ValidateFIBCFrame(ctx, chunkR, nil, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBCFrame chunk err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// ValidateFIBCFrame assertEOF.
			eofR := io.MultiReader(bytes.NewReader(f0), er)
			if _, err := fibc.ValidateFIBCFrame(ctx, eofR, nil, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBCFrame assertEOF err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// ValidateFIBCStream frame-2 header read.
			streamR := io.MultiReader(bytes.NewReader(f0), er)
			if _, err := fibc.ValidateFIBCStream(ctx, streamR, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBCStream frame2 err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// ValidateFIBS & ValidateFIBM.
			if _, err := fibc.ValidateFIBS(ctx, er); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBS err=%v, want %v without ErrReadIO", err, tc.err)
			}
			if _, err := fibc.ValidateFIBM(ctx, er); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBM err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// ReadTopWindow seek error with classified sentinel.
			if _, _, err := fibc.ReadTopWindow(&customSeeker{seekErrAt: 1, seekErr: tc.err}); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ReadTopWindow seek err=%v, want %v without ErrReadIO", err, tc.err)
			}
			// AnalyzeAutoWithHeaderCheck & ValidateFIBCStreamAuto peek error.
			if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, er, nil, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("AnalyzeAutoWithHeaderCheck err=%v, want %v without ErrReadIO", err, tc.err)
			}
			if _, _, err := fibc.ValidateFIBCStreamAuto(ctx, er, nil, nil); !errors.Is(err, tc.err) || errors.Is(err, fibc.ErrReadIO) {
				t.Errorf("ValidateFIBCStreamAuto err=%v, want %v without ErrReadIO", err, tc.err)
			}
		})
	}

	// Generic I/O error IS wrapped in ErrReadIO.
	diskErr := errors.New("disk read fault")
	if _, err := fibc.ValidateFIBCFrame(ctx, &errTestReader{err: diskErr}, nil, nil); !errors.Is(err, fibc.ErrReadIO) || !errors.Is(err, diskErr) {
		t.Errorf("generic I/O err=%v, want wrapped ErrReadIO + diskErr", err)
	}
	// Already-classified ErrReadIO is preserved without double-wrapping.
	if _, err := fibc.ValidateFIBCFrame(ctx, &errTestReader{err: fibc.ErrReadIO}, nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ErrReadIO passthrough got %v", err)
	}
}

func TestValidateFIBCStreamMultiFrameAndReducers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Build 200 small frames + a 35001-limb (2-chunk) frame + a 70001-limb (3-chunk) frame + small frame.
	type frameExpect struct {
		n   uint64
		val *big.Int
	}
	expected := make([]frameExpect, 0, 203)
	var stream bytes.Buffer
	a, b := big.NewInt(0), big.NewInt(1)
	for i := range 200 {
		v := new(big.Int).Set(a)
		expected = append(expected, frameExpect{n: uint64(i), val: v})
		if err := fibc.WriteFIBCFrame(&stream, uint64(i), v); err != nil {
			t.Fatalf("WriteFIBCFrame(%d) err=%v", i, err)
		}
		a.Add(a, b)
		a, b = b, a
	}

	// Multi-chunk frames with non-trivial lower and upper limbs to stress rChunk == 0 for m=2, 1<<32
	// and non-zero rChunk for odd/large primes (including 3-chunk frame reusing cached rChunk).
	twoChunkVal := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 35000*64), big.NewInt(0x123456789abcdef1))
	threeChunkVal := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(3), 70000*64), big.NewInt(0x7fedcba987654321))
	tailSmall := bigFibValue(94)

	for _, extra := range []frameExpect{
		{n: 500001, val: twoChunkVal},
		{n: 500002, val: threeChunkVal},
		{n: 94, val: tailSmall},
	} {
		expected = append(expected, extra)
		if err := fibc.WriteFIBCFrame(&stream, extra.n, extra.val); err != nil {
			t.Fatalf("WriteFIBCFrame(%d) err=%v", extra.n, err)
		}
	}
	rawStream := stream.Bytes()

	// 1. Validate with primes == nil (exercises updateTopWindowFromBytes without limb decode).
	var seenHeaders int
	framesNoPrimes, err := fibc.ValidateFIBCStreamWithHeaderCheck(nilContext(), bytes.NewReader(rawStream), nil, func(_ fibc.Header) error {
		seenHeaders++
		return nil
	})
	if err != nil {
		t.Fatalf("ValidateFIBCStreamWithHeaderCheck(nil primes) err=%v", err)
	}
	if len(framesNoPrimes) != len(expected) || seenHeaders != len(expected) {
		t.Fatalf("got %d frames / %d headers, want %d", len(framesNoPrimes), seenHeaders, len(expected))
	}
	for i, exp := range expected {
		got := framesNoPrimes[i]
		if got.N != exp.n || got.Bitlen != uint64(exp.val.BitLen()) || len(got.Residues) != 0 {
			t.Fatalf("frame %d mismatch: got=%+v want n=%d bitlen=%d", i, got, exp.n, exp.val.BitLen())
		}
		wantTop := bigIntTopLimbs(exp.val, 8)
		if len(got.TopLimbs) != len(wantTop) {
			t.Fatalf("frame %d TopLimbs len=%d, want %d", i, len(got.TopLimbs), len(wantTop))
		}
		for j := range wantTop {
			if got.TopLimbs[j] != wantTop[j] {
				t.Fatalf("frame %d TopLimbs[%d]=%#x, want %#x", i, j, got.TopLimbs[j], wantTop[j])
			}
		}
	}

	// 2. Validate with diverse primes: m<=1, power-of-two m=2 and m=1<<32 (rChunk == 0),
	//    standard primes, shift==0 primes, and math.MaxUint64.
	primes := []uint64{0, 1, 2, 1 << 32, 1_000_000_007, (1 << 61) - 1, 18_446_744_069_414_584_321, math.MaxUint64}
	framesPrimes, errP := fibc.ValidateFIBCStreamWithHeaderCheck(ctx, bytes.NewReader(rawStream), primes, nil)
	if errP != nil {
		t.Fatalf("ValidateFIBCStreamWithHeaderCheck(primes) err=%v", errP)
	}
	if len(framesPrimes) != len(expected) {
		t.Fatalf("framesPrimes len=%d, want %d", len(framesPrimes), len(expected))
	}
	for i, exp := range expected {
		for j, p := range primes {
			want := bigIntModUint64(exp.val, p)
			if got := framesPrimes[i].Residues[j]; got != want {
				t.Fatalf("frame %d (n=%d) residue mod %d = %d, want %d", i, exp.n, p, got, want)
			}
		}
	}

	// 3. onHeader callback abort on 2nd frame.
	abortErr := errors.New("abort on frame 2")
	callCount := 0
	if _, abErr := fibc.ValidateFIBCStreamWithHeaderCheck(ctx, bytes.NewReader(rawStream), nil, func(_ fibc.Header) error {
		callCount++
		if callCount == 2 {
			return abortErr
		}
		return nil
	}); !errors.Is(abErr, abortErr) {
		t.Errorf("onHeader abort err=%v, want %v", abErr, abortErr)
	}

	// 4. Context canceled mid-multi-chunk frame.
	cCtx, cCancel := context.WithCancel(ctx)
	twoChunkFrame := mustEncodeFIBC(t, 500001, twoChunkVal)
	midCancelR := &cancelAfterNReadsReader{r: bytes.NewReader(twoChunkFrame), limit: 2, cancel: cCancel}
	if _, cErr := fibc.ValidateFIBCFrame(cCtx, midCancelR, primes, nil); !errors.Is(cErr, context.Canceled) {
		t.Errorf("mid-chunk cancel err=%v, want context.Canceled", cErr)
	}
	// Already canceled ValidateFIBCFrame / ValidateFIBCStream.
	if _, cErr := fibc.ValidateFIBCFrame(cCtx, bytes.NewReader(twoChunkFrame), nil, nil); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled ValidateFIBCFrame err=%v", cErr)
	}
	if _, cErr := fibc.ValidateFIBCStream(cCtx, bytes.NewReader(twoChunkFrame), nil); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled ValidateFIBCStream err=%v", cErr)
	}
}

func TestNilReaderWriterRejected(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	if err := fibc.WriteFIBCFrame(nil, 0, big.NewInt(0)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteFIBCFrame(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBCFrame(ctx, nil, nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBCFrame(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBCStream(ctx, nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBCStream(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBCStreamWithHeaderCheck(ctx, nil, nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBCStreamWithHeaderCheck(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBS(ctx, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBS(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBM(ctx, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ValidateFIBM(nil) err=%v, want ErrInvalidFormat", err)
	}
	if _, _, err := fibc.ReadTopWindow(nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow(nil) err=%v, want ErrInvalidFormat", err)
	}
}

func TestReadTopWindowAndAssertEOFEdgeCases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f0 := mustEncodeFIBC(t, 0, big.NewInt(0))
	f94 := mustEncodeFIBC(t, 94, bigFibValue(94))
	f1000 := mustEncodeFIBC(t, 1000, bigFibValue(1000))

	// Valid F(0) and large > 8 limbs frame.
	if hdr0, top0, err := fibc.ReadTopWindow(bytes.NewReader(f0)); err != nil || hdr0.Limbs != 0 || top0 != nil {
		t.Fatalf("ReadTopWindow(F(0)) got (%+v, %v, %v)", hdr0, top0, err)
	}
	if hdr1k, top1k, err := fibc.ReadTopWindow(bytes.NewReader(f1000)); err != nil || hdr1k.N != 1000 || len(top1k) != 8 {
		t.Fatalf("ReadTopWindow(F(1000)) got (%+v, len=%d, %v)", hdr1k, len(top1k), err)
	}

	// C18: mock io.ReadSeeker returning wrong seek offset -> ErrReadIO.
	wrongZero := int64(4)
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, wrongStartOff: &wrongZero}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow wrong start seek offset got %v, want ErrReadIO", err)
	}
	wrongData := int64(999)
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, wrongDataOff: &wrongData}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow wrong data seek offset got %v, want ErrReadIO", err)
	}

	// Seek errors on SeekStart(0), SeekEnd(0), SeekStart(offset), and read error on limb payload.
	seekFail := errors.New("seek failed")
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, seekErrAt: 1, seekErr: seekFail}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow seek1 fail got %v, want ErrReadIO", err)
	}
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, seekEndErr: seekFail}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow SeekEnd fail got %v, want ErrReadIO", err)
	}
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, seekErrAt: 2, seekErr: seekFail}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow seek2 fail got %v, want ErrReadIO", err)
	}
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, readErrAtData: errors.New("read limb err")}); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow limb read fail got %v, want ErrReadIO", err)
	}
	negSize := int64(-1)
	if _, _, err := fibc.ReadTopWindow(&customSeeker{data: f94, seekEndSize: &negSize}); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow negative totalSize got %v, want ErrInvalidFormat", err)
	}

	// Short header, truncated frame, multi-frame, and zero top limb rejected.
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader([]byte{1, 2, 3})); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow short header got %v", err)
	}
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(f94[:len(f94)-1])); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow truncated got %v", err)
	}
	multiFrame := append(append([]byte(nil), f0...), f94...)
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(multiFrame)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow multi-frame got %v, want ErrInvalidFormat", err)
	}
	zeroTop := append([]byte(nil), f94...)
	for i := len(zeroTop) - 8; i < len(zeroTop); i++ {
		zeroTop[i] = 0
	}
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(zeroTop)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow zero top limb got %v", err)
	}

	// assertEOF edge cases via ValidateFIBCFrame on F(0).
	if _, err := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f0), &zeroThenEOFReader{}), nil, nil); err != nil {
		t.Errorf("assertEOF zero-then-EOF err=%v, want nil", err)
	}
	if _, err := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f0), &zeroThenByteReader{}), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("assertEOF zero-then-byte err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f0), &alwaysZeroReader{}), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("assertEOF alwaysZero err=%v, want ErrInvalidFormat", err)
	}
	if _, err := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f0), &zeroThenErrReader{err: errors.New("eof2 io")}), nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("assertEOF zero-then-err got %v, want ErrReadIO", err)
	}
}

func TestFIBSValidationAndEdgeCases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 1. Valid P=7 (0..7) and P=34 (u128, exact 10^33).
	fibsP7 := makeTestFIBS(t, 7, 0, 0, []uint64{0x80}, [][2]uint64{
		{0, 0}, {1_000_000, 0}, {1_000_000, 0}, {2_000_000, 0}, {3_000_000, 0},
		{5_000_000, 0}, {8_000_000, 0}, {1_300_000, 0},
	})
	sum7, err := fibc.ValidateFIBS(nilContext(), bytes.NewReader(fibsP7))
	if err != nil {
		t.Fatalf("ValidateFIBS P=7 err=%v", err)
	}
	if sum7.Count != 8 || sum7.Header.Precision != 7 || sum7.Header.MantissaBytes != 8 || !sum7.SHA256FooterOK {
		t.Fatalf("unexpected FIBS P=7 summary: %+v", sum7)
	}

	ten33 := new(big.Int).Exp(big.NewInt(10), big.NewInt(33), nil)
	limbs33 := bigIntTopLimbs(ten33, 2)
	q33 := [2]uint64{limbs33[0], limbs33[1]}
	fibsP34 := makeTestFIBS(t, 34, 0, 0, []uint64{0}, [][2]uint64{{0, 0}, q33, q33})
	sum34, err34 := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsP34))
	if err34 != nil || sum34.Header.MantissaBytes != 16 || sum34.Count != 3 || !sum34.SHA256FooterOK {
		t.Fatalf("ValidateFIBS P=34 err=%v sum=%+v", err34, sum34)
	}

	// Canonical FIBS rollover vectors around n = 86,974,243,384 (P=7).
	roll3 := makeTestFIBS(t, 7, 86_974_243_383, 18176541886, []uint64{0x2}, [][2]uint64{
		{6_180_340, 0}, {1_000_000, 0}, {1_618_034, 0},
	})
	if _, rErr := fibc.ValidateFIBS(ctx, bytes.NewReader(roll3)); rErr != nil {
		t.Fatalf("rollover [383..385] err=%v", rErr)
	}
	roll2 := makeTestFIBS(t, 7, 86_974_243_384, 18176541887, []uint64{0x0}, [][2]uint64{
		{1_000_000, 0}, {1_618_034, 0},
	})
	if _, rErr := fibc.ValidateFIBS(ctx, bytes.NewReader(roll2)); rErr != nil {
		t.Fatalf("rollover [384..385] err=%v", rErr)
	}

	// 2. C5: start in {0..6} must have start_exp10 == 0; start_exp10 >= 1<<40 checked first.
	for start := uint64(0); start <= 6; start++ {
		q0 := [2]uint64{1_000_000, 0}
		if start == 0 {
			q0 = [2]uint64{0, 0}
		}
		badStartExp := makeTestFIBS(t, 7, start, 1, []uint64{0}, [][2]uint64{q0})
		if _, sErr := fibc.ValidateFIBS(ctx, bytes.NewReader(badStartExp)); !errors.Is(sErr, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS start=%d start_exp10=1 err=%v, want ErrInvalidFormat", start, sErr)
		}
	}
	fibsBigExp := makeTestFIBS(t, 7, 1, uint64(1)<<40, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, bigErr := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsBigExp)); !errors.Is(bigErr, fibc.ErrInvalidFormat) || !strings.Contains(bigErr.Error(), "exceeds sci-stream bound") {
		t.Errorf("FIBS start=1 start_exp10=1<<40 got err=%v, want bound error first", bigErr)
	}
	fibsStart7Zero := makeTestFIBS(t, 7, 7, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, zErr := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsStart7Zero)); !errors.Is(zErr, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS start=7 start_exp10=0 err=%v, want ErrInvalidFormat", zErr)
	}

	// 3. C6: cumulative start_exp10 + sum(popcount(mask)) >= 1<<40 rejected (single & multi-block).
	const maxExp = uint64(1) << 40
	cumOverflow1 := makeTestFIBS(t, 7, 10, maxExp-1, []uint64{0x2}, [][2]uint64{{1_000_000, 0}, {1_000_000, 0}})
	if _, cErr := fibc.ValidateFIBS(ctx, bytes.NewReader(cumOverflow1)); !errors.Is(cErr, fibc.ErrInvalidFormat) || !strings.Contains(cErr.Error(), "cumulative exp10") {
		t.Errorf("FIBS cumulative exp10 overflow (1 block) got %v", cErr)
	}
	cumExactMaxMinus1 := makeTestFIBS(t, 7, 10, maxExp-2, []uint64{0x2}, [][2]uint64{{1_000_000, 0}, {1_000_000, 0}})
	if _, okErr := fibc.ValidateFIBS(ctx, bytes.NewReader(cumExactMaxMinus1)); okErr != nil {
		t.Errorf("FIBS cumulative exp10 == (1<<40)-1 should pass, got %v", okErr)
	}
	twoBlockMants := make([][2]uint64, 65)
	for i := range twoBlockMants {
		twoBlockMants[i] = [2]uint64{1_000_000, 0}
	}
	cumOverflow2 := makeTestFIBS(t, 7, 10, maxExp-2, []uint64{0x2, 0x1}, twoBlockMants)
	if _, cErr2 := fibc.ValidateFIBS(ctx, bytes.NewReader(cumOverflow2)); !errors.Is(cErr2, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS cumulative exp10 overflow (block 2) got %v", cErr2)
	}

	// 4. C11: multi-batch (> 128 blocks = > 8192 terms) in both P=7 (u64) and P=34 (u128).
	const multiBatchTerms = 129*64 + 1 // 8257 terms across 2 batches (128 blocks + 2 blocks)
	masksMulti := make([]uint64, (multiBatchTerms+63)/64)
	masksMulti[0] = 0x80
	masksMulti[128] = 0x01
	mantsU64 := make([][2]uint64, multiBatchTerms)
	mantsU128 := make([][2]uint64, multiBatchTerms)
	for i := 1; i < multiBatchTerms; i++ {
		mantsU64[i] = [2]uint64{1_000_000, 0}
		mantsU128[i] = q33
	}
	rawU64Batch := makeTestFIBS(t, 7, 0, 0, masksMulti, mantsU64)
	if sB7, bErr := fibc.ValidateFIBS(ctx, bytes.NewReader(rawU64Batch)); bErr != nil || sB7.Count != multiBatchTerms {
		t.Fatalf("multi-batch FIBS P=7 got (%+v, %v)", sB7, bErr)
	}
	rawU128Batch := makeTestFIBS(t, 34, 0, 0, masksMulti, mantsU128)
	if sB34, bErr := fibc.ValidateFIBS(ctx, bytes.NewReader(rawU128Batch)); bErr != nil || sB34.Count != multiBatchTerms {
		t.Fatalf("multi-batch FIBS P=34 got (%+v, %v)", sB34, bErr)
	}
	// Mid-batch cancellation.
	cCtx, cCancel := context.WithCancel(ctx)
	if _, mcErr := fibc.ValidateFIBS(cCtx, &cancelAfterNReadsReader{r: bytes.NewReader(rawU64Batch), limit: 2, cancel: cCancel}); !errors.Is(mcErr, context.Canceled) {
		t.Errorf("mid-batch FIBS cancel got %v, want context.Canceled", mcErr)
	}
	if _, cErr := fibc.ValidateFIBS(cCtx, bytes.NewReader(rawU64Batch)); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled ValidateFIBS got %v, want context.Canceled", cErr)
	}

	// 5. Header, mantissa, mask, overflow, truncation, trailing, and footer rejections.
	for _, off := range []int{0, 4, 6, 7, 24, 25, len(fibsP7) - 1} {
		corrupt := append([]byte(nil), fibsP7...)
		corrupt[off] ^= 0x01
		if _, cErr := fibc.ValidateFIBS(ctx, bytes.NewReader(corrupt)); !errors.Is(cErr, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS corrupt byte %d err=%v, want ErrInvalidFormat", off, cErr)
		}
	}
	for _, modHdr := range []struct {
		off int
		val byte
	}{
		{6, 0},
		{6, 35},
		{7, 0x00},
		{7, 0x08},
		{24, 16},
		{25, 32},
	} {
		h := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
		h[modHdr.off] = modHdr.val
		if _, hErr := fibc.ValidateFIBS(ctx, bytes.NewReader(h)); !errors.Is(hErr, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS header[%d]=%d got %v, want ErrInvalidFormat", modHdr.off, modHdr.val, hErr)
		}
	}
	badU128Flag := makeTestFIBS(t, 19, 1, 0, []uint64{0}, [][2]uint64{q33})
	badU128Flag[7] &^= 0x01
	if _, fErr := fibc.ValidateFIBS(ctx, bytes.NewReader(badU128Flag)); !errors.Is(fErr, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS P=19 missing u128 flag err=%v", fErr)
	}

	// Range errors & uint64 size overflows (Mul64 hi != 0 and Add64 carry != 0).
	for _, rng := range []struct {
		name  string
		prec  uint8
		start uint64
		end   uint64
	}{
		{"start>end", 7, 100, 5},
		{"wraparound", 7, 0, math.MaxUint64},
		{"mulOverflow", 34, 0, math.MaxUint64 / 8},
		{"addOverflow", 7, 0, math.MaxUint64/8 - 1},
	} {
		h := makeTestFIBS(t, rng.prec, 1, 0, []uint64{0}, [][2]uint64{q33})
		if rng.prec <= 18 {
			h = makeTestFIBS(t, rng.prec, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
		}
		binary.LittleEndian.PutUint64(h[8:16], rng.start)
		binary.LittleEndian.PutUint64(h[16:24], rng.end)
		if rng.start >= 7 {
			h[26] = 1
		}
		if _, rErr := fibc.ValidateFIBS(ctx, bytes.NewReader(h)); !errors.Is(rErr, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS range %s err=%v, want ErrInvalidFormat", rng.name, rErr)
		}
	}

	// Mantissa bounds (u64 and u128, k==0 and k>0), mask errors, truncation, trailing bytes.
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 7, 0, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u64 q_0 != 0 err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{999_999, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u64 q < lowBound err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{10_000_000, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u64 q > highBound err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 34, 0, 0, []uint64{0}, [][2]uint64{{0, 1}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u128 q_0 != 0 err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 34, 1, 0, []uint64{0}, [][2]uint64{{1, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u128 q < lowBound err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 34, 1, 0, []uint64{0}, [][2]uint64{{math.MaxUint64, math.MaxUint64}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS u128 q > highBound err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 7, 0, 0, []uint64{0x01}, [][2]uint64{{0, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS block0 bit0 != 0 err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(makeTestFIBS(t, 7, 0, 0, []uint64{0x04}, [][2]uint64{{0, 0}}))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS trailing mask bits err=%v", e)
	}
	fibsGood := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsGood[:34])); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS truncated block err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsGood[:len(fibsGood)-4])); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS truncated footer err=%v", e)
	}
	if _, e := fibc.ValidateFIBS(ctx, bytes.NewReader(append(append([]byte(nil), fibsGood...), 0x00))); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS trailing byte err=%v", e)
	}
}

func TestFIBMValidationAndEdgeCases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 1. C10: Multi-chunk (> 8192 words) validation across all 4 check kinds.
	const nWords = 10000
	pow2Res := make([]uint64, nWords)
	u32FullRes := make([]uint64, nWords)
	crtRes := make([]uint64, nWords)
	u32ModRes := make([]uint64, nWords)
	u64ModRes := make([]uint64, nWords)
	for i := range nWords {
		pow2Res[i] = math.MaxUint64 - uint64(i)
		u32FullRes[i] = math.MaxUint32 - uint64(i)
		crtRes[i] = ((fibc.ModVal1e9p7 - 1 - uint64(i%7)) << 32) | (fibc.ModValCRTSecond - 1 - uint64(i%5))
		u32ModRes[i] = uint64(i) % fibc.ModVal1e9p7
		u64ModRes[i] = uint64(i) % fibc.ModValMers61
	}

	validCases := []struct {
		name      string
		id        uint8
		wordBytes uint8
		modVal    uint64
		residues  []uint64
	}{
		{"ModIDPow2_64_MultiChunk", fibc.ModIDPow2_64, 8, 0, pow2Res},
		{"ModIDCustom_Pow2_32_MultiChunk", fibc.ModIDCustom, 4, uint64(1) << 32, u32FullRes},
		{"ModIDCRT2x32_MultiChunk", fibc.ModIDCRT2x32, 8, fibc.ModValCRT2x32, crtRes},
		{"ModID1e9p7_U32_MultiChunk", fibc.ModID1e9p7, 4, fibc.ModVal1e9p7, u32ModRes},
		{"ModIDMers61_U64_MultiChunk", fibc.ModIDMers61, 8, fibc.ModValMers61, u64ModRes},
		{"ModIDCustom_Small_U32", fibc.ModIDCustom, 4, 97, []uint64{0, 1, 96}},
		{"ModIDCustom_Big_U64", fibc.ModIDCustom, 8, (uint64(1) << 40) + 7, u64ModRes},
	}

	for _, tc := range validCases {
		raw := makeTestFIBM(t, tc.id, tc.wordBytes, 0, uint64(len(tc.residues)-1), tc.modVal, tc.residues)
		sum, err := fibc.ValidateFIBM(nilContext(), bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s err=%v", tc.name, err)
		}
		if sum.Count != uint64(len(tc.residues)) || sum.Header.ModulusID != tc.id || sum.Header.WordBytes != tc.wordBytes || !sum.SHA256FooterOK {
			t.Fatalf("%s unexpected summary: %+v", tc.name, sum)
		}
	}

	// Out-of-bounds residue in chunk 2 for CRT2x32, U32, and U64.
	badCRTLo := append([]uint64(nil), crtRes...)
	badCRTLo[9000] = fibc.ModValCRTSecond
	if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, fibc.ModIDCRT2x32, 8, 0, nWords-1, fibc.ModValCRT2x32, badCRTLo))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM crt2x32 lo >= 998244353 in chunk 2 err=%v", err)
	}
	badCRTHi := append([]uint64(nil), crtRes...)
	badCRTHi[9000] = (fibc.ModVal1e9p7 << 32) | 1
	if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, fibc.ModIDCRT2x32, 8, 0, nWords-1, fibc.ModValCRT2x32, badCRTHi))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM crt2x32 hi >= 1e9+7 in chunk 2 err=%v", err)
	}
	badU32 := append([]uint64(nil), u32ModRes...)
	badU32[9000] = fibc.ModVal1e9p7
	if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, fibc.ModID1e9p7, 4, 0, nWords-1, fibc.ModVal1e9p7, badU32))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM u32 residue >= M in chunk 2 err=%v", err)
	}
	badU64 := append([]uint64(nil), u64ModRes...)
	badU64[9000] = fibc.ModValMers61
	if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, fibc.ModIDMers61, 8, 0, nWords-1, fibc.ModValMers61, badU64))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM u64 residue >= M in chunk 2 err=%v", err)
	}

	// Mid-chunk and pre-start cancellation.
	rawMulti := makeTestFIBM(t, fibc.ModIDPow2_64, 8, 0, nWords-1, 0, pow2Res)
	cCtx, cCancel := context.WithCancel(ctx)
	if _, cErr := fibc.ValidateFIBM(cCtx, &cancelAfterNReadsReader{r: bytes.NewReader(rawMulti), limit: 2, cancel: cCancel}); !errors.Is(cErr, context.Canceled) {
		t.Errorf("mid-chunk FIBM cancel got %v, want context.Canceled", cErr)
	}
	if _, cErr := fibc.ValidateFIBM(cCtx, bytes.NewReader(rawMulti)); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled ValidateFIBM got %v, want context.Canceled", cErr)
	}

	// Header bijection, unknown ID, magic/version, range/overflow, truncation, trailing, footer mismatch.
	invalidHeaders := []struct {
		name      string
		id        uint8
		wordBytes uint8
		start     uint64
		end       uint64
		modVal    uint64
	}{
		{"id1_modValNonZero", fibc.ModIDPow2_64, 8, 0, 0, 1},
		{"id1_wordBytes4", fibc.ModIDPow2_64, 4, 0, 0, 0},
		{"id2_wordBytes8", fibc.ModID1e9p7, 8, 0, 0, fibc.ModVal1e9p7},
		{"id2_badModVal", fibc.ModID1e9p7, 4, 0, 0, 99},
		{"id3_wordBytes4", fibc.ModIDMers61, 4, 0, 0, fibc.ModValMers61},
		{"id4_badModVal", fibc.ModIDCRT2x32, 8, 0, 0, 123},
		{"id0_modVal1", fibc.ModIDCustom, 4, 0, 0, 1},
		{"id0_small_wordBytes8", fibc.ModIDCustom, 8, 0, 0, 97},
		{"id0_2p32_wordBytes8", fibc.ModIDCustom, 8, 0, 0, uint64(1) << 32},
		{"id0_gt2p32_wordBytes4", fibc.ModIDCustom, 4, 0, 0, (uint64(1) << 32) + 1},
		{"unknownID", 9, 8, 0, 0, 0},
		{"startGtEnd", fibc.ModID1e9p7, 4, 5, 1, fibc.ModVal1e9p7},
	}
	for _, tc := range invalidHeaders {
		raw := makeTestFIBM(t, tc.id, tc.wordBytes, tc.start, tc.end, tc.modVal, []uint64{0})
		if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(raw)); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("FIBM %s got %v, want ErrInvalidFormat", tc.name, err)
		}
	}

	// Range wraparound, Mul64 overflow, Add64 overflow, bad magic, bad version, truncated, trailing, bad footer.
	fibmBase := makeTestFIBM(t, fibc.ModIDPow2_64, 8, 0, 0, 0, []uint64{0})
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"badMagic", func(b []byte) []byte { b[0] ^= 0x01; return b }},
		{"badVersion", func(b []byte) []byte { b[4] ^= 0x01; return b }},
		{"wraparound", func(b []byte) []byte { binary.LittleEndian.PutUint64(b[16:24], math.MaxUint64); return b }},
		{"mulOverflow", func(b []byte) []byte { binary.LittleEndian.PutUint64(b[16:24], math.MaxUint64/4); return b }},
		{"addOverflow", func(b []byte) []byte { binary.LittleEndian.PutUint64(b[16:24], math.MaxUint64/8-1); return b }},
		{"truncResidue", func(b []byte) []byte { return b[:33] }},
		{"truncFooter", func(b []byte) []byte { return b[:len(b)-4] }},
		{"trailingByte", func(b []byte) []byte { return append(b, 0x00) }},
		{"badFooter", func(b []byte) []byte { b[len(b)-1] ^= 0xFF; return b }},
	} {
		mut := tc.mutate(append([]byte(nil), fibmBase...))
		if _, err := fibc.ValidateFIBM(ctx, bytes.NewReader(mut)); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("FIBM %s got %v, want ErrInvalidFormat", tc.name, err)
		}
	}
}
