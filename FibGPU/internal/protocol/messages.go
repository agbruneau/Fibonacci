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
)

const (
	// MaxLineBytes is the hard per-line JSONL size cap including trailing '\n' (PRD 4.2).
	MaxLineBytes = 2048
	// ProtocolVersion is the active JSONL protocol version (v2: binary-only + O(1) sci).
	ProtocolVersion = 2
	// MaxAcceptedROE is the strict upper bound on max_roe for cuda-cufft.
	MaxAcceptedROE = 0.40
)

var (
	// ErrProtocolViolation indicates malformed, oversized, stray, or schema-invalid JSONL (maps to exit 3).
	ErrProtocolViolation = errors.New("protocol violation")
	// ErrUnexpectedWorkerEOF indicates the worker closed stdout cleanly before emitting a JSONL line.
	ErrUnexpectedWorkerEOF = errors.New("unexpected EOF waiting for JSONL line")
	// ErrVerifyMismatch indicates a cryptographic, modular, or self-check mismatch (maps to exit 3).
	ErrVerifyMismatch = errors.New("verification mismatch")
	// ErrWorkerInfra indicates an orchestration or external dependency failure during protocol setup (maps to exit 4).
	ErrWorkerInfra = errors.New("worker infrastructure error")
)

// CommitMessage represents Message 1 emitted by the native worker before reading CHALLENGE.
type CommitMessage struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	Engine          string   `json:"engine"`
	N               uint64   `json:"n"`
	Bitlen          uint64   `json:"bitlen"`
	NumLimbs        uint64   `json:"num_limbs"`
	SHA256          string   `json:"sha256"`
	Sci             string   `json:"sci"`
	ComputeMS       float64  `json:"compute_ms"`
	MaxROE          *float64 `json:"max_roe"`
}

// ListResultMessage represents the bounded JSONL summary emitted by a native worker
// in list/batch mode when stdout is not carrying raw binary frames or sci lines.
type ListResultMessage struct {
	Type            string  `json:"type"`
	ProtocolVersion int     `json:"protocol_version"`
	Engine          string  `json:"engine"`
	Count           uint64  `json:"count"`
	TotalBits       uint64  `json:"total_bits"`
	LastN           uint64  `json:"last_n"`
	LastBitlen      uint64  `json:"last_bitlen"`
	LastSci         string  `json:"last_sci"`
	ComputeMS       float64 `json:"compute_ms"`
}

// ChallengeMessage represents Message 2 sent from the Go orchestrator to the worker.
type ChallengeMessage struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	Primes          []string `json:"primes"`
}

// ProofMessage represents Message 3 returned by the worker after CHALLENGE.
type ProofMessage struct {
	Type            string   `json:"type"`
	ProtocolVersion int      `json:"protocol_version"`
	FnModP          []string `json:"fn_mod_p"`
	Fnm1ModP        []string `json:"fnm1_mod_p"`
	CassiniOK       bool     `json:"cassini_ok"`
	DoublingOK      bool     `json:"doubling_ok"`
	VerifyMS        float64  `json:"verify_ms"`
}

var commitRequiredKeys = []string{
	"type",
	"protocol_version",
	"engine",
	"n",
	"bitlen",
	"num_limbs",
	"sha256",
	"sci",
	"compute_ms",
	"max_roe",
}

var listResultRequiredKeys = []string{
	"type",
	"protocol_version",
	"engine",
	"count",
	"total_bits",
	"last_n",
	"last_bitlen",
	"last_sci",
	"compute_ms",
}

var proofRequiredKeys = []string{
	"type",
	"protocol_version",
	"fn_mod_p",
	"fnm1_mod_p",
	"cassini_ok",
	"doubling_ok",
	"verify_ms",
}

// ReadBoundedJSONLine reads one '\n'-terminated JSONL line up to MaxLineBytes (2048) inclusive,
// regardless of the internal buffer size of r.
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

// DecodeCommit strictly parses and validates a COMMIT JSONL line.
func DecodeCommit(line []byte) (CommitMessage, error) {
	rawMap, err := decodeStrictObjectMap(line, commitRequiredKeys, map[string]bool{"max_roe": true})
	if err != nil {
		return CommitMessage{}, err
	}
	for _, key := range []string{"n", "bitlen", "num_limbs"} {
		if !isStrictNonNegIntRaw(rawMap[key]) {
			return CommitMessage{}, fmt.Errorf("%w: field %q must be an unsigned integer", ErrProtocolViolation, key)
		}
	}

	var msg CommitMessage
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return CommitMessage{}, dErr
	}
	if vErr := validateCommitFields(msg, rawMap["max_roe"]); vErr != nil {
		return CommitMessage{}, vErr
	}
	return msg, nil
}

