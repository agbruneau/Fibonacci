package protocol_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

type nopWriteCloser struct {
	bytes.Buffer
	closed bool
}

func (n *nopWriteCloser) Close() error {
	n.closed = true
	return nil
}

// independentSmallPair computes (F(n) mod p, F(n-1) mod p) via exact big.Int for non-tautological tests.
func independentSmallPair(n, p uint64) (fn, fnm1 uint64) {
	pBig := new(big.Int).SetUint64(p)
	if n == 0 {
		return 0, 1 % p
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(0); i < n-1; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	fn = new(big.Int).Mod(b, pBig).Uint64()
	fnm1 = new(big.Int).Mod(a, pBig).Uint64()
	return fn, fnm1
}

func buildProofJSON(t *testing.T, n uint64, challengeLine []byte, cassini, doubling bool, tamperIdx int) string {
	t.Helper()
	var ch struct {
		Primes []string `json:"primes"`
	}
	if err := json.Unmarshal(challengeLine, &ch); err != nil {
		t.Fatalf("unmarshal challenge: %v", err)
	}
	fnMod := make([]string, 8)
	fnm1Mod := make([]string, 8)
	for i, ps := range ch.Primes {
		p, err := protocol.ParseStrictUint64String(ps)
		if err != nil {
			t.Fatalf("parse challenge prime %d: %v", i, err)
		}
		fn, fnm1 := independentSmallPair(n, p)
		if i == tamperIdx {
			fn ^= 1
		}
		fnMod[i] = fmt.Sprintf("%d", fn)
		fnm1Mod[i] = fmt.Sprintf("%d", fnm1)
	}
	payload := map[string]any{
		"type":             "PROOF",
		"protocol_version": 2,
		"fn_mod_p":         fnMod,
		"fnm1_mod_p":       fnm1Mod,
		"cassini_ok":       cassini,
		"doubling_ok":      doubling,
		"verify_ms":        0.45,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal proof: %v", err)
	}
	return string(b) + "\n"
}

func validCommit10(engine string, maxROE any) string {
	roePart := "null"
	if maxROE != nil {
		roePart = fmt.Sprintf("%v", maxROE)
	}
	return fmt.Sprintf(
		`{"type":"COMMIT","protocol_version":2,"engine":%q,"n":10,"bitlen":6,"num_limbs":1,"sha256":%q,"sci":"5.500000e+01","compute_ms":0.25,"max_roe":%s}`+"\n",
		engine, strings.Repeat("a", 64), roePart,
	)
}

func runPipeSession(t *testing.T, cfg protocol.Config, commitLine string, tamperIdx int, cassini, doubling bool, trailing string) (res protocol.Result, challengeSent bool, err error) {
	t.Helper()
	workerOutR, workerOutW := io.Pipe()
	workerInR, workerInW := io.Pipe()

	sentCh := make(chan bool, 1)
	go func() {
		defer func() { _ = workerOutW.Close() }()
		_, _ = io.WriteString(workerOutW, commitLine)

		buf := make([]byte, protocol.MaxLineBytes+16)
		nRead, _ := workerInR.Read(buf)
		sent := nRead > 0
		if sent {
			proof := buildProofJSON(t, cfg.N, buf[:nRead], cassini, doubling, tamperIdx)
			_, _ = io.WriteString(workerOutW, proof+trailing)
		}
		_ = workerInR.Close()
		sentCh <- sent
	}()

	res, err = protocol.RunSession(t.Context(), cfg, workerOutR, workerInW)
	_ = workerInW.Close()
	_ = workerOutR.Close()
	challengeSent = <-sentCh
	return res, challengeSent, err
}

func TestSessionNominalAndMaxROEVariants(t *testing.T) {
	t.Parallel()

	// Nominal cpu-flint with max_roe: null (< 2 KiB total).
	res, sent, err := runPipeSession(t, protocol.Config{
		N:              10,
		ExpectedEngine: "cpu-flint",
		NoFibCPU:       true,
	}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if err != nil || !sent || res.ChallengePrimesCount != 8 || res.FibCPUCrossCheck != nil {
		t.Fatalf("nominal cpu-flint got res=%+v sent=%t err=%v", res, sent, err)
	}

	// Nominal cuda-cufft with numeric max_roe < 0.40 and FibCPU SHA-256 cross-check enabled.
	res2, sent2, err2 := runPipeSession(t, protocol.Config{
		N:              10,
		ExpectedEngine: "cuda-cufft",
		CrossCheckFn:   func(_ context.Context, _ uint64) (string, error) { return strings.Repeat("a", 64), nil },
	}, validCommit10("cuda-cufft", 0.19), -1, true, true, "")
	if err2 != nil || !sent2 || res2.MaxROE == nil || *res2.MaxROE != 0.19 || res2.FibCPUCrossCheck == nil || !*res2.FibCPUCrossCheck || res2.Sci != "5.500000e+01" {
		t.Fatalf("nominal cuda-cufft got res=%+v sent=%t err=%v", res2, sent2, err2)
	}

	// Custom precision=1 with sci="6e+01" for F(10)=55 (half-to-even).
	commitP1 := strings.Replace(validCommit10("cpu-flint", nil), `"5.500000e+01"`, `"6e+01"`, 1)
	res3, sent3, err3 := runPipeSession(t, protocol.Config{
		N:         10,
		Precision: 1,
		NoFibCPU:  true,
	}, commitP1, -1, true, true, "")
	if err3 != nil || !sent3 || res3.Sci != "6e+01" {
		t.Fatalf("precision=1 got res=%+v sent=%t err=%v", res3, sent3, err3)
	}
}

func TestDecodeListResultAndSciValidation(t *testing.T) {
	t.Parallel()

	good := `{"type":"LIST_RESULT","protocol_version":2,"engine":"cpu-flint","count":11,"total_bits":25,"last_n":10,"last_bitlen":6,"last_sci":"5.500000e+01","compute_ms":0.125}` + "\n"
	msg, err := protocol.DecodeListResult([]byte(good))
	if err != nil || msg.Count != 11 || msg.LastSci != "5.500000e+01" {
		t.Fatalf("DecodeListResult good got (%+v, %v)", msg, err)
	}
	for _, bad := range []string{
		strings.Replace(good, `"LIST_RESULT"`, `"COMMIT"`, 1),
		strings.Replace(good, `"protocol_version":2`, `"protocol_version":1`, 1),
		strings.Replace(good, `"cpu-flint"`, `"unknown"`, 1),
		strings.Replace(good, `"5.500000e+01"`, `"bad"`, 1),
		strings.Replace(good, `0.125`, `-1`, 1),
		strings.Replace(good, `"count":11`, `"count":11.5`, 1),
	} {
		if _, bErr := protocol.DecodeListResult([]byte(bad)); !errors.Is(bErr, protocol.ErrProtocolViolation) {
			t.Errorf("DecodeListResult bad=%q got %v, want ErrProtocolViolation", bad, bErr)
		}
	}

	for _, s := range []string{"0", "1e+00", "5.500000e+01", "1.953282e+208987"} {
		if !protocol.IsValidSciString(s) {
			t.Errorf("IsValidSciString(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "0e+00", "55", "1.e+00", "1.0e+1", "1.0e-01", "0.5e+01", "1.000000e+0a"} {
		if protocol.IsValidSciString(s) {
			t.Errorf("IsValidSciString(%q) = true, want false", s)
		}
	}
}

func TestProtocolFaultInjections(t *testing.T) {
	t.Parallel()

	// 1. Missing required field (omitted "max_roe" or omitted "sha256") -> ErrProtocolViolation.
	omittedMaxROE := fmt.Sprintf(
		`{"type":"COMMIT","protocol_version":2,"engine":"cpu-flint","n":10,"bitlen":6,"num_limbs":1,"sha256":%q,"sci":"5.500000e+01","compute_ms":0.25}`+"\n",
		strings.Repeat("a", 64),
	)
	if _, err := protocol.DecodeCommit([]byte(omittedMaxROE)); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("omitted max_roe got %v, want ErrProtocolViolation", err)
	}

	omittedSHA := `{"type":"COMMIT","protocol_version":2,"engine":"cpu-flint","n":10,"bitlen":6,"num_limbs":1,"sci":"5.500000e+01","compute_ms":0.25,"max_roe":null}` + "\n"
	if _, err := protocol.DecodeCommit([]byte(omittedSHA)); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("omitted sha256 got %v, want ErrProtocolViolation", err)
	}

	// 2. Unknown field -> ErrProtocolViolation.
	unknownField := strings.Replace(validCommit10("cpu-flint", nil), `"max_roe":null`, `"max_roe":null,"extra":1`, 1)
	if _, err := protocol.DecodeCommit([]byte(unknownField)); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("unknown field got %v, want ErrProtocolViolation", err)
	}

	// 3. Unexpected type -> ErrProtocolViolation.
	wrongType := strings.Replace(validCommit10("cpu-flint", nil), `"COMMIT"`, `"HELLO"`, 1)
	if _, err := protocol.DecodeCommit([]byte(wrongType)); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("wrong type got %v, want ErrProtocolViolation", err)
	}

	// 4. Oversized line (2049 bytes including '\n') -> ErrProtocolViolation.
	oversized := strings.Repeat(" ", 2048) + "\n"
	var wIn nopWriteCloser
	if _, err := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(oversized), &wIn); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("2049-byte line got %v, want ErrProtocolViolation", err)
	}
	if wIn.Len() != 0 {
		t.Error("CHALLENGE must not be sent after invalid COMMIT")
	}

	// 5. Stray non-JSON bytes on stdout before COMMIT and after PROOF.
	wIn = nopWriteCloser{}
	if _, err := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader("banner\n"), &wIn); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("stray stdout banner got %v, want ErrProtocolViolation", err)
	}
	_, _, errTrailing := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, validCommit10("cpu-flint", nil), -1, true, true, "stray")
	if !errors.Is(errTrailing, protocol.ErrProtocolViolation) {
		t.Errorf("trailing bytes after PROOF got %v, want ErrProtocolViolation", errTrailing)
	}

	// 6. Bad COMMIT blocks CHALLENGE (wrong bitlen, wrong sci, max_roe >= 0.40, FibCPU mismatch).
	badBitlen := strings.Replace(validCommit10("cpu-flint", nil), `"bitlen":6`, `"bitlen":7`, 1)
	_, sentBit, errBit := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, badBitlen, -1, true, true, "")
	if sentBit || !errors.Is(errBit, protocol.ErrVerifyMismatch) {
		t.Errorf("bad bitlen got sent=%t err=%v, want sent=false ErrVerifyMismatch", sentBit, errBit)
	}

	badROE := validCommit10("cuda-cufft", 0.40)
	_, sentROE, errROE := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, badROE, -1, true, true, "")
	if sentROE || !errors.Is(errROE, protocol.ErrVerifyMismatch) {
		t.Errorf("max_roe=0.40 got sent=%t err=%v, want sent=false ErrVerifyMismatch", sentROE, errROE)
	}

	_, sentFib, errFib := runPipeSession(t, protocol.Config{
		N:            10,
		CrossCheckFn: func(_ context.Context, _ uint64) (string, error) { return strings.Repeat("b", 64), nil },
	}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if sentFib || !errors.Is(errFib, protocol.ErrVerifyMismatch) {
		t.Errorf("FibCPU mismatch got sent=%t err=%v, want sent=false ErrVerifyMismatch", sentFib, errFib)
	}

	// 7. PROOF residue tampered, cassini_ok=false, doubling_ok=false -> ErrVerifyMismatch.
	if _, _, err := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, validCommit10("cpu-flint", nil), 3, true, true, ""); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("tampered residue got %v, want ErrVerifyMismatch", err)
	}
	if _, _, err := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, validCommit10("cpu-flint", nil), -1, false, true, ""); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("cassini_ok=false got %v, want ErrVerifyMismatch", err)
	}
	if _, _, err := runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, validCommit10("cpu-flint", nil), -1, true, false, ""); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("doubling_ok=false got %v, want ErrVerifyMismatch", err)
	}
}

