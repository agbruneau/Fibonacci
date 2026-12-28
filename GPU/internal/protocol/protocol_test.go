package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

const testWorkerModeEnv = "FIBTITAN_PROTOCOL_TEST_WORKER_MODE"

// TestMain intercepts child executions spawned by RunWorkerProcess tests so the
// real allowlisted binary name ("fibtitan-cpu") can run in-process without any shell.
func TestMain(m *testing.M) {
	if mode := os.Getenv(testWorkerModeEnv); mode != "" {
		os.Exit(runTestHelperWorker(mode))
	}
	os.Exit(m.Run())
}

func runTestHelperWorker(mode string) int {
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return 1
	}
	var initMsg InitMessage
	if err := json.Unmarshal(bytes.TrimSpace(line), &initMsg); err != nil {
		return 1
	}

	switch mode {
	case "hang_after_bad_line":
		_, _ = fmt.Fprintln(os.Stderr, "simulated stderr diagnostic")
		_, _ = fmt.Fprintln(os.Stdout, "{bad-json-from-worker")
		time.Sleep(30 * time.Second)
		return 0
	case "nonzero_after_done":
		if err := serveValidF94Session(reader, os.Stdout, initMsg, false); err != nil {
			return 1
		}
		_, _ = fmt.Fprintln(os.Stderr, "worker failed during teardown")
		return 7
	case "bin_ok":
		if err := serveValidF94Session(reader, os.Stdout, initMsg, false); err != nil {
			return 1
		}
		return 0
	case "bin_corrupt":
		if err := serveValidF94Session(reader, os.Stdout, initMsg, true); err != nil {
			return 1
		}
		return 0
	case "sci_ok":
		if err := serveValidF94Session(reader, os.Stdout, initMsg, false); err != nil {
			return 1
		}
		return 0
	default:
		return 2
	}
}

func serveValidF94Session(reader *bufio.Reader, out io.Writer, initMsg InitMessage, corruptFile bool) error {
	limbs := []uint64{1293530146158671551, 1}
	bitlen := uint64(65)
	var frameBuf bytes.Buffer
	sha, err := fibc.WriteFrame(&frameBuf, 94, bitlen, limbs)
	if err != nil {
		return err
	}
	if initMsg.Format == "bin" && initMsg.OutputTmpPath != "" {
		payload := frameBuf.Bytes()
		if corruptFile {
			corrupted := make([]byte, len(payload))
			copy(corrupted, payload)
			corrupted[len(corrupted)-1] ^= 0x01
			payload = corrupted
		}
		if wErr := os.WriteFile(initMsg.OutputTmpPath, payload, 0o600); wErr != nil {
			return wErr
		}
	}

	prog := ProgressMessage{
		Type:            "PROGRESS",
		ProtocolVersion: ProtocolVersion,
		Phase:           "takahashi",
		Step:            1,
		TotalSteps:      1,
		ElapsedMS:       3,
	}
	if wErr := writeJSONLine(out, prog); wErr != nil {
		return wErr
	}

	commit := CommitItemMessage{
		Type:            "COMMIT_ITEM",
		ProtocolVersion: ProtocolVersion,
		ItemIndex:       0,
		N:               94,
		Engine:          "cpu",
		Regime:          "R2",
		Bitlen:          bitlen,
		Limbs:           2,
		FIBCSHA256:      sha,
		BoundarySHA256:  fibc.BoundarySHA256(94, bitlen, 2, limbs, limbs),
		LowLimbs:        limbs,
		TopLimbs:        limbs,
		Sci:             "1.974027e+19",
		ParentCassiniOK: true,
		StepModOK:       true,
	}
	if wErr := writeJSONLine(out, commit); wErr != nil {
		return wErr
	}

	chalLine, err := reader.ReadBytes('\n')
	if err != nil {
		return err
	}
	var chal ChallengeItemMessage
	if err := json.Unmarshal(bytes.TrimSpace(chalLine), &chal); err != nil {
		return err
	}
	residues := make([]uint64, len(chal.Primes))
	for i, p := range chal.Primes {
		residues[i], _ = oracle.FastDoublingModUint64(94, p)
	}
	proof := ProofItemMessage{
		Type:            "PROOF_ITEM",
		ProtocolVersion: ProtocolVersion,
		ItemIndex:       0,
		Residues:        residues,
	}
	if err := writeJSONLine(out, proof); err != nil {
		return err
	}

	done := DoneMessage{
		Type:            "DONE",
		ProtocolVersion: ProtocolVersion,
		ItemsCompleted:  1,
		PeakDiskBytes:   4096,
		RAMPeakBytes:    65536,
	}
	return writeJSONLine(out, done)
}

func makeFakeAllowedWorkerBinary(t *testing.T, baseName string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		baseName += ".exe"
	}
	dst := filepath.Join(t.TempDir(), baseName)
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatalf("read test executable %s: %v", os.Args[0], err)
	}
	if err := os.WriteFile(dst, data, 0o700); err != nil {
		t.Fatalf("write fake worker %s: %v", dst, err)
	}
	return dst
}

func makeF94Commit() CommitItemMessage {
	limbs := []uint64{1293530146158671551, 1}
	bitlen := uint64(65)
	var buf bytes.Buffer
	sha, _ := fibc.WriteFrame(&buf, 94, bitlen, limbs)
	return CommitItemMessage{
		Type:            "COMMIT_ITEM",
		ProtocolVersion: ProtocolVersion,
		ItemIndex:       0,
		N:               94,
		Engine:          "cpu",
		Regime:          "R2",
		Bitlen:          bitlen,
		Limbs:           2,
		FIBCSHA256:      sha,
		BoundarySHA256:  fibc.BoundarySHA256(94, bitlen, 2, limbs, limbs),
		LowLimbs:        limbs,
		TopLimbs:        limbs,
		Sci:             "1.974027e+19",
		ParentCassiniOK: true,
		StepModOK:       true,
	}
}

