//go:build amd64 && !purego

#include "textflag.h"

// BMI2 + ADX (MULXQ, ADCXQ, ADOXQ) 3-prime 64-bit NTT and 192-bit Garner CRT
// kernels for amd64. Uses zero AVX-512 512-bit vector instructions.
// Guarded at runtime by cpu.X86.HasBMI2 && cpu.X86.HasADX in kernels_amd64.go.

#define NTT_ADD_MOD(a, b, eps, res, tmp) \
	LEAQ (a)(b*1), tmp; \
	LEAQ (a)(eps*1), res; \
	ADDQ b, res; \
	CMOVQCC tmp, res

#define NTT_SUB_MOD(a, b, p, res, tmp) \
	MOVQ a, res; \
	SUBQ b, res; \
	LEAQ (res)(p*1), tmp; \
	CMOVQCS tmp, res

#define MUL_MOD_P1(a, p1, eps1, lo, hi, tmp1, tmp2) \
	MULXQ a, lo, hi; \
	MOVL hi, tmp1; \
	SHRQ $32, hi; \
	SUBQ hi, lo; \
	LEAQ (lo)(p1*1), tmp2; \
	CMOVQCS tmp2, lo; \
	MOVQ tmp1, hi; \
	SHLQ $32, hi; \
	SUBQ tmp1, hi; \
	ADDQ hi, lo; \
	LEAQ (lo)(eps1*1), tmp2; \
	CMOVQCS tmp2, lo; \
	MOVQ lo, tmp2; \
	SUBQ p1, tmp2; \
	CMOVQCC tmp2, lo

#define MUL_MOD_P2(a, p2, eps2, lo, hi, tmp1, tmp2) \
	MULXQ a, lo, hi; \
	MOVQ hi, tmp1; \
	SHLQ $40, tmp1; \
	MOVQ hi, tmp2; \
	SHRQ $24, tmp2; \
	SUBQ hi, tmp1; \
	SBBQ $0, tmp2; \
	ADDQ tmp1, lo; \
	ADCQ $0, tmp2; \
	MOVQ tmp2, tmp1; \
	SHLQ $40, tmp1; \
	MOVQ tmp2, hi; \
	SHRQ $24, hi; \
	SUBQ tmp2, tmp1; \
	SBBQ $0, hi; \
	ADDQ tmp1, lo; \
	ADCQ $0, hi; \
	MOVQ hi, tmp1; \
	SHLQ $40, tmp1; \
	SUBQ hi, tmp1; \
	ADDQ tmp1, lo; \
	LEAQ (lo)(eps2*1), tmp2; \
	CMOVQCS tmp2, lo; \
	MOVQ lo, tmp2; \
	SUBQ p2, tmp2; \
	CMOVQCC tmp2, lo

#define MUL_MONT_P3_DX(a, p3, eps3, p3ninv, res, tmp1, tmp2) \
	MULXQ a, tmp1, res; \
	MOVQ tmp1, DX; \
	IMULQ p3ninv, DX; \
	MULXQ p3, tmp2, DX; \
	ADDQ tmp1, tmp2; \
	ADCQ DX, res; \
	LEAQ (res)(eps3*1), tmp2; \
	CMOVQCS tmp2, res; \
	MOVQ res, tmp2; \
	SUBQ p3, tmp2; \
	CMOVQCC tmp2, res

// func nttPointwiseSqrP1BMI2(a []uint64)
TEXT ·nttPointwiseSqrP1BMI2(SB), NOSPLIT, $0-24
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(R8), DX
	MULXQ DX, AX, BX
	MOVQ 8(R8), DX
	MULXQ DX, R10, R11

	MOVL BX, CX
	MOVL R11, R12
	SHRQ $32, BX
	SHRQ $32, R11
	SUBQ BX, AX
	LEAQ (AX)(R14*1), SI
	CMOVQCS SI, AX
	SUBQ R11, R10
	LEAQ (R10)(R14*1), R13
	CMOVQCS R13, R10

	MOVQ CX, BX
	SHLQ $32, BX
	SUBQ CX, BX
	MOVQ R12, R11
	SHLQ $32, R11
	SUBQ R12, R11

	ADDQ BX, AX
	LEAQ (AX)(R15*1), SI
	CMOVQCS SI, AX
	ADDQ R11, R10
	LEAQ (R10)(R15*1), R13
	CMOVQCS R13, R10

	MOVQ AX, SI
	SUBQ R14, SI
	CMOVQCC SI, AX
	MOVQ R10, R13
	SUBQ R14, R13
	CMOVQCC R13, R10

	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(R8), DX
	MUL_MOD_P1(DX, R14, R15, AX, BX, CX, SI)
	MOVQ AX, 0(R8)

