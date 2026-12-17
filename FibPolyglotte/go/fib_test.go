// Seam 1 : la bibliothèque binaire pure. Les attendus viennent de l'oracle canonique (contracts/oracle.fibc) ou de faits mathématiques.
package fib_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"fib"
)

var (
	oracleOnce   sync.Once
	cachedFrames []fib.FIBCFrame
	cachedTerms  []*big.Int
	cachedErr    error
)

var algos = []string{"iterative", "matrix", "fast"}

// loadOracle lit contracts/oracle.fibc (2 001 trames « FIBC » v1 : F(0) … F(2000)) sans recalculer aucun terme.
func loadOracle(t *testing.T) ([]fib.FIBCFrame, []*big.Int) {
	t.Helper()
	oracleOnce.Do(func() {
		f, err := os.Open(filepath.Join("..", "contracts", "oracle.fibc"))
		if err != nil {
			cachedErr = fmt.Errorf("oracle.fibc illisible : %v", err)
			return
		}
		defer f.Close()
		frames, err := fib.DecodeFIBCStream(f)
		if err != nil {
			cachedErr = fmt.Errorf("oracle.fibc invalide : %v", err)
			return
		}
		if len(frames) != 2001 {
			cachedErr = fmt.Errorf("oracle.fibc : %d trames, attendu 2001", len(frames))
			return
		}
		terms := make([]*big.Int, len(frames))
		for i, fr := range frames {
			if fr.N != uint64(i) {
				cachedErr = fmt.Errorf("oracle.fibc : indice %d à la position %d", fr.N, i)
				return
			}
			if (fr.BitLen == 0) != (i == 0) {
				cachedErr = fmt.Errorf("oracle.fibc : invariant bitlen==0 ssi n==0 violé à n=%d", i)
				return
			}
			terms[i] = fr.BigInt()
		}
		if frames[2000].BitLen != 1388 {
			cachedErr = fmt.Errorf("oracle.fibc : F(2000) a %d bits, attendu 1388", frames[2000].BitLen)
			return
		}
		cachedFrames = frames
		cachedTerms = terms
	})
	if cachedErr != nil {
		t.Fatal(cachedErr)
	}
	return cachedFrames, cachedTerms
}

func oracle(t *testing.T) []*big.Int {
	t.Helper()
	_, terms := loadOracle(t)
	return terms
}

func oracleFrames(t *testing.T) []fib.FIBCFrame {
	t.Helper()
	frames, _ := loadOracle(t)
	return frames
}

