package arith

import (
	"container/list"
	"sync"
)

const (
	nttPlanCacheMaxEntries = 18
	nttColStripWidth       = 16
	nttTilePad             = 8
)

type nttRadix4StageTw struct {
	step int
	tw1  []uint64
	tw2  []uint64
	tw3  []uint64
}

type nttPow2Twiddles struct {
	log2L     int
	w4        uint64
	topHalfTw []uint64
	r4Stages  []nttRadix4StageTw
}

type nttPlan struct {
	n        int
	r0       int
	k        int
	primeIdx int
	rows     int
	cols     int
	m        int
	colLog2  int
	mLog2    int

	colBitRev []int
	colFwdTw  nttPow2Twiddles
	colInvTw  nttPow2Twiddles
	rowFwdTw  nttPow2Twiddles
	rowInvTw  nttPow2Twiddles

	w3       uint64
	w3Inv    uint64
	r3FwdTw  [2][]uint64
	r3InvTw  [2][]uint64
	r5Consts nttRadix5Consts
	r5FwdTw  [4][]uint64
	r5InvTw  [4][]uint64

	colStepFwd []uint64
	colStepInv []uint64
	invNScale  uint64
	bytesUsed  int64
}

type nttTriplePlan struct {
	n         int
	r0        int
	k         int
	plans     [3]*nttPlan
	bytesUsed int64
}

type nttPlanKey struct {
	n  int
	r0 int
	k  int
}

type nttPlanCacheEntry struct {
	key  nttPlanKey
	plan *nttTriplePlan
}

type nttPlanCache struct {
	mu       sync.Mutex
	maxBytes int64
	curBytes int64
	lru      *list.List
	entries  map[nttPlanKey]*list.Element
}

func newNTTPlanCache(maxBytes int) *nttPlanCache {
	if maxBytes < 0 {
		return &nttPlanCache{maxBytes: -1}
	}
	return &nttPlanCache{
		maxBytes: int64(maxBytes),
		lru:      list.New(),
		entries:  make(map[nttPlanKey]*list.Element, nttPlanCacheMaxEntries),
	}
}

func (c *nttPlanCache) len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func (c *nttPlanCache) bytes() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.curBytes
}

func (c *nttPlanCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.curBytes = 0
	if c.lru != nil {
		c.lru.Init()
	}
	clear(c.entries)
	c.mu.Unlock()
}

func (c *nttPlanCache) get(key nttPlanKey) *nttTriplePlan {
	if c == nil || c.maxBytes < 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.lru.MoveToFront(elem)
		return elem.Value.(nttPlanCacheEntry).plan
	}
	return nil
}

func (c *nttPlanCache) put(key nttPlanKey, tp *nttTriplePlan) *nttTriplePlan {
	if c == nil || c.maxBytes < 0 || c.maxBytes > 0 && tp.bytesUsed > c.maxBytes {
		return tp
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.lru.MoveToFront(elem)
		return elem.Value.(nttPlanCacheEntry).plan
	}
	elem := c.lru.PushFront(nttPlanCacheEntry{key: key, plan: tp})
	c.entries[key] = elem
	c.curBytes += tp.bytesUsed
	for len(c.entries) > nttPlanCacheMaxEntries || (c.maxBytes > 0 && c.curBytes > c.maxBytes && c.lru.Len() > 1) {
		back := c.lru.Back()
		if back == nil {
			break
		}
		evicted := c.lru.Remove(back).(nttPlanCacheEntry)
		delete(c.entries, evicted.key)
		c.curBytes -= evicted.plan.bytesUsed
	}
	return tp
}

func nttSelectShape(minLen int) (n, r0, k int, err error) {
	n, r0, k = nttNext5Smooth(minLen)
	if n == 0 {
		return 0, 0, 0, ErrNTTLimitExceeded
	}
	return n, r0, k, nil
}

func (e *Engine) getNTTTriplePlan(minLen int) (*nttTriplePlan, error) {
	n, r0, k, err := nttSelectShape(minLen)
	if err != nil {
		return nil, err
	}
	key := nttPlanKey{n: n, r0: r0, k: k}
	if cached := e.nttPlans.get(key); cached != nil {
		return cached, nil
	}
	tp := buildNTTTriplePlan(n, r0, k)
	return e.nttPlans.put(key, tp), nil
}

