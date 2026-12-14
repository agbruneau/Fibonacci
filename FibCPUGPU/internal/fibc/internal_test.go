package fibc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"testing"
)

type bigNorm2048 struct {
	m   *big.Float
	exp *big.Int
}

func makeNorm2048(val int64, mode big.RoundingMode) bigNorm2048 {
	const prec = 2048
	f := new(big.Float).SetPrec(prec).SetMode(mode).SetInt64(val)
	m := new(big.Float).SetPrec(prec).SetMode(mode)
	d := f.MantExp(m)
	return bigNorm2048{m: m, exp: big.NewInt(int64(d))}
}

func mulNorm2048(a, b bigNorm2048, mode big.RoundingMode) bigNorm2048 {
	const prec = 2048
	prod := new(big.Float).SetPrec(prec).SetMode(mode).Mul(a.m, b.m)
	m := new(big.Float).SetPrec(prec).SetMode(mode)
	d := prod.MantExp(m)
	exp := new(big.Int).Add(a.exp, b.exp)
	exp.Add(exp, big.NewInt(int64(d)))
	return bigNorm2048{m: m, exp: exp}
}

func invNorm2048(a bigNorm2048, mode big.RoundingMode) bigNorm2048 {
	const prec = 2048
	one := new(big.Float).SetPrec(prec).SetMode(mode).SetInt64(1)
	quot := new(big.Float).SetPrec(prec).SetMode(mode).Quo(one, a.m)
	m := new(big.Float).SetPrec(prec).SetMode(mode)
	d := quot.MantExp(m)
	exp := new(big.Int).Neg(a.exp)
	exp.Add(exp, big.NewInt(int64(d)))
	return bigNorm2048{m: m, exp: exp}
}

func extractMant640(m *big.Float) [10]uint64 {
	scaled := new(big.Float).SetPrec(2048).SetMode(big.ToZero).SetMantExp(m, 640)
	q, _ := scaled.Int(nil)
	var be [80]byte
	q.FillBytes(be[:])
	var out [10]uint64
	for i := range 10 {
		off := (9 - i) * 8
		out[i] = binary.BigEndian.Uint64(be[off : off+8])
	}
	return out
}

