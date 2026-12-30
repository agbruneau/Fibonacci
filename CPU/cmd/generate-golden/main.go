package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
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

const defaultOutDir = "internal/fib/testdata"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) (err error) {
	if stdout == nil {
		stdout = io.Discard
	}
	fs := flag.NewFlagSet("generate-golden", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	outputDir := fs.String("out", defaultOutDir, "Output directory for the golden file")
	if parseErr := fs.Parse(args); parseErr != nil {
		return parseErr
	}

	if *outputDir == defaultOutDir {
		if _, statErr := os.Stat("go.mod"); statErr != nil {
			return fmt.Errorf("default -out %q is module-relative; run from the repository root (no go.mod in working directory): %w", defaultOutDir, statErr)
		}
	}

	absDir, absErr := filepath.Abs(*outputDir)
	if absErr != nil {
		return fmt.Errorf("resolving output directory: %w", absErr)
	}
	if mkErr := os.MkdirAll(absDir, 0o700); mkErr != nil {
		return fmt.Errorf("creating output directory: %w", mkErr)
	}

	root, openErr := os.OpenRoot(absDir)
	if openErr != nil {
		return fmt.Errorf("opening output root: %w", openErr)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("closing output root: %w", cerr)
		}
	}()

	file, fileErr := root.OpenFile("fibonacci_golden.json", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if fileErr != nil {
		return fmt.Errorf("creating output file: %w", fileErr)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("closing output file: %w", cerr)
		}
	}()

	targets := []uint64{
		0, 1, 2, 3, 4, 5, 10, 20, 50, 92, 93, 94, 100,
		128, 256, 512, 1000, 1024,
		2000, 2048, 5000, 8192, 10000,
		50_000, 100_000, 200_000,
	}

	data := make([]GoldenData, 0, len(targets))
	_, _ = fmt.Fprintln(stdout, "Generating binary golden data...")
	for _, n := range targets {
		res := fibBig(n)
		data = append(data, encodeGoldenEntry(n, res))
		_, _ = fmt.Fprintf(stdout, "Generated F(%d) (%d bits)\n", n, res.BitLen())
	}

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if encErr := encoder.Encode(data); encErr != nil {
		return fmt.Errorf("encoding JSON: %w", encErr)
	}

	_, _ = fmt.Fprintf(stdout, "Successfully generated golden file at %s\n", filepath.Join(*outputDir, "fibonacci_golden.json"))
	return nil
}

func encodeGoldenEntry(n uint64, val *big.Int) GoldenData {
	words := val.Bits()
	bitlen := limbsBitLen(words)

	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)

	payload := encodeLimbsLE(words)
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

func limbsBitLen(words []big.Word) uint64 {
	n := len(words)
	if n == 0 {
		return 0
	}
	top := words[n-1]
	idx := uint64((n - 1) & math.MaxInt)
	if bits.UintSize == 64 {
		return idx*64 + uint64(bits.Len64(uint64(top))&0x7f)
	}
	return idx*32 + uint64(bits.Len32(uint32(top&math.MaxUint32))&0x3f)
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
