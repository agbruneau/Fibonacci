(set-logic QF_FPBV)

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
(define-fun GO_baselineMinN () (_ BitVec 64) #x000000000000005d)
(define-fun GO_DefaultMemoryLimitMultiplier () (_ FloatingPoint 11 53) (fp #b0 #b10000000000 #x8000000000000))
; END GEN_SMT CONSTANTS (memory_sat)

(define-fun mathMaxInt64 () (_ BitVec 64) #x7fffffffffffffff)
(define-fun mathMaxUint64 () (_ BitVec 64) #xffffffffffffffff)
(define-fun maxHalfInt64 () (_ BitVec 64) (bvlshr mathMaxInt64 #x0000000000000001))
(define-fun fpZero () (_ FloatingPoint 11 53) (fp #b0 #b00000000000 #x0000000000000))
(define-fun fpThree () (_ FloatingPoint 11 53) (fp #b0 #b10000000000 #x8000000000000))
(define-fun fpMaxInt64 () (_ FloatingPoint 11 53) ((_ to_fp_unsigned 11 53) RNE mathMaxInt64))
(define-fun fp2Pow63 () (_ FloatingPoint 11 53) (fp #b0 #b10000111110 #x0000000000000))

; Go: saturatingDouble (gc_control.go:276-285)
(define-fun saturatingDouble ((v (_ BitVec 64))) (_ BitVec 64)
  (ite (bvugt v maxHalfInt64)
       mathMaxInt64
       (bvshl v #x0000000000000001)))

; Go: satAdd (budget.go:280-285)
(define-fun satAdd ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (bvugt a (bvsub mathMaxUint64 b))
       mathMaxUint64
       (bvadd a b)))

; Go: satMul (budget.go:268-276)
(define-fun satMul ((a (_ BitVec 64)) (b (_ BitVec 64))) (_ BitVec 64)
  (ite (or (= a #x0000000000000000) (= b #x0000000000000000))
       #x0000000000000000
       (ite (bvugt a (bvudiv mathMaxUint64 b))
            mathMaxUint64
            (bvmul a b))))

; Go: saturatingScaleSysBytes (gc_control.go:258-274) - M-SMT-5 target: fp.geq -> fp.gt
(define-fun saturatingScaleSysBytes ((sysBytes (_ BitVec 64))) (_ BitVec 64)
  (ite (= sysBytes #x0000000000000000)
       #x0000000000000000
       (let ((scaled (fp.mul RNE ((_ to_fp_unsigned 11 53) RNE sysBytes) GO_DefaultMemoryLimitMultiplier)))
         (ite (fp.geq scaled fpMaxInt64)
              mathMaxInt64
              (ite (fp.geq scaled fp2Pow63)
                   #x8000000000000000
                   ((_ fp.to_sbv 64) RTZ scaled))))))

; Shared symbolic declarations (cleared assertions between checks via reset-assertions)
(declare-const u (_ BitVec 64))
(declare-const v (_ BitVec 64))
(declare-const a (_ BitVec 64))
(declare-const b (_ BitVec 64))
(declare-const c (_ BitVec 64))
(declare-const x (_ BitVec 64))
(declare-const y (_ BitVec 64))
(declare-const x51 (_ BitVec 51))
(declare-const fx (_ FloatingPoint 11 53))
(declare-const sx (_ FloatingPoint 11 53))
(declare-const sy (_ FloatingPoint 11 53))

; 1. saturatingDouble: bounds [0, MaxInt64], exactness/saturation, monotonicity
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
(check-sat-using qffpbv)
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
(check-sat-using qffpbv)
(reset-assertions)

; 3. satMul: exact saturation min(a*b, MaxUint64) across all budget.go constants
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
(check-sat-using qffpbv)
(reset-assertions)

; 4. saturatingScaleSysBytes: IEEE-754 RNE [0, MaxInt64], zero wrap (M-SMT-5 target)
(assert (let ((res (saturatingScaleSysBytes x)))
  (not (and
    (bvsge res #x0000000000000000)
    (bvsle res mathMaxInt64)))))
(check-sat-using qffpbv)
(reset-assertions)

; 4b. saturatingScaleSysBytes: scaled is never NaN or Inf
(assert (fp.geq fx fpZero))
(assert (fp.leq fx (fp #b0 #b10000111111 #x0000000000000)))
(assert (let ((scaled (fp.mul RNE fx GO_DefaultMemoryLimitMultiplier)))
  (not (and
    (not (fp.isNaN scaled))
    (not (fp.isInfinite scaled))))))
(check-sat-using qffpbv)
(reset-assertions)

; 5. saturatingScaleSysBytes: saturation above ceil(2^63 / 3) + 2^10
(assert (bvuge x #x2aaaaaaaaaaaaf00))
(assert (not (= (saturatingScaleSysBytes x) mathMaxInt64)))
(check-sat-using qffpbv)
(reset-assertions)

; 6. saturatingScaleSysBytes: exact 3*x for all x < 2^51 (64-bit arithmetic since 3*2^51 < 2^53)
(assert (let ((x51_64 ((_ zero_extend 13) x51)))
  (not (= (saturatingScaleSysBytes x51_64)
          (bvadd x51_64 x51_64 x51_64)))))
(check-sat-using qffpbv)
(reset-assertions)

; 7. saturatingScaleSysBytes monotonicity: to_fp_unsigned monotone + clamp monotone
(assert (bvule x y))
(assert (let ((fx0 ((_ to_fp_unsigned 11 53) RNE x))
              (fy0 ((_ to_fp_unsigned 11 53) RNE y)))
  (not (and (fp.geq fx0 fpZero) (fp.leq fx0 fy0)))))
(check-sat-using qffpbv)
(reset-assertions)

(assert (or (= sx fpZero) (fp.geq sx fpThree)))
(assert (or (= sy fpZero) (fp.geq sy fpThree)))
(assert (fp.leq sx sy))
(assert (fp.leq sy (fp #b0 #b10001000001 #x0000000000000)))
(assert (let ((rx (ite (fp.geq sx fpMaxInt64) mathMaxInt64 (ite (fp.geq sx fp2Pow63) #x8000000000000000 ((_ fp.to_sbv 64) RTZ sx))))
              (ry (ite (fp.geq sy fpMaxInt64) mathMaxInt64 (ite (fp.geq sy fp2Pow63) #x8000000000000000 ((_ fp.to_sbv 64) RTZ sy)))))
  (not (bvsle rx ry))))
(check-sat-using qffpbv)
