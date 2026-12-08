//go:build !purego

// Copyright 2010 The Go Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), file arith_decl.go at upstream commit 24d4a6f8daec; the
// three-line notice above is upstream's, and the LICENSE file it names is
// internal/bigfft/LICENSE.
//
// Taken from upstream: the Word alias and the go:linkname declarations of
// addVV, subVV, addVW, subVW, shlVU and addMulVVW.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): the mulAddVWW declaration was dropped, and the
// warning below and the per-declaration comments were added.

// WARNING: This file uses //go:linkname to access unexported functions from
// math/big for performance reasons. This technique is fragile and carries
// several risks:
//
//  1. These internal functions are not part of Go's public API and may change
//     or be removed in future Go versions without notice.
//  2. The function signatures must match exactly; any mismatch can cause
//     runtime panics or memory corruption.
//  3. This approach may break with different Go compilers or build modes.
//
// Risk 1 is smaller than it reads: math/big keeps all six symbols reachable on
// purpose, under a push-style //go:linkname whose comment names
// github.com/remyoudompheng/bigfft among the packages that depend on it
// (checked in go1.27.0, src/math/big/arith_decl.go and arith.go).
//
// If this package fails to compile or behaves unexpectedly after a Go upgrade,
// the linkname declarations below should be reviewed against the current
// math/big implementation. Meanwhile, -tags purego swaps them for the pure-Go
// versions in arith_purego.go (EVAL-21), which CI builds and tests. It stays
// the fallback, not the default: docs/audits/bench-purego-2026-10.txt does
// not show it to be free (ADR-0014 D2).

package bigfft

import (
	"math/big"
	_ "unsafe" // Required for go:linkname
)

// Word is an alias for big.Word, representing a single digit in arbitrary-precision arithmetic.
type Word = big.Word

// The following functions are linked to internal math/big functions for performance.
// They provide low-level vector arithmetic operations used in FFT-based multiplication.
// Each declaration carries //go:noescape (matching stdlib math/big/arith_decl.go)
// so escape analysis knows the assembly kernels do not retain slice pointers
// (PERF-04, ANOM-09).

// addVV computes z = x + y element-wise and returns the carry.
//
//go:noescape
//go:linkname addVV math/big.addVV
func addVV(z, x, y []Word) (c Word)

// subVV computes z = x - y element-wise and returns the borrow.
//
//go:noescape
//go:linkname subVV math/big.subVV
func subVV(z, x, y []Word) (c Word)

// addVW computes z = x + y where y is a single word, and returns the carry.
//
//go:noescape
//go:linkname addVW math/big.addVW
func addVW(z, x []Word, y Word) (c Word)

// subVW computes z = x - y where y is a single word, and returns the borrow.
//
//go:noescape
//go:linkname subVW math/big.subVW
func subVW(z, x []Word, y Word) (c Word)

// shlVU computes z = x << s and returns the shifted-out high bits.
//
//go:noescape
//go:linkname shlVU math/big.shlVU
func shlVU(z, x []Word, s uint) (c Word)

// addMulVVW computes z += x*y element-wise and returns the carry.
//
//go:noescape
//go:linkname addMulVVW math/big.addMulVVW
func addMulVVW(z, x []Word, y Word) (c Word)
