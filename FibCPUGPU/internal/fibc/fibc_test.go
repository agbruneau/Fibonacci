package fibc_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

func bigFibValue(n int) *big.Int {
	a, b := big.NewInt(0), big.NewInt(1)
	for i := 0; i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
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
	for i := 0; i < 6; i++ {
		hdr[26+i] = byte(startExp10 >> (8 * i))
	}
	buf.Write(hdr[:])

	numBlocks := int((count + 63) / 64)
	for bIdx := 0; bIdx < numBlocks; bIdx++ {
		var mask uint64
		if bIdx < len(deltaMasks) {
			mask = deltaMasks[bIdx]
		}
		var mb [8]byte
		binary.LittleEndian.PutUint64(mb[:], mask)
		buf.Write(mb[:])
		loIdx := bIdx * 64
		hiIdx := loIdx + 64
		if hiIdx > len(mantissas) {
			hiIdx = len(mantissas)
		}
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

func TestFIBCFIBSFIBMValidationAndCorruption(t *testing.T) {
	t.Parallel()

	// 1. FIBC roundtrip & corruption checks on n in {0, 1, 93, 94}.
	primes := []uint64{1000000007, 2305843009213693951}
	for _, n := range []uint64{0, 1, 93, 94} {
		val := bigFibValue(int(n))
		var frame bytes.Buffer
		if err := fibc.WriteFIBCFrame(&frame, n, val); err != nil {
			t.Fatalf("WriteFIBCFrame(%d) err=%v", n, err)
		}
		raw := frame.Bytes()
		sum, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(raw), primes, nil)
		if err != nil {
			t.Fatalf("ValidateFIBCFrame(%d) err=%v", n, err)
		}
		if sum.N != n || sum.Bitlen != uint64(val.BitLen()) {
			t.Errorf("summary mismatch for n=%d: %+v", n, sum)
		}
		sci, sErr := fibc.FormatScientificFromTopLimbs(sum.Bitlen, sum.TopLimbs, 7)
		if sErr != nil {
			t.Fatalf("FormatScientificFromTopLimbs(%d) err=%v", n, sErr)
		}
		if n == 0 && sci != "0" {
			t.Errorf("F(0) sci=%q, want 0", sci)
		}
		if n == 93 && sci != "1.220016e+19" {
			t.Errorf("F(93) sci=%q, want 1.220016e+19", sci)
		}
		if n == 94 && sci != "1.974027e+19" {
			t.Errorf("F(94) sci=%q, want 1.974027e+19", sci)
		}

		// Corrupt every 1-byte header position, truncate, and append trailing byte.
		badMagic := append([]byte(nil), raw...)
		badMagic[0] ^= 0x01
		if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(badMagic), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d bad magic err=%v", n, err)
		}
		badVer := append([]byte(nil), raw...)
		badVer[4] ^= 0x01
		if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(badVer), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d bad version err=%v", n, err)
		}
		trunc := raw[:len(raw)-1]
		if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(trunc), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d truncated err=%v", n, err)
		}
		trail := append(append([]byte(nil), raw...), 0x00)
		if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(trail), primes, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("n=%d trailing err=%v", n, err)
		}
	}

	// Corrupt top limb zero and non-minimal bitlen padding on F(94).
	var f94 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f94, 94, bigFibValue(94))
	raw94 := f94.Bytes()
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

	// Multi-frame stream validation.
	var f0 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f0, 0, bigFibValue(0))
	var multi bytes.Buffer
	multi.Write(f0.Bytes())
	multi.Write(raw94)
	frames, err := fibc.ValidateFIBCStream(context.Background(), bytes.NewReader(multi.Bytes()), primes)
	if err != nil || len(frames) != 2 {
		t.Fatalf("ValidateFIBCStream got len=%d err=%v", len(frames), err)
	}
	if _, emptyErr := fibc.ValidateFIBCStream(context.Background(), bytes.NewReader(nil), primes); !errors.Is(emptyErr, fibc.ErrInvalidFormat) {
		t.Errorf("empty FIBC stream err=%v", emptyErr)
	}

	// 2. FIBS v1 tests: P=7 (0..10), P=34 (u128, partial block), and rollover n=86974243384.
	fibsP7 := makeTestFIBS(t, 7, 0, 0, []uint64{0x80}, [][2]uint64{
		{0, 0}, {1000000, 0}, {1000000, 0}, {2000000, 0}, {3000000, 0},
		{5000000, 0}, {8000000, 0}, {1300000, 0},
	})
	sum7, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(fibsP7))
	if err != nil {
		t.Fatalf("ValidateFIBS P=7 err=%v", err)
	}
	if sum7.Count != 8 || sum7.Header.Precision != 7 || sum7.Header.MantissaBytes != 8 || !sum7.SHA256FooterOK {
		t.Fatalf("unexpected FIBS P=7 summary: %+v", sum7)
	}

	// P=34 u128 partial block: start=1..2 -> 10^33 = 0x314dc6448d9338c1_5b0a000000000000? Let's compute exact 10^33.
	ten33 := new(big.Int).Exp(big.NewInt(10), big.NewInt(33), nil)
	lo33 := ten33.Uint64()
	hi33 := new(big.Int).Rsh(ten33, 64).Uint64()
	fibsP34 := makeTestFIBS(t, 34, 1, 0, []uint64{0}, [][2]uint64{{lo33, hi33}, {lo33, hi33}})
	sum34, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(fibsP34))
	if err != nil || sum34.Header.MantissaBytes != 16 || sum34.Count != 2 {
		t.Fatalf("ValidateFIBS P=34 err=%v sum=%+v", err, sum34)
	}

	// Rollover vector n = 86,974,243,384 (P=7) from PRD §4.1.
	roll3 := makeTestFIBS(t, 7, 86_974_243_383, 18176541886, []uint64{0x2}, [][2]uint64{
		{6180340, 0}, {1000000, 0}, {1618034, 0},
	})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(roll3)); err != nil {
		t.Fatalf("rollover [383..385] failed: %v", err)
	}
	roll2 := makeTestFIBS(t, 7, 86_974_243_384, 18176541887, []uint64{0x0}, [][2]uint64{
		{1000000, 0}, {1618034, 0},
	})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(roll2)); err != nil {
		t.Fatalf("rollover [384..385] failed: %v", err)
	}

	// FIBS invalid cases: out-of-range q_k, wraparound start=0 end=MaxUint64, corrupt SHA-256/flags/magic/trailing bits.
	badQk := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{999999, 0}})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badQk)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS q_k < 10^(P-1) err=%v", err)
	}
	badWrap := append([]byte(nil), fibsP7...)
	binary.LittleEndian.PutUint64(badWrap[8:16], 0)
	binary.LittleEndian.PutUint64(badWrap[16:24], math.MaxUint64)
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badWrap)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS wraparound err=%v", err)
	}
	for _, off := range []int{0, 4, 6, 7, 24, 25, len(fibsP7) - 1} {
		corrupt := append([]byte(nil), fibsP7...)
		corrupt[off] ^= 0x01
		if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(corrupt)); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS corrupt offset %d err=%v, want ErrInvalidFormat", off, err)
		}
	}

	// 3. FIBM v1 tests: ids 0..4, word_bytes bijection, residue range, wraparound, corruption.
	fibm2 := makeTestFIBM(t, 2, 4, 0, 2, 1000000007, []uint64{0, 1, 1})
	if s2, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(fibm2)); err != nil || s2.Header.WordBytes != 4 {
		t.Fatalf("FIBM id=2 err=%v sum=%+v", err, s2)
	}
	fibm4 := makeTestFIBM(t, 4, 8, 0, 1, 0x3b9aca073b800001, []uint64{0, (1 << 32) | 1})
	if s4, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(fibm4)); err != nil || s4.Header.ModulusID != 4 {
		t.Fatalf("FIBM id=4 err=%v sum=%+v", err, s4)
	}
	fibm0Small := makeTestFIBM(t, 0, 4, 0, 1, 97, []uint64{0, 1})
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(fibm0Small)); err != nil {
		t.Fatalf("FIBM id=0 small err=%v", err)
	}
	badWord := makeTestFIBM(t, 2, 8, 0, 1, 1000000007, []uint64{0, 1})
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(badWord)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM bad word_bytes err=%v", err)
	}
	badRes := makeTestFIBM(t, 2, 4, 0, 1, 1000000007, []uint64{0, 1000000007})
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(badRes)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM residue >= M err=%v", err)
	}
	badCRT := makeTestFIBM(t, 4, 8, 0, 0, 0x3b9aca073b800001, []uint64{998244353})
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(badCRT)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM crt2x32 invalid half err=%v", err)
	}
}

