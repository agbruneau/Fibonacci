package protocol_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
)

func TestHelperWorkerProcess(t *testing.T) {
	if os.Getenv("FIBCPUGPU_PROTOCOL_HELPER") != "hang" {
		return
	}
	// Block until terminated by signal or context kill.
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	<-ch
	os.Exit(0)
}

type splitMixReader struct {
	state uint64
	buf   [8]byte
	off   int
}

func (r *splitMixReader) Read(p []byte) (int, error) {
	for i := range p {
		if r.off == 0 || r.off >= len(r.buf) {
			r.state += 0x9e3779b97f4a7c15
			z := r.state
			z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
			z = (z ^ (z >> 27)) * 0x94d049bb133111eb
			z ^= z >> 31
			for j := 0; j < 8; j++ {
				r.buf[j] = byte(z >> (8 * j))
			}
			r.off = 0
		}
		p[i] = r.buf[r.off]
		r.off++
	}
	return len(p), nil
}

func makeDeterministicPrimeSource() io.Reader {
	return &splitMixReader{state: 0x123456789abcdef0}
}

func startFakeDAGWorker(
	t *testing.T,
	targets []uint64,
	planSHA string,
	fault string,
) (workerOut io.ReadCloser, workerIn io.WriteCloser, doneErr chan error) {
	t.Helper()
	wOutR, wOutW := io.Pipe()
	wInR, wInW := io.Pipe()
	doneErr = make(chan error, 1)

	go func() {
		defer func() {
			_ = wOutW.Close()
			_ = wInR.Close()
		}()

		initMsg := protocol.InitMsg{
			Type:            "INIT",
			ProtocolVersion: protocol.ProtocolVersion,
			Engine:          "cuda-3p64",
			Mode:            protocol.ModeDagList,
			ItemCount:       len(targets),
			PlanSHA256:      planSHA,
		}
		if err := writeJSONL(wOutW, initMsg); err != nil {
			doneErr <- err
			return
		}
		if fault == "oversize_line" {
			longLine := `{"type":"COMMIT_ITEM","pad":"` + strings.Repeat("a", 2025) + `"}` + "\n"
			if len(longLine) != 2049+8 {
				// Exact 2049 bytes including trailing '\n'.
				longLine = `{"x":"` + strings.Repeat("a", 2049-8) + `"}` + "\n"
			}
			_, err := io.WriteString(wOutW, longLine)
			doneErr <- err
			return
		}
		if fault == "premature_done" {
			doneMsg := protocol.DoneMsg{
				Type:            "DONE",
				ProtocolVersion: protocol.ProtocolVersion,
				ItemsVerified:   len(targets) - 1,
				TotalComputeMS:  1.0,
				TotalVerifyMS:   0.5,
			}
			doneErr <- writeJSONL(wOutW, doneMsg)
			return
		}

		br := bufio.NewReader(wInR)
		sumHex := strings.Repeat("a", 64)
		for idx, n := range targets {
			bl, sci, err := oracle.ExpectedBitLenAndSci(n, 7)
			if err != nil {
				doneErr <- err
				return
			}
			var limbs uint64
			if bl > 0 {
				limbs = (bl-1)/64 + 1
			}
			sendIdx := idx
			if fault == "out_of_order" && idx == 1 {
				sendIdx = 0
			}
			if fault == "bad_top_limb" && idx == len(targets)-1 {
				bl++
			}
			commit := protocol.CommitItemMsg{
				Type:            "COMMIT_ITEM",
				ProtocolVersion: protocol.ProtocolVersion,
				ItemIndex:       sendIdx,
				N:               n,
				Bitlen:          bl,
				NumLimbs:        limbs,
				StepOp:          "DOUBLE(2k)",
				SHA256:          sumHex,
				Sci:             sci,
				ComputeMS:       1.25,
			}
			if wErr := writeJSONL(wOutW, commit); wErr != nil {
				doneErr <- wErr
				return
			}

			chLine, err := br.ReadBytes('\n')
			if err != nil {
				doneErr <- err
				return
			}
			var chMsg protocol.ChallengeItemMsg
			if err := json.Unmarshal(chLine, &chMsg); err != nil {
				doneErr <- err
				return
			}
			fnStrs := make([]string, len(chMsg.Primes))
			fnm1Strs := make([]string, len(chMsg.Primes))
			for i, ps := range chMsg.Primes {
				p, pErr := strconv.ParseUint(ps, 10, 64)
				if pErr != nil {
					doneErr <- pErr
					return
				}
				fn, fnm1 := oracle.FastDoublingModPairUint64(n, p)
				if fault == "bad_residue" && i == 0 && idx == len(targets)-1 {
					fn ^= 1
				}
				fnStrs[i] = strconv.FormatUint(fn, 10)
				fnm1Strs[i] = strconv.FormatUint(fnm1, 10)
			}

			proof := protocol.ProofItemMsg{
				Type:            "PROOF_ITEM",
				ProtocolVersion: protocol.ProtocolVersion,
				ItemIndex:       idx,
				FnModP:          fnStrs,
				Fnm1ModP:        fnm1Strs,
				CassiniOK:       fault != "bad_cassini",
				StepCheckOK:     fault != "bad_step_check",
				TailZeroOK:      fault != "bad_tail_zero",
				VerifyMS:        0.4,
			}
			if err := writeJSONL(wOutW, proof); err != nil {
				doneErr <- err
				return
			}
		}

		itemsVerified := len(targets)
		if fault == "bad_done_items_verified" {
			itemsVerified++
		}
		doneMsg := protocol.DoneMsg{
			Type:            "DONE",
			ProtocolVersion: protocol.ProtocolVersion,
			ItemsVerified:   itemsVerified,
			TotalComputeMS:  5.0,
			TotalVerifyMS:   1.6,
		}
		err := writeJSONL(wOutW, doneMsg)
		if err == nil && fault == "bad_dag_trailing" {
			_, err = io.WriteString(wOutW, "unexpected\n")
		}
		doneErr <- err
	}()

	return wOutR, wInW, doneErr
}

