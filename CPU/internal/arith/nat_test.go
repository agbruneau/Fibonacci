package arith

import (
	"math/big"
	"math/rand"
	"testing"
)

func bigToNat(x *big.Int) Nat {
	if x == nil || x.Sign() == 0 {
		return nil
	}
	b := x.Bytes()
	n := (len(b) + 7) / 8
	out := make(Nat, n)
	for i := 0; i < n; i++ {
		var w uint64
		end := len(b) - i*8
		start := end - 8
		if start < 0 {
			start = 0
		}
		for j := start; j < end; j++ {
			w = (w << 8) | uint64(b[j])
		}
		out[i] = w
	}
	return Trim(out)
}

func natToBig(x Nat) *big.Int {
	x = Trim(x)
	if len(x) == 0 {
		return new(big.Int)
	}
	b := make([]byte, len(x)*8)
	for i, w := range x {
		off := len(b) - (i+1)*8
		b[off+0] = byte(w >> 56)
		b[off+1] = byte(w >> 48)
		b[off+2] = byte(w >> 40)
		b[off+3] = byte(w >> 32)
		b[off+4] = byte(w >> 24)
		b[off+5] = byte(w >> 16)
		b[off+6] = byte(w >> 8)
		b[off+7] = byte(w)
	}
	return new(big.Int).SetBytes(b)
}

func TestNatAliasingAndCapPreservation(t *testing.T) {
	t.Parallel()

	// Trim on nil and zero slices preserves capacity.
	if got := Trim(nil); len(got) != 0 || cap(got) != 0 {
		t.Fatalf("Trim(nil) = (len=%d, cap=%d), want (0, 0)", len(got), cap(got))
	}
	buf := make(Nat, 4, 8)
	if got := Trim(buf); len(got) != 0 || cap(got) != 8 {
		t.Fatalf("Trim(zeros) = (len=%d, cap=%d), want (0, 8)", len(got), cap(got))
	}

	// aliases checks.
	if aliases(nil, nil) || aliases(nil, buf) || aliases(buf, nil) {
		t.Fatal("aliases must be false for nil/zero-cap slices")
	}
	if !aliases(buf, buf[:0]) {
		t.Fatal("aliases(buf, buf[:0]) must be true")
	}
	backing := make(Nat, 8)
	left := backing[0:4:4]
	right := backing[4:8:8]
	if aliases(left, right) {
		t.Fatal("disjoint 3-index slices must not alias")
	}

	// Zero-returning linear ops preserve cap(dst).
	dst := make(Nat, 0, 12)
	if got := Add(dst, nil, nil); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("Add zero cap = %d, want 12", cap(got))
	}
	if got := Sub(dst, Nat{5, 7}, Nat{5, 7}); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("Sub zero cap = %d, want 12", cap(got))
	}
	if got, neg := SubAbs(dst, Nat{9}, Nat{9}); len(got) != 0 || neg || cap(got) != 12 {
		t.Fatalf("SubAbs zero = (len=%d, neg=%v, cap=%d), want (0, false, 12)", len(got), neg, cap(got))
	}
	if got := AddUint64(dst, nil, 0); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("AddUint64 zero cap = %d, want 12", cap(got))
	}
	if got := SubUint64(dst, Nat{7}, 7); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("SubUint64 zero cap = %d, want 12", cap(got))
	}
	if got := Lsh(dst, nil, 17); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("Lsh zero cap = %d, want 12", cap(got))
	}
	if got := Rsh(dst, Nat{1, 2}, 200); len(got) != 0 || cap(got) != 12 {
		t.Fatalf("Rsh past BitLen cap = %d, want 12", cap(got))
	}
}

