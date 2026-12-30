//go:build amd64 && !purego

#include "textflag.h"

// Native amd64 multi-word arithmetic kernels for internal/arith.
// Uses baseline x86-64 integer instructions plus an opt-in BMI2/ADX kernel
// (addMulVVWBMI2), with zero AVX-512 512-bit vector instructions, zero unsafe imports,
// and zero go:linkname bindings.

// func addVV(z, x, y []uint64) (c uint64)
TEXT ·addVV(SB), NOSPLIT, $0-80
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y_base+48(FP), R9
	XORQ AX, AX

	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ tail

loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	ADCQ 0(R9), R11
	ADCQ 8(R9), R12
	ADCQ 16(R9), R13
	ADCQ 24(R9), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R9), R9
	LEAQ 32(R10), R10
	DECQ CX
	JNZ loop4

tail:
	ADCQ $0, AX
	TESTQ BX, BX
	JZ done
	NEGQ AX

tail_loop:
	MOVQ 0(R8), R11
	ADCQ 0(R9), R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R9), R9
	LEAQ 8(R10), R10
	DECQ BX
	JNZ tail_loop
	MOVQ $0, AX
	ADCQ $0, AX

done:
	MOVQ AX, c+72(FP)
	RET

// func subVV(z, x, y []uint64) (c uint64)
TEXT ·subVV(SB), NOSPLIT, $0-80
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y_base+48(FP), R9
	XORQ AX, AX

	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ tail

loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	SBBQ 0(R9), R11
	SBBQ 8(R9), R12
	SBBQ 16(R9), R13
	SBBQ 24(R9), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R9), R9
	LEAQ 32(R10), R10
	DECQ CX
	JNZ loop4

tail:
	ADCQ $0, AX
	TESTQ BX, BX
	JZ done
	NEGQ AX

tail_loop:
	MOVQ 0(R8), R11
	SBBQ 0(R9), R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R9), R9
	LEAQ 8(R10), R10
	DECQ BX
	JNZ tail_loop
	MOVQ $0, AX
	ADCQ $0, AX

done:
	MOVQ AX, c+72(FP)
	RET

// func addVW(z, x []uint64, y uint64) (c uint64)
TEXT ·addVW(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), AX
	TESTQ BX, BX
	JZ done

	ADDQ 0(R8), AX
	MOVQ AX, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JZ carry_out
	JNC copy_rest

carry_loop:
	MOVQ 0(R8), AX
	ADCQ $0, AX
	MOVQ AX, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JZ carry_out
	JC carry_loop

copy_rest:
	CMPQ R10, R8
	JE zero_out
	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ copy_tail

copy_loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ CX
	JNZ copy_loop4

copy_tail:
	TESTQ BX, BX
	JZ zero_out

copy_loop:
	MOVQ 0(R8), AX
	MOVQ AX, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JNZ copy_loop

zero_out:
	XORQ AX, AX
	JMP done

carry_out:
	MOVQ $0, AX
	ADCQ $0, AX

done:
	MOVQ AX, c+56(FP)
	RET

// func subVW(z, x []uint64, y uint64) (c uint64)
TEXT ·subVW(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), AX
	TESTQ BX, BX
	JZ done

	MOVQ 0(R8), R11
	SUBQ AX, R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JZ borrow_out
	JNC copy_rest

borrow_loop:
	MOVQ 0(R8), R11
	SBBQ $0, R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JZ borrow_out
	JC borrow_loop

copy_rest:
	CMPQ R10, R8
	JE zero_out
	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ copy_tail

copy_loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ CX
	JNZ copy_loop4

copy_tail:
	TESTQ BX, BX
	JZ zero_out

copy_loop:
	MOVQ 0(R8), R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JNZ copy_loop

zero_out:
	XORQ AX, AX
	JMP done

borrow_out:
	MOVQ $0, AX
	ADCQ $0, AX

done:
	MOVQ AX, c+56(FP)
	RET