done:
	RET

// func nttPointwiseSqrP2BMI2(a []uint64)
TEXT ·nttPointwiseSqrP2BMI2(SB), NOSPLIT, $0-24
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(R8), DX
	MUL_MOD_P2(DX, R14, R15, AX, BX, CX, SI)
	MOVQ 8(R8), DX
	MUL_MOD_P2(DX, R14, R15, R10, R11, R12, R13)
	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(R8), DX
	MUL_MOD_P2(DX, R14, R15, AX, BX, CX, SI)
	MOVQ AX, 0(R8)

done:
	RET

// func nttPointwiseSqrP3BMI2(a []uint64)
TEXT ·nttPointwiseSqrP3BMI2(SB), NOSPLIT, $0-24
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(R8), DX
	MUL_MONT_P3_DX(DX, R14, R15, R13, AX, BX, CX)
	MOVQ 8(R8), DX
	MUL_MONT_P3_DX(DX, R14, R15, R13, R10, R11, R12)
	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(R8), DX
	MUL_MONT_P3_DX(DX, R14, R15, R13, AX, BX, CX)
	MOVQ AX, 0(R8)

done:
	RET

// func nttPointwiseMulP1BMI2(dst, src []uint64)
TEXT ·nttPointwiseMulP1BMI2(SB), NOSPLIT, $0-48
	MOVQ dst_base+0(FP), R8
	MOVQ dst_len+8(FP), R9
	MOVQ src_base+24(FP), DI
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(DI), DX
	MULXQ 0(R8), AX, BX
	MOVQ 8(DI), DX
	MULXQ 8(R8), R10, R11

	MOVL BX, CX
	MOVL R11, R12
	SHRQ $32, BX
	SHRQ $32, R11
	SUBQ BX, AX
	LEAQ (AX)(R14*1), SI
	CMOVQCS SI, AX
	SUBQ R11, R10
	LEAQ (R10)(R14*1), R13
	CMOVQCS R13, R10

	MOVQ CX, BX
	SHLQ $32, BX
	SUBQ CX, BX
	MOVQ R12, R11
	SHLQ $32, R11
	SUBQ R12, R11

	ADDQ BX, AX
	LEAQ (AX)(R15*1), SI
	CMOVQCS SI, AX
	ADDQ R11, R10
	LEAQ (R10)(R15*1), R13
	CMOVQCS R13, R10

	MOVQ AX, SI
	SUBQ R14, SI
	CMOVQCC SI, AX
	MOVQ R10, R13
	SUBQ R14, R13
	CMOVQCC R13, R10

	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	ADDQ $16, DI
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(DI), DX
	MUL_MOD_P1(0(R8), R14, R15, AX, BX, CX, SI)
	MOVQ AX, 0(R8)

done:
	RET

// func nttPointwiseMulP2BMI2(dst, src []uint64)
TEXT ·nttPointwiseMulP2BMI2(SB), NOSPLIT, $0-48
	MOVQ dst_base+0(FP), R8
	MOVQ dst_len+8(FP), R9
	MOVQ src_base+24(FP), DI
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(DI), DX
	MUL_MOD_P2(0(R8), R14, R15, AX, BX, CX, SI)
	MOVQ 8(DI), DX
	MUL_MOD_P2(8(R8), R14, R15, R10, R11, R12, R13)
	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	ADDQ $16, DI
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(DI), DX
	MUL_MOD_P2(0(R8), R14, R15, AX, BX, CX, SI)
	MOVQ AX, 0(R8)

done:
	RET

// func nttPointwiseMulP3BMI2(dst, src []uint64)
TEXT ·nttPointwiseMulP3BMI2(SB), NOSPLIT, $0-48
	MOVQ dst_base+0(FP), R8
	MOVQ dst_len+8(FP), R9
	MOVQ src_base+24(FP), DI
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

	CMPQ R9, $2
	JB tail