// DecodeProof strictly parses and validates a PROOF JSONL line.
func DecodeProof(line []byte) (ProofMessage, error) {
	if _, err := decodeStrictObjectMap(line, proofRequiredKeys, nil); err != nil {
		return ProofMessage{}, err
	}

	var msg ProofMessage
	if err := decodeStrictStruct(line, &msg); err != nil {
		return ProofMessage{}, err
	}
	if err := validateProofFields(msg); err != nil {
		return ProofMessage{}, err
	}
	return msg, nil
}

// DecodeListResult strictly parses and validates a LIST_RESULT JSONL line.
func DecodeListResult(line []byte) (ListResultMessage, error) {
	rawMap, err := decodeStrictObjectMap(line, listResultRequiredKeys, nil)
	if err != nil {
		return ListResultMessage{}, err
	}
	for _, key := range []string{"count", "total_bits", "last_n", "last_bitlen"} {
		if !isStrictNonNegIntRaw(rawMap[key]) {
			return ListResultMessage{}, fmt.Errorf("%w: field %q must be an unsigned integer", ErrProtocolViolation, key)
		}
	}
	var msg ListResultMessage
	if dErr := decodeStrictStruct(line, &msg); dErr != nil {
		return ListResultMessage{}, dErr
	}
	if msg.Type != "LIST_RESULT" || msg.ProtocolVersion != ProtocolVersion {
		return ListResultMessage{}, fmt.Errorf("%w: unexpected LIST_RESULT type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if !isValidWorkerEngine(msg.Engine) {
		return ListResultMessage{}, fmt.Errorf("%w: invalid LIST_RESULT engine %q", ErrProtocolViolation, msg.Engine)
	}
	if msg.Count == 0 {
		return ListResultMessage{}, fmt.Errorf("%w: LIST_RESULT count must be > 0", ErrProtocolViolation)
	}
	if !IsValidSciString(msg.LastSci) {
		return ListResultMessage{}, fmt.Errorf("%w: invalid last_sci %q", ErrProtocolViolation, msg.LastSci)
	}
	if math.IsNaN(msg.ComputeMS) || math.IsInf(msg.ComputeMS, 0) || msg.ComputeMS < 0 {
		return ListResultMessage{}, fmt.Errorf("%w: invalid compute_ms", ErrProtocolViolation)
	}
	return msg, nil
}

// EncodeChallenge encodes the 8 prime challenges as a single bounded JSONL line.
func EncodeChallenge(primes [8]uint64) ([]byte, error) {
	strs := make([]string, len(primes))
	for i, p := range primes {
		strs[i] = strconv.FormatUint(p, 10)
	}
	msg := ChallengeMessage{
		Type:            "CHALLENGE",
		ProtocolVersion: ProtocolVersion,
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
		return nil, fmt.Errorf("%w: encoded CHALLENGE exceeds %d bytes", ErrProtocolViolation, MaxLineBytes)
	}
	return out, nil
}

func decodeStrictObjectMap(line []byte, required []string, nullable map[string]bool) (map[string]json.RawMessage, error) {
	if len(line) == 0 || len(line) > MaxLineBytes || line[len(line)-1] != '\n' {
		return nil, fmt.Errorf("%w: invalid JSONL framing", ErrProtocolViolation)
	}
	trimmed := bytes.TrimSuffix(line, []byte{'\n'})
	if len(trimmed) == 0 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, fmt.Errorf("%w: line must be a compact JSON object", ErrProtocolViolation)
	}

	rawMap, err := readUniqueObjectFields(trimmed, len(required))
	if err != nil {
		return nil, err
	}
	if len(rawMap) != len(required) {
		return nil, fmt.Errorf("%w: expected %d fields, got %d", ErrProtocolViolation, len(required), len(rawMap))
	}
	for _, key := range required {
		val, ok := rawMap[key]
		if !ok {
			return nil, fmt.Errorf("%w: missing required field %q", ErrProtocolViolation, key)
		}
		if !nullable[key] && bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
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
			return nil, fmt.Errorf("%w: invalid JSON value for %q (%v)", ErrProtocolViolation, key, vErr)
		}
		rawMap[key] = rawVal
	}
	endTok, endErr := dec.Token()
	if endErr != nil || endTok != json.Delim('}') {
		return nil, fmt.Errorf("%w: unterminated JSON object", ErrProtocolViolation)
	}
	if _, trailingErr := dec.Token(); !errors.Is(trailingErr, io.EOF) {
		return nil, fmt.Errorf("%w: trailing non-JSON data on line", ErrProtocolViolation)
	}
	return rawMap, nil
}