func TestMapWorkerExitPRD54(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		exitCode int
		canceled bool
		err      error
		want     int
	}{
		{"0 with PROOF", 0, false, nil, 0},
		{"0 without PROOF", 0, false, protocol.ErrProtocolViolation, 3},
		{"0 with unexpected EOF err", 0, false, errors.New("eof"), 3},
		{"worker 2 bad CHALLENGE", 2, false, nil, 3},
		{"worker 3 self check failed", 3, false, nil, 3},
		{"worker 4 guard", 4, false, nil, 4},
		{"worker 1 generic failure", 1, false, nil, 4},
		{"worker 127 missing binary", 127, false, nil, 4},
		{"worker killed by SIGSEGV 139", 139, false, nil, 4},
		{"verify mismatch even if worker exited 1", 1, false, protocol.ErrVerifyMismatch, 3},
		{"FibCPU infra err during COMMIT", 1, false, protocol.ErrWorkerInfra, 4},
		{"timeout/canceled", -1, true, context.DeadlineExceeded, 5},
		{"context canceled", 1, false, context.Canceled, 5},
	}

	for _, tc := range cases {
		if got := protocol.MapWorkerExit(tc.exitCode, tc.canceled, tc.err); got != tc.want {
			t.Errorf("%s: MapWorkerExit(%d, %t, %v) = %d, want %d", tc.name, tc.exitCode, tc.canceled, tc.err, got, tc.want)
		}
	}
}

