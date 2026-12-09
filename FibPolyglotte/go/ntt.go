// Moteur NTT Montgomery 64 bits à deux premiers exacts (base binaire 2^32) et CRT de Garner 128 bits sans division.
// Pur Go (math/bits + sync), sans dépendance externe ni init() au chargement (PERF-GO-7).
package fib

import (
	"math/big"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// Deux premiers NTT < 2^62 (donc 4*P < 2^64 pour des papillons Harvey paresseux sans branchement dans montMulLazy)
// dont le produit P1*P2 ≈ 8,131e36 > 2^122 dépasse largement 2^28 * (2^32)^2 ≈ 4,95e27 à F(10 000 000 000) (marge > 10^9).
// Comme 2^56 | (P_i - 1), on a -P_i^-1 mod 2^64 = P_i - 2 et les tailles NTT jusqu'à 2^56 sont exactes.
type nttPrime struct {
	mod      uint64 // P
	mod2     uint64 // 2*P
	negInv   uint64 // -P^-1 mod 2^64
	r2       uint64 // 2^128 mod P
	oneMont  uint64 // 2^64 mod P
	primRoot uint64 // racine primitive g mod P
}

// Constantes scalaires pures (aucune initialisation au chargement : PERF-GO-7).
const (
	nttP1       = 4179340454199820289 // 0x3a00000000000001 = 29 * 2^57 + 1
	nttP1NegInv = 4179340454199820287
	nttP1R2     = 1878466934230121386
	nttP1One    = 1729382256910270460
	nttG1       = 3

	nttP2       = 1945555039024054273 // 0x1b00000000000001 = 27 * 2^56 + 1
	nttP2NegInv = 1945555039024054271
	nttP2R2     = 269548777697434221
	nttP2One    = 936748722493063159
	nttG2       = 5

	// Constante CRT de Garner précalculée en forme de Montgomery pour éviter toute division dans le CRT.
	crtInvP1ModP2Mont = 627598399685178806 // (P1^-1 mod P2) * 2^64 mod P2

	// Base binaire 2^32 pour le moteur NTT O(N log N) avant empaquetage SetBits.
	base32 = uint64(1) << 32
	mask32 = base32 - 1

	// Seuils : école sous 64 limbes, parallélisme NTT dès 16 384 éléments, collecte GC avant tampons >= 64 Mio.
	schoolbookLimbs   = 64
	nttParallelFrom   = 16384
	nttGCBeforeLen    = 1 << 23
	nttSmallMaxStages = 15 // étages half = 1 .. 16384 (sous-blocs <= 256 Kio, résidents en cache L2)
)

// nttPrimes est un tableau statique constant en mémoire : zéro init() (PERF-GO-7).
var nttPrimes = [2]nttPrime{
	{mod: nttP1, mod2: 2 * nttP1, negInv: nttP1NegInv, r2: nttP1R2, oneMont: nttP1One, primRoot: nttG1},
	{mod: nttP2, mod2: 2 * nttP2, negInv: nttP2NegInv, r2: nttP2R2, oneMont: nttP2One, primRoot: nttG2},
}

// Tables de racines par premier et par étage, remplies à la demande par sync.Once (zéro coût au démarrage et sûr en concurrence).
var (
	nttRootsOnce [2]sync.Once
	nttFwdRoot   [2][52]uint64 // racine primitive 2^k-ième en forme de Montgomery
	nttInvRoot   [2][52]uint64 // son inverse mod P en forme de Montgomery

	nttFwdStageOnce [2][nttSmallMaxStages]sync.Once
	nttFwdStage     [2][nttSmallMaxStages][]uint64
	nttInvStageOnce [2][nttSmallMaxStages]sync.Once
	nttInvStage     [2][nttSmallMaxStages][]uint64
)

// montMulLazy calcule a*b*2^-64 mod P dans [0, 2P) sans branchement dès a < 4P, b < P (ou a, b < 2P) car 4P < 2^64.
func montMulLazy(a, b, mod, negInv uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	m := lo * negInv
	mHi, mLo := bits.Mul64(m, mod)
	_, c := bits.Add64(lo, mLo, 0)
	return hi + mHi + c
}

// montMulStrict calcule a*b*2^-64 mod P dans [0, P) dès a < 2P et b < P.
func montMulStrict(a, b, mod, negInv uint64) uint64 {
	r := montMulLazy(a, b, mod, negInv)
	if r >= mod {
		r -= mod
	}
	return r
}

// montPow calcule baseMont^exp mod P en forme de Montgomery (résultat dans [0, P)).
func (pr *nttPrime) montPow(baseMont, exp uint64) uint64 {
	res := pr.oneMont
	b := baseMont
	for exp > 0 {
		if exp&1 != 0 {
			res = montMulStrict(res, b, pr.mod, pr.negInv)
		}
		b = montMulStrict(b, b, pr.mod, pr.negInv)
		exp >>= 1
	}
	return res
}

// ensureRoots prépare les racines 2^k-ièmes (k <= 51) du premier pIdx une seule fois.
func ensureRoots(pIdx int) {
	nttRootsOnce[pIdx].Do(func() {
		pr := &nttPrimes[pIdx]
		gMont := montMulStrict(pr.primRoot, pr.r2, pr.mod, pr.negInv)
		maxOrder := bits.TrailingZeros64(pr.mod - 1)
		if maxOrder > 51 {
			maxOrder = 51
		}
		odd := (pr.mod - 1) >> maxOrder
		wMax := pr.montPow(gMont, odd)
		wMaxInv := pr.montPow(wMax, pr.mod-2)
		nttFwdRoot[pIdx][maxOrder] = wMax
		nttInvRoot[pIdx][maxOrder] = wMaxInv
		for k := maxOrder - 1; k >= 0; k-- {
			nttFwdRoot[pIdx][k] = montMulStrict(nttFwdRoot[pIdx][k+1], nttFwdRoot[pIdx][k+1], pr.mod, pr.negInv)
			nttInvRoot[pIdx][k] = montMulStrict(nttInvRoot[pIdx][k+1], nttInvRoot[pIdx][k+1], pr.mod, pr.negInv)
		}
	})
}

// stageTwiddles rend les half = 2^stage facteurs de rotation (avant ou arrière) en cache L2, construits à la demande.
func stageTwiddles(pIdx, stage int, inverse bool) []uint64 {
	ensureRoots(pIdx)
	if inverse {
		nttInvStageOnce[pIdx][stage].Do(func() {
			nttInvStage[pIdx][stage] = buildStageTwiddles(pIdx, stage, nttInvRoot[pIdx][stage+1])
		})
		return nttInvStage[pIdx][stage]
	}
	nttFwdStageOnce[pIdx][stage].Do(func() {
		nttFwdStage[pIdx][stage] = buildStageTwiddles(pIdx, stage, nttFwdRoot[pIdx][stage+1])
	})
	return nttFwdStage[pIdx][stage]
}

func buildStageTwiddles(pIdx, stage int, stepRoot uint64) []uint64 {
	pr := &nttPrimes[pIdx]
	half := 1 << stage
	tw := make([]uint64, half)
	w := pr.oneMont
	for j := range half {
		tw[j] = w
		w = montMulStrict(w, stepRoot, pr.mod, pr.negInv)
	}
	return tw
}

// nttWorkers choisit le nombre de goroutines : borné par GOMAXPROCS et par n/2048 pour éviter la surcharge aux tailles 16K-32K.
func nttWorkers(n int) int {
	if n < nttParallelFrom {
		return 1
	}
	w := max(runtime.GOMAXPROCS(0), 1)
	if capW := n / 2048; capW < w {
		w = max(capW, 1)
	}
	return w
}

// nttSubBlockLen choisit la taille de sous-bloc résident en cache L2 (<= 32768 éléments = 256 Kio) pour les étages bas.
func nttSubBlockLen(n, workers int) int {
	sub := 1 << nttSmallMaxStages // 32768
	if sub > n {
		sub = n
	}
	// Garder assez de sous-blocs indépendants (au moins 2*workers) pour équilibrer la charge sur un nombre non-puissance de 2 de coeurs (ex. 24).
	for sub > 256 && n/sub < workers*2 {
		sub >>= 1
	}
	return sub
}

// difStageSeq exécute un étage DIF (avant) en place sur un bloc contigu a avec sa table de facteurs tw.
func difStageSeq(a []uint64, half int, tw []uint64, mod, mod2, negInv uint64) {
	step := half << 1
	if half == 1 {
		// Étage half = 1 : facteur 1 partout, aucune multiplication de Montgomery.
		for i := 0; i < len(a); i += 2 {
			u, v := a[i], a[i+1]
			s := u + v
			if s >= mod2 {
				s -= mod2
			}
			d := u + mod2 - v
			if d >= mod2 {
				d -= mod2
			}
			a[i] = s
			a[i+1] = d
		}
		return
	}
	_ = tw[half-1] // BCE : prouve au compilateur que tw[j] reste dans les bornes sur toute la boucle
	for baseOff := 0; baseOff < len(a); baseOff += step {
		uSlice := a[baseOff : baseOff+half : baseOff+half]
		vSlice := a[baseOff+half : baseOff+step : baseOff+step]
		for j := range half {
			u, v := uSlice[j], vSlice[j]
			s := u + v
			if s >= mod2 {
				s -= mod2
			}
			uSlice[j] = s
			vSlice[j] = montMulLazy(u+mod2-v, tw[j], mod, negInv)
		}
	}
}

// ditStageSeq exécute un étage DIT (arrière) en place sur un bloc contigu a avec sa table de facteurs tw.
func ditStageSeq(a []uint64, half int, tw []uint64, mod, mod2, negInv uint64) {
	step := half << 1
	if half == 1 {
		// Étage half = 1 : facteur 1 partout, aucune multiplication de Montgomery.
		for i := 0; i < len(a); i += 2 {
			u, v := a[i], a[i+1]
			s := u + v
			if s >= mod2 {
				s -= mod2
			}
			d := u + mod2 - v
			if d >= mod2 {
				d -= mod2
			}
			a[i] = s
			a[i+1] = d
		}
		return
	}
	_ = tw[half-1] // BCE sur tw[j]
	for baseOff := 0; baseOff < len(a); baseOff += step {
		uSlice := a[baseOff : baseOff+half : baseOff+half]
		vSlice := a[baseOff+half : baseOff+step : baseOff+step]
		for j := range half {
			u := uSlice[j]
			t := montMulLazy(vSlice[j], tw[j], mod, negInv)
			s := u + t
			if s >= mod2 {
				s -= mod2
			}
			d := u + mod2 - t
			if d >= mod2 {
				d -= mod2
			}
			uSlice[j] = s
			vSlice[j] = d
		}
	}
}

// difStageParallel parallélise un étage DIF large sur workers goroutines; au-delà du cache L2, calcule w à la volée (0 RAM de table).
func difStageParallel(a []uint64, half, pIdx, workers int) {
	pr := &nttPrimes[pIdx]
	mod, mod2, negInv := pr.mod, pr.mod2, pr.negInv
	stage := bits.TrailingZeros(uint(half))
	step := half << 1
	totalPairs := len(a) >> 1

	var tw []uint64
	var wStep, wStep2 uint64
	if stage < nttSmallMaxStages {
		tw = stageTwiddles(pIdx, stage, false)
	} else {
		ensureRoots(pIdx)
		wStep = nttFwdRoot[pIdx][stage+1]
		wStep2 = montMulStrict(wStep, wStep, mod, negInv)
	}

	runSlice := func(start, end int) {
		idx := start
		for idx < end {
			block := idx / half
			j := idx % half
			limit := min(half, j+(end-idx))
			j0 := j
			baseOff := block * step
			uSlice := a[baseOff : baseOff+half]
			vSlice := a[baseOff+half : baseOff+step]
			if j < limit {
				_ = uSlice[limit-1]
				_ = vSlice[limit-1]
			}
			if tw != nil {
				if j < limit {
					_ = tw[limit-1]
				}
				for ; j < limit; j++ {
					u, v := uSlice[j], vSlice[j]
					s := u + v
					if s >= mod2 {
						s -= mod2
					}
					uSlice[j] = s
					vSlice[j] = montMulLazy(u+mod2-v, tw[j], mod, negInv)
				}
			} else {
				// Déroulage par 2 pour masquer la latence de progression de w derrière les accès DRAM.
				w0 := pr.montPow(wStep, uint64(j))
				w1 := montMulStrict(w0, wStep, mod, negInv)
				for ; j+1 < limit; j += 2 {
					u0, v0 := uSlice[j], vSlice[j]
					u1, v1 := uSlice[j+1], vSlice[j+1]
					s0 := u0 + v0
					if s0 >= mod2 {
						s0 -= mod2
					}
					s1 := u1 + v1
					if s1 >= mod2 {
						s1 -= mod2
					}
					uSlice[j] = s0
					uSlice[j+1] = s1
					vSlice[j] = montMulLazy(u0+mod2-v0, w0, mod, negInv)
					vSlice[j+1] = montMulLazy(u1+mod2-v1, w1, mod, negInv)
					w0 = montMulStrict(w0, wStep2, mod, negInv)
					w1 = montMulStrict(w1, wStep2, mod, negInv)
				}
				if j < limit {
					u, v := uSlice[j], vSlice[j]
					s := u + v
					if s >= mod2 {
						s -= mod2
					}
					uSlice[j] = s
					vSlice[j] = montMulLazy(u+mod2-v, w0, mod, negInv)
				}
			}
			idx += limit - j0
		}
	}

	if workers == 1 {
		runSlice(0, totalPairs)
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for wid := range workers {
		startIdx := totalPairs * wid / workers
		endIdx := totalPairs * (wid + 1) / workers
		go func(start, end int) {
			defer wg.Done()
			runSlice(start, end)
		}(startIdx, endIdx)
	}
	wg.Wait()
}

// ditStageParallel parallélise un étage DIT large sur workers goroutines; au-delà du cache L2, calcule w à la volée.
func ditStageParallel(a []uint64, half, pIdx, workers int) {
	pr := &nttPrimes[pIdx]
	mod, mod2, negInv := pr.mod, pr.mod2, pr.negInv
	stage := bits.TrailingZeros(uint(half))
	step := half << 1
	totalPairs := len(a) >> 1

	var tw []uint64
	var wStep, wStep2 uint64
	if stage < nttSmallMaxStages {
		tw = stageTwiddles(pIdx, stage, true)
	} else {
		ensureRoots(pIdx)
		wStep = nttInvRoot[pIdx][stage+1]
		wStep2 = montMulStrict(wStep, wStep, mod, negInv)
	}

	runSlice := func(start, end int) {
		idx := start
		for idx < end {
			block := idx / half
			j := idx % half
			limit := min(half, j+(end-idx))
			j0 := j
			baseOff := block * step
			uSlice := a[baseOff : baseOff+half]
			vSlice := a[baseOff+half : baseOff+step]
			if j < limit {
				_ = uSlice[limit-1]
				_ = vSlice[limit-1]
			}
			if tw != nil {
				if j < limit {
					_ = tw[limit-1]
				}
				for ; j < limit; j++ {
					u := uSlice[j]
					t := montMulLazy(vSlice[j], tw[j], mod, negInv)
					s := u + t
					if s >= mod2 {
						s -= mod2
					}
					d := u + mod2 - t
					if d >= mod2 {
						d -= mod2
					}
					uSlice[j] = s
					vSlice[j] = d
				}
			} else {
				w0 := pr.montPow(wStep, uint64(j))
				w1 := montMulStrict(w0, wStep, mod, negInv)
				for ; j+1 < limit; j += 2 {
					u0 := uSlice[j]
					u1 := uSlice[j+1]
					t0 := montMulLazy(vSlice[j], w0, mod, negInv)
					t1 := montMulLazy(vSlice[j+1], w1, mod, negInv)
					s0 := u0 + t0
					if s0 >= mod2 {
						s0 -= mod2
					}
					d0 := u0 + mod2 - t0
					if d0 >= mod2 {
						d0 -= mod2
					}
					s1 := u1 + t1
					if s1 >= mod2 {
						s1 -= mod2
					}
					d1 := u1 + mod2 - t1
					if d1 >= mod2 {
						d1 -= mod2
					}
					uSlice[j] = s0
					vSlice[j] = d0
					uSlice[j+1] = s1
					vSlice[j+1] = d1
					w0 = montMulStrict(w0, wStep2, mod, negInv)
					w1 = montMulStrict(w1, wStep2, mod, negInv)
				}
				if j < limit {
					u := uSlice[j]
					t := montMulLazy(vSlice[j], w0, mod, negInv)
					s := u + t
					if s >= mod2 {
						s -= mod2
					}
					d := u + mod2 - t
					if d >= mod2 {
						d -= mod2
					}
					uSlice[j] = s
					vSlice[j] = d
				}
			}
			idx += limit - j0
		}
	}

	if workers == 1 {
		runSlice(0, totalPairs)
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for wid := range workers {
		startIdx := totalPairs * wid / workers
		endIdx := totalPairs * (wid + 1) / workers
		go func(start, end int) {
			defer wg.Done()
			runSlice(start, end)
		}(startIdx, endIdx)
	}
	wg.Wait()
}

// nttForwardDIF effectue la transformée avant DIF (entrée naturelle, sortie bit-inversée) dans [0, 2P), sans permutation.
func nttForwardDIF(a []uint64, pIdx int) {
	n := len(a)
	if n <= 1 {
		return
	}
	pr := &nttPrimes[pIdx]
	mod, mod2, negInv := pr.mod, pr.mod2, pr.negInv
	workers := nttWorkers(n)

	if workers == 1 {
		for half := n >> 1; half >= 1; half >>= 1 {
			stage := bits.TrailingZeros(uint(half))
			if stage < nttSmallMaxStages {
				difStageSeq(a, half, stageTwiddles(pIdx, stage, false), mod, mod2, negInv)
			} else {
				difStageParallel(a, half, pIdx, 1)
			}
		}
		return
	}

	// Étages hauts parallélisés un par un, puis tous les étages bas exécutés en blocs indépendants résidents en cache L2.
	subLen := nttSubBlockLen(n, workers)
	for half := n >> 1; half >= subLen; half >>= 1 {
		difStageParallel(a, half, pIdx, workers)
	}

	subStages := bits.TrailingZeros(uint(subLen))
	var tws [nttSmallMaxStages][]uint64
	for st := range subStages {
		tws[st] = stageTwiddles(pIdx, st, false)
	}

	numBlocks := int64(n / subLen)
	var nextBlock atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				b := nextBlock.Add(1) - 1
				if b >= numBlocks {
					return
				}
				sub := a[int(b)*subLen : int(b+1)*subLen]
				for st := subStages - 1; st >= 0; st-- {
					difStageSeq(sub, 1<<st, tws[st], mod, mod2, negInv)
				}
			}
		}()
	}
	wg.Wait()
}