loop2:
	MOVQ 0(DI), DX
	MUL_MONT_P3_DX(0(R8), R14, R15, R13, AX, BX, CX)
	MOVQ 8(DI), DX
	MUL_MONT_P3_DX(8(R8), R14, R15, R13, R10, R11, R12)
	MOVQ AX, 0(R8)
	MOVQ R10, 8(R8)
	ADDQ $16, R8
	ADDQ $16, DI
	SUBQ $2, R9
	CMPQ R9, $2
	JAE loop2

tail:
	TESTQ R9, R9
	JZ done
	MOVQ 0(DI), DX
	MUL_MONT_P3_DX(0(R8), R14, R15, R13, AX, BX, CX)
	MOVQ AX, 0(R8)

done:
	RET

// func nttDIFSmallStagesP1BMI2(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP1BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ w4+24(FP), DX
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 16(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 8(R8), R11
	MOVQ 24(R8), R13
	NTT_ADD_MOD(R11, R13, R15, DI, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	MUL_MOD_P1(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 8(R8)
	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDIFSmallStagesP2BMI2(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP2BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ w4+24(FP), DX
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 16(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 8(R8), R11
	MOVQ 24(R8), R13
	NTT_ADD_MOD(R11, R13, R15, DI, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	MUL_MOD_P2(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 8(R8)
	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDIFSmallStagesP3BMI2(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP3BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 16(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 8(R8), R11
	MOVQ 24(R8), SI
	NTT_ADD_MOD(R11, SI, R15, DI, AX)
	NTT_SUB_MOD(R11, SI, R14, R11, AX)

	MOVQ w4+24(FP), DX
	MUL_MONT_P3_DX(R11, R14, R15, R13, SI, AX, BX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 8(R8)
	NTT_ADD_MOD(R10, SI, R15, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, SI, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDITSmallStagesP1BMI2(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP1BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ w4Inv+24(FP), DX
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 8(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 16(R8), R11
	MOVQ 24(R8), R13
	NTT_ADD_MOD(R11, R13, R15, DI, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	MUL_MOD_P1(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 8(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDITSmallStagesP2BMI2(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP2BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ w4Inv+24(FP), DX
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 8(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 16(R8), R11
	MOVQ 24(R8), R13
	NTT_ADD_MOD(R11, R13, R15, DI, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	MUL_MOD_P2(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 8(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDITSmallStagesP3BMI2(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP3BMI2(SB), NOSPLIT, $0-32
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), R9
	SHRQ $2, R9
	TESTQ R9, R9
	JZ done
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 8(R8), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 16(R8), R11
	MOVQ 24(R8), SI
	NTT_ADD_MOD(R11, SI, R15, DI, AX)
	NTT_SUB_MOD(R11, SI, R14, R11, AX)

	MOVQ w4Inv+24(FP), DX
	MUL_MONT_P3_DX(R11, R14, R15, R13, SI, AX, BX)

	NTT_ADD_MOD(R12, DI, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_ADD_MOD(R10, SI, R15, AX, BX)
	MOVQ AX, 8(R8)
	NTT_SUB_MOD(R12, DI, R14, AX, BX)
	MOVQ AX, 16(R8)
	NTT_SUB_MOD(R10, SI, R14, AX, BX)
	MOVQ AX, 24(R8)

	ADDQ $32, R8
	DECQ R9
	JNZ loop

done:
	RET

// func nttDIFRadix4StageP1BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP1BMI2(SB), NOSPLIT, $8-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ 0(R8), R10
	MOVQ (R8)(R9*2), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 0(SI), R11
	MOVQ (SI)(R9*2), R13
	NTT_ADD_MOD(R11, R13, R15, CX, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	NTT_ADD_MOD(R12, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, CX, R14, R12, AX)

	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1(R12, R14, R15, AX, BX, CX, R13)
	MOVQ AX, 0(SI)

	MOVQ w4+104(FP), DX
	MUL_MOD_P1(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1(R12, R14, R15, AX, BX, CX, R11)
	MOVQ AX, (R8)(R9*2)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1(R10, R14, R15, AX, BX, CX, R11)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func nttDIFRadix4StageP2BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP2BMI2(SB), NOSPLIT, $8-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ 0(R8), R10
	MOVQ (R8)(R9*2), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 0(SI), R11
	MOVQ (SI)(R9*2), R13
	NTT_ADD_MOD(R11, R13, R15, CX, AX)
	NTT_SUB_MOD(R11, R13, R14, R11, AX)

	NTT_ADD_MOD(R12, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, CX, R14, R12, AX)

	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2(R12, R14, R15, AX, BX, CX, R13)
	MOVQ AX, 0(SI)

	MOVQ w4+104(FP), DX
	MUL_MOD_P2(R11, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2(R12, R14, R15, AX, BX, CX, R11)
	MOVQ AX, (R8)(R9*2)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2(R10, R14, R15, AX, BX, CX, R11)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func nttDIFRadix4StageP3BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP3BMI2(SB), NOSPLIT, $8-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ 0(R8), R10
	MOVQ (R8)(R9*2), R11
	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ 0(SI), R11
	MOVQ (SI)(R9*2), BX
	NTT_ADD_MOD(R11, BX, R15, CX, AX)
	NTT_SUB_MOD(R11, BX, R14, R11, AX)

	NTT_ADD_MOD(R12, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R12, CX, R14, R12, AX)

	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX(R12, R14, R15, R13, AX, BX, CX)
	MOVQ AX, 0(SI)

	MOVQ w4+104(FP), DX
	MUL_MONT_P3_DX(R11, R14, R15, R13, R11, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, R12, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX(R12, R14, R15, R13, AX, BX, CX)
	MOVQ AX, (R8)(R9*2)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX(R10, R14, R15, R13, AX, BX, CX)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func nttDITRadix4StageP1BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP1BMI2(SB), NOSPLIT, $8-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffffff00000001, R14
	MOVQ $0x00000000ffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1(0(SI), R14, R15, R11, AX, BX, CX)

	MOVQ 0(R8), R10
	NTT_ADD_MOD(R10, R11, R15, R13, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1((R8)(R9*2), R14, R15, R12, AX, BX, CX)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P1((SI)(R9*2), R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, R11, R15, CX, AX)
	NTT_SUB_MOD(R12, R11, R14, R12, AX)

	NTT_ADD_MOD(R13, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R13, CX, R14, AX, BX)
	MOVQ AX, (R8)(R9*2)

	MOVQ w4Inv+104(FP), DX
	MUL_MOD_P1(R12, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 0(SI)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func nttDITRadix4StageP2BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP2BMI2(SB), NOSPLIT, $8-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2(0(SI), R14, R15, R11, AX, BX, CX)

	MOVQ 0(R8), R10
	NTT_ADD_MOD(R10, R11, R15, R13, AX)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2((R8)(R9*2), R14, R15, R12, AX, BX, CX)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MOD_P2((SI)(R9*2), R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R12, R11, R15, CX, AX)
	NTT_SUB_MOD(R12, R11, R14, R12, AX)

	NTT_ADD_MOD(R13, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R13, CX, R14, AX, BX)
	MOVQ AX, (R8)(R9*2)

	MOVQ w4Inv+104(FP), DX
	MUL_MOD_P2(R12, R14, R15, R11, AX, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 0(SI)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func nttDITRadix4StageP3BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP3BMI2(SB), NOSPLIT, $16-112
	MOVQ a_base+0(FP), R8
	MOVQ a_len+8(FP), AX
	MOVQ step+24(FP), R9
	SHLQ $3, R9
	LEAQ (R8)(AX*8), AX
	MOVQ AX, 0(SP)
	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

outer:
	CMPQ R8, 0(SP)
	JAE done
	LEAQ (R8)(R9*1), SI
	XORQ DI, DI

inner:
	MOVQ tw2_base+56(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX(0(SI), R14, R15, R13, R11, BX, CX)

	MOVQ 0(R8), R10
	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 8(SP)
	NTT_SUB_MOD(R10, R11, R14, R10, AX)

	MOVQ tw1_base+32(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX((R8)(R9*2), R14, R15, R13, R12, BX, CX)

	MOVQ tw3_base+80(FP), DX
	MOVQ (DX)(DI*1), DX
	MUL_MONT_P3_DX((SI)(R9*2), R14, R15, R13, R11, BX, CX)

	NTT_ADD_MOD(R12, R11, R15, CX, AX)
	NTT_SUB_MOD(R12, R11, R14, R12, AX)

	MOVQ 8(SP), R11
	NTT_ADD_MOD(R11, CX, R15, AX, BX)
	MOVQ AX, 0(R8)
	NTT_SUB_MOD(R11, CX, R14, AX, BX)
	MOVQ AX, (R8)(R9*2)

	MOVQ w4Inv+104(FP), DX
	MUL_MONT_P3_DX(R12, R14, R15, R13, R11, BX, CX)

	NTT_ADD_MOD(R10, R11, R15, AX, BX)
	MOVQ AX, 0(SI)
	NTT_SUB_MOD(R10, R11, R14, AX, BX)
	MOVQ AX, (SI)(R9*2)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	CMPQ DI, R9
	JB inner

	LEAQ (R8)(R9*2), R8
	ADDQ R9, R8
	JMP outer

done:
	RET

// func garnerStage1X2BMI2(x2Out, r1, r2 []uint64)
TEXT ·garnerStage1X2BMI2(SB), NOSPLIT, $0-72
	MOVQ x2Out_base+0(FP), R8
	MOVQ x2Out_len+8(FP), R9
	MOVQ r1_base+24(FP), SI
	MOVQ r2_base+48(FP), DI
	TESTQ R9, R9
	JZ done
	MOVQ $0xfffffefffefeff01, DX
	MOVQ $0xffffff0000000001, R14
	MOVQ $0x000000ffffffffff, R15

loop:
	MOVQ 0(SI), R10
	MOVQ R10, AX
	SUBQ R14, AX
	CMOVQCC AX, R10

	MOVQ 0(DI), R11
	NTT_SUB_MOD(R11, R10, R14, R11, AX)

	MUL_MOD_P2(R11, R14, R15, AX, BX, CX, R12)
	MOVQ AX, 0(R8)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	DECQ R9
	JNZ loop

done:
	RET

// func garnerCarryPass1ChunkWithCarryBMI2(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)
TEXT ·garnerCarryPass1ChunkWithCarryBMI2(SB), NOSPLIT, $32-104
	MOVQ r1InOut_base+0(FP), R8
	MOVQ r1InOut_len+8(FP), R9
	MOVQ x2_base+24(FP), SI
	MOVQ r3_base+48(FP), DI
	MOVQ carryLo+72(FP), AX
	MOVQ carryHi+80(FP), BX
	MOVQ AX, 0(SP)
	MOVQ BX, 8(SP)
	TESTQ R9, R9
	JZ done

	MOVQ $0xffffff0effffffff, R13
	MOVQ $0xffffff0f00000001, R14
	MOVQ $0x000000f0ffffffff, R15

loop:
	MOVQ 0(R8), R10
	MOVQ 0(SI), R11
	MOVQ R10, 16(SP)
	MOVQ R11, 24(SP)

	MOVQ R10, AX
	SUBQ R14, AX
	CMOVQCC AX, R10

	MOVQ $0x00d4b1ffffff1e10, DX
	MUL_MONT_P3_DX(R11, R14, R15, R13, AX, BX, CX)

	NTT_ADD_MOD(R10, AX, R15, R10, BX)

	MOVQ 0(DI), R11
	NTT_SUB_MOD(R11, R10, R14, R11, BX)

	MOVQ $0x889abc5e67777778, DX
	MUL_MONT_P3_DX(R11, R14, R15, R13, R10, BX, CX)

	MOVQ 16(SP), AX
	MOVQ 8(SP), BX
	XORQ CX, CX
	ADDQ 0(SP), AX
	ADCQ $0, BX
	ADCQ $0, CX

	MOVQ $0xffffffff00000001, DX
	MULXQ 24(SP), R11, R12
	ADDQ R11, AX
	ADCQ R12, BX
	ADCQ $0, CX

	MOVQ $0xfffffeff00000001, DX
	MULXQ R10, R11, R12
	MOVQ $0xfffffeff00000101, DX
	MULXQ R10, R10, DX

	TESTQ AX, AX
	ADCXQ R11, AX
	ADOXQ R10, BX
	ADCXQ R12, BX
	ADOXQ DX, CX
	MOVQ $0, R11
	ADCXQ R11, CX

	MOVQ AX, 0(R8)
	MOVQ BX, 0(SP)
	MOVQ CX, 8(SP)

	ADDQ $8, R8
	ADDQ $8, SI
	ADDQ $8, DI
	DECQ R9
	JNZ loop

done:
	MOVQ 0(SP), AX
	MOVQ 8(SP), BX
	MOVQ AX, outCarryLo+88(FP)
	MOVQ BX, outCarryHi+96(FP)
	RET
