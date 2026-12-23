package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"strings"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/sysinfo"
)

const (
	// CheckpointVersionV1 is the normative schema version for fibtitan-ckpt-v1 manifests.
	CheckpointVersionV1 = "fibtitan-ckpt-v1"
	// CheckpointManifestDomain is the SHA-256 transcript domain tag for checkpoint.json.
	CheckpointManifestDomain = "FIBTITAN-CKPT-V1"
	// CheckpointSigDomain is the distinct Ed25519 domain tag for checkpoint signatures (SEC-CERT-03).
	CheckpointSigDomain = "FIBTITAN-CKPT-SIG-V1"
	// MaxCheckpointJSONBytes is the strict upper bound on checkpoint.json file size.
	MaxCheckpointJSONBytes = 8192
)

// CheckpointManifest mirrors the on-disk fibtitan-ckpt-v1 JSON format shared with C++20/CUDA workers.
type CheckpointManifest struct {
	CheckpointVersion string `json:"checkpoint_version"`
	TargetN           uint64 `json:"target_n"`
	StepM             uint64 `json:"step_m"`
	BitIndex          uint64 `json:"bit_index"`
	StateRepr         string `json:"state_repr"`
	StateASHA256      string `json:"state_a_sha256"`
	StateBSHA256      string `json:"state_b_sha256"`
	ParentCassiniOK   bool   `json:"parent_cassini_ok"`
	StateAModM1       uint64 `json:"state_a_mod_m1"`
	StateAModM2       uint64 `json:"state_a_mod_m2"`
	StateBModM1       uint64 `json:"state_b_mod_m1"`
	StateBModM2       uint64 `json:"state_b_mod_m2"`
	ManifestSHA256    string `json:"manifest_sha256"`
	Ed25519Pubkey     string `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig        string `json:"ed25519_sig,omitempty"`
}

// ComputeCheckpointManifestSHA256 computes the normative FIBTITAN-CKPT-V1 digest
// aligned byte-for-byte with engines/common/checkpoint.hpp.
func ComputeCheckpointManifestSHA256(m *CheckpointManifest) string {
	h := sha256.New()
	_, _ = h.Write([]byte(CheckpointManifestDomain))
	writeCkptLE64(h, m.TargetN)
	writeCkptLE64(h, m.StepM)
	writeCkptLE64(h, m.BitIndex)
	writeCkptStr(h, m.StateRepr)
	writeCkptStr(h, m.StateASHA256)
	writeCkptStr(h, m.StateBSHA256)
	var okByte [1]byte
	if m.ParentCassiniOK {
		okByte[0] = 1
	}
	_, _ = h.Write(okByte[:])
	writeCkptLE64(h, m.StateAModM1)
	writeCkptLE64(h, m.StateAModM2)
	writeCkptLE64(h, m.StateBModM1)
	writeCkptLE64(h, m.StateBModM2)
	return hex.EncodeToString(h.Sum(nil))
}

func writeCkptLE64(h hash.Hash, v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	_, _ = h.Write(b[:])
}

func writeCkptStr(h hash.Hash, s string) {
	writeCkptLE64(h, uint64(len(s)))
	_, _ = h.Write([]byte(s))
}

// SignCheckpointManifestEd25519 signs a checkpoint manifest under the distinct FIBTITAN-CKPT-SIG-V1 domain.
func SignCheckpointManifestEd25519(m *CheckpointManifest, priv ed25519.PrivateKey) error {
	if m == nil {
		return fmt.Errorf("%w: nil checkpoint manifest", errVerifyIntegrity)
	}
	if len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("%w: invalid Ed25519 private key length %d", oracle.ErrInvalidEd25519Key, len(priv))
	}
	wantDigest := ComputeCheckpointManifestSHA256(m)
	if m.ManifestSHA256 == "" {
		m.ManifestSHA256 = wantDigest
	} else if subtle.ConstantTimeCompare([]byte(m.ManifestSHA256), []byte(wantDigest)) != 1 {
		return fmt.Errorf("%w: checkpoint manifest_sha256 mismatch before signing", errVerifyIntegrity)
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: failed deriving Ed25519 public key", oracle.ErrInvalidEd25519Key)
	}
	digestRaw, err := hex.DecodeString(m.ManifestSHA256)
	if err != nil || len(digestRaw) != sha256.Size {
		return fmt.Errorf("%w: invalid manifest_sha256 hex", errVerifyIntegrity)
	}
	msg := buildCheckpointSigMessage(pub, digestRaw)
	sig := ed25519.Sign(priv, msg)
	m.Ed25519Pubkey = hex.EncodeToString(pub)
	m.Ed25519Sig = hex.EncodeToString(sig)
	return nil
}

func buildCheckpointSigMessage(pub, manifestSHA256 []byte) []byte {
	msg := make([]byte, 0, len(CheckpointSigDomain)+len(pub)+len(manifestSHA256))
	msg = append(msg, CheckpointSigDomain...)
	msg = append(msg, pub...)
	msg = append(msg, manifestSHA256...)
	return msg
}

// SignCheckpointFileIfPresent atomically signs an existing checkpoint.json in dir with priv.
func SignCheckpointFileIfPresent(dir string, priv ed25519.PrivateKey) error {
	if strings.TrimSpace(dir) == "" || len(priv) == 0 {
		return nil
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if dErr := ensureRegularNoSymlinkDir(absDir); dErr != nil {
		if errors.Is(dErr, os.ErrNotExist) {
			return nil
		}
		return dErr
	}
	ckptFile := filepath.Join(absDir, "checkpoint.json")
	info, lErr := os.Lstat(ckptFile)
	if lErr != nil {
		if errors.Is(lErr, os.ErrNotExist) {
			return nil
		}
		return lErr
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: checkpoint.json is not a regular file", errVerifyIntegrity)
	}

	root, err := os.OpenRoot(absDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	m, err := readCheckpointManifestFromRoot(root)
	if err != nil {
		return err
	}
	if sErr := SignCheckpointManifestEd25519(m, priv); sErr != nil {
		return sErr
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeBytesAtomically(ckptFile, data)
}

// ValidateResumeCheckpointDir performs fail-closed O(1) RAM validation of a fibtitan-ckpt-v1
// directory before launching a native worker (T2.7, CKP-BE-03, SEC-CERT-03).
func ValidateResumeCheckpointDir(dir string, expectedTargetN uint64, verifyPubkeyPath string, requireEd25519 bool) (*CheckpointManifest, error) {
	if unsafe, reason := sysinfo.IsUnsafeSpillPath(dir, ""); unsafe {
		return nil, fmt.Errorf("%w: %s", sysinfo.ErrSpillFilesystemRejected, reason)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve resume dir: %w", errVerifyIntegrity, err)
	}
	if dErr := ensureRegularNoSymlinkDir(absDir); dErr != nil {
		return nil, fmt.Errorf("%w: resume directory invalid: %w", errVerifyIntegrity, dErr)
	}
	for _, name := range []string{"checkpoint.json", "state_a.fibc", "state_b.fibc"} {
		fi, lErr := os.Lstat(filepath.Join(absDir, name))
		if lErr != nil {
			return nil, fmt.Errorf("%w: checkpoint file %s inaccessible: %w", errVerifyIntegrity, name, lErr)
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: checkpoint file %s is a symlink or non-regular file (O_NOFOLLOW)", errVerifyIntegrity, name)
		}
	}

	root, err := os.OpenRoot(absDir)
	if err != nil {
		return nil, fmt.Errorf("%w: open resume dir root: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = root.Close() }()

	m, err := readCheckpointManifestFromRoot(root)
	if err != nil {
		return nil, err
	}
	if vErr := validateCheckpointManifestFields(m, expectedTargetN); vErr != nil {
		return nil, vErr
	}
	if sErr := verifyCheckpointEd25519(m, verifyPubkeyPath, requireEd25519); sErr != nil {
		return nil, sErr
	}
	if wErr := verifyCheckpointWitnessesAndCassini(m); wErr != nil {
		return nil, wErr
	}
	if aErr := verifyCheckpointStateFrame(root, "state_a.fibc", m.StepM, m.StateASHA256, m.StateAModM1, m.StateAModM2); aErr != nil {
		return nil, aErr
	}
	if bErr := verifyCheckpointStateFrame(root, "state_b.fibc", m.StepM+1, m.StateBSHA256, m.StateBModM1, m.StateBModM2); bErr != nil {
		return nil, bErr
	}
	return m, nil
}

func ensureRegularNoSymlinkDir(absDir string) error {
	info, err := os.Lstat(absDir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: checkpoint directory is a symlink (O_NOFOLLOW)", errVerifyIntegrity)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: checkpoint path is not a directory", errVerifyIntegrity)
	}
	return nil
}

func readCheckpointManifestFromRoot(root *os.Root) (*CheckpointManifest, error) {
	f, err := root.Open("checkpoint.json")
	if err != nil {
		return nil, fmt.Errorf("%w: open checkpoint.json: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, MaxCheckpointJSONBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read checkpoint.json: %w", errVerifyIntegrity, err)
	}
	if len(raw) == 0 || len(raw) > MaxCheckpointJSONBytes {
		return nil, fmt.Errorf("%w: checkpoint.json size %d out of bounds", errVerifyIntegrity, len(raw))
	}

	var m CheckpointManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dErr := dec.Decode(&m); dErr != nil {
		return nil, fmt.Errorf("%w: decode checkpoint.json: %w", errVerifyIntegrity, dErr)
	}
	return &m, nil
}

func validateCheckpointManifestFields(m *CheckpointManifest, expectedTargetN uint64) error {
	if m.CheckpointVersion != CheckpointVersionV1 {
		return fmt.Errorf("%w: unsupported checkpoint_version %q", errVerifyIntegrity, m.CheckpointVersion)
	}
	if m.TargetN != expectedTargetN {
		return fmt.Errorf("%w: checkpoint target_n %d != requested %d", errVerifyIntegrity, m.TargetN, expectedTargetN)
	}
	if m.BitIndex == 0 || m.BitIndex >= 64 || m.StepM == 0 || m.StepM != (expectedTargetN>>m.BitIndex) {
		return fmt.Errorf("%w: checkpoint step_m %d inconsistent with target_n %d >> %d", errVerifyIntegrity, m.StepM, expectedTargetN, m.BitIndex)
	}
	switch m.StateRepr {
	case "pair_F_Fp1":
		// Supported resume representation.
	case "pair_F_Fm1", "pair_F_L":
		return fmt.Errorf("%w: checkpoint state_repr %q requires pair_F_Fp1 for resume", errVerifyIntegrity, m.StateRepr)
	default:
		return fmt.Errorf("%w: unsupported checkpoint state_repr %q", errVerifyIntegrity, m.StateRepr)
	}
	if !m.ParentCassiniOK {
		return fmt.Errorf("%w: checkpoint parent_cassini_ok is false", errVerifyIntegrity)
	}
	if !isLowerHex64(m.StateASHA256) || !isLowerHex64(m.StateBSHA256) || !isLowerHex64(m.ManifestSHA256) {
		return fmt.Errorf("%w: checkpoint contains malformed SHA-256 hex digest", errVerifyIntegrity)
	}
	wantDigest := ComputeCheckpointManifestSHA256(m)
	if subtle.ConstantTimeCompare([]byte(m.ManifestSHA256), []byte(wantDigest)) != 1 {
		return fmt.Errorf("%w: checkpoint manifest_sha256 mismatch", errVerifyIntegrity)
	}
	return nil
}

func verifyCheckpointEd25519(m *CheckpointManifest, verifyPubkeyPath string, requireEd25519 bool) error {
	hasPub := m.Ed25519Pubkey != ""
	hasSig := m.Ed25519Sig != ""
	if hasPub != hasSig {
		return fmt.Errorf("%w: partial checkpoint Ed25519 pubkey/sig pair", errVerifyIntegrity)
	}

	var expectedPub ed25519.PublicKey
	if strings.TrimSpace(verifyPubkeyPath) != "" {
		var kErr error
		expectedPub, kErr = oracle.LoadEd25519PublicKeyFile(verifyPubkeyPath)
		if kErr != nil {
			return fmt.Errorf("%w: load checkpoint verify pubkey: %w", errVerifyIntegrity, kErr)
		}
	}
	if !hasPub {
		if expectedPub != nil || requireEd25519 {
			return fmt.Errorf("%w: checkpoint Ed25519 signature required", oracle.ErrEd25519SignatureRequired)
		}
		return nil
	}
	return decodeAndVerifyCheckpointSig(m, expectedPub)
}

func decodeAndVerifyCheckpointSig(m *CheckpointManifest, expectedPub ed25519.PublicKey) error {
	if !isLowerHex64(m.Ed25519Pubkey) || !isLowerHexN(m.Ed25519Sig, 128) {
		return fmt.Errorf("%w: invalid checkpoint Ed25519 hex encoding", errVerifyIntegrity)
	}
	pubBytes, _ := hex.DecodeString(m.Ed25519Pubkey)
	sigBytes, _ := hex.DecodeString(m.Ed25519Sig)
	if expectedPub != nil && subtle.ConstantTimeCompare(pubBytes, expectedPub) != 1 {
		return fmt.Errorf("%w: checkpoint Ed25519 public key mismatch", oracle.ErrEd25519SignatureInvalid)
	}
	digestRaw, _ := hex.DecodeString(m.ManifestSHA256)
	msg := buildCheckpointSigMessage(pubBytes, digestRaw)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return fmt.Errorf("%w: checkpoint Ed25519 signature invalid under %s", oracle.ErrEd25519SignatureInvalid, CheckpointSigDomain)
	}
	return nil
}

func verifyCheckpointWitnessesAndCassini(m *CheckpointManifest) error {
	expAM1, _ := oracle.FastDoublingModUint64(m.StepM, oracle.StepWitnessPrimeM1)
	expAM2, _ := oracle.FastDoublingModUint64(m.StepM, oracle.StepWitnessPrimeM2)
	expBM1, _ := oracle.FastDoublingModUint64(m.StepM+1, oracle.StepWitnessPrimeM1)
	expBM2, _ := oracle.FastDoublingModUint64(m.StepM+1, oracle.StepWitnessPrimeM2)
	if m.StateAModM1 != expAM1 || m.StateAModM2 != expAM2 || m.StateBModM1 != expBM1 || m.StateBModM2 != expBM2 {
		return fmt.Errorf("%w: checkpoint state witness residue mismatch mod (M1, M2)", errVerifyIntegrity)
	}
	if !checkCassiniModM1(m.StepM, m.StateAModM1, m.StateBModM1) {
		return fmt.Errorf("%w: checkpoint Cassini identity failed mod M1", errVerifyIntegrity)
	}
	return nil
}

func checkCassiniModM1(k, a, b uint64) bool {
	const m1 = oracle.StepWitnessPrimeM1
	var bMinusA uint64
	if b >= a {
		bMinusA = b - a
	} else {
		bMinusA = b + (m1 - a)
	}
	p1Hi, p1Lo := bits.Mul64(b, bMinusA)
	_, p1 := bits.Div64(p1Hi, p1Lo, m1)
	p2Hi, p2Lo := bits.Mul64(a, a)
	_, p2 := bits.Div64(p2Hi, p2Lo, m1)
	var lhs uint64
	if p1 >= p2 {
		lhs = p1 - p2
	} else {
		lhs = p1 + (m1 - p2)
	}
	rhs := uint64(1)
	if k&1 != 0 {
		rhs = m1 - 1
	}
	return lhs == rhs
}

func verifyCheckpointStateFrame(root *os.Root, filename string, expectedN uint64, expectedSHA string, expM1, expM2 uint64) error {
	f, err := root.Open(filename)
	if err != nil {
		return fmt.Errorf("%w: open %s: %w", errVerifyIntegrity, filename, err)
	}
	defer func() { _ = f.Close() }()

	primes := []uint64{oracle.StepWitnessPrimeM1, oracle.StepWitnessPrimeM2}
	summary, err := fibc.InspectSingleFrame(f, primes)
	if err != nil {
		return fmt.Errorf("%w: inspect %s: %w", errVerifyIntegrity, filename, err)
	}
	if summary.N != expectedN {
		return fmt.Errorf("%w: %s index %d != %d", errVerifyIntegrity, filename, summary.N, expectedN)
	}
	if wantBL := oracle.ExactBitlen(expectedN); summary.Bitlen != wantBL {
		return fmt.Errorf("%w: %s bitlen %d != exact %d", errVerifyIntegrity, filename, summary.Bitlen, wantBL)
	}
	if subtle.ConstantTimeCompare([]byte(summary.FIBCSHA256), []byte(expectedSHA)) != 1 {
		return fmt.Errorf("%w: %s SHA-256 mismatch", errVerifyIntegrity, filename)
	}
	if len(summary.Residues) != 2 || summary.Residues[0] != expM1 || summary.Residues[1] != expM2 {
		return fmt.Errorf("%w: %s witness residues mismatch", errVerifyIntegrity, filename)
	}
	return nil
}

func isLowerHexN(s string, wantLen int) bool {
	if len(s) != wantLen {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

func validateUnsafeCheckpointPaths(ckptDir, resumeDir string) error {
	if strings.TrimSpace(ckptDir) != "" {
		if unsafe, reason := sysinfo.IsUnsafeSpillPath(ckptDir, ""); unsafe {
			return fmt.Errorf("%w: %s", sysinfo.ErrSpillFilesystemRejected, reason)
		}
	}
	if strings.TrimSpace(resumeDir) != "" {
		if unsafe, reason := sysinfo.IsUnsafeSpillPath(resumeDir, ""); unsafe {
			return fmt.Errorf("%w: %s", sysinfo.ErrSpillFilesystemRejected, reason)
		}
	}
	return nil
}
