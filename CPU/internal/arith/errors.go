package arith

import "errors"

var (
	// ErrEngineClosed is returned when an operation is attempted on a closed Engine.
	ErrEngineClosed = errors.New("arith: engine is closed")

	// ErrInvalidFFTParams is returned when FFT/Fermat plan parameters or read-only
	// constraints are invalid.
	ErrInvalidFFTParams = errors.New("arith: invalid FFT parameters")

	// ErrShapeMismatch is returned when a PolValues operand does not match the
	// FermatPlan transform shape.
	ErrShapeMismatch = errors.New("arith: transform shape mismatch")

	// ErrNTTLimitExceeded is returned when an NTT transform exceeds the maximum
	// addressable 5-smooth length or allocation limit.
	ErrNTTLimitExceeded = errors.New("arith: NTT size limit exceeded")
)