func TestZstdRoundtripWithWSLOrNative(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "fib94.fibc.zst")
	var f94 bytes.Buffer
	if err := fibc.WriteFIBCFrame(&f94, 94, bigFibValue(94)); err != nil {
		t.Fatalf("WriteFIBCFrame err=%v", err)
	}

	ctx := context.Background()
	fOut, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	zw, err := fibc.NewZstdWriter(ctx, fOut)
	if err != nil {
		_ = fOut.Close()
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	if _, wErr := zw.Write(f94.Bytes()); wErr != nil {
		t.Fatalf("zw.Write err=%v", wErr)
	}
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close err=%v", cErr)
	}
	if cErr := fOut.Close(); cErr != nil {
		t.Fatalf("fOut.Close err=%v", cErr)
	}

	rawZst, rErr := os.ReadFile(outPath)
	if rErr != nil {
		t.Fatalf("ReadFile zst: %v", rErr)
	}
	if !fibc.HasZstdMagic(rawZst) {
		t.Fatalf("compressed file lacks RFC 8878 zstd magic: %x", rawZst[:min(4, len(rawZst))])
	}

	zr, oErr := fibc.OpenZstdReader(ctx, bytes.NewReader(rawZst))
	if oErr != nil {
		t.Fatalf("OpenZstdReader err=%v", oErr)
	}
	sum, isZst, aErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(rawZst), []uint64{1000000007}, nil)
	_ = zr.Close()
	if aErr != nil {
		t.Fatalf("AnalyzeAutoWithHeaderCheck err=%v", aErr)
	}
	if !isZst || sum.N != 94 || sum.Bitlen != 65 {
		t.Fatalf("AnalyzeAuto unexpected result: isZst=%v sum=%+v", isZst, sum)
	}
	if _, err := fibc.FormatScientificFromTopLimbs(sum.Bitlen, sum.TopLimbs, 35); !errors.Is(err, fibc.ErrInvalidPrecision) {
		t.Errorf("precision 35 err=%v", err)
	}
	if sci, err := fibc.FormatScientificFromTopLimbs(694241914, []uint64{0x90d9b8f3968e2918, 0xc36537b2d1b2c0a1, 0x26}, 7); err == nil && !strings.HasPrefix(sci, "7.") {
		t.Logf("sci synthetic 1B approx=%s", sci)
	}

	// Multi-frame zstd validation via ValidateFIBCStreamAuto + canceled context.
	var f0Buf, f94Buf, multiRaw bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f0Buf, 0, bigFibValue(0))
	_ = fibc.WriteFIBCFrame(&f94Buf, 94, bigFibValue(94))
	multiRaw.Write(f0Buf.Bytes())
	multiRaw.Write(f94Buf.Bytes())
	var multiZst bytes.Buffer
	zw2, zErr := fibc.NewZstdWriter(ctx, &multiZst)
	if zErr != nil {
		t.Fatalf("NewZstdWriter multi err=%v", zErr)
	}
	_, _ = zw2.Write(multiRaw.Bytes())
	if cErr := zw2.Close(); cErr != nil {
		t.Fatalf("zw2.Close err=%v", cErr)
	}
	frames, wasZst, sErr := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(multiZst.Bytes()), []uint64{1000000007, 2305843009213693951}, nil)
	if sErr != nil || !wasZst || len(frames) != 2 {
		t.Fatalf("ValidateFIBCStreamAuto multi got len=%d wasZst=%v err=%v", len(frames), wasZst, sErr)
	}

	// Corrupt zst stream returns ErrInvalidFormat cleanly.
	badZst := append([]byte(nil), multiZst.Bytes()...)
	badZst[len(badZst)-1] ^= 0xFF
	if _, _, bErr := fibc.ValidateFIBCStreamAuto(ctx, bytes.NewReader(badZst), nil, nil); !errors.Is(bErr, fibc.ErrInvalidFormat) {
		t.Errorf("corrupt zst expected ErrInvalidFormat, got %v", bErr)
	}
}

