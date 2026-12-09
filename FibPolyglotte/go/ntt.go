// Moteur NTT Montgomery 64 bits à trois premiers exacts et CRT de Garner incrémental 192 bits.
// Pur Go (math/bits + sync), sans dépendance externe ni init() au chargement (PERF-GO-7).
package fib

import (
	"math/big"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// Trois premiers NTT < 2^62 (donc 4*P < 2^64 pour des papillons Harvey paresseux sans branchement dans montMulLazy)
// dont le produit P1*P2*P3 ≈ 1,027e55 > 2^182 dépasse largement 2^27 * (10^18)^2 ≈ 1,34e44 à F(10 000 000 000).
// Comme 2^51 | (P_i - 1), on a -P_i^-1 mod 2^64 = P_i - 2 et les tailles NTT jusqu'à 2^51 sont exactes.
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

	nttP3       = 1263259695477424129 // 0x1188000000000001 = 561 * 2^51 + 1
	nttP3NegInv = 1263259695477424127
	nttP3R2     = 811450713608930224
	nttP3One    = 761108337025613810
	nttG3       = 29

	// Constantes CRT de Garner précalculées en forme de Montgomery pour éviter toute division dans le CRT.
	crtInvP1ModP2Mont   = 627598399685178806  // (P1^-1 mod P2) * 2^64 mod P2
	crtInvP1P2ModP3Mont = 497171574482173500  // ((P1*P2)^-1 mod P3) * 2^64 mod P3
	crtP1ModP3Mont      = 1102860101262315080 // (P1 mod P3) * 2^64 mod P3
	crtP1P2Hi           = 440789813528887296  // partie haute 64 bits de P1 * P2
	crtP1P2Lo           = 6124895493223874561 // partie basse 64 bits de P1 * P2

	// Base binaire 2^32 pour accélérer Fib(n, algo) (*big.Int) en O(N log N) avant empaquetage SetBits.
	base32 = uint64(1) << 32

	// Seuils : école sous 64 limbes, parallélisme NTT dès 16 384 éléments, collecte GC avant tampons >= 64 Mio (RAM < 6 Gio à 10B).
	schoolbookLimbs   = 64
	nttParallelFrom   = 16384
	nttGCBeforeLen    = 1 << 23
	nttSmallMaxStages = 15 // étages half = 1 .. 16384 (sous-blocs <= 256 Kio, résidents en cache L2)
)

// nttPrimes est un tableau statique constant en mémoire : zéro init() (PERF-GO-7).
var nttPrimes = [3]nttPrime{
	{mod: nttP1, mod2: 2 * nttP1, negInv: nttP1NegInv, r2: nttP1R2, oneMont: nttP1One, primRoot: nttG1},
	{mod: nttP2, mod2: 2 * nttP2, negInv: nttP2NegInv, r2: nttP2R2, oneMont: nttP2One, primRoot: nttG2},
	{mod: nttP3, mod2: 2 * nttP3, negInv: nttP3NegInv, r2: nttP3R2, oneMont: nttP3One, primRoot: nttG3},
}

// Tables de racines par premier et par étage, remplies à la demande par sync.Once (zéro coût au démarrage et sûr en concurrence).
var (
	nttRootsOnce [3]sync.Once
	nttFwdRoot   [3][52]uint64 // racine primitive 2^k-ième en forme de Montgomery
	nttInvRoot   [3][52]uint64 // son inverse mod P en forme de Montgomery

	nttFwdStageOnce [3][nttSmallMaxStages]sync.Once
	nttFwdStage     [3][nttSmallMaxStages][]uint64
	nttInvStageOnce [3][nttSmallMaxStages]sync.Once
	nttInvStage     [3][nttSmallMaxStages][]uint64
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
				// BCE : prouve au compilateur que j et j+1 restent dans les bornes jusqu'à limit-1.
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
				// BCE : prouve au compilateur que j et j+1 restent dans les bornes jusqu'à limit-1.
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

	// Pré-charger les tables des étages bas avant le fan-out pour zéro contention sync.Once dans les travailleurs.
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
			_ = bs[len(as)-1] // BCE sur bs[i]
			for i := range as {
				as[i] = montMulLazy(as[i], bs[i], mod, negInv)
			}
		}(start, end)
	}
	wg.Wait()
}

