// Package fibc implements streaming validation and canonical binary codecs for
// FIBC v1, FIBS v1, and FIBM v1 Fibonacci files, O(1) top-limb scientific
// notation formatting, and direct zero-shell zstd subprocess streaming.
//
// # Canonical Binary Formats (ADR-0001, GM-STREAM-04..06)
//
// All multi-byte integers are little-endian and all validation passes enforce
// strict canonical bounds and reject truncated or trailing bytes:
//
//   - FIBC v1 ([Magic] "FIBC", 24-byte header): version (uint32=1), n (uint64),
//     bitlen (uint64) with bitlen == 0 iff n == 0, followed by L = ceil(bitlen/64)
//     uint64 limbs whose top limb is non-zero with exact bit length. Supports
//     single-frame ([ValidateFIBCFrame]), concatenated multi-frame
//     ([ValidateFIBCStream], [ValidateFIBCStreamWithHeaderCheck]), and O(1)
//     random-access top-window reads ([ReadTopWindow]). SHA-256 covers the
//     24-byte header and all limbs.
//   - FIBS v1 ([FIBSMagic] "FIBS", 32-byte header): version (uint16=1),
//     precision in [1, 34], flags (required 0x06 plus 0x01 iff precision >= 19),
//     inclusive [start..end] range, mantissa_bytes (8 or 16), block_terms (64),
//     and 48-bit start_exp10 (< 2^40, 0 iff start <= 6), followed by 64-term
//     delta blocks (uint64 delta_exp10_mask + canonical mantissas in
//     [10^(P-1), 10^P - 1] with q_0 == 0 and cumulative exp10 < 2^40), ending
//     with a 32-byte SHA-256 footer over header + blocks ([ValidateFIBS]).
//   - FIBM v1 ([FIBMMagic] "FIBM", 32-byte header): version (uint16=1),
//     word_bytes (4 or 8), modulus_id in [0..4], inclusive [start..end] range,
//     and modulus_value satisfying the strict (modulus_id, modulus_value,
//     word_bytes) bijection, followed by canonical little-endian residues
//     (< M, or packed dual 32-bit CRT halves < 10^9+7 and < 998244353), ending
//     with a 32-byte SHA-256 footer over header + residues ([ValidateFIBM]).
//
// # O(1) Scientific Notation and Zero-Shell Zstd Streaming
//
// [FormatSciFromSeeker] and [FormatScientificFromTopLimbs] compute canonical
// half-to-even scientific notation at precision P in [1, 34] from at most 8 top
// limbs using exact integer / directed-rounding interval arithmetic, with zero
// float64 and zero full base-10 conversion.
//
// [OpenZstdReader], [NewZstdWriter], [AnalyzeAutoWithHeaderCheck], and
// [ValidateFIBCStreamAuto] detect RFC 8878 zstd frames ([ZstdMagic]) and invoke
// zstd directly via os/exec (or wsl.exe -e /usr/bin/env on Windows) with zero
// shell interpolation.
//
// # Sentinel Error Taxonomy
//
//   - [ErrInvalidFormat]: malformed headers, bad magic/version, truncated or
//     trailing bytes, non-canonical values, SHA-256 mismatches, nil I/O
//     handles, or corrupt zstd streams.
//   - [ErrZstdUnavailable]: zstd executable (or WSL2 fallback on Windows) is
//     missing or cannot be started.
//   - [ErrReadIO]: non-EOF underlying read or seek I/O failures (preserving
//     classified sentinels and context errors without double-wrapping).
//   - [ErrInvalidPrecision]: scientific precision outside [1, 34].
//   - [context.Canceled] / [context.DeadlineExceeded]: returned directly on
//     cancellation or deadline expiration.
//
// # Guarantees and Concurrency Contract
//
// Package fibc is a pure leaf package depending solely on the Go standard
// library (zero third-party dependencies), strictly local (0 CU), and operates
// in O(1) bounded memory independent of stream size. All exported streaming
// validators are stateless across calls and safe for concurrent use on distinct
// streams. Passing a nil context.Context defaults to context.Background().
package fibc