func TestScientificWindowAndSeeker(t *testing.T) {
	t.Parallel()

	// Exercise windowing (> 128 bits, <= 512 bits, > 512 bits, Seeker O(1), and rollover tiebreaks).
	for _, tc := range []struct {
		n    int
		prec int
	}{
		{10, 1},
		{94, 7},
		{200, 18},
		{400, 34},
		{1200, 7},
		{1200, 34},
		{2500, 15},
	} {
		val := bigFibValue(tc.n)
		var buf bytes.Buffer
		if err := fibc.WriteFIBCFrame(&buf, uint64(tc.n), val); err != nil {
			t.Fatalf("WriteFIBCFrame(%d) err=%v", tc.n, err)
		}
		hdr, sciSeeker, err := fibc.FormatSciFromSeeker(bytes.NewReader(buf.Bytes()), tc.prec)
		if err != nil {
			t.Fatalf("FormatSciFromSeeker(%d, P=%d) err=%v", tc.n, tc.prec, err)
		}
		if hdr.N != uint64(tc.n) || hdr.Bitlen != uint64(val.BitLen()) {
			t.Fatalf("header mismatch for n=%d: %+v", tc.n, hdr)
		}
		if tc.n == 1200 && tc.prec == 7 && sciSeeker == "" {
			t.Error("empty sciSeeker for n=1200")
		}
	}

	// Rollover boundary: 10^180 - 1 rounded at P=7 -> 1.000000e+180 (> 512 bits).
	ten180 := new(big.Int).Exp(big.NewInt(10), big.NewInt(180), nil)
	nearRoll := new(big.Int).Sub(ten180, big.NewInt(1))
	words := nearRoll.Bits()
	keep := min(len(words), 8)
	top := make([]uint64, keep)
	for i := 0; i < keep; i++ {
		top[i] = uint64(words[len(words)-keep+i])
	}
	sciRoll, rErr := fibc.FormatScientificFromTopLimbs(uint64(nearRoll.BitLen()), top, 7)
	if rErr != nil || sciRoll != "1.000000e+180" {
		t.Fatalf("rollover near 10^180 got (%q, %v), want 1.000000e+180", sciRoll, rErr)
	}

	// Exact <= 512-bit tiebreak: 2.5 * 10^40 = 250... exact half tie (even mantissa).
	halfExact := new(big.Int).Mul(big.NewInt(25), new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil))
	hWords := halfExact.Bits()
	hTop := make([]uint64, len(hWords))
	for i, w := range hWords {
		hTop[i] = uint64(w)
	}
	if _, hErr := fibc.FormatScientificFromTopLimbs(uint64(halfExact.BitLen()), hTop, 1); hErr != nil {
		t.Fatalf("exact small window tiebreak failed: %v", hErr)
	}

	if _, _, err := fibc.FormatSciFromSeeker(nil, 7); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("nil seeker err=%v", err)
	}
	if _, err := fibc.FormatScientificFromTopLimbs(1, nil, 7); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("empty window err=%v", err)
	}
	if _, err := fibc.FormatScientificFromTopLimbs(64, []uint64{1, 2}, 7); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("oversized window err=%v", err)
	}
	if _, _, err := fibc.FormatSciFromSeeker(bytes.NewReader(nil), 0); !errors.Is(err, fibc.ErrInvalidPrecision) {
		t.Errorf("invalid precision err=%v", err)
	}
	if err := fibc.WriteFIBCFrame(&bytes.Buffer{}, 1, big.NewInt(-1)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("negative big.Int err=%v", err)
	}
	if _, err := fibc.EncodeHeader(0, 1); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("invalid n=0 bitlen=1 header err=%v", err)
	}

	// Cover multi-block FIBS (>= 65 terms), FIBM id=0 custom > 2^32, and error branches.
	var bigMant [][2]uint64
	for i := 0; i < 66; i++ {
		if i == 0 {
			bigMant = append(bigMant, [2]uint64{0, 0})
		} else {
			bigMant = append(bigMant, [2]uint64{1_000_000, 0})
		}
	}
	fibsMultiBlk := makeTestFIBS(t, 7, 0, 0, []uint64{0, 0}, bigMant)
	if sumMB, mbErr := fibc.ValidateFIBS(context.Background(), bytes.NewReader(fibsMultiBlk)); mbErr != nil || sumMB.Count != 66 {
		t.Fatalf("multi-block FIBS err=%v sum=%+v", mbErr, sumMB)
	}
	fibsBadStartExp := makeTestFIBS(t, 7, 7, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, bseErr := fibc.ValidateFIBS(context.Background(), bytes.NewReader(fibsBadStartExp)); !errors.Is(bseErr, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS start>=7 startExp10=0 err=%v", bseErr)
	}
	fibmCustomBig := makeTestFIBM(t, 0, 8, 0, 1, (uint64(1)<<40)+7, []uint64{0, 1})
	if _, cbErr := fibc.ValidateFIBM(context.Background(), bytes.NewReader(fibmCustomBig)); cbErr != nil {
		t.Fatalf("FIBM custom > 2^32 err=%v", cbErr)
	}
	fibmBadID := makeTestFIBM(t, 9, 8, 0, 0, 0, []uint64{0})
	if _, bidErr := fibc.ValidateFIBM(context.Background(), bytes.NewReader(fibmBadID)); !errors.Is(bidErr, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM bad id err=%v", bidErr)
	}

	// Canceled contexts and zstd error paths.
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	if _, err := fibc.ValidateFIBS(cCtx, bytes.NewReader(nil)); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ValidateFIBS err=%v", err)
	}
	if _, err := fibc.ValidateFIBM(cCtx, bytes.NewReader(nil)); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ValidateFIBM err=%v", err)
	}
	if _, err := fibc.OpenZstdReader(cCtx, bytes.NewReader(nil)); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled OpenZstdReader err=%v", err)
	}
	if _, err := fibc.NewZstdWriter(cCtx, &bytes.Buffer{}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled NewZstdWriter err=%v", err)
	}
	if _, err := fibc.NewZstdWriter(context.Background(), nil); err == nil {
		t.Error("nil dst NewZstdWriter should error")
	}
	if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(context.Background(), nil, nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("nil reader AnalyzeAutoWithHeaderCheck err=%v", err)
	}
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

