package domain

import (
	"crypto/ed25519"
	"encoding/hex"
	"strings"
)

const ed25519SigDomain = "FIBTITAN-SIG-V1"

// VerifyNativeCertEd25519 cryptographically verifies an Ed25519 signature
// attached to a raw TitanCert over "FIBTITAN-SIG-V1" || pubkey(32B) || cert_sha256(32B).
// present is true whenever Ed25519Sig or Ed25519Pubkey is non-empty; valid is
// true only when all fields have valid hex lengths and ed25519.Verify succeeds.
func VerifyNativeCertEd25519(cert *NativeTitanCertificate) (present, valid bool) {
	if cert == nil {
		return false, false
	}
	sigHex := strings.TrimSpace(cert.Ed25519Sig)
	pubHex := strings.TrimSpace(cert.Ed25519Pubkey)
	if sigHex == "" && pubHex == "" {
		return false, false
	}
	hashHex := strings.TrimSpace(cert.CertSHA256)
	if len(pubHex) != ed25519.PublicKeySize*2 || len(sigHex) != ed25519.SignatureSize*2 || len(hashHex) != 64 {
		return true, false
	}
	pub, err := hex.DecodeString(pubHex)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return true, false
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return true, false
	}
	certHash, err := hex.DecodeString(hashHex)
	if err != nil || len(certHash) != 32 {
		return true, false
	}
	msg := make([]byte, 0, len(ed25519SigDomain)+len(pub)+len(certHash))
	msg = append(msg, ed25519SigDomain...)
	msg = append(msg, pub...)
	msg = append(msg, certHash...)
	return true, ed25519.Verify(ed25519.PublicKey(pub), msg, sig)
}