func TestPow10Tables2048BitExact(t *testing.T) {
	t.Parallel()

	// Extend squaring to j=62 so we verify all 40 entries of pow10Table2J/invPow10Table2J
	// and also prove log10TwoFrac64 == floor(2^64 * log10(2)) via integer-exponent bounds.
	const maxJ = 63
	var pLo, pHi [maxJ]bigNorm2048
	pLo[0] = makeNorm2048(10, big.ToNegativeInf)
	pHi[0] = makeNorm2048(10, big.ToPositiveInf)
	for j := 1; j < maxJ; j++ {
		pLo[j] = mulNorm2048(pLo[j-1], pLo[j-1], big.ToNegativeInf)
		pHi[j] = mulNorm2048(pHi[j-1], pHi[j-1], big.ToPositiveInf)
	}

	// Independent direct squaring of 1/10 for cross-checking reciprocal invPow10Table2J.
	invSqLo := invNorm2048(pHi[0], big.ToNegativeInf)
	invSqHi := invNorm2048(pLo[0], big.ToPositiveInf)

	for j := range 40 {
		// 1. Verify pow10Table2J[j].
		if pLo[j].exp.Cmp(pHi[j].exp) != 0 {
			t.Fatalf("pow10 j=%d bracket exp mismatch: lo=%s hi=%s", j, pLo[j].exp, pHi[j].exp)
		}
		mLo := extractMant640(pLo[j].m)
		mHi := extractMant640(pHi[j].m)
		if mLo != mHi {
			t.Fatalf("pow10 j=%d 2048-bit bracket failed to pin 640 bits", j)
		}
		entry := pow10Table2J[j]
		if entry.mant[9]>>63 != 1 {
			t.Errorf("pow10Table2J[%d] not normalized: mant[9]=%#x", j, entry.mant[9])
		}
		if entry.exp2 != pLo[j].exp.Int64() {
			t.Errorf("pow10Table2J[%d].exp2 = %d, want %d", j, entry.exp2, pLo[j].exp.Int64())
		}
		if entry.mant != mLo {
			t.Errorf("pow10Table2J[%d].mant mismatch:\n got=%x\nwant=%x", j, entry.mant, mLo)
		}
		wantExact := j <= 8
		if j <= 10 {
			fivePow := new(big.Int).Exp(big.NewInt(5), new(big.Int).Lsh(big.NewInt(1), uint(j)), nil)
			wantExact = fivePow.BitLen() <= 640
		}
		if entry.exact != wantExact {
			t.Errorf("pow10Table2J[%d].exact = %v, want %v", j, entry.exact, wantExact)
		}

		// 2. Verify invPow10Table2J[j] via both 1/[pHi, pLo] and direct squaring.
		invRecLo := invNorm2048(pHi[j], big.ToNegativeInf)
		invRecHi := invNorm2048(pLo[j], big.ToPositiveInf)
		if invRecLo.exp.Cmp(invRecHi.exp) != 0 || invSqLo.exp.Cmp(invSqHi.exp) != 0 || invRecLo.exp.Cmp(invSqLo.exp) != 0 {
			t.Fatalf("invPow10 j=%d exp mismatch: rec=[%s,%s] sq=[%s,%s]", j, invRecLo.exp, invRecHi.exp, invSqLo.exp, invSqHi.exp)
		}
		imLo := extractMant640(invRecLo.m)
		imHi := extractMant640(invRecHi.m)
		isLo := extractMant640(invSqLo.m)
		isHi := extractMant640(invSqHi.m)
		if imLo != imHi || isLo != isHi || imLo != isLo {
			t.Fatalf("invPow10 j=%d 2048-bit bracket mismatch between reciprocal and squaring", j)
		}
		invEntry := invPow10Table2J[j]
		if invEntry.mant[9]>>63 != 1 {
			t.Errorf("invPow10Table2J[%d] not normalized: mant[9]=%#x", j, invEntry.mant[9])
		}
		if invEntry.exp2 != invRecLo.exp.Int64() {
			t.Errorf("invPow10Table2J[%d].exp2 = %d, want %d", j, invEntry.exp2, invRecLo.exp.Int64())
		}
		if invEntry.mant != imLo {
			t.Errorf("invPow10Table2J[%d].mant mismatch:\n got=%x\nwant=%x", j, invEntry.mant, imLo)
		}
		if invEntry.exact {
			t.Errorf("invPow10Table2J[%d].exact = true, want false", j)
		}

		if j+1 < 40 {
			invSqLo = mulNorm2048(invSqLo, invSqLo, big.ToNegativeInf)
			invSqHi = mulNorm2048(invSqHi, invSqHi, big.ToPositiveInf)
		}
	}

	// 3. Prove log10TwoFrac64 == floor(2^64 * log10(2)) iff 10^log10TwoFrac64 < 2^(2^64) < 10^(log10TwoFrac64+1).
	// In normalized (m in [0.5, 1.0), exp) form, 2^(2^64) has m = 0.5 and exp = 2^64 + 1.
	pow10FromBits := func(k uint64, tbl *[maxJ]bigNorm2048, mode big.RoundingMode) bigNorm2048 {
		acc := makeNorm2048(1, mode)
		for j := range maxJ {
			if (k>>uint(j))&1 != 0 {
				acc = mulNorm2048(acc, tbl[j], mode)
			}
		}
		return acc
	}
	twoPow64Plus1 := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))
	upperK := pow10FromBits(log10TwoFrac64, &pHi, big.ToPositiveInf)
	lowerKp1 := pow10FromBits(log10TwoFrac64+1, &pLo, big.ToNegativeInf)
	if upperK.exp.Cmp(twoPow64Plus1) >= 0 {
		t.Errorf("log10TwoFrac64 too large: upper(10^k) exp=%s >= 2^64+1", upperK.exp)
	}
	if lowerKp1.exp.Cmp(twoPow64Plus1) <= 0 {
		t.Errorf("log10TwoFrac64 too small: lower(10^(k+1)) exp=%s <= 2^64+1", lowerKp1.exp)
	}
}

