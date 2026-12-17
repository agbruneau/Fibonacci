// See doc.go for the package-level overview, in particular the
// "Independent oracle" rationale for the fibBig/calculateSmall duplication.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
)

// GoldenData represents a single canonical binary test case in the golden file.
// No base-10 representation is stored: HexLE carries the normalized little-endian
// 64-bit limb payload of F(N), and FIBCSHA256 pins the SHA-256 digest of the
// complete canonical FIBC v1 frame (24-byte LE header + payload).
type GoldenData struct {
	N          uint64 `json:"n"`
	Bitlen     uint64 `json:"bitlen"`
	FIBCSHA256 string `json:"fibc_sha256"`
	HexLE      string `json:"hex_le"`
}

// main writes precomputed Fibonacci values for selected indices to the output
// directory.
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// defaultOutDir is the module-relative output directory used when -out is not
// overridden. It only resolves correctly from the repository root.
const defaultOutDir = "internal/fibonacci/testdata"

// run holds the program body so that deferred cleanup (notably file.Close,
// whose error is now surfaced) executes on every error path, which os.Exit in
// main would otherwise skip.
func run() (err error) {
	outputDir := flag.String("out", defaultOutDir, "Output directory for the golden file")
	flag.Parse()

	if *outputDir == defaultOutDir {
		if _, statErr := os.Stat("go.mod"); statErr != nil {
			return fmt.Errorf("default -out %q is module-relative; run from the repository root (no go.mod in working directory): %w", defaultOutDir, statErr)
		}
	}

	if mkErr := os.MkdirAll(*outputDir, 0o700); mkErr != nil {
		return fmt.Errorf("creating output directory: %w", mkErr)
	}

	filename := filepath.Join(*outputDir, "fibonacci_golden.json")
	file, err := os.OpenFile(filename, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- path comes from the -out flag (single-user build tool)
	if err != nil {
		return fmt.Errorf("creating output file: %w", err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("closing output file: %w", cerr)
		}
	}()

	// Targets cover three regimes (ADR-0004 §B5):
	//   - Small: edge cases + early indices.
	//   - Medium: 1k..10k, schoolbook + Karatsuba.
	//   - Large: 50k..200k.
	targets := []uint64{
		0, 1, 2, 3, 4, 5, 10, 20, 50, 92, 93, 94, 100,
		128, 256, 512, 1000, 1024,
		2000, 2048, 5000, 8192, 10000,
		50_000, 100_000, 200_000,
	}

	data := make([]GoldenData, 0, len(targets))

	fmt.Println("Generating binary golden data...")

	for _, n := range targets {
		res := fibBig(n)
		data = append(data, encodeGoldenEntry(n, res))
		fmt.Printf("Generated F(%d) (%d bits)\n", n, res.BitLen())
	}

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if encErr := encoder.Encode(data); encErr != nil {
		return fmt.Errorf("encoding JSON: %w", encErr)
	}

	fmt.Printf("Successfully generated golden file at %s\n", filename)
	return nil
}

// encodeGoldenEntry builds a canonical binary GoldenData entry independently
// using only Go's standard library (zero internal package imports).
func encodeGoldenEntry(n uint64, val *big.Int) GoldenData {
	bl := val.BitLen()
	if bl < 0 {
		bl = 0
	}
	bitlen := uint64(bl)

	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)

	payload := encodeLimbsLE(val.Bits())
	sum := sha256.New()
	_, _ = sum.Write(hdr[:])
	_, _ = sum.Write(payload)

	return GoldenData{
		N:          n,
		Bitlen:     bitlen,
		FIBCSHA256: hex.EncodeToString(sum.Sum(nil)),
		HexLE:      hex.EncodeToString(payload),
	}
}

func encodeLimbsLE(words []big.Word) []byte {
	if len(words) == 0 {
		return nil
	}
	if bits.UintSize == 64 {
		out := make([]byte, len(words)*8)
		for i, w := range words {
			binary.LittleEndian.PutUint64(out[i*8:(i+1)*8], uint64(w))
		}
		return out
	}
	limbs := (len(words) + 1) / 2
	out := make([]byte, limbs*8)
	for i := range limbs {
		v := uint64(words[2*i])
		if 2*i+1 < len(words) {
			v |= uint64(words[2*i+1]) << 32
		}
		binary.LittleEndian.PutUint64(out[i*8:(i+1)*8], v)
	}
	return out
}

// fibBig calculates the nth Fibonacci number using math/big (iterative
// implementation). It serves as the ground-truth oracle for the golden
// test data in internal/fibonacci/testdata/fibonacci_golden.json.
//
// P2-04: this is an intentional duplicate of internal/fibonacci.calculateSmall.
func fibBig(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	if n == 1 {
		return big.NewInt(1)
	}

	a := big.NewInt(0)
	b := big.NewInt(1)

	for i := uint64(2); i <= n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return b
}
