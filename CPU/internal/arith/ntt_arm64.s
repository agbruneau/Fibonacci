//go:build arm64 && !purego

#include "textflag.h"

// Native ARMv8 3-prime 64-bit NTT and 192-bit Garner CRT kernels for arm64.
// Preserves R18 (platform register) and R28 (g).

#define ARM64_ADD_MOD(a, b, eps, res, tmp) \
	ADD b, a, tmp; \
	ADD eps, a, res; \
	ADDS b, res, res; \
	CSEL CS, res, tmp, res

#define ARM64_SUB_MOD(a, b, p, res, tmp) \
	SUBS b, a, res; \
	ADD p, res, tmp; \
	CSEL CS, res, tmp, res

#define ARM64_MUL_MOD_P1(a, b, p1, eps1, res, hi, t1, t2) \
	UMULH b, a, hi; \
	MUL b, a, res; \
	MOVWU hi, t1; \
	LSR $32, hi, t2; \
	SUBS t2, res, res; \
	ADD p1, res, t2; \
	CSEL CS, res, t2, res; \
	LSL $32, t1, hi; \
	SUB t1, hi, hi; \
	ADDS hi, res, res; \
	ADD eps1, res, t2; \
	CSEL CS, t2, res, res; \
	SUBS p1, res, t2; \
	CSEL CS, t2, res, res

#define ARM64_MUL_MOD_P2(a, b, p2, eps2, res, hi, t1, t2) \
	UMULH b, a, hi; \
	MUL b, a, res; \
	LSL $40, hi, t1; \
	LSR $24, hi, t2; \
	SUBS hi, t1, t1; \
	SBC ZR, t2, t2; \
	ADDS t1, res, res; \
	ADC ZR, t2, t2; \
	LSL $40, t2, t1; \
	LSR $24, t2, hi; \
	SUBS t2, t1, t1; \
	SBC ZR, hi, hi; \
	ADDS t1, res, res; \
	ADC ZR, hi, hi; \
	LSL $40, hi, t1; \
	SUB hi, t1, t1; \
	ADDS t1, res, res; \
	ADD eps2, res, t2; \
	CSEL CS, t2, res, res; \
	SUBS p2, res, t2; \
	CSEL CS, t2, res, res

#define ARM64_MUL_MONT_P3(a, b, p3, eps3, p3ninv, res, lo, t1, t2) \
	MUL b, a, lo; \
	UMULH b, a, res; \
	MUL p3ninv, lo, t1; \
	MUL p3, t1, t2; \
	UMULH p3, t1, t1; \
	ADDS lo, t2, ZR; \
	ADCS t1, res, res; \
	ADD eps3, res, t2; \
	CSEL CS, t2, res, res; \
	SUBS p3, res, t2; \
	CSEL CS, t2, res, res

// func nttPointwiseSqrP1ARM64(a []uint64)
TEXT ·nttPointwiseSqrP1ARM64(SB), NOSPLIT, $0-24
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	CBZ R1, done
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