func TestEdgeCasesForFullCodecCoverage(t *testing.T) {
	t.Parallel()

	// Exercise FIBC with p >= 2^63 (shift == 0 in modReducer), >8 limbs (> 512b), and header callback abort.
	f1000 := bigFibValue(1000)
	var buf1k bytes.Buffer
	if err := fibc.WriteFIBCFrame(&buf1k, 1000, f1000); err != nil {
		t.Fatalf("WriteFIBCFrame(1000) err=%v", err)
	}
	sum1k, wasZst, aErr := fibc.AnalyzeAutoWithHeaderCheck(
		context.Background(),
		bytes.NewReader(buf1k.Bytes()),
		[]uint64{18446744069414584321, 1000000007},
		nil,
	)
	if aErr != nil || wasZst || sum1k.N != 1000 || len(sum1k.TopLimbs) != 8 {
		t.Fatalf("AnalyzeAuto F(1000) got (%+v, zst=%v, err=%v)", sum1k, wasZst, aErr)
	}
	abortErr := errors.New("abort header")
	if _, _, cbErr := fibc.AnalyzeAutoWithHeaderCheck(context.Background(), bytes.NewReader(buf1k.Bytes()), nil, func(fibc.Header) error {
		return abortErr
	}); !errors.Is(cbErr, abortErr) {
		t.Errorf("expected onHeader abort error, got %v", cbErr)
	}

	// AssertEOF (0, nil) then EOF on F(0) multi-reader.
	var f0 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f0, 0, big.NewInt(0))
	if _, err := fibc.ValidateFIBCFrame(context.Background(), io.MultiReader(bytes.NewReader(f0.Bytes()), &zeroThenEOFReader{}), nil, nil); err != nil {
		t.Errorf("ValidateFIBCFrame with zeroThenEOFReader err=%v", err)
	}

	// Verify header validation errors and ReadTopWindow mismatches.
	var badHdr [fibc.HeaderSize]byte
	copy(badHdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(badHdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(badHdr[8:16], 1)
	binary.LittleEndian.PutUint64(badHdr[16:24], 0)
	if _, err := fibc.ValidateHeader(badHdr); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("n=1 bitlen=0 ValidateHeader err=%v", err)
	}
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(buf1k.Bytes()[:buf1k.Len()-1])); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow truncated size mismatch err=%v", err)
	}

	// Cover formatSciU128 multi-word divMod (d.hi != 0) + 999... rollover to 1.0e+N at bitlen <= 128.
	f180 := bigFibValue(180)
	var b180 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&b180, 180, f180)
	if _, s180, sErr := fibc.FormatSciFromSeeker(bytes.NewReader(b180.Bytes()), 1); sErr != nil || !strings.HasSuffix(s180, "e+37") {
		t.Errorf("FormatSciFromSeeker(180, 1) got (%q, %v)", s180, sErr)
	}
	ten30Minus1 := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil), big.NewInt(1))
	t30Words := ten30Minus1.Bits()
	t30Top := make([]uint64, 0, len(t30Words))
	for _, w := range t30Words {
		t30Top = append(t30Top, uint64(w))
	}
	if sRoll, rErr := fibc.FormatScientificFromTopLimbs(uint64(ten30Minus1.BitLen()), t30Top, 7); rErr != nil || sRoll != "1.000000e+30" {
		t.Errorf("u128 rollover near 10^30 got (%q, %v)", sRoll, rErr)
	}

	// Cover additional FIBS header/mask/mantissa guards.
	badStartGtEnd := makeTestFIBS(t, 7, 10, 1, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	binary.LittleEndian.PutUint64(badStartGtEnd[8:16], 100)
	binary.LittleEndian.PutUint64(badStartGtEnd[16:24], 5)
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badStartGtEnd)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS start > end err=%v", err)
	}
	badK0NonZero := makeTestFIBS(t, 7, 0, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badK0NonZero)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS q_0 != 0 err=%v", err)
	}
	badMaskBit0 := makeTestFIBS(t, 7, 0, 0, []uint64{0x01}, [][2]uint64{{0, 0}})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badMaskBit0)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS block0 bit0 != 0 err=%v", err)
	}
	badMaskTail := makeTestFIBS(t, 7, 0, 0, []uint64{0x04}, [][2]uint64{{0, 0}})
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badMaskTail)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS trailing mask bits non-zero err=%v", err)
	}

	// Cover additional FIBM bijection guards.
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(makeTestFIBM(t, 1, 8, 0, 0, 1, []uint64{0}))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM id=1 modVal!=0 err=%v", err)
	}
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(makeTestFIBM(t, 0, 4, 0, 0, 1, []uint64{0}))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM id=0 modVal=1 err=%v", err)
	}
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(makeTestFIBM(t, 0, 4, 0, 0, (1<<32)+1, []uint64{0}))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM id=0 modVal > 2^32 with word_bytes=4 err=%v", err)
	}
	badFIBMWrap := makeTestFIBM(t, 1, 8, 0, 0, 0, []uint64{0})
	binary.LittleEndian.PutUint64(badFIBMWrap[16:24], math.MaxUint64)
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(badFIBMWrap)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM wraparound err=%v", err)
	}
	fibm2Good := makeTestFIBM(t, 2, 4, 0, 1, 1000000007, []uint64{0, 1})
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(append(fibm2Good, 0x00))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM trailing byte err=%v", err)
	}

	// Cover > 32 KiB FIBC chunk flush + multi-chunk stream + ReadTopWindow F(0).
	hugeVal := new(big.Int).Lsh(big.NewInt(1), 5000*64)
	var hugeBuf bytes.Buffer
	if err := fibc.WriteFIBCFrame(&hugeBuf, 12345, hugeVal); err != nil {
		t.Fatalf("WriteFIBCFrame huge err=%v", err)
	}
	if sumH, hErr := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(hugeBuf.Bytes()), []uint64{1000000007}, nil); hErr != nil || sumH.NumLimbs != 5001 {
		t.Fatalf("ValidateFIBCFrame huge err=%v sum=%+v", hErr, sumH)
	}
	if _, s0, err0 := fibc.FormatSciFromSeeker(bytes.NewReader(f0.Bytes()), 7); err0 != nil || s0 != "0" {
		t.Errorf("FormatSciFromSeeker(F(0)) got (%q,%v)", s0, err0)
	}

	// Cover all-1-bits upper-bound carry in FormatScientificFromTopLimbs & exact tiebreaks <= 512b.
	allOnes300 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 300), big.NewInt(1))
	aoWords := allOnes300.Bits()
	aoTop := make([]uint64, 0, len(aoWords))
	for _, w := range aoWords {
		aoTop = append(aoTop, uint64(w))
	}
	if _, err := fibc.FormatScientificFromTopLimbs(300, aoTop, 7); err != nil {
		t.Errorf("allOnes300 sci err=%v", err)
	}
	// Tiebreak <= 512 bits where e > P-1 (25 * 10^20 -> e=21, P=2 -> half-even).
	exactSmall := new(big.Int).Mul(big.NewInt(25), new(big.Int).Exp(big.NewInt(10), big.NewInt(20), nil))
	esWords := exactSmall.Bits()
	esTop := make([]uint64, 0, len(esWords))
	for _, w := range esWords {
		esTop = append(esTop, uint64(w))
	}
	if sES, err := fibc.FormatScientificFromTopLimbs(uint64(exactSmall.BitLen()), esTop, 2); err != nil || sES != "2.5e+21" {
		t.Errorf("exactSmall sci got (%q, %v)", sES, err)
	}

	// Uncompressed stream auto check + canceled ValidateFIBCFrame + zst AnalyzeAutoWithHeaderCheck abort.
	if fr, zst, err := fibc.ValidateFIBCStreamAuto(context.Background(), bytes.NewReader(f0.Bytes()), nil, nil); err != nil || zst || len(fr) != 1 {
		t.Errorf("uncompressed ValidateFIBCStreamAuto got (%d,%v,%v)", len(fr), zst, err)
	}
	cCtx2, cCancel2 := context.WithCancel(context.Background())
	cCancel2()
	if _, err := fibc.ValidateFIBCFrame(cCtx2, bytes.NewReader(f0.Bytes()), nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ValidateFIBCFrame err=%v", err)
	}

	// Cover formatSciExactSmallWindow rollover & trySciWindow e-- / e++ paths (> 128b).
	// 10^40 - 5*10^32 has 9.9999995 * 10^39 (133 bits, <= 512b exact half tie rollover at P=7).
	p10_40 := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	half32 := new(big.Int).Mul(big.NewInt(5), new(big.Int).Exp(big.NewInt(10), big.NewInt(32), nil))
	tieRoll := new(big.Int).Sub(p10_40, half32)
	trWords := tieRoll.Bits()
	trTop := make([]uint64, 0, len(trWords))
	for _, w := range trWords {
		trTop = append(trTop, uint64(w))
	}
	if sTR, trErr := fibc.FormatScientificFromTopLimbs(uint64(tieRoll.BitLen()), trTop, 7); trErr != nil || sTR != "1.000000e+40" {
		t.Errorf("tieRoll sci got (%q, %v), want 1.000000e+40", sTR, trErr)
	}

	// Power-of-two exact 2^256 (tests e-- / e++ adjustment in trySciWindow).
	pow2_256 := new(big.Int).Lsh(big.NewInt(1), 256)
	p2Words := pow2_256.Bits()
	p2Top := make([]uint64, 0, len(p2Words))
	for _, w := range p2Words {
		p2Top = append(p2Top, uint64(w))
	}
	if sP2, p2Err := fibc.FormatScientificFromTopLimbs(uint64(pow2_256.BitLen()), p2Top, 7); p2Err != nil || !strings.HasPrefix(sP2, "1.15792") {
		t.Errorf("2^256 sci got (%q, %v)", sP2, p2Err)
	}

	// Additional FIBS & FIBM header validation branches.
	for _, modHdr := range []struct {
		off int
		val byte
	}{
		{6, 0},
		{7, 0x08},
		{24, 16},
		{25, 32},
	} {
		h := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
		h[modHdr.off] = modHdr.val
		if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(h)); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("FIBS header offset %d=%d expected ErrInvalidFormat, got %v", modHdr.off, modHdr.val, err)
		}
	}
	for _, badMod := range [][]uint64{
		{3, 4, 0, 0, fibc.ModValMers61},
		{4, 8, 0, 0, 123},
	} {
		h := makeTestFIBM(t, uint8(badMod[0]), uint8(badMod[1]), badMod[2], badMod[3], badMod[4], []uint64{0})
		if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(h)); !errors.Is(err, fibc.ErrInvalidFormat) {
			t.Errorf("FIBM %v expected ErrInvalidFormat, got %v", badMod, err)
		}
	}
	hStartGtEnd := makeTestFIBM(t, 2, 4, 5, 1, fibc.ModVal1e9p7, nil)
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(hStartGtEnd)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM start > end expected ErrInvalidFormat, got %v", err)
	}

	// ReadTopWindow invalid & truncated frames.
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader([]byte{1, 2, 3})); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow short header err=%v", err)
	}
	badZeroWindow := append([]byte(nil), b180.Bytes()...)
	for i := len(badZeroWindow) - 8; i < len(badZeroWindow); i++ {
		badZeroWindow[i] = 0
	}
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(badZeroWindow)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("ReadTopWindow zero top limb err=%v", err)
	}
	// OpenZstdReader / NewZstdWriter IO error paths.
	errR := &errTestReader{err: errors.New("boom")}
	if _, err := fibc.ValidateFIBS(context.Background(), errR); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ValidateFIBS io error got %v", err)
	}
	if _, err := fibc.ValidateFIBM(context.Background(), errR); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ValidateFIBM io error got %v", err)
	}
}