func TestProtocolConfigExposesNoOracleTypes(t *testing.T) {
	t.Parallel()

	assertNoOracle := func(label string, typ reflect.Type) {
		if typ == nil {
			return
		}
		if strings.Contains(typ.String(), "oracle") {
			t.Errorf("ADR-0001 D1 violation: %s exposes oracle type %s", label, typ.String())
		}
	}

	cfgType := reflect.TypeFor[protocol.Config]()
	for i := 0; i < cfgType.NumField(); i++ {
		f := cfgType.Field(i)
		assertNoOracle("protocol.Config."+f.Name, f.Type)
	}
	resType := reflect.TypeFor[protocol.Result]()
	for i := 0; i < resType.NumField(); i++ {
		f := resType.Field(i)
		assertNoOracle("protocol.Result."+f.Name, f.Type)
	}
	fnType := reflect.TypeOf(protocol.RunSession)
	for i := 0; i < fnType.NumIn(); i++ {
		assertNoOracle("RunSession param", fnType.In(i))
	}
	for i := 0; i < fnType.NumOut(); i++ {
		assertNoOracle("RunSession result", fnType.Out(i))
	}
}

func TestProtocolDecodeAndPrevalidationCoverage(t *testing.T) {
	t.Parallel()

	// Invalid COMMIT field formats and values.
	badCommits := []string{
		"not json\n",
		"{}\n",
		validCommit10("cpu-flint", nil) + " ",
		strings.TrimSuffix(validCommit10("cpu-flint", nil), "\n"),
		strings.Replace(validCommit10("cpu-flint", nil), `"n":10`, `"n":10.5`, 1),
		strings.Replace(validCommit10("cpu-flint", nil), `"sha256":`, `"sha256":null,"x":`, 1),
		strings.Replace(validCommit10("cpu-flint", nil), `"cpu-flint"`, `"gpu-magic"`, 1),
		strings.Replace(validCommit10("cpu-flint", nil), strings.Repeat("a", 64), strings.Repeat("A", 64), 1),
		strings.Replace(validCommit10("cpu-flint", nil), `"5.500000e+01"`, `""`, 1),
		strings.Replace(validCommit10("cpu-flint", nil), `"5.500000e+01"`, `"55"`, 1),
		strings.Replace(validCommit10("cpu-flint", nil), `0.25`, `-1`, 1),
		validCommit10("cpu-flint", 0.1),
		validCommit10("cuda-cufft", nil),
		strings.Replace(validCommit10("cpu-flint", nil), `"protocol_version":2`, `"protocol_version":1`, 1),
	}
	for i, raw := range badCommits {
		if _, err := protocol.DecodeCommit([]byte(raw)); err == nil {
			t.Errorf("badCommits[%d] expected error for %q", i, raw)
		}
	}

	// Invalid PROOF lines.
	validProof := `{"type":"PROOF","protocol_version":2,"fn_mod_p":["1","1","1","1","1","1","1","1"],"fnm1_mod_p":["1","1","1","1","1","1","1","1"],"cassini_ok":true,"doubling_ok":true,"verify_ms":0.1}` + "\n"
	badProofs := []string{
		`{"type":"COMMIT","protocol_version":2,"fn_mod_p":["1","1","1","1","1","1","1","1"],"fnm1_mod_p":["1","1","1","1","1","1","1","1"],"cassini_ok":true,"doubling_ok":true,"verify_ms":0.1}` + "\n",
		strings.Replace(validProof, `"1","1","1","1","1","1","1","1"`, `"1","1"`, 1),
		strings.Replace(validProof, `"1"`, `"abc"`, 1),
		strings.Replace(validProof, `"fnm1_mod_p":["1"`, `"fnm1_mod_p":["bad"`, 1),
		strings.Replace(validProof, `0.1`, `-0.5`, 1),
		strings.Replace(validProof, `"verify_ms":0.1`, `"verify_ms":0.1,"extra":1`, 1),
	}
	for i, raw := range badProofs {
		if _, err := protocol.DecodeProof([]byte(raw)); err == nil {
			t.Errorf("badProofs[%d] expected error for %q", i, raw)
		}
	}

	// Prevalidation mismatches (ExpectedEngine, N, NumLimbs, Sci, FibCPU infra err).
	_, sent, err := runPipeSession(t, protocol.Config{N: 10, ExpectedEngine: "cuda-ntt", NoFibCPU: true}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if sent || !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("ExpectedEngine mismatch got sent=%t err=%v", sent, err)
	}
	_, sent, err = runPipeSession(t, protocol.Config{N: 11, NoFibCPU: true}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if sent || !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("N mismatch got sent=%t err=%v", sent, err)
	}
	badLimbs := strings.Replace(validCommit10("cpu-flint", nil), `"num_limbs":1`, `"num_limbs":2`, 1)
	_, sent, err = runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, badLimbs, -1, true, true, "")
	if sent || !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("NumLimbs mismatch got sent=%t err=%v", sent, err)
	}
	badSci := strings.Replace(validCommit10("cpu-flint", nil), `"sci":"5.500000e+01"`, `"sci":"5.600000e+01"`, 1)
	_, sent, err = runPipeSession(t, protocol.Config{N: 10, NoFibCPU: true}, badSci, -1, true, true, "")
	if sent || !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("Sci mismatch got sent=%t err=%v", sent, err)
	}
	_, sent, err = runPipeSession(t, protocol.Config{
		N:            10,
		CrossCheckFn: func(context.Context, uint64) (string, error) { return "", errors.New("fibcpu died") },
	}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if sent || !errors.Is(err, protocol.ErrWorkerInfra) {
		t.Errorf("CrossCheckFn error got sent=%t err=%v", sent, err)
	}

	// Canceled context before RunSession returns context.Canceled.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var wIn nopWriteCloser
	if _, cErr := protocol.RunSession(ctx, protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(""), &wIn); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled RunSession got %v, want context.Canceled", cErr)
	}

	// Default FibCPUBin missing without CrossCheckFn returns ErrWorkerInfra and blocks CHALLENGE.
	wIn = nopWriteCloser{}
	_, fErr := protocol.RunSession(t.Context(), protocol.Config{N: 10, FibCPUBin: "/no/such/fibcalc"}, strings.NewReader(validCommit10("cpu-flint", nil)), &wIn)
	if !errors.Is(fErr, protocol.ErrWorkerInfra) || wIn.Len() != 0 {
		t.Errorf("missing default FibCPUBin got err=%v wIn=%d", fErr, wIn.Len())
	}

	// Missing PROOF line after CHALLENGE -> ErrUnexpectedWorkerEOF (maps to exit 3 if worker exited 0, 4 if crashed).
	wIn = nopWriteCloser{}
	if _, pErr := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(validCommit10("cpu-flint", nil)), &wIn); !errors.Is(pErr, protocol.ErrUnexpectedWorkerEOF) {
		t.Errorf("missing PROOF after CHALLENGE got %v, want ErrUnexpectedWorkerEOF", pErr)
	}
}

