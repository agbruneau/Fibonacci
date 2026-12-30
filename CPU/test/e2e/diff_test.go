package e2e_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

type certSnapshot struct {
	CertVersion           string   `json:"cert_version"`
	Sequence              string   `json:"sequence"`
	N                     uint64   `json:"n"`
	Bitlen                uint64   `json:"bitlen"`
	Limbs                 uint64   `json:"limbs"`
	FIBCSHA256            string   `json:"fibc_sha256"`
	BoundarySHA256        string   `json:"boundary_sha256"`
	LowLimbs              []uint64 `json:"low_limbs"`
	TopLimbs              []uint64 `json:"top_limbs"`
	Sci                   string   `json:"sci"`
	SciPrecision          int      `json:"sci_precision"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256"`
	LucasBitlen           uint64   `json:"lucas_bitlen"`
	LucasLimbs            uint64   `json:"lucas_limbs"`
	LUCCSHA256            string   `json:"lucc_sha256"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs"`
	LucasSci              string   `json:"lucas_sci"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256"`
}

func runDiffBin(t *testing.T, bin string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode()
	}
	t.Fatalf("exec %s %v: %v\nstderr=%s", bin, args, err, errBuf.String())
	return "", "", -1
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("hash %s: %v", path, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func decodeSnapshot(t *testing.T, path string) certSnapshot {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cert %s: %v", path, err)
	}
	var s certSnapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal cert %s: %v", path, err)
	}
	return s
}

func assertCertSnapshotsEqual(t *testing.T, label string, ref, got certSnapshot) {
	t.Helper()
	if ref.CertVersion != got.CertVersion || ref.Sequence != got.Sequence || ref.N != got.N {
		t.Fatalf("%s metadata mismatch: ref=(%s,%s,%d) got=(%s,%s,%d)",
			label, ref.CertVersion, ref.Sequence, ref.N, got.CertVersion, got.Sequence, got.N)
	}
	if ref.Bitlen != got.Bitlen || ref.Limbs != got.Limbs ||
		ref.FIBCSHA256 != got.FIBCSHA256 || ref.BoundarySHA256 != got.BoundarySHA256 ||
		ref.MerkleRootSHA256 != got.MerkleRootSHA256 || ref.Sci != got.Sci ||
		!slices.Equal(ref.LowLimbs, got.LowLimbs) || !slices.Equal(ref.TopLimbs, got.TopLimbs) {
		t.Fatalf("%s Fib fields mismatch:\nref=%+v\ngot=%+v", label, ref, got)
	}
	if ref.LucasBitlen != got.LucasBitlen || ref.LucasLimbs != got.LucasLimbs ||
		ref.LUCCSHA256 != got.LUCCSHA256 || ref.LucasBoundarySHA256 != got.LucasBoundarySHA256 ||
		ref.LucasMerkleRootSHA256 != got.LucasMerkleRootSHA256 || ref.LucasSci != got.LucasSci ||
		!slices.Equal(ref.LucasLowLimbs, got.LucasLowLimbs) || !slices.Equal(ref.LucasTopLimbs, got.LucasTopLimbs) {
		t.Fatalf("%s Lucas fields mismatch:\nref=%+v\ngot=%+v", label, ref, got)
	}
}