type failingInternalWriter struct {
	limit   int
	written int
	err     error
}

func (w *failingInternalWriter) Write(p []byte) (int, error) {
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

func TestStreamBigWords32BitMode(t *testing.T) {
	t.Parallel()

	// Empty slice.
	var empty bytes.Buffer
	if err := streamBigWords(&empty, nil, 32); err != nil || empty.Len() != 0 {
		t.Fatalf("empty 32-bit streamBigWords got (%d, %v)", empty.Len(), err)
	}

	// Odd word count (3 words -> 2 uint64 limbs).
	oddWords := []big.Word{0x11223344, 0x55667788, 0x99aabbcc}
	var oddBuf bytes.Buffer
	if err := streamBigWords(&oddBuf, oddWords, 32); err != nil {
		t.Fatalf("odd 32-bit streamBigWords err=%v", err)
	}
	if oddBuf.Len() != 16 {
		t.Fatalf("odd 32-bit byte len=%d, want 16", oddBuf.Len())
	}
	if got0 := binary.LittleEndian.Uint64(oddBuf.Bytes()[0:8]); got0 != 0x5566778811223344 {
		t.Errorf("odd limb[0]=%#x, want 0x5566778811223344", got0)
	}
	if got1 := binary.LittleEndian.Uint64(oddBuf.Bytes()[8:16]); got1 != 0x0000000099aabbcc {
		t.Errorf("odd limb[1]=%#x, want 0x0000000099aabbcc", got1)
	}

	// Even word count (4 words -> 2 uint64 limbs).
	evenWords := []big.Word{0x01020304, 0x05060708, 0x090a0b0c, 0x0d0e0f10}
	var evenBuf bytes.Buffer
	if err := streamBigWords(&evenBuf, evenWords, 32); err != nil {
		t.Fatalf("even 32-bit streamBigWords err=%v", err)
	}
	if evenBuf.Len() != 16 {
		t.Fatalf("even 32-bit byte len=%d, want 16", evenBuf.Len())
	}
	if got0 := binary.LittleEndian.Uint64(evenBuf.Bytes()[0:8]); got0 != 0x0506070801020304 {
		t.Errorf("even limb[0]=%#x, want 0x0506070801020304", got0)
	}
	if got1 := binary.LittleEndian.Uint64(evenBuf.Bytes()[8:16]); got1 != 0x0d0e0f10090a0b0c {
		t.Errorf("even limb[1]=%#x, want 0x0d0e0f10090a0b0c", got1)
	}

	// Large (> 32 KiB buffer flush) 32-bit stream: 9001 words -> 4501 limbs (36008 bytes).
	const largeCount = 9001
	largeWords := make([]big.Word, largeCount)
	for i := range largeCount {
		largeWords[i] = big.Word(uint32(i)*2654435761 + 17)
	}
	var largeBuf bytes.Buffer
	if err := streamBigWords(&largeBuf, largeWords, 32); err != nil {
		t.Fatalf("large 32-bit streamBigWords err=%v", err)
	}
	const wantLimbs = (largeCount + 1) / 2
	if largeBuf.Len() != wantLimbs*8 {
		t.Fatalf("large 32-bit byte len=%d, want %d", largeBuf.Len(), wantLimbs*8)
	}
	raw := largeBuf.Bytes()
	for i := range wantLimbs {
		want := uint64(largeWords[2*i]) & 0xffffffff
		if 2*i+1 < largeCount {
			want |= (uint64(largeWords[2*i+1]) & 0xffffffff) << 32
		}
		if got := binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8]); got != want {
			t.Fatalf("large 32-bit limb[%d]=%#x, want %#x", i, got, want)
		}
	}

	// Write errors during mid-buffer flush and final tail write.
	wErr := errors.New("write fail")
	if err := streamBigWords(&failingInternalWriter{limit: streamWriteBufLen - 1, err: wErr}, largeWords, 32); !errors.Is(err, wErr) {
		t.Errorf("32-bit mid-flush write err=%v, want %v", err, wErr)
	}
	if err := streamBigWords(&failingInternalWriter{limit: streamWriteBufLen, err: wErr}, largeWords, 32); !errors.Is(err, wErr) {
		t.Errorf("32-bit tail write err=%v, want %v", err, wErr)
	}
}