func TestProtocolHappyPathCommitThenChallenge(t *testing.T) {
	t.Parallel()

	workerInR, hostToWorkerW := io.Pipe()
	workerToHostR, workerOutW := io.Pipe()

	var capturedInit InitMessage
	workerErrCh := make(chan error, 1)
	go func() {
		defer func() { _ = workerOutW.Close() }()
		br := bufio.NewReader(workerInR)
		line, err := br.ReadBytes('\n')
		if err != nil {
			workerErrCh <- err
			return
		}
		if err := json.Unmarshal(bytes.TrimSpace(line), &capturedInit); err != nil {
			workerErrCh <- err
			return
		}
		workerErrCh <- serveValidF94Session(br, workerOutW, capturedInit, false)
	}()

	var progressBuf bytes.Buffer
	cfg := SessionConfig{
		Init: InitMessage{
			Mode:           "calc",
			Targets:        []uint64{94},
			Format:         "sci",
			SciPrecision:   7,
			PunchHole:      true,
			LeafLimbs:      64,
			Regime:         "R2",
			RAMBudgetBytes: 1 << 30,
			CompactMode:    "auto",
		},
		ChallengePrimes: 16,
		EmitV11Stats:    true,
		ProgressWriter:  &progressBuf,
	}

	res, err := RunSessionStreams(context.Background(), hostToWorkerW, workerToHostR, cfg)
	_ = hostToWorkerW.Close()
	if err != nil {
		t.Fatalf("RunSessionStreams failed: %v", err)
	}
	if wErr := <-workerErrCh; wErr != nil {
		t.Fatalf("mock worker failed: %v", wErr)
	}

	if capturedInit.ProtocolVersion != ProtocolVersion || capturedInit.LeafLimbs != 64 ||
		capturedInit.Regime != "R2" || capturedInit.RAMBudgetBytes != 1<<30 || capturedInit.CompactMode != "auto" {
		t.Errorf("INIT fields not propagated properly: %+v", capturedInit)
	}
	if !strings.Contains(progressBuf.String(), "[worker] phase=takahashi step=1/1 elapsed=3ms") {
		t.Errorf("unexpected progress output: %q", progressBuf.String())
	}
	if len(res.Items) != 1 || res.PeakDiskBytes != 4096 || res.RAMPeakBytes != 65536 {
		t.Fatalf("unexpected session result: %+v", res)
	}
	if err := oracle.VerifyCertCore(&res.Items[0].Certificate); err != nil {
		t.Errorf("VerifyCertCore failed: %v", err)
	}
}

func TestProtocolOversizedLineRejected(t *testing.T) {
	t.Parallel()

	oversized := strings.Repeat("a", MaxLineBytes+1) + "\n"
	_, err := readNextControlMsg(bufio.NewReader(strings.NewReader(oversized)))
	if !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("expected ErrLineTooLong, got %v", err)
	}

	// Exact MaxLineBytes line followed by newline must succeed.
	exact := strings.Repeat("x", MaxLineBytes) + "\n"
	got, err := readNextControlMsg(bufio.NewReader(strings.NewReader(exact)))
	if err != nil || len(got) != MaxLineBytes {
		t.Fatalf("exact MaxLineBytes line: len=%d err=%v", len(got), err)
	}
}

func TestProtocolBoundedStderrRing64KiB(t *testing.T) {
	t.Parallel()

	rb := newBoundedRingBuffer(MaxStderrBytes)
	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = byte('A' + (i % 26))
	}
	n, err := rb.Write(payload[:1024])
	if err != nil || n != 1024 || rb.Len() != 1024 {
		t.Fatalf("first write: n=%d err=%v len=%d", n, err, rb.Len())
	}
	n, err = rb.Write(payload[1024:])
	if err != nil || n != len(payload)-1024 {
		t.Fatalf("second write: n=%d err=%v", n, err)
	}
	if rb.Len() != MaxStderrBytes {
		t.Fatalf("ring buffer len = %d, want %d", rb.Len(), MaxStderrBytes)
	}
	wantTail := string(payload[len(payload)-MaxStderrBytes:])
	if rb.String() != wantTail {
		t.Fatal("ring buffer tail does not match exact last 64 KiB")
	}

	// Also verify wrap-around with multiple small writes.
	rb2 := newBoundedRingBuffer(16)
	_, _ = rb2.Write([]byte("0123456789"))
	_, _ = rb2.Write([]byte("abcdefghij"))
	if rb2.String() != "456789abcdefghij" {
		t.Errorf("wraparound tail = %q, want %q", rb2.String(), "456789abcdefghij")
	}
}