// crtStep2 calcule k1[i] = ((r2[i] - r1[i]) * P1^-1) mod P2 sans division (P1 < 3*P2), dès la sortie du 2e premier.
func crtStep2(r1, r2, k1 []uint64) {
	n := len(r1)
	if n == 0 {
		return
	}
	workers := nttWorkers(n)
	runRange := func(s, e int) {
		if s >= e {
			return
		}
		r1s, r2s, k1s := r1[s:e], r2[s:e], k1[s:e]
		_ = r2s[len(r1s)-1] // BCE sur r2s[i] et k1s[i]
		_ = k1s[len(r1s)-1]
		for i := range r1s {
			v1 := r1s[i]
			if v1 >= nttP2 {
				v1 -= nttP2
				if v1 >= nttP2 {
					v1 -= nttP2
				}
			}
			diff := r2s[i] + nttP2 - v1
			if diff >= nttP2 {
				diff -= nttP2
			}
			k1s[i] = montMulStrict(diff, crtInvP1ModP2Mont, nttP2, nttP2NegInv)
		}
	}
	if workers == 1 {
		runRange(0, n)
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for wid := range workers {
		start := n * wid / workers
		end := n * (wid + 1) / workers
		go func(s, e int) {
			defer wg.Done()
			runRange(s, e)
		}(start, end)
	}
	wg.Wait()
}

type carry128 struct {
	hi, lo uint64
}

// crtGarnerChunk reconstruit r1[s:e] en 192 bits (r1 + k1*P1 + k2*P1*P2) et propage la retenue locale en base `base`.
func crtGarnerChunk(r1, k1, r3 []uint64, base uint64) carry128 {
	if len(r1) == 0 {
		return carry128{}
	}
	_ = k1[len(r1)-1] // BCE sur k1[i] et r3[i] dans la boucle interne
	_ = r3[len(r1)-1]
	var cHi, cLo uint64
	isBase32 := base == base32
	for i := range r1 {
		v1 := r1[i]
		vk1 := k1[i]
		v3 := r3[i]

		// v1 mod P3 sans division : P1 < 4*P3.
		r1m3 := v1
		if r1m3 >= 2*nttP3 {
			r1m3 -= 2 * nttP3
		}
		if r1m3 >= nttP3 {
			r1m3 -= nttP3
		}
		// vk1 mod P3 sans division : P2 < 2*P3.
		k1m3 := vk1
		if k1m3 >= nttP3 {
			k1m3 -= nttP3
		}
		k1p1m3 := montMulStrict(k1m3, crtP1ModP3Mont, nttP3, nttP3NegInv)
		v12m3 := r1m3 + k1p1m3
		if v12m3 >= nttP3 {
			v12m3 -= nttP3
		}
		diff3 := v3 + nttP3 - v12m3
		if diff3 >= nttP3 {
			diff3 -= nttP3
		}
		k2 := montMulStrict(diff3, crtInvP1P2ModP3Mont, nttP3, nttP3NegInv)

		// Reconstruction 192 bits exacte : w = v1 + vk1*P1 + k2*(P1*P2) + (cHi, cLo) < 2^184.
		t1, t0 := bits.Mul64(vk1, nttP1)
		w0, c0 := bits.Add64(t0, v1, 0)
		w1 := t1 + c0 // v1 + vk1*P1 < P1*P2 < 2^123 : aucune retenue vers w2

		a1, a0 := bits.Mul64(k2, crtP1P2Lo)
		b2, b1 := bits.Mul64(k2, crtP1P2Hi)

		w0, c0 = bits.Add64(w0, a0, 0)
		var c1 uint64
		w1, c1 = bits.Add64(w1, a1, c0)
		w2 := b2 + c1
		w1, c1 = bits.Add64(w1, b1, 0)
		w2 += c1

		w0, c0 = bits.Add64(w0, cLo, 0)
		w1, c1 = bits.Add64(w1, cHi, c0)
		w2 += c1

		if isBase32 {
			// Précondition base 2^32 : chaque produit de convolution vaut < 2^28 * 2^64 = 2^92 < 2^128, donc w2 == 0
			// (et le décalage w2<<32 reste exact jusqu'à w2 < 2^32, sans troncature possible).
			r1[i] = w0 & 0xFFFFFFFF
			cLo = (w0 >> 32) | (w1 << 32)
			cHi = (w1 >> 32) | (w2 << 32)
		} else {
			// w2 < 3,03e16 < 10^18 = base : les deux Div64 ne peuvent jamais déborder.
			q1, rem1 := bits.Div64(w2, w1, base)
			q0, rem0 := bits.Div64(rem1, w0, base)
			r1[i] = rem0
			cHi, cLo = q1, q0
		}
	}
	return carry128{hi: cHi, lo: cLo}
}

// crtStep3AndCarry termine le CRT de Garner 192 bits sur place dans r1 (zéro tableau de sortie supplémentaire) en parallèle.
func crtStep3AndCarry(r1, k1, r3 []uint64, base uint64) []uint64 {
	n := len(r1)
	workers := nttWorkers(n)
	var finalCarry carry128

	if workers == 1 {
		finalCarry = crtGarnerChunk(r1, k1, r3, base)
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
				carries[w] = crtGarnerChunk(r1[s:e], k1[s:e], r3[s:e], base)
			}(wid)
		}
		wg.Wait()

		// Propagation séquentielle exacte des retenues entre blocs (touche typiquement 1 à 3 limbes par bloc).
		isBase32 := base == base32
		var cHi, cLo uint64
		for w := 0; w < workers-1; w++ {
			var c uint64
			cLo, c = bits.Add64(cLo, carries[w].lo, 0)
			cHi += carries[w].hi + c
			for i := starts[w+1]; i < starts[w+2] && (cHi != 0 || cLo != 0); i++ {
				sLo, cc := bits.Add64(cLo, r1[i], 0)
				sHi := cHi + cc
				if isBase32 {
					r1[i] = sLo & 0xFFFFFFFF
					cLo = (sLo >> 32) | (sHi << 32)
					cHi = sHi >> 32
				} else {
					q1, rem1 := bits.Div64(0, sHi, base)
					q0, rem0 := bits.Div64(rem1, sLo, base)
					r1[i] = rem0
					cHi, cLo = q1, q0
				}
			}
		}
		var c uint64
		cLo, c = bits.Add64(cLo, carries[workers-1].lo, 0)
		cHi += carries[workers-1].hi + c
		finalCarry = carry128{hi: cHi, lo: cLo}
	}

	// Filet défensif : ajoute une éventuelle retenue résiduelle (toujours nulle pour un produit exact de taille len(x)+len(y)).
	out := r1
	cHi, cLo := finalCarry.hi, finalCarry.lo
	for cHi != 0 || cLo != 0 {
		if base == base32 {
			out = append(out, cLo&0xFFFFFFFF)
			cLo = (cLo >> 32) | (cHi << 32)
			cHi >>= 32
		} else {
			q1, rem1 := bits.Div64(0, cHi, base)
			q0, rem0 := bits.Div64(rem1, cLo, base)
			out = append(out, rem0)
			cHi, cLo = q1, q0
		}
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

// mulSchoolbook multiplie deux petits nombres (en base 2^32 ou 10^18) sans payer l'amorce NTT.
func mulSchoolbook(x, y []uint64, base uint64) []uint64 {
	if len(x) == 0 || len(y) == 0 {
		return nil
	}
	out := make([]uint64, len(x)+len(y))
	if base == base32 {
		for i, xi := range x {
			var carry uint64
			for j, yj := range y {
				prod := xi*yj + out[i+j] + carry
				out[i+j] = prod & 0xFFFFFFFF
				carry = prod >> 32
			}
			out[i+len(y)] += carry
		}
		return trimLimbs(out)
	}
	for i, xi := range x {
		var carry uint64
		for j, yj := range y {
			// Max (10^18-1)^2 + 2*(10^18-1) = 10^36 - 1 : hi < 5,43e16 < base, un seul Div64 suffit.
			hi, lo := bits.Mul64(xi, yj)
			var c uint64
			lo, c = bits.Add64(lo, out[i+j], 0)
			hi += c
			lo, c = bits.Add64(lo, carry, 0)
			hi += c
			carry, out[i+j] = bits.Div64(hi, lo, base)
		}
		out[i+len(y)] += carry
	}
	return trimLimbs(out)
}

// squareNTT calcule x^2 en 2 transformées par premier (au lieu de 3) et un seul tampon NTT de taille nttLen.
func squareNTT(x []uint64, base uint64) []uint64 {
	if len(x) == 0 {
		return nil
	}
	if len(x) < schoolbookLimbs {
		return mulSchoolbook(x, x, base)
	}
	outLen := 2 * len(x)
	nttLen := nextPow2(outLen)
	if nttLen >= nttGCBeforeLen {
		// Libérer les tampons morts du bit précédent avant d'allouer >= 64 Mio (maintient la RAM pic < 6 Gio à 10B).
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

	// Premier 2 : combinaison CRT immédiate dans k1 sans conserver r2.
	copy(bufA, x)
	clear(bufA[len(x):])
	nttForwardDIF(bufA, 1)
	nttPointwiseSquare(bufA, 1)
	nttInverseDITAndScale(bufA, outLen, 1)
	k1 := make([]uint64, outLen)
	crtStep2(r1, bufA[:outLen], k1)

	// Premier 3 : reconstruction Garner 192 bits sur place dans r1.
	copy(bufA, x)
	clear(bufA[len(x):])
	nttForwardDIF(bufA, 2)
	nttPointwiseSquare(bufA, 2)
	nttInverseDITAndScale(bufA, outLen, 2)
	return crtStep3AndCarry(r1, k1, bufA[:outLen], base)
}

// mulNTT calcule x * y par NTT Montgomery 3 premiers et CRT de Garner incrémental 192 bits.
func mulNTT(x, y []uint64, base uint64) []uint64 {
	if len(x) == 0 || len(y) == 0 {
		return nil
	}
	if len(x) < schoolbookLimbs || len(y) < schoolbookLimbs {
		return mulSchoolbook(x, y, base)
	}
	outLen := len(x) + len(y)
	nttLen := nextPow2(outLen)
	if nttLen >= nttGCBeforeLen {
		// Libérer les tampons morts avant l'allocation de deux grands tampons NTT (RAM pic ~4,6 Gio à 10B).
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

	// Premier 2
	copy(bufA, x)
	clear(bufA[len(x):])
	copy(bufB, y)
	clear(bufB[len(y):])
	nttForwardDIF(bufA, 1)
	nttForwardDIF(bufB, 1)
	nttPointwiseMul(bufA, bufB, 1)
	nttInverseDITAndScale(bufA, outLen, 1)
	k1 := make([]uint64, outLen)
	crtStep2(r1, bufA[:outLen], k1)

	// Premier 3 : libère bufB dès le produit point à point pour réduire la pression mémoire avant le CRT.
	copy(bufA, x)
	clear(bufA[len(x):])
	copy(bufB, y)
	clear(bufB[len(y):])
	nttForwardDIF(bufA, 2)
	nttForwardDIF(bufB, 2)
	nttPointwiseMul(bufA, bufB, 2)
	bufB = nil
	nttInverseDITAndScale(bufA, outLen, 2)
	return crtStep3AndCarry(r1, k1, bufA[:outLen], base)
}

// Opérations linéaires sur limbes (base 2^32 ou 10^18) utilisées par fastLimbs et matrixLimbs.

func addLimbSlices(a, b []uint64, base uint64) []uint64 {
	if len(a) < len(b) {
		a, b = b, a
	}
	out := make([]uint64, len(a), len(a)+1)
	var carry uint64
	for i, y := range b {
		s := a[i] + y + carry
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		out[i] = s
	}
	for i := len(b); i < len(a); i++ {
		s := a[i] + carry
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		out[i] = s
	}
	if carry != 0 {
		out = append(out, carry)
	}
	return out
}

func addLimbInPlace(a, b []uint64, base uint64) []uint64 {
	if len(b) > len(a) {
		a = append(a, make([]uint64, len(b)-len(a))...)
	}
	var carry uint64
	for i, y := range b {
		s := a[i] + y + carry
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		a[i] = s
	}
	for i := len(b); i < len(a) && carry != 0; i++ {
		s := a[i] + carry
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		a[i] = s
	}
	if carry != 0 {
		a = append(a, carry)
	}
	return a
}

// subLimbInPlace calcule a = a - b sur place (précondition : a >= b).
func subLimbInPlace(a, b []uint64, base uint64) []uint64 {
	var borrow uint64
	for i, y := range b {
		sub := y + borrow
		if a[i] >= sub {
			a[i] -= sub
			borrow = 0
		} else {
			a[i] = a[i] + base - sub
			borrow = 1
		}
	}
	for i := len(b); i < len(a) && borrow != 0; i++ {
		if a[i] >= borrow {
			a[i] -= borrow
			borrow = 0
		} else {
			a[i] = a[i] + base - borrow
			borrow = 1
		}
	}
	return trimLimbs(a)
}

// addSmallLimbInPlace ajoute delta (petit entier < base) à a sur place.
func addSmallLimbInPlace(a []uint64, delta, base uint64) []uint64 {
	if delta == 0 {
		return a
	}
	if len(a) == 0 {
		return []uint64{delta}
	}
	carry := delta
	for i := 0; i < len(a) && carry != 0; i++ {
		s := a[i] + carry
		if s >= base {
			a[i] = s - base
			carry = 1
		} else {
			a[i] = s
			carry = 0
		}
	}
	if carry != 0 {
		a = append(a, carry)
	}
	return a
}

// subSmallLimbInPlace soustrait delta (petit entier < base) à a sur place (précondition : a >= delta).
func subSmallLimbInPlace(a []uint64, delta, base uint64) []uint64 {
	borrow := delta
	for i := 0; i < len(a) && borrow != 0; i++ {
		if a[i] >= borrow {
			a[i] -= borrow
			borrow = 0
		} else {
			a[i] = a[i] + base - borrow
			borrow = 1
		}
	}
	return trimLimbs(a)
}

// fastMidInPlace fusionne sa = 4*sa - sc + delta (delta = ±2) en une seule passe sans division ni allocation supplémentaire.
func fastMidInPlace(sa, sc []uint64, delta int64, base uint64) []uint64 {
	n := max(len(sa), len(sc))
	if len(sa) < n {
		sa = append(sa, make([]uint64, n-len(sa))...)
	}
	ib := int64(base)
	carry := delta
	for i := range n {
		var y int64
		if i < len(sc) {
			y = int64(sc[i])
		}
		// 4*10^18 < 2^63 : aucun débordement int64, et au plus 2 emprunts ou 3 retenues.
		s := 4*int64(sa[i]) - y + carry
		var next int64
		for s < 0 {
			s += ib
			next--
		}
		for s >= ib {
			s -= ib
			next++
		}
		sa[i] = uint64(s)
		carry = next
	}
	if carry > 0 {
		sa = append(sa, uint64(carry))
	}
	return trimLimbs(sa)
}

// addTwiceIntoC calcule c = a + 2*c sur place en une seule passe (précondition : a >= c, donc len(a) >= len(c)).
func addTwiceIntoC(a, c []uint64, base uint64) []uint64 {
	if len(c) < len(a) {
		c = append(c, make([]uint64, len(a)-len(c))...)
	}
	var carry uint64
	for i, ai := range a {
		s := ai + 2*c[i] + carry
		carry = 0
		for s >= base {
			s -= base
			carry++
		}
		c[i] = s
	}
	if carry != 0 {
		c = append(c, carry)
	}
	return trimLimbs(c)
}

// fastOddFactorsInPlace transforme (a, c) en (2a + c, 2a - c) sur place en une seule passe (précondition : a >= c).
func fastOddFactorsInPlace(a, c []uint64, base uint64) ([]uint64, []uint64) {
	if len(c) < len(a) {
		c = append(c, make([]uint64, len(a)-len(c))...)
	}
	ib := int64(base)
	var carryY uint64
	var carryX int64
	for i := range a {
		ai, ci := a[i], c[i]
		sy := 2*ai + ci + carryY
		carryY = 0
		for sy >= base {
			sy -= base
			carryY++
		}
		a[i] = sy

		sx := 2*int64(ai) - int64(ci) + carryX
		carryX = 0
		if sx < 0 {
			sx += ib
			carryX = -1
		} else if sx >= ib {
			sx -= ib
			carryX = 1
		}
		c[i] = uint64(sx)
	}
	if carryY != 0 {
		a = append(a, carryY)
	}
	if carryX > 0 {
		c = append(c, uint64(carryX))
	}
	return trimLimbs(a), trimLimbs(c)
}

// fastLimbs calcule F(n) par doublement rapide (formules de GMP) en base `base` (2^32 ou 10^18) via NTT.
// Dernier bit en un seul produit : F(2k) = F(k)(F(k)+2F(k-1)), F(2k+1) = (2F(k)-F(k-1))(2F(k)+F(k-1)) + 2(-1)^k.
func fastLimbs(n int, base uint64) []uint64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []uint64{1}
	}
	a := []uint64{1} // F(1)
	var c []uint64   // F(0) = 0
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		sa := squareNTT(a, base)
		a = nil // libère F(k) avant le deuxième carré pour plafonner le pic mémoire
		sc := squareNTT(c, base)
		c = nil
		odd := addLimbSlices(sa, sc, base) // F(2k-1)
		delta := int64(-2)
		if n>>(i+1)&1 == 0 { // k est pair
			delta = 2
		}
		mid := fastMidInPlace(sa, sc, delta, base) // F(2k+1) = 4F(k)^2 - F(k-1)^2 + 2(-1)^k
		// even = mid - odd, écrit dans un tampon propre sans écraser mid si le bit vaut 1.
		var even []uint64
		if n>>i&1 == 1 {
			even = subLimbInPlace(append(sc[:0], mid...), odd, base)
			a, c = mid, even
		} else {
			even = subLimbInPlace(mid, odd, base)
			a, c = even, odd
		}
	}
	// Dernier bit en un seul produit (même économie que PERF-GO-13 sur le chemin NTT).
	if n&1 == 0 {
		c = addTwiceIntoC(a, c, base) // F(k) + 2F(k-1), sur place dans c
		return mulNTT(a, c, base)
	}
	a, c = fastOddFactorsInPlace(a, c, base) // a = 2F(k)+F(k-1), c = 2F(k)-F(k-1)
	odd := mulNTT(c, a, base)
	if n>>1&1 == 0 {
		return addSmallLimbInPlace(odd, 2, base)
	}
	return subSmallLimbInPlace(odd, 2, base)
}

