package cert

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

// Frozen JSON vectors emitted by legacy CPU/cmd/fibcalc for wire parity verification.
const (
	legacyCPUF0V11JSON = `{
  "cert_version": "titancert-v1.1",
  "protocol_version": 4,
  "engine": "fibcalc-fast-doubling",
  "regime": "CPU",
  "n": 0,
  "bitlen": 0,
  "limbs": 0,
  "fibc_sha256": "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a",
  "boundary_sha256": "2a28e4394411e337232963898f4f1eb0db4ea187df6db54fccd6dedc220cc74a",
  "low_limbs": [],
  "top_limbs": [],
  "sci": "0",
  "sci_precision": 7,
  "parent_cassini_ok": true,
  "step_mod_ok": true,
  "challenge_primes": [
    5544856797575552279,8160347232901310101,6731015595023826901,5292868170622446559,
    5727767434458250537,6771890825068469329,7534462294570665143,6526243001697634181,
    4842012801173088071,7718129535793108763,5241107865948691871,6595498329273568103,
    8914413431338914203,7227280830647127347,7138891118691929573,6461230433542627417
  ],
  "residues": [0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],
  "peak_disk_bytes": 0,
  "ram_peak_bytes": 8276216,
  "elapsed_ms": 0,
  "local_cu_cost": 0,
  "merkle_chunk_bytes": 16777216,
  "merkle_root_sha256": "2957da519220cf15ffdd3e8f8ce591a17dd8bdc90969c5084ec1c6ea2c75f1a1",
  "cert_sha256": "187d5bcd8f08ea66a3a0aff90bebe3f9c51483e08afc0160e26b9dbdd8f9fd86"
}`

	legacyCPUV11F1000JSON = `{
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

	legacyCPUV12LucasJSON = `{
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

	legacyCPUV12PairJSON = `{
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

func TestComputeSHA256ParityWithCPU(t *testing.T) {
	t.Parallel()

	pubHex := "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664"
	pubBytes, _ := hex.DecodeString(pubHex)
	pub := ed25519.PublicKey(pubBytes)

	// Convert F(0) v1.1 vector to v1 to also cover v1 digest parity with bitlen=0, limbs=0.
	c0, err := DecodeJSON([]byte(legacyCPUF0V11JSON))
	if err != nil {
		t.Fatalf("DecodeJSON(f0): %v", err)
	}
	v1F0 := &TitanCertificate{
		CertVersion:     VersionV1,
		ProtocolVersion: c0.ProtocolVersion,
		Engine:          c0.Engine,
		Regime:          c0.Regime,
		N:               c0.N,
		Bitlen:          c0.Bitlen,
		Limbs:           c0.Limbs,
		FIBCSHA256:      c0.FIBCSHA256,
		BoundarySHA256:  c0.BoundarySHA256,
		LowLimbs:        c0.LowLimbs,
		TopLimbs:        c0.TopLimbs,
		Sci:             c0.Sci,
		SciPrecision:    c0.SciPrecision,
		ParentCassiniOK: c0.ParentCassiniOK,
		StepModOK:       c0.StepModOK,
		ChallengePrimes: c0.ChallengePrimes,
		Residues:        c0.Residues,
	}
	if sErr := Seal(v1F0); sErr != nil {
		t.Fatalf("Seal(v1F0): %v", sErr)
	}
	rawV1F0, err := EncodeJSON(v1F0)
	if err != nil {
		t.Fatalf("EncodeJSON(v1F0): %v", err)
	}
	if !strings.Contains(string(rawV1F0), `"bitlen":0`) || !strings.Contains(string(rawV1F0), `"limbs":0`) {
		t.Fatalf("v1 F(0) JSON missing bitlen:0/limbs:0: %s", rawV1F0)
	}
	if err := Verify(v1F0, VerifyOptions{}); err != nil {
		t.Fatalf("Verify(v1F0): %v", err)
	}

	vectors := []struct {
		name      string
		raw       string
		requireEd bool
	}{
		{"v1.1_F0", legacyCPUF0V11JSON, false},
		{"v1.1_F1000", legacyCPUV11F1000JSON, true},
		{"v1.2_lucas_L1000", legacyCPUV12LucasJSON, true},
		{"v1.2_pair_1000", legacyCPUV12PairJSON, true},
	}
	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, err := DecodeJSON([]byte(tc.raw))
			if err != nil {
				t.Fatalf("DecodeJSON: %v", err)
			}
			gotDigest, err := ComputeSHA256(c)
			if err != nil {
				t.Fatalf("ComputeSHA256: %v", err)
			}
			if gotDigest != c.CertSHA256 {
				t.Fatalf("ComputeSHA256 = %s, want %s", gotDigest, c.CertSHA256)
			}
			opts := VerifyOptions{}
			if tc.requireEd {
				opts.ExpectedEd25519Pubkey = pub
				opts.RequireEd25519 = true
			}
			if vErr := Verify(c, opts); vErr != nil {
				t.Fatalf("Verify: %v", vErr)
			}
			// Roundtrip EncodeJSON -> DecodeJSON preserves wire format and key separation.
			encoded, err := EncodeJSON(c)
			if err != nil {
				t.Fatalf("EncodeJSON: %v", err)
			}
			decoded, err := DecodeJSON(encoded)
			if err != nil {
				t.Fatalf("DecodeJSON(roundtrip): %v", err)
			}
			if err := Verify(decoded, opts); err != nil {
				t.Fatalf("Verify(roundtrip): %v", err)
			}
		})
	}
}

func TestSchemaStrictJSONRejections(t *testing.T) {
	t.Parallel()

	if _, err := DecodeJSON(make([]byte, MaxFileBytes+1)); err == nil {
		t.Error("expected MaxFileBytes rejection")
	}
	if _, err := DecodeJSON([]byte(`{"unknown_field":1}`)); err == nil {
		t.Error("expected unknown field rejection")
	}

	c11, err := DecodeJSON([]byte(legacyCPUV11F1000JSON))
	if err != nil {
		t.Fatalf("DecodeJSON(v1.1): %v", err)
	}
	rawV11, _ := EncodeJSON(c11)
	if _, dErr := DecodeJSON(append(rawV11, []byte(` {}`)...)); dErr == nil {
		t.Error("expected trailing JSON token rejection")
	}

	// Compact EncodeJSON limits: 4096 B for v1/v1.1/v1.2 lucas, 6144 B for v1.2 pair.
	oversizedV11 := *c11
	oversizedV11.Engine = strings.Repeat("x", MaxJSONBytes)
	if _, eErr := EncodeJSON(&oversizedV11); eErr == nil {
		t.Error("expected MaxJSONBytes rejection for v1.1")
	}

	cLucas, _ := DecodeJSON([]byte(legacyCPUV12LucasJSON))
	oversizedLucas := *cLucas
	oversizedLucas.Engine = strings.Repeat("x", MaxJSONBytes)
	if _, eErr := EncodeJSON(&oversizedLucas); eErr == nil {
		t.Error("expected MaxJSONBytes rejection for v1.2 lucas")
	}

	cPair, _ := DecodeJSON([]byte(legacyCPUV12PairJSON))
	midPair := *cPair
	midPair.Engine = strings.Repeat("y", 2200)
	midRaw, err := EncodeJSON(&midPair)
	if err != nil {
		t.Fatalf("expected pair cert ~5 KiB <= 6144 to pass, got: %v", err)
	}
	if len(midRaw) <= MaxJSONBytes || len(midRaw) > MaxPairJSONBytes {
		t.Fatalf("unexpected pair cert size %d", len(midRaw))
	}
	oversizedPair := *cPair
	oversizedPair.Engine = strings.Repeat("z", MaxPairJSONBytes)
	if _, err := EncodeJSON(&oversizedPair); err == nil {
		t.Error("expected MaxPairJSONBytes rejection for v1.2 pair")
	}

	// Reject every one of the 9 Fibonacci keys inside v1.2 lucas JSON.
	rawLucas, _ := EncodeJSON(cLucas)
	for _, fibKey := range fibOnlyJSONKeys {
		var m map[string]any
		_ = json.Unmarshal(rawLucas, &m)
		switch fibKey {
		case "bitlen", "limbs":
			m[fibKey] = 0
		case "low_limbs", "top_limbs", "residues":
			m[fibKey] = []uint64{}
		default:
			m[fibKey] = ""
		}
		bad, _ := json.Marshal(m)
		if _, err := DecodeJSON(bad); err == nil {
			t.Errorf("expected DecodeJSON to reject fib key %q in v1.2 lucas", fibKey)
		}
	}

	// Reject every one of the 11 v1.2 keys inside v1.1 (and v1) JSON.
	for _, v12Key := range v12OnlyJSONKeys {
		var m map[string]any
		_ = json.Unmarshal(rawV11, &m)
		switch v12Key {
		case "lucas_bitlen", "lucas_limbs":
			m[v12Key] = 0
		case "lucas_low_limbs", "lucas_top_limbs", "lucas_residues":
			m[v12Key] = []uint64{}
		case "lucas_identity_ok":
			m[v12Key] = false
		default:
			m[v12Key] = ""
		}
		bad, _ := json.Marshal(m)
		if _, err := DecodeJSON(bad); err == nil {
			t.Errorf("expected DecodeJSON to reject v1.2 key %q in v1.1", v12Key)
		}
	}

	// Partial pairs, missing stats pointers, Seal auto-detection, and nil guards.
	if _, err := ComputeSHA256(nil); err == nil {
		t.Error("expected ComputeSHA256(nil) error")
	}
	if err := Seal(nil); err == nil {
		t.Error("expected Seal(nil) error")
	}
	if _, err := EncodeJSON(nil); err == nil {
		t.Error("expected EncodeJSON(nil) error")
	}
	if EffectiveSequence(nil) != SequenceFib {
		t.Error("expected EffectiveSequence(nil) == fib")
	}

	partialMerkle := *c11
	partialMerkle.MerkleRootSHA256 = ""
	if _, err := ComputeSHA256(&partialMerkle); err == nil {
		t.Error("expected partial merkle rejection")
	}
	badMerkleChunk := *c11
	badMerkleChunk.MerkleChunkBytes = 3 << 20
	if _, err := ComputeSHA256(&badMerkleChunk); err == nil {
		t.Error("expected invalid merkle chunk rejection")
	}
	partialEd := *c11
	partialEd.Ed25519Sig = ""
	if _, err := ComputeSHA256(&partialEd); err == nil {
		t.Error("expected partial ed25519 rejection")
	}
	missingStats := *c11
	missingStats.RAMPeakBytes = nil
	if _, err := ComputeSHA256(&missingStats); err == nil {
		t.Error("expected missing stat pointer rejection")
	}

	partialLucasMerkle := *cLucas
	partialLucasMerkle.LucasMerkleRootSHA256 = ""
	if _, err := ComputeSHA256(&partialLucasMerkle); err == nil {
		t.Error("expected partial lucas merkle rejection")
	}

	partialPairMerkle := *cPair
	partialPairMerkle.LucasMerkleRootSHA256 = ""
	if _, err := ComputeSHA256(&partialPairMerkle); err == nil {
		t.Error("expected partial pair merkle rejection")
	}

	// Auto-detect CertVersion & ProtocolVersion in Seal.
	autoV11 := *c11
	autoV11.CertVersion = ""
	autoV11.ProtocolVersion = 0
	if err := Seal(&autoV11); err != nil || autoV11.CertVersion != VersionV11 || autoV11.ProtocolVersion != ProtocolVersion {
		t.Fatalf("Seal auto v1.1 failed: ver=%q proto=%d err=%v", autoV11.CertVersion, autoV11.ProtocolVersion, err)
	}
	autoV12 := *cLucas
	autoV12.CertVersion = ""
	autoV12.ProtocolVersion = 0
	if err := Seal(&autoV12); err != nil || autoV12.CertVersion != VersionV12 || autoV12.ProtocolVersion != ProtocolVersion {
		t.Fatalf("Seal auto v1.2 failed: ver=%q proto=%d err=%v", autoV12.CertVersion, autoV12.ProtocolVersion, err)
	}
	c0, _ := DecodeJSON([]byte(legacyCPUF0V11JSON))
	autoV1 := *c0
	autoV1.CertVersion = ""
	autoV1.ProtocolVersion = 0
	autoV1.PeakDiskBytes = nil
	autoV1.RAMPeakBytes = nil
	autoV1.ElapsedMS = nil
	autoV1.LocalCUCost = nil
	autoV1.MerkleChunkBytes = 0
	autoV1.MerkleRootSHA256 = ""
	if err := Seal(&autoV1); err != nil || autoV1.CertVersion != VersionV1 || autoV1.ProtocolVersion != ProtocolVersion {
		t.Fatalf("Seal auto v1 failed: ver=%q proto=%d err=%v", autoV1.CertVersion, autoV1.ProtocolVersion, err)
	}

	if hasFibSection(cLucas) || !hasLucasSection(cLucas) {
		t.Error("section helpers mismatch on v1.2 lucas")
	}
	if !hasFibSection(cPair) || !hasLucasSection(cPair) {
		t.Error("section helpers mismatch on v1.2 pair")
	}
	if fibc.MinSciPrecision != 1 {
		t.Error("unexpected MinSciPrecision")
	}
}
