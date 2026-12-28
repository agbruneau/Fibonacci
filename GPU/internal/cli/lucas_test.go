package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func TestCLILucasAndPairCalcListVerifyPlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmpDir := t.TempDir()

	// 1. Auto-format bin inference for -o *.lucc in lucas mode, and rejection of -o *.fibc in lucas mode without --format bin.
	cmdLucc, err := ParseArgs([]string{"calc", "93", "--sequence", "lucas", "-o", "l93.lucc"})
	if err != nil || cmdLucc.Format != "bin" || cmdLucc.Sequence != "lucas" {
		t.Fatalf("ParseArgs lucas -o l93.lucc failed: cmd=%+v err=%v", cmdLucc, err)
	}
	if _, pErr := ParseArgs([]string{"calc", "93", "--sequence", "lucas", "-o", "l93.fibc"}); pErr == nil {
		t.Error("expected error when lucas -o ends in .fibc without --format bin")
	}
	if _, pErr := ParseArgs([]string{"calc", "10", "--sequence", "invalid"}); pErr == nil {
		t.Error("expected error for invalid --sequence")
	}

	// 2. Plan --sequence lucas & pair.
	var planOut, planErr bytes.Buffer
	if code := Run(ctx, []string{"plan", "93", "--sequence", "lucas", "--json"}, &planOut, &planErr); code != ExitOK {
		t.Fatalf("plan lucas 93 failed (%d): %s", code, planErr.String())
	}
	if !strings.Contains(planOut.String(), `"sequence": "lucas"`) {
		t.Errorf("expected sequence lucas in plan JSON: %s", planOut.String())
	}

	// 3. Calc --sequence lucas (bin + cert v1.2 + Ed25519 + Merkle) -> verify .lucc AND .cert.json.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	privPath := filepath.Join(tmpDir, "priv.key")
	pubPath := filepath.Join(tmpDir, "pub.key")
	if err := os.WriteFile(privPath, []byte(hex.EncodeToString(priv)), 0o600); err != nil {
		t.Fatalf("write priv.key: %v", err)
	}
	if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)), 0o600); err != nil {
		t.Fatalf("write pub.key: %v", err)
	}

	luccPath := filepath.Join(tmpDir, "lucas_1000.lucc")
	certPath := filepath.Join(tmpDir, "lucas_1000.cert.json")
	var out, errBuf bytes.Buffer
	code := Run(ctx, []string{
		"calc", "1000", "--sequence", "lucas", "-o", luccPath,
		"--cert-out", certPath, "--merkle-chunk", "1M", "--sign-key", privPath, "--json",
	}, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("calc lucas 1000 failed (%d): %s", code, errBuf.String())
	}
	var calcRep CalcJSONReport
	if err := json.Unmarshal(out.Bytes(), &calcRep); err != nil {
		t.Fatalf("unmarshal calc lucas JSON: %v", err)
	}
	if calcRep.Sequence != "lucas" || calcRep.Certificate.CertVersion != oracle.CertVersionV12 ||
		calcRep.Certificate.LucasMerkleRootSHA256 == "" || calcRep.Certificate.MerkleRootSHA256 != "" {
		t.Fatalf("unexpected lucas calc report: %+v", calcRep)
	}

	// Verify .lucc binary + Merkle root.
	out.Reset()
	errBuf.Reset()
	code = Run(ctx, []string{
		"verify", luccPath, "--merkle-chunk", "1M",
		"--merkle-root", calcRep.Certificate.LucasMerkleRootSHA256, "--json",
	}, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("verify .lucc failed (%d): %s", code, errBuf.String())
	}
	var verLucc VerifyJSONReport
	if err := json.Unmarshal(out.Bytes(), &verLucc); err != nil {
		t.Fatalf("unmarshal verify .lucc: %v", err)
	}
	if verLucc.TargetKind != "lucc" || verLucc.Sequence != "lucas" || !verLucc.MerkleVerified || verLucc.LUCCSHA256 != calcRep.LUCCSHA256 {
		t.Fatalf("unexpected verify .lucc report: %+v", verLucc)
	}

	// Verify v1.2 .cert.json with Ed25519 pubkey.
	out.Reset()
	errBuf.Reset()
	code = Run(ctx, []string{
		"verify", certPath, "--verify-pubkey", pubPath, "--require-ed25519", "--json",
	}, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("verify v1.2 cert failed (%d): %s", code, errBuf.String())
	}
	var verCert VerifyJSONReport
	if err := json.Unmarshal(out.Bytes(), &verCert); err != nil {
		t.Fatalf("unmarshal verify v1.2 cert: %v", err)
	}
	if verCert.TargetKind != "cert" || verCert.CertVersion != oracle.CertVersionV12 || !verCert.Ed25519Verified {
		t.Fatalf("unexpected verify v1.2 cert report: %+v", verCert)
	}

	// 4. Calc --sequence pair (bin bi-frame FIBC+LUCC + cert v1.2 + Merkle) -> verify bi-frame AND cert.
	pairPath := filepath.Join(tmpDir, "pair_1001.fibc")
	pairCertPath := filepath.Join(tmpDir, "pair_1001.cert.json")
	out.Reset()
	errBuf.Reset()
	code = Run(ctx, []string{
		"calc", "1001", "--sequence", "pair", "-o", pairPath,
		"--cert-out", pairCertPath, "--merkle-chunk", "1M", "--json",
	}, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("calc pair 1001 failed (%d): %s", code, errBuf.String())
	}
	var pairRep CalcJSONReport
	if err := json.Unmarshal(out.Bytes(), &pairRep); err != nil {
		t.Fatalf("unmarshal pair report: %v", err)
	}
	if pairRep.Certificate.MerkleRootSHA256 == "" || pairRep.Certificate.LucasMerkleRootSHA256 == "" {
		t.Fatalf("expected both Merkle roots in pair cert: %+v", pairRep.Certificate)
	}

	out.Reset()
	errBuf.Reset()
	if vCode := Run(ctx, []string{"verify", pairPath, "--json"}, &out, &errBuf); vCode != ExitOK {
		t.Fatalf("verify pair bi-frame failed (%d): %s", vCode, errBuf.String())
	}
	var verPair VerifyJSONReport
	if err := json.Unmarshal(out.Bytes(), &verPair); err != nil {
		t.Fatalf("unmarshal verify pair: %v", err)
	}
	if verPair.TargetKind != "pair" || verPair.Items != 2 || verPair.FIBCSHA256 != pairRep.FIBCSHA256 || verPair.LUCCSHA256 != pairRep.LUCCSHA256 {
		t.Fatalf("unexpected verify pair report: %+v", verPair)
	}

	out.Reset()
	errBuf.Reset()
	if vCode := Run(ctx, []string{"verify", pairCertPath, "--json"}, &out, &errBuf); vCode != ExitOK {
		t.Fatalf("verify pair cert failed (%d): %s", vCode, errBuf.String())
	}

	// 5. Mutated .lucc -> exit 3.
	rawLucc, _ := os.ReadFile(luccPath)
	rawLucc[len(rawLucc)-1] ^= 0x01
	mutLucc := filepath.Join(tmpDir, "mut.lucc")
	_ = os.WriteFile(mutLucc, rawLucc, 0o600)
	if mCode := Run(ctx, []string{"verify", mutLucc}, &out, &errBuf); mCode != ExitVerifyFail {
		t.Errorf("mutated .lucc exit code = %d, want %d", mCode, ExitVerifyFail)
	}

	// 6. List + text outputs (lucas & pair, sci & none).
	for _, args := range [][]string{
		{"calc", "10", "--sequence", "lucas"},
		{"calc", "10", "--sequence", "lucas", "--format", "none"},
		{"calc", "10", "--sequence", "pair"},
		{"calc", "10", "--sequence", "pair", "--format", "none"},
		{"list", "0,10,92,93,200", "--sequence", "lucas", "--merkle-chunk", "1M"},
		{"list", "0,10,92,93,200", "--sequence", "pair", "--merkle-chunk", "1M"},
		{"verify", luccPath},
	} {
		out.Reset()
		errBuf.Reset()
		if rCode := Run(ctx, args, &out, &errBuf); rCode != ExitOK {
			t.Errorf("Run(%v) exit=%d stderr=%s", args, rCode, errBuf.String())
		}
	}

	// 7. Campaign --sequence lucas dry-run + live 1000.
	out.Reset()
	errBuf.Reset()
	campOutDir := filepath.Join(tmpDir, "camp_lucas")
	code = Run(ctx, []string{
		"campaign", "--sequence", "lucas", "--steps", "1000", "--out-dir", campOutDir, "--json",
	}, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("campaign lucas failed (%d): %s", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(campOutDir, "lucas_1000.cert.json")); err != nil {
		t.Errorf("expected lucas_1000.cert.json in campaign out-dir: %v", err)
	}
}
