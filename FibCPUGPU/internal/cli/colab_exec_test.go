package cli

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
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

type colabMockCluster struct {
	mu             sync.Mutex
	cuBalance      float64
	cuRate         float64
	active         map[string]string // session -> accel
	remoteFiles    map[string][]byte
	driverVersion  string
	glibcVersion   string
	vramFreeMiB    string
	failNewOnCall  map[int]error
	newCallCount   int
	corruptProof   bool
	flipDigest     bool
	exportCalls    int
	remoteBuildHit bool
	cuPerRun       float64
}

func newColabMockCluster() *colabMockCluster {
	return &colabMockCluster{
		cuBalance:     3790.33,
		active:        make(map[string]string),
		remoteFiles:   make(map[string][]byte),
		driverVersion: "580.82.07",
		glibcVersion:  "ldd (Ubuntu GLIBC 2.39-0ubuntu8) 2.39",
		vramFreeMiB:   "23034",
		failNewOnCall: make(map[int]error),
	}
}

func (m *colabMockCluster) runner() colab.CommandRunner {
	return &mockColabRunner{
		runFn:    m.handleRun,
		streamFn: m.handleStream,
	}
}

func (m *colabMockCluster) handleRun(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	if spec.Program == "colab" {
		return m.handleColabCLI(spec.Args)
	}
	if colabIdx := indexOf(spec.Args, "colab"); colabIdx >= 0 {
		return m.handleColabCLI(spec.Args[colabIdx+1:])
	}
	return colab.RunResult{}, fmt.Errorf("unexpected Run command: %s %v", spec.Program, spec.Args)
}

func (m *colabMockCluster) handleColabCLI(subArgs []string) (colab.RunResult, error) {
	// Skip pre-subcommand --auth=adc and --config PATH.
	i := 0
	for i < len(subArgs) {
		if subArgs[i] == "--auth=adc" {
			i++
			continue
		}
		if subArgs[i] == "--config" && i+1 < len(subArgs) {
			i += 2
			continue
		}
		break
	}
	if i >= len(subArgs) {
		return colab.RunResult{}, errors.New("missing colab subcommand")
	}
	cmd := subArgs[i]
	rest := subArgs[i+1:]

	switch cmd {
	case "usage":
		m.mu.Lock()
		bal := m.cuBalance
		rate := m.cuRate
		nAct := len(m.active)
		m.mu.Unlock()
		return colab.RunResult{
			Stdout: fmt.Sprintf("Current balance: %.2f compute units\nUsage rate: %.2f/hr\nActive assignments: %d\n", bal, rate, nAct),
		}, nil
	case "sessions", "status":
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.active) == 0 {
			return colab.RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
		}
		var b strings.Builder
		for name, acc := range m.active {
			fmt.Fprintf(&b, "[%s] m-s-%s | Hardware: %s | Status: RUNNING\n", name, name, acc)
		}
		return colab.RunResult{Stdout: b.String()}, nil
	case "new":
		m.mu.Lock()
		m.newCallCount++
		callNo := m.newCallCount
		if fErr := m.failNewOnCall[callNo]; fErr != nil {
			m.mu.Unlock()
			return colab.RunResult{ExitCode: 1, Stderr: fErr.Error()}, fErr
		}
		sessName := valueAfter(rest, "-s")
		if sessName == "" {
			sessName = fmt.Sprintf("sess-%d", callNo)
		}
		gpu := valueAfter(rest, "--gpu")
		if gpu == "" {
			gpu = "CPU"
		}
		m.active[sessName] = gpu
		m.mu.Unlock()
		return colab.RunResult{Stdout: "Created session " + sessName + "\n"}, nil
	case "stop":
		m.mu.Lock()
		defer m.mu.Unlock()
		if containsString(rest, "--all") {
			for k := range m.active {
				delete(m.active, k)
			}
			return colab.RunResult{Stdout: "Stopped all.\n"}, nil
		}
		target := valueAfter(rest, "-s")
		delete(m.active, target)
		return colab.RunResult{Stdout: "Stopped " + target + "\n"}, nil
	case "ssh":
		sess := valueAfter(rest, "-s")
		remote := extractSSHRemoteArgs(rest)
		return m.handleSSHRun(sess, remote)
	default:
		return colab.RunResult{}, fmt.Errorf("unexpected colab subcommand %q", cmd)
	}
}

func (m *colabMockCluster) handleSSHRun(sess string, remote []string) (colab.RunResult, error) {
	if len(remote) == 0 {
		return colab.RunResult{}, nil
	}
	switch remote[0] {
	case "nvidia-smi":
		if strings.Contains(strings.Join(remote, " "), "memory.free") {
			return colab.RunResult{Stdout: m.vramFreeMiB + "\n"}, nil
		}
		return colab.RunResult{Stdout: m.driverVersion + "\n"}, nil
	case "ldd":
		return colab.RunResult{Stdout: m.glibcVersion + "\n"}, nil
	case "sha256sum":
		p := remote[len(remote)-1]
		m.mu.Lock()
		data, ok := m.remoteFiles[p]
		m.mu.Unlock()
		if !ok {
			return colab.RunResult{ExitCode: 1, Stderr: "No such file"}, nil
		}
		sum := sha256.Sum256(data)
		return colab.RunResult{Stdout: hex.EncodeToString(sum[:]) + "  " + p + "\n"}, nil
	case "test":
		if len(remote) >= 3 && remote[1] == "-f" {
			m.mu.Lock()
			_, ok := m.remoteFiles[remote[2]]
			m.mu.Unlock()
			if !ok {
				return colab.RunResult{ExitCode: 1}, errors.New("missing marker")
			}
		}
		return colab.RunResult{}, nil
	case "env":
		m.mu.Lock()
		m.remoteBuildHit = true
		m.remoteFiles["/tmp/fibcpugpu/src/build/fibcpugpu-cuda"] = []byte("#!/bin/sh\necho built\n")
		m.mu.Unlock()
		return colab.RunResult{Stdout: "Built fibcpugpu-cuda\n"}, nil
	case "mv":
		if len(remote) >= 4 {
			m.mu.Lock()
			m.remoteFiles[remote[3]] = m.remoteFiles[remote[2]]
			delete(m.remoteFiles, remote[2])
			m.mu.Unlock()
		}
		return colab.RunResult{}, nil
	case "mkdir", "rm", "chmod":
		_ = sess
		return colab.RunResult{}, nil
	default:
		return colab.RunResult{}, nil
	}
}