func writeJSONL(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func TestProtocolV3StateMachineAndFaultInjection(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	planBytes := []byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"is_target":true}]}`)
	planPath, planSHA, err := protocol.WritePlanFile(tmpDir, planBytes)
	if err != nil {
		t.Fatalf("WritePlanFile: %v", err)
	}
	wantSum := sha256.Sum256(planBytes)
	if planSHA != hex.EncodeToString(wantSum[:]) {
		t.Fatalf("planSHA=%s, want %x", planSHA, wantSum)
	}

	// Nominal 4-milestone session -> atomic rename post-DONE.
	targets := []uint64{10, 93, 94, 1000}
	destPath := filepath.Join(tmpDir, "milestones.fibc")
	tmpPath, tmpFile, cErr := protocol.CreateTempPath(destPath)
	if cErr != nil {
		t.Fatalf("CreateTempPath: %v", cErr)
	}
	_, _ = tmpFile.WriteString("FIBC_PAYLOAD")
	_ = tmpFile.Close()

	wOut, wIn, doneErr := startFakeDAGWorker(t, targets, planSHA, "")
	cfg := protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            targets,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          7,
		ExpectedEngine:     "cuda-3p64",
		PrimeSource:        makeDeterministicPrimeSource(),
		DestPath:           destPath,
		TempPath:           tmpPath,
		PlanPath:           planPath,
	}
	res, err := protocol.RunSession(context.Background(), cfg, wOut, wIn)
	if err != nil {
		t.Fatalf("nominal RunSession failed: %v", err)
	}
	if wErr := <-doneErr; wErr != nil {
		t.Fatalf("worker goroutine err: %v", wErr)
	}
	if res.Done.ItemsVerified != 4 || len(res.Items) != 4 {
		t.Fatalf("unexpected result counts: %+v", res)
	}
	if _, sErr := os.Stat(destPath); sErr != nil {
		t.Fatalf("expected atomic committed dest %s: %v", destPath, sErr)
	}
	if _, sErr := os.Stat(tmpPath); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("expected tmpPath removed after rename, got err=%v", sErr)
	}
	if _, sErr := os.Stat(planPath); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("expected planPath cleaned after session, got err=%v", sErr)
	}

	// INIT with forbidden "targets" field alongside plan_sha256 must fail.
	badInitLine := fmt.Sprintf(`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"dag-list","item_count":2,"plan_sha256":%q,"targets":[10,20]}`+"\n", planSHA)
	if _, dErr := protocol.DecodeInit([]byte(badInitLine)); dErr == nil {
		t.Error("expected INIT rejection when targets present with plan_sha256")
	}

	// Fault injection matrix: every fault -> ExitVerify (3) and 0 output file + purged temp files.
	faults := []string{
		"oversize_line",
		"bad_top_limb",
		"bad_residue",
		"bad_cassini",
		"bad_step_check",
		"bad_tail_zero",
		"premature_done",
		"out_of_order",
	}
	for _, fault := range faults {
		faultDest := filepath.Join(tmpDir, "fault_"+fault+".fibc")
		fTmp, fFile, fcErr := protocol.CreateTempPath(faultDest)
		if fcErr != nil {
			t.Fatalf("CreateTempPath(%s): %v", fault, fcErr)
		}
		_, _ = fFile.WriteString("UNVERIFIED")
		_ = fFile.Close()

		fOut, fIn, _ := startFakeDAGWorker(t, targets, planSHA, fault)
		fCfg := protocol.Config{
			Mode:               protocol.ModeDagList,
			Targets:            targets,
			HasPlanFile:        true,
			ExpectedPlanSHA256: planSHA,
			Precision:          7,
			PrimeSource:        makeDeterministicPrimeSource(),
			DestPath:           faultDest,
			TempPath:           fTmp,
		}
		_, runErr := protocol.RunSession(context.Background(), fCfg, fOut, fIn)
		if runErr == nil {
			t.Fatalf("fault %q unexpectedly succeeded", fault)
		}
		code := protocol.MapWorkerExit(0, false, runErr)
		if code != 3 {
			t.Errorf("fault %q mapped exit=%d, want 3 (err=%v)", fault, code, runErr)
		}
		if _, sErr := os.Stat(faultDest); !errors.Is(sErr, os.ErrNotExist) {
			t.Errorf("fault %q left output file %s", fault, faultDest)
		}
		if _, sErr := os.Stat(fTmp); !errors.Is(sErr, os.ErrNotExist) {
			t.Errorf("fault %q left temp file %s", fault, fTmp)
		}
	}
}

func TestProtocolV3StreamModeAAndModeB(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	wantLastBL, wantLastSci, err := oracle.ExpectedBitLenAndSci(100, 7)
	if err != nil {
		t.Fatalf("oracle: %v", err)
	}
	start := uint64(90)
	end := uint64(100)
	step := uint64(1)
	count := uint64(11)
	seedMS := 1.0
	stepMS := 2.0
	totalBits := uint64(700)

	initMsg := protocol.InitMsg{
		Type:            "INIT",
		ProtocolVersion: protocol.ProtocolVersion,
		Engine:          "cpu-l1tiled",
		Mode:            protocol.ModeRange,
		Start:           &start,
		End:             &end,
		Step:            &step,
	}
	doneMsg := protocol.DoneMsg{
		Type:            "DONE",
		ProtocolVersion: protocol.ProtocolVersion,
		Count:           &count,
		SeedMS:          &seedMS,
		StepMS:          &stepMS,
		TotalComputeMS:  3.0,
		LastBitlen:      &wantLastBL,
		LastSci:         wantLastSci,
		TotalBits:       &totalBits,
	}

	// Mode A: IPC over worker stdout + atomic rename.
	var modeABuf bytes.Buffer
	_ = writeJSONL(&modeABuf, initMsg)
	_ = writeJSONL(&modeABuf, doneMsg)
	destA := filepath.Join(tmpDir, "rangeA.fibc")
	tmpA, fA, err := protocol.CreateTempPath(destA)
	if err != nil {
		t.Fatalf("CreateTempPath A: %v", err)
	}
	_ = fA.Close()
	_, err = protocol.RunSession(context.Background(), protocol.Config{
		Mode:      protocol.ModeRange,
		Start:     start,
		End:       end,
		Step:      step,
		Precision: 7,
		DestPath:  destA,
		TempPath:  tmpA,
	}, &modeABuf, ioDiscardCloser{})
	if err != nil {
		t.Fatalf("Mode A range failed: %v", err)
	}
	if _, sErr := os.Stat(destA); sErr != nil {
		t.Fatalf("Mode A missing dest %s: %v", destA, sErr)
	}

	// Mode B: raw stream on stdout, INIT/DONE in --ipc-out <tmp_ipc> (0600) cleaned after session.
	ipcPath := filepath.Join(tmpDir, "modeb.ipc.jsonl")
	fIPC, err := os.OpenFile(ipcPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("create ipcPath: %v", err)
	}
	_ = writeJSONL(fIPC, initMsg)
	_ = writeJSONL(fIPC, doneMsg)
	_ = fIPC.Close()

	destB := filepath.Join(tmpDir, "rangeB.fibc")
	tmpB, fB, err := protocol.CreateTempPath(destB)
	if err != nil {
		t.Fatalf("CreateTempPath B: %v", err)
	}
	_ = fB.Close()
	_, err = protocol.RunSession(context.Background(), protocol.Config{
		Mode:       protocol.ModeRange,
		Start:      start,
		End:        end,
		Step:       step,
		Precision:  7,
		DestPath:   destB,
		TempPath:   tmpB,
		IPCOutPath: ipcPath,
	}, bytes.NewReader(nil), ioDiscardCloser{})
	if err != nil {
		t.Fatalf("Mode B range failed: %v", err)
	}
	if _, sErr := os.Stat(ipcPath); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("Mode B did not purge ipcPath %s", ipcPath)
	}

	// Wrong DoneMsg.last_bitlen in range -> exit 3, 0 dest file.
	badBL := wantLastBL + 1
	badDone := doneMsg
	badDone.LastBitlen = &badBL
	var badBuf bytes.Buffer
	_ = writeJSONL(&badBuf, initMsg)
	_ = writeJSONL(&badBuf, badDone)
	destBad := filepath.Join(tmpDir, "rangeBad.fibc")
	tmpBad, fBad, _ := protocol.CreateTempPath(destBad)
	_ = fBad.Close()
	_, err = protocol.RunSession(context.Background(), protocol.Config{
		Mode:      protocol.ModeRange,
		Start:     start,
		End:       end,
		Step:      step,
		Precision: 7,
		DestPath:  destBad,
		TempPath:  tmpBad,
	}, &badBuf, ioDiscardCloser{})
	if code := protocol.MapWorkerExit(0, false, err); code != 3 {
		t.Fatalf("wrong last_bitlen got exit=%d, want 3 (err=%v)", code, err)
	}
	if _, sErr := os.Stat(destBad); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("wrong last_bitlen left dest %s", destBad)
	}
}

func TestTimeoutAndSIGINTCleanupExit5(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	destPath := filepath.Join(tmpDir, "canceled.fibc")
	tmpPath, tmpFile, err := protocol.CreateTempPath(destPath)
	if err != nil {
		t.Fatalf("CreateTempPath: %v", err)
	}
	_ = tmpFile.Close()
	ipcPath := filepath.Join(tmpDir, "canceled.ipc.jsonl")
	_ = os.WriteFile(ipcPath, []byte{}, 0o600)
	spillPath := filepath.Join(tmpDir, "worker.spill")
	_ = os.WriteFile(spillPath, []byte("spill"), 0o600)

	// 1. Timeout cancellation during active worker session -> exit 5 + temp cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperWorkerProcess$")
	cmd.Env = append(os.Environ(), "FIBCPUGPU_PROTOCOL_HELPER=hang")
	stdout, _ := cmd.StdoutPipe()
	stdin, _ := cmd.StdinPipe()
	if sErr := cmd.Start(); sErr != nil {
		t.Fatalf("start helper worker: %v", sErr)
	}

	_, runErr := protocol.RunSession(ctx, protocol.Config{
		Mode:       protocol.ModeCalc,
		Targets:    []uint64{10},
		DestPath:   destPath,
		TempPath:   tmpPath,
		IPCOutPath: ipcPath,
		SpillPaths: []string{spillPath},
	}, stdout, stdin)
	_ = cmd.Wait()

	if code := protocol.MapWorkerExit(0, ctx.Err() != nil, runErr); code != 5 {
		t.Fatalf("timeout session got exit=%d, want 5 (ctxErr=%v, runErr=%v)", code, ctx.Err(), runErr)
	}
	for _, p := range []string{destPath, tmpPath, ipcPath, spillPath} {
		if _, sErr := os.Stat(p); !errors.Is(sErr, os.ErrNotExist) {
			t.Errorf("file %s remained after timeout", p)
		}
	}

	// 2. Context cancellation simulating SIGINT -> exit 5 + temp cleanup.
	tmpPath2, tmpFile2, _ := protocol.CreateTempPath(destPath)
	_ = tmpFile2.Close()
	sigCtx, sigCancel := context.WithCancel(context.Background())
	cmd2 := exec.CommandContext(sigCtx, os.Args[0], "-test.run=^TestHelperWorkerProcess$")
	cmd2.Env = append(os.Environ(), "FIBCPUGPU_PROTOCOL_HELPER=hang")
	stdout2, _ := cmd2.StdoutPipe()
	stdin2, _ := cmd2.StdinPipe()
	if sErr := cmd2.Start(); sErr != nil {
		t.Fatalf("start helper worker 2: %v", sErr)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		sigCancel()
	}()
	_, runErr2 := protocol.RunSession(sigCtx, protocol.Config{
		Mode:     protocol.ModeCalc,
		Targets:  []uint64{10},
		DestPath: destPath,
		TempPath: tmpPath2,
	}, stdout2, stdin2)
	_ = cmd2.Wait()
	if code := protocol.MapWorkerExit(0, sigCtx.Err() != nil, runErr2); code != 5 {
		t.Fatalf("SIGINT/cancel got exit=%d, want 5 (err=%v)", code, runErr2)
	}
	if _, sErr := os.Stat(tmpPath2); !errors.Is(sErr, os.ErrNotExist) {
		t.Errorf("tmpPath2 %s remained after SIGINT cancel", tmpPath2)
	}
}

func TestProtocolV3ValidationEdgesAndExitMapping(t *testing.T) {
	t.Parallel()

	// Invalid Sci strings and hex validators.
	for _, s := range []string{"0", "1e+00", "1.000000e+00", "1.220016e+19"} {
		if !protocol.IsValidSciString(s) {
			t.Errorf("expected valid sci string %q", s)
		}
	}
	for _, s := range []string{"", "-1e+02", "1e+1", "0.5e+02", "1.e+02", "1x+02", "1." + strings.Repeat("0", 35) + "e+02"} {
		if protocol.IsValidSciString(s) {
			t.Errorf("expected invalid sci string %q", s)
		}
	}

	// Strict decoding rejections across INIT / COMMIT_ITEM / PROOF_ITEM / DONE.
	badLines := []string{
		"",
		`{"type":"INIT"}`, // missing newline
		"not json\n",
		`{"type":"INIT","type":"INIT"}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1} trailing` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1,"extra":1}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":null,"mode":"calc","item_count":1}` + "\n",
		`{"type":"INIT","protocol_version":2,"engine":"cuda-3p64","mode":"calc","item_count":1}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"unknown-eng","mode":"calc","item_count":1}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":0}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"stride","start":0,"end":10,"step":0}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"range","start":10,"end":5}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1,"plan_sha256":"bad"}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"weird","item_count":1}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1.5}` + "\n",
	}
	for _, line := range badLines {
		if _, err := protocol.DecodeInit([]byte(line)); err == nil {
			t.Errorf("DecodeInit accepted bad line %q", line)
		}
	}

	sum64 := strings.Repeat("b", 64)
	badCommits := []string{
		`{"type":"INIT","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":1}`,
		`{"type":"DONE","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":1}` + "\n",
		`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":1}` + "\n",
		`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"bad","sci":"1e+00","compute_ms":1}` + "\n",
		`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"` + sum64 + `","sci":"bad","compute_ms":1}` + "\n",
		`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":-1}` + "\n",
		`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":-1,"n":1,"bitlen":1,"num_limbs":1,"step_op":"x","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":1}` + "\n",
	}
	for _, line := range badCommits {
		if _, err := protocol.DecodeCommitItem([]byte(line)); err == nil {
			t.Errorf("DecodeCommitItem accepted bad line %q", line)
		}
	}

	pArr := `["1","2","3","4","5","6","7","8"]`
	badProofs := []string{
		`{"type":"DONE","protocol_version":3,"item_index":0,"fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n",
		`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":["1"],"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n",
		`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":["x","2","3","4","5","6","7","8"],"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n",
		`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":` + pArr + `,"fnm1_mod_p":["1","x","3","4","5","6","7","8"],"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n",
		`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":-1}` + "\n",
		`{"type":"PROOF_ITEM","protocol_version":3,"item_index":"x","fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n",
	}
	for _, line := range badProofs {
		if _, err := protocol.DecodeProofItem([]byte(line)); err == nil {
			t.Errorf("DecodeProofItem accepted bad line %q", line)
		}
	}

	// Reject 6th STREAM_DONE type and bad DONE variants.
	badDones := []string{
		`{"type":"STREAM_DONE","protocol_version":3,"total_compute_ms":1}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":-1}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"seed_ms":-1}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"step_ms":-1}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"last_sci":"bad"}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"sha256_file":"bad"}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"digest":{"xor64":"bad","sum64":"0000000000000000","indexed_mix_xor64":"0000000000000000"}}` + "\n",
		`{"type":"DONE","protocol_version":3,"total_compute_ms":1,"count":"bad"}` + "\n",
	}
	for _, line := range badDones {
		if _, err := protocol.DecodeDone([]byte(line)); err == nil {
			t.Errorf("DecodeDone accepted bad line %q", line)
		}
	}

	// Valid stream DONE with digest + trailing line detection + Mode A stream + plan/engine mismatches.
	goodStreamDone := `{"type":"DONE","protocol_version":3,"count":10,"total_compute_ms":1.0,"digest":{"xor64":"0123456789abcdef","sum64":"0123456789abcdef","indexed_mix_xor64":"0123456789abcdef"}}` + "\n"
	if _, err := protocol.DecodeDone([]byte(goodStreamDone)); err != nil {
		t.Fatalf("DecodeDone rejected valid stream DONE: %v", err)
	}

	// Unterminated JSONL missing '\n' returns ErrProtocolViolation.
	br := bufio.NewReader(strings.NewReader(`{"type":"INIT"`))
	if _, err := protocol.ReadBoundedJSONLine(br); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("missing newline err=%v, want ErrProtocolViolation", err)
	}
	// Trailing line after stream DONE fails.
	streamInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-stream","mode":"stream","start":0,"end":9}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(streamInit+goodStreamDone+goodStreamDone), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("trailing line after DONE err=%v, want ErrProtocolViolation", err)
	}

	// Engine, Mode, PlanSHA256 mismatch checks & invalid Mode B for calc.
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, IPCOutPath: filepath.Join(t.TempDir(), "unused.ipc"),
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("Mode B on calc err=%v, want ErrProtocolViolation", err)
	}
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, ExpectedEngine: "cuda-stream", Start: 0, End: 9,
	}, strings.NewReader(streamInit+goodStreamDone), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("ExpectedEngine mismatch err=%v", err)
	}
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStride, Start: 0, End: 9,
	}, strings.NewReader(streamInit+goodStreamDone), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("Mode mismatch err=%v", err)
	}

	// MapWorkerExit table.
	if got := protocol.MapWorkerExit(0, false, nil); got != 0 {
		t.Errorf("MapWorkerExit(0, false, nil)=%d", got)
	}
	if got := protocol.MapWorkerExit(4, false, nil); got != 4 {
		t.Errorf("MapWorkerExit(4, false, nil)=%d", got)
	}
	if got := protocol.MapWorkerExit(1, false, nil); got != 4 {
		t.Errorf("MapWorkerExit(1, false, nil)=%d", got)
	}
	if got := protocol.MapWorkerExit(2, false, nil); got != 3 {
		t.Errorf("MapWorkerExit(2, false, nil)=%d", got)
	}
	if got := protocol.MapWorkerExit(0, false, protocol.ErrWorkerInfra); got != 4 {
		t.Errorf("MapWorkerExit(infra)=%d", got)
	}
	if got := protocol.MapWorkerExit(0, false, errors.New("unknown err")); got != 3 {
		t.Errorf("MapWorkerExit(generic)=%d", got)
	}

	calcInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-c2","mode":"calc","item_count":1,"targets":[0]}` + "\n"
	calcCommit := `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":0,"bitlen":0,"num_limbs":0,"step_op":"SMALL","sha256":"` + sum64 + `","sci":"0","compute_ms":0.1}` + "\n"
	calcDone := `{"type":"DONE","protocol_version":3,"items_verified":1,"total_compute_ms":0.2,"total_verify_ms":0.1}` + "\n"
	// Check Mode B nonexistent ipcOutPath -> ErrWorkerInfra.
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 10, IPCOutPath: filepath.Join(t.TempDir(), "missing.ipc"),
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(err, protocol.ErrWorkerInfra) {
		t.Errorf("missing Mode B ipc file err=%v, want ErrWorkerInfra", err)
	}
	// Check PlanSHA256 mismatch and item_count mismatch.
	badPlanInit := `{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"dag-list","item_count":1,"plan_sha256":"` + sum64 + `"}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeDagList, Targets: []uint64{0}, ExpectedPlanSHA256: strings.Repeat("a", 64),
	}, strings.NewReader(badPlanInit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("plan_sha256 mismatch err=%v", err)
	}
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0, 1},
	}, strings.NewReader(calcInit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("item_count mismatch err=%v", err)
	}
	// COMMIT_ITEM wrong n / sci / num_limbs.
	wrongNCommit := `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":1,"bitlen":0,"num_limbs":0,"step_op":"SMALL","sha256":"` + sum64 + `","sci":"0","compute_ms":0.1}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0},
	}, strings.NewReader(calcInit+wrongNCommit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("wrong N commit err=%v", err)
	}
	wrongSciCommit := `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":0,"bitlen":0,"num_limbs":0,"step_op":"SMALL","sha256":"` + sum64 + `","sci":"1e+00","compute_ms":0.1}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0},
	}, strings.NewReader(calcInit+wrongSciCommit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("wrong Sci commit err=%v", err)
	}
	wrongLimbCommit := `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":0,"bitlen":0,"num_limbs":1,"step_op":"SMALL","sha256":"` + sum64 + `","sci":"0","compute_ms":0.1}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0},
	}, strings.NewReader(calcInit+wrongLimbCommit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("wrong NumLimbs commit err=%v", err)
	}
	// Wrong PROOF_ITEM item_index.
	wrongProofIdx := `{"type":"PROOF_ITEM","protocol_version":3,"item_index":1,"fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0}, PrimeSource: makeDeterministicPrimeSource(),
	}, strings.NewReader(calcInit+calcCommit+wrongProofIdx), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("wrong proof idx err=%v", err)
	}
	// Stream DONE with count=0 rejected.
	zeroStreamDone := `{"type":"DONE","protocol_version":3,"count":0,"total_compute_ms":1.0}` + "\n"
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(streamInit+zeroStreamDone), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("count=0 stream DONE err=%v", err)
	}
	// Stride INIT -> DONE validates lastN = 9 (start=0, end=10, step=3).
	bl9, _, _ := oracle.ExpectedBitLenAndSci(9, 7)
	strideInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-stride","mode":"stride","start":0,"end":10,"step":3}` + "\n"
	strideDone := fmt.Sprintf(`{"type":"DONE","protocol_version":3,"count":4,"total_compute_ms":1.0,"last_bitlen":%d,"last_sci":"3.400000e+01"}`+"\n", bl9)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStride, Start: 0, End: 10, Step: 3,
	}, strings.NewReader(strideInit+strideDone), ioDiscardCloser{}); err != nil {
		t.Errorf("stride valid RunSession failed: %v", err)
	}
	_ = calcDone

	protocol.CleanupTempFiles("", filepath.Join(t.TempDir(), "nonexistent.tmp"))

	// Multi-chunk ReadBoundedJSONLine via tiny bufio buffer (< line length), plus malformed JSON tokens.
	smallBR := bufio.NewReaderSize(strings.NewReader(streamInit), 16)
	gotLine, err := protocol.ReadBoundedJSONLine(smallBR)
	if err != nil || string(gotLine) != streamInit {
		t.Fatalf("small bufio ReadBoundedJSONLine = (%q, %v), want %q", gotLine, err, streamInit)
	}
	for _, badTok := range []string{"[]\n", `{"a":` + "\n", `{1:2}` + "\n", `{"a":bad}` + "\n", `{"a":1` + "\n"} {
		if _, dErr := protocol.DecodeInit([]byte(badTok)); dErr == nil {
			t.Errorf("DecodeInit accepted malformed JSON %q", badTok)
		}
	}

	// WritePlanFile default empty dir + error on nonexistent dir, CreateTempPath error, AtomicFileCommit error.
	pDef, _, wErr := protocol.WritePlanFile("", []byte(`{}`))
	if wErr != nil {
		t.Fatalf("WritePlanFile empty dir err=%v", wErr)
	}
	protocol.CleanupTempFiles(pDef)

	subTmp := t.TempDir()
	missingDir := filepath.Join(subTmp, "no_such_dir")
	if _, _, wpErr := protocol.WritePlanFile(missingDir, []byte(`{}`)); wpErr == nil {
		t.Error("expected WritePlanFile error on missing dir")
	}
	if _, _, ctErr := protocol.CreateTempPath(filepath.Join(missingDir, "out.fibc")); ctErr == nil {
		t.Error("expected CreateTempPath error on missing dir")
	}
	if afErr := protocol.AtomicFileCommit(filepath.Join(missingDir, "missing.tmp"), filepath.Join(subTmp, "x.fibc")); afErr == nil {
		t.Error("expected AtomicFileCommit error on missing tmp")
	}
	badTmp, badF, btErr := protocol.CreateTempPath(filepath.Join(subTmp, "commit_fail.fibc"))
	if btErr != nil {
		t.Fatalf("CreateTempPath commit_fail: %v", btErr)
	}
	_ = badF.Close()
	if afErr := protocol.AtomicFileCommit(badTmp, filepath.Join(missingDir, "dest.fibc")); afErr == nil {
		t.Error("expected AtomicFileCommit rename error into missing dir")
	}
	protocol.CleanupTempFiles(badTmp)

	// Mode B error paths: invalid IPC content and failing workerOut reader.
	badIPC := filepath.Join(subTmp, "bad_modeb.ipc")
	if wErr2 := os.WriteFile(badIPC, []byte("not-json\n"), 0o600); wErr2 != nil {
		t.Fatalf("write badIPC: %v", wErr2)
	}
	if _, rErr2 := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9, IPCOutPath: badIPC,
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(rErr2, protocol.ErrProtocolViolation) {
		t.Errorf("Mode B corrupt IPC err=%v", rErr2)
	}
	if _, rErr3 := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9, IPCOutPath: badIPC,
	}, errReader{err: errors.New("pipe broken")}, ioDiscardCloser{}); !errors.Is(rErr3, protocol.ErrWorkerInfra) {
		t.Errorf("Mode B stdout read err=%v, want ErrWorkerInfra", rErr3)
	}

	// Mode A: single calc target matching nominal flow + DONE items_verified mismatch.
	calcProof := `{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":["0","0","0","0","0","0","0","0"],"fnm1_mod_p":["1","1","1","1","1","1","1","1"],"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":0.2}` + "\n"
	badDoneCount := `{"type":"DONE","protocol_version":3,"items_verified":9,"total_compute_ms":0.2,"total_verify_ms":0.1}` + "\n"
	if _, mErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0}, PrimeSource: makeDeterministicPrimeSource(),
	}, strings.NewReader(calcInit+calcCommit+calcProof+badDoneCount), ioDiscardCloser{}); !errors.Is(mErr, protocol.ErrVerifyMismatch) {
		t.Errorf("bad DONE items_verified err=%v, want ErrVerifyMismatch", mErr)
	}
	if resOK, okErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0}, PrimeSource: makeDeterministicPrimeSource(),
	}, strings.NewReader(calcInit+calcCommit+calcProof+calcDone), ioDiscardCloser{}); okErr != nil || len(resOK.Items) != 1 {
		t.Errorf("nominal single calc RunSession failed: res=%+v err=%v", resOK, okErr)
	}

	// Pre-canceled RunSession returns context.Canceled immediately and cleans temp paths.
	preCanceled, preCancel := context.WithCancel(context.Background())
	preCancel()
	if _, pErr := protocol.RunSession(preCanceled, protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0},
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(pErr, context.Canceled) {
		t.Errorf("pre-canceled RunSession err=%v, want context.Canceled", pErr)
	}

	// EncodeChallengeItem encodes 8 challenge primes inside <= 2048 B.
	chBytes, chErr := protocol.EncodeChallengeItem(0, [8]uint64{2, 3, 5, 7, 11, 13, 17, 19})
	if chErr != nil || len(chBytes) > protocol.MaxLineBytes || !strings.Contains(string(chBytes), "CHALLENGE_ITEM") {
		t.Fatalf("EncodeChallengeItem = (%q, %v)", chBytes, chErr)
	}

	// Failed CHALLENGE_ITEM write returns ErrWorkerInfra.
	if _, wFailErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{0}, PrimeSource: makeDeterministicPrimeSource(),
	}, strings.NewReader(calcInit+calcCommit), failingWriteCloser{}); !errors.Is(wFailErr, protocol.ErrWorkerInfra) {
		t.Errorf("failing workerIn write err=%v, want ErrWorkerInfra", wFailErr)
	}

	// Mode B IPC with empty / malformed second line / missing last_bitlen in range.
	emptyIPC := filepath.Join(subTmp, "empty.ipc")
	_ = os.WriteFile(emptyIPC, nil, 0o600)
	if _, eErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 5, IPCOutPath: emptyIPC,
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(eErr, protocol.ErrUnexpectedWorkerEOF) {
		t.Errorf("empty Mode B ipc err=%v, want ErrUnexpectedWorkerEOF", eErr)
	}

	noLastBLIPC := filepath.Join(subTmp, "nolastbl.ipc")
	rangeInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-l1tiled","mode":"range","start":0,"end":5,"step":1}` + "\n"
	rangeNoBLDone := `{"type":"DONE","protocol_version":3,"count":6,"total_compute_ms":1.0}` + "\n"
	_ = os.WriteFile(noLastBLIPC, []byte(rangeInit+rangeNoBLDone), 0o600)
	if _, nbErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 5, IPCOutPath: noLastBLIPC,
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(nbErr, protocol.ErrVerifyMismatch) {
		t.Errorf("Mode B range missing last_bitlen err=%v, want ErrVerifyMismatch", nbErr)
	}

	// Mode B wrong DONE framing / missing DONE line / mode mismatch inside IPCOutPath.
	oneLineIPC := filepath.Join(subTmp, "oneline.ipc")
	_ = os.WriteFile(oneLineIPC, []byte(rangeInit), 0o600)
	if _, olErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 5, IPCOutPath: oneLineIPC,
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(olErr, protocol.ErrUnexpectedWorkerEOF) {
		t.Errorf("Mode B missing DONE err=%v, want ErrUnexpectedWorkerEOF", olErr)
	}

	badModeIPC := filepath.Join(subTmp, "badmode.ipc")
	_ = os.WriteFile(badModeIPC, []byte(streamInit+goodStreamDone), 0o600)
	if _, bmErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 5, IPCOutPath: badModeIPC,
	}, strings.NewReader(""), ioDiscardCloser{}); !errors.Is(bmErr, protocol.ErrProtocolViolation) {
		t.Errorf("Mode B mode mismatch err=%v, want ErrProtocolViolation", bmErr)
	}

	// Additional message decoding error edges & AtomicFileCommit failure post-DONE.
	for _, line := range []string{
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"dag-list","item_count":17,"targets":[1]}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64"}` + "\n",
		`{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1,"targets":[10]}` + "\n",
	} {
		msg, err := protocol.DecodeInit([]byte(line))
		if strings.Contains(line, `"targets":[10]`) {
			if err != nil || len(msg.Targets) != 1 {
				t.Errorf("valid short INIT failed: %v", err)
			}
		} else if err == nil {
			t.Errorf("expected DecodeInit failure for %q", line)
		}
	}
	if _, err := protocol.DecodeProofItem([]byte(`{"type":"PROOF_ITEM","protocol_version":2,"item_index":0,"fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1}` + "\n")); err == nil {
		t.Error("expected PROOF_ITEM v2 rejection")
	}
	if _, err := protocol.DecodeDone([]byte(`{"type":"DONE","protocol_version":2,"total_compute_ms":1}` + "\n")); err == nil {
		t.Error("expected DONE v2 rejection")
	}

	commitDestMissingDir := filepath.Join(subTmp, "nonexistent_out_dir", "out.fibc")
	okTmp, okF, otErr := protocol.CreateTempPath(filepath.Join(subTmp, "src.fibc"))
	if otErr != nil {
		t.Fatalf("CreateTempPath: %v", otErr)
	}
	_ = okF.Close()
	if _, rErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, ExpectedEngine: "cpu-stream", Start: 0, End: 9,
		DestPath: commitDestMissingDir, TempPath: okTmp,
	}, strings.NewReader(streamInit+goodStreamDone), ioDiscardCloser{}); !errors.Is(rErr, protocol.ErrWorkerInfra) {
		t.Errorf("AtomicFileCommit fail in RunSession err=%v, want ErrWorkerInfra", rErr)
	}
	if _, sErr := os.Stat(okTmp); !errors.Is(sErr, os.ErrNotExist) {
		t.Errorf("okTmp %s should be cleaned up on AtomicFileCommit fail", okTmp)
	}

	// Extra decoder & stream edge checks.
	if protocol.IsLowerHex64(strings.Repeat("G", 64)) {
		t.Error("expected IsLowerHex64 to reject uppercase G")
	}
	if _, err := protocol.ParseStrictUint64String(""); err == nil {
		t.Error("expected ParseStrictUint64String empty rejection")
	}
	if _, err := protocol.DecodeProofItem([]byte(`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":` + pArr + `,"fnm1_mod_p":` + pArr + `,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":1,"extra":1}` + "\n")); err == nil {
		t.Error("expected DecodeProofItem extra field rejection")
	}
	if _, err := protocol.DecodeCommitItem([]byte(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":0,"bitlen":0,"num_limbs":0,"step_op":null,"sha256":"` + sum64 + `","sci":"0","compute_ms":0.1}` + "\n")); err == nil {
		t.Error("expected DecodeCommitItem null step_op rejection")
	}
	if _, err := protocol.DecodeDone([]byte(`{"type":"DONE","protocol_version":3,"total_compute_ms":"bad"}` + "\n")); err == nil {
		t.Error("expected DecodeDone non-numeric duration rejection")
	}
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(streamInit), ioDiscardCloser{}); !errors.Is(err, protocol.ErrUnexpectedWorkerEOF) {
		t.Errorf("stream EOF before DONE err=%v, want ErrUnexpectedWorkerEOF", err)
	}
	// RunSession with nil workerIn and empty DestPath/TempPath commits cleanly in ModeStream.
	if resStream, rsErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, ExpectedEngine: "cpu-stream", Start: 0, End: 9,
	}, strings.NewReader(streamInit+goodStreamDone), nil); rsErr != nil || resStream.Mode != protocol.ModeStream {
		t.Errorf("RunSession ModeStream nil workerIn failed: %+v, %v", resStream, rsErr)
	}

	// Truncated/mismatched INIT start/end/step vs Config must fail with ErrProtocolViolation.
	truncRangeInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-l1tiled","mode":"range","start":0,"end":1,"step":1}` + "\n"
	truncRangeDone := `{"type":"DONE","protocol_version":3,"count":2,"total_compute_ms":0.1,"last_bitlen":1,"last_sci":"1.000000e+00"}` + "\n"
	if _, trErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 1000, Step: 1,
	}, strings.NewReader(truncRangeInit+truncRangeDone), ioDiscardCloser{}); !errors.Is(trErr, protocol.ErrProtocolViolation) {
		t.Errorf("truncated range INIT end=1 vs cfg.End=1000 got err=%v, want ErrProtocolViolation", trErr)
	}
	badStartStreamInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-stream","mode":"stream","start":1,"end":9}` + "\n"
	if _, bsErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(badStartStreamInit+goodStreamDone), ioDiscardCloser{}); !errors.Is(bsErr, protocol.ErrProtocolViolation) {
		t.Errorf("mismatched stream INIT start=1 vs cfg.Start=0 got err=%v, want ErrProtocolViolation", bsErr)
	}
	bl10, _, _ := oracle.ExpectedBitLenAndSci(10, 7)
	badStepStrideInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-stride","mode":"stride","start":0,"end":10,"step":2}` + "\n"
	badStepStrideDone := fmt.Sprintf(`{"type":"DONE","protocol_version":3,"count":6,"total_compute_ms":0.1,"last_bitlen":%d,"last_sci":"5.500000e+01"}`+"\n", bl10)
	if _, bstepErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStride, Start: 0, End: 10, Step: 5,
	}, strings.NewReader(badStepStrideInit+badStepStrideDone), ioDiscardCloser{}); !errors.Is(bstepErr, protocol.ErrProtocolViolation) {
		t.Errorf("mismatched stride INIT step=2 vs cfg.Step=5 got err=%v, want ErrProtocolViolation", bstepErr)
	}

	// Stream/Range DONE payload error edges, default step resolution, and trailing output check.
	zeroCountDone := `{"type":"DONE","protocol_version":3,"count":0,"total_compute_ms":0.1}` + "\n"
	if _, zErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(streamInit+zeroCountDone), ioDiscardCloser{}); !errors.Is(zErr, protocol.ErrProtocolViolation) {
		t.Errorf("zero stream count err=%v, want ErrProtocolViolation", zErr)
	}
	wrongCountDone := `{"type":"DONE","protocol_version":3,"count":5,"total_compute_ms":0.1}` + "\n"
	if _, wcErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeStream, Start: 0, End: 9,
	}, strings.NewReader(streamInit+wrongCountDone), ioDiscardCloser{}); !errors.Is(wcErr, protocol.ErrVerifyMismatch) {
		t.Errorf("wrong stream count err=%v, want ErrVerifyMismatch", wcErr)
	}
	rangeZeroStepInit := `{"type":"INIT","protocol_version":3,"engine":"cpu-l1tiled","mode":"range","start":0,"end":10}` + "\n"
	rangeGoodDone := fmt.Sprintf(`{"type":"DONE","protocol_version":3,"count":11,"total_compute_ms":0.1,"last_bitlen":%d,"last_sci":"5.500000e+01"}`+"\n", bl10)
	if resR, rErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 10,
	}, strings.NewReader(rangeZeroStepInit+rangeGoodDone), ioDiscardCloser{}); rErr != nil || resR.Done.Count == nil || *resR.Done.Count != 11 {
		t.Errorf("default step ModeRange failed: res=%+v err=%v", resR, rErr)
	}
	rangeBadBLDone := fmt.Sprintf(`{"type":"DONE","protocol_version":3,"count":11,"total_compute_ms":0.1,"last_bitlen":%d,"last_sci":"5.500000e+01"}`+"\n", bl10+1)
	if _, blErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 10,
	}, strings.NewReader(rangeZeroStepInit+rangeBadBLDone), ioDiscardCloser{}); !errors.Is(blErr, protocol.ErrVerifyMismatch) {
		t.Errorf("range bad last_bitlen err=%v, want ErrVerifyMismatch", blErr)
	}
	if _, trErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeRange, Start: 0, End: 10,
	}, strings.NewReader(rangeZeroStepInit+rangeGoodDone+"trailing\n"), ioDiscardCloser{}); !errors.Is(trErr, protocol.ErrProtocolViolation) {
		t.Errorf("trailing output after DONE err=%v, want ErrProtocolViolation", trErr)
	}
}