// nttInverseDITAndScale effectue la transformée inverse DIT (entrée bit-inversée, sortie naturelle) puis normalise par N^-1*R^2 mod P.
func nttInverseDITAndScale(a []uint64, outLen, pIdx int) {
	n := len(a)
	if n <= 1 {
		return
	}
	pr := &nttPrimes[pIdx]
	mod, mod2, negInv := pr.mod, pr.mod2, pr.negInv
	workers := nttWorkers(n)

	if workers == 1 {
		for half := 1; half < n; half <<= 1 {
			stage := bits.TrailingZeros(uint(half))
			if stage < nttSmallMaxStages {
				ditStageSeq(a, half, stageTwiddles(pIdx, stage, true), mod, mod2, negInv)
			} else {
				ditStageParallel(a, half, pIdx, 1)
			}
		}
	} else {
		// Miroir exact du DIF : étages bas en cache L2 en un seul WaitGroup, puis étages hauts parallélisés.
		subLen := nttSubBlockLen(n, workers)
		subStages := bits.TrailingZeros(uint(subLen))
		var tws [nttSmallMaxStages][]uint64
		for st := range subStages {
			tws[st] = stageTwiddles(pIdx, st, true)
		}

		numBlocks := int64(n / subLen)
		var nextBlock atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					b := nextBlock.Add(1) - 1
					if b >= numBlocks {
						return
					}
					sub := a[int(b)*subLen : int(b+1)*subLen]
					for st := range subStages {
						ditStageSeq(sub, 1<<st, tws[st], mod, mod2, negInv)
					}
				}
			}()
		}
		wg.Wait()

		for half := subLen; half < n; half <<= 1 {
			ditStageParallel(a, half, pIdx, workers)
		}
	}

	// Normalisation fusionnée : (N * c_i * R^-1) * (N^-1 * R^2) * R^-1 = c_i mod P dans [0, P), sans passe fromMont dédiée.
	nMont := montMulStrict(uint64(n), pr.r2, mod, negInv)
	nInvMont := pr.montPow(nMont, mod-2)
	scale := montMulStrict(nInvMont, pr.r2, mod, negInv)

	scaleWorkers := nttWorkers(outLen)
	if scaleWorkers == 1 {
		for i := range outLen {
			a[i] = montMulStrict(a[i], scale, mod, negInv)
		}
		return
	}
	var wg sync.WaitGroup
	wg.Add(scaleWorkers)
	for wid := range scaleWorkers {
		start := outLen * wid / scaleWorkers
		end := outLen * (wid + 1) / scaleWorkers
		go func(s, e int) {
			defer wg.Done()
			for i := s; i < e; i++ {
				a[i] = montMulStrict(a[i], scale, mod, negInv)
			}
		}(start, end)
	}
	wg.Wait()
}