func (m *colabMockCluster) handleStream(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	sub := spec.Args
	if spec.Program != "colab" {
		colabIdx := indexOf(spec.Args, "colab")
		if colabIdx < 0 {
			return nil, fmt.Errorf("unexpected stream command: %s %v", spec.Program, spec.Args)
		}
		sub = spec.Args[colabIdx+1:]
	}
	remote := extractSSHRemoteArgs(sub)
	if len(remote) == 0 {
		return nil, errors.New("empty ssh remote command")
	}
	switch {
	case remote[0] == "dd":
		return m.streamUpload(remote)
	case remote[0] == "cat" && len(remote) >= 2:
		return m.streamDownload(remote[1])
	case remote[0] == "tar":
		return m.streamUpload([]string{"dd", "of=/tmp/fibcpugpu/src.tar"})
	case strings.HasSuffix(remote[0], "fibcpugpu-cpu") || strings.HasSuffix(remote[0], "fibcpugpu-cuda"):
		return m.streamWorker(remote)
	default:
		return nil, fmt.Errorf("unexpected SSH stream cmd: %v", remote)
	}
}

func (m *colabMockCluster) streamUpload(remote []string) (*colab.Stream, error) {
	var target string
	for _, a := range remote {
		if strings.HasPrefix(a, "of=") {
			target = strings.TrimPrefix(a, "of=")
		}
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		data, err := io.ReadAll(inR)
		_ = inR.Close()
		if err == nil && target != "" {
			m.mu.Lock()
			m.remoteFiles[target] = data
			m.mu.Unlock()
		}
		_ = outW.Close()
		_ = errW.Close()
		done <- err
	}()
	return &colab.Stream{
		Stdout: outR, Stdin: inW, Stderr: errR,
		Wait: func() (int, error) {
			if err := <-done; err != nil {
				return 1, err
			}
			return 0, nil
		},
	}, nil
}

func (m *colabMockCluster) streamDownload(path string) (*colab.Stream, error) {
	m.mu.Lock()
	m.exportCalls++
	data, ok := m.remoteFiles[path]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: missing remote file %s", colab.ErrSSH, path)
	}
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	go func() {
		_, _ = outW.Write(data)
		_ = outW.Close()
		_ = errW.Close()
	}()
	return &colab.Stream{
		Stdout: outR, Stderr: errR,
		Wait: func() (int, error) { return 0, nil },
	}, nil
}

func (m *colabMockCluster) streamWorker(remote []string) (*colab.Stream, error) {
	isCUDA := strings.HasSuffix(remote[0], "fibcpugpu-cuda")
	mode := remote[1]
	if mode == "--mode" && len(remote) >= 3 {
		mode = remote[2]
	}

	m.mu.Lock()
	if m.cuPerRun > 0 {
		m.cuBalance -= m.cuPerRun
	}
	corrupt := m.corruptProof
	flipDig := m.flipDigest
	m.mu.Unlock()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	done := make(chan int, 1)

	go func() {
		defer func() {
			_ = outW.Close()
			_ = errW.Close()
			_ = inR.Close()
		}()

		switch mode {
		case "calc":
			n := parseUint64Arg(remote, "--n")
			prec := int(parseUint64Arg(remote, "--precision"))
			if prec == 0 {
				prec = 7
			}
			outPath := valueAfter(remote, "--out")
			eng := "cpu-c2"
			if isCUDA {
				eng = "cuda-3p64"
			}
			if outPath != "" {
				m.mu.Lock()
				m.remoteFiles[outPath] = []byte("FIBC_MOCK_PAYLOAD_" + fmt.Sprintf("%d", n))
				m.mu.Unlock()
			}
			if err := m.runMockIPCItems(outW, inR, eng, "calc", "", []uint64{n}, prec, corrupt); err != nil {
				_, _ = io.WriteString(errW, err.Error()+"\n")
				done <- 3
				return
			}
			done <- 0

		case "dag-list":
			planPath := valueAfter(remote, "--plan")
			outPath := valueAfter(remote, "--out")
			m.mu.Lock()
			planData := m.remoteFiles[planPath]
			m.mu.Unlock()
			pw, planSHA, _ := dag.ParseWire(planData)
			targets := make([]uint64, 0, len(pw.OutputItems))
			for _, node := range pw.Nodes {
				if node.IsTarget {
					targets = append(targets, node.N)
				}
			}
			eng := "cpu-c2"
			if isCUDA {
				eng = "cuda-3p64"
			}
			if outPath != "" {
				m.mu.Lock()
				m.remoteFiles[outPath] = []byte("FIBC_LIST_MOCK_PAYLOAD")
				m.mu.Unlock()
			}
			if err := m.runMockIPCItems(outW, inR, eng, "dag-list", planSHA, targets, 7, corrupt); err != nil {
				_, _ = io.WriteString(errW, err.Error()+"\n")
				done <- 3
				return
			}
			done <- 0

		case "range", "stride":
			start := parseUint64Arg(remote, "--start")
			end := parseUint64Arg(remote, "--end")
			step := parseUint64Arg(remote, "--step")
			if step == 0 {
				step = 1
			}
			outPath := valueAfter(remote, "--out")
			if outPath != "" {
				m.mu.Lock()
				m.remoteFiles[outPath] = []byte("1.000000e+0\n")
				m.mu.Unlock()
			}
			eng := "cpu-l1tiled"
			if isCUDA {
				eng = "cuda-range-hbm"
			}
			initLine := fmt.Sprintf(`{"type":"INIT","protocol_version":3,"engine":%q,"mode":%q,"start":%d,"end":%d,"step":%d}`,
				eng, mode, start, end, step)
			_, _ = io.WriteString(outW, initLine+"\n")
			cnt := countStaticTerms(start, end, step)
			lastBL, lastSci, _ := oracle.ExpectedBitLenAndSci(end, 7)
			dig := computeRangeDigestOracle(start, end, step)
			if flipDig {
				dig.Xor64 ^= 1
			}
			doneLine := fmt.Sprintf(
				`{"type":"DONE","protocol_version":3,"count":%d,"seed_ms":0.2,"step_ms":1.1,"total_compute_ms":1.3,"last_bitlen":%d,"last_sci":%q,"total_bits":%d,"digest":{"xor64":"%016x","sum64":"%016x","indexed_mix_xor64":"%016x"}}`,
				cnt, lastBL, lastSci, cnt*max(lastBL, 1), dig.Xor64, dig.Sum64, dig.IndexedMixXor64,
			)
			_, _ = io.WriteString(outW, doneLine+"\n")
			done <- 0

		case "stream":
			start := parseUint64Arg(remote, "--start")
			end := parseUint64Arg(remote, "--end")
			eng := "cpu-stream"
			if isCUDA {
				eng = "cuda-stream"
			}
			initLine := fmt.Sprintf(`{"type":"INIT","protocol_version":3,"engine":%q,"mode":"stream","start":%d,"end":%d}`,
				eng, start, end)
			_, _ = io.WriteString(outW, initLine+"\n")
			cnt := (end - start) + 1
			dig := computeStreamDigestOracle(start, end)
			if flipDig {
				dig.Xor64 ^= 1
			}
			doneLine := fmt.Sprintf(
				`{"type":"DONE","protocol_version":3,"count":%d,"total_compute_ms":0.8,"fallback_bf512_count":0,"digest":{"xor64":"%016x","sum64":"%016x","indexed_mix_xor64":"%016x"}}`,
				cnt, dig.Xor64, dig.Sum64, dig.IndexedMixXor64,
			)
			_, _ = io.WriteString(outW, doneLine+"\n")
			done <- 0
		default:
			done <- 2
		}
	}()

	return &colab.Stream{
		Stdout: outR, Stdin: inW, Stderr: errR,
		Wait: func() (int, error) {
			c := <-done
			if c != 0 {
				return c, fmt.Errorf("mock worker exited %d", c)
			}
			return 0, nil
		},
	}, nil
}

