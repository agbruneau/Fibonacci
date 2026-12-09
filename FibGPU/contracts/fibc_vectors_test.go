package contracts_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"
)

type goldenVectorMeta struct {
	File     string `json:"file"`
	N        uint64 `json:"n"`
	Bitlen   uint64 `json:"bitlen"`
	NumLimbs uint64 `json:"num_limbs"`
	ByteLen  int    `json:"byte_len"`
	SHA256   string `json:"sha256"`
	Sci      string `json:"sci"`
}

func exactFibBig(n uint64) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func TestGoldenFIBCVectors(t *testing.T) {
	t.Parallel()

	rawJSON, err := os.ReadFile("vectors.json")
	if err != nil {
		t.Fatalf("read vectors.json: %v", err)
	}
	var vectors []goldenVectorMeta
	if uErr := json.Unmarshal(rawJSON, &vectors); uErr != nil {
		t.Fatalf("unmarshal vectors.json: %v", uErr)
	}
	if len(vectors) != 6 {
		t.Fatalf("expected 6 golden vectors, got %d", len(vectors))
	}

	// Independent hardcoded PRD 4.1 digests so vectors.json cannot drift silently.
	prdDigests := map[uint64]string{
		0:  "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a",
		1:  "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9",
		2:  "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e",
		10: "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b",
		93: "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c",
		94: "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc",
	}

	for _, vec := range vectors {
		data, rErr := os.ReadFile(filepath.Clean(vec.File))
		if rErr != nil {
			t.Fatalf("read %s: %v", vec.File, rErr)
		}
		if len(data) != vec.ByteLen {
			t.Fatalf("%s len = %d, want %d", vec.File, len(data), vec.ByteLen)
		}
		sum := sha256.Sum256(data)
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != vec.SHA256 {
			t.Errorf("%s sha256 = %s, want %s", vec.File, gotHex, vec.SHA256)
		}
		if wantPRD, ok := prdDigests[vec.N]; !ok || gotHex != wantPRD {
			t.Errorf("%s sha256 = %s, want PRD 4.1 digest %s", vec.File, gotHex, wantPRD)
		}

		if string(data[0:4]) != "FIBC" || binary.LittleEndian.Uint32(data[4:8]) != 1 {
			t.Errorf("%s bad header magic/version", vec.File)
		}
		gotN := binary.LittleEndian.Uint64(data[8:16])
		gotBitlen := binary.LittleEndian.Uint64(data[16:24])
		if gotN != vec.N || gotBitlen != vec.Bitlen {
			t.Errorf("%s header (n=%d, bitlen=%d), want (%d, %d)", vec.File, gotN, gotBitlen, vec.N, vec.Bitlen)
		}

		// Reconstruct integer from little-endian uint64 limbs and compare against exact Fibonacci.
		reconstructed := new(big.Int)
		word := new(big.Int)
		for i := int(vec.NumLimbs) - 1; i >= 0; i-- {
			off := 24 + 8*i
			limb := binary.LittleEndian.Uint64(data[off : off+8])
			reconstructed.Lsh(reconstructed, 64)
			word.SetUint64(limb)
			reconstructed.Add(reconstructed, word)
		}
		wantVal := exactFibBig(vec.N)
		if reconstructed.Cmp(wantVal) != 0 {
			t.Errorf("%s reconstructed F(%d) mismatch (bitlen=%d, want %d)", vec.File, vec.N, reconstructed.BitLen(), wantVal.BitLen())
		}
		if vec.Sci == "" {
			t.Errorf("%s missing expected sci notation", vec.File)
		}
	}
}
