package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
)

const (
	// MaxLineBytes is the strict per-line JSONL cap including trailing LF (protocol_version=3).
	MaxLineBytes = 2048
	// Version is the active IPC JSONL version (`protocol_version = 3`).
	Version = 3
	// ProtocolVersion mirrors Version for protocol_version=3 compatibility.
	ProtocolVersion = Version

	// Canonical worker session modes carried in INIT.
	ModeCalc    = "calc"
	ModeDagList = "dag-list"
	ModeRange   = "range"
	ModeStride  = "stride"
	ModeStream  = "stream"
)

// Sentinel errors returned by IPC v3 decoding and verification.
var (
	ErrProtocolViolation   = errors.New("protocol violation")
	ErrUnexpectedWorkerEOF = errors.New("unexpected EOF waiting for JSONL line")
	ErrVerifyMismatch      = errors.New("verification mismatch")
	ErrWorkerInfra         = errors.New("worker infrastructure error")
)

// InitMsg represents message 1 emitted by the worker on stdout or --ipc-out.
type InitMsg struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	Engine          string   `json:"engine"`
	Mode            string   `json:"mode"`
	ItemCount       int      `json:"item_count,omitempty"`
	PlanSHA256      string   `json:"plan_sha256,omitempty"`
	Targets         []uint64 `json:"targets,omitempty"`
	Start           *uint64  `json:"start,omitempty"`
	End             *uint64  `json:"end,omitempty"`
	Step            *uint64  `json:"step,omitempty"`
}

// CommitItemMsg commits a computed milestone before receiving challenge primes.
type CommitItemMsg struct {
	Type            string  `json:"type"`
	ProtocolVersion int     `json:"protocol_version"`
	ItemIndex       int     `json:"item_index"`
	N               uint64  `json:"n"`
	Bitlen          uint64  `json:"bitlen"`
	NumLimbs        uint64  `json:"num_limbs"`
	StepOp          string  `json:"step_op"`
	SHA256          string  `json:"sha256"`
	Sci             string  `json:"sci"`
	ComputeMS       float64 `json:"compute_ms"`
}

// ChallengeItemMsg delivers 8 freshly drawn challenge primes to the worker.
type ChallengeItemMsg struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	ItemIndex       int      `json:"item_index"`
	Primes          []string `json:"primes"`
}

// ProofItemMsg returns 16 modular residues and worker self-check flags for a milestone.
type ProofItemMsg struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	ItemIndex       int      `json:"item_index"`
	FnModP          []string `json:"fn_mod_p"`
	Fnm1ModP        []string `json:"fnm1_mod_p"`
	CassiniOK       bool     `json:"cassini_ok"`
	StepCheckOK     bool     `json:"step_check_ok"`
	TailZeroOK      bool     `json:"tail_zero_ok"`
	VerifyMS        float64  `json:"verify_ms"`
}

// DigestSummary carries the 3-hash parallel digest inside DONE.
type DigestSummary struct {
	Xor64           string `json:"xor64"`
	Sum64           string `json:"sum64"`
	IndexedMixXor64 string `json:"indexed_mix_xor64"`
}

// DoneMsg closes an IPC v3 session across calc, list, range, stride, and stream modes.
type DoneMsg struct {
	Type               string         `json:"type"`
	ProtocolVersion    int            `json:"protocol_version"`
	ItemsVerified      int            `json:"items_verified,omitempty"`
	TotalComputeMS     float64        `json:"total_compute_ms"`
	TotalVerifyMS      float64        `json:"total_verify_ms,omitempty"`
	Count              *uint64        `json:"count,omitempty"`
	SeedMS             *float64       `json:"seed_ms,omitempty"`
	StepMS             *float64       `json:"step_ms,omitempty"`
	LastBitlen         *uint64        `json:"last_bitlen,omitempty"`
	LastSci            string         `json:"last_sci,omitempty"`
	TotalBits          *uint64        `json:"total_bits,omitempty"`
	Digest             *DigestSummary `json:"digest,omitempty"`
	FallbackBF512Count *uint64        `json:"fallback_bf512_count,omitempty"`
	SHA256File         string         `json:"sha256_file,omitempty"`
}

