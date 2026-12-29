package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

type rawFibTitanMerkleSibling struct {
	Hash string `json:"hash"`
	Side string `json:"side"`
}

type rawFibTitanMerkleProof struct {
	ChunkIndex  uint64                     `json:"chunk_index"`
	TotalChunks uint64                     `json:"total_chunks"`
	ChunkBytes  uint64                     `json:"chunk_bytes"`
	LeafSHA256  string                     `json:"leaf_sha256"`
	RootSHA256  string                     `json:"root_sha256"`
	Siblings    []rawFibTitanMerkleSibling `json:"siblings"`
	Verified    bool                       `json:"verified"`
}

type rawFibTitanVerify struct {
	Status                string                  `json:"status"`
	TargetKind            string                  `json:"target_kind"`
	Sequence              string                  `json:"sequence,omitempty"`
	Verified              bool                    `json:"verified"`
	N                     uint64                  `json:"n"`
	Bitlen                uint64                  `json:"bitlen"`
	Limbs                 uint64                  `json:"limbs"`
	FIBCSHA256            string                  `json:"fibc_sha256"`
	BoundarySHA256        string                  `json:"boundary_sha256,omitempty"`
	Sci                   string                  `json:"sci"`
	MerkleRootSHA256      string                  `json:"merkle_root_sha256"`
	LucasBitlen           *uint64                 `json:"lucas_bitlen,omitempty"`
	LucasLimbs            *uint64                 `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string                  `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string                  `json:"lucas_boundary_sha256,omitempty"`
	LucasSci              string                  `json:"lucas_sci,omitempty"`
	LucasMerkleRootSHA256 string                  `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool                   `json:"lucas_identity_ok,omitempty"`
	MerkleVerified        bool                    `json:"merkle_verified"`
	MerkleProof           *rawFibTitanMerkleProof `json:"merkle_proof,omitempty"`
	Ed25519Verified       bool                    `json:"ed25519_verified"`
	VerifyMS              uint64                  `json:"verify_ms"`
}

// VerifyArtifact verifies a confined .fibc or .cert.json artifact using either
// fibtitan verify --json or fibcalc -verify -machine (key=value with boundary_sha256).
func (r *Runner) VerifyArtifact(ctx context.Context, req domain.VerifyRequestDTO) domain.VerifyResponseDTO {
	start := time.Now()
	verifier := strings.ToLower(strings.TrimSpace(req.Verifier))
	if verifier == "" {
		verifier = "fibtitan"
	}
	resp := domain.VerifyResponseDTO{
		OK:        false,
		Verifier:  verifier,
		Scope:     req.Scope,
		ID:        req.ID,
		Status:    "FAILED",
		ErrorCode: domain.ErrCodeUsage,
	}

	if verifier != "fibtitan" && verifier != "fibcalc" {
		resp.Error = fmt.Sprintf("unsupported verifier %q (allowed: fibtitan, fibcalc)", req.Verifier)
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}
	if r.artifacts == nil {
		resp.ErrorCode = domain.ErrCodeRuntimeIO
		resp.Error = "artifact store not configured"
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}
	targetPath, err := r.artifacts.ResolvePath(req.Scope, req.ID)
	if err != nil {
		resp.ErrorCode = domain.ErrCodeNotFound
		resp.Error = err.Error()
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}

	lowID := strings.ToLower(req.ID)
	switch {
	case strings.HasSuffix(lowID, ".cert.json"):
		if raw, rErr := r.artifacts.ReadArtifact(req.Scope, req.ID, artifacts.MaxCertPreviewBytes); rErr == nil {
			if cert, pErr := domain.ParseNativeTitanCertificate(raw); pErr == nil {
				seedVerifyRespFromCert(&resp, cert)
			}
		}
	case strings.HasSuffix(lowID, ".lucc"):
		resp.Sequence = domain.SequenceLucas
	}

	if verifier == "fibtitan" {
		return r.verifyWithFibTitan(ctx, req, targetPath, resp, start)
	}
	return r.verifyWithFibCalc(ctx, req, targetPath, resp, start)
}

func (r *Runner) verifyWithFibTitan(
	ctx context.Context,
	req domain.VerifyRequestDTO,
	targetPath string,
	resp domain.VerifyResponseDTO,
	start time.Time,
) domain.VerifyResponseDTO {
	args := []string{"verify", targetPath, "--json"}
	if req.ChallengePrimes > 0 {
		args = append(args, "--challenge-primes", strconv.Itoa(req.ChallengePrimes))
	}
	if req.MerkleChunk != "" {
		args = append(args, "--merkle-chunk", req.MerkleChunk)
	}
	if req.MerkleRoot != "" {
		args = append(args, "--merkle-root", req.MerkleRoot)
	}
	if req.VerifyMerkleChunk != nil {
		args = append(args, "--verify-merkle-chunk", strconv.FormatUint(*req.VerifyMerkleChunk, 10))
	}
	if req.RequireEd25519 {
		args = append(args, "--require-ed25519")
	}

	proc := r.execFn(ctx, ProcessSpec{
		Bin:           r.fibTitanNativeBin(),
		Args:          args,
		Mode:          ProcessModeLocal,
		CaptureStdout: true,
	})
	resp.ElapsedMS = elapsedMS(start)

	var raw rawFibTitanVerify
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		resp.OK = raw.Verified && proc.ExitCode == 0
		resp.Status = firstNonEmpty(raw.Status, resp.Status)
		resp.N = uint64Ptr(raw.N)
		applyFibTitanVerifyPayload(&resp, &raw)
		if raw.VerifyMS > 0 {
			resp.ElapsedMS = raw.VerifyMS
		}
		if resp.OK {
			resp.ErrorCode = domain.ErrCodeOK
			return resp
		}
	}
	resp.OK = false
	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	resp.ErrorCode = NormalizeFailureCode(domain.EngineGPU, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeVerifyFailed)
	resp.Error = firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibtitan verify exited %d", proc.ExitCode))
	return resp
}

func seedVerifyRespFromCert(resp *domain.VerifyResponseDTO, cert *domain.NativeTitanCertificate) {
	resp.Details = cert.ToDTO()
	if cert.Sequence != "" {
		resp.Sequence = cert.Sequence
	}
	if cert.BoundarySHA256 != "" {
		resp.BoundarySHA256 = cert.BoundarySHA256
	}
	if cert.LUCCSHA256 != "" {
		resp.LUCCSHA256 = cert.LUCCSHA256
	}
	if cert.LucasBoundarySHA256 != "" {
		resp.LucasBoundarySHA256 = cert.LucasBoundarySHA256
	}
	if cert.LucasMerkleRootSHA256 != "" {
		resp.LucasMerkleRootSHA256 = cert.LucasMerkleRootSHA256
	}
	if cert.LucasSci != "" {
		resp.LucasSci = cert.LucasSci
	}
	if cert.LucasBitlen != nil {
		resp.LucasBitlen = uint64Ptr(*cert.LucasBitlen)
	}
	if cert.LucasLimbs != nil {
		resp.LucasLimbs = uint64Ptr(*cert.LucasLimbs)
	}
	if cert.LucasIdentityOK != nil {
		resp.LucasIdentityOK = boolPtr(*cert.LucasIdentityOK)
	}
}

func applyFibTitanVerifyPayload(resp *domain.VerifyResponseDTO, raw *rawFibTitanVerify) {
	if raw.Sequence != "" {
		resp.Sequence = raw.Sequence
	} else if strings.EqualFold(raw.TargetKind, "lucc") {
		resp.Sequence = domain.SequenceLucas
	}
	if raw.Bitlen > 0 || resp.Sequence != domain.SequenceLucas {
		resp.Bitlen = uint64Ptr(raw.Bitlen)
		resp.Limbs = uint64Ptr(raw.Limbs)
	}
	assignIfNonEmpty(&resp.Sci, raw.Sci)
	assignIfNonEmpty(&resp.FIBCSHA256, raw.FIBCSHA256)
	assignIfNonEmpty(&resp.BoundarySHA256, raw.BoundarySHA256)
	assignIfNonEmpty(&resp.MerkleRootSHA256, raw.MerkleRootSHA256)
	applyFibTitanVerifyLucas(resp, raw)
	resp.MerkleVerified = boolPtr(raw.MerkleVerified)
	resp.Ed25519Verified = boolPtr(raw.Ed25519Verified)
	if raw.MerkleProof != nil {
		resp.MerkleProof = mapRawMerkleProof(raw.MerkleProof)
	}
}

func applyFibTitanVerifyLucas(resp *domain.VerifyResponseDTO, raw *rawFibTitanVerify) {
	if raw.LucasBitlen != nil {
		resp.LucasBitlen = uint64Ptr(*raw.LucasBitlen)
	}
	if raw.LucasLimbs != nil {
		resp.LucasLimbs = uint64Ptr(*raw.LucasLimbs)
	}
	assignIfNonEmpty(&resp.LUCCSHA256, raw.LUCCSHA256)
	assignIfNonEmpty(&resp.LucasBoundarySHA256, raw.LucasBoundarySHA256)
	assignIfNonEmpty(&resp.LucasSci, raw.LucasSci)
	assignIfNonEmpty(&resp.LucasMerkleRootSHA256, raw.LucasMerkleRootSHA256)
	if raw.LucasIdentityOK != nil {
		resp.LucasIdentityOK = boolPtr(*raw.LucasIdentityOK)
	}
}

func assignIfNonEmpty(dst *string, val string) {
	if val != "" {
		*dst = val
	}
}

func mapRawMerkleProof(raw *rawFibTitanMerkleProof) *domain.MerkleProofDTO {
	siblings := make([]domain.MerkleSiblingDTO, len(raw.Siblings))
	for i, s := range raw.Siblings {
		siblings[i] = domain.MerkleSiblingDTO{
			Hash: s.Hash,
			Side: s.Side,
		}
	}
	return &domain.MerkleProofDTO{
		ChunkIndex:  raw.ChunkIndex,
		TotalChunks: raw.TotalChunks,
		ChunkBytes:  raw.ChunkBytes,
		LeafSHA256:  raw.LeafSHA256,
		RootSHA256:  raw.RootSHA256,
		Siblings:    siblings,
		Verified:    raw.Verified,
	}
}

func (r *Runner) verifyWithFibCalc(
	ctx context.Context,
	req domain.VerifyRequestDTO,
	targetPath string,
	resp domain.VerifyResponseDTO,
	start time.Time,
) domain.VerifyResponseDTO {
	args := []string{"-verify", targetPath, "-machine"}
	if req.ChallengePrimes > 0 {
		args = append(args, "-challenge-primes", strconv.Itoa(req.ChallengePrimes))
	}
	if req.MerkleChunk != "" {
		args = append(args, "-merkle-chunk", req.MerkleChunk)
	}
	if req.MerkleRoot != "" {
		args = append(args, "-merkle-root", req.MerkleRoot)
	}
	if req.RequireEd25519 {
		args = append(args, "-require-ed25519")
	}

	proc := r.execFn(ctx, ProcessSpec{
		Bin:           r.fibCalcNativeBin(),
		Args:          args,
		Mode:          ProcessModeLocal,
		CaptureStdout: true,
	})
	resp.ElapsedMS = elapsedMS(start)

	parseFibCalcVerifyOutput(string(proc.Stdout), &resp)
	if proc.Err == nil && proc.ExitCode == 0 && (resp.Status == domain.ProofVerifiedEndToEnd || resp.Status == domain.ProofCertConsistent) {
		resp.OK = true
		resp.ErrorCode = domain.ErrCodeOK
		return resp
	}
	resp.OK = false
	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	resp.ErrorCode = NormalizeFailureCode(domain.EngineCPU, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeVerifyFailed)
	resp.Error = firstNonEmpty(strings.TrimSpace(proc.Stderr), strings.TrimSpace(string(proc.Stdout)), errString(proc.Err), fmt.Sprintf("fibcalc verify failed (%s)", resp.ErrorCode))
	return resp
}

// parseFibCalcVerifyOutput parses key=value output produced by fibcalc -verify.
func parseFibCalcVerifyOutput(stdout string, resp *domain.VerifyResponseDTO) {
	for line := range strings.SplitSeq(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "notice:") {
			continue
		}
		if prefix, rest, hasColon := strings.Cut(trimmed, ":"); hasColon && !strings.Contains(prefix, "=") && !strings.Contains(prefix, " ") {
			resp.Status = prefix
			trimmed = strings.TrimSpace(rest)
		}
		for tok := range strings.FieldsSeq(trimmed) {
			k, v, ok := strings.Cut(tok, "=")
			if !ok {
				continue
			}
			applyVerifyKV(k, v, resp)
		}
	}
}

func applyVerifyKV(k, v string, resp *domain.VerifyResponseDTO) {
	if applyVerifyNumericKV(k, v, resp) {
		return
	}
	applyVerifyStringKV(k, v, resp)
}

func applyVerifyNumericKV(k, v string, resp *domain.VerifyResponseDTO) bool {
	switch k {
	case "N":
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			resp.N = uint64Ptr(n)
		}
		return true
	case "bitlen":
		if bl, err := strconv.ParseUint(v, 10, 64); err == nil {
			resp.Bitlen = uint64Ptr(bl)
		}
		return true
	case "limbs":
		if l, err := strconv.ParseUint(v, 10, 64); err == nil {
			resp.Limbs = uint64Ptr(l)
		}
		return true
	case "lucas_bitlen":
		if bl, err := strconv.ParseUint(v, 10, 64); err == nil {
			resp.LucasBitlen = uint64Ptr(bl)
		}
		return true
	case "lucas_limbs":
		if l, err := strconv.ParseUint(v, 10, 64); err == nil {
			resp.LucasLimbs = uint64Ptr(l)
		}
		return true
	case "verify_ms":
		if ms, err := strconv.ParseUint(v, 10, 64); err == nil && ms > 0 {
			resp.ElapsedMS = ms
		}
		return true
	default:
		return false
	}
}

func applyVerifyStringKV(k, v string, resp *domain.VerifyResponseDTO) {
	switch k {
	case "sequence":
		resp.Sequence = v
	case "fibc_sha256":
		resp.FIBCSHA256 = v
	case "boundary_sha256":
		resp.BoundarySHA256 = v
	case "sci":
		resp.Sci = v
	case "merkle_root_sha256":
		resp.MerkleRootSHA256 = v
	case "lucc_sha256":
		resp.LUCCSHA256 = v
	case "lucas_boundary_sha256":
		resp.LucasBoundarySHA256 = v
	case "lucas_sci":
		resp.LucasSci = v
	case "lucas_merkle_root_sha256":
		resp.LucasMerkleRootSHA256 = v
	default:
		applyVerifyBoolKV(k, v, resp)
	}
}

func applyVerifyBoolKV(k, v string, resp *domain.VerifyResponseDTO) {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return
	}
	switch k {
	case "lucas_identity_ok":
		resp.LucasIdentityOK = boolPtr(b)
	case "merkle_verified":
		resp.MerkleVerified = boolPtr(b)
	case "ed25519_verified":
		resp.Ed25519Verified = boolPtr(b)
	}
}

// CompareCerts compares two confined certificates using
// `fibcalc -verify <left> -compare-cert <right> -machine` WITHOUT `-q` (CRIT-03).
func (r *Runner) CompareCerts(ctx context.Context, req domain.CompareCertsRequestDTO) domain.CompareCertsResponseDTO {
	start := time.Now()
	resp := domain.CompareCertsResponseDTO{
		Match:     false,
		Status:    "ERROR",
		Diffs:     []domain.CertDiffDTO{},
		ErrorCode: domain.ErrCodeUsage,
	}
	if r.artifacts == nil {
		resp.ErrorCode = domain.ErrCodeRuntimeIO
		resp.Error = "artifact store not configured"
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}
	leftPath, err := r.artifacts.ResolvePath(req.LeftScope, req.LeftID)
	if err != nil {
		resp.ErrorCode = domain.ErrCodeNotFound
		resp.Error = "left artifact: " + err.Error()
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}
	rightPath, err := r.artifacts.ResolvePath(req.RightScope, req.RightID)
	if err != nil {
		resp.ErrorCode = domain.ErrCodeNotFound
		resp.Error = "right artifact: " + err.Error()
		resp.ElapsedMS = elapsedMS(start)
		return resp
	}

	// CRIT-03 invariant: ALWAYS pass -verify <left> -compare-cert <right> -machine WITHOUT -q.
	args := []string{"-verify", leftPath, "-compare-cert", rightPath, "-machine"}
	proc := r.execFn(ctx, ProcessSpec{
		Bin:           r.fibCalcNativeBin(),
		Args:          args,
		Mode:          ProcessModeLocal,
		CaptureStdout: true,
	})

	resp.ElapsedMS = elapsedMS(start)
	resp.RawOutput = strings.TrimSpace(string(proc.Stdout))
	parseCompareReportOutput(resp.RawOutput, &resp)

	if proc.Err == nil && proc.ExitCode == 0 {
		resp.Match = true
		resp.Status = "MATCH"
		resp.ErrorCode = domain.ErrCodeOK
		return resp
	}
	if resp.Status == "MISMATCH" || proc.ExitCode == 3 {
		resp.Match = false
		resp.Status = "MISMATCH"
		resp.ErrorCode = domain.ErrCodeVerifyFailed
		resp.Error = firstNonEmpty(strings.TrimSpace(proc.Stderr), "certificates disagree")
		return resp
	}
	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	resp.ErrorCode = NormalizeFailureCode(domain.EngineCPU, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeRuntimeIO)
	resp.Error = firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcalc compare-cert exited %d", proc.ExitCode))
	return resp
}

func parseCompareReportOutput(raw string, resp *domain.CompareCertsResponseDTO) {
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "CERT_COMPARE:") {
			switch {
			case strings.Contains(trimmed, "MISMATCH"):
				resp.Status = "MISMATCH"
			case strings.Contains(trimmed, "MATCH"):
				resp.Status = "MATCH"
			}
			continue
		}
		if rest, ok := strings.CutPrefix(trimmed, "DIFF "); ok {
			fields := strings.Fields(rest)
			if len(fields) >= 3 {
				left := strings.TrimPrefix(fields[1], "left=")
				right := strings.TrimPrefix(fields[2], "right=")
				resp.Diffs = append(resp.Diffs, domain.CertDiffDTO{
					Field: fields[0],
					Left:  left,
					Right: right,
				})
			}
		}
	}
}
