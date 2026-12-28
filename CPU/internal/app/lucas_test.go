package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

func TestAppRunLucasAndPairEndToEnd(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := context.Background()

	// 1. -algo all -sequence lucas with -format bin -o .lucc -cert-out .cert.json
	luccPath := filepath.Join(dir, "l93.lucc")
	lucasCertPath := filepath.Join(dir, "l93.cert.json")
	var stdout, stderr bytes.Buffer
	application, err := New([]string{
		"fibcalc", "-n", "93", "-algo", "all", "-sequence", "lucas",
		"-format", "bin", "-o", luccPath, "-cert-out", lucasCertPath, "-machine",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(lucas): %v", err)
	}
	if code := application.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(lucas) code=%d stderr=%s", code, stderr.String())
	}

	// Verify emitted .lucc and compare against its TitanCert v1.2.
	stdout.Reset()
	stderr.Reset()
	verifyApp, err := New([]string{
		"fibcalc", "-verify", luccPath, "-compare-cert", lucasCertPath, "-machine",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(verify lucc): %v", err)
	}
	if code := verifyApp.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(verify lucc) code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "VERIFIED_END_TO_END") || !strings.Contains(stdout.String(), "CERT_COMPARE: MATCH") {
		t.Fatalf("unexpected verify output:\n%s", stdout.String())
	}

	// 2. -algo all -sequence pair with -format bin -o .pair -cert-out .cert.json
	pairPath := filepath.Join(dir, "p93.pair")
	pairCertPath := filepath.Join(dir, "p93.cert.json")
	stdout.Reset()
	stderr.Reset()
	pairApp, err := New([]string{
		"fibcalc", "-n", "93", "-algo", "all", "-sequence", "pair",
		"-format", "bin", "-o", pairPath, "-cert-out", pairCertPath, "-machine", "-c",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(pair): %v", err)
	}
	if code := pairApp.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(pair) code=%d stderr=%s", code, stderr.String())
	}

	// Verify pair binary against pair cert.
	stdout.Reset()
	stderr.Reset()
	verifyPairApp, err := New([]string{
		"fibcalc", "-verify", pairPath, "-compare-cert", pairCertPath, "-machine",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(verify pair): %v", err)
	}
	if code := verifyPairApp.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(verify pair) code=%d stderr=%s", code, stderr.String())
	}

	// 3. Cross-sequence -compare-cert (fib cert vs lucas cert) MUST return ExitErrorMismatch (3).
	fibCertPath := filepath.Join(dir, "f93.cert.json")
	stdout.Reset()
	stderr.Reset()
	fibApp, err := New([]string{
		"fibcalc", "-n", "93", "-algo", "fast", "-cert-out", fibCertPath, "-q",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(fib): %v", err)
	}
	if code := fibApp.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(fib) code=%d stderr=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	crossApp, err := New([]string{
		"fibcalc", "-verify", lucasCertPath, "-compare-cert", fibCertPath, "-machine",
	}, &stderr)
	if err != nil {
		t.Fatalf("New(cross): %v", err)
	}
	if code := crossApp.Run(ctx, &stdout); code != apperrors.ExitErrorMismatch {
		t.Fatalf("expected ExitErrorMismatch (3) for fib vs lucas compare, got %d", code)
	}

	// 4. Tampered .lucc MUST return ExitErrorMismatch (3).
	tamperedPath := filepath.Join(dir, "tampered.lucc")
	raw, err := os.ReadFile(luccPath)
	if err != nil {
		t.Fatalf("read lucc: %v", err)
	}
	raw[len(raw)-1] ^= 0x01
	if wErr := os.WriteFile(tamperedPath, raw, 0o600); wErr != nil {
		t.Fatalf("write tampered: %v", wErr)
	}
	stdout.Reset()
	stderr.Reset()
	tamperApp, err := New([]string{"fibcalc", "-verify", tamperedPath, "-machine"}, &stderr)
	if err != nil {
		t.Fatalf("New(tamper): %v", err)
	}
	if code := tamperApp.Run(ctx, &stdout); code != apperrors.ExitErrorMismatch {
		t.Fatalf("expected ExitErrorMismatch (3) for tampered .lucc, got %d", code)
	}

	// 5. Invalid -sequence MUST fail config parsing (apperrors.ConfigError).
	stderr.Reset()
	if _, nErr := New([]string{"fibcalc", "-n", "10", "-sequence", "invalid"}, &stderr); nErr == nil {
		t.Fatal("expected error for invalid -sequence")
	}

	// 6. Quiet stdout binary streaming for lucas and pair + -list lucas & pair.
	var binOut bytes.Buffer
	qLucas, err := New([]string{"fibcalc", "-n", "10", "-algo", "fast", "-sequence", "lucas", "-format", "bin", "-q"}, &stderr)
	if err != nil {
		t.Fatalf("New(quiet lucas): %v", err)
	}
	if code := qLucas.Run(ctx, &binOut); code != apperrors.ExitSuccess {
		t.Fatalf("Run(quiet lucas) code=%d", code)
	}
	gotN, gotVal, err := fibc.ReadLucasBigInt(bytes.NewReader(binOut.Bytes()))
	if err != nil || gotN != 10 || gotVal.Int64() != 123 {
		t.Fatalf("quiet lucas bin = (%d, %v, %v), want (10, 123)", gotN, gotVal, err)
	}

	var listBin bytes.Buffer
	listLucas, err := New([]string{"fibcalc", "-list", "0..5", "-sequence", "lucas", "-format", "bin", "-q"}, &stderr)
	if err != nil {
		t.Fatalf("New(list lucas): %v", err)
	}
	if code := listLucas.Run(ctx, &listBin); code != apperrors.ExitSuccess {
		t.Fatalf("Run(list lucas) code=%d", code)
	}
	cnt, err := fibc.InspectLucasFrameStream(bytes.NewReader(listBin.Bytes()), nil, nil)
	if err != nil || cnt != 6 {
		t.Fatalf("list lucas frames = %d, err=%v", cnt, err)
	}

	var listPairOut bytes.Buffer
	listPair, err := New([]string{"fibcalc", "-list", "0..3", "-sequence", "pair", "-format", "bin", "-q"}, &stderr)
	if err != nil {
		t.Fatalf("New(list pair): %v", err)
	}
	if code := listPair.Run(ctx, &listPairOut); code != apperrors.ExitSuccess {
		t.Fatalf("Run(list pair) code=%d", code)
	}
	pairFrames, err := fibc.InspectMixedFrameStream(bytes.NewReader(listPairOut.Bytes()), nil, nil)
	if err != nil || pairFrames != 8 {
		t.Fatalf("list pair frames = %d, err=%v (want 8)", pairFrames, err)
	}

	// List pair to file + sci format.
	listPairFile := filepath.Join(dir, "list_pair.sci")
	stdout.Reset()
	listPairFileApp, err := New([]string{"fibcalc", "-list", "0,1,2,10", "-sequence", "pair", "-format", "sci", "-o", listPairFile, "-q"}, &stderr)
	if err != nil {
		t.Fatalf("New(list pair file): %v", err)
	}
	if code := listPairFileApp.Run(ctx, &stdout); code != apperrors.ExitSuccess {
		t.Fatalf("Run(list pair file) code=%d", code)
	}
	listSciBytes, err := os.ReadFile(listPairFile)
	if err != nil || len(strings.Split(strings.TrimSpace(string(listSciBytes)), "\n")) != 8 {
		t.Fatalf("unexpected pair sci file: %q err=%v", string(listSciBytes), err)
	}
}