// nttPointwiseSquare élève chaque point fréquentiel au carré en forme Montgomery (facteur R^-1), en parallèle dès 16 384.
func nttPointwiseSquare(a []uint64, pIdx int) {
	pr := &nttPrimes[pIdx]
	mod, negInv := pr.mod, pr.negInv
	n := len(a)
	workers := nttWorkers(n)
	if workers == 1 {
		for i, v := range a {
			a[i] = montMulLazy(v, v, mod, negInv)
		}
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for wid := range workers {
		start := n * wid / workers
		end := n * (wid + 1) / workers
		go func(s, e int) {
			defer wg.Done()
			for i := s; i < e; i++ {
				v := a[i]
				a[i] = montMulLazy(v, v, mod, negInv)
			}
		}(start, end)
	}
	wg.Wait()
}

// nttPointwiseMul multiplie a[i] *= b[i] point par point en forme Montgomery (facteur R^-1), en parallèle dès 16 384.
func nttPointwiseMul(a, b []uint64, pIdx int) {
	n := len(a)
	if n == 0 {
		return
	}
	pr := &nttPrimes[pIdx]
	mod, negInv := pr.mod, pr.negInv
	workers := nttWorkers(n)
	if workers == 1 {
		_ = b[n-1]
		for i := range n {
			a[i] = montMulLazy(a[i], b[i], mod, negInv)
		}
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for wid := range workers {
		start := n * wid / workers
		end := n * (wid + 1) / workers
		go func(s, e int) {
			defer wg.Done()
			if s >= e {
				return
			}
			as := a[s:e]
			bs := b[s:e]
			_ = bs[len(as)-1]
			for i := range as {
				as[i] = montMulLazy(as[i], bs[i], mod, negInv)
			}
		}(start, end)
	}
	wg.Wait()
}

type carry128 struct {
	hi, lo uint64
}

// crt2Chunk reconstruit r1[s:e] en 128 bits par Garner à 2 premiers (r1 + k1*P1) et propage la retenue en base 2^32 sans division.
// Précondition : r1[i] < P1, r2[i] < P2, P1 < 3*P2, P1*P2 < 2^123 donc w + carry < 2^124 < 2^128 (aucun débordement 128 bits).
func crt2Chunk(r1, r2 []uint64) carry128 {
	if len(r1) == 0 {
		return carry128{}
	}
	_ = r2[len(r1)-1] // BCE sur r2[i]
	var cHi, cLo uint64
	for i := range r1 {
		v1 := r1[i]
		v2 := r2[i]

		// v1 mod P2 sans division : P1 < 3*P2.
		v1m2 := v1
		if v1m2 >= nttP2 {
			v1m2 -= nttP2
			if v1m2 >= nttP2 {
				v1m2 -= nttP2
			}
		}
		diff := v2 + nttP2 - v1m2
		if diff >= nttP2 {
			diff -= nttP2
		}
		k1 := montMulStrict(diff, crtInvP1ModP2Mont, nttP2, nttP2NegInv)

		// Reconstruction 128 bits exacte : w = v1 + k1*P1 + (cHi, cLo) < 2^124 < 2^128.
		t1, t0 := bits.Mul64(k1, nttP1)
		w0, c0 := bits.Add64(t0, v1, 0)
		w1 := t1 + c0

		w0, c0 = bits.Add64(w0, cLo, 0)
		w1 += cHi + c0

		r1[i] = w0 & mask32
		cLo = (w0 >> 32) | (w1 << 32)
		cHi = w1 >> 32
	}
	return carry128{hi: cHi, lo: cLo}
}

// crt2AndCarry combine les deux résidus NTT (r1, r2) sur place dans r1 par CRT de Garner 128 bits sans division, en parallèle.
func crt2AndCarry(r1, r2 []uint64) []uint64 {
	n := len(r1)
	workers := nttWorkers(n)
	var finalCarry carry128

	if workers == 1 {
		finalCarry = crt2Chunk(r1, r2)
	} else {
		starts := make([]int, workers+1)
		for w := range workers {
			starts[w] = n * w / workers
		}
		starts[workers] = n
		carries := make([]carry128, workers)

		var wg sync.WaitGroup
		wg.Add(workers)
		for wid := range workers {
			go func(w int) {
				defer wg.Done()
				s, e := starts[w], starts[w+1]
				carries[w] = crt2Chunk(r1[s:e], r2[s:e])
			}(wid)
		}
		wg.Wait()

		// Propagation séquentielle exacte des retenues entre blocs (touche typiquement 1 à 3 limbes par bloc).
		var cHi, cLo uint64
		for w := 0; w < workers-1; w++ {
			var c uint64
			cLo, c = bits.Add64(cLo, carries[w].lo, 0)
			cHi += carries[w].hi + c
			for i := starts[w+1]; i < starts[w+2] && (cHi != 0 || cLo != 0); i++ {
				sLo, cc := bits.Add64(cLo, r1[i], 0)
				sHi := cHi + cc
				r1[i] = sLo & mask32
				cLo = (sLo >> 32) | (sHi << 32)
				cHi = sHi >> 32
			}
		}
		var c uint64
		cLo, c = bits.Add64(cLo, carries[workers-1].lo, 0)
		cHi += carries[workers-1].hi + c
		finalCarry = carry128{hi: cHi, lo: cLo}
	}

	out := r1
	cHi, cLo := finalCarry.hi, finalCarry.lo
	for cHi != 0 || cLo != 0 {
		out = append(out, cLo&mask32)
		cLo = (cLo >> 32) | (cHi << 32)
		cHi >>= 32
	}
	return trimLimbs(out)
}

func nextPow2(n int) int {
	if n <= 1 {
		return 1
	}
	return 1 << bits.Len(uint(n-1))
}

func trimLimbs(s []uint64) []uint64 {
	for len(s) > 0 && s[len(s)-1] == 0 {
		s = s[:len(s)-1]
	}
	return s
}

// mulSchoolbook multiplie deux petits nombres en base 2^32 sans payer l'amorce NTT.
func mulSchoolbook(x, y []uint64) []uint64 {
	if len(x) == 0 || len(y) == 0 {
		return nil
	}
	out := make([]uint64, len(x)+len(y))
	for i, xi := range x {
		var carry uint64
		for j, yj := range y {
			prod := xi*yj + out[i+j] + carry
			out[i+j] = prod & mask32
			carry = prod >> 32
		}
		out[i+len(y)] += carry
	}
	return trimLimbs(out)
}

// squareNTT calcule x^2 en base 2^32 par NTT Montgomery à 2 premiers et CRT 128 bits sans division.
func squareNTT(x []uint64) []uint64 {
	if len(x) == 0 {
		return nil
	}
	if len(x) < schoolbookLimbs {
		return mulSchoolbook(x, x)
	}
	outLen := 2 * len(x)
	nttLen := nextPow2(outLen)
	if nttLen >= nttGCBeforeLen {
		runtime.GC()
	}

	bufA := make([]uint64, nttLen)
	// Premier 1
	copy(bufA, x)
	nttForwardDIF(bufA, 0)
	nttPointwiseSquare(bufA, 0)
	nttInverseDITAndScale(bufA, outLen, 0)
	r1 := make([]uint64, outLen)
	copy(r1, bufA[:outLen])

	// Premier 2 : reconstruction Garner 128 bits immédiate sur place dans r1.
	copy(bufA, x)
	clear(bufA[len(x):])
	nttForwardDIF(bufA, 1)
	nttPointwiseSquare(bufA, 1)
	nttInverseDITAndScale(bufA, outLen, 1)
	return crt2AndCarry(r1, bufA[:outLen])
}

// mulNTT calcule x * y en base 2^32 par NTT Montgomery à 2 premiers et CRT 128 bits sans division.
func mulNTT(x, y []uint64) []uint64 {
	if len(x) == 0 || len(y) == 0 {
		return nil
	}
	if len(x) < schoolbookLimbs || len(y) < schoolbookLimbs {
		return mulSchoolbook(x, y)
	}
	outLen := len(x) + len(y)
	nttLen := nextPow2(outLen)
	if nttLen >= nttGCBeforeLen {
		runtime.GC()
	}

	bufA := make([]uint64, nttLen)
	bufB := make([]uint64, nttLen)

	// Premier 1
	copy(bufA, x)
	copy(bufB, y)
	nttForwardDIF(bufA, 0)
	nttForwardDIF(bufB, 0)
	nttPointwiseMul(bufA, bufB, 0)
	nttInverseDITAndScale(bufA, outLen, 0)
	r1 := make([]uint64, outLen)
	copy(r1, bufA[:outLen])

	// Premier 2 : libère bufB dès le produit point à point pour réduire le pic mémoire avant le CRT.
	copy(bufA, x)
	clear(bufA[len(x):])
	copy(bufB, y)
	clear(bufB[len(y):])
	nttForwardDIF(bufA, 1)
	nttForwardDIF(bufB, 1)
	nttPointwiseMul(bufA, bufB, 1)
	bufB = nil
	nttInverseDITAndScale(bufA, outLen, 1)
	return crt2AndCarry(r1, bufA[:outLen])
}

// Opérations linéaires sur limbes base 2^32 utilisées par fastLimbs, fastLimbsPair et matrixLimbs.

func addLimbSlices(a, b []uint64) []uint64 {
	if len(a) < len(b) {
		a, b = b, a
	}
	out := make([]uint64, len(a), len(a)+1)
	var carry uint64
	for i, y := range b {
		s := a[i] + y + carry
		out[i] = s & mask32
		carry = s >> 32
	}
	for i := len(b); i < len(a); i++ {
		s := a[i] + carry
		out[i] = s & mask32
		carry = s >> 32
	}
	if carry != 0 {
		out = append(out, carry)
	}
	return out
}

func addLimbInPlace(a, b []uint64) []uint64 {
	if len(b) > len(a) {
		a = append(a, make([]uint64, len(b)-len(a))...)
	}
	var carry uint64
	for i, y := range b {
		s := a[i] + y + carry
		a[i] = s & mask32
		carry = s >> 32
	}
	for i := len(b); i < len(a) && carry != 0; i++ {
		s := a[i] + carry
		a[i] = s & mask32
		carry = s >> 32
	}
	if carry != 0 {
		a = append(a, carry)
	}
	return a
}

// subLimbInPlace calcule a = a - b sur place en base 2^32 (précondition : a >= b).
func subLimbInPlace(a, b []uint64) []uint64 {
	var borrow uint64
	for i, y := range b {
		diff := a[i] - y - borrow
		a[i] = diff & mask32
		borrow = diff >> 63
	}
	for i := len(b); i < len(a) && borrow != 0; i++ {
		diff := a[i] - borrow
		a[i] = diff & mask32
		borrow = diff >> 63
	}
	return trimLimbs(a)
}

// addSmallLimbInPlace ajoute delta (< 2^32) à a sur place.
func addSmallLimbInPlace(a []uint64, delta uint64) []uint64 {
	if delta == 0 {
		return a
	}
	if len(a) == 0 {
		return []uint64{delta}
	}
	carry := delta
	for i := 0; i < len(a) && carry != 0; i++ {
		s := a[i] + carry
		a[i] = s & mask32
		carry = s >> 32
	}
	if carry != 0 {
		a = append(a, carry)
	}
	return a
}

// subSmallLimbInPlace soustrait delta (< 2^32) à a sur place (précondition : a >= delta).
func subSmallLimbInPlace(a []uint64, delta uint64) []uint64 {
	borrow := delta
	for i := 0; i < len(a) && borrow != 0; i++ {
		diff := a[i] - borrow
		a[i] = diff & mask32
		borrow = diff >> 63
	}
	return trimLimbs(a)
}

// fastMidInPlace fusionne sa = 4*sa - sc + delta (delta = ±2) en base 2^32 sans branchement ni division.
func fastMidInPlace(sa, sc []uint64, delta int64) []uint64 {
	n := max(len(sa), len(sc))
	if len(sa) < n {
		sa = append(sa, make([]uint64, n-len(sa))...)
	}
	carry := delta
	for i := range n {
		var y int64
		if i < len(sc) {
			y = int64(sc[i])
		}
		s := (int64(sa[i]) << 2) - y + carry
		sa[i] = uint64(s) & mask32
		carry = s >> 32 // décalage arithmétique signé = division plancher par 2^32
	}
	if carry > 0 {
		sa = append(sa, uint64(carry))
	}
	return trimLimbs(sa)
}

// addTwiceIntoC calcule c = a + 2*c sur place en base 2^32 (précondition : a >= c, donc len(a) >= len(c)).
func addTwiceIntoC(a, c []uint64) []uint64 {
	if len(c) < len(a) {
		c = append(c, make([]uint64, len(a)-len(c))...)
	}
	var carry uint64
	for i, ai := range a {
		s := ai + (c[i] << 1) + carry
		c[i] = s & mask32
		carry = s >> 32
	}
	if carry != 0 {
		c = append(c, carry)
	}
	return trimLimbs(c)
}

// fastOddFactorsInPlace transforme (a, c) en (2a + c, 2a - c) sur place en base 2^32 (précondition : a >= c).
func fastOddFactorsInPlace(a, c []uint64) ([]uint64, []uint64) {
	if len(c) < len(a) {
		c = append(c, make([]uint64, len(a)-len(c))...)
	}
	var carryY uint64
	var carryX int64
	for i := range a {
		ai, ci := a[i], c[i]
		sy := (ai << 1) + ci + carryY
		a[i] = sy & mask32
		carryY = sy >> 32

		sx := int64(ai<<1) - int64(ci) + carryX
		c[i] = uint64(sx) & mask32
		carryX = sx >> 32
	}
	if carryY != 0 {
		a = append(a, carryY)
	}
	if carryX > 0 {
		c = append(c, uint64(carryX))
	}
	return trimLimbs(a), trimLimbs(c)
}

// fastLimbs calcule F(n) par doublement rapide (formules de GMP) en base 2^32 via NTT à 2 premiers.
// Dernier bit en un seul produit : F(2k) = F(k)(F(k)+2F(k-1)), F(2k+1) = (2F(k)-F(k-1))(2F(k)+F(k-1)) + 2(-1)^k.
func fastLimbs(n int) []uint64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []uint64{1}
	}
	a := []uint64{1} // F(1)
	var c []uint64   // F(0) = 0
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		sa := squareNTT(a)
		a = nil // libère F(k) avant le deuxième carré pour plafonner le pic mémoire
		sc := squareNTT(c)
		c = nil
		odd := addLimbSlices(sa, sc) // F(2k-1)
		delta := int64(-2)
		if n>>(i+1)&1 == 0 { // k est pair
			delta = 2
		}
		mid := fastMidInPlace(sa, sc, delta) // F(2k+1) = 4F(k)^2 - F(k-1)^2 + 2(-1)^k
		var even []uint64
		if n>>i&1 == 1 {
			even = subLimbInPlace(append(sc[:0], mid...), odd)
			a, c = mid, even
		} else {
			even = subLimbInPlace(mid, odd)
			a, c = even, odd
		}
	}
	// Dernier bit en un seul produit (même économie que PERF-GO-13 sur le chemin NTT).
	if n&1 == 0 {
		c = addTwiceIntoC(a, c) // F(k) + 2F(k-1), sur place dans c
		return mulNTT(a, c)
	}
	a, c = fastOddFactorsInPlace(a, c) // a = 2F(k)+F(k-1), c = 2F(k)-F(k-1)
	odd := mulNTT(c, a)
	if n>>1&1 == 0 {
		return addSmallLimbInPlace(odd, 2)
	}
	return subSmallLimbInPlace(odd, 2)
}