// func shlVU(z, x []uint64, s int) (c uint64)
TEXT ·shlVU(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ s+48(FP), SI
	ANDQ $63, SI
	TESTQ BX, BX
	JZ zero_out
	TESTQ SI, SI
	JZ copy_zero

	MOVQ $64, DI
	SUBQ SI, DI

	LEAQ -8(R8)(BX*8), R8
	LEAQ -8(R10)(BX*8), R10
	MOVQ 0(R8), R11
	MOVQ R11, AX
	MOVQ DI, CX
	SHRQ CX, AX
	DECQ BX
	JZ last_word

	CMPQ BX, $3
	JB tail

loop3:
	MOVQ -8(R8), R12
	MOVQ -16(R8), R13
	MOVQ -24(R8), R14
	MOVQ R12, R15
	MOVQ R13, DX
	MOVQ R14, R9

	MOVQ SI, CX
	SHLQ CX, R11
	SHLQ CX, R12
	SHLQ CX, R13

	MOVQ DI, CX
	SHRQ CX, R15
	SHRQ CX, DX
	SHRQ CX, R9

	ORQ R15, R11
	ORQ DX, R12
	ORQ R9, R13
	MOVQ R11, 0(R10)
	MOVQ R12, -8(R10)
	MOVQ R13, -16(R10)
	MOVQ R14, R11
	SUBQ $24, R8
	SUBQ $24, R10
	SUBQ $3, BX
	CMPQ BX, $3
	JAE loop3

tail:
	TESTQ BX, BX
	JZ last_word

tail_loop:
	MOVQ -8(R8), R12
	MOVQ R12, R15
	MOVQ SI, CX
	SHLQ CX, R11
	MOVQ DI, CX
	SHRQ CX, R15
	ORQ R15, R11
	MOVQ R11, 0(R10)
	MOVQ R12, R11
	SUBQ $8, R8
	SUBQ $8, R10
	DECQ BX
	JNZ tail_loop

last_word:
	MOVQ SI, CX
	SHLQ CX, R11
	MOVQ R11, 0(R10)
	MOVQ AX, c+56(FP)
	RET

copy_zero:
	CMPQ R10, R8
	JE zero_out
	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ copy_tail

copy_loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ CX
	JNZ copy_loop4

copy_tail:
	TESTQ BX, BX
	JZ zero_out

copy_loop:
	MOVQ 0(R8), R11
	MOVQ R11, 0(R10)
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ copy_loop

zero_out:
	XORQ AX, AX
	MOVQ AX, c+56(FP)
	RET

// func shrVU(z, x []uint64, s int) (c uint64)
TEXT ·shrVU(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ s+48(FP), SI
	ANDQ $63, SI
	TESTQ BX, BX
	JZ zero_out
	TESTQ SI, SI
	JZ copy_zero

	MOVQ $64, DI
	SUBQ SI, DI

	MOVQ 0(R8), R11
	MOVQ R11, AX
	MOVQ DI, CX
	SHLQ CX, AX
	DECQ BX
	JZ last_word

	CMPQ BX, $3
	JB tail

loop3:
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	MOVQ R12, R15
	MOVQ R13, DX
	MOVQ R14, R9

	MOVQ SI, CX
	SHRQ CX, R11
	SHRQ CX, R12
	SHRQ CX, R13

	MOVQ DI, CX
	SHLQ CX, R15
	SHLQ CX, DX
	SHLQ CX, R9

	ORQ R15, R11
	ORQ DX, R12
	ORQ R9, R13
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, R11
	ADDQ $24, R8
	ADDQ $24, R10
	SUBQ $3, BX
	CMPQ BX, $3
	JAE loop3

tail:
	TESTQ BX, BX
	JZ last_word

tail_loop:
	MOVQ 8(R8), R12
	MOVQ R12, R15
	MOVQ SI, CX
	SHRQ CX, R11
	MOVQ DI, CX
	SHLQ CX, R15
	ORQ R15, R11
	MOVQ R11, 0(R10)
	MOVQ R12, R11
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ tail_loop

last_word:
	MOVQ SI, CX
	SHRQ CX, R11
	MOVQ R11, 0(R10)
	MOVQ AX, c+56(FP)
	RET

copy_zero:
	CMPQ R10, R8
	JE zero_out
	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ copy_tail

copy_loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ CX
	JNZ copy_loop4

copy_tail:
	TESTQ BX, BX
	JZ zero_out

copy_loop:
	MOVQ 0(R8), R11
	MOVQ R11, 0(R10)
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ copy_loop

zero_out:
	XORQ AX, AX
	MOVQ AX, c+56(FP)
	RET

// func addMulVVW(z, x []uint64, y uint64) (c uint64)
TEXT ·addMulVVW(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), R9
	XORQ CX, CX
	TESTQ BX, BX
	JZ done

	MOVQ BX, SI
	SHRQ $2, SI
	ANDQ $3, BX
	TESTQ SI, SI
	JZ tail

loop4:
	MOVQ 0(R8), AX
	MULQ R9
	ADDQ 0(R10), AX
	ADCQ $0, DX
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 0(R10)
	MOVQ DX, CX

	MOVQ 8(R8), AX
	MULQ R9
	ADDQ 8(R10), AX
	ADCQ $0, DX
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 8(R10)
	MOVQ DX, CX

	MOVQ 16(R8), AX
	MULQ R9
	ADDQ 16(R10), AX
	ADCQ $0, DX
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 16(R10)
	MOVQ DX, CX

	MOVQ 24(R8), AX
	MULQ R9
	ADDQ 24(R10), AX
	ADCQ $0, DX
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 24(R10)
	MOVQ DX, CX

	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ SI
	JNZ loop4

tail:
	TESTQ BX, BX
	JZ done

tail_loop:
	MOVQ 0(R8), AX
	MULQ R9
	ADDQ 0(R10), AX
	ADCQ $0, DX
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 0(R10)
	MOVQ DX, CX
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ tail_loop

done:
	MOVQ CX, c+56(FP)
	RET

// func mulAddVWW(z, x []uint64, y, r uint64) (c uint64)
// Overwrites z = x*y + r without reading z.
TEXT ·mulAddVWW(SB), NOSPLIT, $0-72
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), R9
	MOVQ r+56(FP), CX
	TESTQ BX, BX
	JZ done

	MOVQ BX, SI
	SHRQ $2, SI
	ANDQ $3, BX
	TESTQ SI, SI
	JZ tail

loop4:
	MOVQ 0(R8), AX
	MULQ R9
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 0(R10)
	MOVQ DX, CX

	MOVQ 8(R8), AX
	MULQ R9
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 8(R10)
	MOVQ DX, CX

	MOVQ 16(R8), AX
	MULQ R9
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 16(R10)
	MOVQ DX, CX

	MOVQ 24(R8), AX
	MULQ R9
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 24(R10)
	MOVQ DX, CX

	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ SI
	JNZ loop4

tail:
	TESTQ BX, BX
	JZ done

tail_loop:
	MOVQ 0(R8), AX
	MULQ R9
	ADDQ CX, AX
	ADCQ $0, DX
	MOVQ AX, 0(R10)
	MOVQ DX, CX
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ tail_loop

done:
	MOVQ CX, c+64(FP)
	RET

// func addMulVVWBMI2(z, x []uint64, y uint64) (c uint64)
// 8x unrolled BMI2+ADX kernel using MULXQ/ADCXQ/ADOXQ with DX = y.
TEXT ·addMulVVWBMI2(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), DX
	XORQ R9, R9
	TESTQ BX, BX
	JZ done

	CMPQ BX, $8
	JB tail

loop8:
	XORQ AX, AX

	MULXQ 0(R8), R11, R12
	ADCXQ 0(R10), R11
	ADOXQ R9, R11
	MOVQ R11, 0(R10)

	MULXQ 8(R8), R11, R13
	ADCXQ 8(R10), R11
	ADOXQ R12, R11
	MOVQ R11, 8(R10)

	MULXQ 16(R8), R11, R12
	ADCXQ 16(R10), R11
	ADOXQ R13, R11
	MOVQ R11, 16(R10)

	MULXQ 24(R8), R11, R13
	ADCXQ 24(R10), R11
	ADOXQ R12, R11
	MOVQ R11, 24(R10)

	MULXQ 32(R8), R11, R12
	ADCXQ 32(R10), R11
	ADOXQ R13, R11
	MOVQ R11, 32(R10)

	MULXQ 40(R8), R11, R13
	ADCXQ 40(R10), R11
	ADOXQ R12, R11
	MOVQ R11, 40(R10)

	MULXQ 48(R8), R11, R12
	ADCXQ 48(R10), R11
	ADOXQ R13, R11
	MOVQ R11, 48(R10)

	MULXQ 56(R8), R11, R9
	ADCXQ 56(R10), R11
	ADOXQ R12, R11
	MOVQ R11, 56(R10)

	MOVQ $0, AX
	ADCXQ AX, R9
	ADOXQ AX, R9

	LEAQ 64(R8), R8
	LEAQ 64(R10), R10
	SUBQ $8, BX
	CMPQ BX, $8
	JAE loop8

tail:
	TESTQ BX, BX
	JZ done

tail_loop:
	MULXQ 0(R8), AX, CX
	ADDQ 0(R10), AX
	ADCQ $0, CX
	ADDQ R9, AX
	ADCQ $0, CX
	MOVQ AX, 0(R10)
	MOVQ CX, R9
	ADDQ $8, R8
	ADDQ $8, R10
	DECQ BX
	JNZ tail_loop

done:
	MOVQ R9, c+56(FP)
	RET

// func addSubVV(sum, diff, x, y []uint64) (c, b uint64)
TEXT ·addSubVV(SB), NOSPLIT, $0-112
	MOVQ sum_base+0(FP), R10
	MOVQ sum_len+8(FP), BX
	MOVQ diff_base+24(FP), DX
	MOVQ x_base+48(FP), R8
	MOVQ y_base+72(FP), R9
	XORQ SI, SI
	XORQ DI, DI
	TESTQ BX, BX
	JZ done

	CMPQ DX, R8
	JE tail_loop
	CMPQ DX, R9
	JE tail_loop

	MOVQ BX, CX
	SHRQ $3, CX
	ANDQ $7, BX
	TESTQ CX, CX
	JZ tail4

loop8:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	NEGQ DI
	SBBQ 0(R9), R11
	SBBQ 8(R9), R12
	SBBQ 16(R9), R13
	SBBQ 24(R9), R14
	MOVQ R11, 0(DX)
	MOVQ R12, 8(DX)
	MOVQ R13, 16(DX)
	MOVQ R14, 24(DX)

	MOVQ 32(R8), R11
	MOVQ 40(R8), R12
	MOVQ 48(R8), R13
	MOVQ 56(R8), R14
	SBBQ 32(R9), R11
	SBBQ 40(R9), R12
	SBBQ 48(R9), R13
	SBBQ 56(R9), R14
	MOVQ $0, DI
	ADCQ $0, DI
	MOVQ R11, 32(DX)
	MOVQ R12, 40(DX)
	MOVQ R13, 48(DX)
	MOVQ R14, 56(DX)

	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	NEGQ SI
	ADCQ 0(R9), R11
	ADCQ 8(R9), R12
	ADCQ 16(R9), R13
	ADCQ 24(R9), R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)

	MOVQ 32(R8), R11
	MOVQ 40(R8), R12
	MOVQ 48(R8), R13
	MOVQ 56(R8), R14
	ADCQ 32(R9), R11
	ADCQ 40(R9), R12
	ADCQ 48(R9), R13
	ADCQ 56(R9), R14
	MOVQ $0, SI
	ADCQ $0, SI
	MOVQ R11, 32(R10)
	MOVQ R12, 40(R10)
	MOVQ R13, 48(R10)
	MOVQ R14, 56(R10)

	LEAQ 64(R8), R8
	LEAQ 64(R9), R9
	LEAQ 64(R10), R10
	LEAQ 64(DX), DX
	DECQ CX
	JNZ loop8

