package oracle

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEd25519SignVerifyAndKeyLoading(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(other): %v", err)
	}

	cert := makeValidTestCert(t, 100, true)
	if err := SignCertificateEd25519(cert, priv); err != nil {
		t.Fatalf("SignCertificateEd25519: %v", err)
	}
	if err := VerifyCertificateEd25519(cert, pub); err != nil {
		t.Fatalf("VerifyCertificateEd25519: %v", err)
	}
	if err := VerifyCertV11(cert, VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); err != nil {
		t.Fatalf("VerifyCertV11: %v", err)
	}

	// Wrong public key rejected
	if err := VerifyCertificateEd25519(cert, otherPub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("wrong pubkey expected ErrEd25519SignatureInvalid, got %v", err)
	}

	// Tampered field invalidates signature
	tampered := *cert
	tampered.Engine = "tampered"
	if err := VerifyCertificateEd25519(&tampered, pub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("tampered cert expected ErrEd25519SignatureInvalid, got %v", err)
	}

	// Unsigned cert fails RequireEd25519
	unsigned := makeValidTestCert(t, 100, true)
	if err := VerifyCertV11(unsigned, VerifyCertOptions{RequireEd25519: true}); !errors.Is(err, ErrEd25519SignatureRequired) {
		t.Errorf("unsigned cert expected ErrEd25519SignatureRequired, got %v", err)
	}

	// Signing v1 cert fails
	v1Cert := makeValidTestCert(t, 100, false)
	if err := SignCertificateEd25519(v1Cert, priv); err == nil {
		t.Error("expected error signing titancert-v1")
	}

	// Key file loading across all 4 private key formats and 2 public key formats
	dir := t.TempDir()
	privFormats := map[string][]byte{
		"seed_raw.key": priv.Seed(),
		"full_raw.key": priv,
		"seed_hex.key": []byte(hex.EncodeToString(priv.Seed()) + "\n"),
		"full_hex.key": []byte(hex.EncodeToString(priv) + "\n"),
	}
	for name, content := range privFormats {
		p := filepath.Join(dir, name)
		if wErr := os.WriteFile(p, content, 0o600); wErr != nil {
			t.Fatalf("write %s: %v", name, wErr)
		}
		loaded, lErr := LoadEd25519PrivateKeyFile(p)
		if lErr != nil {
			t.Fatalf("LoadEd25519PrivateKeyFile(%s): %v", name, lErr)
		}
		if !loaded.Equal(priv) {
			t.Errorf("loaded private key %s mismatch", name)
		}
	}

	pubFormats := map[string][]byte{
		"pub_raw.key": pub,
		"pub_hex.key": []byte(hex.EncodeToString(pub) + "\n"),
	}
	for name, content := range pubFormats {
		p := filepath.Join(dir, name)
		if wErr := os.WriteFile(p, content, 0o644); wErr != nil {
			t.Fatalf("write %s: %v", name, wErr)
		}
		loaded, lErr := LoadEd25519PublicKeyFile(p)
		if lErr != nil {
			t.Fatalf("LoadEd25519PublicKeyFile(%s): %v", name, lErr)
		}
		if !loaded.Equal(pub) {
			t.Errorf("loaded public key %s mismatch", name)
		}
	}

	// POSIX 0600 enforcement test
	if runtime.GOOS != "windows" {
		loosePath := filepath.Join(dir, "loose.key")
		if wErr := os.WriteFile(loosePath, priv.Seed(), 0o644); wErr != nil {
			t.Fatalf("write loose: %v", wErr)
		}
		if _, lErr := LoadEd25519PrivateKeyFile(loosePath); !errors.Is(lErr, ErrInsecureKeyPermissions) {
			t.Errorf("expected ErrInsecureKeyPermissions on 0644 private key, got %v", lErr)
		}
	}

	// Bad key error paths
	if _, lErr := LoadEd25519PrivateKeyFile(""); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("empty path: %v", lErr)
	}
	badPath := filepath.Join(dir, "bad.key")
	_ = os.WriteFile(badPath, []byte("short"), 0o600)
	if _, lErr := LoadEd25519PrivateKeyFile(badPath); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("short priv key: %v", lErr)
	}
	if _, lErr := LoadEd25519PublicKeyFile(badPath); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("short pub key: %v", lErr)
	}
	// Mismatched full private key (seed != pub suffix)
	badFull := append([]byte(nil), priv...)
	badFull[len(badFull)-1] ^= 0xff
	badFullPath := filepath.Join(dir, "bad_full.key")
	_ = os.WriteFile(badFullPath, badFull, 0o600)
	if _, lErr := LoadEd25519PrivateKeyFile(badFullPath); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("mismatched full priv key: %v", lErr)
	}

	// Additional Ed25519 error paths: nil cert, bad key sizes, bad hex, oversized key, directory path
	if sErr := SignCertificateEd25519(nil, priv); sErr == nil {
		t.Error("expected error signing nil cert")
	}
	if sErr := SignCertificateEd25519(makeValidTestCert(t, 100, true), ed25519.PrivateKey("short")); !errors.Is(sErr, ErrInvalidEd25519Key) {
		t.Errorf("short priv key sign: %v", sErr)
	}
	if vErr := VerifyCertificateEd25519(nil, pub); vErr == nil {
		t.Error("expected error verifying nil cert")
	}
	if vErr := VerifyCertificateEd25519(cert, ed25519.PublicKey("short")); !errors.Is(vErr, ErrInvalidEd25519Key) {
		t.Errorf("short pubkey verify: %v", vErr)
	}
	if vErr := VerifyCertificateEd25519(v1Cert, pub); vErr == nil {
		t.Error("expected error verifying v1 cert with Ed25519")
	}
	badSig := *cert
	badSig.Ed25519Sig = hex.EncodeToString(make([]byte, ed25519.SignatureSize))
	if vErr := VerifyCertificateEd25519(&badSig, pub); !errors.Is(vErr, ErrEd25519SignatureInvalid) {
		t.Errorf("forged sig expected ErrEd25519SignatureInvalid, got %v", vErr)
	}
	if vErr := VerifyCertV11(cert, VerifyCertOptions{ExpectedEd25519Pubkey: ed25519.PublicKey("short")}); !errors.Is(vErr, ErrInvalidEd25519Key) {
		t.Errorf("VerifyCertV11 short pubkey: %v", vErr)
	}
	if vErr := VerifyCertV11(unsigned, VerifyCertOptions{}); vErr != nil {
		t.Errorf("VerifyCertV11 unsigned allowed: %v", vErr)
	}

	oversizedPath := filepath.Join(dir, "huge.key")
	_ = os.WriteFile(oversizedPath, make([]byte, maxKeyFileBytes+10), 0o600)
	if _, lErr := LoadEd25519PublicKeyFile(oversizedPath); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("oversized key: %v", lErr)
	}
	if _, lErr := LoadEd25519PublicKeyFile(dir); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("directory as key: %v", lErr)
	}
	badHexPub := filepath.Join(dir, "badhex.pub")
	_ = os.WriteFile(badHexPub, []byte("zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"), 0o600)
	if _, lErr := LoadEd25519PublicKeyFile(badHexPub); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("bad hex pub: %v", lErr)
	}
	badHexPriv := filepath.Join(dir, "badhex.priv")
	_ = os.WriteFile(badHexPriv, []byte("zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"), 0o600)
	if _, lErr := LoadEd25519PrivateKeyFile(badHexPriv); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("bad hex priv: %v", lErr)
	}
}