func (m *colabMockCluster) runMockIPCItems(out io.Writer, in io.Reader, eng, mode, planSHA string, targets []uint64, prec int, corrupt bool) error {
	initTargets := targets
	if planSHA != "" || len(targets) > 16 {
		initTargets = nil
	}
	initMsg := protocol.InitMsg{
		Type:            "INIT",
		ProtocolVersion: protocol.ProtocolVersion,
		Engine:          eng,
		Mode:            mode,
		ItemCount:       len(targets),
		PlanSHA256:      planSHA,
		Targets:         initTargets,
	}
	b, _ := json.Marshal(initMsg)
	_, _ = out.Write(append(b, '\n'))

	br := bufio.NewReader(in)
	for i, n := range targets {
		bl, sci, err := oracle.ExpectedBitLenAndSci(n, prec)
		if err != nil {
			return err
		}
		limbs := max(uint64(1), (bl+63)/64)
		sum := sha256.Sum256([]byte(fmt.Sprintf("F(%d)", n)))
		commit := protocol.CommitItemMsg{
			Type: "COMMIT_ITEM", ProtocolVersion: protocol.ProtocolVersion,
			ItemIndex: i, N: n, Bitlen: bl, NumLimbs: limbs, StepOp: "SQ+ADD",
			SHA256: hex.EncodeToString(sum[:]), Sci: sci, ComputeMS: 1.5,
		}
		cb, _ := json.Marshal(commit)
		_, _ = out.Write(append(cb, '\n'))

		line, rErr := br.ReadBytes('\n')
		if rErr != nil {
			return rErr
		}
		var ch protocol.ChallengeItemMsg
		if uErr := json.Unmarshal(line, &ch); uErr != nil {
			return uErr
		}
		mods := make([]string, len(ch.Primes))
		m1s := make([]string, len(ch.Primes))
		for k, pStr := range ch.Primes {
			p, _ := strconv.ParseUint(pStr, 10, 64)
			fn, fnm1 := oracle.FastDoublingModPairUint64(n, p)
			if corrupt && k == 0 {
				fn ^= 1
			}
			mods[k] = strconv.FormatUint(fn, 10)
			m1s[k] = strconv.FormatUint(fnm1, 10)
		}
		proof := protocol.ProofItemMsg{
			Type: "PROOF_ITEM", ProtocolVersion: protocol.ProtocolVersion,
			ItemIndex: i, FnModP: mods, Fnm1ModP: m1s,
			CassiniOK: true, StepCheckOK: true, TailZeroOK: true, VerifyMS: 0.4,
		}
		pb, _ := json.Marshal(proof)
		_, _ = out.Write(append(pb, '\n'))
	}
	doneMsg := protocol.DoneMsg{
		Type: "DONE", ProtocolVersion: protocol.ProtocolVersion,
		ItemsVerified: len(targets), TotalComputeMS: 2.0, TotalVerifyMS: 0.5,
	}
	db, _ := json.Marshal(doneMsg)
	_, _ = out.Write(append(db, '\n'))
	return nil
}

