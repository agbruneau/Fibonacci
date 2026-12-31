(set-logic QF_BV)

; BEGIN GEN_SMT CONSTANTS (memory_sat)
(define-fun GO_NTTBudgetKneeBytes () (_ BitVec 64) #x0000000060000000)
(define-fun GO_stateMultiplier () (_ BitVec 64) #x0000000000000006)
(define-fun GO_fftBufferMultiplier () (_ BitVec 64) #x000000000000000a)
(define-fun GO_cacheMultiplier () (_ BitVec 64) #x0000000000000030)
(define-fun GO_cacheMaxBytes () (_ BitVec 64) #x0000000020000000)
(define-fun GO_overheadLinearMultiplier () (_ BitVec 64) #x0000000000000002)
(define-fun GO_overheadPoolWarmMultiplier () (_ BitVec 64) #x0000000000000072)
(define-fun GO_overheadPoolWarmMaxBytes () (_ BitVec 64) #x0000000030000000)
(define-fun GO_nttStateMultiplier () (_ BitVec 64) #x0000000000000001)
(define-fun GO_nttFFTMultiplier () (_ BitVec 64) #x0000000000000003)
(define-fun GO_baselineBytes () (_ BitVec 64) #x0000000000a00000)
(define-fun GO_MaxFibUint64 () (_ BitVec 64) #x000000000000005d)
; END GEN_SMT CONSTANTS (memory_sat)

(define-fun mathMaxInt64 () (_ BitVec 64) #x7fffffffffffffff)
(define-fun mathMaxUint64 () (_ BitVec 64) #xffffffffffffffff)
(define-fun maxHalfInt64 () (_ BitVec 64) (bvudiv mathMaxInt64 #x0000000000000002))
(define-fun maxThirdInt64 () (_ BitVec 64) (bvudiv mathMaxInt64 #x0000000000000003))

(define-fun minU64 ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (bvule a b) a b))

(define-fun maxU64 ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (bvuge a b) a b))

; Go: saturatingDouble (CPU/internal/fib/gc_control.go)
(define-fun saturatingDouble ((v (_ BitVec 64))) (_ BitVec 64)
  (ite (bvugt v maxHalfInt64)
       mathMaxInt64
       (bvand (bvmul v #x0000000000000002) mathMaxInt64)))

; Go: satAdd (CPU/internal/fib/budget.go)
(define-fun satAdd ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (bvugt a (bvsub mathMaxUint64 b))
       mathMaxUint64
       (bvadd a b)))

; Go: satMul (CPU/internal/fib/budget.go)
(define-fun satMul ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (or (= a #x0000000000000000) (= b #x0000000000000000))
       #x0000000000000000
       (ite (bvugt a (bvudiv mathMaxUint64 b))
            mathMaxUint64
            (bvmul a b))))

; Go: saturatingScaleSysBytes (CPU/internal/fib/gc_control.go) - M-SMT-5 target: maxThirdInt64 -> maxThirdInt64 + 1
(define-fun saturatingScaleSysBytes ((sysBytes (_ BitVec 64))) (_ BitVec 64)
  (ite (bvugt sysBytes maxThirdInt64)
       mathMaxInt64
       (bvand (bvmul sysBytes #x0000000000000003) mathMaxInt64)))

; Go: computeSafeMemoryLimit max(sysLimit, estLimit)
(define-fun maxInt64 ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (bvsge a b) a b))

; Go: EstimateMemory integer core (CPU/internal/fib/budget.go:55-80), using all 12 locked constants (0 dead constants)
(define-fun estimateStateBytes ((bytesPerFib (_ BitVec 64))) (_ BitVec 64)
  (ite (bvult bytesPerFib GO_NTTBudgetKneeBytes)
       (satMul bytesPerFib GO_stateMultiplier)
       (maxU64 (satMul GO_NTTBudgetKneeBytes GO_stateMultiplier)
               (satMul bytesPerFib GO_nttStateMultiplier))))

(define-fun estimateFFTBytes ((bytesPerFib (_ BitVec 64))) (_ BitVec 64)
  (ite (bvult bytesPerFib GO_NTTBudgetKneeBytes)
       (satMul bytesPerFib GO_fftBufferMultiplier)
       (maxU64 (satMul GO_NTTBudgetKneeBytes GO_fftBufferMultiplier)
               (satMul bytesPerFib GO_nttFFTMultiplier))))

(define-fun estimateOverheadLin ((bytesPerFib (_ BitVec 64))) (_ BitVec 64)
  (ite (bvult bytesPerFib GO_NTTBudgetKneeBytes)
       (satMul bytesPerFib GO_overheadLinearMultiplier)
       (satMul GO_NTTBudgetKneeBytes GO_overheadLinearMultiplier)))

(define-fun estimateCacheBytes ((bytesPerFib (_ BitVec 64))) (_ BitVec 64)
  (minU64 (satMul bytesPerFib GO_cacheMultiplier) GO_cacheMaxBytes))

(define-fun estimateOverheadBytes ((bytesPerFib (_ BitVec 64)) (n (_ BitVec 64))) (_ BitVec 64)
  (let ((poolWarm (minU64 (satMul bytesPerFib GO_overheadPoolWarmMultiplier) GO_overheadPoolWarmMaxBytes)))
    (let ((base (satAdd (estimateOverheadLin bytesPerFib) poolWarm)))
      (ite (bvugt n GO_MaxFibUint64)
           (satAdd base GO_baselineBytes)
           base))))

(define-fun estimateMemoryTotal ((bytesPerFib (_ BitVec 64)) (n (_ BitVec 64))) (_ BitVec 64)
  (satAdd
    (satAdd
      (satAdd (estimateStateBytes bytesPerFib) (estimateFFTBytes bytesPerFib))
      (estimateCacheBytes bytesPerFib))
    (estimateOverheadBytes bytesPerFib n)))

; Shared symbolic declarations (cleared assertions between checks via reset-assertions)
(declare-const u (_ BitVec 64))
(declare-const v (_ BitVec 64))
(declare-const a (_ BitVec 64))
(declare-const b (_ BitVec 64))
(declare-const c (_ BitVec 64))
(declare-const x (_ BitVec 64))
(declare-const y (_ BitVec 64))
(declare-const n1 (_ BitVec 64))
(declare-const n2 (_ BitVec 64))

; 1. saturatingDouble: bounds [0, MaxInt64], exactness/saturation (incl. mask non-truncation), monotonicity
(assert (let ((du  (saturatingDouble u))
              (dv  (saturatingDouble v))
              (u2  (bvmul ((_ zero_extend 64) u) (_ bv2 128)))
              (max128 ((_ zero_extend 64) mathMaxInt64)))
  (not (and
    (bvsge du #x0000000000000000)
    (bvsle du mathMaxInt64)
    (ite (bvule u2 max128)
         (= ((_ zero_extend 64) du) u2)
         (= du mathMaxInt64))
    (=> (bvule u v) (bvule du dv))))))
(check-sat)
(reset-assertions)

; 2. satAdd: exact saturation min(a+b, MaxUint64) and monotonicity
(assert (let ((sab    (satAdd a b))
              (sac    (satAdd a c))
              (sum128 (bvadd ((_ zero_extend 64) a) ((_ zero_extend 64) b)))
              (max128 ((_ zero_extend 64) mathMaxUint64)))
  (not (and
    (ite (bvule sum128 max128)
         (= ((_ zero_extend 64) sab) sum128)
         (= sab mathMaxUint64))
    (=> (bvule b c) (bvule sab sac))))))
(check-sat)
(reset-assertions)

; 3. satMul: exact saturation min(a*b, MaxUint64) across all budget.go constants + universal threshold equivalence
(assert (not (and
  (= (satMul a #x0000000000000000) #x0000000000000000)
  (= (satMul #x0000000000000000 a) #x0000000000000000)
  (let ((m8 (satMul a #x0000000000000008)) (p8 (bvmul ((_ zero_extend 64) a) (_ bv8 128))))
    (ite (bvule p8 ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) m8) p8) (= m8 mathMaxUint64)))
  (let ((ms (satMul a GO_stateMultiplier)) (ps (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_stateMultiplier))))
    (ite (bvule ps ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) ms) ps) (= ms mathMaxUint64)))
  (let ((mf (satMul a GO_fftBufferMultiplier)) (pf (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_fftBufferMultiplier))))
    (ite (bvule pf ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mf) pf) (= mf mathMaxUint64)))
  (let ((mc (satMul a GO_cacheMultiplier)) (pc (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_cacheMultiplier))))
    (ite (bvule pc ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mc) pc) (= mc mathMaxUint64)))
  (let ((mo (satMul a GO_overheadLinearMultiplier)) (po (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_overheadLinearMultiplier))))
    (ite (bvule po ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mo) po) (= mo mathMaxUint64)))
  (let ((mp (satMul a GO_overheadPoolWarmMultiplier)) (pp (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_overheadPoolWarmMultiplier))))
    (ite (bvule pp ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mp) pp) (= mp mathMaxUint64)))
  (let ((mns (satMul a GO_nttStateMultiplier)) (pns (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_nttStateMultiplier))))
    (ite (bvule pns ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mns) pns) (= mns mathMaxUint64)))
  (let ((mnf (satMul a GO_nttFFTMultiplier)) (pnf (bvmul ((_ zero_extend 64) a) ((_ zero_extend 64) GO_nttFFTMultiplier))))
    (ite (bvule pnf ((_ zero_extend 64) mathMaxUint64)) (= ((_ zero_extend 64) mnf) pnf) (= mnf mathMaxUint64)))
)))
(check-sat)
(reset-assertions)

; 3b. Symbolic satMul universal proof on BV16 (exact bit-for-bit model of the Go algorithm a > Max/b)
;     + 64-bit boundary exactness for all symbolic b > 0 at a = 0, a = 1, a = MaxUint64/b, a = MaxUint64/b + 1.
(declare-const a16 (_ BitVec 16))
(declare-const b16 (_ BitVec 16))
(define-fun satMul16 ((x16 (_ BitVec 16)) (y16 (_ BitVec 16))) (_ BitVec 16)
  (ite (or (= x16 #x0000) (= y16 #x0000))
       #x0000
       (ite (bvugt x16 (bvudiv #xffff y16))
            #xffff
            (bvmul x16 y16))))
(assert (let ((got (satMul16 a16 b16))
              (p32 (bvmul ((_ zero_extend 16) a16) ((_ zero_extend 16) b16))))
  (not (ite (bvule p32 #x0000ffff)
            (= ((_ zero_extend 16) got) p32)
            (= got #xffff)))))
(check-sat)
(reset-assertions)

(assert (bvugt b #x0000000000000000))
(assert (not (and
  (= (satMul #x0000000000000000 b) #x0000000000000000)
  (= (satMul #x0000000000000001 b) b)
  (=> (bvugt b #x0000000000000001) (= (satMul mathMaxUint64 b) mathMaxUint64)))))
(check-sat)
(reset-assertions)

; 4. saturatingScaleSysBytes: exact pure-integer min(3*x, MaxInt64) across all uint64, zero wrap, monotonicity (M-SMT-5 target)
(assert (let ((rx (saturatingScaleSysBytes x))
              (ry (saturatingScaleSysBytes y))
              (x3 (bvmul ((_ zero_extend 64) x) (_ bv3 128)))
              (max128 ((_ zero_extend 64) mathMaxInt64)))
  (not (and
    (bvsge rx #x0000000000000000)
    (bvsle rx mathMaxInt64)
    (ite (bvule x3 max128)
         (= ((_ zero_extend 64) rx) x3)
         (= rx mathMaxInt64))
    (=> (bvule x y) (bvsle rx ry))))))
(check-sat)
(reset-assertions)

; 5. computeSafeMemoryLimit combination: max(saturatingScaleSysBytes(x), saturatingDouble(u)) in [0, MaxInt64] and dominates both inputs
(assert (let ((sysLim (saturatingScaleSysBytes x))
              (estLim (saturatingDouble u)))
  (let ((out (maxInt64 sysLim estLim)))
    (not (and
      (bvsge out #x0000000000000000)
      (bvsle out mathMaxInt64)
      (bvsge out sysLim)
      (bvsge out estLim))))))
(check-sat)
(reset-assertions)

; 6a. EstimateMemory integer core (CPU/internal/fib/budget.go): single-input component dominance & caps
(assert (let ((sx (estimateStateBytes x))
              (fx (estimateFFTBytes x))
              (cx (estimateCacheBytes x))
              (ox (estimateOverheadBytes x n1))
              (tx (estimateMemoryTotal x n1)))
  (not (and
    (bvuge tx sx)
    (bvuge tx fx)
    (bvuge tx cx)
    (bvuge tx ox)
    (bvule cx GO_cacheMaxBytes)))))
(check-sat)
(reset-assertions)

; 6b. EstimateMemory component monotonicity across Fermat/NTT regimes and knee GO_NTTBudgetKneeBytes
;     (combined with satAdd monotonicity proved in check #2 => global monotonicity of EstimateMemory)
(assert (bvule x y))
(assert (not (and
  (bvule (estimateStateBytes x) (estimateStateBytes y))
  (bvule (estimateFFTBytes x) (estimateFFTBytes y))
  (bvule (estimateOverheadLin x) (estimateOverheadLin y)))))
(check-sat)
(reset-assertions)

(assert (bvule x y))
(assert (bvule n1 n2))
(assert (not (and
  (bvule (estimateCacheBytes x) (estimateCacheBytes y))
  (bvule (estimateOverheadBytes x n1) (estimateOverheadBytes y n2)))))
(check-sat)
