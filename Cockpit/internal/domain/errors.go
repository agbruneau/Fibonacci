// Package domain defines pure API DTOs, exact 128-bit index estimators,
// Windows/WSL2 path translators, canonical error codes, and input validators
// for FibCockpit. It has zero internal imports.
package domain

import "slices"

// Process exit codes.
const (
	ExitOK    = 0
	ExitUsage = 2
)

// Canonical error codes normalized across CPU, GPU, Colab, and Cockpit APIs.
const (
	ErrCodeOK               = "OK"
	ErrCodeUsage            = "ERR_USAGE"
	ErrCodeVerifyFailed     = "ERR_VERIFY_FAILED"
	ErrCodeBinaryMissing    = "ERR_BINARY_MISSING"
	ErrCodePreflightRAM     = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk    = "ERR_PREFLIGHT_DISK"
	ErrCodeAuthColab        = "ERR_AUTH_COLAB"
	ErrCodeQuotaColab       = "ERR_QUOTA_COLAB"
	ErrCodeUnmeasuredRange  = "ERR_UNMEASURED_RANGE"
	ErrCodeToolchainMissing = "ERR_TOOLCHAIN_MISSING"
	ErrCodeRuntimeIO        = "ERR_RUNTIME_IO"
	ErrCodeTimeout          = "ERR_TIMEOUT"
	ErrCodeCanceled         = "ERR_CANCELED"
	ErrCodeForbidden        = "ERR_FORBIDDEN"
	ErrCodeNotFound         = "ERR_NOT_FOUND"
	ErrCodeQueueFull        = "ERR_QUEUE_FULL"
)

// Canonical cryptographic proof statuses.
const (
	ProofVerifiedEndToEnd     = "VERIFIED_END_TO_END"
	ProofLocalFIBCVerified    = "LOCAL_FIBC_VERIFIED_END_TO_END"
	ProofRemoteDualEngine     = "REMOTE_DUAL_ENGINE_AGREEMENT"
	ProofCertConsistent       = "CERT_CONSISTENT_NOT_E2E_PROOF"
	ProofRemoteCertConsistent = "REMOTE_CERT_CONSISTENT"
	ProofNone                 = "NONE"
)

// Job kinds and lifecycle states.
const (
	JobKindCompute = "compute"
	JobKindBuild   = "build"

	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusCompleted = "completed"
	JobStatusFailed    = "failed"
	JobStatusCanceled  = "canceled"
)

// Engine identifiers.
const (
	EngineCPU   = "cpu"
	EngineGPU   = "gpu"
	EngineColab = "colab"
)

// Supported execution target identifiers.
const (
	TargetCPUFibCalc       = "cpu:fibcalc"
	TargetGPUInproc        = "gpu:inproc"
	TargetGPUCPU           = "gpu:cpu"
	TargetGPUCUDA          = "gpu:cuda"
	TargetColabProbe       = "colab:probe"
	TargetColabGPU         = "colab:gpu"
	TargetColabCPU         = "colab:cpu"
	TargetColabCrossVerify = "colab:cross-verify"
)

// Artifact storage scopes.
const (
	ScopeCerts     = "certs"
	ScopeExports   = "exports"
	ScopeContracts = "contracts"
)

// Shared limits and defaults aligned across CPU/, GPU/, and Colab/.
const (
	MaxSupportedIndex         uint64  = 2_500_000_000_000_000_000
	R0MaxIndex                uint64  = 93
	R1AutoMaxIndex            uint64  = 50_000_000
	MaxGPUListExpansion       int     = 64
	MaxJobTargets             int     = 8
	MaxListQueryLimit         int     = 1000
	DefaultMerkleChunk        string  = "16M"
	DefaultPrecision          int     = 7
	MinPrecision              int     = 1
	MaxPrecision              int     = 34
	DefaultChallengePrimes    int     = 16
	MinChallengePrimes        int     = 16
	MaxChallengePrimes        int     = 32
	DefaultCalcTimeoutSec     int     = 7200
	DefaultColabMaxCU         float64 = 10.0
	DefaultColabProbeMaxCU    float64 = 1.0
	MaxColabMaxCU             float64 = 50.0
	MaxColabTTLSec            int     = 3000
	ProviderColab             string  = "colab"
	ProviderSSH               string  = "ssh"
	DefaultSSHPort            int     = 22
	DefaultRemoteWorkDir      string  = "/var/tmp/fibcolab"
	DefaultSSHMaxUSD          float64 = 5.0
	MaxSSHMaxUSD              float64 = 100.0
	MaxSSHTimeoutSec          int     = 43200
	CheckpointLocationWindows string  = "windows"
	CheckpointLocationWSL2    string  = "wsl2"
	SequenceFib               string  = "fib"
	SequenceLucas             string  = "lucas"
	SequencePair              string  = "pair"
)

// Allowlisted local build targets (0 CU).
const (
	BuildCPUWin   = "cpu-win"
	BuildCPUWSL   = "cpu-wsl"
	BuildGPUWin   = "gpu-win"
	BuildGPUWSL   = "gpu-wsl"
	BuildGPUCPU   = "gpu-cpu"
	BuildGPUCUDA  = "gpu-cuda"
	BuildColabWin = "colab-win"
	BuildColabWSL = "colab-wsl"
)

var validBuildTargets = []string{
	BuildCPUWin,
	BuildCPUWSL,
	BuildGPUWin,
	BuildGPUWSL,
	BuildGPUCPU,
	BuildGPUCUDA,
	BuildColabWin,
	BuildColabWSL,
}

var validTargetIDs = []string{
	TargetCPUFibCalc,
	TargetGPUInproc,
	TargetGPUCPU,
	TargetGPUCUDA,
	TargetColabProbe,
	TargetColabGPU,
	TargetColabCPU,
	TargetColabCrossVerify,
}

// ValidBuildTargets returns a copy of the allowlisted local build target IDs.
func ValidBuildTargets() []string {
	out := make([]string, len(validBuildTargets))
	copy(out, validBuildTargets)
	return out
}

// IsValidBuildTarget reports whether target is in the 8-target allowlist.
func IsValidBuildTarget(target string) bool {
	return slices.Contains(validBuildTargets, target)
}

// EngineForBuildTarget returns the parent engine ("cpu", "gpu", or "colab") for a build target.
func EngineForBuildTarget(target string) string {
	switch target {
	case BuildCPUWin, BuildCPUWSL:
		return EngineCPU
	case BuildGPUWin, BuildGPUWSL, BuildGPUCPU, BuildGPUCUDA:
		return EngineGPU
	case BuildColabWin, BuildColabWSL:
		return EngineColab
	default:
		return ""
	}
}

// IsValidTargetID reports whether id is a supported execution target.
func IsValidTargetID(id string) bool {
	return slices.Contains(validTargetIDs, id)
}

// IsColabTarget reports whether targetID targets Google Colab.
func IsColabTarget(targetID string) bool {
	switch targetID {
	case TargetColabProbe, TargetColabGPU, TargetColabCPU, TargetColabCrossVerify:
		return true
	default:
		return false
	}
}

// EngineForTargetID returns the parent engine ("cpu", "gpu", or "colab") for a target ID.
func EngineForTargetID(targetID string) string {
	switch targetID {
	case TargetCPUFibCalc:
		return EngineCPU
	case TargetGPUInproc, TargetGPUCPU, TargetGPUCUDA:
		return EngineGPU
	case TargetColabProbe, TargetColabGPU, TargetColabCPU, TargetColabCrossVerify:
		return EngineColab
	default:
		return ""
	}
}
