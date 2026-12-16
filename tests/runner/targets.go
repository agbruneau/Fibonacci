package runner

// TargetID uniquely identifies an execution target across the four monorepo approaches.
type TargetID string

const (
	// FibCPU targets (Go native binary with algorithm selection).
	FibCPUFast   TargetID = "fibcpu:fast"
	FibCPUMatrix TargetID = "fibcpu:matrix"
	FibCPUFFT    TargetID = "fibcpu:fft"
	FibCPUAll    TargetID = "fibcpu:all"

	// FibPolyglotte targets (Go, Rust, TypeScript/Node, Python).
	PolyGo   TargetID = "poly:go"
	PolyRust TargetID = "poly:rust"
	PolyTS   TargetID = "poly:ts"
	PolyPy   TargetID = "poly:py"

	// FibGPU local targets (0 CU; never Colab).
	FibGPUFlint     TargetID = "fibgpu:cpu-flint"
	FibGPUCudaNTT   TargetID = "fibgpu:cuda-ntt"
	FibGPUCudaCuFFT TargetID = "fibgpu:cuda-cufft"

	// FibCPUGPU local targets (0 CU; never Colab).
	FibCPUGPUCPU  TargetID = "fibcpugpu:cpu"
	FibCPUGPUCUDA TargetID = "fibcpugpu:cuda"
)

// Approach names matching the four top-level engine directories in the monorepo.
const (
	ApproachFibCPU        = "FibCPU"
	ApproachFibPolyglotte = "FibPolyglotte"
	ApproachFibGPU        = "FibGPU"
	ApproachFibCPUGPU     = "FibCPUGPU"
)

// TargetInfo describes static capabilities and discovered runtime availability for a target.
type TargetInfo struct {
	ID                    TargetID
	Approach              string // "FibCPU" | "FibPolyglotte" | "FibGPU" | "FibCPUGPU"
	Available             bool
	SkipReason            string
	MaxSingleN            uint64
	SupportsList          bool
	SupportsSci           bool
	SupportsRawFIBCStdout bool
}

var orderedTargets = []TargetID{
	FibCPUFast,
	FibCPUMatrix,
	FibCPUFFT,
	FibCPUAll,
	PolyGo,
	PolyRust,
	PolyTS,
	PolyPy,
	FibGPUFlint,
	FibGPUCudaNTT,
	FibGPUCudaCuFFT,
	FibCPUGPUCPU,
	FibCPUGPUCUDA,
}

// AllTargets returns a fresh slice of all registered targets in canonical order.
func AllTargets() []TargetID {
	out := make([]TargetID, len(orderedTargets))
	copy(out, orderedTargets)
	return out
}

// DefaultTargetInfo returns the static capability metadata for a known TargetID
// before runtime environment discovery has populated Available/SkipReason.
func DefaultTargetInfo(id TargetID) (TargetInfo, bool) {
	switch id {
	case FibCPUFast:
		return TargetInfo{
			ID:                    FibCPUFast,
			Approach:              ApproachFibCPU,
			MaxSingleN:            100_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case FibCPUMatrix:
		return TargetInfo{
			ID:                    FibCPUMatrix,
			Approach:              ApproachFibCPU,
			MaxSingleN:            10_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case FibCPUFFT:
		return TargetInfo{
			ID:                    FibCPUFFT,
			Approach:              ApproachFibCPU,
			MaxSingleN:            1_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case FibCPUAll:
		return TargetInfo{
			ID:                    FibCPUAll,
			Approach:              ApproachFibCPU,
			MaxSingleN:            10_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case PolyGo:
		return TargetInfo{
			ID:                    PolyGo,
			Approach:              ApproachFibPolyglotte,
			MaxSingleN:            10_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case PolyRust:
		return TargetInfo{
			ID:                    PolyRust,
			Approach:              ApproachFibPolyglotte,
			MaxSingleN:            10_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case PolyTS:
		return TargetInfo{
			ID:                    PolyTS,
			Approach:              ApproachFibPolyglotte,
			MaxSingleN:            1_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case PolyPy:
		return TargetInfo{
			ID:                    PolyPy,
			Approach:              ApproachFibPolyglotte,
			MaxSingleN:            10_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case FibGPUFlint:
		return TargetInfo{
			ID:                    FibGPUFlint,
			Approach:              ApproachFibGPU,
			MaxSingleN:            10_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: false,
		}, true
	case FibGPUCudaNTT:
		return TargetInfo{
			ID:                    FibGPUCudaNTT,
			Approach:              ApproachFibGPU,
			MaxSingleN:            10_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: false,
		}, true
	case FibGPUCudaCuFFT:
		return TargetInfo{
			ID:                    FibGPUCudaCuFFT,
			Approach:              ApproachFibGPU,
			MaxSingleN:            1_000_000_000, // 16 GiB VRAM guard cleanly rejects 10B with exit 4
			SupportsList:          false,         // list worker args omit --allow-slow-fp64
			SupportsSci:           true,
			SupportsRawFIBCStdout: false,
		}, true
	case FibCPUGPUCPU:
		return TargetInfo{
			ID:                    FibCPUGPUCPU,
			Approach:              ApproachFibCPUGPU,
			MaxSingleN:            10_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: true,
		}, true
	case FibCPUGPUCUDA:
		return TargetInfo{
			ID:                    FibCPUGPUCUDA,
			Approach:              ApproachFibCPUGPU,
			MaxSingleN:            100_000_000_000,
			SupportsList:          true,
			SupportsSci:           true,
			SupportsRawFIBCStdout: false,
		}, true
	default:
		return TargetInfo{}, false
	}
}

func fibCPUAlgo(id TargetID) (string, bool) {
	switch id {
	case FibCPUFast:
		return "fast", true
	case FibCPUMatrix:
		return "matrix", true
	case FibCPUFFT:
		return "fft", true
	case FibCPUAll:
		return "all", true
	default:
		return "", false
	}
}

func fibGPUEngine(id TargetID) (string, bool) {
	switch id {
	case FibGPUFlint:
		return "cpu-flint", true
	case FibGPUCudaNTT:
		return "cuda-ntt", true
	case FibGPUCudaCuFFT:
		return "cuda-cufft", true
	default:
		return "", false
	}
}

func fibCPUGPUEngine(id TargetID) (string, bool) {
	switch id {
	case FibCPUGPUCPU:
		return "cpu", true
	case FibCPUGPUCUDA:
		return "cuda", true
	default:
		return "", false
	}
}