func TestWorkerCrashMapsViaRunSessionToExit4(t *testing.T) {
	t.Parallel()

	// Case A: worker closes stdout cleanly (empty EOF) before COMMIT.
	for _, tc := range []struct {
		exitCode int
		want     int
	}{
		{1, 4},
		{127, 4},
		{137, 4},
		{139, 4},
		{2, 3},
		{3, 3},
		{4, 4},
		{0, 3},
	} {
		var wIn nopWriteCloser
		_, err := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(""), &wIn)
		if err == nil {
			t.Fatalf("expected error on empty stdout")
		}
		if got := protocol.MapWorkerExit(tc.exitCode, false, err); got != tc.want {
			t.Errorf("empty stdout before COMMIT with exit=%d: MapWorkerExit=%d, want %d (err=%v)", tc.exitCode, got, tc.want, err)
		}
	}

	// Case B: worker emits valid COMMIT, receives CHALLENGE, then crashes with EOF before PROOF.
	for _, tc := range []struct {
		exitCode int
		want     int
	}{
		{1, 4},
		{127, 4},
		{139, 4},
		{0, 3},
	} {
		var wIn nopWriteCloser
		_, err := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(validCommit10("cpu-flint", nil)), &wIn)
		if err == nil || wIn.Len() == 0 {
			t.Fatalf("expected error after CHALLENGE was sent")
		}
		if got := protocol.MapWorkerExit(tc.exitCode, false, err); got != tc.want {
			t.Errorf("EOF before PROOF with exit=%d: MapWorkerExit=%d, want %d (err=%v)", tc.exitCode, got, tc.want, err)
		}
	}

	// Case C: worker writes stray non-JSON bytes on stdout and exits 1 -> code 3.
	var wIn nopWriteCloser
	_, strayErr := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader("unexpected stdout text\n"), &wIn)
	if got := protocol.MapWorkerExit(1, false, strayErr); got != 3 {
		t.Errorf("stray stdout + exit 1: MapWorkerExit=%d, want 3 (err=%v)", got, strayErr)
	}
}

