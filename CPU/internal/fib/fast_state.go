package fib

import (
	"runtime"
	"runtime/debug"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

type fastState struct {
	fk             arith.Nat
	fk1            arith.Nat
	t1             arith.Nat
	t2             arith.Nat
	t3             arith.Nat
	arena          *Arena
	arenaCapLimbs  int
	bump           *arith.Bump
	fftBumpCap     int
	targetN        uint64
	detachedResult arith.Nat
	detachedLucas  arith.Nat
	fftWarmed      bool
	nttEntered     bool
}

func (s *fastState) reset() {
	s.fk = nil
	s.fk1 = nil
	s.t1 = nil
	s.t2 = nil
	s.t3 = nil
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false
}

func (s *fastState) prepareForN(eng *arith.Engine, n uint64) {
	s.targetN = n
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false

	if n <= 1000 {
		if s.arena != nil {
			s.arena.Reset()
		}
		s.fftBumpCap = 0
		return
	}

	limbsNeeded, slotLimbs, totalLimbs := ArenaSizingForN(n)
	if s.arena == nil || s.arenaCapLimbs < totalLimbs {
		s.arena = NewArena(n)
		s.arenaCapLimbs = s.arena.CapacityLimbs()
	} else {
		s.arena.Reset()
	}

	s.fk = s.arena.Alloc(slotLimbs)
	s.fk1 = s.arena.Alloc(slotLimbs)
	s.t1 = s.arena.Alloc(slotLimbs)
	s.t2 = s.arena.Alloc(slotLimbs)
	s.t3 = s.arena.Alloc(slotLimbs)

	bumpTarget := limbsNeeded + fftSafetyMarginLimbs
	if eng != nil {
		if nttThresh := eng.NTTThresholdLimbs(); nttThresh > 0 && bumpTarget > nttThresh {
			bumpTarget = nttThresh
		}
	}
	s.fftBumpCap = arith.EstimateTransformBumpCapacity(bumpTarget)
}

func clearStateAliases(s *fastState) {
	s.fk = nil
	s.fk1 = nil
	s.t1 = nil
	s.t2 = nil
	s.t3 = nil
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false
}

func natOverLimit(x arith.Nat) bool {
	return x.BitLen() > MaxPooledBitLen
}

func finalizeFastStateReleaseTo(s *fastState, put func(*fastState)) {
	if s == nil {
		return
	}

	// Step 1: evaluate overLimit while slots still reflect the true bit length.
	overLimit := natOverLimit(s.fk) || natOverLimit(s.fk1) ||
		natOverLimit(s.t1) || natOverLimit(s.t2) || natOverLimit(s.t3)

	// Step 2: unconditionally clear all Nat slot aliases.
	clearStateAliases(s)
	s.targetN = 0

	// Step 3: reset bump and arena, dropping oversized (> 50M limbs) backing.
	if s.bump != nil {
		s.bump.Reset()
		if s.bump.Cap() > maxArenaPoolLimbs {
			s.bump.Release()
			s.bump = nil
			s.fftBumpCap = 0
		}
	}
	if s.arena != nil {
		s.arena.Reset()
		if s.arenaCapLimbs > maxArenaPoolLimbs {
			s.arena = nil
			s.arenaCapLimbs = 0
			s.bump.Release()
			s.bump = nil
			s.fftBumpCap = 0
		}
	}

	// Step 4: drop oversized state after alias cleanup, or return to sink.
	if overLimit {
		s.bump.Release()
		s.bump = nil
		s.fftBumpCap = 0
		return
	}
	if put != nil {
		put(s)
	}
}

func (s *fastState) releaseArenaBeforeGiantFinal(eng *arith.Engine) {
	clearStateAliases(s)
	s.arena = nil
	s.arenaCapLimbs = 0
	s.bump.Discard()
	s.bump = nil
	s.fftBumpCap = 0
	if eng != nil {
		eng.PurgeLargePools()
	}
	runtime.GC()
	debug.FreeOSMemory()
}