var (
	initAllowedKeys = map[string]bool{
		"type": true, "protocol_version": true, "engine": true, "mode": true,
		"item_count": true, "plan_sha256": true, "targets": true,
		"start": true, "end": true, "step": true,
	}
	commitRequiredKeys = []string{
		"type", "protocol_version", "item_index", "n", "bitlen",
		"num_limbs", "step_op", "sha256", "sci", "compute_ms",
	}
	proofRequiredKeys = []string{
		"type", "protocol_version", "item_index", "fn_mod_p", "fnm1_mod_p",
		"cassini_ok", "step_check_ok", "tail_zero_ok", "verify_ms",
	}
	doneAllowedKeys = map[string]bool{
		"type": true, "protocol_version": true, "items_verified": true,
		"total_compute_ms": true, "total_verify_ms": true, "count": true,
		"seed_ms": true, "step_ms": true, "last_bitlen": true, "last_sci": true,
		"total_bits": true, "digest": true, "fallback_bf512_count": true, "sha256_file": true,
	}
)

// ReadBoundedJSONLine reads one LF-terminated JSONL line strictly capped at MaxLineBytes (2048).
func ReadBoundedJSONLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(out)+len(chunk) > MaxLineBytes {
			return nil, fmt.Errorf("%w: JSONL line exceeds %d bytes", ErrProtocolViolation, MaxLineBytes)
		}
		if err == nil {
			if len(out) == 0 {
				cp := make([]byte, len(chunk))
				copy(cp, chunk)
				return cp, nil
			}
			return append(out, chunk...), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			out = append(out, chunk...)
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(out) == 0 && len(chunk) == 0 {
				return nil, fmt.Errorf("%w", ErrUnexpectedWorkerEOF)
			}
			return nil, fmt.Errorf("%w: JSONL line missing trailing newline", ErrProtocolViolation)
		}
		return nil, fmt.Errorf("%w: read JSONL line: %w", ErrWorkerInfra, err)
	}
}

// DecodeInit strictly decodes and validates an INIT line.
func DecodeInit(line []byte) (InitMsg, error) {
	rawMap, err := decodeAllowedObjectMap(line, []string{"type", "protocol_version", "engine", "mode"}, initAllowedKeys)
	if err != nil {
		return InitMsg{}, err
	}
	for _, key := range []string{"item_count", "start", "end", "step"} {
		if raw, ok := rawMap[key]; ok && !isStrictNonNegIntRaw(raw) {
			return InitMsg{}, fmt.Errorf("%w: field %q must be an unsigned integer", ErrProtocolViolation, key)
		}
	}
	var msg InitMsg
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return InitMsg{}, dErr
	}
	if vErr := validateInitFields(msg, rawMap); vErr != nil {
		return InitMsg{}, vErr
	}
	return msg, nil
}

func validateInitFields(msg InitMsg, rawMap map[string]json.RawMessage) error {
	if msg.Type != "INIT" || msg.ProtocolVersion != Version {
		return fmt.Errorf("%w: invalid INIT type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if !isValidWorkerEngine(msg.Engine) {
		return fmt.Errorf("%w: invalid worker engine %q", ErrProtocolViolation, msg.Engine)
	}
	_, hasTargets := rawMap["targets"]
	if (msg.PlanSHA256 != "" || msg.ItemCount > 16) && hasTargets {
		return fmt.Errorf("%w: INIT must omit targets when plan_sha256 is set or item_count > 16", ErrProtocolViolation)
	}
	if msg.PlanSHA256 != "" && !IsLowerHex64(msg.PlanSHA256) {
		return fmt.Errorf("%w: invalid plan_sha256", ErrProtocolViolation)
	}
	switch msg.Mode {
	case ModeCalc, ModeDagList:
		if msg.ItemCount < 1 {
			return fmt.Errorf("%w: INIT %s requires item_count >= 1", ErrProtocolViolation, msg.Mode)
		}
		return nil
	case ModeRange, ModeStride, ModeStream:
		return validateInitStreamBounds(msg)
	default:
		return fmt.Errorf("%w: unknown INIT mode %q", ErrProtocolViolation, msg.Mode)
	}
}

func validateInitStreamBounds(msg InitMsg) error {
	if msg.Start == nil || msg.End == nil || *msg.Start > *msg.End {
		return fmt.Errorf("%w: INIT %s requires valid start <= end", ErrProtocolViolation, msg.Mode)
	}
	if msg.Mode == ModeStride && (msg.Step == nil || *msg.Step == 0) {
		return fmt.Errorf("%w: INIT stride requires step >= 1", ErrProtocolViolation)
	}
	return nil
}

// DecodeCommitItem strictly decodes and validates a COMMIT_ITEM line.
func DecodeCommitItem(line []byte) (CommitItemMsg, error) {
	rawMap, err := decodeExactObjectMap(line, commitRequiredKeys)
	if err != nil {
		return CommitItemMsg{}, err
	}
	for _, key := range []string{"item_index", "n", "bitlen", "num_limbs"} {
		if !isStrictNonNegIntRaw(rawMap[key]) {
			return CommitItemMsg{}, fmt.Errorf("%w: field %q must be an unsigned integer", ErrProtocolViolation, key)
		}
	}
	var msg CommitItemMsg
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return CommitItemMsg{}, dErr
	}
	if vErr := validateCommitFields(msg); vErr != nil {
		return CommitItemMsg{}, vErr
	}
	return msg, nil
}