func computeStreamDigestOracle(start, end uint64) oracle.StreamDigest {
	var d oracle.StreamDigest
	for k := start; k <= end; k++ {
		val := oracle.FastDoublingModUint64(k, 1000000007)
		d.AddTerm(k, val)
	}
	return d
}

func computeRangeDigestOracle(start, end, step uint64) oracle.StreamDigest {
	var d oracle.StreamDigest
	for k := start; k <= end; k += step {
		val := oracle.FastDoublingModUint64(k, 1000000007)
		d.AddTerm(k, val)
		if end-k < step {
			break
		}
	}
	return d
}

func makeTempColabExecDeps(t *testing.T, mock *colabMockCluster) colabExecDeps {
	t.Helper()
	repo := t.TempDir()
	for _, sub := range []string{"engines/common", "engines/cuda", "build"} {
		if err := os.MkdirAll(filepath.Join(repo, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "engines", "cuda", "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cpuBin := filepath.Join(repo, "build", "fibcpugpu-cpu")
	cudaBin := filepath.Join(repo, "build", "fibcpugpu-cuda")
	if err := os.WriteFile(cpuBin, []byte("ELF-CPU-MOCK"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cudaBin, []byte("ELF-CUDA-MOCK"), 0o755); err != nil {
		t.Fatal(err)
	}
	return colabExecDeps{
		runner:       mock.runner(),
		repoRoot:     repo,
		cpuLinuxBin:  cpuBin,
		cudaLinuxBin: cudaBin,
	}
}

func indexOf(s []string, target string) int {
	for i, v := range s {
		if v == target {
			return i
		}
	}
	return -1
}

func valueAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func parseUint64Arg(args []string, flag string) uint64 {
	v := valueAfter(args, flag)
	if v == "" {
		return 0
	}
	var out uint64
	_, _ = fmt.Sscanf(v, "%d", &out)
	return out
}

func containsString(s []string, target string) bool {
	return indexOf(s, target) >= 0
}

func extractSSHRemoteArgs(sshArgs []string) []string {
	idx := indexOf(sshArgs, "--")
	if idx >= 0 && idx+1 < len(sshArgs) {
		return sshArgs[idx+1:]
	}
	return nil
}

func TestColabExecCalcFormatsAndExport(t *testing.T) {
	t.Parallel()

	t.Run("calc l4 json and remote-build", func(t *testing.T) {
		mock := newColabMockCluster()
		mock.cuPerRun = 0.01
		deps := makeTempColabExecDeps(t, mock)
		cmd, err := Parse([]string{"calc", "--target", "colab", "--accelerator", "l4", "--remote-build", "--json", "100"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("calc colab l4 failed code=%d err=%s", c, errBuf.String())
		}
		var cj CalcJSON
		if err := json.Unmarshal(out.Bytes(), &cj); err != nil {
			t.Fatal(err)
		}
		if cj.Colab == nil || cj.Colab.Target != "colab" || cj.Colab.Accelerator != "l4" || !cj.Colab.RemoteBuild ||
			cj.Colab.SessionsLeaked != 0 || cj.Colab.VRAMTierRemote == "" || !mock.remoteBuildHit {
			t.Fatalf("unexpected calc colab JSON: %+v", cj.Colab)
		}
	})

	t.Run("calc bin zstd export and sci output", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		tmpDir := t.TempDir()
		binOut := filepath.Join(tmpDir, "f10.fibc.zst")
		cmd, err := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "--zstd", "-o", binOut, "--json", "10"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("calc bin export failed code=%d err=%s", c, errBuf.String())
		}
		if _, sErr := os.Stat(binOut); sErr != nil {
			t.Fatalf("expected compressed output %s: %v", binOut, sErr)
		}
		if mock.exportCalls == 0 {
			t.Fatal("expected StreamRemoteFile export call")
		}

		sciOut := filepath.Join(tmpDir, "f10.sci")
		cmdSci, err := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "-o", sciOut, "--json", "10"})
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdSci, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("calc sci failed code=%d err=%s", c, errBuf.String())
		}
		if b, rErr := os.ReadFile(sciOut); rErr != nil || !strings.Contains(string(b), "5.5") {
			t.Fatalf("unexpected sci file content: err=%v data=%q", rErr, string(b))
		}
	})

	t.Run("keep single vm preserves active session", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		cmd, err := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--keep", "--json", "10"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("calc keep failed code=%d err=%s", c, errBuf.String())
		}
		if len(mock.active) != 1 {
			t.Fatalf("expected 1 kept active session, got %d", len(mock.active))
		}
	})
}

