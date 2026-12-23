package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
)

func TestAppCryptoCertVerifyAndCompareFlows(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	privPath := filepath.Join(dir, "priv.key")
	pubPath := filepath.Join(dir, "pub.key")
	_ = os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())), 0o600)
	_ = os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)), 0o644)

	binPath := filepath.Join(dir, "f200.fibc")
	certPath := filepath.Join(dir, "f200.cert.json")
	certOtherPath := filepath.Join(dir, "f201.cert.json")

	// 1. Calculate F(200) + emit binary FIBC + signed TitanCert v1.1 in one pass
	var out, errBuf bytes.Buffer
	a, err := New([]string{
		"fibcalc", "-n", "200", "-algo", "fast",
		"-format", "bin", "-o", binPath,
		"-precision", "34", "-merkle-chunk", "16M",
		"-sign-key", privPath, "-cert-out", certPath,
	}, &errBuf)
	if err != nil {
		t.Fatalf("New(calc+cert): %v (stderr=%s)", err, errBuf.String())
	}
	if code := a.Run(context.Background(), &out); code != apperrors.ExitSuccess {
		t.Fatalf("Run(calc+cert) = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "TitanCert saved") {
		t.Errorf("expected TitanCert saved message, got %q", out.String())
	}

	// 2. Verify .fibc -> VERIFIED_END_TO_END
	out.Reset()
	errBuf.Reset()
	aVerifyFIBC, err := New([]string{"fibcalc", "-verify", binPath, "-merkle-chunk", "16M", "-compare-cert", certPath}, &errBuf)
	if err != nil {
		t.Fatalf("New(verify fibc): %v", err)
	}
	if code := aVerifyFIBC.Run(context.Background(), &out); code != apperrors.ExitSuccess {
		t.Fatalf("Run(verify fibc+compare) = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "VERIFIED_END_TO_END") || !strings.Contains(out.String(), "CERT_COMPARE: MATCH") {
		t.Errorf("unexpected verify fibc output:\n%s", out.String())
	}

	// 3. Verify .cert.json with Ed25519 pubkey -> CERT_CONSISTENT_NOT_E2E_PROOF
	out.Reset()
	errBuf.Reset()
	aVerifyCert, err := New([]string{
		"fibcalc", "-verify", certPath,
		"-verify-pubkey", pubPath, "-require-ed25519",
	}, &errBuf)
	if err != nil {
		t.Fatalf("New(verify cert): %v", err)
	}
	if code := aVerifyCert.Run(context.Background(), &out); code != apperrors.ExitSuccess {
		t.Fatalf("Run(verify cert) = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "CERT_CONSISTENT_NOT_E2E_PROOF") || !strings.Contains(out.String(), "ed25519_verified=true") {
		t.Errorf("unexpected verify cert output:\n%s", out.String())
	}

	// 4. Calculate F(200) with -format sci + -compare-cert (match -> exit 0)
	out.Reset()
	errBuf.Reset()
	aCompareOK, err := New([]string{
		"fibcalc", "-n", "200", "-algo", "fast",
		"-format", "sci", "-precision", "34",
		"-compare-cert", certPath,
	}, &errBuf)
	if err != nil {
		t.Fatalf("New(compare ok): %v", err)
	}
	if code := aCompareOK.Run(context.Background(), &out); code != apperrors.ExitSuccess {
		t.Fatalf("Run(compare ok) = %d, stderr=%s", code, errBuf.String())
	}

	// 5. Generate F(201) cert and verify -compare-cert returns ExitErrorMismatch (3)
	out.Reset()
	errBuf.Reset()
	a201, err := New([]string{
		"fibcalc", "-n", "201", "-algo", "fast",
		"-precision", "34", "-cert-out", certOtherPath, "-q",
	}, &errBuf)
	if err != nil {
		t.Fatalf("New(f201): %v", err)
	}
	if code := a201.Run(context.Background(), &out); code != apperrors.ExitSuccess {
		t.Fatalf("Run(f201) = %d, stderr=%s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	aMismatch, err := New([]string{"fibcalc", "-verify", certPath, "-compare-cert", certOtherPath}, &errBuf)
	if err != nil {
		t.Fatalf("New(mismatch): %v", err)
	}
	if code := aMismatch.Run(context.Background(), &out); code != apperrors.ExitErrorMismatch {
		t.Fatalf("Run(mismatch) = %d, want ExitErrorMismatch (%d)", code, apperrors.ExitErrorMismatch)
	}

	// 6. Verify missing file returns ExitErrorMismatch (3)
	out.Reset()
	errBuf.Reset()
	aMissing, err := New([]string{"fibcalc", "-verify", filepath.Join(dir, "missing.fibc")}, &errBuf)
	if err != nil {
		t.Fatalf("New(missing): %v", err)
	}
	if code := aMissing.Run(context.Background(), &out); code != apperrors.ExitErrorMismatch {
		t.Fatalf("Run(missing) = %d, want ExitErrorMismatch (%d)", code, apperrors.ExitErrorMismatch)
	}
}