func TestLimitedBufferConcurrentRace(t *testing.T) {
	t.Parallel()

	// Exact boundary truncation test.
	lb := &limitedBuffer{cap: 16}
	if n, err := lb.Write([]byte("0123456789")); err != nil || n != 10 {
		t.Fatalf("first Write got (%d, %v)", n, err)
	}
	if n, err := lb.Write([]byte("ABCDEFGHIJ")); err != nil || n != 10 {
		t.Fatalf("second Write got (%d, %v)", n, err)
	}
	if n, err := lb.Write([]byte("XYZ")); err != nil || n != 3 {
		t.Fatalf("third Write got (%d, %v)", n, err)
	}
	if got := lb.String(); got != "0123456789ABCDEF" {
		t.Errorf("limitedBuffer.String()=%q, want 0123456789ABCDEF", got)
	}

	// Concurrent Write (> 64 KiB total) + concurrent String() under -race.
	raceBuf := &limitedBuffer{cap: maxZstdStderrBytes}
	chunk := bytes.Repeat([]byte("z"), 4096)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 24 {
				_, _ = raceBuf.Write(chunk)
			}
		}()
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 40 {
				s := raceBuf.String()
				if len(s) > maxZstdStderrBytes {
					t.Errorf("limitedBuffer exceeded cap: len=%d > %d", len(s), maxZstdStderrBytes)
				}
			}
		}()
	}
	wg.Wait()
	if gotLen := len(raceBuf.String()); gotLen != maxZstdStderrBytes {
		t.Errorf("final limitedBuffer len=%d, want %d", gotLen, maxZstdStderrBytes)
	}
}

func TestValidateTopLimbBoundaries(t *testing.T) {
	t.Parallel()

	const maxLimbs = uint64(1) << 58
	cases := []struct {
		name    string
		limbs   uint64
		bitlen  uint64
		topLimb uint64
		wantErr bool
	}{
		{"zero_valid", 0, 0, 0, false},
		{"zero_limbs_nonzero_bitlen", 0, 1, 0, true},
		{"nonzero_limbs_zero_bitlen", 1, 0, 1, true},
		{"limbs_mismatch_count", 2, 64, 1, true},
		{"leading_zero_topLimb", 1, 1, 0, true},
		{"max_uint64_bitlen_64bits_top_rejected", maxLimbs, math.MaxUint64, math.MaxUint64, true},
		{"max_uint64_bitlen_63bits_top_valid", maxLimbs, math.MaxUint64, (uint64(1) << 63) - 1, false},
		{"max_limbs_low_top_bit_valid", maxLimbs, math.MaxUint64 - 62, 1, false},
		{"max_limbs_minus1_64bits_top_valid", maxLimbs - 1, math.MaxUint64 - 63, math.MaxUint64, false},
		{"max_limbs_zero_bitlen", maxLimbs, 0, uint64(1) << 63, true},
		{"limbs_above_max", maxLimbs + 1, math.MaxUint64, math.MaxUint64, true},
	}

	for _, tc := range cases {
		err := validateTopLimb(tc.limbs, tc.bitlen, tc.topLimb)
		if tc.wantErr {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Errorf("%s got err=%v, want ErrInvalidFormat", tc.name, err)
			}
		} else if err != nil {
			t.Errorf("%s unexpected err=%v", tc.name, err)
		}
	}
}