type errTestReader struct {
	err error
}

func (e *errTestReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

type failSeeker struct {
	seekErr error
	data    []byte
	pos     int64
}

func (f *failSeeker) Read(p []byte) (int, error) {
	if f.pos >= int64(len(f.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.pos:])
	f.pos += int64(n)
	return n, nil
}

func (f *failSeeker) Seek(_ int64, _ int) (int64, error) {
	return 0, f.seekErr
}

func TestMoreCoverageForZstdFIBSAndFIBM(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 1. Zstd early close (triggers cancel before EOF) + writer double-close + zst onHeader abort.
	var f94 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f94, 94, bigFibValue(94))
	var zstBuf bytes.Buffer
	zw, err := fibc.NewZstdWriter(ctx, &zstBuf)
	if err != nil {
		t.Fatalf("NewZstdWriter err=%v", err)
	}
	_, _ = zw.Write(f94.Bytes())
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close err=%v", cErr)
	}
	if cErr2 := zw.Close(); cErr2 != nil {
		t.Fatalf("zw double Close err=%v", cErr2)
	}

	zr, oErr := fibc.OpenZstdReader(ctx, bytes.NewReader(zstBuf.Bytes()))
	if oErr != nil {
		t.Fatalf("OpenZstdReader err=%v", oErr)
	}
	var oneByte [1]byte
	_, _ = zr.Read(oneByte[:])
	_ = zr.Close()

	abortErr := errors.New("abort zst header")
	if _, _, aErr := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(zstBuf.Bytes()), nil, func(fibc.Header) error {
		return abortErr
	}); !errors.Is(aErr, abortErr) {
		t.Errorf("zst AnalyzeAutoWithHeaderCheck abort err=%v", aErr)
	}

	// 2. ReadTopWindow seek failure + FIBC stream truncated 2nd frame + mod<=1 reducer.
	if _, _, sErr := fibc.ReadTopWindow(&failSeeker{seekErr: errors.New("seek fail")}); !errors.Is(sErr, fibc.ErrReadIO) {
		t.Errorf("failSeeker ReadTopWindow err=%v", sErr)
	}
	var f0 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f0, 0, bigFibValue(0))
	trunc2 := append(append([]byte(nil), f0.Bytes()...), f94.Bytes()[:10]...)
	if _, tErr := fibc.ValidateFIBCStream(ctx, bytes.NewReader(trunc2), []uint64{1}); !errors.Is(tErr, fibc.ErrInvalidFormat) {
		t.Errorf("truncated 2nd frame err=%v", tErr)
	}

	// 3. FIBS overflow start_exp10 >= 2^40, truncated block, truncated footer.
	fibsBigExp := makeTestFIBS(t, 7, 1, uint64(1)<<41, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, e1 := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsBigExp)); !errors.Is(e1, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS startExp10 >= 2^40 err=%v", e1)
	}
	fibsGood := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	if _, e2 := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsGood[:len(fibsGood)-4])); !errors.Is(e2, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS truncated footer err=%v", e2)
	}
	if _, e3 := fibc.ValidateFIBS(ctx, bytes.NewReader(fibsGood[:34])); !errors.Is(e3, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS truncated block err=%v", e3)
	}

	// 4. FIBM id=2 bad modVal, id=4 hi half out-of-bounds, truncated footer & residues.
	if _, e4 := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, 2, 4, 0, 0, 99, []uint64{0}))); !errors.Is(e4, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM id=2 bad modVal err=%v", e4)
	}
	if _, e5 := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, 4, 8, 0, 0, fibc.ModValCRT2x32, []uint64{(fibc.ModVal1e9p7 << 32) | 1}))); !errors.Is(e5, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM crt2x32 hi >= 1e9+7 err=%v", e5)
	}
	fibmGood := makeTestFIBM(t, 2, 4, 0, 0, fibc.ModVal1e9p7, []uint64{0})
	if _, e6 := fibc.ValidateFIBM(ctx, bytes.NewReader(fibmGood[:len(fibmGood)-4])); !errors.Is(e6, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM truncated footer err=%v", e6)
	}
	if _, e7 := fibc.ValidateFIBM(ctx, bytes.NewReader(fibmGood[:33])); !errors.Is(e7, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM truncated residue err=%v", e7)
	}

	// 5. WriteFIBCFrame write errors.
	if wErr := fibc.WriteFIBCFrame(&errTestWriter{err: errors.New("write fail")}, 94, bigFibValue(94)); wErr == nil {
		t.Error("expected WriteFIBCFrame error on failing writer")
	}

	// 6. Valid FIBM id=1 (2^64) & id=3 (2^61-1), plus sci bitlen=1 mismatch & empty auto-stream.
	if s1, e1 := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, 1, 8, 0, 1, 0, []uint64{0, 1}))); e1 != nil || s1.Header.ModulusID != 1 {
		t.Errorf("valid FIBM id=1 failed: %v", e1)
	}
	if s3, e3 := fibc.ValidateFIBM(ctx, bytes.NewReader(makeTestFIBM(t, 3, 8, 0, 1, fibc.ModValMers61, []uint64{0, 1}))); e3 != nil || s3.Header.ModulusID != 3 {
		t.Errorf("valid FIBM id=3 failed: %v", e3)
	}
	if _, err := fibc.FormatScientificFromTopLimbs(1, []uint64{2}, 7); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("bitlen top mismatch expected ErrInvalidFormat, got %v", err)
	}
	if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(ctx, bytes.NewReader(nil), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("empty AnalyzeAutoWithHeaderCheck expected ErrInvalidFormat, got %v", err)
	}
	if _, err := fibc.ValidateFIBCStream(ctx, bytes.NewReader(append(append([]byte(nil), f0.Bytes()...), f94.Bytes()...)), []uint64{1000000007}); err != nil {
		t.Errorf("valid multi-frame FIBC stream err=%v", err)
	}
	// Trigger window=128/256 ambiguity fallback to exact <= 512b with large bitlen=500 near 10^150.
	p10_150 := new(big.Int).Exp(big.NewInt(10), big.NewInt(150), nil)
	half142 := new(big.Int).Mul(big.NewInt(5), new(big.Int).Exp(big.NewInt(10), big.NewInt(142), nil))
	tie150 := new(big.Int).Sub(p10_150, half142)
	t150W := tie150.Bits()
	t150Top := make([]uint64, 0, len(t150W))
	for _, w := range t150W {
		t150Top = append(t150Top, uint64(w))
	}
	if _, err := fibc.FormatScientificFromTopLimbs(uint64(tie150.BitLen()), t150Top, 7); err != nil {
		t.Errorf("tie150 sci err=%v", err)
	}

	// 7. Exercise 128 -> 256 -> 512 bit window fallthrough on half-ULP ties at P=34 (bitlen=640, % 64 == 0).
	fourE192 := new(big.Int).Mul(big.NewInt(4), new(big.Int).Exp(big.NewInt(10), big.NewInt(192), nil))
	half158 := new(big.Int).Mul(big.NewInt(5), new(big.Int).Exp(big.NewInt(10), big.NewInt(158), nil))
	tie256 := new(big.Int).Add(new(big.Int).Add(fourE192, half158), new(big.Int).Lsh(big.NewInt(1), 450))
	tie512 := new(big.Int).Add(new(big.Int).Add(fourE192, half158), new(big.Int).Lsh(big.NewInt(1), 300))
	for _, cand := range []*big.Int{tie256, tie512} {
		w := cand.Bits()
		keep := min(len(w), 8)
		top := make([]uint64, keep)
		for i := 0; i < keep; i++ {
			top[i] = uint64(w[len(w)-keep+i])
		}
		if s, err := fibc.FormatScientificFromTopLimbs(uint64(cand.BitLen()), top, 34); err != nil || !strings.HasSuffix(s, "e+192") {
			t.Errorf("multi-window fallthrough sci got (%q, %v)", s, err)
		}
	}

	// 8. ReadTopWindow SeekEnd error & canceled stream context paths.
	fs2 := &seekEndFailSeeker{data: f94.Bytes()}
	if _, _, err := fibc.ReadTopWindow(fs2); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ReadTopWindow SeekEnd failure expected ErrReadIO, got %v", err)
	}
	cCtx, cCancel := context.WithCancel(ctx)
	cCancel()
	if _, err := fibc.ValidateFIBCStream(cCtx, bytes.NewReader(f94.Bytes()), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ValidateFIBCStream err=%v", err)
	}
	if _, _, err := fibc.ValidateFIBCStreamAuto(cCtx, bytes.NewReader(f94.Bytes()), nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ValidateFIBCStreamAuto err=%v", err)
	}

	// 9. Cover streamBigIntLimbs write error after header, alwaysZeroReader assertEOF,
	//    u128 P=7 when e < P-1, and addWindowUpperBound full-carry overflow.
	if err := fibc.WriteFIBCFrame(&failAfterNWriter{limit: 24, err: errors.New("limb fail")}, 94, bigFibValue(94)); err == nil {
		t.Error("expected WriteFIBCFrame failure on limb write")
	}
	if _, err := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f0.Bytes()), &alwaysZeroReader{}), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("alwaysZeroReader assertEOF err=%v", err)
	}
	if s10, err := fibc.FormatScientificFromTopLimbs(6, []uint64{55}, 7); err != nil || s10 != "5.500000e+01" {
		t.Errorf("F(10) P=7 got (%q,%v)", s10, err)
	}
	allMax := make([]uint64, 8)
	for i := range allMax {
		allMax[i] = math.MaxUint64
	}
	if sMax, err := fibc.FormatScientificFromTopLimbs(576, allMax, 7); err != nil || !strings.Contains(sMax, "e+") {
		t.Errorf("all-MaxUint64 topLimbs sci got (%q, %v)", sMax, err)
	}
	// Trigger WriteFIBCFrame on > 32KiB limbs failing mid-buffer flush.
	if err := fibc.WriteFIBCFrame(&failAfterNWriter{limit: 33000, err: errors.New("flush fail")}, 12345, new(big.Int).Lsh(big.NewInt(1), 5000*64)); err == nil {
		t.Error("expected huge WriteFIBCFrame mid-flush failure")
	}

	// Cover multi-chunk (> 32768 limbs) ValidateFIBCFrame streaming, updatePow, and WriteFIBCFrame(nil).
	if err := fibc.WriteFIBCFrame(&bytes.Buffer{}, 1, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("WriteFIBCFrame(nil) err=%v", err)
	}
	twoChunkVal := new(big.Int).Lsh(big.NewInt(1), 35000*64)
	var twoChunkBuf bytes.Buffer
	if err := fibc.WriteFIBCFrame(&twoChunkBuf, 999999, twoChunkVal); err != nil {
		t.Fatalf("WriteFIBCFrame twoChunk err=%v", err)
	}
	if sum2c, err2c := fibc.ValidateFIBCFrame(ctx, bytes.NewReader(twoChunkBuf.Bytes()), []uint64{1000000007, 18446744069414584321}, nil); err2c != nil || sum2c.NumLimbs != 35001 {
		t.Fatalf("ValidateFIBCFrame twoChunk got (%+v, %v)", sum2c, err2c)
	}
	if _, _, err := fibc.ReadTopWindow(bytes.NewReader(twoChunkBuf.Bytes())); err != nil {
		t.Errorf("ReadTopWindow twoChunk err=%v", err)
	}
	// Cover WriteFIBCFrame header write fail, 2-block FIBS, and u128 divMod multi-word d.hi != 0.
	if sci2120, sErr := fibc.FormatScientificFromTopLimbs(121, []uint64{0, 1 << 56}, 1); sErr != nil || !strings.HasSuffix(sci2120, "e+36") {
		t.Errorf("2^120 sci P=1 got (%q, %v)", sci2120, sErr)
	}
	// Cover mod <= 1 in feedChunk / mulMod64 / addMulMod64 on non-zero limbs, and ReadIO on chunk read.
	if sMod1, errMod1 := fibc.ValidateFIBCFrame(ctx, bytes.NewReader(f94.Bytes()), []uint64{0, 1}, nil); errMod1 != nil || len(sMod1.Residues) != 2 {
		t.Errorf("ValidateFIBCFrame m<=1 got (%+v, %v)", sMod1, errMod1)
	}
	if _, ioErr := fibc.ValidateFIBCFrame(ctx, io.MultiReader(bytes.NewReader(f94.Bytes()[:24]), &errTestReader{err: errors.New("chunk io")}), nil, nil); !errors.Is(ioErr, fibc.ErrReadIO) {
		t.Errorf("chunk io error expected ErrReadIO, got %v", ioErr)
	}
	// Cover formatSciExactSmallWindow tiebreak at 10^140 + 5*10^133 (466 bits, <= 512b) and WriteFIBCFrame header err.
	tie140 := new(big.Int).Add(
		new(big.Int).Exp(big.NewInt(10), big.NewInt(140), nil),
		new(big.Int).Mul(big.NewInt(5), new(big.Int).Exp(big.NewInt(10), big.NewInt(133), nil)),
	)
	t140W := tie140.Bits()
	t140Top := make([]uint64, 0, len(t140W))
	for _, w := range t140W {
		t140Top = append(t140Top, uint64(w))
	}
	if s140, err140 := fibc.FormatScientificFromTopLimbs(uint64(tie140.BitLen()), t140Top, 7); err140 != nil || s140 != "1.000000e+140" {
		t.Errorf("tie140 sci got (%q, %v), want 1.000000e+140", s140, err140)
	}
	// Cover ValidateFIBCFrame WriteFIBCFrame error on huge header write.
	if wErr := fibc.WriteFIBCFrame(&failAfterNWriter{limit: 0, err: errors.New("hdr fail")}, 1, big.NewInt(1)); wErr == nil {
		t.Error("expected WriteFIBCFrame header error")
	}
}