// fastLimbsPair calcule (F(n), F(n+1)) en base 2^32 via NTT à 2 premiers (pour FibPair aux grands indices).
func fastLimbsPair(n int) ([]uint64, []uint64) {
	if n == 0 {
		return nil, []uint64{1}
	}
	if n == 1 {
		return []uint64{1}, []uint64{1}
	}
	a := []uint64{1} // F(1)
	var c []uint64   // F(0) = 0
	for i := bits.Len(uint(n)) - 2; i >= 0; i-- {
		sa := squareNTT(a)
		a = nil
		sc := squareNTT(c)
		c = nil
		odd := addLimbSlices(sa, sc) // F(2k-1)
		delta := int64(-2)
		if n>>(i+1)&1 == 0 {
			delta = 2
		}
		mid := fastMidInPlace(sa, sc, delta) // F(2k+1)
		var even []uint64
		if n>>i&1 == 1 {
			even = subLimbInPlace(append(sc[:0], mid...), odd)
			a, c = mid, even
		} else {
			even = subLimbInPlace(mid, odd)
			a, c = even, odd
		}
	}
	// À la sortie : a = F(n), c = F(n-1), donc F(n+1) = a + c.
	return a, addLimbSlices(a, c)
}

// matrixLimbs calcule F(n) par exponentiation de la matrice symétrique [[a,b],[b,c]] en base 2^32 via NTT à 2 premiers.
func matrixLimbs(n int) []uint64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []uint64{1}
	}
	a, b := []uint64{1}, []uint64{1} // Q^1 = [[1,1],[1,0]]
	var c []uint64
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		aa := squareNTT(a)
		a = nil
		bb := squareNTT(b)
		b = nil
		cc := squareNTT(c)
		c = nil
		a = addLimbInPlace(aa, bb) // a' = a^2 + b^2
		c = addLimbInPlace(cc, bb) // c' = c^2 + b^2
		b = subLimbInPlace(append(bb[:0], a...), c)
		if n>>i&1 == 1 {
			c = addLimbInPlace(append(c[:0], a...), b)
			a, b, c = c, a, b
		}
	}
	// Dernier bit : seul F(n) est calculé en un seul produit (b(a+c) pour pair; Cassini a(a+c) - (-1)^k pour impair).
	if n&1 == 0 {
		a = addLimbInPlace(a, c)
		c = nil
		return mulNTT(a, b) // b(a+c)
	}
	b = nil
	c = addLimbInPlace(c, a) // a + c, sur place dans c
	odd := mulNTT(a, c)
	if n>>1&1 == 0 { // k = n >> 1 est pair : a(a+c) - 1
		return subSmallLimbInPlace(odd, 1)
	}
	return addSmallLimbInPlace(odd, 1) // k impair : a(a+c) + 1
}