func TestColabExecGuardsAndSubcommands(t *testing.T) {
	t.Parallel()

	t.Run("preflight budget and high-mem exit 4 without provisioning", func(t *testing.T) {
		mock := newColabMockCluster()
		mock.cuBalance = 0.01
		deps := makeTempColabExecDeps(t, mock)
		cmd, err := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--max-cu", "0.05", "10"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitInfra || mock.newCallCount != 0 {
			t.Fatalf("budget preflight got code=%d newCalls=%d, want 4/0", c, mock.newCallCount)
		}

		mock.cuBalance = 100
		cmdHM, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "100B"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdHM, deps, nil, &out, &errBuf); c != ExitInfra || mock.newCallCount != 0 {
			t.Fatalf("high-mem guard got code=%d newCalls=%d, want 4/0", c, mock.newCallCount)
		}
	})

	t.Run("bad proof exit 3 aborts export and cleans session", func(t *testing.T) {
		mock := newColabMockCluster()
		mock.corruptProof = true
		deps := makeTempColabExecDeps(t, mock)
		binOut := filepath.Join(t.TempDir(), "bad.fibc")
		cmd, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "-o", binOut, "10"})
		var out, errBuf bytes.Buffer
		c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf)
		if c != ExitVerify {
			t.Fatalf("corrupt proof got code=%d err=%s, want ExitVerify(3)", c, errBuf.String())
		}
		if _, statErr := os.Stat(binOut); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("artifact %s must not exist after verification failure", binOut)
		}
		if mock.exportCalls != 0 || len(mock.active) != 0 {
			t.Fatalf("exportCalls=%d active=%d, want 0/0", mock.exportCalls, len(mock.active))
		}
	})

	t.Run("list range t4-cuda-guard stream and bench", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)

		// list
		cmdList, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--json", "10,20"})
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdList, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("list colab failed %d %s", c, errBuf.String())
		}

		// range T4 + --engine cuda -> exit 4 (< 20 GiB)
		cmdT4, _ := Parse([]string{"range", "--target", "colab", "--accelerator", "t4", "--engine", "cuda", "0..10"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdT4, deps, nil, &out, &errBuf); c != ExitInfra {
			t.Fatalf("range t4 --engine cuda got %d, want ExitInfra(4)", c)
		}

		// range L4 CUDA range_hbm
		cmdRange, _ := Parse([]string{"range", "--target", "colab", "--accelerator", "l4", "--format", "digest", "--json", "0..10"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRange, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("range l4 failed %d %s", c, errBuf.String())
		}

		// stream L4
		cmdStream, _ := Parse([]string{"stream", "--target", "colab", "--accelerator", "l4", "--format", "digest", "--json", "0..100"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStream, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("stream l4 failed %d %s", c, errBuf.String())
		}

		// bench cpu
		benchOut := filepath.Join(t.TempDir(), "bench.json")
		cmdBench, _ := Parse([]string{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "1", "--runs", "1", "--out", benchOut, "--json", "10"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBench, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("bench colab failed %d %s", c, errBuf.String())
		}
		var bj BenchJSON
		if err := json.Unmarshal(out.Bytes(), &bj); err != nil || bj.Colab == nil || len(mock.active) != 0 {
			t.Fatalf("unexpected bench JSON/leaks: err=%v colab=%v active=%d", err, bj.Colab, len(mock.active))
		}
	})
}

func TestColabExecExtraCoveragePaths(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)

	// 1. calc text mode, sci stdout mode, bin stdout mode (no -o), warning on --high-mem --l4.
	for _, args := range [][]string{
		{"calc", "--target", "colab", "--accelerator", "l4", "--high-mem", "10"},
		{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "10"},
		{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "10"},
	} {
		cmd, err := Parse(args)
		if err != nil {
			t.Fatal(args, err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("%v failed code=%d err=%s", args, c, errBuf.String())
		}
		if out.Len() == 0 {
			t.Fatalf("%v produced empty stdout", args)
		}
	}

	// 2. list with --format bin -o, and text output mode.
	listBin := filepath.Join(t.TempDir(), "milestones.fibc")
	cmdListBin, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "-o", listBin, "10,20"})
	var out, errBuf bytes.Buffer
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListBin, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("list bin failed code=%d err=%s", c, errBuf.String())
	}
	if _, statErr := os.Stat(listBin); statErr != nil {
		t.Fatalf("expected %s: %v", listBin, statErr)
	}

	// 3. range --format sci -o r.sci + stride text mode + stream text mode.
	rangeSci := filepath.Join(t.TempDir(), "r.sci")
	cmdRangeSci, _ := Parse([]string{"range", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "-o", rangeSci, "0..5"})
	out.Reset()
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeSci, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("range sci failed code=%d err=%s", c, errBuf.String())
	}
	if _, statErr := os.Stat(rangeSci); statErr != nil {
		t.Fatalf("expected %s: %v", rangeSci, statErr)
	}

	cmdStrideTxt, _ := Parse([]string{"stride", "--step", "2", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "0..10"})
	out.Reset()
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStrideTxt, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("stride text failed code=%d err=%s", c, errBuf.String())
	}

	cmdStreamTxt, _ := Parse([]string{"stream", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "0..20"})
	out.Reset()
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStreamTxt, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("stream text failed code=%d err=%s", c, errBuf.String())
	}

	// 4. bench with multiple N (exercises executeColabBenchDAGList) + text mode output.
	cmdBenchMulti, _ := Parse([]string{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "0", "--runs", "1", "10", "20"})
	out.Reset()
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBenchMulti, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("bench multi failed code=%d err=%s", c, errBuf.String())
	}

	// 5. nominal VRAM lookup & missing binary fast-fail (0 new calls).
	for _, acc := range []string{colab.AccelT4, colab.AccelL4, colab.AccelG4, colab.AccelA100, colab.AccelH100, "other"} {
		_ = nominalColabVRAMBytes(acc)
	}
	depsNoBin := deps
	depsNoBin.repoRoot = t.TempDir()
	depsNoBin.cpuLinuxBin = ""
	depsNoBin.cudaLinuxBin = ""
	cmdCPU, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCPU, depsNoBin, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("missing cpu bin got %d, want ExitInfra(4)", c)
	}
	cmdCUDA, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "l4", "10"})
	if _, c := selectColabPureWorkerMode(cmdCUDA, cmdCUDA.Calc.CommonConfig, colab.AccelL4, colabExecDeps{}, &errBuf); c != ExitInfra {
		t.Fatalf("missing cuda bin & repoRoot got %d, want ExitInfra(4)", c)
	}

	// 6. Plain bin commit (no zstd), sci stdout range/list/stdin, bench text single N, invalid action, CUDA T4 range guard.
	binPlain := filepath.Join(t.TempDir(), "f10.fibc")
	cmdCalcPlain, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "-o", binPlain, "10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCalcPlain, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("calc bin plain failed code=%d err=%s", c, errBuf.String())
	}
	for _, args := range [][]string{
		{"range", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "0..5"},
		{"list", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "10,20"},
		{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "0", "--runs", "1", "10"},
	} {
		cParsed, _ := Parse(args)
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cParsed, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
			t.Fatalf("%v failed code=%d err=%s", args, c, errBuf.String())
		}
	}
	cmdListStdin, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--stdin", "--json"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListStdin, deps, bytes.NewBufferString("10\n20\n"), &out, &errBuf); c != ExitOK {
		t.Fatalf("list stdin failed code=%d err=%s", c, errBuf.String())
	}
	cmdRangeT4, _ := Parse([]string{"range", "--target", "colab", "--engine", "cuda", "--accelerator", "t4", "0..5"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeT4, deps, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("range t4 cuda expected ExitInfra(4), got %d", c)
	}
	if c := dispatchColabOrHybridWithDeps(t.Context(), Command{Action: Action(99)}, deps, nil, &out, &errBuf); c != ExitUsage {
		t.Fatalf("bogus action expected ExitUsage(2), got %d", c)
	}
	if _, _, c := selectRangeWorkerSpec(t.Context(), RangeConfig{CommonConfig: CommonConfig{Engine: EngineCUDA}}, false, sysinfo.HostInfo{VRAMFreeBytes: 15 * sysinfo.GiB}, sysinfo.MemoryModeRAM, &errBuf); c != ExitInfra {
		t.Fatalf("selectRangeWorkerSpec <20 GiB expected ExitInfra(4), got %d", c)
	}

	// 7. list bin --zstd and remote worker errors across calc/list/range/stream/bench.
	listZst := filepath.Join(t.TempDir(), "m.fibc.zst")
	cmdListZst, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "--zstd", "-o", listZst, "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListZst, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("list bin zstd failed code=%d err=%s", c, errBuf.String())
	}
	errMock := newColabMockCluster()
	errDeps := makeTempColabExecDeps(t, errMock)
	baseRunner := errDeps.runner
	errDeps.runner = &mockColabRunner{
		runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "colab" && containsString(spec.Args, "ssh") {
				return colab.RunResult{ExitCode: 4, Stderr: "remote worker crash"}, errors.New("exit status 4")
			}
			return baseRunner.Run(ctx, spec)
		},
	}
	for _, args := range [][]string{
		{"calc", "--target", "colab", "--accelerator", "cpu", "10"},
		{"list", "--target", "colab", "--accelerator", "cpu", "10,20"},
		{"range", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "0..10"},
		{"stream", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "0..10"},
		{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "0", "--runs", "1", "10"},
	} {
		cParsed, _ := Parse(args)
		if c := dispatchColabOrHybridWithDeps(t.Context(), cParsed, errDeps, nil, &out, &errBuf); c == ExitOK || len(errMock.active) != 0 {
			t.Fatalf("err path %v got code=%d active=%d", args, c, len(errMock.active))
		}
	}
}

