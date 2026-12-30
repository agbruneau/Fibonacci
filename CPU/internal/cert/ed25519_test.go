package cert

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEd25519SignVerifyAndKeyFormats(t *testing.T) {
	t.Parallel()

	// Deterministic seed matching legacyCPUV11F1000JSON vector.
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	c11, err := DecodeJSON([]byte(legacyCPUV11F1000JSON))
	if err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	wantSig := c11.Ed25519Sig
	c11.Ed25519Pubkey = ""
	c11.Ed25519Sig = ""
	if sErr := SignEd25519(c11, priv); sErr != nil {
		t.Fatalf("SignEd25519: %v", sErr)
	}
	if c11.Ed25519Sig != wantSig {
		t.Fatalf("deterministic 79B Ed25519 signature mismatch:\ngot:  %s\nwant: %s", c11.Ed25519Sig, wantSig)
	}
	if vErr := VerifyEd25519(c11, pub); vErr != nil {
		t.Fatalf("VerifyEd25519: %v", vErr)
	}

	// Verify exact 79-byte signing message structure.
	certHashRaw, _ := hex.DecodeString(c11.CertSHA256)
	msg := buildEd25519SigningMessage(pub, certHashRaw)
	if len(msg) != 79 || !bytes.HasPrefix(msg, []byte(SigDomainV1)) {
		t.Fatalf("unexpected signing message len=%d", len(msg))
	}

	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	otherPub := otherPriv.Public().(ed25519.PublicKey)
	if err := VerifyEd25519(c11, otherPub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("wrong pubkey expected ErrEd25519SignatureInvalid, got %v", err)
	}

	tampered := *c11
	tampered.Engine = "tampered"
	if err := VerifyEd25519(&tampered, pub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("tampered cert expected ErrEd25519SignatureInvalid, got %v", err)
	}

	// Ed25519 forbidden on v1.
	v1Cert := &TitanCertificate{
		CertVersion:     VersionV1,
		ProtocolVersion: ProtocolVersion,
		Engine:          "fibcalc",
		Regime:          "CPU",
	}
	if err := SignEd25519(v1Cert, priv); err == nil {
		t.Error("expected error signing titancert-v1")
	}
	if err := VerifyEd25519(v1Cert, pub); err == nil {
		t.Error("expected error verifying titancert-v1")
	}

	// Auto-version detection in SignEd25519.
	autoV11 := *c11
	autoV11.CertVersion = ""
	autoV11.ProtocolVersion = 0
	if err := SignEd25519(&autoV11, priv); err != nil || autoV11.CertVersion != VersionV11 {
		t.Fatalf("auto v1.1 SignEd25519 failed: ver=%q err=%v", autoV11.CertVersion, err)
	}
	c12, _ := DecodeJSON([]byte(legacyCPUV12LucasJSON))
	autoV12 := *c12
	autoV12.CertVersion = ""
	autoV12.ProtocolVersion = 0
	if err := SignEd25519(&autoV12, priv); err != nil || autoV12.CertVersion != VersionV12 {
		t.Fatalf("auto v1.2 SignEd25519 failed: ver=%q err=%v", autoV12.CertVersion, err)
	}

	// Key file loading across all 4 private formats (plus 64-byte hex seed without newline) and 2 public formats.
	dir := t.TempDir()
	privFormats := map[string][]byte{
		"seed_raw.key":      priv.Seed(),
		"full_raw.key":      priv,
		"seed_hex_nonl.key": []byte(hex.EncodeToString(priv.Seed())),
		"seed_hex_nl.key":   []byte(hex.EncodeToString(priv.Seed()) + "\n"),
		"full_hex_nl.key":   []byte(hex.EncodeToString(priv) + "\n"),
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

	if runtime.GOOS != "windows" {
		loosePath := filepath.Join(dir, "loose.key")
		if wErr := os.WriteFile(loosePath, priv.Seed(), 0o644); wErr != nil {
			t.Fatalf("write loose: %v", wErr)
		}
		if _, lErr := LoadEd25519PrivateKeyFile(loosePath); !errors.Is(lErr, ErrInsecureKeyPermissions) {
			t.Errorf("expected ErrInsecureKeyPermissions on 0644 private key, got %v", lErr)
		}
	}

	// Negative error paths.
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
	badFull := append([]byte(nil), priv...)
	badFull[len(badFull)-1] ^= 0xff
	badFullPath := filepath.Join(dir, "bad_full.key")
	_ = os.WriteFile(badFullPath, badFull, 0o600)
	if _, lErr := LoadEd25519PrivateKeyFile(badFullPath); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("mismatched full priv key: %v", lErr)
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
	badHexFull := filepath.Join(dir, "badhexfull.priv")
	_ = os.WriteFile(badHexFull, bytes.Repeat([]byte("z"), 128), 0o600)
	if _, lErr := LoadEd25519PrivateKeyFile(badHexFull); !errors.Is(lErr, ErrInvalidEd25519Key) {
		t.Errorf("bad hex full priv: %v", lErr)
	}

	if err := SignEd25519(nil, priv); err == nil {
		t.Error("expected error signing nil cert")
	}
	if err := SignEd25519(c11, ed25519.PrivateKey("short")); !errors.Is(err, ErrInvalidEd25519Key) {
		t.Errorf("short priv sign: %v", err)
	}
	if err := VerifyEd25519(nil, pub); err == nil {
		t.Error("expected error verifying nil cert")
	}
	if err := VerifyEd25519(c11, ed25519.PublicKey("short")); !errors.Is(err, ErrInvalidEd25519Key) {
		t.Errorf("short pub verify: %v", err)
	}
	forged := *c11
	forged.Ed25519Sig = hex.EncodeToString(make([]byte, ed25519.SignatureSize))
	if err := VerifyEd25519(&forged, pub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("forged sig expected ErrEd25519SignatureInvalid, got %v", err)
	}
	badHexSig := *c11
	badHexSig.Ed25519Sig = "bad"
	if err := VerifyEd25519(&badHexSig, pub); !errors.Is(err, ErrEd25519SignatureInvalid) {
		t.Errorf("malformed hex sig: %v", err)
	}
}
