//go:build arm64 && !purego

// Package bigfft: native arm64 multi-word arithmetic kernels implemented in
// arith_arm64.s using baseline ARMv8 integer instructions (zero unsafe imports,
// zero math/big linkname bindings). Use -tags purego to select the pure-Go
// math/bits fallback in arith_purego.go.

package bigfft

//go:noescape
func addVV(z, x, y []Word) (c Word)

//go:noescape
func subVV(z, x, y []Word) (c Word)

//go:noescape
func addVW(z, x []Word, y Word) (c Word)

//go:noescape
func subVW(z, x []Word, y Word) (c Word)

//go:noescape
func shlVU(z, x []Word, s uint) (c Word)

//go:noescape
func shrVU(z, x []Word, s uint) (c Word)

//go:noescape
func addMulVVW(z, x []Word, y Word) (c Word)

//go:noescape
func addSubVV(sum, diff, x, y []Word) (c, b Word)

//go:noescape
func negVV(z, y []Word, borrow Word) (b Word)