func decodeStrictStruct(line []byte, dst any) error {
	trimmed := bytes.TrimSuffix(line, []byte{'\n'})
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: schema decode error: %w", ErrProtocolViolation, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: trailing bytes after JSON object", ErrProtocolViolation)
	}
	return nil
}

func validateCommitFields(msg CommitMessage, rawMaxROE json.RawMessage) error {
	if msg.Type != "COMMIT" || msg.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("%w: unexpected COMMIT type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if !isValidWorkerEngine(msg.Engine) {
		return fmt.Errorf("%w: invalid COMMIT engine %q", ErrProtocolViolation, msg.Engine)
	}
	if !isLowerHex64(msg.SHA256) {
		return fmt.Errorf("%w: sha256 must be 64 lowercase hex characters", ErrProtocolViolation)
	}
	if !IsValidSciString(msg.Sci) {
		return fmt.Errorf("%w: invalid sci %q", ErrProtocolViolation, msg.Sci)
	}
	if math.IsNaN(msg.ComputeMS) || math.IsInf(msg.ComputeMS, 0) || msg.ComputeMS < 0 {
		return fmt.Errorf("%w: invalid compute_ms", ErrProtocolViolation)
	}
	return validateCommitMaxROE(msg.Engine, msg.MaxROE, rawMaxROE)
}

// IsValidSciString checks canonical O(1) exponential syntax: "0" or <1-9>[.<1..33 digits>]e+<>=2 digits>.
func IsValidSciString(s string) bool {
	if s == "0" {
		return true
	}
	eIdx := strings.Index(s, "e+")
	if eIdx < 1 {
		return false
	}
	mant := s[:eIdx]
	exp := s[eIdx+2:]
	if len(exp) < 2 || !isDigitsOnly(exp) {
		return false
	}
	if mant[0] < '1' || mant[0] > '9' {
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

func validateCommitMaxROE(engine string, maxROE *float64, raw json.RawMessage) error {
	isNull := bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
	if engine == "cuda-cufft" {
		if isNull || maxROE == nil {
			return fmt.Errorf("%w: cuda-cufft COMMIT requires numeric max_roe", ErrProtocolViolation)
		}
		if math.IsNaN(*maxROE) || math.IsInf(*maxROE, 0) || *maxROE < 0 || *maxROE >= MaxAcceptedROE {
			return fmt.Errorf("%w: cuda-cufft max_roe %v violates [0, %.2f)", ErrVerifyMismatch, *maxROE, MaxAcceptedROE)
		}
		return nil
	}
	if !isNull || maxROE != nil {
		return fmt.Errorf("%w: %s COMMIT requires max_roe=null", ErrProtocolViolation, engine)
	}
	return nil
}

func validateProofFields(msg ProofMessage) error {
	if msg.Type != "PROOF" || msg.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("%w: unexpected PROOF type/version (%q, %d)", ErrProtocolViolation, msg.Type, msg.ProtocolVersion)
	}
	if len(msg.FnModP) != 8 || len(msg.Fnm1ModP) != 8 {
		return fmt.Errorf("%w: PROOF expects 8 residues per array", ErrProtocolViolation)
	}
	for i := 0; i < 8; i++ {
		if _, err := ParseStrictUint64String(msg.FnModP[i]); err != nil {
			return fmt.Errorf("%w: fn_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
		if _, err := ParseStrictUint64String(msg.Fnm1ModP[i]); err != nil {
			return fmt.Errorf("%w: fnm1_mod_p[%d]: %w", ErrProtocolViolation, i, err)
		}
	}
	if math.IsNaN(msg.VerifyMS) || math.IsInf(msg.VerifyMS, 0) || msg.VerifyMS < 0 {
		return fmt.Errorf("%w: invalid verify_ms", ErrProtocolViolation)
	}
	return nil
}

// ParseStrictUint64String parses ^[0-9]+$ into uint64.
func ParseStrictUint64String(s string) (uint64, error) {
	if !isDigitsOnly(s) {
		return 0, errors.New("expected non-empty ASCII digits")
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, err
	}
	return v, nil
}

func isValidWorkerEngine(engine string) bool {
	switch engine {
	case "cpu-flint", "cuda-cufft", "cuda-ntt":
		return true
	default:
		return false
	}
}

func isStrictNonNegIntRaw(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return isDigitsOnly(s)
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

func isLowerHex64(s string) bool {
	if len(s) != 64 {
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