func TestProtocolRejectsProtocolViolations(t *testing.T) {
	t.Parallel()

	runWithWorkerLines := func(t *testing.T, lines []string, respondToChallenge func(ChallengeItemMessage) string) error {
		t.Helper()
		workerInR, hostToWorkerW := io.Pipe()
		workerToHostR, workerOutW := io.Pipe()
		go func() {
			defer func() { _ = workerOutW.Close() }()
			br := bufio.NewReader(workerInR)
			_, _ = br.ReadBytes('\n') // consume INIT
			for _, ln := range lines {
				_, _ = io.WriteString(workerOutW, ln+"\n")
			}
			if respondToChallenge != nil {
				chalLine, err := br.ReadBytes('\n')
				if err == nil {
					var chal ChallengeItemMessage
					if json.Unmarshal(bytes.TrimSpace(chalLine), &chal) == nil {
						_, _ = io.WriteString(workerOutW, respondToChallenge(chal)+"\n")
					}
				}
			}
		}()
		cfg := SessionConfig{
			Init: InitMessage{
				Mode:         "calc",
				Targets:      []uint64{94},
				Format:       "sci",
				SciPrecision: 7,
			},
			ChallengePrimes: 16,
		}
		_, err := RunSessionStreams(context.Background(), hostToWorkerW, workerToHostR, cfg)
		_ = hostToWorkerW.Close()
		return err
	}

	mustJSON := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}

	// Wrong protocol version
	badVer := makeF94Commit()
	badVer.ProtocolVersion = 3
	if err := runWithWorkerLines(t, []string{mustJSON(badVer)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad version: got %v, want ErrProtocolViolation", err)
	}

	// PROOF_ITEM before COMMIT_ITEM
	earlyProof := ProofItemMessage{Type: "PROOF_ITEM", ProtocolVersion: 4, ItemIndex: 0, Residues: []uint64{1}}
	if err := runWithWorkerLines(t, []string{mustJSON(earlyProof)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("early proof: got %v, want ErrProtocolViolation", err)
	}

	// Wrong item_index
	badIdx := makeF94Commit()
	badIdx.ItemIndex = 1
	if err := runWithWorkerLines(t, []string{mustJSON(badIdx)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad item_index: got %v, want ErrProtocolViolation", err)
	}

	// Wrong bitlen
	badBitlen := makeF94Commit()
	badBitlen.Bitlen = 66
	if err := runWithWorkerLines(t, []string{mustJSON(badBitlen)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad bitlen: got %v, want ErrProtocolViolation", err)
	}

	// Wrong boundary_sha256
	badBound := makeF94Commit()
	badBound.BoundarySHA256 = strings.Repeat("0", 64)
	if err := runWithWorkerLines(t, []string{mustJSON(badBound)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad boundary_sha256: got %v, want ErrProtocolViolation", err)
	}

	// Wrong sci re-derivation
	badSci := makeF94Commit()
	badSci.Sci = "9.999999e+19"
	if err := runWithWorkerLines(t, []string{mustJSON(badSci)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad sci: got %v, want ErrProtocolViolation", err)
	}

	// parent_cassini_ok == false
	badCassini := makeF94Commit()
	badCassini.ParentCassiniOK = false
	if err := runWithWorkerLines(t, []string{mustJSON(badCassini)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad cassini: got %v, want ErrProtocolViolation", err)
	}

	// step_mod_ok == false
	badStep := makeF94Commit()
	badStep.StepModOK = false
	if err := runWithWorkerLines(t, []string{mustJSON(badStep)}, nil); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad step_mod_ok: got %v, want ErrProtocolViolation", err)
	}

	// Worker ERROR message
	errMsg := ErrorMessage{Type: "ERROR", ProtocolVersion: 4, Message: "OOM in worker"}
	if err := runWithWorkerLines(t, []string{mustJSON(errMsg)}, nil); !errors.Is(err, ErrWorkerError) {
		t.Errorf("worker ERROR: got %v, want ErrWorkerError", err)
	}

	// Wrong residue in PROOF_ITEM
	goodCommit := makeF94Commit()
	err := runWithWorkerLines(t, []string{mustJSON(goodCommit)}, func(chal ChallengeItemMessage) string {
		badRes := make([]uint64, len(chal.Primes))
		return mustJSON(ProofItemMessage{
			Type:            "PROOF_ITEM",
			ProtocolVersion: 4,
			ItemIndex:       0,
			Residues:        badRes,
		})
	})
	if !errors.Is(err, ErrChallengeMismatch) {
		t.Errorf("wrong residue: got %v, want ErrChallengeMismatch", err)
	}

	// DONE items_completed mismatch
	err = runWithWorkerLines(t, []string{mustJSON(goodCommit)}, func(chal ChallengeItemMessage) string {
		res := make([]uint64, len(chal.Primes))
		for i, p := range chal.Primes {
			res[i], _ = oracle.FastDoublingModUint64(94, p)
		}
		proofLine := mustJSON(ProofItemMessage{Type: "PROOF_ITEM", ProtocolVersion: 4, ItemIndex: 0, Residues: res})
		doneLine := mustJSON(DoneMessage{Type: "DONE", ProtocolVersion: 4, ItemsCompleted: 2})
		return proofLine + "\n" + doneLine
	})
	if !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad DONE items_completed: got %v, want ErrProtocolViolation", err)
	}
}

func TestProtocolRejectsDisallowedWorkerBinary(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"", "bash", "sh", "cmd.exe", "/usr/bin/echo", "powershell.exe"} {
		_, err := RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: bad,
			Init:             InitMessage{Mode: "calc", Targets: []uint64{94}, Format: "sci"},
		})
		if !errors.Is(err, ErrWorkerBinaryDisallowed) {
			t.Errorf("worker %q: got %v, want ErrWorkerBinaryDisallowed", bad, err)
		}
	}

	// Allowed name that does not exist on disk -> ErrWorkerBinaryMissing.
	missing := filepath.Join(t.TempDir(), "fibtitan-cpu")
	_, err := RunWorkerProcess(context.Background(), SessionConfig{
		WorkerBinaryPath: missing,
		Init:             InitMessage{Mode: "calc", Targets: []uint64{94}, Format: "sci"},
	})
	if !errors.Is(err, ErrWorkerBinaryMissing) {
		t.Errorf("missing worker: got %v, want ErrWorkerBinaryMissing", err)
	}
}

func TestProtocolKillsWorkerOnHandshakeError(t *testing.T) {
	workerBin := makeFakeAllowedWorkerBinary(t, "fibtitan-cpu")
	t.Setenv(testWorkerModeEnv, "hang_after_bad_line")

	start := time.Now()
	_, err := RunWorkerProcess(context.Background(), SessionConfig{
		WorkerBinaryPath: workerBin,
		Init: InitMessage{
			Mode:         "calc",
			Targets:      []uint64{94},
			Format:       "sci",
			SciPrecision: 7,
		},
		ChallengePrimes: 16,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, ErrProtocolViolation) {
		t.Fatalf("expected ErrProtocolViolation, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("worker was not killed immediately on handshake error: elapsed=%v", elapsed)
	}
}

func TestProtocolBinModeAtomicPublishAndCleanupOnFailure(t *testing.T) {
	workerBin := makeFakeAllowedWorkerBinary(t, "fibtitan-cpu")

	// 1. Happy path: valid .fibc.tmp verified in O(1) RAM and atomically renamed to FinalOutputPath.
	t.Run("AtomicPublishSuccess", func(t *testing.T) {
		t.Setenv(testWorkerModeEnv, "bin_ok")
		outDir := t.TempDir()
		finalPath := filepath.Join(outDir, "fib_94.fibc")

		res, err := RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Mode:         "calc",
				Targets:      []uint64{94},
				Format:       "bin",
				SciPrecision: 7,
				LeafLimbs:    64,
				Regime:       "R2",
			},
			ChallengePrimes: 16,
			FinalOutputPath: finalPath,
			EmitV11Stats:    true,
		})
		if err != nil {
			t.Fatalf("RunWorkerProcess(bin_ok) failed: %v", err)
		}
		if len(res.Items) != 1 || res.Items[0].FIBCSHA256 != "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc" {
			t.Fatalf("unexpected result: %+v", res.Items)
		}
		if _, statErr := os.Stat(finalPath); statErr != nil {
			t.Fatalf("final output missing: %v", statErr)
		}
		entries, err := os.ReadDir(outDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "fib_94.fibc" {
			t.Fatalf("expected only fib_94.fibc in outDir, got %v (err=%v)", entries, err)
		}
	})

	// 2. Corrupt .fibc.tmp: ErrCommittedFileMismatch, tmp removed, FinalOutputPath absent.
	t.Run("CorruptTmpPurgedAndNotPublished", func(t *testing.T) {
		t.Setenv(testWorkerModeEnv, "bin_corrupt")
		outDir := t.TempDir()
		finalPath := filepath.Join(outDir, "fib_94.fibc")

		_, err := RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Mode:         "calc",
				Targets:      []uint64{94},
				Format:       "bin",
				SciPrecision: 7,
			},
			ChallengePrimes: 16,
			FinalOutputPath: finalPath,
		})
		if !errors.Is(err, ErrCommittedFileMismatch) {
			t.Fatalf("expected ErrCommittedFileMismatch, got %v", err)
		}
		entries, rErr := os.ReadDir(outDir)
		if rErr != nil || len(entries) != 0 {
			t.Fatalf("expected 0 residual files in outDir after corruption, got %v (err=%v)", entries, rErr)
		}
	})

	// 3. Non-zero worker exit after DONE.
	t.Run("NonZeroExitAfterDone", func(t *testing.T) {
		t.Setenv(testWorkerModeEnv, "nonzero_after_done")
		_, err := RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Mode:         "calc",
				Targets:      []uint64{94},
				Format:       "sci",
				SciPrecision: 7,
			},
			ChallengePrimes: 16,
		})
		if !errors.Is(err, ErrWorkerError) {
			t.Fatalf("expected ErrWorkerError on non-zero exit, got %v", err)
		}
	})

	// 4. Sci mode success (v1 certificate) and missing FinalOutputPath in bin mode.
	t.Run("SciModeV1AndMissingBinPath", func(t *testing.T) {
		t.Setenv(testWorkerModeEnv, "sci_ok")
		res, err := RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Targets: []uint64{94},
			},
			EmitV11Stats: false,
		})
		if err != nil {
			t.Fatalf("RunWorkerProcess(sci_ok) failed: %v", err)
		}
		if len(res.Items) != 1 || res.Items[0].Certificate.CertVersion != oracle.CertVersionV1 {
			t.Fatalf("expected titancert-v1, got %+v", res.Items)
		}

		_, err = RunWorkerProcess(context.Background(), SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Mode:    "calc",
				Targets: []uint64{94},
				Format:  "bin",
			},
		})
		if !errors.Is(err, ErrProtocolViolation) {
			t.Fatalf("expected ErrProtocolViolation for bin without FinalOutputPath, got %v", err)
		}
	})

	// 5. Context cancellation kills worker and propagates context.Canceled.
	t.Run("ContextCanceledKillsWorker", func(t *testing.T) {
		t.Setenv(testWorkerModeEnv, "hang_after_bad_line")
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := RunWorkerProcess(cctx, SessionConfig{
			WorkerBinaryPath: workerBin,
			Init: InitMessage{
				Mode:    "calc",
				Targets: []uint64{94},
				Format:  "sci",
			},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}

type failIO struct{}

func (failIO) Read([]byte) (int, error)  { return 0, errors.New("read failed") }
func (failIO) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestProtocolValidationAndEdgeCoverage(t *testing.T) {
	t.Parallel()

	// normalizeSessionConfig edge cases.
	if _, err := RunSessionStreams(context.Background(), &bytes.Buffer{}, strings.NewReader(""), SessionConfig{}); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("empty targets: got %v", err)
	}
	if _, err := RunSessionStreams(context.Background(), &bytes.Buffer{}, strings.NewReader(""), SessionConfig{
		Init: InitMessage{Targets: []uint64{94}, SciPrecision: 99},
	}); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad sci_precision: got %v", err)
	}
	if _, err := RunSessionStreams(context.Background(), &bytes.Buffer{}, strings.NewReader(""), SessionConfig{
		Init:            InitMessage{Targets: []uint64{94}},
		ChallengePrimes: 8,
	}); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("bad challenge_primes: got %v", err)
	}
	if _, err := RunSessionStreams(context.Background(), nil, strings.NewReader(""), SessionConfig{
		Init: InitMessage{Targets: []uint64{94}},
	}); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("nil stdin: got %v", err)
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunSessionStreams(cctx, &bytes.Buffer{}, strings.NewReader(""), SessionConfig{
		Init: InitMessage{Targets: []uint64{94}},
	}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled context: got %v", err)
	}
	if _, err := RunSessionStreams(context.Background(), failIO{}, strings.NewReader(""), SessionConfig{
		Init: InitMessage{Targets: []uint64{94}},
	}); err == nil {
		t.Error("expected INIT write error")
	}

	// readNextControlMsg edge cases: EOF, no trailing newline, CRLF, reader error.
	if _, err := readNextControlMsg(bufio.NewReader(strings.NewReader(""))); !errors.Is(err, io.EOF) {
		t.Errorf("empty stream: got %v, want io.EOF", err)
	}
	gotNoNL, err := readNextControlMsg(bufio.NewReader(strings.NewReader("{\"ok\":true}\r")))
	if err != nil || string(gotNoNL) != "{\"ok\":true}" {
		t.Errorf("no-NL CRLF line: got %q err=%v", string(gotNoNL), err)
	}
	if _, rErr := readNextControlMsg(bufio.NewReader(failIO{})); rErr == nil {
		t.Error("expected reader error from readNextControlMsg")
	}

	// writeJSONLine oversized outgoing line.
	huge := map[string]string{"pad": strings.Repeat("z", MaxLineBytes+10)}
	if wErr := writeJSONLine(&bytes.Buffer{}, huge); !errors.Is(wErr, ErrLineTooLong) {
		t.Errorf("oversized writeJSONLine: got %v, want ErrLineTooLong", wErr)
	}

	// boundedRingBuffer edge cases.
	rb := newBoundedRingBuffer(8)
	if n, wErr := rb.Write(nil); n != 0 || wErr != nil || rb.Len() != 0 || rb.String() != "" {
		t.Errorf("empty ring write: n=%d err=%v len=%d s=%q", n, wErr, rb.Len(), rb.String())
	}
	if durationToUint64MS(-time.Millisecond) != 0 {
		t.Error("expected 0 for negative duration")
	}
	if isLowerHex64("ABCD") || isLowerHex64(strings.Repeat("G", 64)) {
		t.Error("expected isLowerHex64 to reject short or non-hex strings")
	}

	// validateCommitMessage & validateProofMessage branches.
	initWithMerkle := InitMessage{SciPrecision: 7, MerkleChunkBytes: 1 << 20}
	badEngine := makeF94Commit()
	badEngine.Engine = ""
	if vErr := validateCommitMessage(&badEngine, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("empty engine: got %v", vErr)
	}
	badLimbs := makeF94Commit()
	badLimbs.Limbs = 99
	if vErr := validateCommitMessage(&badLimbs, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad limbs: got %v", vErr)
	}
	badHex := makeF94Commit()
	badHex.FIBCSHA256 = "not-hex"
	if vErr := validateCommitMessage(&badHex, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad hex: got %v", vErr)
	}
	badWin := makeF94Commit()
	badWin.LowLimbs = []uint64{1}
	if vErr := validateCommitMessage(&badWin, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad window: got %v", vErr)
	}
	badLow := makeF94Commit()
	badLow.LowLimbs = []uint64{1, 1}
	badLow.BoundarySHA256 = fibc.BoundarySHA256(94, 65, 2, badLow.LowLimbs, badLow.TopLimbs)
	if vErr := validateCommitMessage(&badLow, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad low limbs: got %v", vErr)
	}
	badTop := makeF94Commit()
	badTop.TopLimbs = []uint64{1, 2}
	badTop.BoundarySHA256 = fibc.BoundarySHA256(94, 65, 2, badTop.LowLimbs, badTop.TopLimbs)
	if vErr := validateCommitMessage(&badTop, 0, 94, InitMessage{SciPrecision: 7}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad top limbs: got %v", vErr)
	}
	noMerkle := makeF94Commit()
	if vErr := validateCommitMessage(&noMerkle, 0, 94, initWithMerkle); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("missing merkle commitment: got %v", vErr)
	}
	goodMerkle := makeF94Commit()
	goodMerkle.MerkleChunkBytes = 1 << 20
	goodMerkle.MerkleRootSHA256 = strings.Repeat("a", 64)
	if vErr := validateCommitMessage(&goodMerkle, 0, 94, initWithMerkle); vErr != nil {
		t.Errorf("valid merkle commitment failed: %v", vErr)
	}

	if vErr := validateProofMessage(&ProofItemMessage{ItemIndex: 1}, 0, 94, []uint64{2}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad proof index: got %v", vErr)
	}
	if vErr := validateProofMessage(&ProofItemMessage{ItemIndex: 0, Residues: nil}, 0, 94, []uint64{2}); !errors.Is(vErr, ErrProtocolViolation) {
		t.Errorf("bad proof residues len: got %v", vErr)
	}

	// Unexpected message types for PROOF_ITEM and DONE, plus malformed PROGRESS and oversized line in stream.
	cfg := SessionConfig{Init: InitMessage{Targets: []uint64{94}, SciPrecision: 7}, ChallengePrimes: 16}
	doneRaw := `{"type":"DONE","protocol_version":4,"items_completed":1}` + "\n"
	if _, pErr := readProofMessage(context.Background(), bufio.NewReader(strings.NewReader(doneRaw)), cfg); !errors.Is(pErr, ErrProtocolViolation) {
		t.Errorf("unexpected type in readProofMessage: got %v", pErr)
	}
	proofRaw := `{"type":"PROOF_ITEM","protocol_version":4,"item_index":0,"residues":[]}` + "\n"
	if _, dErr := readDoneMessage(context.Background(), bufio.NewReader(strings.NewReader(proofRaw)), cfg); !errors.Is(dErr, ErrProtocolViolation) {
		t.Errorf("unexpected type in readDoneMessage: got %v", dErr)
	}
	if _, _, lErr := readNextNonProgress(context.Background(), bufio.NewReader(strings.NewReader(strings.Repeat("a", MaxLineBytes+2)+"\n")), cfg); !errors.Is(lErr, ErrLineTooLong) {
		t.Errorf("oversized line in readNextNonProgress: got %v", lErr)
	}
	if _, _, eErr := readNextNonProgress(context.Background(), bufio.NewReader(strings.NewReader(`{"type":"PROGRESS","protocol_version":4,"step":"bad"}`+"\n")), cfg); !errors.Is(eErr, ErrProtocolViolation) {
		t.Errorf("bad PROGRESS JSON: got %v", eErr)
	}
	if _, _, cErr := readNextNonProgress(cctx, bufio.NewReader(strings.NewReader(doneRaw)), cfg); !errors.Is(cErr, context.Canceled) {
		t.Errorf("canceled readNextNonProgress: got %v", cErr)
	}
	if _, fErr := runSingleItemExchange(context.Background(), bufio.NewReader(strings.NewReader(mustMarshalLine(makeF94Commit()))), &bytes.Buffer{}, 0, 94, SessionConfig{
		Init:            InitMessage{Targets: []uint64{94}, SciPrecision: 7},
		ChallengePrimes: 16,
		RandReader:      failIO{},
	}); fErr == nil {
		t.Error("expected error from failing RandReader")
	}
}

func mustMarshalLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

func TestVerifyCommittedFIBCFileMultiFrameAndMismatches(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	// Build a 2-frame file: F(10) followed by F(94).
	f10Limbs := []uint64{55}
	f94Limbs := []uint64{1293530146158671551, 1}
	var multiBuf bytes.Buffer
	sha10, err := fibc.WriteFrame(&multiBuf, 10, 6, f10Limbs)
	if err != nil {
		t.Fatalf("write F(10): %v", err)
	}
	sha94, err := fibc.WriteFrame(&multiBuf, 94, 65, f94Limbs)
	if err != nil {
		t.Fatalf("write F(94): %v", err)
	}

	multiPath := filepath.Join(tmpDir, "multi.fibc")
	if wErr := os.WriteFile(multiPath, multiBuf.Bytes(), 0o600); wErr != nil {
		t.Fatalf("write multi.fibc: %v", wErr)
	}

	items := []CommittedResult{
		{
			ItemIndex:      0,
			N:              10,
			Bitlen:         6,
			Limbs:          1,
			FIBCSHA256:     sha10,
			BoundarySHA256: fibc.BoundarySHA256(10, 6, 1, f10Limbs, f10Limbs),
		},
		{
			ItemIndex:      1,
			N:              94,
			Bitlen:         65,
			Limbs:          2,
			FIBCSHA256:     sha94,
			BoundarySHA256: fibc.BoundarySHA256(94, 65, 2, f94Limbs, f94Limbs),
		},
	}

	if vErr := verifyCommittedFIBCFile(multiPath, items); vErr != nil {
		t.Fatalf("verifyCommittedFIBCFile(multi) failed: %v", vErr)
	}

	// Fewer expected items than frames -> missing frame error.
	threeExpected := []CommittedResult{items[0], items[1], items[0]}
	if vErr := verifyCommittedFIBCFile(multiPath, threeExpected); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("missing frame: got %v, want ErrCommittedFileMismatch", vErr)
	}

	// Extra frame beyond expected count (>1 items).
	var threeBuf bytes.Buffer
	_, _ = threeBuf.Write(multiBuf.Bytes())
	_, _ = fibc.WriteFrame(&threeBuf, 10, 6, f10Limbs)
	threePath := filepath.Join(tmpDir, "three.fibc")
	if wErr := os.WriteFile(threePath, threeBuf.Bytes(), 0o600); wErr != nil {
		t.Fatalf("write three.fibc: %v", wErr)
	}
	if vErr := verifyCommittedFIBCFile(threePath, items); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("extra frame: got %v, want ErrCommittedFileMismatch", vErr)
	}

	// Metadata, fibc_sha256, and boundary_sha256 mismatches.
	badMeta := append([]CommittedResult(nil), items...)
	badMeta[1].N = 95
	if vErr := verifyCommittedFIBCFile(multiPath, badMeta); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("meta mismatch: got %v", vErr)
	}
	badSHA := append([]CommittedResult(nil), items...)
	badSHA[1].FIBCSHA256 = strings.Repeat("0", 64)
	if vErr := verifyCommittedFIBCFile(multiPath, badSHA); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("sha mismatch: got %v", vErr)
	}
	badBoundary := append([]CommittedResult(nil), items...)
	badBoundary[1].BoundarySHA256 = strings.Repeat("0", 64)
	if vErr := verifyCommittedFIBCFile(multiPath, badBoundary); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("boundary mismatch: got %v", vErr)
	}

	// Missing file and missing dir.
	if vErr := verifyCommittedFIBCFile(filepath.Join(tmpDir, "missing.fibc"), items[:1]); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("missing file: got %v", vErr)
	}
	if vErr := verifyCommittedFIBCFile(filepath.Join(tmpDir, "no-such-dir", "f.fibc"), items[:1]); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("missing dir: got %v", vErr)
	}
}