func TestZstdMissingOnPath(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	if _, err := fibc.OpenZstdReader(context.Background(), bytes.NewReader(nil)); err == nil {
		t.Error("OpenZstdReader expected error when PATH and HOME have no zstd")
	}
	if _, err := fibc.NewZstdWriter(context.Background(), &bytes.Buffer{}); err == nil {
		t.Error("NewZstdWriter expected error when PATH and HOME have no zstd")
	}
	// Trigger ReadTopWindow failure when file size < header.
	var hdr [fibc.HeaderSize]byte
	copy(hdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(hdr[4:8], 99)
	if _, err := fibc.ValidateFIBCFrame(context.Background(), bytes.NewReader(hdr[:]), nil, nil); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("unsupported version err=%v", err)
	}
	// Cover 2^128 + 10 (bitlen = 129, 3 limbs? No, 129 bits = 3 limbs -> e = 38, P=1 -> formatSciExactSmallWindow / trySciWindow e-- / d.hi!=0).
	big129 := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(10))
	b129W := big129.Bits()
	b129Top := make([]uint64, 0, len(b129W))
	for _, w := range b129W {
		b129Top = append(b129Top, uint64(w))
	}
	if s129, err := fibc.FormatScientificFromTopLimbs(uint64(big129.BitLen()), b129Top, 1); err != nil || s129 != "3e+38" {
		t.Errorf("2^128+10 sci got (%q, %v)", s129, err)
	}
	// Cover FIBS missing required flags 0x06 & FIBM id=0 word_bytes=8 for small modulus & invalid precision.
	fibsMissingFlags := makeTestFIBS(t, 7, 1, 0, []uint64{0}, [][2]uint64{{1_000_000, 0}})
	fibsMissingFlags[7] = 0x00
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(fibsMissingFlags)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS flags=0 err=%v", err)
	}
	if _, err := fibc.ValidateFIBM(context.Background(), bytes.NewReader(makeTestFIBM(t, 0, 8, 0, 0, 97, []uint64{0}))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBM id=0 modVal=97 word_bytes=8 err=%v", err)
	}
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(makeTestFIBS(t, 35, 1, 0, []uint64{0}, [][2]uint64{{1, 0}}))); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS precision=35 err=%v", err)
	}
}