func validateCommitFields(msg CommitItemMsg) error {
	if msg.Type != "COMMIT_ITEM" || msg.ProtocolVersion != Version {
		return fmt.Errorf("%w: invalid COMMIT_ITEM type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if msg.ItemIndex < 0 {
		return fmt.Errorf("%w: negative item_index", ErrProtocolViolation)
	}
	if strings.TrimSpace(msg.StepOp) == "" {
		return fmt.Errorf("%w: empty step_op", ErrProtocolViolation)
	}
	if !IsLowerHex64(msg.SHA256) {
		return fmt.Errorf("%w: invalid sha256", ErrProtocolViolation)
	}
	if !IsValidSciString(msg.Sci) {
		return fmt.Errorf("%w: invalid sci %q", ErrProtocolViolation, msg.Sci)
	}
	if isInvalidDurationMS(msg.ComputeMS) {
		return fmt.Errorf("%w: invalid compute_ms", ErrProtocolViolation)
	}
	return nil
}

// EncodeChallengeItem encodes 8 challenge primes as a bounded CHALLENGE_ITEM JSONL line.
func EncodeChallengeItem(itemIndex int, primes [oracle.ChallengePrimeCount]uint64) ([]byte, error) {
	strs := make([]string, len(primes))
	for i, p := range primes {
		strs[i] = strconv.FormatUint(p, 10)
	}
	msg := ChallengeItemMsg{
		Type:            "CHALLENGE_ITEM",
		ProtocolVersion: Version,
		ItemIndex:       itemIndex,
		Primes:          strs,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(msg); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > MaxLineBytes {
		return nil, fmt.Errorf("%w: encoded CHALLENGE_ITEM exceeds %d bytes", ErrProtocolViolation, MaxLineBytes)
	}
	return out, nil
}

// DecodeProofItem strictly decodes and validates a PROOF_ITEM line.
func DecodeProofItem(line []byte) (ProofItemMsg, error) {
	rawMap, err := decodeExactObjectMap(line, proofRequiredKeys)
	if err != nil {
		return ProofItemMsg{}, err
	}
	if !isStrictNonNegIntRaw(rawMap["item_index"]) {
		return ProofItemMsg{}, fmt.Errorf("%w: item_index must be an unsigned integer", ErrProtocolViolation)
	}
	var msg ProofItemMsg
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return ProofItemMsg{}, dErr
	}
	if vErr := validateProofFields(msg); vErr != nil {
		return ProofItemMsg{}, vErr
	}
	return msg, nil
}

func validateProofFields(msg ProofItemMsg) error {
	if msg.Type != "PROOF_ITEM" || msg.ProtocolVersion != Version {
		return fmt.Errorf("%w: invalid PROOF_ITEM type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if len(msg.FnModP) != oracle.ChallengePrimeCount || len(msg.Fnm1ModP) != oracle.ChallengePrimeCount {
		return fmt.Errorf("%w: PROOF_ITEM expects %d residues per array", ErrProtocolViolation, oracle.ChallengePrimeCount)
	}
	for i := 0; i < oracle.ChallengePrimeCount; i++ {
		if _, err := ParseStrictUint64String(msg.FnModP[i]); err != nil {
			return fmt.Errorf("%w: fn_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		if _, err := ParseStrictUint64String(msg.Fnm1ModP[i]); err != nil {
			return fmt.Errorf("%w: fnm1_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
	}
	if isInvalidDurationMS(msg.VerifyMS) {
		return fmt.Errorf("%w: invalid verify_ms", ErrProtocolViolation)
	}
	return nil
}

// DecodeDone strictly decodes and validates a DONE line.
func DecodeDone(line []byte) (DoneMsg, error) {
	rawMap, err := decodeAllowedObjectMap(line, []string{"type", "protocol_version", "total_compute_ms"}, doneAllowedKeys)
	if err != nil {
		return DoneMsg{}, err
	}
	for _, key := range []string{"items_verified", "count", "last_bitlen", "total_bits", "fallback_bf512_count"} {
		if raw, ok := rawMap[key]; ok && !isStrictNonNegIntRaw(raw) {
			return DoneMsg{}, fmt.Errorf("%w: field %q must be an unsigned integer", ErrProtocolViolation, key)
		}
	}
	var msg DoneMsg
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return DoneMsg{}, dErr
	}
	if vErr := validateDoneFields(msg); vErr != nil {
		return DoneMsg{}, vErr
	}
	return msg, nil
}

func validateDoneFields(msg DoneMsg) error {
	if msg.Type != "DONE" || msg.ProtocolVersion != Version {
		return fmt.Errorf("%w: invalid DONE type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if err := validateDoneTimings(msg); err != nil {
		return err
	}
	if msg.LastSci != "" && !IsValidSciString(msg.LastSci) {
		return fmt.Errorf("%w: invalid last_sci %q", ErrProtocolViolation, msg.LastSci)
	}
	if msg.SHA256File != "" && !IsLowerHex64(msg.SHA256File) {
		return fmt.Errorf("%w: invalid sha256_file", ErrProtocolViolation)
	}
	if msg.Digest != nil && (!IsLowerHex16(msg.Digest.Xor64) || !IsLowerHex16(msg.Digest.Sum64) || !IsLowerHex16(msg.Digest.IndexedMixXor64)) {
		return fmt.Errorf("%w: invalid digest hex fields", ErrProtocolViolation)
	}
	return nil
}

func validateDoneTimings(msg DoneMsg) error {
	if isInvalidDurationMS(msg.TotalComputeMS) || isInvalidDurationMS(msg.TotalVerifyMS) {
		return fmt.Errorf("%w: invalid DONE duration", ErrProtocolViolation)
	}
	if msg.SeedMS != nil && isInvalidDurationMS(*msg.SeedMS) {
		return fmt.Errorf("%w: invalid seed_ms", ErrProtocolViolation)
	}
	if msg.StepMS != nil && isInvalidDurationMS(*msg.StepMS) {
		return fmt.Errorf("%w: invalid step_ms", ErrProtocolViolation)
	}
	return nil
}

func decodeExactObjectMap(line []byte, required []string) (map[string]json.RawMessage, error) {
	allowed := make(map[string]bool, len(required))
	for _, k := range required {
		allowed[k] = true
	}
	rawMap, err := decodeAllowedObjectMap(line, required, allowed)
	if err != nil {
		return nil, err
	}
	if len(rawMap) != len(required) {
		return nil, fmt.Errorf("%w: expected %d fields, got %d", ErrProtocolViolation, len(required), len(rawMap))
	}
	return rawMap, nil
}

func decodeAllowedObjectMap(line []byte, required []string, allowed map[string]bool) (map[string]json.RawMessage, error) {
	if len(line) == 0 || len(line) > MaxLineBytes || line[len(line)-1] != '\n' {
		return nil, fmt.Errorf("%w: invalid JSONL framing", ErrProtocolViolation)
	}
	trimmed := bytes.TrimSuffix(line, []byte{'\n'})
	if len(trimmed) == 0 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, fmt.Errorf("%w: line must be a compact JSON object", ErrProtocolViolation)
	}
	rawMap, err := readUniqueObjectFields(trimmed, len(allowed))
	if err != nil {
		return nil, err
	}
	for k := range rawMap {
		if !allowed[k] {
			return nil, fmt.Errorf("%w: unexpected field %q", ErrProtocolViolation, k)
		}
	}
	for _, key := range required {
		val, ok := rawMap[key]
		if !ok {
			return nil, fmt.Errorf("%w: missing required field %q", ErrProtocolViolation, key)
		}
		if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			return nil, fmt.Errorf("%w: field %q must not be null", ErrProtocolViolation, key)
		}
	}
	return rawMap, nil
}

func readUniqueObjectFields(trimmed []byte, capHint int) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: invalid JSON object (%v)", ErrProtocolViolation, err)
	}
	rawMap := make(map[string]json.RawMessage, capHint)
	for dec.More() {
		kTok, kErr := dec.Token()
		key, ok := kTok.(string)
		if kErr != nil || !ok {
			return nil, fmt.Errorf("%w: invalid JSON object key", ErrProtocolViolation)
		}
		if _, dup := rawMap[key]; dup {
			return nil, fmt.Errorf("%w: duplicate JSON key %q", ErrProtocolViolation, key)
		}
		var rawVal json.RawMessage
		if vErr := dec.Decode(&rawVal); vErr != nil {
			return nil, fmt.Errorf("%w: invalid value for %q (%v)", ErrProtocolViolation, key, vErr)
		}
		rawMap[key] = rawVal
	}
	endTok, endErr := dec.Token()
	if endErr != nil || endTok != json.Delim('}') {
		return nil, fmt.Errorf("%w: unterminated JSON object", ErrProtocolViolation)
	}
	if _, trailErr := dec.Token(); !errors.Is(trailErr, io.EOF) {
		return nil, fmt.Errorf("%w: trailing non-JSON data on line", ErrProtocolViolation)
	}
	return rawMap, nil
}

func decodeStrictStruct(line []byte, dst any) error {
	trimmed := bytes.TrimSuffix(line, []byte{'\n'})
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: decode JSONL: %w", ErrProtocolViolation, err)
	}
	return nil
}