loop:
	MOVD 0(R0), R4
	ARM64_MUL_MOD_P1(R4, R4, R24, R25, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttPointwiseSqrP2ARM64(a []uint64)
TEXT ·nttPointwiseSqrP2ARM64(SB), NOSPLIT, $0-24
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	CBZ R1, done
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

loop:
	MOVD 0(R0), R4
	ARM64_MUL_MOD_P2(R4, R4, R24, R25, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttPointwiseSqrP3ARM64(a []uint64)
TEXT ·nttPointwiseSqrP3ARM64(SB), NOSPLIT, $0-24
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	CBZ R1, done
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

loop:
	MOVD 0(R0), R4
	ARM64_MUL_MONT_P3(R4, R4, R24, R25, R23, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttPointwiseMulP1ARM64(dst, src []uint64)
TEXT ·nttPointwiseMulP1ARM64(SB), NOSPLIT, $0-48
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R1
	MOVD src_base+24(FP), R2
	CBZ R1, done
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

loop:
	MOVD 0(R0), R4
	MOVD.P 8(R2), R9
	ARM64_MUL_MOD_P1(R4, R9, R24, R25, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttPointwiseMulP2ARM64(dst, src []uint64)
TEXT ·nttPointwiseMulP2ARM64(SB), NOSPLIT, $0-48
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R1
	MOVD src_base+24(FP), R2
	CBZ R1, done
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

loop:
	MOVD 0(R0), R4
	MOVD.P 8(R2), R9
	ARM64_MUL_MOD_P2(R4, R9, R24, R25, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttPointwiseMulP3ARM64(dst, src []uint64)
TEXT ·nttPointwiseMulP3ARM64(SB), NOSPLIT, $0-48
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R1
	MOVD src_base+24(FP), R2
	CBZ R1, done
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

loop:
	MOVD 0(R0), R4
	MOVD.P 8(R2), R9
	ARM64_MUL_MONT_P3(R4, R9, R24, R25, R23, R5, R6, R7, R8)
	MOVD.P R5, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDIFSmallStagesP1ARM64(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP1ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4+24(FP), R22
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R6, R25, R8, R12)
	ARM64_SUB_MOD(R4, R6, R24, R9, R12)
	ARM64_ADD_MOD(R5, R7, R25, R10, R12)
	ARM64_SUB_MOD(R5, R7, R24, R11, R12)
	ARM64_MUL_MOD_P1(R11, R22, R24, R25, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_SUB_MOD(R8, R10, R24, R5, R12)
	ARM64_ADD_MOD(R9, R13, R25, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDIFSmallStagesP2ARM64(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP2ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4+24(FP), R22
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R6, R25, R8, R12)
	ARM64_SUB_MOD(R4, R6, R24, R9, R12)
	ARM64_ADD_MOD(R5, R7, R25, R10, R12)
	ARM64_SUB_MOD(R5, R7, R24, R11, R12)
	ARM64_MUL_MOD_P2(R11, R22, R24, R25, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_SUB_MOD(R8, R10, R24, R5, R12)
	ARM64_ADD_MOD(R9, R13, R25, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDIFSmallStagesP3ARM64(a []uint64, w4 uint64)
TEXT ·nttDIFSmallStagesP3ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4+24(FP), R22
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R6, R25, R8, R12)
	ARM64_SUB_MOD(R4, R6, R24, R9, R12)
	ARM64_ADD_MOD(R5, R7, R25, R10, R12)
	ARM64_SUB_MOD(R5, R7, R24, R11, R12)
	ARM64_MUL_MONT_P3(R11, R22, R24, R25, R23, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_SUB_MOD(R8, R10, R24, R5, R12)
	ARM64_ADD_MOD(R9, R13, R25, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDITSmallStagesP1ARM64(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP1ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4Inv+24(FP), R22
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R5, R25, R8, R12)
	ARM64_SUB_MOD(R4, R5, R24, R9, R12)
	ARM64_ADD_MOD(R6, R7, R25, R10, R12)
	ARM64_SUB_MOD(R6, R7, R24, R11, R12)
	ARM64_MUL_MOD_P1(R11, R22, R24, R25, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_ADD_MOD(R9, R13, R25, R5, R12)
	ARM64_SUB_MOD(R8, R10, R24, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDITSmallStagesP2ARM64(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP2ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4Inv+24(FP), R22
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R5, R25, R8, R12)
	ARM64_SUB_MOD(R4, R5, R24, R9, R12)
	ARM64_ADD_MOD(R6, R7, R25, R10, R12)
	ARM64_SUB_MOD(R6, R7, R24, R11, R12)
	ARM64_MUL_MOD_P2(R11, R22, R24, R25, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_ADD_MOD(R9, R13, R25, R5, R12)
	ARM64_SUB_MOD(R8, R10, R24, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDITSmallStagesP3ARM64(a []uint64, w4Inv uint64)
TEXT ·nttDITSmallStagesP3ARM64(SB), NOSPLIT, $0-32
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	LSR $2, R1
	CBZ R1, done
	MOVD w4Inv+24(FP), R22
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

loop:
	LDP 0(R0), (R4, R5)
	LDP 16(R0), (R6, R7)
	ARM64_ADD_MOD(R4, R5, R25, R8, R12)
	ARM64_SUB_MOD(R4, R5, R24, R9, R12)
	ARM64_ADD_MOD(R6, R7, R25, R10, R12)
	ARM64_SUB_MOD(R6, R7, R24, R11, R12)
	ARM64_MUL_MONT_P3(R11, R22, R24, R25, R23, R13, R14, R15, R16)

	ARM64_ADD_MOD(R8, R10, R25, R4, R12)
	ARM64_ADD_MOD(R9, R13, R25, R5, R12)
	ARM64_SUB_MOD(R8, R10, R24, R6, R12)
	ARM64_SUB_MOD(R9, R13, R24, R7, R12)
	STP.P (R4, R5), 16(R0)
	STP.P (R6, R7), 16(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func nttDIFRadix4StageP1ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP1ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4+104(FP), R22
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R0), R8
	MOVD 0(R5), R9
	ARM64_ADD_MOD(R8, R9, R25, R10, R12)
	ARM64_SUB_MOD(R8, R9, R24, R8, R12)

	MOVD 0(R4), R9
	MOVD 0(R6), R11
	ARM64_ADD_MOD(R9, R11, R25, R13, R12)
	ARM64_SUB_MOD(R9, R11, R24, R9, R12)

	ARM64_ADD_MOD(R10, R13, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R10, R13, R24, R10, R12)
	MOVD (R20)(R7), R11
	ARM64_MUL_MOD_P1(R10, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R4)

	ARM64_MUL_MOD_P1(R9, R22, R24, R25, R10, R15, R16, R17)

	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD (R19)(R7), R11
	ARM64_MUL_MOD_P1(R13, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R5)

	MOVD (R21)(R7), R11
	ARM64_MUL_MOD_P1(R8, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func nttDIFRadix4StageP2ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP2ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4+104(FP), R22
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R0), R8
	MOVD 0(R5), R9
	ARM64_ADD_MOD(R8, R9, R25, R10, R12)
	ARM64_SUB_MOD(R8, R9, R24, R8, R12)

	MOVD 0(R4), R9
	MOVD 0(R6), R11
	ARM64_ADD_MOD(R9, R11, R25, R13, R12)
	ARM64_SUB_MOD(R9, R11, R24, R9, R12)

	ARM64_ADD_MOD(R10, R13, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R10, R13, R24, R10, R12)
	MOVD (R20)(R7), R11
	ARM64_MUL_MOD_P2(R10, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R4)

	ARM64_MUL_MOD_P2(R9, R22, R24, R25, R10, R15, R16, R17)

	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD (R19)(R7), R11
	ARM64_MUL_MOD_P2(R13, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R5)

	MOVD (R21)(R7), R11
	ARM64_MUL_MOD_P2(R8, R11, R24, R25, R14, R15, R16, R17)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func nttDIFRadix4StageP3ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
TEXT ·nttDIFRadix4StageP3ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4+104(FP), R22
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R0), R8
	MOVD 0(R5), R9
	ARM64_ADD_MOD(R8, R9, R25, R10, R12)
	ARM64_SUB_MOD(R8, R9, R24, R8, R12)

	MOVD 0(R4), R9
	MOVD 0(R6), R11
	ARM64_ADD_MOD(R9, R11, R25, R13, R12)
	ARM64_SUB_MOD(R9, R11, R24, R9, R12)

	ARM64_ADD_MOD(R10, R13, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R10, R13, R24, R10, R12)
	MOVD (R20)(R7), R11
	ARM64_MUL_MONT_P3(R10, R11, R24, R25, R23, R14, R15, R16, R17)
	MOVD.P R14, 8(R4)

	ARM64_MUL_MONT_P3(R9, R22, R24, R25, R23, R10, R15, R16, R17)

	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD (R19)(R7), R11
	ARM64_MUL_MONT_P3(R13, R11, R24, R25, R23, R14, R15, R16, R17)
	MOVD.P R14, 8(R5)

	MOVD (R21)(R7), R11
	ARM64_MUL_MONT_P3(R8, R11, R24, R25, R23, R14, R15, R16, R17)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func nttDITRadix4StageP1ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP1ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4Inv+104(FP), R22
	MOVD $0xffffffff00000001, R24
	MOVD $0x00000000ffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R4), R9
	MOVD (R20)(R7), R11
	ARM64_MUL_MOD_P1(R9, R11, R24, R25, R10, R15, R16, R17)

	MOVD 0(R0), R8
	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD 0(R5), R9
	MOVD (R19)(R7), R11
	ARM64_MUL_MOD_P1(R9, R11, R24, R25, R10, R15, R16, R17)

	MOVD 0(R6), R9
	MOVD (R21)(R7), R11
	ARM64_MUL_MOD_P1(R9, R11, R24, R25, R14, R15, R16, R17)

	ARM64_ADD_MOD(R10, R14, R25, R9, R12)
	ARM64_SUB_MOD(R10, R14, R24, R10, R12)
	ARM64_MUL_MOD_P1(R10, R22, R24, R25, R11, R15, R16, R17)

	ARM64_ADD_MOD(R13, R9, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R13, R9, R24, R14, R12)
	MOVD.P R14, 8(R5)
	ARM64_ADD_MOD(R8, R11, R25, R14, R12)
	MOVD.P R14, 8(R4)
	ARM64_SUB_MOD(R8, R11, R24, R14, R12)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func nttDITRadix4StageP2ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP2ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4Inv+104(FP), R22
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R4), R9
	MOVD (R20)(R7), R11
	ARM64_MUL_MOD_P2(R9, R11, R24, R25, R10, R15, R16, R17)

	MOVD 0(R0), R8
	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD 0(R5), R9
	MOVD (R19)(R7), R11
	ARM64_MUL_MOD_P2(R9, R11, R24, R25, R10, R15, R16, R17)

	MOVD 0(R6), R9
	MOVD (R21)(R7), R11
	ARM64_MUL_MOD_P2(R9, R11, R24, R25, R14, R15, R16, R17)

	ARM64_ADD_MOD(R10, R14, R25, R9, R12)
	ARM64_SUB_MOD(R10, R14, R24, R10, R12)
	ARM64_MUL_MOD_P2(R10, R22, R24, R25, R11, R15, R16, R17)

	ARM64_ADD_MOD(R13, R9, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R13, R9, R24, R14, R12)
	MOVD.P R14, 8(R5)
	ARM64_ADD_MOD(R8, R11, R25, R14, R12)
	MOVD.P R14, 8(R4)
	ARM64_SUB_MOD(R8, R11, R24, R14, R12)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func nttDITRadix4StageP3ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
TEXT ·nttDITRadix4StageP3ARM64(SB), NOSPLIT, $0-112
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD step+24(FP), R2
	MOVD tw1_base+32(FP), R19
	MOVD tw2_base+56(FP), R20
	MOVD tw3_base+80(FP), R21
	MOVD w4Inv+104(FP), R22
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25

	LSL $3, R2, R3
	ADD R1<<3, R0, R26

outer:
	CMP R26, R0
	BHS done
	ADD R3, R0, R4
	ADD R3, R4, R5
	ADD R3, R5, R6
	MOVD ZR, R7

inner:
	MOVD 0(R4), R9
	MOVD (R20)(R7), R11
	ARM64_MUL_MONT_P3(R9, R11, R24, R25, R23, R10, R15, R16, R17)

	MOVD 0(R0), R8
	ARM64_ADD_MOD(R8, R10, R25, R13, R12)
	ARM64_SUB_MOD(R8, R10, R24, R8, R12)

	MOVD 0(R5), R9
	MOVD (R19)(R7), R11
	ARM64_MUL_MONT_P3(R9, R11, R24, R25, R23, R10, R15, R16, R17)

	MOVD 0(R6), R9
	MOVD (R21)(R7), R11
	ARM64_MUL_MONT_P3(R9, R11, R24, R25, R23, R14, R15, R16, R17)

	ARM64_ADD_MOD(R10, R14, R25, R9, R12)
	ARM64_SUB_MOD(R10, R14, R24, R10, R12)
	ARM64_MUL_MONT_P3(R10, R22, R24, R25, R23, R11, R15, R16, R17)

	ARM64_ADD_MOD(R13, R9, R25, R14, R12)
	MOVD.P R14, 8(R0)
	ARM64_SUB_MOD(R13, R9, R24, R14, R12)
	MOVD.P R14, 8(R5)
	ARM64_ADD_MOD(R8, R11, R25, R14, R12)
	MOVD.P R14, 8(R4)
	ARM64_SUB_MOD(R8, R11, R24, R14, R12)
	MOVD.P R14, 8(R6)

	ADD $8, R7
	CMP R3, R7
	BLO inner

	MOVD R6, R0
	B outer

done:
	RET

// func garnerStage1X2ARM64(x2Out, r1, r2 []uint64)
TEXT ·garnerStage1X2ARM64(SB), NOSPLIT, $0-72
	MOVD x2Out_base+0(FP), R0
	MOVD x2Out_len+8(FP), R1
	MOVD r1_base+24(FP), R2
	MOVD r2_base+48(FP), R3
	CBZ R1, done
	MOVD $0xfffffefffefeff01, R22
	MOVD $0xffffff0000000001, R24
	MOVD $0x000000ffffffffff, R25

loop:
	MOVD.P 8(R2), R4
	SUBS R24, R4, R5
	CSEL CS, R5, R4, R4

	MOVD.P 8(R3), R5
	ARM64_SUB_MOD(R5, R4, R24, R5, R6)
	ARM64_MUL_MOD_P2(R5, R22, R24, R25, R7, R8, R9, R10)
	MOVD.P R7, 8(R0)
	SUB $1, R1
	CBNZ R1, loop

done:
	RET

// func garnerCarryPass1ChunkWithCarryARM64(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)
TEXT ·garnerCarryPass1ChunkWithCarryARM64(SB), NOSPLIT, $0-104
	MOVD r1InOut_base+0(FP), R0
	MOVD r1InOut_len+8(FP), R1
	MOVD x2_base+24(FP), R2
	MOVD r3_base+48(FP), R3
	MOVD carryLo+72(FP), R4
	MOVD carryHi+80(FP), R5
	CBZ R1, done

	MOVD $0x00d4b1ffffff1e10, R19
	MOVD $0x889abc5e67777778, R20
	MOVD $0xffffffff00000001, R21
	MOVD $0xfffffeff00000001, R22
	MOVD $0xffffff0effffffff, R23
	MOVD $0xffffff0f00000001, R24
	MOVD $0x000000f0ffffffff, R25
	MOVD $0xfffffeff00000101, R26

loop:
	MOVD 0(R0), R6
	MOVD.P 8(R2), R7

	SUBS R24, R6, R8
	CSEL CS, R8, R6, R8

	ARM64_MUL_MONT_P3(R7, R19, R24, R25, R23, R9, R10, R11, R12)
	ARM64_ADD_MOD(R8, R9, R25, R8, R10)

	MOVD.P 8(R3), R9
	ARM64_SUB_MOD(R9, R8, R24, R9, R10)

	ARM64_MUL_MONT_P3(R9, R20, R24, R25, R23, R8, R10, R11, R12)

	ADDS R6, R4, R4
	ADCS ZR, R5, R5
	ADC ZR, ZR, R14

	MUL R21, R7, R10
	UMULH R21, R7, R11
	ADDS R10, R4, R4
	ADCS R11, R5, R5
	ADC ZR, R14, R14

	MUL R22, R8, R10
	UMULH R22, R8, R11
	ADDS R10, R4, R4
	ADCS R11, R5, R5
	ADC ZR, R14, R14

	MUL R26, R8, R10
	UMULH R26, R8, R11
	ADDS R10, R5, R5
	ADC R11, R14, R14

	MOVD.P R4, 8(R0)
	MOVD R5, R4
	MOVD R14, R5

	SUB $1, R1
	CBNZ R1, loop

done:
	MOVD R4, outCarryLo+88(FP)
	MOVD R5, outCarryHi+96(FP)
	RET
