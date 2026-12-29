package oracle

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const maxKeyFileBytes = 512

var (
	// ErrInvalidEd25519Key indicates a malformed or wrong-size Ed25519 key.
	ErrInvalidEd25519Key = errors.New("oracle: invalid ed25519 key")
	// ErrInsecureKeyPermissions indicates overly permissive POSIX file permissions on a private key.
	ErrInsecureKeyPermissions = errors.New("oracle: insecure private key permissions")
	// ErrEd25519SignatureInvalid indicates an invalid or mismatched Ed25519 certificate signature.
	ErrEd25519SignatureInvalid = errors.New("oracle: invalid ed25519 signature")
	// ErrEd25519SignatureRequired indicates a missing Ed25519 signature when required by verification options.
	ErrEd25519SignatureRequired = errors.New("oracle: ed25519 signature required")
)

// VerifyCertOptions configures optional authenticity checks during TitanCert v1.1 verification.
type VerifyCertOptions struct {
	ExpectedEd25519Pubkey ed25519.PublicKey
	RequireEd25519        bool
}

// LoadEd25519PrivateKeyFile loads an Ed25519 private key from path (32-byte raw seed,
// 64-byte raw private key, 64-char hex seed, or 128-char hex private key).
// On POSIX systems, it rejects any file with group or world permissions (mode & 0077 != 0).
func LoadEd25519PrivateKeyFile(path string) (ed25519.PrivateKey, error) {
	raw, err := readBoundedKeyFile(path, true)
	if err != nil {
		return nil, err
	}
	return parseEd25519PrivateKey(raw)
}

// LoadEd25519PublicKeyFile loads an Ed25519 public key from path (32 raw bytes or 64 hex characters).
func LoadEd25519PublicKeyFile(path string) (ed25519.PublicKey, error) {
	raw, err := readBoundedKeyFile(path, false)
	if err != nil {
		return nil, err
	}
	return parseEd25519PublicKey(raw)
}

// SignCertificateEd25519 seals (if needed) and signs a TitanCert v1.1 certificate over
// "FIBTITAN-SIG-V1" || pubkey(32B) || cert_sha256(32B).
func SignCertificateEd25519(c *TitanCertificate, priv ed25519.PrivateKey) error {
	if c == nil {
		return errors.New("oracle: nil certificate")
	}
	if len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("%w: private key length %d != %d", ErrInvalidEd25519Key, len(priv), ed25519.PrivateKeySize)
	}
	if c.CertVersion == "" {
		if hasAnyV12Field(c) {
			c.CertVersion = CertVersionV12
		} else {
			c.CertVersion = CertVersionV11
		}
	}
	if c.CertVersion != CertVersionV11 && c.CertVersion != CertVersionV12 {
		return fmt.Errorf("oracle: ed25519 signing requires %s or %s, got %q", CertVersionV11, CertVersionV12, c.CertVersion)
	}
	if c.ProtocolVersion == 0 {
		c.ProtocolVersion = ProtocolVersion
	}

	c.Ed25519Pubkey = ""
	c.Ed25519Sig = ""
	digestHex, err := ComputeCertSHA256(c)
	if err != nil {
		return err
	}
	c.CertSHA256 = digestHex

	certHashRaw, _ := hex.DecodeString(digestHex)
	pub := ed25519.PublicKey(priv[ed25519.SeedSize:])

	msg := buildEd25519SigningMessage(pub, certHashRaw)
	sig := ed25519.Sign(priv, msg)
	c.Ed25519Pubkey = hex.EncodeToString(pub)
	c.Ed25519Sig = hex.EncodeToString(sig)
	return nil
}

// VerifyCertificateEd25519 verifies the Ed25519 signature of a TitanCert v1.1 certificate
// against c.CertSHA256, recomputed transcript digest, and optional expectedPub.
func VerifyCertificateEd25519(c *TitanCertificate, expectedPub ed25519.PublicKey) error {
	if c == nil {
		return errors.New("oracle: nil certificate")
	}
	if expectedPub != nil && len(expectedPub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: expected public key length %d != %d", ErrInvalidEd25519Key, len(expectedPub), ed25519.PublicKeySize)
	}
	if c.CertVersion != CertVersionV11 && c.CertVersion != CertVersionV12 {
		return fmt.Errorf("oracle: ed25519 verification requires %s or %s, got %q", CertVersionV11, CertVersionV12, c.CertVersion)
	}

	pubBytes, sigBytes, certHashRaw, err := decodeEd25519CertFields(c)
	if err != nil {
		return err
	}
	recomputedSHA, err := ComputeCertSHA256(c)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(c.CertSHA256), []byte(recomputedSHA)) != 1 {
		return fmt.Errorf("%w: cert_sha256 transcript mismatch", ErrEd25519SignatureInvalid)
	}
	if len(expectedPub) == ed25519.PublicKeySize && subtle.ConstantTimeCompare(pubBytes, expectedPub) != 1 {
		return fmt.Errorf("%w: public key mismatch", ErrEd25519SignatureInvalid)
	}

	msg := buildEd25519SigningMessage(pubBytes, certHashRaw)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return ErrEd25519SignatureInvalid
	}
	return nil
}