func buildNTTTriplePlan(n, r0, k int) *nttTriplePlan {
	tp := &nttTriplePlan{n: n, r0: r0, k: k}
	for pIdx := range 3 {
		pl := newNTTPlan(n, r0, k, pIdx)
		tp.plans[pIdx] = pl
		tp.bytesUsed += pl.bytesUsed
	}
	return tp
}

func buildBitRevTable(log2Len int) []int {
	length := 1 << log2Len
	rev := make([]int, length)
	half := length >> 1
	for i := 1; i < length; i++ {
		bit := rev[i>>1] >> 1
		if i&1 != 0 {
			bit |= half
		}
		rev[i] = bit
	}
	return rev
}

type twiddleArena struct {
	buf []uint64
	off int
}

func (a *twiddleArena) next(n int) []uint64 {
	end := a.off + n
	s := a.buf[a.off:end:end]
	a.off = end
	return s
}

func (a *twiddleArena) fillPowerTable(length int, rootStd uint64, primeIdx int) []uint64 {
	tbl := a.next(length)
	cur := uint64(1)
	for i := range length {
		tbl[i] = nttToDomain(cur, primeIdx)
		cur = nttMulModStd(cur, rootStd, primeIdx)
	}
	return tbl
}

func pow2TwiddleWords(log2L int) int {
	words := 0
	rem := log2L
	if rem&1 != 0 {
		words += 1 << (rem - 1)
		rem--
	}
	for rem > 2 {
		words += 3 * (1 << (rem - 2))
		rem -= 2
	}
	return words
}

func buildPow2Twiddles(arena *twiddleArena, log2L int, omegaLStd uint64, primeIdx int) nttPow2Twiddles {
	w4Std := nttPowMod(omegaLStd, uint64(1)<<(log2L-2), primeIdx)
	res := nttPow2Twiddles{
		log2L: log2L,
		w4:    nttToDomain(w4Std, primeIdx),
	}

	remLog2 := log2L
	curRoot := omegaLStd
	if remLog2&1 != 0 {
		half := 1 << (remLog2 - 1)
		res.topHalfTw = arena.fillPowerTable(half, curRoot, primeIdx)
		curRoot = nttMulModStd(curRoot, curRoot, primeIdx)
		remLog2--
	}

	numR4 := (remLog2 - 2) / 2
	if numR4 > 0 {
		res.r4Stages = make([]nttRadix4StageTw, 0, numR4)
	}
	for remLog2 > 2 {
		step := 1 << (remLog2 - 2)
		r2 := nttMulModStd(curRoot, curRoot, primeIdx)
		r3 := nttMulModStd(r2, curRoot, primeIdx)
		res.r4Stages = append(res.r4Stages, nttRadix4StageTw{
			step: step,
			tw1:  arena.fillPowerTable(step, curRoot, primeIdx),
			tw2:  arena.fillPowerTable(step, r2, primeIdx),
			tw3:  arena.fillPowerTable(step, r3, primeIdx),
		})
		curRoot = nttMulModStd(r2, r2, primeIdx)
		remLog2 -= 2
	}
	return res
}

func initRadix3Plan(arena *twiddleArena, plan *nttPlan, omegaCStd, omegaCInvStd uint64) {
	m := plan.m
	mU64 := uint64(1) << plan.mLog2
	pIdx := plan.primeIdx
	plan.w3 = nttToDomain(nttPowMod(omegaCStd, mU64, pIdx), pIdx)
	plan.w3Inv = nttToDomain(nttPowMod(omegaCInvStd, mU64, pIdx), pIdx)

	wC2 := nttMulModStd(omegaCStd, omegaCStd, pIdx)
	wCI2 := nttMulModStd(omegaCInvStd, omegaCInvStd, pIdx)
	plan.r3FwdTw[0] = arena.fillPowerTable(m, omegaCStd, pIdx)
	plan.r3FwdTw[1] = arena.fillPowerTable(m, wC2, pIdx)
	plan.r3InvTw[0] = arena.fillPowerTable(m, omegaCInvStd, pIdx)
	plan.r3InvTw[1] = arena.fillPowerTable(m, wCI2, pIdx)
}

func initRadix5Plan(arena *twiddleArena, plan *nttPlan, omegaCStd, omegaCInvStd uint64) {
	m := plan.m
	mU64 := uint64(1) << plan.mLog2
	pIdx := plan.primeIdx
	w5Std := nttPowMod(omegaCStd, mU64, pIdx)
	plan.r5Consts = makeRadix5Consts(w5Std, pIdx)

	curFwd := omegaCStd
	curInv := omegaCInvStd
	for p := range 4 {
		plan.r5FwdTw[p] = arena.fillPowerTable(m, curFwd, pIdx)
		plan.r5InvTw[p] = arena.fillPowerTable(m, curInv, pIdx)
		curFwd = nttMulModStd(curFwd, omegaCStd, pIdx)
		curInv = nttMulModStd(curInv, omegaCInvStd, pIdx)
	}
}