func TestInitPropagatesResolvedPlanAndHandlesOversizedDAG(t *testing.T) {
	t.Parallel()

	workerInR, hostToWorkerW := io.Pipe()
	workerToHostR, workerOutW := io.Pipe()

	var rawInitLine string
	var capturedInit InitMessage
	workerErrCh := make(chan error, 1)
	go func() {
		defer func() { _ = workerOutW.Close() }()
		br := bufio.NewReader(workerInR)
		line, err := br.ReadBytes('\n')
		if err != nil {
			workerErrCh <- err
			return
		}
		rawInitLine = strings.TrimRight(string(line), "\r\n")
		if err := json.Unmarshal([]byte(rawInitLine), &capturedInit); err != nil {
			workerErrCh <- err
			return
		}
		workerErrCh <- serveValidF94Session(br, workerOutW, capturedInit, false)
	}()

	// Build a large synthetic DAG (> 4096 bytes serialized) to verify automatic omission.
	bigNodes := make([]DAGNodePayload, 120)
	for i := range bigNodes {
		bigNodes[i] = DAGNodePayload{
			ID:      i,
			N:       uint64(i + 1),
			Op:      "ADD_DELTA",
			ParentA: i - 1,
			ParentB: -1,
			Delta:   1,
		}
	}
	cfg := SessionConfig{
		Init: InitMessage{
			Mode:           "list",
			Targets:        []uint64{94},
			Format:         "sci",
			SciPrecision:   7,
			PunchHole:      true,
			LeafLimbs:      3 << 26,
			Regime:         "R2",
			RAMBudgetBytes: 45 << 30,
			CompactMode:    "auto",
			DAG: &DAGPayload{
				Nodes:         bigNodes,
				TargetNodeIDs: []int{93},
			},
		},
		ChallengePrimes: 16,
		EmitV11Stats:    true,
	}

	res, err := RunSessionStreams(context.Background(), hostToWorkerW, workerToHostR, cfg)
	_ = hostToWorkerW.Close()
	if err != nil {
		t.Fatalf("RunSessionStreams oversized DAG failed: %v", err)
	}
	if wErr := <-workerErrCh; wErr != nil {
		t.Fatalf("mock worker failed: %v", wErr)
	}
	if len(rawInitLine) > MaxLineBytes {
		t.Errorf("INIT line length %d exceeds MaxLineBytes %d", len(rawInitLine), MaxLineBytes)
	}
	if capturedInit.DAG != nil {
		t.Error("expected oversized INIT.DAG to be omitted automatically")
	}
	if capturedInit.LeafLimbs != 3<<26 || capturedInit.RAMBudgetBytes != 45<<30 || len(res.Items) != 1 {
		t.Errorf("resolved plan fields lost: init=%+v items=%d", capturedInit, len(res.Items))
	}
}