func TestEdgeIOAndZstdGarbage(t *testing.T) {
	t.Parallel()

	var f0 bytes.Buffer
	_ = fibc.WriteFIBCFrame(&f0, 0, big.NewInt(0))
	if _, err := fibc.ValidateFIBCFrame(context.Background(), io.MultiReader(bytes.NewReader(f0.Bytes()), &errTestReader{err: errors.New("eof io")}), nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("assertEOF io error got %v", err)
	}
	if _, _, err := fibc.AnalyzeAutoWithHeaderCheck(context.Background(), &errTestReader{err: errors.New("peek io")}, nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("AnalyzeAuto peek io error got %v", err)
	}
	if _, _, err := fibc.ValidateFIBCStreamAuto(context.Background(), &errTestReader{err: errors.New("peek io2")}, nil, nil); !errors.Is(err, fibc.ErrReadIO) {
		t.Errorf("ValidateFIBCStreamAuto peek io error got %v", err)
	}
	badU128Flags := makeTestFIBS(t, 19, 1, 0, []uint64{0}, [][2]uint64{{1, 0}})
	badU128Flags[7] &^= 0x01
	if _, err := fibc.ValidateFIBS(context.Background(), bytes.NewReader(badU128Flags)); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FIBS P=19 missing u128 flag err=%v", err)
	}
	f59 := bigFibValue(59)
	if s59, err := fibc.FormatScientificFromTopLimbs(uint64(f59.BitLen()), []uint64{f59.Uint64()}, 1); err != nil || s59 != "1e+12" {
		t.Errorf("F(59) P=1 got (%q, %v), want 1e+12", s59, err)
	}
	zrBad, zErr := fibc.OpenZstdReader(context.Background(), bytes.NewReader([]byte("not-a-valid-zstd-stream")))
	if zErr == nil {
		_, readBadErr := io.ReadAll(zrBad)
		_ = zrBad.Close()
		if !errors.Is(readBadErr, fibc.ErrInvalidFormat) {
			t.Errorf("OpenZstdReader garbage stream err=%v, want ErrInvalidFormat", readBadErr)
		}
	}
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

type alwaysZeroReader struct{}

func (*alwaysZeroReader) Read(_ []byte) (int, error) {
	return 0, nil
}

type seekEndFailSeeker struct {
	data []byte
	pos  int64
}

func (s *seekEndFailSeeker) Read(p []byte) (int, error) {
	if s.pos >= int64(len(s.data)) {
		return 0, io.EOF
	}
	n := copy(p, s.data[s.pos:])
	s.pos += int64(n)
	return n, nil
}

func (s *seekEndFailSeeker) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return 0, errors.New("seek end fail")
	}
	s.pos = offset
	return s.pos, nil
}

type errTestWriter struct {
	err error
}

func (e *errTestWriter) Write(_ []byte) (int, error) {
	return 0, e.err
}