func r0Uint64(r0 int) uint64 {
	switch r0 {
	case 3:
		return 3
	case 5:
		return 5
	default:
		return 1
	}
}

func pow2TwiddleBytes(tw *nttPow2Twiddles) int64 {
	words := len(tw.topHalfTw)
	for i := range tw.r4Stages {
		words += len(tw.r4Stages[i].tw1) + len(tw.r4Stages[i].tw2) + len(tw.r4Stages[i].tw3)
	}
	return int64(words) * 8
}

func estimatePlanBytes(plan *nttPlan) int64 {
	bytes := int64(len(plan.colBitRev))*8 +
		int64(len(plan.colStepFwd)+len(plan.colStepInv))*8 +
		pow2TwiddleBytes(&plan.colFwdTw) +
		pow2TwiddleBytes(&plan.colInvTw) +
		pow2TwiddleBytes(&plan.rowFwdTw) +
		pow2TwiddleBytes(&plan.rowInvTw)
	for i := range 2 {
		bytes += int64(len(plan.r3FwdTw[i])+len(plan.r3InvTw[i])) * 8
	}
	for i := range 4 {
		bytes += int64(len(plan.r5FwdTw[i])+len(plan.r5InvTw[i])) * 8
	}
	return bytes + 512
}

func newNTTPlan(n, r0, k, primeIdx int) *nttPlan {
	colLog2 := k / 2
	mLog2 := k - colLog2
	rows := 1 << colLog2
	m := 1 << mLog2
	cols := r0 * m

	rowsU64 := uint64(1) << colLog2
	mU64 := uint64(1) << mLog2
	r0U64 := r0Uint64(r0)
	colsU64 := r0U64 * mU64
	nU64 := rowsU64 * colsU64

	spec := nttPrimes[primeIdx]
	omegaNStd := nttPowMod(spec.g, (spec.p-1)/nU64, primeIdx)
	omegaNInvStd := nttInvMod(omegaNStd, primeIdx)

	omegaRStd := nttPowMod(omegaNStd, colsU64, primeIdx)
	omegaRInvStd := nttPowMod(omegaNInvStd, colsU64, primeIdx)
	omegaCStd := nttPowMod(omegaNStd, rowsU64, primeIdx)
	omegaCInvStd := nttPowMod(omegaNInvStd, rowsU64, primeIdx)
	omegaMStd := nttPowMod(omegaCStd, r0U64, primeIdx)
	omegaMInvStd := nttPowMod(omegaCInvStd, r0U64, primeIdx)

	totalWords := 2*pow2TwiddleWords(colLog2) + 2*pow2TwiddleWords(mLog2) + 2*cols
	switch r0 {
	case 3:
		totalWords += 4 * m
	case 5:
		totalWords += 8 * m
	}
	arena := twiddleArena{buf: make([]uint64, totalWords)}

	plan := &nttPlan{
		n:          n,
		r0:         r0,
		k:          k,
		primeIdx:   primeIdx,
		rows:       rows,
		cols:       cols,
		m:          m,
		colLog2:    colLog2,
		mLog2:      mLog2,
		colBitRev:  buildBitRevTable(colLog2),
		colFwdTw:   buildPow2Twiddles(&arena, colLog2, omegaRStd, primeIdx),
		colInvTw:   buildPow2Twiddles(&arena, colLog2, omegaRInvStd, primeIdx),
		rowFwdTw:   buildPow2Twiddles(&arena, mLog2, omegaMStd, primeIdx),
		rowInvTw:   buildPow2Twiddles(&arena, mLog2, omegaMInvStd, primeIdx),
		colStepFwd: arena.fillPowerTable(cols, omegaNStd, primeIdx),
		colStepInv: arena.fillPowerTable(cols, omegaNInvStd, primeIdx),
		invNScale:  nttInvMod(nU64, primeIdx),
	}
	switch r0 {
	case 3:
		initRadix3Plan(&arena, plan, omegaCStd, omegaCInvStd)
	case 5:
		initRadix5Plan(&arena, plan, omegaCStd, omegaCInvStd)
	}
	plan.bytesUsed = estimatePlanBytes(plan)
	return plan
}