func mustFib(t *testing.T, n int, algo string) *big.Int {
	t.Helper()
	got, err := fib.Fib(n, algo)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustFibList(t *testing.T, n int) [][]uint64 {
	t.Helper()
	list, err := fib.FibList(n)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != n+1 {
		t.Fatalf("FibList(%d) a %d termes, attendu %d", n, len(list), n+1)
	}
	return list
}

func check(t *testing.T, n int, algo string) {
	t.Helper()
	want := oracle(t)[n]
	got := mustFib(t, n, algo)
	if got.Cmp(want) != 0 {
		t.Errorf("Fib(%d, %s) diffère de l'oracle (bitLen=%d vs %d)", n, algo, got.BitLen(), want.BitLen())
	}
}

// BIB-01 à BIB-04 : les premiers termes par l'itératif.
func TestBIB01a04_IterativePremiersTermes(t *testing.T) {
	for _, c := range []struct {
		id string
		n  int
	}{{"BIB-01", 0}, {"BIB-02", 1}, {"BIB-03", 2}, {"BIB-04", 10}} {
		t.Run(fmt.Sprintf("%s : Fib(%d, iterative) vaut le terme de l'oracle", c.id, c.n), func(t *testing.T) {
			check(t, c.n, "iterative")
		})
	}
}

// BIB-05 à BIB-07 : chaque algorithme égale l'oracle de 0 à 2000 (franchit int64 et uint64 aux indices 92..94).
func TestBIB05a07_BalayageContreOracle(t *testing.T) {
	oracle(t)
	for _, c := range []struct{ id, algo string }{{"BIB-05", "iterative"}, {"BIB-06", "fast"}, {"BIB-07", "matrix"}} {
		for n := 0; n <= 2000; n++ {
			t.Run(fmt.Sprintf("%s : Fib(%d, %s) vaut le terme de l'oracle", c.id, n, c.algo), func(t *testing.T) {
				check(t, n, c.algo)
			})
		}
	}
}

// BIB-08 : les trois algorithmes rendent le même terme pour n = 100 000, qui compte 69 424 bits.
func TestBIB08_LesAlgorithmesConcordentA100000(t *testing.T) {
	reference := mustFib(t, 100000, "iterative")
	t.Run("BIB-08 : Fib(100000, iterative) compte 69424 bits", func(t *testing.T) {
		if got := reference.BitLen(); got != 69424 {
			t.Errorf("Fib(100000, iterative) compte %d bits, attendu 69424", got)
		}
	})
	for _, algo := range []string{"matrix", "fast"} {
		t.Run(fmt.Sprintf("BIB-08 : Fib(100000, %s) égale Fib(100000, iterative)", algo), func(t *testing.T) {
			if got := mustFib(t, 100000, algo); got.Cmp(reference) != 0 {
				t.Errorf("Fib(100000, %s) diffère de Fib(100000, iterative)", algo)
			}
		})
	}
}

// BIB-09 : identité de Cassini, F(n-1)·F(n+1) - F(n)² = (-1)^n, pour n = 100 000.
func TestBIB09_CassiniAutourDe100000(t *testing.T) {
	for _, algo := range algos {
		t.Run(fmt.Sprintf("BIB-09 : %s respecte l'identité de Cassini à n = 100 000", algo), func(t *testing.T) {
			before, at, after := mustFib(t, 99999, algo), mustFib(t, 100000, algo), mustFib(t, 100001, algo)
			cassini := new(big.Int).Mul(before, after)
			cassini.Sub(cassini, new(big.Int).Mul(at, at))
			if cassini.Cmp(big.NewInt(1)) != 0 {
				t.Errorf("F(99999)·F(100001) - F(100000)² = %d, attendu 1", cassini.Int64())
			}
		})
	}
}

// BIB-10 à BIB-12 : FibList(n) et StreamFibRange(0, n) égalent les trames binaires de l'oracle.
func TestBIB10a12_FibListEgaleLOracle(t *testing.T) {
	frames := oracleFrames(t)
	for _, c := range []struct {
		id string
		n  int
	}{{"BIB-10", 0}, {"BIB-11", 1}, {"BIB-12", 2000}} {
		t.Run(fmt.Sprintf("%s : FibList(%d) vaut les %d premiers termes de l'oracle", c.id, c.n, c.n+1), func(t *testing.T) {
			got := mustFibList(t, c.n)
			for i := 0; i <= c.n; i++ {
				if !slices.Equal(got[i], frames[i].Limbs) {
					t.Fatalf("FibList(%d)[%d] diffère de l'oracle", c.n, i)
				}
			}
		})
	}
}

// PERF-GO-1 : garde de FibList / StreamFibRange binaire au-delà de l'oracle, et de FibPair sur plages décalées A..B.
func TestPERFGO1_FibListEtPlageAuDelaDeLOracle(t *testing.T) {
	t.Run("PERF-GO-1 : FibList(10000) égale Fib(k, fast) en binaire pour chaque k", func(t *testing.T) {
		list := mustFibList(t, 10000)
		for k, limbs := range list {
			want := mustFib(t, k, "fast")
			got := fib.FIBCFrame{N: uint64(k), BitLen: fib.BitLenWords(limbs), Limbs: limbs}.BigInt()
			if got.Cmp(want) != 0 {
				t.Fatalf("FibList(10000)[%d] diffère de Fib(%d, fast)", k, k)
			}
		}
	})

	t.Run("PERF-GO-1 : FibPair et StreamFibRange(start, end) concordent avec Fib(k, fast)", func(t *testing.T) {
		for _, start := range []int{0, 1, 2, 10, 93, 94, 500, 1023, 1024, 10000} {
			a, b, err := fib.FibPair(start)
			if err != nil {
				t.Fatalf("FibPair(%d) : %v", start, err)
			}
			if a.Cmp(mustFib(t, start, "fast")) != 0 || b.Cmp(mustFib(t, start+1, "fast")) != 0 {
				t.Fatalf("FibPair(%d) diffère de (Fib(%d), Fib(%d))", start, start, start+1)
			}
		}
		var seen []uint64
		err := fib.StreamFibRange(500, 600, func(n uint64, limbs []uint64, bitLen uint64) error {
			seen = append(seen, n)
			want := mustFib(t, int(n), "fast")
			if bitLen != uint64(want.BitLen()) {
				return fmt.Errorf("n=%d : bitLen=%d, attendu %d", n, bitLen, want.BitLen())
			}
			got := fib.FIBCFrame{N: n, BitLen: bitLen, Limbs: limbs}.BigInt()
			if got.Cmp(want) != 0 {
				return fmt.Errorf("n=%d : valeur divergente", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(seen) != 101 || seen[0] != 500 || seen[100] != 600 {
			t.Fatalf("StreamFibRange(500, 600) : %d termes (%d..%d)", len(seen), seen[0], seen[len(seen)-1])
		}
	})
}

// PERF-GO-2 : garde de la réserve de limbes binaires de FibList pour n de 0 à 300.
func TestPERFGO2_FibListReserveDeLimbes(t *testing.T) {
	frames := oracleFrames(t)
	for n := 0; n <= 300; n++ {
		t.Run(fmt.Sprintf("PERF-GO-2 : le dernier terme de FibList(%d) vaut celui de l'oracle", n), func(t *testing.T) {
			if got := mustFibList(t, n)[n]; !slices.Equal(got, frames[n].Limbs) {
				t.Errorf("FibList(%d)[%d] diffère de l'oracle", n, n)
			}
		})
	}
}

const (
	maxAllocsIterative = 4
	maxAllocsStream    = 2
	maxAllocsFibList   = 4
	allocsRuns         = 20
)

// PERF-GO-3 : garde de l'optimisation d'iterative (addition sur place) : pas d'allocation par pas.
func TestPERFGO3_IterativeNAllouePasParPas(t *testing.T) {
	t.Run(fmt.Sprintf("PERF-GO-3 : Fib(20000, iterative) alloue au plus %d fois", maxAllocsIterative), func(t *testing.T) {
		if got := testing.AllocsPerRun(allocsRuns, func() { mustFib(t, 20000, "iterative") }); got > maxAllocsIterative {
			t.Errorf("Fib(20000, iterative) alloue %v fois, attendu %d au plus", got, maxAllocsIterative)
		}
	})
}

// PERF-GO-4 : garde de StreamFibRange (2 tampons roulants, 0 alloc par terme) et FibList binaire (slab contigu).
func TestPERFGO4_StreamEtFibListNAllouentPasParPas(t *testing.T) {
	t.Run(fmt.Sprintf("PERF-GO-4 : StreamFibRange(0, 5000) alloue au plus %d fois", maxAllocsStream), func(t *testing.T) {
		noop := func(uint64, []uint64, uint64) error { return nil }
		if got := testing.AllocsPerRun(allocsRuns, func() {
			if err := fib.StreamFibRange(0, 5000, noop); err != nil {
				t.Fatal(err)
			}
		}); got > maxAllocsStream {
			t.Errorf("StreamFibRange(0, 5000) alloue %v fois, attendu %d au plus", got, maxAllocsStream)
		}
	})
	t.Run(fmt.Sprintf("PERF-GO-4 : FibList(5000) alloue au plus %d fois", maxAllocsFibList), func(t *testing.T) {
		if got := testing.AllocsPerRun(allocsRuns, func() { mustFibList(t, 5000) }); got > maxAllocsFibList {
			t.Errorf("FibList(5000) alloue %v fois, attendu %d au plus", got, maxAllocsFibList)
		}
	})
}

// BIB-13 : Fib refuse tout nom qui n'est pas exactement iterative, matrix ou fast.
func TestBIB13_AlgorithmeInconnuEstRefuse(t *testing.T) {
	for _, algo := range []string{"all", "bogus", "", "FAST"} {
		t.Run(fmt.Sprintf("BIB-13 : Fib(5, %q) est refusé", algo), func(t *testing.T) {
			if got, err := fib.Fib(5, algo); err == nil {
				t.Errorf("Fib(5, %q) = %v, attendu une erreur", algo, got)
			}
		})
	}
}

// BIB-14 : les indices négatifs et plages inversées sont refusés.
func TestBIB14_IndiceNegatifEstRefuse(t *testing.T) {
	for _, algo := range algos {
		t.Run(fmt.Sprintf("BIB-14 : Fib(-1, %s) est refusé", algo), func(t *testing.T) {
			if got, err := fib.Fib(-1, algo); err == nil {
				t.Errorf("Fib(-1, %s) = %v, attendu une erreur", algo, got)
			}
		})
	}
	t.Run("BIB-14 : FibPair(-1), FibList(-1) et StreamFibRange invalides sont refusés", func(t *testing.T) {
		if _, _, err := fib.FibPair(-1); err == nil {
			t.Error("FibPair(-1) réussi, attendu une erreur")
		}
		if _, err := fib.FibList(-1); err == nil {
			t.Error("FibList(-1) réussi, attendu une erreur")
		}
		if err := fib.StreamFibRange(-1, 5, func(uint64, []uint64, uint64) error { return nil }); err == nil {
			t.Error("StreamFibRange(-1, 5) réussi, attendu une erreur")
		}
		if err := fib.StreamFibRange(10, 5, func(uint64, []uint64, uint64) error { return nil }); err == nil {
			t.Error("StreamFibRange(10, 5) réussi, attendu une erreur")
		}
	})
}

type errAfterWriter struct {
	limit int
	wrote int
	err   error
}

func (w *errAfterWriter) Write(p []byte) (int, error) {
	if w.wrote+len(p) > w.limit {
		rem := max(w.limit-w.wrote, 0)
		w.wrote += rem
		return rem, w.err
	}
	w.wrote += len(p)
	return len(p), nil
}

type chunkCounter struct {
	buf    bytes.Buffer
	chunks int
}

func (c *chunkCounter) Write(p []byte) (int, error) {
	c.chunks++
	return c.buf.Write(p)
}

// PERF-GO-14 : garde du format binaire canonique « FIBC » v1 (encodage/décodage, streaming 64 Kio, rejets).
func TestPERFGO14_FormatFIBCEtStreamingBinaire(t *testing.T) {
	frames := oracleFrames(t)

	t.Run("PERF-GO-14 : WriteFIBCBig et WriteFIBCWords reproduisent exactement oracle.fibc octet pour octet", func(t *testing.T) {
		wantRaw, err := os.ReadFile(filepath.Join("..", "contracts", "oracle.fibc"))
		if err != nil {
			t.Fatal(err)
		}
		var gotWords, gotBig bytes.Buffer
		err = fib.StreamFibRange(0, 2000, func(n uint64, limbs []uint64, bitLen uint64) error {
			return fib.WriteFIBCWords(&gotWords, n, limbs, bitLen)
		})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotWords.Bytes(), wantRaw) {
			t.Fatal("flux StreamFibRange + WriteFIBCWords diffère de contracts/oracle.fibc")
		}
		for n := 0; n <= 2000; n++ {
			if err := fib.WriteFIBCBig(&gotBig, uint64(n), frames[n].BigInt()); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(gotBig.Bytes(), wantRaw) {
			t.Fatal("flux WriteFIBCBig diffère de contracts/oracle.fibc")
		}
	})

	t.Run("PERF-GO-14 : streaming F(1000000) par blocs 64 Kio et propagation d'erreur", func(t *testing.T) {
		f1m := mustFib(t, 1_000_000, "fast")
		var cc chunkCounter
		if err := fib.WriteFIBCBig(&cc, 1_000_000, f1m); err != nil {
			t.Fatal(err)
		}
		// F(1_000_000) compte 694 242 bits -> 10 848 limbes -> 24 + 86 784 = 86 808 octets -> 2 blocs de <= 64 Kio.
		if cc.buf.Len() != 24+((f1m.BitLen()-1)/64+1)*8 {
			t.Fatalf("taille FIBC inattendue : %d", cc.buf.Len())
		}
		if cc.chunks != 2 {
			t.Errorf("WriteFIBCBig(F(1000000)) fait %d appels à Write, attendu 2", cc.chunks)
		}
		decoded, err := fib.DecodeFIBCStream(bytes.NewReader(cc.buf.Bytes()))
		if err != nil || len(decoded) != 1 || decoded[0].N != 1_000_000 || decoded[0].BigInt().Cmp(f1m) != 0 {
			t.Fatalf("aller-retour FIBC F(1000000) échoué : err=%v", err)
		}

		wantErr := errors.New("disque plein")
		fw := &errAfterWriter{limit: 70_000, err: wantErr}
		if err := fib.WriteFIBCBig(fw, 1_000_000, f1m); !errors.Is(err, wantErr) {
			t.Errorf("WriteFIBCBig sur puits en erreur rend %v, attendu %v", err, wantErr)
		}
	})

	t.Run("PERF-GO-14 : DecodeFIBCStream rejette les trames corrompues", func(t *testing.T) {
		var valid bytes.Buffer
		if err := fib.WriteFIBCBig(&valid, 10, big.NewInt(55)); err != nil {
			t.Fatal(err)
		}
		good := valid.Bytes()

		makeHdr := func(n, bitLen uint64) []byte {
			var b [fib.FIBCHeaderSize]byte
			copy(b[0:4], "FIBC")
			binary.LittleEndian.PutUint32(b[4:8], fib.FIBCVersion)
			binary.LittleEndian.PutUint64(b[8:16], n)
			binary.LittleEndian.PutUint64(b[16:24], bitLen)
			return b[:]
		}
		cases := []struct {
			name string
			data []byte
		}{
			{"en-tete tronque", good[:12]},
			{"payload absent (0 octet)", good[:24]},
			{"payload tronque", good[:28]},
			{"magic invalide", append([]byte("NOPE"), good[4:]...)},
			{"version invalide", func() []byte {
				b := slices.Clone(good)
				binary.LittleEndian.PutUint32(b[4:8], 2)
				return b
			}()},
			{"bitLen non normalise (bits hauts manquants)", func() []byte {
				b := slices.Clone(good)
				binary.LittleEndian.PutUint64(b[16:24], 64) // 55 n'a que 6 bits, pas 64
				return b
			}()},
			{"bits excedentaires au-dessus de bitLen", func() []byte {
				b := slices.Clone(good)
				binary.LittleEndian.PutUint64(b[16:24], 5) // 55 a 6 bits, donc bit 5 excède bitLen=5
				return b
			}()},
			{"limbe de tete nul", func() []byte {
				b := makeHdr(10, 65)
				b = append(b, make([]byte, 16)...)
				binary.LittleEndian.PutUint64(b[24:32], 55)
				return b
			}()},
			{"n non nul avec bitLen nul", makeHdr(5, 0)},
			{"n nul avec bitLen non nul", func() []byte {
				b := makeHdr(0, 1)
				var limb [8]byte
				binary.LittleEndian.PutUint64(limb[:], 1)
				return append(b, limb[:]...)
			}()},
			{"bitLen depasse 2^61 (2^61 + 1)", makeHdr(1, fib.FIBCMaxBitLen+1)},
			{"bitLen = 2^61 tronque sans OOM", makeHdr(1, fib.FIBCMaxBitLen)},
			{"bitLen = MaxUint64 sans panic ni OOM", makeHdr(1, ^uint64(0))},
		}
		for _, tc := range cases {
			if _, err := fib.DecodeFIBCStream(bytes.NewReader(tc.data)); err == nil {
				t.Errorf("DecodeFIBCStream(%s) a réussi, attendu une erreur", tc.name)
			}
			if _, err := fib.ReadFIBCFrame(bytes.NewReader(tc.data)); err == nil {
				t.Errorf("ReadFIBCFrame(%s) a réussi, attendu une erreur", tc.name)
			}
		}

		// Encodeurs : rejet des trames non canoniques (bijection n==0 <=> bitlen==0, normalisation, dépassement 2^61).
		var sink bytes.Buffer
		if err := fib.WriteFIBCBig(&sink, 5, big.NewInt(0)); err == nil {
			t.Error("WriteFIBCBig(5, 0) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCBig(&sink, 0, big.NewInt(1)); err == nil {
			t.Error("WriteFIBCBig(0, 1) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCBig(&sink, 1, big.NewInt(-1)); err == nil {
			t.Error("WriteFIBCBig(1, -1) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCWords(&sink, 5, nil, 0); err == nil {
			t.Error("WriteFIBCWords(5, nil, 0) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCWords(&sink, 0, []uint64{1}, 1); err == nil {
			t.Error("WriteFIBCWords(0, [1], 1) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCWords(&sink, 1, []uint64{1}, fib.FIBCMaxBitLen+1); err == nil {
			t.Error("WriteFIBCWords(bitLen > 2^61) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCWords(&sink, 10, []uint64{55}, 5); err == nil {
			t.Error("WriteFIBCWords(bits excedentaires) a réussi, attendu une erreur")
		}
		if err := fib.WriteFIBCWords(&sink, 10, []uint64{55, 0}, 65); err == nil {
			t.Error("WriteFIBCWords(limbe de tete nul) a réussi, attendu une erreur")
		}
	})

	t.Run("PERF-GO-14 : ReadFIBCFrame lit l'oracle trame par trame en flux O(1) jusqu'à io.EOF", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "contracts", "oracle.fibc"))
		if err != nil {
			t.Fatal(err)
		}
		r := bytes.NewReader(raw)
		var count int
		for {
			fr, err := fib.ReadFIBCFrame(r)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("ReadFIBCFrame trame %d : %v", count, err)
			}
			if fr.N != uint64(count) {
				t.Fatalf("trame %d : N=%d", count, fr.N)
			}
			count++
		}
		if count != 2001 {
			t.Fatalf("ReadFIBCFrame a lu %d trames, attendu 2001", count)
		}
	})
}

// FuzzDecodeFIBCStream éprouve ReadFIBCFrame / DecodeFIBCStream contre toute entrée arbitraire (ARC-03).
func FuzzDecodeFIBCStream(f *testing.F) {
	var sample bytes.Buffer
	_ = fib.WriteFIBCBig(&sample, 0, big.NewInt(0))
	_ = fib.WriteFIBCBig(&sample, 10, big.NewInt(55))
	f.Add(sample.Bytes())
	f.Add([]byte("FIBC\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x20"))
	f.Add([]byte("FIBC\x01\x00\x00\x00\x05\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		frames, err := fib.DecodeFIBCStream(bytes.NewReader(data))
		if err != nil {
			return
		}
		var roundTrip bytes.Buffer
		for _, fr := range frames {
			if (fr.N == 0) != (fr.BitLen == 0) {
				t.Fatalf("invariant (N==0)==(BitLen==0) violé : N=%d BitLen=%d", fr.N, fr.BitLen)
			}
			if fr.BitLen > fib.FIBCMaxBitLen {
				t.Fatalf("BitLen hors borne : %d", fr.BitLen)
			}
			if err := fib.WriteFIBCWords(&roundTrip, fr.N, fr.Limbs, fr.BitLen); err != nil {
				t.Fatalf("ré-encodage d'une trame acceptée échoué : %v", err)
			}
		}
		if !bytes.Equal(roundTrip.Bytes(), data) {
			t.Fatalf("aller-retour FIBC non canonique")
		}
	})
}

// PERF-GO-21 : garde du format exponentiel exact O(1) (half-to-even, reports 9.999..., P=1..34, 0 allocation).
func TestPERFGO21_FormatExponentielExactO1(t *testing.T) {
	frames := oracleFrames(t)

	t.Run("PERF-GO-21 : valeurs exactes connues (0, petits, report 9.999..., half-to-even, P=1..34)", func(t *testing.T) {
		pow10 := func(k int) *big.Int {
			return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(k)), nil)
		}
		sub1 := func(x *big.Int) *big.Int { return new(big.Int).Sub(x, big.NewInt(1)) }
		add1 := func(x *big.Int) *big.Int { return new(big.Int).Add(x, big.NewInt(1)) }
		mulInt := func(a int64, b *big.Int) *big.Int { return new(big.Int).Mul(big.NewInt(a), b) }

		cases := []struct {
			name string
			val  *big.Int
			p    int
			want string
		}{
			{"zero P=7", big.NewInt(0), 7, "0"},
			{"zero P=1", big.NewInt(0), 1, "0"},
			{"zero P=34", big.NewInt(0), 34, "0"},
			{"1 P=7", big.NewInt(1), 7, "1.000000e+00"},
			{"1 P=1", big.NewInt(1), 1, "1e+00"},
			{"55 P=7", big.NewInt(55), 7, "5.500000e+01"},
			{"55 P=1 half-to-even up", big.NewInt(55), 1, "6e+01"},
			{"45 P=1 half-to-even down", big.NewInt(45), 1, "4e+01"},
			{"95 P=1 carry", big.NewInt(95), 1, "1e+02"},
			{"99999995 P=7 carry (u128)", big.NewInt(99_999_995), 7, "1.000000e+08"},
			{"99999994 P=7 no carry (u128)", big.NewInt(99_999_994), 7, "9.999999e+07"},
			{"10^38 exact (u128)", pow10(38), 7, "1.000000e+38"},
			{"10^38 - 1 carry (u128)", sub1(pow10(38)), 7, "1.000000e+38"},
			{"10^38 - 1 P=34 carry (u128)", sub1(pow10(38)), 34, "1.000000000000000000000000000000000e+38"},
			{"10^50 exact (>128 bits)", pow10(50), 7, "1.000000e+50"},
			{"10^50 - 1 carry (>128 bits)", sub1(pow10(50)), 7, "1.000000e+50"},
			{"10^50 + 1 (>128 bits)", add1(pow10(50)), 7, "1.000000e+50"},
			{"25*10^48 P=1 tie even down", mulInt(25, pow10(48)), 1, "2e+49"},
			{"35*10^48 P=1 tie odd up", mulInt(35, pow10(48)), 1, "4e+49"},
			{"25*10^48 + 1 P=1 > half", add1(mulInt(25, pow10(48))), 1, "3e+49"},
			{"35*10^48 - 1 P=1 < half", sub1(mulInt(35, pow10(48))), 1, "3e+49"},
			{"99999995*10^45 P=7 carry (>128 bits)", mulInt(99_999_995, pow10(45)), 7, "1.000000e+53"},
			{"99999995*10^45 - 1 P=7 no carry", sub1(mulInt(99_999_995, pow10(45))), 7, "9.999999e+52"},
			{"10^100 - 1 P=34 carry", sub1(pow10(100)), 34, "1.000000000000000000000000000000000e+100"},
			{"F(2000) P=7", frames[2000].BigInt(), 7, "4.224696e+417"},
			{"F(2000) P=10", frames[2000].BigInt(), 10, "4.224696333e+417"},
			{"F(1000000) P=7", mustFib(t, 1_000_000, "fast"), 7, "1.953282e+208987"},
			{"F(1000000) P=17", mustFib(t, 1_000_000, "fast"), 17, "1.9532821287077577e+208987"},
			{"F(1000000) P=1", mustFib(t, 1_000_000, "fast"), 1, "2e+208987"},
		}
		for _, tc := range cases {
			gotBig, err := fib.FormatExpBig(tc.val, tc.p)
			if err != nil {
				t.Fatalf("%s : FormatExpBig erreur inattendue : %v", tc.name, err)
			}
			if gotBig != tc.want {
				t.Errorf("%s : FormatExpBig = %q, attendu %q", tc.name, gotBig, tc.want)
			}
			// Parité FormatExpWords vs FormatExpBig (indice canonique : n=0 ssi val==0).
			var buf bytes.Buffer
			frameN := uint64(1)
			if tc.val.Sign() == 0 {
				frameN = 0
			}
			if err := fib.WriteFIBCBig(&buf, frameN, tc.val); err != nil {
				t.Fatal(err)
			}
			dec, err := fib.DecodeFIBCStream(&buf)
			if err != nil {
				t.Fatal(err)
			}
			gotWords, err := fib.FormatExpWords(dec[0].Limbs, dec[0].BitLen, tc.p)
			if err != nil {
				t.Fatalf("%s : FormatExpWords erreur inattendue : %v", tc.name, err)
			}
			if gotWords != tc.want {
				t.Errorf("%s : FormatExpWords = %q, attendu %q", tc.name, gotWords, tc.want)
			}
		}
	})

	t.Run("PERF-GO-21 : erreurs idiomatiques sur précision hors borne ou valeur négative (zéro panic)", func(t *testing.T) {
		var dst [64]byte
		for _, badP := range []int{-1, 0, 35, 100} {
			if _, err := fib.AppendExpWords(dst[:0], []uint64{1}, 1, badP); err == nil {
				t.Errorf("AppendExpWords(P=%d) devait retourner une erreur", badP)
			}
			if _, err := fib.FormatExpWords([]uint64{1}, 1, badP); err == nil {
				t.Errorf("FormatExpWords(P=%d) devait retourner une erreur", badP)
			}
			if _, err := fib.AppendExpBig(dst[:0], big.NewInt(1), badP); err == nil {
				t.Errorf("AppendExpBig(P=%d) devait retourner une erreur", badP)
			}
			if _, err := fib.FormatExpBig(big.NewInt(1), badP); err == nil {
				t.Errorf("FormatExpBig(P=%d) devait retourner une erreur", badP)
			}
		}
		if _, err := fib.AppendExpBig(dst[:0], big.NewInt(-1), 7); err == nil {
			t.Error("AppendExpBig(-1) devait retourner une erreur")
		}
		if _, err := fib.FormatExpBig(big.NewInt(-1), 7); err == nil {
			t.Error("FormatExpBig(-1) devait retourner une erreur")
		}
	})

	t.Run("PERF-GO-21 : parité FormatExpWords == FormatExpBig sur F(0)..F(2000) pour P = 1, 7, 17, 24, 25, 34", func(t *testing.T) {
		for _, p := range []int{1, 7, 17, 24, 25, 34} {
			for n := 0; n <= 2000; n++ {
				fr := frames[n]
				a, err := fib.FormatExpWords(fr.Limbs, fr.BitLen, p)
				if err != nil {
					t.Fatalf("F(%d) P=%d Words : %v", n, p, err)
				}
				b, err := fib.FormatExpBig(fr.BigInt(), p)
				if err != nil {
					t.Fatalf("F(%d) P=%d Big : %v", n, p, err)
				}
				if a != b {
					t.Fatalf("F(%d) P=%d : Words=%q != Big=%q", n, p, a, b)
				}
			}
		}
	})

	t.Run("PERF-GO-21 : AppendExpWords sur le chemin rapide (<=128 bits et >128 bits, P=7) fait 0 allocation", func(t *testing.T) {
		// Chauffer pow5Table une fois avant la mesure.
		var dst [64]byte
		if _, err := fib.AppendExpWords(dst[:0], frames[2000].Limbs, frames[2000].BitLen, 7); err != nil {
			t.Fatal(err)
		}

		if got := testing.AllocsPerRun(allocsRuns, func() {
			_, _ = fib.AppendExpWords(dst[:0], frames[90].Limbs, frames[90].BitLen, 7)
		}); got != 0 {
			t.Errorf("AppendExpWords(F(90), P=7) alloue %v fois, attendu 0", got)
		}
		if got := testing.AllocsPerRun(allocsRuns, func() {
			_, _ = fib.AppendExpWords(dst[:0], frames[2000].Limbs, frames[2000].BitLen, 7)
		}); got != 0 {
			t.Errorf("AppendExpWords(F(2000), P=7) alloue %v fois, attendu 0", got)
		}
	})
}