func TestColabExecStreamsBenchAndHelpers(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	var out, errBuf bytes.Buffer

	// stream --format digest --modulus, CUDA bench L4, calc bin stdout (no -o), range --format none, list --format sci -o.
	cmdMod, err := Parse([]string{"stream", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "--modulus", "10^9+7", "--json", "0..20"})
	if err != nil {
		t.Fatalf("Parse stream mod: %v", err)
	}
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdMod, deps, nil, &out, &errBuf); c != ExitOK || !strings.Contains(out.String(), `"modulus":"10^9+7"`) {
		t.Fatalf("stream mod failed code=%d out=%s err=%s", c, out.String(), errBuf.String())
	}
	cmdBenchL4, _ := Parse([]string{"bench", "--target", "colab", "--accelerator", "l4", "--warmup", "0", "--runs", "1", "--json", "10"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBenchL4, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("bench l4 failed code=%d err=%s", c, errBuf.String())
	}
	cmdCalcBinOut, _ := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "10"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCalcBinOut, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
		t.Fatalf("calc bin stdout failed code=%d err=%s", c, errBuf.String())
	}
	cmdRangeNone, _ := Parse([]string{"range", "--target", "colab", "--accelerator", "cpu", "--format", "none", "--json", "0..5"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeNone, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("range none failed code=%d err=%s", c, errBuf.String())
	}
	listSciPath := filepath.Join(t.TempDir(), "list.sci")
	cmdListSciOut, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "-o", listSciPath, "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListSciOut, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("list sci -o failed code=%d err=%s", c, errBuf.String())
	}
	if writeAllAndClose(nil, []byte("x")) == nil || uploadRemoteBytes(t.Context(), colab.NewClient(deps.runner, ""), "s1", "/tmp/bad;rm", []byte("x")) == nil {
		t.Fatal("expected helper rejections on nil writer and bad remote path")
	}
	if !isColabCanceledErr(t.Context(), colab.ErrTimeout) || !isColabInfraWaitErr(colab.ErrAuth) {
		t.Fatal("expected colab error classifiers to return true")
	}
}

type failingCLIWriter struct{}

func (failingCLIWriter) Write([]byte) (int, error) { return 0, errors.New("write error") }