func TestDiffParityAndCrossCert(t *testing.T) {
	skipShort(t)
	refBin := os.Getenv("FIBCALC_REF_BIN")
	if refBin == "" {
		t.Skip("FIBCALC_REF_BIN not set; skipping differential CPU/ vs CPU_new/ tests")
	}
	newBin := buildBinary(t)

	t.Run("Matrix13x3x3Parity", func(t *testing.T) {
		indices := []uint64{
			0, 1, 2, 3, 92, 93, 94, 100, 1000,
			100_000, 1_000_000, 10_000_000, 100_000_000,
		}
		seqs := []string{"fib", "lucas", "pair"}
		algos := []string{"fast", "matrix", "all"}

		workDir := t.TempDir()
		for _, n := range indices {
			for _, seq := range seqs {
				for _, algo := range algos {
					name := fmt.Sprintf("N=%d/seq=%s/algo=%s", n, seq, algo)
					t.Run(name, func(t *testing.T) {
						refBinOut := filepath.Join(workDir, fmt.Sprintf("ref_%d_%s_%s.bin", n, seq, algo))
						newBinOut := filepath.Join(workDir, fmt.Sprintf("new_%d_%s_%s.bin", n, seq, algo))
						refCert := filepath.Join(workDir, fmt.Sprintf("ref_%d_%s_%s.json", n, seq, algo))
						newCert := filepath.Join(workDir, fmt.Sprintf("new_%d_%s_%s.json", n, seq, algo))
						defer func() {
							_ = os.Remove(refBinOut)
							_ = os.Remove(newBinOut)
							_ = os.Remove(refCert)
							_ = os.Remove(newCert)
						}()

						nStr := fmt.Sprintf("%d", n)
						_, refErr, refCode := runDiffBin(t, refBin,
							"-n", nStr, "-sequence", seq, "-algo", algo,
							"-format", "bin", "-o", refBinOut, "-cert-out", refCert, "-merkle-chunk", "16M", "-q",
						)
						if refCode != 0 {
							t.Fatalf("refBin failed: code=%d stderr=%s", refCode, refErr)
						}
						_, newErr, newCode := runDiffBin(t, newBin,
							"-n", nStr, "-sequence", seq, "-algo", algo,
							"-format", "bin", "-o", newBinOut, "-cert-out", newCert, "-merkle-chunk", "16M", "-q",
						)
						if newCode != 0 {
							t.Fatalf("newBin failed: code=%d stderr=%s", newCode, newErr)
						}

						refHash := sha256File(t, refBinOut)
						newHash := sha256File(t, newBinOut)
						if refHash != newHash {
							t.Fatalf("%s binary SHA-256 mismatch: ref=%s new=%s", name, refHash, newHash)
						}
						assertCertSnapshotsEqual(t, name, decodeSnapshot(t, refCert), decodeSnapshot(t, newCert))
					})
				}
			}
		}
	})

	t.Run("SciPrecisionAndListRangeParity", func(t *testing.T) {
		for _, n := range []string{"0", "1", "92", "93", "94", "1000", "1000000", "100000000"} {
			for _, seq := range []string{"fib", "lucas", "pair"} {
				for _, prec := range []string{"1", "7", "17", "34"} {
					refOut, refErr, refCode := runDiffBin(t, refBin, "-n", n, "-sequence", seq, "-algo", "fast", "-format", "sci", "-precision", prec, "-q")
					newOut, newErr, newCode := runDiffBin(t, newBin, "-n", n, "-sequence", seq, "-algo", "fast", "-format", "sci", "-precision", prec, "-q")
					if refCode != 0 || newCode != 0 {
						t.Fatalf("sci N=%s seq=%s P=%s failed: ref=(%d,%s) new=(%d,%s)", n, seq, prec, refCode, refErr, newCode, newErr)
					}
					if refOut != newOut {
						t.Fatalf("sci N=%s seq=%s P=%s mismatch: ref=%q new=%q", n, seq, prec, refOut, newOut)
					}
				}
			}
		}

		tmpDir := t.TempDir()
		listCases := [][]string{
			{"-list", "0..20", "-sequence", "fib", "-format", "sci", "-precision", "17", "-q"},
			{"-list", "0,10,93,94,1000", "-sequence", "pair", "-format", "sci", "-precision", "7", "-q"},
			{"-range", "90..95", "-sequence", "lucas", "-format", "sci", "-precision", "34", "-q"},
		}
		for i, args := range listCases {
			refOut, refErr, refCode := runDiffBin(t, refBin, args...)
			newOut, newErr, newCode := runDiffBin(t, newBin, args...)
			if refCode != 0 || newCode != 0 {
				t.Fatalf("list case %d failed: ref=(%d,%s) new=(%d,%s)", i, refCode, refErr, newCode, newErr)
			}
			if refOut != newOut {
				t.Fatalf("list case %d sci mismatch:\nref=%q\nnew=%q", i, refOut, newOut)
			}
		}

		refListBin := filepath.Join(tmpDir, "ref_list.bin")
		newListBin := filepath.Join(tmpDir, "new_list.bin")
		_, refErr, refCode := runDiffBin(t, refBin, "-list", "0,10,93,94,1000", "-sequence", "pair", "-format", "bin", "-o", refListBin, "-q")
		_, newErr, newCode := runDiffBin(t, newBin, "-list", "0,10,93,94,1000", "-sequence", "pair", "-format", "bin", "-o", newListBin, "-q")
		if refCode != 0 || newCode != 0 {
			t.Fatalf("list bin failed: ref=(%d,%s) new=(%d,%s)", refCode, refErr, newCode, newErr)
		}
		if sha256File(t, refListBin) != sha256File(t, newListBin) {
			t.Fatal("list pair bin SHA-256 mismatch")
		}
	})

	t.Run("FixedReferenceJSONAndEd25519", func(t *testing.T) {
		dir := t.TempDir()
		pubPath := filepath.Join(dir, "legacy.pub")
		if err := os.WriteFile(pubPath, []byte(diffLegacyPubHex), 0o600); err != nil {
			t.Fatalf("write legacy pub: %v", err)
		}

		vectors := map[string]string{
			"v11_fib":   diffLegacyV11F1000JSON,
			"v12_lucas": diffLegacyV12LucasJSON,
			"v12_pair":  diffLegacyV12PairJSON,
		}
		for label, payload := range vectors {
			certPath := filepath.Join(dir, label+".json")
			if err := os.WriteFile(certPath, []byte(payload), 0o600); err != nil {
				t.Fatalf("write %s: %v", label, err)
			}
			for _, bin := range []string{refBin, newBin} {
				out, errOut, code := runDiffBin(t, bin, "-verify", certPath, "-verify-pubkey", pubPath, "-require-ed25519")
				if code != 0 || !containsAll(out, "CERT_CONSISTENT_NOT_E2E_PROOF:", "ed25519_verified=true") {
					t.Fatalf("%s verify %s failed: code=%d out=%s stderr=%s", bin, label, code, out, errOut)
				}
			}
		}
	})

	t.Run("BidirectionalCrossCert", func(t *testing.T) {
		dir := t.TempDir()
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		privPath := filepath.Join(dir, "cross.key")
		pubPath := filepath.Join(dir, "cross.pub")
		if wErr := os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())), 0o600); wErr != nil {
			t.Fatalf("write priv key: %v", wErr)
		}
		if wErr := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)), 0o600); wErr != nil {
			t.Fatalf("write pub key: %v", wErr)
		}

		for _, seq := range []string{"fib", "lucas", "pair"} {
			refArtifact := filepath.Join(dir, "ref_"+seq+".bin")
			refCert := filepath.Join(dir, "ref_"+seq+".cert.json")
			newArtifact := filepath.Join(dir, "new_"+seq+".bin")
			newCert := filepath.Join(dir, "new_"+seq+".cert.json")

			_, refErr, refCode := runDiffBin(t, refBin,
				"-n", "10000", "-sequence", seq, "-algo", "fast",
				"-format", "bin", "-o", refArtifact, "-cert-out", refCert,
				"-sign-key", privPath, "-merkle-chunk", "16M", "-precision", "34", "-q",
			)
			if refCode != 0 {
				t.Fatalf("refBin emit %s failed: code=%d stderr=%s", seq, refCode, refErr)
			}

			_, newErr, newCode := runDiffBin(t, newBin,
				"-n", "10000", "-sequence", seq, "-algo", "matrix",
				"-format", "bin", "-o", newArtifact, "-cert-out", newCert,
				"-sign-key", privPath, "-merkle-chunk", "16M", "-precision", "34", "-q",
			)
			if newCode != 0 {
				t.Fatalf("newBin emit %s failed: code=%d stderr=%s", seq, newCode, newErr)
			}

			// CPU_new verifies and compares CPU/ artifact + cert.
			out, errOut, code := runDiffBin(t, newBin,
				"-verify", refArtifact, "-merkle-chunk", "16M",
				"-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", refCert,
			)
			if code != 0 || !containsAll(out, "VERIFIED_END_TO_END:", "CERT_COMPARE: MATCH") {
				t.Fatalf("newBin cross-verify %s failed: code=%d out=%s stderr=%s", seq, code, out, errOut)
			}

			// CPU/ verifies and compares CPU_new/ artifact + cert.
			out, errOut, code = runDiffBin(t, refBin,
				"-verify", newArtifact, "-merkle-chunk", "16M",
				"-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", newCert,
			)
			if code != 0 || !containsAll(out, "VERIFIED_END_TO_END:", "CERT_COMPARE: MATCH") {
				t.Fatalf("refBin cross-verify %s failed: code=%d out=%s stderr=%s", seq, code, out, errOut)
			}

			// Cross-compare between CPU/ cert and CPU_new/ cert -> MATCH (with Ed25519 verification).
			out, errOut, code = runDiffBin(t, newBin, "-verify", newCert, "-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", refCert)
			if code != 0 || !containsAll(out, "CERT_CONSISTENT_NOT_E2E_PROOF:", "ed25519_verified=true", "CERT_COMPARE: MATCH") {
				t.Fatalf("newBin cert-to-cert compare %s failed: code=%d out=%s stderr=%s", seq, code, out, errOut)
			}
			out, errOut, code = runDiffBin(t, refBin, "-verify", refCert, "-verify-pubkey", pubPath, "-require-ed25519", "-compare-cert", newCert)
			if code != 0 || !containsAll(out, "CERT_CONSISTENT_NOT_E2E_PROOF:", "ed25519_verified=true", "CERT_COMPARE: MATCH") {
				t.Fatalf("refBin cert-to-cert compare %s failed: code=%d out=%s stderr=%s", seq, code, out, errOut)
			}
		}
	})
}

