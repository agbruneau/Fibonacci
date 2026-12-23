//go:build amd64 && !purego

// Package bigfft: native amd64 multi-word arithmetic kernels implemented in
// arith_amd64.s using baseline x86-64 instructions (zero unsafe imports, no
// math/big linkname bindings, zero AVX/AVX-512 requirements). Use -tags purego
// to select the pure-Go math/bits fallback in arith_purego.go.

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