func TestHelperProcessExit(t *testing.T) {
	codeStr := os.Getenv("FIBC_TEST_EXIT_CODE")
	if codeStr == "" {
		return
	}
	code, err := strconv.Atoi(codeStr)
	if err != nil {
		os.Exit(2)
	}
	os.Exit(code)
}

func runHelperExitCode(t *testing.T, code int) error {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable err=%v", err)
	}
	cmd := exec.Command(exe, "-test.run=^TestHelperProcessExit$")
	cmd.Env = append(os.Environ(), fmt.Sprintf("FIBC_TEST_EXIT_CODE=%d", code))
	return cmd.Run()
}

func TestMapZstdProcessErrAndWSLCacheEviction(t *testing.T) {
	// 1. mapZstdProcessErr branches (canceled ctx, nil, ErrNotFound, exit 127, exit 1, stderr heuristics).
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	if err := mapZstdProcessErr(cCtx, errors.New("ignored"), ""); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ctx got %v, want context.Canceled", err)
	}
	if err := mapZstdProcessErr(context.Background(), nil, ""); err != nil {
		t.Errorf("nil err got %v, want nil", err)
	}
	if err := mapZstdProcessErr(context.Background(), exec.ErrNotFound, ""); !errors.Is(err, ErrZstdUnavailable) {
		t.Errorf("exec.ErrNotFound got %v, want ErrZstdUnavailable", err)
	}

	exit127 := runHelperExitCode(t, 127)
	if exit127 == nil {
		t.Fatal("expected non-nil error from helper exit 127")
	}
	if err := mapZstdProcessErr(context.Background(), exit127, ""); !errors.Is(err, ErrZstdUnavailable) {
		t.Errorf("exit 127 empty stderr got %v, want ErrZstdUnavailable", err)
	}
	if err := mapZstdProcessErr(context.Background(), exit127, "zstd: not found"); !errors.Is(err, ErrZstdUnavailable) {
		t.Errorf("exit 127 non-empty stderr got %v, want ErrZstdUnavailable", err)
	}

	exit1 := runHelperExitCode(t, 1)
	if exit1 == nil {
		t.Fatal("expected non-nil error from helper exit 1")
	}
	if err := mapZstdProcessErr(context.Background(), exit1, ""); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("exit 1 empty stderr got %v, want ErrInvalidFormat", err)
	}
	if err := mapZstdProcessErr(context.Background(), exit1, "corrupted frame"); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("exit 1 with stderr got %v, want ErrInvalidFormat", err)
	}
	if err := mapZstdProcessErr(context.Background(), exit1, "No such file or directory"); !errors.Is(err, ErrZstdUnavailable) {
		t.Errorf("stderr No such file got %v, want ErrZstdUnavailable", err)
	}

	// 2. wslZstdCache eviction when reaching >= maxWSLZstdCacheSize (16) entries.
	wslZstdCacheMu.Lock()
	saved := make(map[wslZstdCacheKey]string, len(wslZstdCache))
	for k, v := range wslZstdCache {
		saved[k] = v
	}
	clear(wslZstdCache)
	wslZstdCacheMu.Unlock()
	t.Cleanup(func() {
		wslZstdCacheMu.Lock()
		clear(wslZstdCache)
		for k, v := range saved {
			wslZstdCache[k] = v
		}
		wslZstdCacheMu.Unlock()
	})

	for i := range maxWSLZstdCacheSize {
		key := wslZstdCacheKey{wslPath: "wsl.exe", pathEnv: fmt.Sprintf("p%d", i), wslDistro: "Ubuntu"}
		storeWSLZstdHome(key, fmt.Sprintf("/home/u%d", i))
	}
	firstKey := wslZstdCacheKey{wslPath: "wsl.exe", pathEnv: "p0", wslDistro: "Ubuntu"}
	if got, ok := lookupWSLZstdHome(firstKey); !ok || got != "/home/u0" {
		t.Fatalf("expected cache hit for firstKey, got (%q, %v)", got, ok)
	}
	overflowKey := wslZstdCacheKey{wslPath: "wsl.exe", pathEnv: "overflow", wslDistro: "Ubuntu"}
	storeWSLZstdHome(overflowKey, "/home/overflow")
	if _, ok := lookupWSLZstdHome(firstKey); ok {
		t.Error("expected firstKey to be evicted after reaching maxWSLZstdCacheSize")
	}
	if got, ok := lookupWSLZstdHome(overflowKey); !ok || got != "/home/overflow" {
		t.Errorf("expected overflowKey to be present, got (%q, %v)", got, ok)
	}

	// 3. resolveWSLZstd canceled ctx check on Windows (when wsl.exe exists).
	if runtime.GOOS == "windows" {
		if _, err := resolveWSLZstd(cCtx, "-dc"); !errors.Is(err, context.Canceled) {
			t.Errorf("resolveWSLZstd canceled ctx got %v, want context.Canceled", err)
		}
	}

	// 4. White-box ZstdStreamReader.waitProcess(canceledByClose, ctx==nil) and ZstdStreamWriter.Close process err.
	var nilCtxReader ZstdStreamReader
	nilCtxReader.canceledByClose = true
	nilCtxReader.waitOnce.Do(func() {})
	if err := nilCtxReader.waitProcess(); err != nil {
		t.Errorf("waitProcess(canceledByClose, ctx=nil) got %v, want nil", err)
	}

	exe, exeErr := os.Executable()
	if exeErr != nil {
		t.Fatalf("os.Executable err=%v", exeErr)
	}
	failCmd := exec.Command(exe, "-test.run=^TestHelperProcessExit$")
	failCmd.Env = append(os.Environ(), "FIBC_TEST_EXIT_CODE=1")
	inPipe, pErr := failCmd.StdinPipe()
	if pErr != nil {
		t.Fatalf("StdinPipe err=%v", pErr)
	}
	if sErr := failCmd.Start(); sErr != nil {
		_ = inPipe.Close()
		t.Fatalf("failCmd.Start err=%v", sErr)
	}
	doneCh := make(chan error, 1)
	doneCh <- nil
	_, wCancel := context.WithCancel(context.Background())
	fakeW := &ZstdStreamWriter{
		ctx:     context.Background(),
		cancel:  wCancel,
		cmd:     failCmd,
		stdin:   inPipe,
		errBuf:  &limitedBuffer{cap: maxZstdStderrBytes},
		copyErr: doneCh,
	}
	if cErr := fakeW.Close(); !errors.Is(cErr, ErrInvalidFormat) {
		t.Errorf("ZstdStreamWriter.Close non-zero zstd exit got %v, want ErrInvalidFormat", cErr)
	}
}