func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if !bytes.Contains([]byte(haystack), []byte(needle)) {
			return false
		}
	}
	return true
}

const (
	diffLegacyPubHex = "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664"

	diffLegacyV11F1000JSON = `{
  "cert_version": "titancert-v1.1",
  "protocol_version": 4,
  "engine": "fibcalc-fast-doubling",
  "regime": "CPU",
  "n": 1000,
  "bitlen": 694,
  "limbs": 11,
  "fibc_sha256": "d59ab41eca38bdd863e422d19a764aacaf25757367951140454d5f56bcf5a66b",
  "boundary_sha256": "4429662ab1b12965b41612289231f2ca45673c4476596b79b3c271ac7e574548",
  "low_limbs": [
    817770325994397771,5516466794786742215,662231354435186987,3329585264503644336,
    2884134661581877441,8288363948632357276,13157175199224117635,8249032568704518803
  ],
  "top_limbs": [
    3329585264503644336,2884134661581877441,8288363948632357276,13157175199224117635,
    8249032568704518803,12747505868792900890,6283290113689269178,9527040750744258
  ],
  "sci": "4.346656e+208",
  "sci_precision": 7,
  "parent_cassini_ok": true,
  "step_mod_ok": true,
  "challenge_primes": [
    8892608244525645323,8266576299435134587,8069929339990301621,5289395737038402529,
    7487267003320184057,5855755735591381657,5866459910183942029,6588411586460869807,
    5745657408769769033,8300232310844441647,5283151337721485089,4614661761795830071,
    6389445098729793799,4836687833507925641,5747473084987209769,6700397175359380411
  ],
  "residues": [
    1196799769211211528,5935857702187468087,2200517192139669773,512616430863290734,
    4966882178778565466,1004069628279956835,2213064181811483727,5547800175036044082,
    3135918738836246093,7731395723014505515,4628837378096489867,2850436260615422682,
    5660125101506899351,1888378006498704532,5328321817891820010,717551832075375350
  ],
  "peak_disk_bytes": 0,
  "ram_peak_bytes": 12208376,
  "elapsed_ms": 0,
  "local_cu_cost": 0,
  "merkle_chunk_bytes": 16777216,
  "merkle_root_sha256": "b1152f00f76e980d75743d1fa43b17e9118b2e1a18bf31f2d18d5cc7e3edd2a4",
  "cert_sha256": "019655cc35503a1c435cec47a5013952a710958594bd41960a5f4c71c2a38961",
  "ed25519_pubkey": "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664",
  "ed25519_sig": "8c48ece0303980f93915536ab6a1c88863a69d1abc766f61f493bd072c648936c4f543eaf6ce4e878f1c4d3853d9df4633ccfc118fc1ab596db3521061eab503"
}`

	diffLegacyV12LucasJSON = `{
  "cert_version": "titancert-v1.2",
  "protocol_version": 4,
  "engine": "fibcalc-fast-doubling",
  "regime": "CPU",
  "n": 1000,
  "sci_precision": 15,
  "parent_cassini_ok": true,
  "step_mod_ok": true,
  "challenge_primes": [
    5755787278389314021,6091366109755439609,5354160440988021413,5580819289283466653,
    9115829136309037217,8764284496962103607,8497041419248968281,5080021668386112611,
    8393644301880772799,5039457985236865699,8878491553322119853,7650583912733343181,
    7618673043689133011,5237984761636511777,6558428264648231303,6222892686076277857
  ],
  "peak_disk_bytes": 0,
  "ram_peak_bytes": 8276216,
  "elapsed_ms": 0,
  "local_cu_cost": 0,
  "merkle_chunk_bytes": 16777216,
  "cert_sha256": "afbef887b9f743357b06283e8d68a5fb15707e8b1db499c0a3227191fad79367",
  "ed25519_pubkey": "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664",
  "ed25519_sig": "be22142d74079d8e6e76c5a4b17390c431b8048f792f06e140b463ffcf3e22af01aa8ed690ba4544e49d96e746bad44094619de23f658879d373cb630ecb7709",
  "sequence": "lucas",
  "lucas_bitlen": 695,
  "lucas_limbs": 11,
  "lucc_sha256": "9739670be9defa20d8b2dd1eb8b02ec02cf708b04d6390aa67f6213523fcbf6c",
  "lucas_boundary_sha256": "047acdb06d88883bfc1cec7445ce58265892185492462fb2d4ec3c3a12dbe9e6",
  "lucas_low_limbs": [
    17341359805086458255,7217239613790186359,4711657654458673604,2642005138955517350,
    13678366164309720788,15130163559349727366,13960637193294615171,4573881131854804332
  ],
  "lucas_top_limbs": [
    2642005138955517350,13678366164309720788,15130163559349727366,13960637193294615171,
    4573881131854804332,14036707056581168384,14693993953575620017,21303110743074791
  ],
  "lucas_sci": "9.71941777359082e+208",
  "lucas_residues": [
    2599484697685851372,3399475667031351121,3760722673013831999,4278052216304375748,
    8381635089691003934,5686978293730428452,131665821801119243,1387005406398845543,
    2821545869560870698,1894100109473291492,3789704885118065524,3161712702589167791,
    1962322871639181772,2905562017934196718,1336754237624652532,4614319197858261669
  ],
  "lucas_merkle_root_sha256": "7ad0a261200f95e65cf97f48fe9eda891e738c9b21cfa467a0be9b3c76d47269",
  "lucas_identity_ok": true
}`

	diffLegacyV12PairJSON = `{
  "cert_version": "titancert-v1.2",
  "protocol_version": 4,
  "engine": "fibcalc-matrix-exponentiation",
  "regime": "CPU",
  "n": 1000,
  "bitlen": 694,
  "limbs": 11,
  "fibc_sha256": "d59ab41eca38bdd863e422d19a764aacaf25757367951140454d5f56bcf5a66b",
  "boundary_sha256": "4429662ab1b12965b41612289231f2ca45673c4476596b79b3c271ac7e574548",
  "low_limbs": [
    817770325994397771,5516466794786742215,662231354435186987,3329585264503644336,
    2884134661581877441,8288363948632357276,13157175199224117635,8249032568704518803
  ],
  "top_limbs": [
    3329585264503644336,2884134661581877441,8288363948632357276,13157175199224117635,
    8249032568704518803,12747505868792900890,6283290113689269178,9527040750744258
  ],
  "sci": "4.346655768693745643568852767504063e+208",
  "sci_precision": 34,
  "parent_cassini_ok": true,
  "step_mod_ok": true,
  "challenge_primes": [
    5671167872166235181,5906578774584292843,7059879328549893413,7008246260395479091,
    5439307318955270473,8164862002824035227,8887172550434432459,8999714308445745463,
    6596215284846544831,5463731176144664651,4780957839015505681,8357057036527062541,
    5669275000674387551,6522275084280013951,8396655984686810041,4681986476242598711
  ],
  "residues": [
    4533160149531241690,80331433868615517,3165338390152442118,6740074562576021088,
    3565711032395150878,4946027306329722432,1057377476858377016,1417308863513145708,
    6367544032388162577,4211084753004677471,1516323321460116795,4047872985214000430,
    934268494865978355,5038410089169980189,6622222700869767085,2932069954811982168
  ],
  "peak_disk_bytes": 0,
  "ram_peak_bytes": 8276216,
  "elapsed_ms": 0,
  "local_cu_cost": 0,
  "merkle_chunk_bytes": 16777216,
  "merkle_root_sha256": "b1152f00f76e980d75743d1fa43b17e9118b2e1a18bf31f2d18d5cc7e3edd2a4",
  "cert_sha256": "f0fa1b007348b0c9ca390dda3de99c78f66c1140060648101a58c66a9789da3b",
  "ed25519_pubkey": "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664",
  "ed25519_sig": "c9acebf45918ec061cb29e7f867cc4efb8d012da57c5353fae7420dbb4dd7f8dd25c6b5a9ab45456b47dfe7f48ee5c4c606a3057a9f0d2b7655c569fcc39e90a",
  "sequence": "pair",
  "lucas_bitlen": 695,
  "lucas_limbs": 11,
  "lucc_sha256": "9739670be9defa20d8b2dd1eb8b02ec02cf708b04d6390aa67f6213523fcbf6c",
  "lucas_boundary_sha256": "047acdb06d88883bfc1cec7445ce58265892185492462fb2d4ec3c3a12dbe9e6",
  "lucas_low_limbs": [
    17341359805086458255,7217239613790186359,4711657654458673604,2642005138955517350,
    13678366164309720788,15130163559349727366,13960637193294615171,4573881131854804332
  ],
  "lucas_top_limbs": [
    2642005138955517350,13678366164309720788,15130163559349727366,13960637193294615171,
    4573881131854804332,14036707056581168384,14693993953575620017,21303110743074791
  ],
  "lucas_sci": "9.719417773590817520798198207932647e+208",
  "lucas_residues": [
    2767505093218237026,3530726333679264547,796201971268186011,2334744972671820459,
    1024516599243590874,1929470877895754522,4255781645684178305,118272718923879893,
    2446055142424939100,112273555884616584,3144453467009454894,4136872044082514816,
    871771949466272918,4404359027830339733,6069555394851271356,4576257385966252412
  ],
  "lucas_merkle_root_sha256": "7ad0a261200f95e65cf97f48fe9eda891e738c9b21cfa467a0be9b3c76d47269",
  "lucas_identity_ok": true
}`
)