tail4:
	CMPQ BX, $4
	JB tail

	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	NEGQ DI
	SBBQ 0(R9), R11
	SBBQ 8(R9), R12
	SBBQ 16(R9), R13
	SBBQ 24(R9), R14
	MOVQ $0, DI
	ADCQ $0, DI
	MOVQ R11, 0(DX)
	MOVQ R12, 8(DX)
	MOVQ R13, 16(DX)
	MOVQ R14, 24(DX)

	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	NEGQ SI
	ADCQ 0(R9), R11
	ADCQ 8(R9), R12
	ADCQ 16(R9), R13
	ADCQ 24(R9), R14
	MOVQ $0, SI
	ADCQ $0, SI
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)

	LEAQ 32(R8), R8
	LEAQ 32(R9), R9
	LEAQ 32(R10), R10
	LEAQ 32(DX), DX
	SUBQ $4, BX

tail:
	TESTQ BX, BX
	JZ done

tail_loop:
	MOVQ 0(R8), R11
	MOVQ 0(R9), R13
	MOVQ R11, AX

	NEGQ SI
	ADCQ R13, AX
	MOVQ $0, SI
	ADCQ $0, SI

	NEGQ DI
	SBBQ R13, R11
	MOVQ $0, DI
	ADCQ $0, DI

	MOVQ AX, 0(R10)
	MOVQ R11, 0(DX)

	LEAQ 8(R8), R8
	LEAQ 8(R9), R9
	LEAQ 8(R10), R10
	LEAQ 8(DX), DX
	DECQ BX
	JNZ tail_loop