func TestSciAndCodecInternalBranches(t *testing.T) {
	t.Parallel()

	// wrapReadErr(nil) == nil, newModReducers(nil) == nil, rem128Preinv extremal branch.
	if err := wrapReadErr(nil); err != nil {
		t.Errorf("wrapReadErr(nil) = %v, want nil", err)
	}
	if rs := newModReducers(nil); rs != nil {
		t.Errorf("newModReducers(nil) = %v, want nil", rs)
	}
	// Trigger r >= d correction in rem128Preinv with normalized d = 2^63 + 1.
	red := newModReducer((uint64(1) << 63) + 1)
	for _, u0 := range []uint64{0, 1, red.d - 1, red.d, math.MaxUint64} {
		got := rem128Preinv(red.d-1, u0, red.d, red.v)
		if got >= red.d {
			t.Fatalf("rem128Preinv returned %d >= %d", got, red.d)
		}
	}

	// hasNonZeroMantPrefix false & pow10Interval exp10 == 0.
	if hasNonZeroMantPrefix([]uint64{0, 0}) {
		t.Error("hasNonZeroMantPrefix([0,0]) expected false")
	}
	p0Lo, p0Hi := pow10Interval(&pow10Table2J, 0, 4)
	if sciFloatCmp(p0Lo, sciFloatOne(4)) != 0 || sciFloatCmp(p0Hi, sciFloatOne(4)) != 0 {
		t.Error("pow10Interval(0) expected (1, 1)")
	}

	// u128.divMod: a < d and k == 64 (shift == 63).
	q0, r0 := (u128{lo: 5}).divMod(u128{lo: 10})
	if q0 != (u128{}) || r0 != (u128{lo: 5}) {
		t.Errorf("divMod(5, 10) = (%+v, %+v)", q0, r0)
	}
	q64, r64 := (u128{hi: 1 << 63, lo: 7}).divMod(u128{hi: 1, lo: 0})
	if q64 != (u128{lo: 1 << 63}) || r64 != (u128{lo: 7}) {
		t.Errorf("divMod(k==64) = (%+v, %+v)", q64, r64)
	}

	// formatSciU128(0, 7) == "0".
	if got := formatSciU128(u128{}, 7); got != "0" {
		t.Errorf("formatSciU128(0) = %q, want 0", got)
	}

	// bigIntFromUint64Slice empty and > 8 limbs (heap path).
	if v0 := bigIntFromUint64Slice(nil); v0.Sign() != 0 {
		t.Errorf("bigIntFromUint64Slice(nil) = %s, want 0", v0)
	}
	limbs10 := make([]uint64, 10)
	limbs10[0] = 0x11
	limbs10[9] = 0x22
	v10 := bigIntFromUint64Slice(limbs10)
	want10 := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(0x22), 9*64), big.NewInt(0x11))
	if v10.Cmp(want10) != 0 {
		t.Errorf("bigIntFromUint64Slice(10 limbs) mismatch")
	}

	// sciFloat.incULP carry overflow.
	sfMax := sciFloat{w: 4, exp2: 100}
	for i := range 4 {
		sfMax.mant[i] = math.MaxUint64
	}
	sfMax.incULP()
	if sfMax.exp2 != 101 || sfMax.mant[3] != (1<<63) || sfMax.mant[0] != 0 {
		t.Errorf("incULP carry overflow got %+v", sfMax)
	}

	// sciFloatCmp all branches (exp2 <, exp2 >, mant <, mant >, equal).
	oneA := sciFloatOne(4)
	oneB := sciFloatOne(4)
	if sciFloatCmp(oneA, oneB) != 0 {
		t.Error("sciFloatCmp equal != 0")
	}
	hiExp := oneA
	hiExp.exp2++
	if sciFloatCmp(oneA, hiExp) != -1 || sciFloatCmp(hiExp, oneA) != 1 {
		t.Error("sciFloatCmp exp2 ordering failed")
	}
	hiMant := oneA
	hiMant.mant[0] = 1
	if sciFloatCmp(oneA, hiMant) != -1 || sciFloatCmp(hiMant, oneA) != 1 {
		t.Error("sciFloatCmp mant ordering failed")
	}

	// sciFloatMulSmall: m=1 (p[w]==0), m=MaxUint64 (sh==64, roundUp).
	if same := sciFloatMulSmall(oneA, 1, false); sciFloatCmp(same, oneA) != 0 {
		t.Errorf("sciFloatMulSmall(1) changed value: %+v", same)
	}
	withLow := sciFloat{w: 4, exp2: 1}
	withLow.mant[3] = math.MaxUint64
	withLow.mant[0] = 3
	bigMul := sciFloatMulSmall(withLow, math.MaxUint64, true)
	if bigMul.exp2 != withLow.exp2+64 || bigMul.mant[3]>>63 != 1 {
		t.Errorf("sciFloatMulSmall(MaxUint64) unexpected %+v", bigMul)
	}

	// floorU128WithFrac: exp2 <= 0, exp2 > 128, exp2 == 128 (sh == 0), exp2 == 64, exp2 == 100.
	sfZeroExp := oneA
	sfZeroExp.exp2 = 0
	if fv, hf, ok := sfZeroExp.floorU128WithFrac(); !ok || !hf || fv != (u128{}) {
		t.Errorf("floorU128WithFrac(exp2=0) got (%+v, %v, %v)", fv, hf, ok)
	}
	sfHugeExp := oneA
	sfHugeExp.exp2 = 129
	if _, _, ok := sfHugeExp.floorU128WithFrac(); ok {
		t.Error("floorU128WithFrac(exp2=129) expected ok=false")
	}
	sf128 := sciFloat{w: 4, exp2: 128}
	sf128.mant[3] = 1 << 63
	sf128.mant[2] = 42
	sf128.mant[0] = 1
	if fv, hf, ok := sf128.floorU128WithFrac(); !ok || !hf || fv != (u128{hi: 1 << 63, lo: 42}) {
		t.Errorf("floorU128WithFrac(exp2=128) got (%+v, %v, %v)", fv, hf, ok)
	}

	// Verify SZ8 tier progression on bitlen=600 (3*10^180 + 5*10^146 + 2^200):
	// tier 1 (128b) = false, tier 2 (256b) = false, tier 3 (512b clamped to 8 limbs) = true.
	val600 := new(big.Int).Add(
		new(big.Int).Mul(big.NewInt(3), pow10BigInt(180)),
		new(big.Int).Mul(big.NewInt(5), pow10BigInt(146)),
	)
	val600.Add(val600, new(big.Int).Lsh(big.NewInt(1), 200))
	be600 := val600.Bytes()
	totalLimbs600 := (len(be600) + 7) / 8
	top600 := make([]uint64, 8)
	for i := range 8 {
		limbIdx := totalLimbs600 - 8 + i
		hiEnd := len(be600) - limbIdx*8
		loStart := max(0, hiEnd-8)
		var v uint64
		for _, b := range be600[loStart:hiEnd] {
			v = (v << 8) | uint64(b)
		}
		top600[i] = v
	}
	bl600 := uint64(val600.BitLen())
	skipped600 := uint64(totalLimbs600 - 8)
	if _, ok := trySciWindow(top600, skipped600, bl600, 128, 4, 34); ok {
		t.Error("expected 128b tier to fail on bitlen=600 half-ULP+2^200")
	}
	if _, ok := trySciWindow(top600, skipped600, bl600, 256, 6, 34); ok {
		t.Error("expected 256b tier to fail on bitlen=600 half-ULP+2^200")
	}
	if _, ok := trySciWindow(top600, skipped600, bl600, 512, 10, 34); !ok {
		t.Error("expected clamped 512b tier to succeed on bitlen=600 half-ULP+2^200")
	}

	// Defensive internal guards in buildWindowBounds / trySciWindow / resolveNormalSciInterval / resolveRolloverSciInterval.
	if _, _, _, ok := buildWindowBounds([]uint64{0, 0}, 0, 128, 128, 4); ok {
		t.Error("buildWindowBounds all-zero topLimbs expected ok=false")
	}
	if _, ok := trySciWindow([]uint64{0, 0}, 0, 128, 128, 4, 7); ok {
		t.Error("trySciWindow all-zero topLimbs expected ok=false")
	}
	if _, ok := resolveNormalSciInterval(oneA, oneA, 1, 4, 7); ok {
		t.Error("resolveNormalSciInterval e < P-1 expected ok=false")
	}
	if _, ok := resolveRolloverSciInterval(oneA, oneA, 1, 4, 7); ok {
		t.Error("resolveRolloverSciInterval eNext < P-1 expected ok=false")
	}
	hugeSF := sciFloat{w: 4, exp2: 200}
	hugeSF.mant[3] = 1 << 63
	if _, ok := resolveNormalSciInterval(hugeSF, hugeSF, 10, 4, 7); ok {
		t.Error("resolveNormalSciInterval overflow floorU128 expected ok=false")
	}
	if _, ok := resolveRolloverSciInterval(hugeSF, hugeSF, 10, 4, 7); ok {
		t.Error("resolveRolloverSciInterval overflow floorU128 expected ok=false")
	}
}