func TestDAGPlanIntegrationAndBitlenAgreement(t *testing.T) {
	t.Parallel()

	// Cross-check dag.PredictedBitlen against oracle.ExpectedBitLenAndSci across small & giant indices.
	for n := uint64(0); n <= 300; n++ {
		blDag, dErr := dag.PredictedBitlen(n)
		blOracle, _, oErr := oracle.ExpectedBitLenAndSci(n, 7)
		if dErr != nil || oErr != nil || blDag != blOracle {
			t.Fatalf("bitlen disagreement at n=%d: dag=%d(%v) oracle=%d(%v)", n, blDag, dErr, blOracle, oErr)
		}
	}
	for _, n := range []uint64{1_000_000, 1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000, 250_000_000_000, 500_000_000_000} {
		blDag, dErr := dag.PredictedBitlen(n)
		blOracle, _, oErr := oracle.ExpectedBitLenAndSci(n, 7)
		if dErr != nil || oErr != nil || blDag != blOracle {
			t.Fatalf("giant bitlen disagreement at n=%d: dag=%d(%v) oracle=%d(%v)", n, blDag, dErr, blOracle, oErr)
		}
	}

	plan, err := dag.BuildPlan([]uint64{10, 20})
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}
	tmpDir := t.TempDir()
	planPath, planSHA, err := protocol.WriteDAGPlanFile(tmpDir, plan)
	if err != nil {
		t.Fatalf("WriteDAGPlanFile failed: %v", err)
	}
	defer protocol.CleanupTempFiles(planPath)

	wOut, wIn, _ := startFakeDAGWorker(t, []uint64{10, 20}, planSHA, "")
	res, rErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            []uint64{10, 20},
		DAGPlan:            &plan,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		ExpectedEngine:     "cuda-3p64",
		Precision:          7,
		PlanPath:           planPath,
	}, wOut, wIn)
	if rErr != nil || len(res.Items) != 2 {
		t.Fatalf("RunSession with DAGPlan failed: res=%+v err=%v", res, rErr)
	}

	// Tampered plan ExpectedBitlen must reject before CHALLENGE_ITEM with ErrVerifyMismatch (exit 3).
	tampered := plan
	tampered.Nodes = append([]dag.Node(nil), plan.Nodes...)
	for i := range tampered.Nodes {
		if tampered.Nodes[i].IsTarget {
			tampered.Nodes[i].ExpectedBitlen++
			break
		}
	}
	tOut, tIn, _ := startFakeDAGWorker(t, []uint64{10, 20}, planSHA, "")
	_, tErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            []uint64{10, 20},
		DAGPlan:            &tampered,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          7,
	}, tOut, tIn)
	if !errors.Is(tErr, protocol.ErrVerifyMismatch) || protocol.MapWorkerExit(0, false, tErr) != 3 {
		t.Fatalf("expected ErrVerifyMismatch (exit 3) on predicted_bitlen tampering, got %v", tErr)
	}

	// Missing target in DAGPlan must also reject cleanly.
	noTarget := plan
	noTarget.Nodes = nil
	ntOut, ntIn, _ := startFakeDAGWorker(t, []uint64{10, 20}, planSHA, "")
	_, ntErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            []uint64{10, 20},
		DAGPlan:            &noTarget,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          7,
	}, ntOut, ntIn)
	if !errors.Is(ntErr, protocol.ErrVerifyMismatch) {
		t.Fatalf("expected ErrVerifyMismatch when target missing in plan, got %v", ntErr)
	}

	// WriteDAGPlanFile error on missing directory + WritePlanFile + AtomicFileCommit error branches.
	if _, _, wdErr := protocol.WriteDAGPlanFile(filepath.Join(tmpDir, "missing-dir"), plan); wdErr == nil {
		t.Fatal("expected WriteDAGPlanFile error on nonexistent directory")
	}
	pPath, pSha, wpErr := protocol.WritePlanFile(tmpDir, []byte(`{"test":true}`))
	if wpErr != nil || len(pSha) != 64 {
		t.Fatalf("WritePlanFile failed: sha=%q err=%v", pSha, wpErr)
	}
	if _, rErr := os.Stat(pPath); rErr != nil {
		t.Fatalf("WritePlanFile missing file %s: %v", pPath, rErr)
	}
	protocol.CleanupTempFiles(pPath)
	pDef, pDefSha, wpDefErr := protocol.WritePlanFile("", []byte(`{}`))
	if wpDefErr != nil || len(pDefSha) != 64 {
		t.Fatalf("WritePlanFile default dir failed: %v", wpDefErr)
	}
	protocol.CleanupTempFiles(pDef)
	if _, _, wpMissing := protocol.WritePlanFile(filepath.Join(tmpDir, "missing-dir"), []byte("{}")); wpMissing == nil {
		t.Fatal("expected WritePlanFile error on missing dir")
	}
	if _, _, err := protocol.WriteDAGPlanFile(tmpDir, dag.Plan{}); err != nil {
		t.Fatalf("WriteDAGPlanFile empty plan failed: %v", err)
	}
	if acErr := protocol.AtomicFileCommit(filepath.Join(tmpDir, "missing.tmp"), filepath.Join(tmpDir, "dst.fibc")); acErr == nil {
		t.Fatal("expected AtomicFileCommit error on missing src")
	}

	// Scripted COMMIT_ITEM / PROOF_ITEM / DONE verification edge cases.
	bl10, sci10, oErr := oracle.ExpectedBitLenAndSci(10, 7)
	if oErr != nil {
		t.Fatalf("ExpectedBitLenAndSci(10): %v", oErr)
	}
	zeroModArr := "[" + strings.Repeat(`"0",`, oracle.ChallengePrimeCount-1) + `"0"]`
	shaA := strings.Repeat("a", 64)
	calcInit10 := `{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"calc","item_count":1,"targets":[10]}` + "\n"
	commitIdx1 := fmt.Sprintf(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":1,"n":10,"bitlen":%d,"num_limbs":1,"step_op":"SMALL","sha256":%q,"sci":%q,"compute_ms":0.1}`+"\n", bl10, shaA, sci10)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+commitIdx1), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("COMMIT_ITEM wrong item_index err=%v, want ErrProtocolViolation", err)
	}
	bl11, sci11, _ := oracle.ExpectedBitLenAndSci(11, 7)
	commitWrongN := fmt.Sprintf(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":11,"bitlen":%d,"num_limbs":1,"step_op":"SMALL","sha256":%q,"sci":%q,"compute_ms":0.1}`+"\n", bl11, shaA, sci11)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+commitWrongN), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("COMMIT_ITEM wrong n err=%v, want ErrVerifyMismatch", err)
	}
	goodCommit10 := fmt.Sprintf(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":10,"bitlen":%d,"num_limbs":1,"step_op":"SMALL","sha256":%q,"sci":%q,"compute_ms":0.1}`+"\n", bl10, shaA, sci10)
	badSciCommit10 := fmt.Sprintf(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":10,"bitlen":%d,"num_limbs":1,"step_op":"SMALL","sha256":%q,"sci":"9.999999e+99","compute_ms":0.1}`+"\n", bl10, shaA)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+badSciCommit10), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("COMMIT_ITEM bad sci err=%v, want ErrVerifyMismatch", err)
	}
	badLimbsCommit10 := fmt.Sprintf(`{"type":"COMMIT_ITEM","protocol_version":3,"item_index":0,"n":10,"bitlen":%d,"num_limbs":2,"step_op":"SMALL","sha256":%q,"sci":%q,"compute_ms":0.1}`+"\n", bl10, shaA, sci10)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+badLimbsCommit10), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("COMMIT_ITEM bad num_limbs err=%v, want ErrVerifyMismatch", err)
	}
	if _, err := protocol.DecodeDone([]byte(`{"type":"DONE","protocol_version":3,"total_compute_ms":0.1,"total_compute_ms":0.2}` + "\n")); err == nil {
		t.Error("DecodeDone duplicate key should fail")
	}
	proofIdx1 := fmt.Sprintf(`{"type":"PROOF_ITEM","protocol_version":3,"item_index":1,"fn_mod_p":%s,"fnm1_mod_p":%s,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":0.1}`+"\n", zeroModArr, zeroModArr)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+goodCommit10+proofIdx1), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("PROOF_ITEM wrong item_index err=%v, want ErrProtocolViolation", err)
	}
	proofBadCassini := fmt.Sprintf(`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":%s,"fnm1_mod_p":%s,"cassini_ok":false,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":0.1}`+"\n", zeroModArr, zeroModArr)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+goodCommit10+proofBadCassini), ioDiscardCloser{}); !errors.Is(err, protocol.ErrVerifyMismatch) {
		t.Errorf("PROOF_ITEM cassini_ok=false err=%v, want ErrVerifyMismatch", err)
	}
	badFnArr := `["abc",` + strings.Repeat(`"0",`, oracle.ChallengePrimeCount-2) + `"0"]`
	proofBadFnStr := fmt.Sprintf(`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":%s,"fnm1_mod_p":%s,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":0.1}`+"\n", badFnArr, zeroModArr)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+goodCommit10+proofBadFnStr), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("PROOF_ITEM non-uint fn_mod_p err=%v, want ErrProtocolViolation", err)
	}
	proofBadFnm1Str := fmt.Sprintf(`{"type":"PROOF_ITEM","protocol_version":3,"item_index":0,"fn_mod_p":%s,"fnm1_mod_p":%s,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":0.1}`+"\n", zeroModArr, badFnArr)
	if _, err := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeCalc, Targets: []uint64{10}, Precision: 7,
	}, strings.NewReader(calcInit10+goodCommit10+proofBadFnm1Str), ioDiscardCloser{}); !errors.Is(err, protocol.ErrProtocolViolation) {
		t.Errorf("PROOF_ITEM non-uint fnm1_mod_p err=%v, want ErrProtocolViolation", err)
	}

	// Tamper DONE items_verified on a 1-target session using startFakeDAGWorker.
	badPlan, bpErr := dag.BuildPlan([]uint64{10})
	if bpErr != nil {
		t.Fatalf("BuildPlan([10]): %v", bpErr)
	}
	_, bpSHA, bpwErr := protocol.WriteDAGPlanFile(tmpDir, badPlan)
	if bpwErr != nil {
		t.Fatalf("WriteDAGPlanFile([10]): %v", bpwErr)
	}
	// Fake 1-item session where DONE reports items_verified=2 instead of 1, plus trailing output after DONE.
	badDoneOut, badDoneIn, badDoneDone := startFakeDAGWorker(t, []uint64{10}, bpSHA, "bad_done_items_verified")
	_, bdErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeDagList, Targets: []uint64{10}, DAGPlan: &badPlan, HasPlanFile: true, ExpectedPlanSHA256: bpSHA, Precision: 7,
	}, badDoneOut, badDoneIn)
	if wErr := <-badDoneDone; wErr != nil {
		t.Errorf("fake DAG worker bad_done_items_verified err=%v", wErr)
	}
	if !errors.Is(bdErr, protocol.ErrVerifyMismatch) {
		t.Errorf("DONE items_verified mismatch err=%v, want ErrVerifyMismatch", bdErr)
	}
	trDagOut, trDagIn, trDagDone := startFakeDAGWorker(t, []uint64{10}, bpSHA, "bad_dag_trailing")
	_, trDagErr := protocol.RunSession(context.Background(), protocol.Config{
		Mode: protocol.ModeDagList, Targets: []uint64{10}, DAGPlan: &badPlan, HasPlanFile: true, ExpectedPlanSHA256: bpSHA, Precision: 7,
	}, trDagOut, trDagIn)
	if wErr := <-trDagDone; wErr != nil {
		t.Errorf("fake DAG worker bad_dag_trailing err=%v", wErr)
	}
	if !errors.Is(trDagErr, protocol.ErrProtocolViolation) {
		t.Errorf("DAG trailing output after DONE err=%v, want ErrProtocolViolation", trDagErr)
	}
}

type failingWriteCloser struct{}

func (failingWriteCloser) Write([]byte) (int, error) { return 0, errors.New("broken stdin pipe") }
func (failingWriteCloser) Close() error              { return nil }

type errReader struct {
	err error
}

func (r errReader) Read([]byte) (int, error) {
	return 0, r.err
}

type ioDiscardCloser struct{}

func (ioDiscardCloser) Write(p []byte) (int, error) { return len(p), nil }
func (ioDiscardCloser) Close() error                { return nil }