done:
	MOVQ SI, c+96(FP)
	MOVQ DI, b+104(FP)
	RET

// func negVV(z, y []uint64, borrow uint64) (b uint64)
TEXT ·negVV(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ y_base+24(FP), R8
	MOVQ borrow+48(FP), AX
	TESTQ BX, BX
	JZ done
	TESTQ AX, AX
	JNZ not_phase

zero_scan:
	MOVQ 0(R8), R11
	TESTQ R11, R11
	JNZ first_nonzero
	MOVQ $0, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JNZ zero_scan
	XORQ AX, AX
	JMP done

first_nonzero:
	NEGQ R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	MOVQ $1, AX
	DECQ BX
	JZ done

not_phase:
	MOVQ $1, AX
	MOVQ BX, CX
	SHRQ $2, CX
	ANDQ $3, BX
	TESTQ CX, CX
	JZ not_tail

not_loop4:
	MOVQ 0(R8), R11
	MOVQ 8(R8), R12
	MOVQ 16(R8), R13
	MOVQ 24(R8), R14
	NOTQ R11
	NOTQ R12
	NOTQ R13
	NOTQ R14
	MOVQ R11, 0(R10)
	MOVQ R12, 8(R10)
	MOVQ R13, 16(R10)
	MOVQ R14, 24(R10)
	LEAQ 32(R8), R8
	LEAQ 32(R10), R10
	DECQ CX
	JNZ not_loop4

not_tail:
	TESTQ BX, BX
	JZ done

not_tail_loop:
	MOVQ 0(R8), R11
	NOTQ R11
	MOVQ R11, 0(R10)
	LEAQ 8(R8), R8
	LEAQ 8(R10), R10
	DECQ BX
	JNZ not_tail_loop

done:
	MOVQ AX, b+56(FP)
	RET