func TestVerifyCommittedFIBCFileChecksMerkle(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	f94Limbs := []uint64{1293530146158671551, 1}
	var frameBuf bytes.Buffer
	sha94, err := fibc.WriteFrame(&frameBuf, 94, 65, f94Limbs)
	if err != nil {
		t.Fatalf("write F(94): %v", err)
	}
	singlePath := filepath.Join(tmpDir, "f94.fibc")
	if wErr := os.WriteFile(singlePath, frameBuf.Bytes(), 0o600); wErr != nil {
		t.Fatalf("write file: %v", wErr)
	}

	root, _, err := fibc.ComputeFileMerkleRoot(singlePath, fibc.DefaultMerkleChunkBytes)
	if err != nil {
		t.Fatalf("ComputeFileMerkleRoot: %v", err)
	}
	rootHex := fmt.Sprintf("%x", root)

	goodItem := []CommittedResult{{
		ItemIndex:        0,
		N:                94,
		Bitlen:           65,
		Limbs:            2,
		FIBCSHA256:       sha94,
		BoundarySHA256:   fibc.BoundarySHA256(94, 65, 2, f94Limbs, f94Limbs),
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
		MerkleRootSHA256: rootHex,
	}}
	if vErr := verifyCommittedFIBCFile(singlePath, goodItem); vErr != nil {
		t.Fatalf("valid single-frame Merkle verification failed: %v", vErr)
	}

	badMerkle := append([]CommittedResult(nil), goodItem...)
	badMerkle[0].MerkleRootSHA256 = strings.Repeat("0", 64)
	if vErr := verifyCommittedFIBCFile(singlePath, badMerkle); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("mismatched single-frame Merkle root: got %v, want ErrCommittedFileMismatch", vErr)
	}

	// Multi-frame per-frame Merkle verification (list mode).
	f10Limbs := []uint64{55}
	var f10Buf bytes.Buffer
	sha10, err := fibc.WriteFrame(&f10Buf, 10, 6, f10Limbs)
	if err != nil {
		t.Fatalf("write F(10): %v", err)
	}
	mb10, _ := fibc.NewMerkleBuilder(fibc.MinMerkleChunkBytes)
	_, _ = mb10.Write(f10Buf.Bytes())
	root10, _, _ := mb10.Sum()

	mb94, _ := fibc.NewMerkleBuilder(fibc.MinMerkleChunkBytes)
	_, _ = mb94.Write(frameBuf.Bytes())
	root94, _, _ := mb94.Sum()

	multiPath := filepath.Join(tmpDir, "multi_merkle.fibc")
	var multiRaw bytes.Buffer
	multiRaw.Write(f10Buf.Bytes())
	multiRaw.Write(frameBuf.Bytes())
	if wErr := os.WriteFile(multiPath, multiRaw.Bytes(), 0o600); wErr != nil {
		t.Fatalf("write multi_merkle.fibc: %v", wErr)
	}

	multiItems := []CommittedResult{
		{
			ItemIndex:        0,
			N:                10,
			Bitlen:           6,
			Limbs:            1,
			FIBCSHA256:       sha10,
			BoundarySHA256:   fibc.BoundarySHA256(10, 6, 1, f10Limbs, f10Limbs),
			MerkleChunkBytes: fibc.MinMerkleChunkBytes,
			MerkleRootSHA256: fmt.Sprintf("%x", root10),
		},
		{
			ItemIndex:        1,
			N:                94,
			Bitlen:           65,
			Limbs:            2,
			FIBCSHA256:       sha94,
			BoundarySHA256:   fibc.BoundarySHA256(94, 65, 2, f94Limbs, f94Limbs),
			MerkleChunkBytes: fibc.MinMerkleChunkBytes,
			MerkleRootSHA256: fmt.Sprintf("%x", root94),
		},
	}
	if vErr := verifyCommittedFIBCFile(multiPath, multiItems); vErr != nil {
		t.Fatalf("valid multi-frame Merkle verification failed: %v", vErr)
	}
	badMulti := append([]CommittedResult(nil), multiItems...)
	badMulti[1].MerkleRootSHA256 = strings.Repeat("f", 64)
	if vErr := verifyCommittedFIBCFile(multiPath, badMulti); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("mismatched multi-frame Merkle root: got %v, want ErrCommittedFileMismatch", vErr)
	}

	// Invalid MerkleChunkBytes, invalid Bitlen, and trailing bytes after multi-frame Merkle file.
	badChunk := append([]CommittedResult(nil), goodItem...)
	badChunk[0].MerkleChunkBytes = 3 << 20
	if vErr := verifyCommittedFIBCFile(singlePath, badChunk); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("invalid merkle chunk size: got %v", vErr)
	}
	badBitlenMulti := append([]CommittedResult(nil), multiItems...)
	badBitlenMulti[0].Bitlen = fibc.MaxBitlen + 1
	if vErr := verifyCommittedFIBCFile(multiPath, badBitlenMulti); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("invalid bitlen in multi merkle: got %v", vErr)
	}
	trailPath := filepath.Join(tmpDir, "multi_merkle_trail.fibc")
	_ = os.WriteFile(trailPath, append(multiRaw.Bytes(), 0x42), 0o600)
	if vErr := verifyCommittedFIBCFile(trailPath, multiItems); !errors.Is(vErr, ErrCommittedFileMismatch) {
		t.Errorf("trailing bytes in multi merkle: got %v", vErr)
	}
	// Oversized INIT even without DAG (> 4096 bytes) must fail with ErrLineTooLong.
	hugeTargets := make([]uint64, 1500)
	for i := range hugeTargets {
		hugeTargets[i] = 1000 + uint64(i)
	}
	if wErr := writeInitLine(&bytes.Buffer{}, &InitMessage{Type: "INIT", ProtocolVersion: 4, Targets: hugeTargets}); !errors.Is(wErr, ErrLineTooLong) {
		t.Errorf("oversized INIT without DAG: got %v, want ErrLineTooLong", wErr)
	}
}

