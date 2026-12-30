//go:build arm64 && !purego

#include "textflag.h"

// Native arm64 multi-word arithmetic kernels for internal/arith.
// Uses baseline ARMv8 integer instructions with zero unsafe imports and zero
// go:linkname bindings. Preserves platform register R18 and g register R28.

// func addVV(z, x, y []uint64) (c uint64)
TEXT ·addVV(SB), NOSPLIT, $0-80
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y_base+48(FP), R2
	ADDS ZR, ZR

	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, tail

loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	LDP.P 16(R2), (R9, R10)
	LDP.P 16(R2), (R11, R12)
	ADCS R9, R5
	ADCS R10, R6
	ADCS R11, R7
	ADCS R12, R8
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, loop4

tail:
	CBZ R3, done

tail_loop:
	MOVD.P 8(R1), R5
	MOVD.P 8(R2), R9
	ADCS R9, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, tail_loop

done:
	ADC ZR, ZR, R5
	MOVD R5, c+72(FP)
	RET

// func subVV(z, x, y []uint64) (c uint64)
TEXT ·subVV(SB), NOSPLIT, $0-80
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y_base+48(FP), R2
	SUBS ZR, ZR

	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, tail

loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	LDP.P 16(R2), (R9, R10)
	LDP.P 16(R2), (R11, R12)
	SBCS R9, R5
	SBCS R10, R6
	SBCS R11, R7
	SBCS R12, R8
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, loop4

tail:
	CBZ R3, done

tail_loop:
	MOVD.P 8(R1), R5
	MOVD.P 8(R2), R9
	SBCS R9, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, tail_loop

done:
	CSET CC, R5
	MOVD R5, c+72(FP)
	RET