func TestColabHelpersAndWriterErrors(t *testing.T) {
	t.Parallel()

	var errBuf bytes.Buffer
	// prepareListTempOutputs branches: none, empty Output, non-.zst suffix + zstd.
	if _, _, c, _ := prepareListTempOutputs(ListConfig{Format: FormatNone}, 1024, &errBuf); c != ExitOK {
		t.Fatalf("FormatNone got %d", c)
	}
	if r, z, c, e := prepareListTempOutputs(ListConfig{Format: FormatBin}, 1024, &errBuf); c != ExitOK || e != nil || r == "" || z != "" {
		t.Fatalf("empty output got c=%d e=%v", c, e)
	} else {
		protocol.CleanupTempFiles(r)
	}
	rawOut := filepath.Join(t.TempDir(), "raw.fibc")
	if r, z, c, e := prepareListTempOutputs(ListConfig{Format: FormatBin, Zstd: true, Output: rawOut}, 1024, &errBuf); c != ExitOK || e != nil || r == "" || z == "" {
		t.Fatalf("zstd non-.zst suffix got c=%d e=%v", c, e)
	} else {
		protocol.CleanupTempFiles(r, z)
	}

	// probeRemoteVRAMTier branches: valid nvidia-smi MiB, fallback nominal, cpu empty.
	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	deps.runner = &mockColabRunner{
		runFn: func(context.Context, colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{Stdout: "\n24576\n"}, nil
		},
	}
	if tier := probeRemoteVRAMTier(t.Context(), colab.NewClient(deps.runner, ""), "s1", colab.AccelL4, 100_000_000_000); tier == "" {
		t.Fatal("expected non-empty tier for L4 24 GiB")
	}
	errSmiRunner := &mockColabRunner{
		runFn: func(context.Context, colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{ExitCode: 1}, errors.New("no nvidia-smi")
		},
	}
	if tier := probeRemoteVRAMTier(t.Context(), colab.NewClient(errSmiRunner, ""), "s1", colab.AccelCPU, 10); tier != "" {
		t.Fatalf("expected empty tier for CPU, got %q", tier)
	}

	// Failing writer & missing file paths across output committers.
	if c := commitColabCalcBin(t.Context(), CalcConfig{}, filepath.Join(t.TempDir(), "missing.fibc"), "", failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("commitColabCalcBin missing expected ExitInfra, got %d", c)
	}
	if c := commitColabRangeSci(RangeConfig{}, filepath.Join(t.TempDir(), "missing.sci"), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("commitColabRangeSci missing expected ExitInfra, got %d", c)
	}
	if c := emitColabCalcOutput(CalcConfig{CommonConfig: CommonConfig{JSON: true}}, protocol.VerifiedItem{}, protocol.Result{}, &ColabJSON{}, "", time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabCalcOutput failingWriter got %d", c)
	}
	if c := emitColabCalcOutput(CalcConfig{Format: FormatSci}, protocol.VerifiedItem{Sci: "1e0"}, protocol.Result{}, &ColabJSON{}, "", time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabCalcOutput sci failingWriter got %d", c)
	}
	if c := emitColabStreamOutput(StreamConfig{CommonConfig: CommonConfig{JSON: true}}, protocol.Result{}, &ColabJSON{}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabStreamOutput failingWriter got %d", c)
	}
	if c := emitStopAllOutcome(ColabSubcommandConfig{JSON: true}, []string{}, []string{}, false, failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitStopAllOutcome failingWriter got %d", c)
	}

	// Stream --precision (precPtr branch), bench SaveJSONAtomic error, list/range export fail & list/stream/calc writer errors.
	runDeps := makeTempColabExecDeps(t, newColabMockCluster())
	cmdPrec, _ := Parse([]string{"stream", "--target", "colab", "--accelerator", "cpu", "--format", "digest", "--precision", "10", "--json", "0..20"})
	var out bytes.Buffer
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdPrec, runDeps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("stream precision got %d err=%s", c, errBuf.String())
	}
	badOutDir := t.TempDir()
	cmdBenchDir, _ := Parse([]string{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "0", "--runs", "1", "--out", badOutDir, "10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBenchDir, runDeps, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("bench out=dir got %d, want ExitInfra(4)", c)
	}
	if c := emitColabCalcOutput(CalcConfig{}, protocol.VerifiedItem{}, protocol.Result{}, &ColabJSON{}, "", time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabCalcOutput text failingWriter got %d", c)
	}
	if c := emitColabStreamOutput(StreamConfig{}, protocol.Result{}, &ColabJSON{}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabStreamOutput text failingWriter got %d", c)
	}
	plan, _ := dag.BuildPlanWithOptions([]uint64{10}, true)
	if c := emitColabListOutput(ListConfig{CommonConfig: CommonConfig{JSON: true}, Format: FormatBin}, plan, protocol.Result{}, []ListItemJSON{{N: 10}}, &ColabJSON{}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabListOutput json failingWriter got %d", c)
	}
	if c := emitColabListOutput(ListConfig{}, plan, protocol.Result{}, []ListItemJSON{{N: 10}}, &ColabJSON{}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitColabListOutput text failingWriter got %d", c)
	}
}

