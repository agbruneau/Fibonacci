package domain_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

func TestVerifyNativeCertEd25519(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	certHash := sha256.Sum256([]byte("test-cert-transcript"))
	msg := make([]byte, 0, len("FIBTITAN-SIG-V1")+len(pub)+len(certHash))
	msg = append(msg, "FIBTITAN-SIG-V1"...)
	msg = append(msg, pub...)
	msg = append(msg, certHash[:]...)
	sig := ed25519.Sign(priv, msg)

	validCert := &domain.NativeTitanCertificate{
		CertSHA256:    hex.EncodeToString(certHash[:]),
		Ed25519Pubkey: hex.EncodeToString(pub),
		Ed25519Sig:    hex.EncodeToString(sig),
	}

	if present, valid := domain.VerifyNativeCertEd25519(nil); present || valid {
		t.Errorf("nil cert = (%v, %v), want (false, false)", present, valid)
	}
	if present, valid := domain.VerifyNativeCertEd25519(&domain.NativeTitanCertificate{CertSHA256: validCert.CertSHA256}); present || valid {
		t.Errorf("unsigned cert = (%v, %v), want (false, false)", present, valid)
	}
	if present, valid := domain.VerifyNativeCertEd25519(validCert); !present || !valid {
		t.Errorf("valid signed cert = (%v, %v), want (true, true)", present, valid)
	}

	// Forged / malformed signature must report present=true, valid=false.
	forgedShort := &domain.NativeTitanCertificate{Ed25519Sig: "sig"}
	if present, valid := domain.VerifyNativeCertEd25519(forgedShort); !present || valid {
		t.Errorf("short forged sig = (%v, %v), want (true, false)", present, valid)
	}

	// Bit flip in signature must fail cryptographic verification.
	badSig := append([]byte(nil), sig...)
	badSig[0] ^= 0x01
	tamperedSig := *validCert
	tamperedSig.Ed25519Sig = hex.EncodeToString(badSig)
	if present, valid := domain.VerifyNativeCertEd25519(&tamperedSig); !present || valid {
		t.Errorf("tampered sig = (%v, %v), want (true, false)", present, valid)
	}

	// Tampered cert_sha256 must fail cryptographic verification.
	tamperedHash := *validCert
	tamperedHash.CertSHA256 = strings.Repeat("0", 64)
	if present, valid := domain.VerifyNativeCertEd25519(&tamperedHash); !present || valid {
		t.Errorf("tampered cert_sha256 = (%v, %v), want (true, false)", present, valid)
	}

	// Wrong public key must fail cryptographic verification.
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(other): %v", err)
	}
	wrongPub := *validCert
	wrongPub.Ed25519Pubkey = hex.EncodeToString(otherPub)
	if present, valid := domain.VerifyNativeCertEd25519(&wrongPub); !present || valid {
		t.Errorf("wrong pubkey = (%v, %v), want (true, false)", present, valid)
	}

	// Invalid hex of exact length must fail cleanly.
	badHexPub := *validCert
	badHexPub.Ed25519Pubkey = strings.Repeat("z", 64)
	if present, valid := domain.VerifyNativeCertEd25519(&badHexPub); !present || valid {
		t.Errorf("invalid hex pubkey = (%v, %v), want (true, false)", present, valid)
	}
	badHexSig := *validCert
	badHexSig.Ed25519Sig = strings.Repeat("z", 128)
	if present, valid := domain.VerifyNativeCertEd25519(&badHexSig); !present || valid {
		t.Errorf("invalid hex sig = (%v, %v), want (true, false)", present, valid)
	}
	badHexHash := *validCert
	badHexHash.CertSHA256 = strings.Repeat("z", 64)
	if present, valid := domain.VerifyNativeCertEd25519(&badHexHash); !present || valid {
		t.Errorf("invalid hex cert_sha256 = (%v, %v), want (true, false)", present, valid)
	}
}