// func addVW(z, x []uint64, y uint64) (c uint64)
TEXT ·addVW(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y+48(FP), R2
	CBZ R3, done

	MOVD.P 8(R1), R5
	ADDS R2, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBZ R3, carry_out
	BCC copy_rest

carry_loop:
	MOVD.P 8(R1), R5
	ADCS ZR, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBZ R3, carry_out
	BCS carry_loop

copy_rest:
	CMP R0, R1
	BEQ zero_out
	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, copy_tail

copy_loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, copy_loop4

copy_tail:
	CBZ R3, zero_out

copy_loop:
	MOVD.P 8(R1), R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, copy_loop

zero_out:
	MOVD ZR, R2
	B done

carry_out:
	ADC ZR, ZR, R2

done:
	MOVD R2, c+56(FP)
	RET

// func subVW(z, x []uint64, y uint64) (c uint64)
TEXT ·subVW(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y+48(FP), R2
	CBZ R3, done

	MOVD.P 8(R1), R5
	SUBS R2, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBZ R3, borrow_out
	BCS copy_rest

borrow_loop:
	MOVD.P 8(R1), R5
	SBCS ZR, R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBZ R3, borrow_out
	BCC borrow_loop

copy_rest:
	CMP R0, R1
	BEQ zero_out
	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, copy_tail

copy_loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, copy_loop4

copy_tail:
	CBZ R3, zero_out

copy_loop:
	MOVD.P 8(R1), R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, copy_loop

zero_out:
	MOVD ZR, R2
	B done

borrow_out:
	CSET CC, R2

done:
	MOVD R2, c+56(FP)
	RET

// func shlVU(z, x []uint64, s int) (c uint64)
TEXT ·shlVU(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD s+48(FP), R2
	AND $63, R2
	CBZ R3, zero_out
	CBZ R2, copy_zero

	MOVD $64, R4
	SUB R2, R4

	ADD R3<<3, R1
	ADD R3<<3, R0
	MOVD.W -8(R1), R5
	LSR R4, R5, R6
	SUB $1, R3
	CBZ R3, last_word

	CMP $4, R3
	BLO tail

loop4:
	MOVD -8(R1), R7
	MOVD -16(R1), R8
	MOVD -24(R1), R9
	MOVD -32(R1), R10

	LSL R2, R5, R11
	LSR R4, R7, R12
	ORR R12, R11

	LSL R2, R7, R12
	LSR R4, R8, R13
	ORR R13, R12

	LSL R2, R8, R13
	LSR R4, R9, R14
	ORR R14, R13

	LSL R2, R9, R14
	LSR R4, R10, R15
	ORR R15, R14

	MOVD R11, -8(R0)
	MOVD R12, -16(R0)
	MOVD R13, -24(R0)
	MOVD R14, -32(R0)
	MOVD R10, R5
	SUB $32, R1
	SUB $32, R0
	SUB $4, R3
	CMP $4, R3
	BHS loop4

tail:
	CBZ R3, last_word

tail_loop:
	MOVD.W -8(R1), R7
	LSL R2, R5, R11
	LSR R4, R7, R12
	ORR R12, R11
	MOVD.W R11, -8(R0)
	MOVD R7, R5
	SUB $1, R3
	CBNZ R3, tail_loop

last_word:
	LSL R2, R5
	MOVD.W R5, -8(R0)
	MOVD R6, c+56(FP)
	RET

copy_zero:
	CMP R0, R1
	BEQ zero_out
	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, copy_tail

copy_loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, copy_loop4

copy_tail:
	CBZ R3, zero_out

copy_loop:
	MOVD.P 8(R1), R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, copy_loop

zero_out:
	MOVD ZR, c+56(FP)
	RET

// func shrVU(z, x []uint64, s int) (c uint64)
TEXT ·shrVU(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD s+48(FP), R2
	AND $63, R2
	CBZ R3, zero_out
	CBZ R2, copy_zero

	MOVD $64, R4
	SUB R2, R4

	MOVD.P 8(R1), R5
	LSL R4, R5, R6
	SUB $1, R3
	CBZ R3, last_word

	CMP $4, R3
	BLO tail

loop4:
	MOVD 0(R1), R7
	MOVD 8(R1), R8
	MOVD 16(R1), R9
	MOVD 24(R1), R10

	LSR R2, R5, R11
	LSL R4, R7, R12
	ORR R12, R11

	LSR R2, R7, R12
	LSL R4, R8, R13
	ORR R13, R12

	LSR R2, R8, R13
	LSL R4, R9, R14
	ORR R14, R13

	LSR R2, R9, R14
	LSL R4, R10, R15
	ORR R15, R14

	MOVD R11, 0(R0)
	MOVD R12, 8(R0)
	MOVD R13, 16(R0)
	MOVD R14, 24(R0)
	MOVD R10, R5
	ADD $32, R1
	ADD $32, R0
	SUB $4, R3
	CMP $4, R3
	BHS loop4

tail:
	CBZ R3, last_word

tail_loop:
	MOVD.P 8(R1), R7
	LSR R2, R5, R11
	LSL R4, R7, R12
	ORR R12, R11
	MOVD.P R11, 8(R0)
	MOVD R7, R5
	SUB $1, R3
	CBNZ R3, tail_loop

last_word:
	LSR R2, R5
	MOVD.P R5, 8(R0)
	MOVD R6, c+56(FP)
	RET

copy_zero:
	CMP R0, R1
	BEQ zero_out
	LSR $2, R3, R4
	AND $3, R3
	CBZ R4, copy_tail

copy_loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, copy_loop4

copy_tail:
	CBZ R3, zero_out

copy_loop:
	MOVD.P 8(R1), R5
	MOVD.P R5, 8(R0)
	SUB $1, R3
	CBNZ R3, copy_loop

zero_out:
	MOVD ZR, c+56(FP)
	RET

// func addMulVVW(z, x []uint64, y uint64) (c uint64)
TEXT ·addMulVVW(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y+48(FP), R2
	MOVD ZR, R4
	CBZ R3, done

	LSR $1, R3, R10
	AND $1, R3
	CBZ R10, tail

loop2:
	LDP.P 16(R1), (R5, R9)
	LDP 0(R0), (R6, R11)

	MUL R2, R5, R7
	UMULH R2, R5, R8
	MUL R2, R9, R12
	UMULH R2, R9, R13

	ADDS R6, R7
	ADC ZR, R8
	ADDS R4, R7
	ADC ZR, R8, R4

	ADDS R11, R12
	ADC ZR, R13
	ADDS R4, R12
	ADC ZR, R13, R4

	STP.P (R7, R12), 16(R0)
	SUB $1, R10
	CBNZ R10, loop2

tail:
	CBZ R3, done

	MOVD 0(R1), R5
	MOVD 0(R0), R6
	MUL R2, R5, R7
	UMULH R2, R5, R8
	ADDS R6, R7
	ADC ZR, R8
	ADDS R4, R7
	ADC ZR, R8, R4
	MOVD R7, 0(R0)

done:
	MOVD R4, c+56(FP)
	RET

// func mulAddVWW(z, x []uint64, y, r uint64) (c uint64)
TEXT ·mulAddVWW(SB), NOSPLIT, $0-72
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R3
	MOVD x_base+24(FP), R1
	MOVD y+48(FP), R2
	MOVD r+56(FP), R4
	CBZ R3, done

	LSR $1, R3, R10
	AND $1, R3
	CBZ R10, tail

loop2:
	LDP.P 16(R1), (R5, R9)

	MUL R2, R5, R7
	UMULH R2, R5, R8
	MUL R2, R9, R12
	UMULH R2, R9, R13

	ADDS R4, R7
	ADC ZR, R8, R4

	ADDS R4, R12
	ADC ZR, R13, R4

	STP.P (R7, R12), 16(R0)
	SUB $1, R10
	CBNZ R10, loop2

tail:
	CBZ R3, done

	MOVD 0(R1), R5
	MUL R2, R5, R7
	UMULH R2, R5, R8
	ADDS R4, R7
	ADC ZR, R8, R4
	MOVD R7, 0(R0)

done:
	MOVD R4, c+64(FP)
	RET

// func addSubVV(sum, diff, x, y []uint64) (c, b uint64)
TEXT ·addSubVV(SB), NOSPLIT, $0-112
	MOVD sum_base+0(FP), R0
	MOVD sum_len+8(FP), R4
	MOVD diff_base+24(FP), R1
	MOVD x_base+48(FP), R2
	MOVD y_base+72(FP), R3
	MOVD ZR, R5
	MOVD ZR, R6
	CBZ R4, done

	LSR $2, R4, R7
	AND $3, R4
	CBZ R7, tail

loop4:
	LDP.P 16(R2), (R8, R9)
	LDP.P 16(R2), (R10, R11)
	LDP.P 16(R3), (R12, R13)
	LDP.P 16(R3), (R14, R15)

	CMP $1, R5
	ADCS R12, R8, R16
	ADCS R13, R9, R17
	ADCS R14, R10, R19
	ADCS R15, R11, R20
	ADC ZR, ZR, R5

	CMP R6, ZR
	SBCS R12, R8, R21
	SBCS R13, R9, R22
	SBCS R14, R10, R23
	SBCS R15, R11, R24
	CSET CC, R6

	STP.P (R16, R17), 16(R0)
	STP.P (R19, R20), 16(R0)
	STP.P (R21, R22), 16(R1)
	STP.P (R23, R24), 16(R1)

	SUB $1, R7
	CBNZ R7, loop4

tail:
	CBZ R4, done

tail_loop:
	MOVD.P 8(R2), R8
	MOVD.P 8(R3), R12

	CMP $1, R5
	ADCS R12, R8, R16
	ADC ZR, ZR, R5

	CMP R6, ZR
	SBCS R12, R8, R21
	CSET CC, R6

	MOVD.P R16, 8(R0)
	MOVD.P R21, 8(R1)
	SUB $1, R4
	CBNZ R4, tail_loop

done:
	MOVD R5, c+96(FP)
	MOVD R6, b+104(FP)
	RET

// func negVV(z, y []uint64, borrow uint64) (b uint64)
TEXT ·negVV(SB), NOSPLIT, $0-64
	MOVD z_base+0(FP), R0
	MOVD z_len+8(FP), R2
	MOVD y_base+24(FP), R1
	MOVD borrow+48(FP), R3
	CBZ R2, done
	CBNZ R3, not_phase

zero_scan:
	MOVD.P 8(R1), R5
	CBNZ R5, first_nonzero
	MOVD.P ZR, 8(R0)
	SUB $1, R2
	CBNZ R2, zero_scan
	MOVD ZR, R3
	B done

first_nonzero:
	NEG R5, R5
	MOVD.P R5, 8(R0)
	MOVD $1, R3
	SUB $1, R2
	CBZ R2, done

not_phase:
	MOVD $1, R3
	LSR $2, R2, R4
	AND $3, R2
	CBZ R4, not_tail

not_loop4:
	LDP.P 16(R1), (R5, R6)
	LDP.P 16(R1), (R7, R8)
	MVN R5, R5
	MVN R6, R6
	MVN R7, R7
	MVN R8, R8
	STP.P (R5, R6), 16(R0)
	STP.P (R7, R8), 16(R0)
	SUB $1, R4
	CBNZ R4, not_loop4

not_tail:
	CBZ R2, done

not_tail_loop:
	MOVD.P 8(R1), R5
	MVN R5, R5
	MOVD.P R5, 8(R0)
	SUB $1, R2
	CBNZ R2, not_tail_loop

done:
	MOVD R3, b+56(FP)
	RET