// matrixLimbs calcule F(n) par exponentiation de la matrice symétrique [[a,b],[b,c]] en base `base` (2^32 ou 10^18) via NTT.
func matrixLimbs(n int, base uint64) []uint64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []uint64{1}
	}
	a, b := []uint64{1}, []uint64{1} // Q^1 = [[1,1],[1,0]]
	var c []uint64
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		aa := squareNTT(a, base)
		a = nil // libère chaque opérande dès qu'il a servi pour plafonner le pic mémoire
		bb := squareNTT(b, base)
		b = nil
		cc := squareNTT(c, base)
		c = nil
		a = addLimbInPlace(aa, bb, base) // a' = a^2 + b^2
		c = addLimbInPlace(cc, bb, base) // c' = c^2 + b^2
		// b' = a' - c', écrit dans bb dont le contenu a déjà servi.
		b = subLimbInPlace(append(bb[:0], a...), c, base)
		if n>>i&1 == 1 {
			// fois Q : (a', b', c') = (a+b, a, b), calculé sur place dans c.
			c = addLimbInPlace(append(c[:0], a...), b, base)
			a, b, c = c, a, b
		}
	}
	// Dernier bit : seul F(n) est calculé en un seul produit (b(a+c) pour pair; Cassini a(a+c) - (-1)^k pour impair).
	if n&1 == 0 {
		a = addLimbInPlace(a, c, base)
		c = nil
		return mulNTT(a, b, base) // b(a+c)
	}
	b = nil
	c = addLimbInPlace(c, a, base) // a + c, sur place dans c
	odd := mulNTT(a, c, base)
	if n>>1&1 == 0 { // k = n >> 1 est pair : a(a+c) - 1
		return subSmallLimbInPlace(odd, 1, base)
	}
	return addSmallLimbInPlace(odd, 1, base) // k impair : a(a+c) + 1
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

// fastNTT et matrixNTT accélèrent la seam 1 Fib(n, algo) (*big.Int) en O(N log N) aux grands indices.
func fastNTT(n int) *big.Int {
	return limbs32ToBigInt(fastLimbs(n, base32))
}

func matrixNTT(n int) *big.Int {
	return limbs32ToBigInt(matrixLimbs(n, base32))
}