func TestNatLinearOpsAgainstMathBig(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewSource(12345))
	sizes := []int{0, 1, 2, 3, 4, 5, 8, 17, 64}

	for _, nx := range sizes {
		for _, ny := range sizes {
			x := make(Nat, nx)
			y := make(Nat, ny)
			for i := range x {
				x[i] = rng.Uint64()
			}
			for i := range y {
				y[i] = rng.Uint64()
			}
			x = Trim(x)
			y = Trim(y)
			xb := natToBig(x)
			yb := natToBig(y)

			// Cmp & BitLen & Clone & IsZero
			if got, want := x.Cmp(y), xb.Cmp(yb); got != want {
				t.Fatalf("Cmp mismatch: got %d want %d", got, want)
			}
			if got, want := x.BitLen(), xb.BitLen(); got != want {
				t.Fatalf("BitLen mismatch: got %d want %d", got, want)
			}
			if got, want := x.IsZero(), xb.Sign() == 0; got != want {
				t.Fatalf("IsZero mismatch: got %v want %v", got, want)
			}
			cl := x.Clone()
			if cl.Cmp(x) != 0 {
				t.Fatal("Clone mismatch")
			}
			if len(cl) > 0 && aliases(cl, x) {
				t.Fatal("Clone must not alias source")
			}

			// Add (fresh dst and in-place dst==x)
			sum := Add(nil, x, y)
			if natToBig(sum).Cmp(new(big.Int).Add(xb, yb)) != 0 {
				t.Fatal("Add mismatch")
			}
			xCopy := append(make(Nat, 0, len(x)+2), x...)
			sumIP := Add(xCopy, xCopy, y)
			if natToBig(sumIP).Cmp(new(big.Int).Add(xb, yb)) != 0 {
				t.Fatal("Add in-place mismatch")
			}

			// SubAbs & Sub
			absDiff, neg := SubAbs(nil, x, y)
			wantDiff := new(big.Int).Sub(xb, yb)
			wantNeg := wantDiff.Sign() < 0
			if wantNeg {
				wantDiff.Neg(wantDiff)
			}
			if neg != wantNeg || natToBig(absDiff).Cmp(wantDiff) != 0 {
				t.Fatalf("SubAbs mismatch: neg=%v wantNeg=%v", neg, wantNeg)
			}
			if x.Cmp(y) >= 0 {
				subRes := Sub(nil, x, y)
				if natToBig(subRes).Cmp(new(big.Int).Sub(xb, yb)) != 0 {
					t.Fatal("Sub mismatch")
				}
				xSubIP := x.Clone()
				if natToBig(Sub(xSubIP, xSubIP, y)).Cmp(new(big.Int).Sub(xb, yb)) != 0 {
					t.Fatal("Sub in-place mismatch")
				}
			}
		}
	}

	// Sub panic on x < y
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected Sub(1, 2) to panic")
			}
		}()
		Sub(nil, Nat{1}, Nat{2})
	}()

	// SubUint64 panic on underflow
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected SubUint64(0, 1) to panic")
			}
		}()
		SubUint64(nil, nil, 1)
	}()

	// AddUint64, SubUint64, Lsh, Rsh including in-place and boundary shifts.
	base := Nat{^uint64(0), ^uint64(0), 0x123456789abcdef0}
	baseBig := natToBig(base)
	for _, w := range []uint64{0, 1, ^uint64(0)} {
		gotAddW := AddUint64(nil, base, w)
		wantAddW := new(big.Int).Add(baseBig, new(big.Int).SetUint64(w))
		if natToBig(gotAddW).Cmp(wantAddW) != 0 {
			t.Fatalf("AddUint64(%#x) mismatch", w)
		}
		gotSubW := SubUint64(nil, gotAddW, w)
		if gotSubW.Cmp(base) != 0 {
			t.Fatalf("SubUint64(%#x) round-trip mismatch", w)
		}
	}

	for _, s := range []int{-5, 0, 1, 7, 63, 64, 65, 128, 133, 500} {
		gotLsh := Lsh(nil, base, s)
		var wantLsh *big.Int
		if s <= 0 {
			wantLsh = new(big.Int).Set(baseBig)
		} else {
			wantLsh = new(big.Int).Lsh(baseBig, uint(s))
		}
		if natToBig(gotLsh).Cmp(wantLsh) != 0 {
			t.Fatalf("Lsh(s=%d) mismatch", s)
		}
		// In-place Lsh
		ip := append(make(Nat, 0, len(base)+10), base...)
		if natToBig(Lsh(ip, ip, s)).Cmp(wantLsh) != 0 {
			t.Fatalf("Lsh in-place(s=%d) mismatch", s)
		}

		gotRsh := Rsh(nil, base, s)
		var wantRsh *big.Int
		if s <= 0 {
			wantRsh = new(big.Int).Set(baseBig)
		} else {
			wantRsh = new(big.Int).Rsh(baseBig, uint(s))
		}
		if natToBig(gotRsh).Cmp(wantRsh) != 0 {
			t.Fatalf("Rsh(s=%d) mismatch", s)
		}
		// In-place Rsh
		ipR := base.Clone()
		if natToBig(Rsh(ipR, ipR, s)).Cmp(wantRsh) != 0 {
			t.Fatalf("Rsh in-place(s=%d) mismatch", s)
		}
	}
}
