package arith

import (
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

func fermatModulusBig(n int) *big.Int {
	m := new(big.Int).Lsh(big.NewInt(1), uint(n*limbBits))
	return m.Add(m, big.NewInt(1))
}

func fermatToBigMod(x fermat, n int) *big.Int {
	mod := fermatModulusBig(n)
	v := natToBig(Nat(x))
	return v.Mod(v, mod)
}

func TestFermatRingOps(t *testing.T) {
	t.Parallel()

	eng := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()

	rng := rand.New(rand.NewSource(77777))
	for _, n := range []int{4, 8, 16} {
		mod := fermatModulusBig(n)

		// norm with c=0, c=1, c>1, borrow chain z[0] < c.
		f := make(fermat, n+1)
		f[n] = 3
		fNorm := make(fermat, n+1)
		copy(fNorm, f)
		fNorm.norm()
		if fermatToBigMod(fNorm, n).Cmp(fermatToBigMod(f, n)) != 0 || fNorm[n] > 1 {
			t.Fatalf("n=%d norm(z[0]<c) failed", n)
		}

		// divByPow2 for s in {0, 1, 7, 63}.
		x := make(fermat, n+1)
		for i := range n {
			x[i] = rng.Uint64()
		}
		xBig := fermatToBigMod(x, n)
		for _, s := range []int{0, 1, 7, 63} {
			z := make(fermat, n+1)
			copy(z, x)
			z.divByPow2(s)
			pow := new(big.Int).Lsh(big.NewInt(1), uint(s))
			inv := new(big.Int).ModInverse(pow, mod)
			want := new(big.Int).Mod(new(big.Int).Mul(xBig, inv), mod)
			if fermatToBigMod(z, n).Cmp(want) != 0 {
				t.Fatalf("n=%d divByPow2(%d) mismatch", n, s)
			}
		}

		// Shift for positive, negative, zero, wrapping, > half period.
		shifts := []int{0, 1, 17, 64, 129, -1, -64, -133, n*64 + 7, 2*n*64 + 13}
		for _, k := range shifts {
			z := make(fermat, n+1)
			z.Shift(x, k)
			period := 2 * n * 64
			km := ((k % period) + period) % period
			want := new(big.Int).Lsh(xBig, uint(km))
			want.Mod(want, mod)
			if fermatToBigMod(z, n).Cmp(want) != 0 {
				t.Fatalf("n=%d Shift(%d) mismatch", n, k)
			}
		}

		// ShiftHalf for even and odd k.
		tmp := make(fermat, n+1)
		for _, k := range []int{0, 1, 2, 3, 7, -3} {
			z := make(fermat, n+1)
			z.ShiftHalf(x, k, tmp)
			// Verify (z)^2 == x^2 * 2^k mod (2^(n*64)+1)
			zBig := fermatToBigMod(z, n)
			zSq := new(big.Int).Mod(new(big.Int).Mul(zBig, zBig), mod)
			xSq := new(big.Int).Mod(new(big.Int).Mul(xBig, xBig), mod)
			var wantSq *big.Int
			if k >= 0 {
				wantSq = new(big.Int).Mod(new(big.Int).Lsh(xSq, uint(k)), mod)
			} else {
				inv := new(big.Int).ModInverse(new(big.Int).Lsh(big.NewInt(1), uint(-k)), mod)
				wantSq = new(big.Int).Mod(new(big.Int).Mul(xSq, inv), mod)
			}
			if zSq.Cmp(wantSq) != 0 {
				t.Fatalf("n=%d ShiftHalf(%d) square check mismatch", n, k)
			}
		}

		// twistChunkIntoFermat: normal, wrapped, fallback (len > n or neg shift).
		for _, clen := range []int{0, 1, n - 1, n, n + 1} {
			chunk := makePatternNat(clen, uint64(clen+10))
			cBig := natToBig(chunk)
			for _, shift := range []int{0, 7, 64, (n-1)*64 + 13, n*64 + 5} {
				dst := make(fermat, n+1)
				twistChunkIntoFermat(dst, chunk, n, shift, nil, eng.pools)
				want := new(big.Int).Mod(new(big.Int).Lsh(cBig, uint(shift)), mod)
				if fermatToBigMod(dst, n).Cmp(want) != 0 {
					t.Fatalf("n=%d twistChunk(clen=%d, shift=%d) mismatch", n, clen, shift)
				}
			}
		}

		// Add, Sub, fermatAddSub (including sum == x aliasing).
		y := make(fermat, n+1)
		for i := range n {
			y[i] = rng.Uint64()
		}
		yBig := fermatToBigMod(y, n)
		wantSum := new(big.Int).Mod(new(big.Int).Add(xBig, yBig), mod)
		wantDiff := new(big.Int).Mod(new(big.Int).Sub(xBig, yBig), mod)

		sum := make(fermat, n+1)
		diff := make(fermat, n+1)
		sum.Add(x, y)
		diff.Sub(x, y)
		if fermatToBigMod(sum, n).Cmp(wantSum) != 0 || fermatToBigMod(diff, n).Cmp(wantDiff) != 0 {
			t.Fatalf("n=%d Add/Sub mismatch", n)
		}

		aliasSum := make(fermat, n+1)
		copy(aliasSum, x)
		aliasDiff := make(fermat, n+1)
		fermatAddSub(aliasSum, aliasDiff, aliasSum, y, &eng.arithOps)
		if fermatToBigMod(aliasSum, n).Cmp(wantSum) != 0 || fermatToBigMod(aliasDiff, n).Cmp(wantDiff) != 0 {
			t.Fatalf("n=%d fermatAddSub(sum==x) mismatch", n)
		}

		// reduceTo valid folding and post-condition panic on len(src) > 2*n+1.
		prod := new(big.Int).Mul(xBig, yBig)
		prodF := make(fermat, 2*n+1)
		copy(prodF, bigToNat(prod))
		redDst := make(fermat, n+1)
		reduceTo(redDst, prodF, n, "Mul")
		if fermatToBigMod(redDst, n).Cmp(new(big.Int).Mod(prod, mod)) != 0 {
			t.Fatalf("n=%d reduceTo mismatch", n)
		}

		func() {
			defer func() {
				r := recover()
				if r != "len(z) > 2n+1" {
					t.Fatalf("expected panic \"len(z) > 2n+1\", got %v", r)
				}
			}()
			tooLong := make(fermat, 2*n+2)
			reduceTo(redDst, tooLong, n, "Mul")
		}()

		// negateFermat including 0, normal, and 2^(n*64) (x[n]==1).
		for _, tc := range []fermat{
			make(fermat, n+1),
			x,
			func() fermat { f1 := make(fermat, n+1); f1[n] = 1; return f1 }(),
		} {
			negDst := make(fermat, n+1)
			negateFermat(negDst, tc)
			tcB := fermatToBigMod(tc, n)
			wantNeg := new(big.Int).Mod(new(big.Int).Neg(tcB), mod)
			if fermatToBigMod(negDst, n).Cmp(wantNeg) != 0 {
				t.Fatalf("n=%d negateFermat mismatch", n)
			}
		}
	}
}

func TestFermatRecursiveNegacyclicAndBumpRace(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{
		Workers:            4,
		FermatRecThreshold: 16,
	})
	defer eng.Close()

	rng := rand.New(rand.NewSource(991))
	for _, n := range []int{8, 32, 64, 128, 256, 257, 4096} {
		mod := fermatModulusBig(n)
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		for i := range n {
			x[i] = rng.Uint64()
			y[i] = rng.Uint64()
		}
		xBig := fermatToBigMod(x, n)
		yBig := fermatToBigMod(y, n)
		wantMul := new(big.Int).Mod(new(big.Int).Mul(xBig, yBig), mod)
		wantSqr := new(big.Int).Mod(new(big.Int).Mul(xBig, xBig), mod)

		ba := eng.AcquireBump(EstimateTransformBumpCapacity(4 * n))
		scratch := fermat(make([]uint64, 2*n+2))
		dstMul := make(fermat, n+1)
		if err := scratch.mulToWithBump(dstMul, x, y, eng, ba, nil); err != nil {
			t.Fatalf("n=%d mulToWithBump error: %v", n, err)
		}
		if fermatToBigMod(dstMul, n).Cmp(wantMul) != 0 {
			t.Fatalf("n=%d mulToWithBump mismatch", n)
		}
		dstSqr := make(fermat, n+1)
		if err := scratch.sqrToWithBump(dstSqr, x, eng, ba, nil); err != nil {
			t.Fatalf("n=%d sqrToWithBump error: %v", n, err)
		}
		if fermatToBigMod(dstSqr, n).Cmp(wantSqr) != 0 {
			t.Fatalf("n=%d sqrToWithBump mismatch", n)
		}
		// Zero operand leaf check on fermatLeafMul / fermatLeafSqr.
		zeroF := make(fermat, n+1)
		if err := scratch.mulToWithBump(dstMul, zeroF, y, eng, ba, nil); err != nil || !Nat(dstMul).IsZero() {
			t.Fatalf("n=%d zero mulToWithBump err=%v", n, err)
		}
		if err := scratch.sqrToWithBump(dstSqr, zeroF, eng, ba, nil); err != nil || !Nat(dstSqr).IsZero() {
			t.Fatalf("n=%d zero sqrToWithBump err=%v", n, err)
		}
		ba.Release()
	}

	// Concurrent negacyclic calls under -race with x[n] == 1 edge case.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			lrng := rand.New(rand.NewSource(seed))
			n := 64
			mod := fermatModulusBig(n)
			a := make(fermat, n+1)
			b := make(fermat, n+1)
			for i := range n {
				a[i] = lrng.Uint64()
				b[i] = lrng.Uint64()
			}
			a[n] = 1
			ba := eng.AcquireBump(EstimateTransformBumpCapacity(4 * n))
			defer ba.Release()
			sc := fermat(make([]uint64, 2*n+2))
			out := make(fermat, n+1)
			if err := sc.mulToWithBump(out, a, b, eng, ba, nil); err != nil {
				t.Errorf("concurrent mulToWithBump error: %v", err)
				return
			}
			want := new(big.Int).Mod(new(big.Int).Mul(fermatToBigMod(a, n), fermatToBigMod(b, n)), mod)
			if fermatToBigMod(out, n).Cmp(want) != 0 {
				t.Errorf("concurrent mulToWithBump mismatch")
			}
		}(int64(2000 + g))
	}
	wg.Wait()

	// Exercise fermatLeafMul/Sqr with eng==nil and short scratch, plus cyclic x[n]==1 normalization.
	xSmall := fermat{7, 0, 0, 0, 0}
	ySmall := fermat{9, 0, 0, 0, 0}
	outSmall := make(fermat, 5)
	if err := fermat(nil).mulToWithBump(outSmall, xSmall, ySmall, nil, nil, nil); err != nil || outSmall[0] != 63 {
		t.Fatalf("nil-eng mulToWithBump err=%v out=%v", err, outSmall)
	}
	if err := fermat(nil).sqrToWithBump(outSmall, xSmall, nil, nil, nil); err != nil || outSmall[0] != 49 {
		t.Fatalf("nil-eng sqrToWithBump err=%v out=%v", err, outSmall)
	}
	c257a := make(fermat, 258)
	c257a[257] = 1
	c257b := make(fermat, 258)
	c257b[0] = 5
	out257 := make(fermat, 258)
	ba257 := eng.AcquireBump(EstimateTransformBumpCapacity(1024))
	if err := fermat(nil).mulToWithBump(out257, c257a, c257b, eng, ba257, nil); err != nil {
		t.Fatalf("c257 x[n]==1 mul err=%v", err)
	}
	if err := fermat(nil).sqrToWithBump(out257, c257a, eng, ba257, nil); err != nil || out257[0] != 1 {
		t.Fatalf("c257 x[n]==1 sqr err=%v out0=%d", err, out257[0])
	}
	ba257.Release()
}