func TestDoneMessageIOBackendModeDecode(t *testing.T) {
	t.Parallel()

	cfg := SessionConfig{Init: InitMessage{Targets: []uint64{94}, SciPrecision: 7}, ChallengePrimes: 16}

	withMode := `{"type":"DONE","protocol_version":4,"items_completed":1,"peak_disk_bytes":4096,"ram_peak_bytes":8192,"io_backend_mode":"pread_pool_direct","total_read_bytes":65536,"total_write_bytes":32768}` + "\n"
	msg, err := readDoneMessage(context.Background(), bufio.NewReader(strings.NewReader(withMode)), cfg)
	if err != nil {
		t.Fatalf("readDoneMessage with io_backend_mode failed: %v", err)
	}
	if msg.IOBackendMode != "pread_pool_direct" || msg.PeakDiskBytes != 4096 || msg.RAMPeakBytes != 8192 ||
		msg.TotalReadBytes != 65536 || msg.TotalWriteBytes != 32768 {
		t.Errorf("unexpected DONE with io_backend_mode: %+v", msg)
	}

	withoutMode := `{"type":"DONE","protocol_version":4,"items_completed":1,"peak_disk_bytes":0}` + "\n"
	msgLegacy, err := readDoneMessage(context.Background(), bufio.NewReader(strings.NewReader(withoutMode)), cfg)
	if err != nil {
		t.Fatalf("readDoneMessage legacy failed: %v", err)
	}
	if msgLegacy.IOBackendMode != "" || msgLegacy.ItemsCompleted != 1 || msgLegacy.TotalReadBytes != 0 || msgLegacy.TotalWriteBytes != 0 {
		t.Errorf("unexpected legacy DONE: %+v", msgLegacy)
	}
}