// ParseStrictUint64String parses ^[0-9]+$ into uint64.
func ParseStrictUint64String(s string) (uint64, error) {
	if !isDigitsOnly(s) {
		return 0, errors.New("expected non-empty ASCII digits")
	}
	return strconv.ParseUint(s, 10, 64)
}

// IsValidSciString checks canonical scientific strings produced by O(1) workers.
func IsValidSciString(s string) bool {
	if s == "0" {
		return true
	}
	mant, exp, ok := strings.Cut(s, "e+")
	if !ok || len(exp) < 2 || !isDigitsOnly(exp) {
		return false
	}
	if mant == "" || mant[0] < '1' || mant[0] > '9' {
		return false
	}
	if len(mant) == 1 {
		return true
	}
	if mant[1] != '.' || len(mant) < 3 || len(mant) > 35 {
		return false
	}
	return isDigitsOnly(mant[2:])
}

// IsLowerHex64 reports whether s is a 64-character lowercase hexadecimal digest.
func IsLowerHex64(s string) bool {
	return isLowerHexN(s, 64)
}

// IsLowerHex16 reports whether s is a 16-character lowercase hexadecimal digest.
func IsLowerHex16(s string) bool {
	return isLowerHexN(s, 16)
}

func isLowerHexN(s string, want int) bool {
	if len(s) != want {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		isDigit := b >= '0' && b <= '9'
		isHex := b >= 'a' && b <= 'f'
		if !isDigit && !isHex {
			return false
		}
	}
	return true
}

func isValidWorkerEngine(engine string) bool {
	switch engine {
	case "cuda-3p64", "cuda-stream", "cuda-hbm", "cuda-range-hbm", "cpu-c2", "cpu-l1tiled", "cpu-stride", "cpu-stream":
		return true
	default:
		return false
	}
}

func isStrictNonNegIntRaw(raw json.RawMessage) bool {
	return isDigitsOnly(strings.TrimSpace(string(raw)))
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isInvalidDurationMS(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || v < 0
}
