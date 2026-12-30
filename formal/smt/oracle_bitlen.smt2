(set-logic QF_BV)

; BEGIN GEN_SMT CONSTANTS (oracle_bitlen)
(define-fun GO_MaxSupportedIndex () (_ BitVec 64) #x22b1c8c1227a0000)
(define-fun GO_MaxBitlen () (_ BitVec 64) #x2000000000000000)
(define-fun GO_log2PhiHi () (_ BitVec 64) #xb1b9d68a8e53425d)
(define-fun GO_log2PhiLo () (_ BitVec 64) #xe48fc7426f0c4428)
(define-fun GO_fracHalfLog2FiveHi () (_ BitVec 64) #x2934f0979a3715fc)
(define-fun GO_fracHalfLog2FiveLo () (_ BitVec 64) #x9257edfe9b5fb69a)
; END GEN_SMT CONSTANTS (oracle_bitlen)

(define-fun zext64 ((x (_ BitVec 64))) (_ BitVec 128)
  ((_ zero_extend 64) x))

(define-fun add64_sum ((a (_ BitVec 64)) (b (_ BitVec 64)) (cin (_ BitVec 1))) (_ BitVec 64)
  ((_ extract 63 0) (bvadd ((_ zero_extend 1) a) ((_ zero_extend 1) b) ((_ zero_extend 64) cin))))

(define-fun add64_carry ((a (_ BitVec 64)) (b (_ BitVec 64)) (cin (_ BitVec 1))) (_ BitVec 1)
  ((_ extract 64 64) (bvadd ((_ zero_extend 1) a) ((_ zero_extend 1) b) ((_ zero_extend 64) cin))))

(define-fun sub64_borrow ((a (_ BitVec 64)) (b (_ BitVec 64)) (bin (_ BitVec 1))) (_ BitVec 1)
  ((_ extract 64 64) (bvsub ((_ zero_extend 1) a) (bvadd ((_ zero_extend 1) b) ((_ zero_extend 64) bin)))))

; ExactBitlen core (CPU/internal/cert/oracle.go) on (p2, p1, q1, q0) - M-SMT-4 target: w2 - b1 -> w2
(define-fun ExactBitlenWords ((p2 (_ BitVec 64)) (p1 (_ BitVec 64)) (q1 (_ BitVec 64)) (q0 (_ BitVec 64))) (_ BitVec 64)
  (let ((w1 (add64_sum p1 q1 #b0))
        (c1 (add64_carry p1 q1 #b0)))
    (let ((w2 (bvadd p2 ((_ zero_extend 63) c1)))
          (b0 (sub64_borrow q0 GO_fracHalfLog2FiveLo #b0)))
      (let ((b1 (sub64_borrow w1 GO_fracHalfLog2FiveHi b0)))
        (bvsub w2 ((_ zero_extend 63) b1))))))

; ExactBitlenLucas core (CPU/internal/cert/oracle.go) on (p2, p1, q1)
(define-fun ExactBitlenLucasWords ((p2 (_ BitVec 64)) (p1 (_ BitVec 64)) (q1 (_ BitVec 64))) (_ BitVec 64)
  (let ((c1 (add64_carry p1 q1 #b0)))
    (bvadd p2 ((_ zero_extend 63) c1) #x0000000000000001)))

(define-fun ExactBitlen ((n (_ BitVec 64))) (_ BitVec 64)
  (ite (= n #x0000000000000000) #x0000000000000000
  (ite (or (= n #x0000000000000001) (= n #x0000000000000002)) #x0000000000000001
  (ite (= n #x0000000000000003) #x0000000000000002
  (let ((p (bvmul (zext64 n) (zext64 GO_log2PhiHi)))
        (q (bvmul (zext64 n) (zext64 GO_log2PhiLo))))
    (ExactBitlenWords
      ((_ extract 127 64) p) ((_ extract 63 0) p)
      ((_ extract 127 64) q) ((_ extract 63 0) q)))))))

(define-fun ExactBitlenLucas ((n (_ BitVec 64))) (_ BitVec 64)
  (ite (= n #x0000000000000000) #x0000000000000002
  (let ((p (bvmul (zext64 n) (zext64 GO_log2PhiHi)))
        (q (bvmul (zext64 n) (zext64 GO_log2PhiLo))))
    (ExactBitlenLucasWords ((_ extract 127 64) p) ((_ extract 63 0) p) ((_ extract 127 64) q)))))

; 1. High-word range invariant for all n in [4, MaxSupportedIndex]: 2 <= p2 <= MaxBitlen - 3
(declare-const n (_ BitVec 64))
(assert (bvuge n #x0000000000000004))
(assert (bvule n GO_MaxSupportedIndex))
(assert (let ((p2 ((_ extract 127 64) (bvmul (zext64 n) (zext64 GO_log2PhiHi)))))
  (not (and
    (bvuge p2 #x0000000000000002)
    (bvule p2 (bvsub GO_MaxBitlen #x0000000000000003))))))
(check-sat)
(reset-assertions)

; 2. ExactBitlen & ExactBitlenLucas: no overflow/underflow, BV192 equality, bounds [1, 2^61], cross-sequence enclosure
(declare-const p2 (_ BitVec 64))
(declare-const p1 (_ BitVec 64))
(declare-const q1 (_ BitVec 64))
(declare-const q0 (_ BitVec 64))
(assert (bvuge p2 #x0000000000000002))
(assert (bvule p2 (bvsub GO_MaxBitlen #x0000000000000003)))
(assert (let ((w1 (add64_sum p1 q1 #b0))
              (c1 (add64_carry p1 q1 #b0)))
  (let ((c_w2 (add64_carry p2 ((_ zero_extend 63) c1) #b0))
        (w2   (bvadd p2 ((_ zero_extend 63) c1)))
        (b0   (sub64_borrow q0 GO_fracHalfLog2FiveLo #b0)))
    (let ((b1      (sub64_borrow w1 GO_fracHalfLog2FiveHi b0))
          (prod192 (bvadd (concat p2 p1 #x0000000000000000) ((_ zero_extend 64) (concat q1 q0))))
          (hlf128  ((_ zero_extend 64) (concat GO_fracHalfLog2FiveHi GO_fracHalfLog2FiveLo)))
          (fn      (ExactBitlenWords p2 p1 q1 q0))
          (ln      (ExactBitlenLucasWords p2 p1 q1)))
      (let ((diff192 (bvsub prod192 hlf128)))
        (not (and
          (= c_w2 #b0)
          (bvuge w2 ((_ zero_extend 63) b1))
          (bvuge prod192 hlf128)
          (= fn ((_ extract 191 128) diff192))
          (= ln (bvadd ((_ extract 191 128) prod192) #x0000000000000001))
          (bvuge fn #x0000000000000001)
          (bvule fn GO_MaxBitlen)
          (bvuge ln #x0000000000000001)
          (bvule ln GO_MaxBitlen)
          (bvuge ln fn)
          (bvule (bvsub ln fn) #x0000000000000002))))))))
(check-sat)
(reset-assertions)

; 3. Monotonicity 0 <= f(n+1) - f(n) <= 1 for both ExactBitlen and ExactBitlenLucas
(declare-const prod0 (_ BitVec 192))
(assert (bvuge ((_ extract 191 128) prod0) #x0000000000000002))
(assert (bvule ((_ extract 191 128) prod0) (bvsub GO_MaxBitlen #x0000000000000002)))
(assert (let ((phi128 ((_ zero_extend 64) (concat GO_log2PhiHi GO_log2PhiLo)))
              (hlf128 ((_ zero_extend 64) (concat GO_fracHalfLog2FiveHi GO_fracHalfLog2FiveLo))))
  (let ((prod1 (bvadd prod0 phi128)))
    (let ((f0 ((_ extract 191 128) (bvsub prod0 hlf128)))
          (f1 ((_ extract 191 128) (bvsub prod1 hlf128)))
          (l0 (bvadd ((_ extract 191 128) prod0) #x0000000000000001))
          (l1 (bvadd ((_ extract 191 128) prod1) #x0000000000000001)))
      (not (and
        (bvuge f1 f0)
        (bvule (bvsub f1 f0) #x0000000000000001)
        (bvuge l1 l0)
        (bvule (bvsub l1 l0) #x0000000000000001)))))))
(check-sat)
(reset-assertions)

; 4. Small-n boundary checks (n = 0..4) directly on ExactBitlen and ExactBitlenLucas
(assert (not (and
  (= (ExactBitlen #x0000000000000000) #x0000000000000000)
  (= (ExactBitlen #x0000000000000001) #x0000000000000001)
  (= (ExactBitlen #x0000000000000002) #x0000000000000001)
  (= (ExactBitlen #x0000000000000003) #x0000000000000002)
  (= (ExactBitlen #x0000000000000004) #x0000000000000002)
  (= (ExactBitlenLucas #x0000000000000000) #x0000000000000002)
  (= (ExactBitlenLucas #x0000000000000001) #x0000000000000001)
  (= (ExactBitlenLucas #x0000000000000002) #x0000000000000002)
  (= (ExactBitlenLucas #x0000000000000003) #x0000000000000003)
  (= (ExactBitlenLucas #x0000000000000004) #x0000000000000003)
  (bvuge (ExactBitlenLucas #x0000000000000001) (ExactBitlen #x0000000000000001))
  (bvuge (ExactBitlenLucas #x0000000000000002) (ExactBitlen #x0000000000000002))
  (bvuge (ExactBitlenLucas #x0000000000000003) (ExactBitlen #x0000000000000003))
)))
(check-sat)