func TestColabMoreErrorAndBoolPaths(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	catFailMock := newColabMockCluster()
	catFailDeps := makeTempColabExecDeps(t, catFailMock)
	baseCatRunner := catFailDeps.runner
	catFailDeps.runner = &mockColabRunner{
		runFn: baseCatRunner.Run,
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			if spec.Program == "colab" && containsString(spec.Args, "cat") {
				return nil, errors.New("cat stream drop")
			}
			return baseCatRunner.StartStream(ctx, spec)
		},
	}
	cmdListExpFail, _ := Parse([]string{"list", "--target", "colab", "--accelerator", "cpu", "--format", "bin", "-o", filepath.Join(t.TempDir(), "f.fibc"), "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListExpFail, catFailDeps, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("list export fail got %d, want ExitInfra(4)", c)
	}
	cmdRangeExpFail, _ := Parse([]string{"range", "--target", "colab", "--accelerator", "cpu", "--format", "sci", "-o", filepath.Join(t.TempDir(), "r.sci"), "0..5"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeExpFail, catFailDeps, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("range sci export fail got %d, want ExitInfra(4)", c)
	}
	errDAGMock := newColabMockCluster()
	errDAGDeps := makeTempColabExecDeps(t, errDAGMock)
	baseDAGRunner := errDAGDeps.runner
	errDAGDeps.runner = &mockColabRunner{
		runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "colab" && containsString(spec.Args, "ssh") {
				return colab.RunResult{ExitCode: 4, Stderr: "ssh crash"}, errors.New("exit 4")
			}
			return baseDAGRunner.Run(ctx, spec)
		},
	}
	cmdBenchDAGFail, _ := Parse([]string{"bench", "--target", "colab", "--accelerator", "cpu", "--warmup", "0", "--runs", "1", "10", "20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBenchDAGFail, errDAGDeps, nil, &out, &errBuf); c == ExitOK {
		t.Fatal("expected bench DAG error to return non-zero")
	}
	if countStaticTerms(10, 5, 1) != 0 || countStaticTerms(0, 10, 0) != 11 {
		t.Fatal("countStaticTerms edge mismatch")
	}
	for _, badBool := range []string{"--high-mem=true", "--remote-build=true", "--keep=true", "--allow-wan-export=true"} {
		if _, err := Parse([]string{"calc", "--target", "colab", badBool, "10"}); err == nil {
			t.Fatalf("expected bool=val rejection for %s", badBool)
		}
	}
	if c := dispatchColabOrHybridAction(t.Context(), Command{Action: Action(99)}, nil, &out, &errBuf); c != ExitUsage {
		t.Fatalf("dispatchColabOrHybridAction(99) got %d", c)
	}
}

func TestColabPureProfileGPUBudgetEstimate100BOnL4(t *testing.T) {
	t.Parallel()

	cmd, err := Parse([]string{"calc", "100B", "--target", "colab", "--accelerator", "l4", "--format", "none", "--max-cu", "0.13", "--json"})
	if err != nil {
		t.Fatalf("Parse calc 100B L4 failed: %v", err)
	}
	prof, pErr := resolvePureColabProfile(cmd, cmd.Calc.CommonConfig, cmd.Calc.N, 0, colab.RateL4PerHour)
	if pErr != nil {
		t.Fatalf("resolvePureColabProfile L4 100B failed: %v", pErr)
	}
	// (60 + 60) * 3.09 / 3600 = 0.1030 CU <= 0.13 CU.
	if prof.EstimatedCU < 0.1029 || prof.EstimatedCU > 0.1031 {
		t.Fatalf("L4 100B EstimatedCU = %.4f, want 0.1030", prof.EstimatedCU)
	}
	if bErr := colab.CheckPreflightBudget(colab.UsageInfo{Balance: 100.0}, prof); bErr != nil {
		t.Fatalf("L4 100B preflight budget rejected unexpectedly: %v", bErr)
	}
}

func TestUploadRemoteBytesConcurrentPipeDrain(t *testing.T) {
	t.Parallel()

	payload := bytes.Repeat([]byte("A"), 256*1024)
	stderrNoise := bytes.Repeat([]byte("E"), 256*1024)
	stdoutNoise := bytes.Repeat([]byte("O"), 128*1024)
	var received []byte
	var recvMu sync.Mutex

	runner := &mockColabRunner{
		runFn: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{}, nil
		},
		streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				// Deliberately saturate stderr and stdout BEFORE reading a single byte of stdin.
				// Sequential write-then-drain deadlocks here; concurrent draining succeeds.
				_, _ = errW.Write(stderrNoise)
				_, _ = outW.Write(stdoutNoise)
				data, _ := io.ReadAll(inR)
				_ = inR.Close()
				recvMu.Lock()
				received = data
				recvMu.Unlock()
				_ = outW.Close()
				_ = errW.Close()
			}()
			return &colab.Stream{
				Stdin:  inW,
				Stdout: outR,
				Stderr: errR,
				Wait: func() (int, error) {
					<-done
					return 0, nil
				},
			}, nil
		},
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := colab.NewClient(runner, "")
	if err := uploadRemoteBytes(ctx, client, "sess-pipe", "/tmp/fibcpugpu/plan.json", payload); err != nil {
		t.Fatalf("uploadRemoteBytes failed under concurrent pipe pressure: %v", err)
	}
	recvMu.Lock()
	gotLen := len(received)
	recvMu.Unlock()
	if gotLen != len(payload) {
		t.Fatalf("uploaded %d bytes, want %d", gotLen, len(payload))
	}
}

func TestCountLeakedSessionsPropagatesError(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	baseRunner := deps.runner
	var failSessions bool
	var mu sync.Mutex
	deps.runner = &mockColabRunner{
		runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			mu.Lock()
			shouldFail := failSessions
			mu.Unlock()
			if shouldFail && containsString(spec.Args, "sessions") {
				return colab.RunResult{ExitCode: 1, Stderr: "sessions probe unavailable"}, errors.New("sessions RPC error")
			}
			return baseRunner.Run(ctx, spec)
		},
		streamFn: baseRunner.StartStream,
	}

	// Direct unit check on countLeakedSessions: error must never return (0, nil).
	mu.Lock()
	failSessions = true
	mu.Unlock()
	client := colab.NewClient(deps.runner, "")
	leaked, err := countLeakedSessions(t.Context(), client, []string{"sess-1"})
	if err == nil || leaked >= 0 {
		t.Fatalf("countLeakedSessions on RPC error got (%d, %v), want (<0, non-nil err)", leaked, err)
	}

	// End-to-end pure Colab calc: sessions probe error after teardown must return ExitInfra and warn on stderr.
	cmd, pErr := Parse([]string{"calc", "--target", "colab", "--accelerator", "cpu", "--format", "none", "--json", "10"})
	if pErr != nil {
		t.Fatalf("Parse failed: %v", pErr)
	}
	var out, errBuf bytes.Buffer
	code := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf)
	if code != ExitInfra {
		t.Fatalf("calc with failing leak probe got code=%d, want ExitInfra(4) (out=%q err=%q)", code, out.String(), errBuf.String())
	}
	if strings.Contains(out.String(), `"sessions_leaked":0`) {
		t.Fatalf("must not emit false sessions_leaked:0 JSON when leak verification failed: %s", out.String())
	}
	if !strings.Contains(errBuf.String(), "colab leak check failed") {
		t.Fatalf("expected explicit stderr warning on leak check failure, got %q", errBuf.String())
	}
}
