//go:build amd64 && !purego

#include "textflag.h"

// Native baseline amd64 multi-word arithmetic kernels for internal/bigfft.
// Uses only baseline x86-64 integer instructions (ADCQ, SBBQ, SHLDQ, MULQ)
// with zero unsafe imports and zero go:linkname coupling to math/big.

// func addVV(z, x, y []Word) (c Word)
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

// func subVV(z, x, y []Word) (c Word)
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

// func addVW(z, x []Word, y Word) (c Word)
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

// func subVW(z, x []Word, y Word) (c Word)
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

// func shlVU(z, x []Word, s uint) (c Word)
TEXT ·shlVU(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ s+48(FP), R13
	ANDQ $63, R13
	TESTQ BX, BX
	JZ zero_out
	TESTQ R13, R13
	JZ copy_zero

	MOVQ $64, R14
	SUBQ R13, R14             // R14 = 64 - s (1..63)

	LEAQ -8(R8)(BX*8), R8
	LEAQ -8(R10)(BX*8), R10
	MOVQ 0(R8), R11           // R11 = x[n-1]
	MOVQ R11, AX
	MOVQ R14, CX
	SHRQ CX, AX               // AX = x[n-1] >> (64 - s) = carry out
	DECQ BX
	JZ last_word

loop:
	MOVQ -8(R8), R12          // R12 = x[i-1]
	MOVQ R13, CX
	SHLQ CX, R11              // R11 = x[i] << s
	MOVQ R12, R15
	MOVQ R14, CX
	SHRQ CX, R15              // R15 = x[i-1] >> (64 - s)
	ORQ R15, R11
	MOVQ R11, 0(R10)
	MOVQ R12, R11
	SUBQ $8, R8
	SUBQ $8, R10
	DECQ BX
	JNZ loop

last_word:
	MOVQ R13, CX
	SHLQ CX, R11              // z[0] = x[0] << s
	MOVQ R11, 0(R10)
	MOVQ AX, c+56(FP)
	RET

copy_zero:
	CMPQ R10, R8
	JE zero_out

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

// func addMulVVW(z, x []Word, y Word) (c Word)
TEXT ·addMulVVW(SB), NOSPLIT, $0-64
	MOVQ z_base+0(FP), R10
	MOVQ z_len+8(FP), BX
	MOVQ x_base+24(FP), R8
	MOVQ y+48(FP), R9
	XORQ CX, CX
	TESTQ BX, BX
	JZ done

loop:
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
	JNZ loop

done:
	MOVQ CX, c+56(FP)
	RET