func TestSessionOverlapCancellationAndFramingHardening(t *testing.T) {
	t.Parallel()

	// 1. Prove FibCPU cross-check runs concurrently during worker COMMIT computation (GO-PERF-01).
	crossStarted := make(chan struct{})
	workerOutR, workerOutW := io.Pipe()
	workerInR, workerInW := io.Pipe()
	go func() {
		defer func() { _ = workerOutW.Close() }()
		// Worker waits until CrossCheckFn has already started — succeeds ONLY if overlapped!
		<-crossStarted
		_, _ = io.WriteString(workerOutW, validCommit10("cpu-flint", nil))
		buf := make([]byte, protocol.MaxLineBytes+16)
		nRead, _ := workerInR.Read(buf)
		if nRead > 0 {
			_, _ = io.WriteString(workerOutW, buildProofJSON(t, 10, buf[:nRead], true, true, -1))
		}
		_ = workerInR.Close()
	}()

	res, err := protocol.RunSession(t.Context(), protocol.Config{
		N:              10,
		ExpectedEngine: "cpu-flint",
		CrossCheckFn: func(_ context.Context, _ uint64) (string, error) {
			close(crossStarted)
			return strings.Repeat("a", 64), nil
		},
	}, workerOutR, workerInW)
	_ = workerInW.Close()
	_ = workerOutR.Close()
	if err != nil || res.FibCPUCrossCheck == nil || !*res.FibCPUCrossCheck {
		t.Fatalf("overlapped RunSession failed: res=%+v err=%v", res, err)
	}

	// 2. When COMMIT fails early, overlapped FibCPU context must be canceled cleanly.
	fibCanceled := make(chan struct{})
	var wIn nopWriteCloser
	_, badErr := protocol.RunSession(t.Context(), protocol.Config{
		N: 10,
		CrossCheckFn: func(ctx context.Context, _ uint64) (string, error) {
			<-ctx.Done()
			close(fibCanceled)
			return "", ctx.Err()
		},
	}, strings.NewReader("not-json\n"), &wIn)
	if !errors.Is(badErr, protocol.ErrProtocolViolation) {
		t.Fatalf("bad COMMIT got %v, want ErrProtocolViolation", badErr)
	}
	<-fibCanceled

	// 3. Custom PrimeSource must NOT be touched concurrently or consumed on COMMIT failure.
	prdPrimes := []uint64{
		5764607523034235009, 6123456789012345773, 6891234567890123467, 7234567890123456823,
		7789012345678901279, 8123456789012345743, 8567890123456789067, 9123456789012345697,
	}
	var primeBuf bytes.Buffer
	for _, p := range prdPrimes {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], p)
		primeBuf.Write(b[:])
	}
	resCustom, sentCustom, errCustom := runPipeSession(t, protocol.Config{
		N:           10,
		NoFibCPU:    true,
		PrimeSource: &primeBuf,
	}, validCommit10("cpu-flint", nil), -1, true, true, "")
	if errCustom != nil || !sentCustom || resCustom.ChallengePrimesCount != 8 {
		t.Fatalf("custom PrimeSource session failed: res=%+v sent=%t err=%v", resCustom, sentCustom, errCustom)
	}

	// 4. ReadBoundedJSONLine works with a tiny 16-byte bufio.Reader and still caps at MaxLineBytes (GO-ANOM-15).
	line := validCommit10("cpu-flint", nil)
	gotLine, rErr := protocol.ReadBoundedJSONLine(bufio.NewReaderSize(strings.NewReader(line), 16))
	if rErr != nil || string(gotLine) != line {
		t.Fatalf("small bufio.Reader ReadBoundedJSONLine got (%q, %v)", string(gotLine), rErr)
	}
	tooLong := strings.Repeat("a", protocol.MaxLineBytes) + "\n"
	if _, lErr := protocol.ReadBoundedJSONLine(bufio.NewReaderSize(strings.NewReader(tooLong), 16)); !errors.Is(lErr, protocol.ErrProtocolViolation) {
		t.Fatalf("small bufio.Reader oversized line got %v, want ErrProtocolViolation", lErr)
	}

	// 5. Duplicate JSON keys must be rejected as ErrProtocolViolation (GO-ANOM-15).
	dupCommit := strings.Replace(line, `"type":"COMMIT",`, `"type":"COMMIT","type":"COMMIT",`, 1)
	if _, dErr := protocol.DecodeCommit([]byte(dupCommit)); !errors.Is(dErr, protocol.ErrProtocolViolation) {
		t.Fatalf("duplicate JSON key got %v, want ErrProtocolViolation", dErr)
	}

	// 6. Canceled context during blocking read propagates context.Canceled (GO-ANOM-15).
	cCtx, cCancel := context.WithCancel(t.Context())
	rPipe, wPipe := io.Pipe()
	go func() {
		cCancel()
		_ = wPipe.CloseWithError(errors.New("pipe broken after cancel"))
	}()
	var cIn nopWriteCloser
	if _, cErr := protocol.RunSession(cCtx, protocol.Config{N: 10, NoFibCPU: true}, rPipe, &cIn); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("canceled mid-read got %v, want context.Canceled", cErr)
	}
	_ = rPipe.Close()

	// 7. Failing workerIn.Write returns ErrWorkerInfra; CrossCheckFn returning context.Canceled propagates context.Canceled.
	if _, wErr := protocol.RunSession(t.Context(), protocol.Config{N: 10, NoFibCPU: true}, strings.NewReader(line), errWriteCloser{}); !errors.Is(wErr, protocol.ErrWorkerInfra) {
		t.Fatalf("failing workerIn.Write got %v, want ErrWorkerInfra", wErr)
	}
	ccCtx, ccCancel := context.WithCancel(t.Context())
	var ccIn nopWriteCloser
	if _, ccErr := protocol.RunSession(ccCtx, protocol.Config{
		N: 10,
		CrossCheckFn: func(context.Context, uint64) (string, error) {
			ccCancel()
			return "", context.Canceled
		},
	}, strings.NewReader(line), &ccIn); !errors.Is(ccErr, context.Canceled) {
		t.Fatalf("canceled CrossCheckFn got %v, want context.Canceled", ccErr)
	}

	// 8. DecodeListResult valid and error branches + IsValidSciString edge cases.
	validLR := `{"type":"LIST_RESULT","protocol_version":2,"engine":"cpu-flint","count":11,"total_bits":22,"last_n":10,"last_bitlen":6,"last_sci":"5.500000e+01","compute_ms":0.12}` + "\n"
	lr, lrErr := protocol.DecodeListResult([]byte(validLR))
	if lrErr != nil || lr.Count != 11 || lr.LastSci != "5.500000e+01" {
		t.Fatalf("DecodeListResult valid got (%+v, %v)", lr, lrErr)
	}
	for i, badLR := range []string{
		strings.Replace(validLR, `"LIST_RESULT"`, `"COMMIT"`, 1),
		strings.Replace(validLR, `"protocol_version":2`, `"protocol_version":1`, 1),
		strings.Replace(validLR, `"cpu-flint"`, `"bogus"`, 1),
		strings.Replace(validLR, `"count":11`, `"count":0`, 1),
		strings.Replace(validLR, `"5.500000e+01"`, `"not-sci"`, 1),
		strings.Replace(validLR, `0.12`, `-1`, 1),
		strings.Replace(validLR, "\n", "", 1),
	} {
		if _, err := protocol.DecodeListResult([]byte(badLR)); err == nil {
			t.Errorf("badLR[%d] expected error", i)
		}
	}
	for _, s := range []string{"0", "1e+00", "9.999999e+999999", "1.23e+12"} {
		if !protocol.IsValidSciString(s) {
			t.Errorf("IsValidSciString(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "0.000000e+00", "1.e+00", "1.23e+1", "1.23e-01", "a.00e+00", "1.2a3e+00", "1.23e+0a"} {
		if protocol.IsValidSciString(s) {
			t.Errorf("IsValidSciString(%q) = true, want false", s)
		}
	}
}

type errWriteCloser struct{}

func (errWriteCloser) Write([]byte) (int, error) { return 0, errors.New("write broken") }
func (errWriteCloser) Close() error              { return nil }