// limbs32ToBigInt empaquette des limbes base 2^32 en []big.Word en O(N) via SetBits (portable 32 et 64 bits).
func limbs32ToBigInt(limbs []uint64) *big.Int {
	limbs = trimLimbs(limbs)
	if len(limbs) == 0 {
		return new(big.Int)
	}
	if bits.UintSize == 64 {
		words := make([]big.Word, (len(limbs)+1)/2)
		for i := range len(limbs) / 2 {
			words[i] = big.Word(limbs[2*i]) | big.Word(limbs[2*i+1])<<32
		}
		if len(limbs)&1 == 1 {
			words[len(words)-1] = big.Word(limbs[len(limbs)-1])
		}
		return new(big.Int).SetBits(words)
	}
	words := make([]big.Word, len(limbs))
	for i, v := range limbs {
		words[i] = big.Word(v)
	}
	return new(big.Int).SetBits(words)
}

// fastNTT, fastPairNTT et matrixNTT accélèrent Fib et FibPair (*big.Int) en O(N log N) aux grands indices.
func fastNTT(n int) *big.Int {
	return limbs32ToBigInt(fastLimbs(n))
}

func fastPairNTT(n int) (*big.Int, *big.Int) {
	a, b := fastLimbsPair(n)
	return limbs32ToBigInt(a), limbs32ToBigInt(b)
}

func matrixNTT(n int) *big.Int {
	return limbs32ToBigInt(matrixLimbs(n))
}