func decodeEd25519CertFields(c *TitanCertificate) (pubBytes, sigBytes, certHashRaw []byte, err error) {
	if !isLowerHexOfLen(c.Ed25519Pubkey, 64) || !isLowerHexOfLen(c.Ed25519Sig, 128) || !isLowerHexOfLen(c.CertSHA256, 64) {
		return nil, nil, nil, fmt.Errorf("%w: malformed hex fields", ErrEd25519SignatureInvalid)
	}
	pubBytes, _ = hex.DecodeString(c.Ed25519Pubkey)
	sigBytes, _ = hex.DecodeString(c.Ed25519Sig)
	certHashRaw, _ = hex.DecodeString(c.CertSHA256)
	return pubBytes, sigBytes, certHashRaw, nil
}

// VerifyCertV11 performs full TitanCert v1 / v1.1 verification including optional Ed25519 policy enforcement.
func VerifyCertV11(c *TitanCertificate, opts VerifyCertOptions) error {
	if opts.ExpectedEd25519Pubkey != nil && len(opts.ExpectedEd25519Pubkey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: expected public key length %d != %d", ErrInvalidEd25519Key, len(opts.ExpectedEd25519Pubkey), ed25519.PublicKeySize)
	}
	if err := VerifyCertCore(c); err != nil {
		return err
	}

	hasSig := c.Ed25519Pubkey != "" || c.Ed25519Sig != ""
	if (opts.RequireEd25519 || len(opts.ExpectedEd25519Pubkey) > 0) && !hasSig {
		return ErrEd25519SignatureRequired
	}
	if hasSig {
		return VerifyCertificateEd25519(c, opts.ExpectedEd25519Pubkey)
	}
	return nil
}

func checkCertJSONSizeLimit(c *TitanCertificate) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	limit := MaxCertJSONBytes
	if c.CertVersion == CertVersionV12 && c.Sequence == SequencePair {
		limit = MaxCertPairJSONBytes
	}
	if len(raw) > limit {
		return fmt.Errorf("oracle: serialized certificate %d bytes exceeds %d", len(raw), limit)
	}
	return nil
}

func buildEd25519SigningMessage(pubBytes, certHashRaw []byte) []byte {
	msg := make([]byte, 0, len(SigDomainV1)+ed25519.PublicKeySize+32)
	msg = append(msg, SigDomainV1...)
	msg = append(msg, pubBytes...)
	msg = append(msg, certHashRaw...)
	return msg
}

func readBoundedKeyFile(path string, checkPrivatePerms bool) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: empty key path", ErrInvalidEd25519Key)
	}
	clean := filepath.Clean(path)
	rootDir, err := os.OpenRoot(filepath.Dir(clean))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rootDir.Close() }()

	f, err := rootDir.Open(filepath.Base(clean))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: key path is not a regular file", ErrInvalidEd25519Key)
	}
	if checkPrivatePerms && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: mode %04o must be 0600 or stricter", ErrInsecureKeyPermissions, info.Mode().Perm())
	}

	data, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxKeyFileBytes {
		return nil, fmt.Errorf("%w: key file exceeds %d bytes", ErrInvalidEd25519Key, maxKeyFileBytes)
	}
	return data, nil
}

func parseEd25519PrivateKey(raw []byte) (ed25519.PrivateKey, error) {
	if len(raw) == ed25519.SeedSize {
		return ed25519.NewKeyFromSeed(raw), nil
	}
	if len(raw) == ed25519.PrivateKeySize {
		if k, err := validateFullPrivateKey(raw); err == nil {
			return k, nil
		}
		if seed, hErr := hex.DecodeString(string(raw)); hErr == nil && len(seed) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(seed), nil
		}
		return nil, fmt.Errorf("%w: private key seed/public mismatch", ErrInvalidEd25519Key)
	}
	trimmed := bytes.TrimSpace(raw)
	switch len(trimmed) {
	case ed25519.SeedSize * 2:
		seed, err := hex.DecodeString(string(trimmed))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEd25519Key, err)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	case ed25519.PrivateKeySize * 2:
		keyBytes, err := hex.DecodeString(string(trimmed))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEd25519Key, err)
		}
		return validateFullPrivateKey(keyBytes)
	default:
		return nil, fmt.Errorf("%w: unsupported private key length %d", ErrInvalidEd25519Key, len(raw))
	}
}

func validateFullPrivateKey(raw []byte) (ed25519.PrivateKey, error) {
	derived := ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])
	if subtle.ConstantTimeCompare(derived, raw) != 1 {
		return nil, fmt.Errorf("%w: private key seed/public mismatch", ErrInvalidEd25519Key)
	}
	return derived, nil
}

func parseEd25519PublicKey(raw []byte) (ed25519.PublicKey, error) {
	if len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(append([]byte(nil), raw...)), nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == ed25519.PublicKeySize*2 {
		pubBytes, err := hex.DecodeString(string(trimmed))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEd25519Key, err)
		}
		return ed25519.PublicKey(pubBytes), nil
	}
	return nil, fmt.Errorf("%w: unsupported public key length %d", ErrInvalidEd25519Key, len(raw))
}
