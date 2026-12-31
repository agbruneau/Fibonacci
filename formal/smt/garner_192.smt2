(set-logic QF_BV)

; BEGIN GEN_SMT CONSTANTS (garner_192)
(define-fun GO_nttP1 () (_ BitVec 64) #xffffffff00000001)
(define-fun GO_nttP2 () (_ BitVec 64) #xffffff0000000001)
(define-fun GO_nttP3 () (_ BitVec 64) #xffffff0f00000001)
(define-fun GO_nttP1InvP2 () (_ BitVec 64) #xfffffefffefeff01)
(define-fun GO_nttP12Lo () (_ BitVec 64) #xfffffeff00000001)
(define-fun GO_nttP12Hi () (_ BitVec 64) #xfffffeff00000101)
(define-fun GO_nttP1ModP3Mont () (_ BitVec 64) #x00d4b1ffffff1e10)
(define-fun GO_nttP12InvP3Mont () (_ BitVec 64) #x889abc5e67777778)
; END GEN_SMT CONSTANTS (garner_192)

(define-fun zext64 ((x (_ BitVec 64))) (_ BitVec 128)
  ((_ zero_extend 64) x))

(define-fun zext128_from64 ((x (_ BitVec 64))) (_ BitVec 192)
  ((_ zero_extend 128) x))

(define-fun zext64_from128 ((x (_ BitVec 128))) (_ BitVec 192)
  ((_ zero_extend 64) x))

(define-fun zext192_from64 ((x (_ BitVec 64))) (_ BitVec 256)
  ((_ zero_extend 192) x))

(define-fun zext128_from128 ((x (_ BitVec 128))) (_ BitVec 256)
  ((_ zero_extend 128) x))

(define-fun zext64_from192 ((x (_ BitVec 192))) (_ BitVec 256)
  ((_ zero_extend 64) x))

(define-fun add64_sum ((a (_ BitVec 64)) (b (_ BitVec 64)) (cin (_ BitVec 1))) (_ BitVec 64)
  ((_ extract 63 0) (bvadd ((_ zero_extend 1) a) ((_ zero_extend 1) b) ((_ zero_extend 64) cin))))

(define-fun add64_carry ((a (_ BitVec 64)) (b (_ BitVec 64)) (cin (_ BitVec 1))) (_ BitVec 1)
  ((_ extract 64 64) (bvadd ((_ zero_extend 1) a) ((_ zero_extend 1) b) ((_ zero_extend 64) cin))))

(define-fun sub64_diff ((a (_ BitVec 64)) (b (_ BitVec 64)) (bin (_ BitVec 1))) (_ BitVec 64)
  ((_ extract 63 0) (bvsub ((_ zero_extend 1) a) (bvadd ((_ zero_extend 1) b) ((_ zero_extend 64) bin)))))

(define-fun sub64_borrow ((a (_ BitVec 64)) (b (_ BitVec 64)) (bin (_ BitVec 1))) (_ BitVec 1)
  ((_ extract 64 64) (bvsub ((_ zero_extend 1) a) (bvadd ((_ zero_extend 1) b) ((_ zero_extend 64) bin)))))

(define-fun mask_bit ((b (_ BitVec 1))) (_ BitVec 64)
  (bvsub #x0000000000000000 ((_ zero_extend 63) b)))

(define-fun nttReduceWord ((x (_ BitVec 64)) (p (_ BitVec 64))) (_ BitVec 64)
  (let ((diff (sub64_diff x p #b0))
        (bw   (sub64_borrow x p #b0)))
    (bvadd diff (bvand (mask_bit bw) p))))

(define-fun nttAddMod ((a (_ BitVec 64)) (b (_ BitVec 64)) (p (_ BitVec 64))) (_ BitVec 64)
  (let ((sum (add64_sum a b #b0))
        (c   (add64_carry a b #b0)))
    (let ((diff (sub64_diff sum p #b0))
          (bw   (sub64_borrow sum p #b0)))
      (bvadd diff (bvand (mask_bit (bvand bw (bvnot c))) p)))))

(define-fun nttSubMod ((a (_ BitVec 64)) (b (_ BitVec 64)) (p (_ BitVec 64))) (_ BitVec 64)
  (let ((diff (sub64_diff a b #b0))
        (bw   (sub64_borrow a b #b0)))
    (bvadd diff (bvand (mask_bit bw) p))))

(define-fun garnerCarryStage0 ((x1 (_ BitVec 64)) (cLo (_ BitVec 64)) (cHi (_ BitVec 64))) (_ BitVec 192)
  (let ((s0 (add64_sum x1 cLo #b0))
        (c0 (add64_carry x1 cLo #b0)))
    (let ((s1 (add64_sum cHi #x0000000000000000 c0))
          (s2 ((_ zero_extend 63) (add64_carry cHi #x0000000000000000 c0))))
      (concat s2 s1 s0))))

(define-fun garnerCarryStageT ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (tLo (_ BitVec 64)) (tHi (_ BitVec 64))) (_ BitVec 192)
  (let ((ns0 (add64_sum s0 tLo #b0))
        (c1  (add64_carry s0 tLo #b0)))
    (let ((ns1 (add64_sum s1 tHi c1))
          (c2  (add64_carry s1 tHi c1)))
      (let ((ns2 (bvadd s2 ((_ zero_extend 63) c2))))
        (concat ns2 ns1 ns0)))))

; M-SMT-3 target: omitting ((_ zero_extend 63) c4) breaks BV256 equality!
(define-fun garnerCarryStageU ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (uLo (_ BitVec 64)) (uHi (_ BitVec 64))) (_ BitVec 192)
  (let ((ns0 (add64_sum s0 uLo #b0))
        (c3  (add64_carry s0 uLo #b0)))
    (let ((ns1 (add64_sum s1 uHi c3))
          (c4  (add64_carry s1 uHi c3)))
      (let ((ns2 (bvadd s2 ((_ zero_extend 63) c4))))
        (concat ns2 ns1 ns0)))))

(define-fun garnerCarryStageV ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (vLo (_ BitVec 64)) (vHi (_ BitVec 64))) (_ BitVec 192)
  (let ((ns1 (add64_sum s1 vLo #b0))
        (c5  (add64_carry s1 vLo #b0)))
    (let ((ns2 (bvadd s2 vHi ((_ zero_extend 63) c5))))
      (concat ns2 ns1 s0))))

(define-fun p12 () (_ BitVec 128) (concat GO_nttP12Hi GO_nttP12Lo))
(define-fun mul_p1 ((z (_ BitVec 64))) (_ BitVec 128)
  (bvadd (bvsub (bvshl (zext64 z) (_ bv64 128)) (bvshl (zext64 z) (_ bv32 128))) (zext64 z)))
(define-fun mul_p12 ((z (_ BitVec 64))) (_ BitVec 192)
  (let ((w ((_ zero_extend 128) z)))
    (bvadd
      (bvsub (bvsub (bvshl w (_ bv128 192)) (bvshl w (_ bv104 192))) (bvshl w (_ bv96 192)))
      (bvadd (bvshl w (_ bv72 192)) (bvshl w (_ bv65 192)) w)
      (bvsub (_ bv0 192) (bvadd (bvshl w (_ bv40 192)) (bvshl w (_ bv32 192)))))))
(define-fun p123 () (_ BitVec 256) (bvmul (zext192_from64 GO_nttP3) (zext128_from128 p12)))

; Shared symbolic declarations (cleared assertions between checks via reset-assertions)
(declare-const r1 (_ BitVec 64))
(declare-const r2 (_ BitVec 64))
(declare-const r3 (_ BitVec 64))
(declare-const r1m2 (_ BitVec 64))
(declare-const x1 (_ BitVec 64))
(declare-const x2 (_ BitVec 64))
(declare-const x3 (_ BitVec 64))
(declare-const t3 (_ BitVec 64))
(declare-const v12m3 (_ BitVec 64))
(declare-const cLo (_ BitVec 64))
(declare-const cHi (_ BitVec 64))
(declare-const s0 (_ BitVec 64))
(declare-const s1 (_ BitVec 64))
(declare-const s2 (_ BitVec 64))
(declare-const tLo (_ BitVec 64))
(declare-const tHi (_ BitVec 64))
(declare-const uLo (_ BitVec 64))
(declare-const uHi (_ BitVec 64))
(declare-const vLo (_ BitVec 64))
(declare-const vHi (_ BitVec 64))
(declare-const v12 (_ BitVec 128))
(declare-const v (_ BitVec 192))
(declare-const w (_ BitVec 64))
(declare-const carryLo (_ BitVec 64))
(declare-const carryHi (_ BitVec 64))
(declare-const remLo (_ BitVec 64))

; 1. Garner CRT constant congruences for x2 and x3 (zero dead constants):
;    P1 * P1InvP2 == 1 (mod P2), P1ModP3Mont == P1 * 2^64 (mod P3), P12 * P12InvP3Mont == 2^64 (mod P3)
(assert (not (and
  (= (bvurem (bvmul (zext64 GO_nttP1) (zext64 GO_nttP1InvP2)) (zext64 GO_nttP2)) (_ bv1 128))
  (= (bvurem (concat GO_nttP1 #x0000000000000000) (zext64 GO_nttP3)) (zext64 GO_nttP1ModP3Mont))
  (= (bvurem (bvmul (zext64_from128 p12) (zext128_from64 GO_nttP12InvP3Mont)) (zext128_from64 GO_nttP3))
     (bvurem (concat #x0000000000000000 #x0000000000000001 #x0000000000000000) (zext128_from64 GO_nttP3))))))
(check-sat)
(reset-assertions)

; 2. garnerStage1X2Ref: diff congruences (reduce + sub steps), x2 congruence, and canonical [0, P1*P2) CRT bound
(assert (bvult r1 GO_nttP1))
(assert (let ((rm (nttReduceWord r1 GO_nttP2))
              (k1 (ite (bvult r1 GO_nttP2) (_ bv0 128) (zext64 GO_nttP2))))
  (not (and
    (bvult rm GO_nttP2)
    (= (zext64 r1) (bvadd (zext64 rm) k1))))))
(check-sat)
(reset-assertions)

(assert (bvult r2 GO_nttP2))
(assert (bvult r1m2 GO_nttP2))
(assert (let ((diff (nttSubMod r2 r1m2 GO_nttP2))
              (k2   (ite (bvuge r2 r1m2) (_ bv0 128) (zext64 GO_nttP2))))
  (not (and
    (bvult diff GO_nttP2)
    (= (bvadd (zext64 r1m2) (zext64 diff)) (bvadd (zext64 r2) k2))))))
(check-sat)
(reset-assertions)

(assert (bvult r1 GO_nttP1))
(assert (bvult x2 GO_nttP2))
(assert (not (bvult (bvadd (zext64 r1) (mul_p1 x2)) p12)))
(check-sat)
(reset-assertions)

; 3. garnerCarryPass1ChunkWithCarryRef x3 computation steps (x1m3, v12m3, d3) exact modular congruences mod P3
(assert (bvult x1 GO_nttP1))
(assert (let ((x1m3 (nttReduceWord x1 GO_nttP3))
              (k0   (ite (bvult x1 GO_nttP3) (_ bv0 128) (zext64 GO_nttP3))))
  (not (and
    (bvult x1m3 GO_nttP3)
    (= (zext64 x1) (bvadd (zext64 x1m3) k0))))))
(check-sat)
(reset-assertions)

(assert (bvult x1 GO_nttP3))
(assert (bvult t3 GO_nttP3))
(assert (let ((vm3 (nttAddMod x1 t3 GO_nttP3))
              (k1  (ite (bvult (bvadd (zext64 x1) (zext64 t3)) (zext64 GO_nttP3)) (_ bv0 128) (zext64 GO_nttP3))))
  (not (and
    (bvult vm3 GO_nttP3)
    (= (bvadd (zext64 x1) (zext64 t3)) (bvadd (zext64 vm3) k1))))))
(check-sat)
(reset-assertions)

(assert (bvult r3 GO_nttP3))
(assert (bvult v12m3 GO_nttP3))
(assert (let ((d3 (nttSubMod r3 v12m3 GO_nttP3))
              (k2 (ite (bvuge r3 v12m3) (_ bv0 128) (zext64 GO_nttP3))))
  (not (and
    (bvult d3 GO_nttP3)
    (= (bvadd (zext64 v12m3) (zext64 d3)) (bvadd (zext64 r3) k2))))))
(check-sat)
(reset-assertions)

; 4. garnerCarryPass1ChunkWithCarryRef: 4 accumulation stages BV256 exactness + derived s2/vHi bounds
; Stage 0 exactness and derived bound s2_0 <= 1
(assert (let ((out (garnerCarryStage0 x1 cLo cHi)))
  (not (and
    (= (zext64_from192 out)
       (bvadd (zext192_from64 x1) (zext128_from128 (concat cHi cLo))))
    (bvule ((_ extract 191 128) out) #x0000000000000001)))))
(check-sat)
(reset-assertions)

; Stage T exactness (under s2 <= 1 from Stage 0) and derived bound s2_1 <= 2
(assert (bvule s2 #x0000000000000001))
(assert (let ((out (garnerCarryStageT s0 s1 s2 tLo tHi)))
  (not (and
    (= (zext64_from192 out)
       (bvadd (zext64_from192 (concat s2 s1 s0)) (zext128_from128 (concat tHi tLo))))
    (bvule ((_ extract 191 128) out) #x0000000000000002)))))
(check-sat)
(reset-assertions)

; Stage U exactness (under s2 <= 2 from Stage T) and derived bound s2_2 <= 3 (< 4) (M-SMT-3 target)
(assert (bvule s2 #x0000000000000002))
(assert (let ((out (garnerCarryStageU s0 s1 s2 uLo uHi)))
  (not (and
    (= (zext64_from192 out)
       (bvadd (zext64_from192 (concat s2 s1 s0)) (zext128_from128 (concat uHi uLo))))
    (bvult ((_ extract 191 128) out) #x0000000000000004)))))
(check-sat)
(reset-assertions)

; Derive vHi < 0xffffff0e00000000 directly from x3 < P3 and GO_nttP12Hi (no postulated magic bound).
; Exact shift-add decomposition: GO_nttP12Hi = 2^64 - 2^40 - 2^32 + 2^8 + 1 (verified below against GO_nttP12Hi).
(define-fun mul_p12hi ((z (_ BitVec 64))) (_ BitVec 128)
  (let ((w (zext64 z)))
    (bvadd
      (bvsub (bvsub (bvshl w (_ bv64 128)) (bvshl w (_ bv40 128))) (bvshl w (_ bv32 128)))
      (bvadd (bvshl w (_ bv8 128)) w))))
(assert (not (= (mul_p12hi #x0000000000000001) (zext64 GO_nttP12Hi))))
(check-sat)
(reset-assertions)

(assert (bvult x3 GO_nttP3))
(assert (let ((maxVHi ((_ extract 127 64) (mul_p12hi (bvsub GO_nttP3 #x0000000000000001)))))
  (not (and
    (bvule ((_ extract 127 64) (mul_p12hi x3)) maxVHi)
    (bvult maxVHi #xffffff0e00000000)))))
(check-sat-using qfbv)
(reset-assertions)

; Stage V exactness (using derived s2 < 4 from Stage U and derived vHi < 0xffffff0e00000000)
(assert (bvult s2 #x0000000000000004))
(assert (bvult vHi #xffffff0e00000000))
(assert (let ((out (garnerCarryStageV s0 s1 s2 vLo vHi)))
  (not (= (zext64_from192 out)
          (bvadd (zext64_from192 (concat s2 s1 s0)) (concat #x0000000000000000 vHi vLo #x0000000000000000))))))
(check-sat)
(reset-assertions)

; Canonical CRT bound V < P1*P2*P3 and inductive carry-out bound (v + c) < 2^192, s2 < 2^64 - 1
(assert (not (= (mul_p12 #x0000000000000001) (zext64_from128 p12))))
(check-sat-using qfbv)
(reset-assertions)

(assert (bvult v12 p12))
(assert (bvult x3 GO_nttP3))
(assert (not (bvult (bvadd (zext64_from128 v12) (mul_p12 x3))
                    (mul_p12 GO_nttP3))))
(check-sat-using qfbv)
(reset-assertions)

(assert (bvult (zext64_from192 v) p123))
(assert (let ((sum (bvadd (zext64_from192 v) (zext128_from128 (concat cHi cLo)))))
  (not (and
    (= ((_ extract 255 192) sum) #x0000000000000000)
    (bvult ((_ extract 191 128) sum) #xfffffffffffffffe)))))
(check-sat)
(reset-assertions)

; 5. propagateCarryRange (1 step) + Pass 2 carry merge (CPU/internal/arith/ntt_3p64.go:132-135)
(assert (bvult carryHi #xffffffffffffffff))
(assert (let ((sum (add64_sum w carryLo #b0))
              (c   (add64_carry w carryLo #b0)))
  (let ((outLo (add64_sum carryHi ((_ zero_extend 63) c) #b0))
        (outHi ((_ zero_extend 63) (add64_carry carryHi ((_ zero_extend 63) c) #b0))))
    (not (and
      (= outHi #x0000000000000000)
      (= (concat outHi outLo sum)
         (bvadd (zext128_from64 w) (zext64_from128 (concat carryHi carryLo)))))))))
(check-sat)
(reset-assertions)

; Pass 2 parallel chunk carry merge: remHi == 0 (after propagateCarryRange over non-empty chunk with remHi=0)
; and carryHi < 2^64 - 2 (inductive bound from Pass 1) => runLo, c1 = Add64(remLo, carryLo, 0); runHi = carryHi + c1 < 2^64 - 1 (no wrap)
(assert (bvult carryHi #xfffffffffffffffe))
(assert (let ((runLo (add64_sum remLo carryLo #b0))
              (c1    (add64_carry remLo carryLo #b0)))
  (let ((runHi (add64_sum carryHi ((_ zero_extend 63) c1) #b0))
        (cHi2  (add64_carry carryHi ((_ zero_extend 63) c1) #b0)))
    (not (and
      (= cHi2 #b0)
      (bvult runHi #xffffffffffffffff)
      (= (concat runHi runLo)
         (bvadd (zext64 remLo) (concat carryHi carryLo))))))))
(check-sat)
