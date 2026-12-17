package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func makeMockLocalRunner(
	mu *sync.Mutex,
	calls *[]string,
	delay time.Duration,
	flipSHA bool,
	writeBinFile bool,
) func(context.Context, bool, cpuWorkerSpec, []string, protocol.Config, bool) (protocol.Result, int, error) {
	return func(ctx context.Context, isCUDA bool, _ cpuWorkerSpec, args []string, protoCfg protocol.Config, _ bool) (protocol.Result, int, error) {
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return protocol.Result{}, ExitCanceled, ctx.Err()
			}
		}
		mu.Lock()
		engTag := "local_cpu"
		if isCUDA {
			engTag = "local_gpu"
		}
		*calls = append(*calls, engTag+":"+protoCfg.Mode)
		mu.Unlock()

		switch protoCfg.Mode {
		case protocol.ModeCalc:
			n := protoCfg.Targets[0]
			bl, sci, _ := oracle.ExpectedBitLenAndSci(n, protoCfg.Precision)
			sum := sha256.Sum256([]byte(fmt.Sprintf("F(%d)", n)))
			if flipSHA {
				sum[0] ^= 0x01
			}
			outPath := valueAfter(args, "--out")
			if writeBinFile && outPath != "" {
				_ = os.WriteFile(outPath, []byte("LOCAL_FIBC_MOCK"), 0o600)
			}
			eng := "cpu-c2"
			if isCUDA {
				eng = "cuda-3p64"
			}
			return protocol.Result{
				Engine: eng,
				Mode:   protocol.ModeCalc,
				Items: []protocol.VerifiedItem{{
					ItemIndex: 0,
					N:         n,
					Bitlen:    bl,
					NumLimbs:  max(uint64(1), (bl+63)/64),
					SHA256:    hex.EncodeToString(sum[:]),
					Sci:       sci,
					ComputeMS: 1.2,
					VerifyMS:  0.3,
				}},
			}, ExitOK, nil

		case protocol.ModeDagList:
			items := make([]protocol.VerifiedItem, 0, len(protoCfg.Targets))
			for i, n := range protoCfg.Targets {
				bl, sci, _ := oracle.ExpectedBitLenAndSci(n, protoCfg.Precision)
				sum := sha256.Sum256([]byte(fmt.Sprintf("F(%d)", n)))
				if flipSHA && i == 0 {
					sum[0] ^= 0x01
				}
				items = append(items, protocol.VerifiedItem{
					ItemIndex: i,
					N:         n,
					Bitlen:    bl,
					NumLimbs:  max(uint64(1), (bl+63)/64),
					SHA256:    hex.EncodeToString(sum[:]),
					Sci:       sci,
					ComputeMS: 0.7,
					VerifyMS:  0.2,
				})
			}
			return protocol.Result{
				Engine: "cpu-c2",
				Mode:   protocol.ModeDagList,
				Items:  items,
				Done:   protocol.DoneMsg{ItemsVerified: len(items), TotalComputeMS: 1.4, TotalVerifyMS: 0.4},
			}, ExitOK, nil

		case protocol.ModeRange, protocol.ModeStride:
			cnt := countStaticTerms(protoCfg.Start, protoCfg.End, max(uint64(1), protoCfg.Step))
			dig := computeRangeDigestOracle(protoCfg.Start, protoCfg.End, max(uint64(1), protoCfg.Step))
			lbl, lsci, _ := oracle.ExpectedBitLenAndSci(protoCfg.End, protoCfg.Precision)
			totBits := cnt * max(lbl, 1)
			seedMS := 0.1
			stepMS := 0.9
			var digPtr *protocol.DigestSummary
			if protoCfg.Format == FormatDigest {
				digPtr = encodeProtocolDigest(dig)
			}
			return protocol.Result{
				Engine: "cpu-l1tiled",
				Mode:   protoCfg.Mode,
				Done: protocol.DoneMsg{
					Count:          &cnt,
					SeedMS:         &seedMS,
					StepMS:         &stepMS,
					TotalComputeMS: 1.0,
					LastBitlen:     &lbl,
					LastSci:        lsci,
					TotalBits:      &totBits,
					Digest:         digPtr,
				},
			}, ExitOK, nil

		case protocol.ModeStream:
			cnt := (protoCfg.End - protoCfg.Start) + 1
			dig := fastStreamChunkDigest(protoCfg.Start, protoCfg.End)
			var fb uint64
			eng := "cpu-stream"
			if isCUDA {
				eng = "cuda-stream"
			}
			return protocol.Result{
				Engine: eng,
				Mode:   protocol.ModeStream,
				Done: protocol.DoneMsg{
					Count:              &cnt,
					TotalComputeMS:     0.6,
					FallbackBF512Count: &fb,
					Digest:             encodeProtocolDigest(dig),
				},
			}, ExitOK, nil
		default:
			return protocol.Result{}, ExitUsage, errors.New("unsupported mode")
		}
	}
}

// fastStreamChunkDigest computes deterministic splitmix-tagged 3-hash digests quickly for large synthetic indices.
func fastStreamChunkDigest(start, end uint64) oracle.StreamDigest {
	if end-start <= 2000 {
		return computeStreamDigestOracle(start, end)
	}
	// Deterministic synthetic chunk digest preserves commutative 3-hash merge properties across arbitrary splits.
	var d oracle.StreamDigest
	for _, sample := range []uint64{start, end} {
		v := oracle.SplitMix64(sample + 1)
		d.Xor64 ^= v
		d.Sum64 += v
		d.IndexedMixXor64 ^= oracle.SplitMix64(v ^ sample)
	}
	return d
}

func TestHybrid4PillarPullQueueAndCrossCertMock(t *testing.T) {
	t.Parallel()

	t.Run("calc cross-certification ok and 1-bit divergence exit 3", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		var mu sync.Mutex
		var calls []string
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, true)
		deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
			return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
		}

		outFile := filepath.Join(t.TempDir(), "ok.fibc")
		cmd, err := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "l4", "--format", "bin", "-o", outFile, "--json", "10"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid calc failed code=%d err=%s", c, errBuf.String())
		}
		if _, sErr := os.Stat(outFile); sErr != nil {
			t.Fatalf("expected committed %s: %v", outFile, sErr)
		}
		rawJSON := out.String()
		var parsed map[string]any
		if uErr := json.Unmarshal([]byte(rawJSON), &parsed); uErr != nil {
			t.Fatal(uErr)
		}
		colabMap, ok := parsed["colab"].(map[string]any)
		if !ok {
			t.Fatalf("missing colab block in %s", rawJSON)
		}
		if _, hasAccel := colabMap["accelerator"]; hasAccel {
			t.Fatalf("hybrid JSON must not include 'accelerator' key: %v", colabMap)
		}
		if colabMap["target"] != "hybrid" || colabMap["colab_gpu"] != "l4" || len(mock.active) != 0 {
			t.Fatalf("unexpected hybrid JSON/sessions: colab=%v active=%d", colabMap, len(mock.active))
		}

		// Inject 1-bit SHA-256 divergence -> MUST return ExitVerify(3) and MUST NOT commit -o.
		badFile := filepath.Join(t.TempDir(), "divergent.fibc")
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, true, true)
		cmdBad, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "l4", "--format", "bin", "-o", badFile, "--json", "10"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBad, deps, nil, &out, &errBuf); c != ExitVerify {
			t.Fatalf("1-bit divergence got code=%d err=%s, want ExitVerify(3)", c, errBuf.String())
		}
		if _, sErr := os.Stat(badFile); !errors.Is(sErr, os.ErrNotExist) {
			t.Fatalf("divergent artifact %s must not exist", badFile)
		}
		if len(mock.active) != 0 {
			t.Fatalf("expected 0 leaked sessions after exit 3, got %d", len(mock.active))
		}
	})

	t.Run("stream 4-pillar pull-queue mod and P=34 L_anchor=65536 alignment", func(t *testing.T) {
		mock := newColabMockCluster()
		baseRunner := mock.runner()
		deps := makeTempColabExecDeps(t, mock)
		var mu sync.Mutex
		var calls []string
		// Delay Colab provisioning slightly while local workers take 4ms per chunk so all 4 pillars pull chunks.
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 4*time.Millisecond, false, false)
		deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
			return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
		}
		deps.runner = &mockColabRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if containsString(spec.Args, "new") {
					time.Sleep(12 * time.Millisecond)
				}
				return baseRunner.Run(ctx, spec)
			},
			streamFn: baseRunner.StartStream,
		}

		// 1) Precision 34 stream: verify chunks split on L_anchor = 65536 boundaries.
		cmdP34, err := Parse([]string{
			"stream", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1",
			"--format", "digest", "--precision", "34", "--json", "0..1048575",
		})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdP34, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid stream P=34 failed code=%d err=%s", c, errBuf.String())
		}
		var sjP34 StreamJSON
		if err := json.Unmarshal(out.Bytes(), &sjP34); err != nil {
			t.Fatal(err)
		}
		if sjP34.Colab == nil || len(sjP34.Colab.Shards) < 4 || sjP34.Colab.SessionsLeaked != 0 {
			t.Fatalf("unexpected P=34 stream colab metadata: %+v", sjP34.Colab)
		}
		for i, sh := range sjP34.Colab.Shards {
			if i > 0 && sh.Start%streamAnchorInterval != 0 {
				t.Fatalf("shard %d start=%d not aligned to L_anchor=%d", i, sh.Start, streamAnchorInterval)
			}
			if i < len(sjP34.Colab.Shards)-1 && (sh.End+1)%streamAnchorInterval != 0 {
				t.Fatalf("shard %d end+1=%d not aligned to L_anchor=%d", i, sh.End+1, streamAnchorInterval)
			}
		}
		// Verify all 4 pillars are in snake_case pillars_active and shard schema matches.
		if len(sjP34.Colab.PillarsActive) != 4 {
			t.Fatalf("expected 4 pillars_active, got %v", sjP34.Colab.PillarsActive)
		}

		// 2) Modulus 2^64 stream 0..200: verify bit-for-bit MergeDigest3Hash invariance vs single oracle run.
		deps.runner = baseRunner
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		cmdMod, _ := Parse([]string{
			"stream", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1",
			"--format", "digest", "--modulus", "2^64", "--json", "0..200",
		})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdMod, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid stream mod failed code=%d err=%s", c, errBuf.String())
		}
		var sjMod StreamJSON
		if err := json.Unmarshal(out.Bytes(), &sjMod); err != nil {
			t.Fatal(err)
		}
		wantMod := encodeProtocolDigest(computeStreamDigestOracle(0, 200))
		if sjMod.Digest == nil || *sjMod.Digest != *wantMod || sjMod.Count != 201 {
			t.Fatalf("stream mod digest mismatch: got=%v count=%d want=%v", sjMod.Digest, sjMod.Count, wantMod)
		}
	})

	t.Run("range range_hbm vs l1tiled routing and stride hybrid parity", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		var mu sync.Mutex
		var calls []string
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 2*time.Millisecond, false, false)
		// Local 16 GiB GPU < 20 GiB -> local_gpu must NOT run range_hbm; local_cpu runs L1-Tiled, colab_gpu (L4 >= 20 GiB) runs range_hbm.
		deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
			return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 14 * sysinfo.GiB}
		}

		cmdRange, err := Parse([]string{
			"range", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1",
			"--format", "digest", "--json", "0..120",
		})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRange, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid range failed %d %s", c, errBuf.String())
		}
		var rj RangeJSON
		if err := json.Unmarshal(out.Bytes(), &rj); err != nil {
			t.Fatal(err)
		}
		wantRange := encodeProtocolDigest(computeRangeDigestOracle(0, 120, 1))
		if rj.Digest == nil || *rj.Digest != *wantRange || rj.Count != 121 {
			t.Fatalf("range digest mismatch: got=%v count=%d want=%v", rj.Digest, rj.Count, wantRange)
		}
		for _, p := range rj.Colab.PillarsActive {
			if p == "local_gpu" {
				t.Fatalf("local_gpu (< 20 GiB) must not be active for range_hbm: %v", rj.Colab.PillarsActive)
			}
		}

		// Stride across local_cpu + colab_cpu + colab_gpu (CPU stride).
		cmdStride, _ := Parse([]string{
			"stride", "--step", "3", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1",
			"--format", "digest", "--json", "0..90",
		})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStride, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid stride failed %d %s", c, errBuf.String())
		}
		var stj RangeJSON
		if err := json.Unmarshal(out.Bytes(), &stj); err != nil {
			t.Fatal(err)
		}
		wantStride := encodeProtocolDigest(computeRangeDigestOracle(0, 90, 3))
		if stj.Digest == nil || *stj.Digest != *wantStride || stj.Count != 31 || stj.Colab.SessionsLeaked != 0 {
			t.Fatalf("stride digest/count/leaks mismatch: got=%v count=%d want=%v", stj.Digest, stj.Count, wantStride)
		}
	})

	t.Run("http 503 graceful fallback k_ok vs atomic fail exit 4", func(t *testing.T) {
		// 1) CPU worker #2 hits HTTP 503 while GPU + CPU worker #1 succeed -> graceful k_ok=1, ExitOK(0).
		mock := newColabMockCluster()
		mock.failNewOnCall[3] = errors.New("HTTP 503 backend unavailable")
		deps := makeTempColabExecDeps(t, mock)
		var mu sync.Mutex
		var calls []string
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
			return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
		}

		cmdGraceful, _ := Parse([]string{
			"stream", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "2",
			"--format", "digest", "--json", "0..50",
		})
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdGraceful, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("graceful HTTP 503 expected ExitOK(0), got %d stderr=%s", c, errBuf.String())
		}
		var sj StreamJSON
		if err := json.Unmarshal(out.Bytes(), &sj); err != nil {
			t.Fatal(err)
		}
		if sj.Colab == nil || sj.Colab.ColabCPUWorkers == nil || *sj.Colab.ColabCPUWorkers != 1 || len(mock.active) != 0 {
			t.Fatalf("expected graceful fallback colab_cpu_workers=1 & 0 active, got %+v active=%d", sj.Colab, len(mock.active))
		}

		// 2) GPU VM itself hits HTTP 503 -> MUST abort atomically and return ExitInfra(4) with 0 leaked sessions.
		mockFailGPU := newColabMockCluster()
		mockFailGPU.failNewOnCall[1] = errors.New("HTTP 503 backend unavailable")
		depsFail := makeTempColabExecDeps(t, mockFailGPU)
		depsFail.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		depsFail.localHostProbe = deps.localHostProbe
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdGraceful, depsFail, nil, &out, &errBuf); c != ExitInfra || len(mockFailGPU.active) != 0 {
			t.Fatalf("GPU HTTP 503 expected ExitInfra(4)/0 active, got %d active=%d err=%s", c, len(mockFailGPU.active), errBuf.String())
		}

		// 3) 1st CPU worker (with GPU=none) hits HTTP 503 -> MUST fail atomically ExitInfra(4).
		mockFailCPU1 := newColabMockCluster()
		mockFailCPU1.failNewOnCall[1] = errors.New("HTTP 503 backend unavailable")
		depsFailCPU := makeTempColabExecDeps(t, mockFailCPU1)
		depsFailCPU.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		depsFailCPU.localHostProbe = deps.localHostProbe
		cmdCPUOnly, _ := Parse([]string{"stream", "--target", "hybrid", "--colab-cpu-workers", "2", "--format", "digest", "0..50"})
		out.Reset()
		errBuf.Reset()
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCPUOnly, depsFailCPU, nil, &out, &errBuf); c != ExitInfra || len(mockFailCPU1.active) != 0 {
			t.Fatalf("1st CPU worker HTTP 503 expected ExitInfra(4)/0 active, got %d active=%d", c, len(mockFailCPU1.active))
		}
	})

	t.Run("hybrid list multi-milestone", func(t *testing.T) {
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		var mu sync.Mutex
		var calls []string
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
			return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
		}
		cmdList, err := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "l4", "--json", "10,20,30"})
		if err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if c := dispatchColabOrHybridWithDeps(t.Context(), cmdList, deps, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("hybrid list failed %d %s", c, errBuf.String())
		}
		var lj ListJSON
		if err := json.Unmarshal(out.Bytes(), &lj); err != nil {
			t.Fatal(err)
		}
		if lj.Count != 3 || lj.Colab == nil || lj.Colab.Target != "hybrid" || len(mock.active) != 0 {
			t.Fatalf("unexpected hybrid list output: count=%d colab=%+v active=%d", lj.Count, lj.Colab, len(mock.active))
		}
	})
}

func TestHybridExecExtraCoveragePaths(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	var mu sync.Mutex
	var calls []string
	deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
	deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
		return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
	}

	// 1. Hybrid calc with CPU-only Colab worker and text output.
	cmdCalcTxt, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-cpu-workers", "1", "10"})
	var out, errBuf bytes.Buffer
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCalcTxt, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
		t.Fatalf("hybrid calc cpu text failed code=%d err=%s", c, errBuf.String())
	}

	// 2. Hybrid range --format sci -o out.sci (exercises commitHybridSciChunks & appendFileToWriter) + text mode.
	rangeSci := filepath.Join(t.TempDir(), "hybrid_r.sci")
	cmdRangeSci, _ := Parse([]string{"range", "--target", "hybrid", "--colab-gpu", "l4", "--format", "sci", "-o", rangeSci, "0..20"})
	out.Reset()
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeSci, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid range sci failed code=%d err=%s", c, errBuf.String())
	}
	if _, statErr := os.Stat(rangeSci); statErr != nil {
		t.Fatalf("expected hybrid sci file %s: %v", rangeSci, statErr)
	}

	// 3. Hybrid range digest text + stream text.
	cmdRangeTxt, _ := Parse([]string{"range", "--target", "hybrid", "--colab-cpu-workers", "1", "--format", "digest", "0..20"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeTxt, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
		t.Fatalf("hybrid range text failed code=%d", c)
	}
	cmdStreamTxt, _ := Parse([]string{"stream", "--target", "hybrid", "--colab-cpu-workers", "1", "--format", "digest", "0..20"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStreamTxt, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
		t.Fatalf("hybrid stream text failed code=%d", c)
	}

	// 4. Hybrid list CPU-only & 1-bit divergence -> ExitVerify(3) + stdin hybrid list.
	cmdListStdin, _ := Parse([]string{"list", "--target", "hybrid", "--colab-cpu-workers", "1", "--stdin", "--json"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListStdin, deps, bytes.NewBufferString("10\n20\n"), &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid list stdin failed code=%d err=%s", c, errBuf.String())
	}

	depsFlip := deps
	depsFlip.localRunner = makeMockLocalRunner(&mu, &calls, 0, true, false)
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListStdin, depsFlip, bytes.NewBufferString("10\n20\n"), &out, &errBuf); c != ExitVerify {
		t.Fatalf("hybrid list divergence got %d, want ExitVerify(3)", c)
	}

	// 5. Hybrid range sci stdout (no -o), range T4 VRAM floor, and local/remote failure checks.
	cmdRangeSciOut, _ := Parse([]string{"range", "--target", "hybrid", "--colab-gpu", "l4", "--format", "sci", "0..10"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeSciOut, deps, nil, &out, &errBuf); c != ExitOK || out.Len() == 0 {
		t.Fatalf("hybrid range sci stdout failed code=%d err=%s", c, errBuf.String())
	}
	cmdRangeT4, _ := Parse([]string{"range", "--target", "hybrid", "--engine", "cuda", "--colab-gpu", "t4", "0..10"})
	depsLowVRAM := deps
	depsLowVRAM.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
		return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 15 * sysinfo.GiB}
	}
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeT4, depsLowVRAM, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("hybrid range T4 <20 GiB expected ExitInfra(4), got %d", c)
	}
	depsLocalErr := deps
	depsLocalErr.localRunner = func(context.Context, bool, cpuWorkerSpec, []string, protocol.Config, bool) (protocol.Result, int, error) {
		return protocol.Result{}, ExitInfra, errors.New("local worker boom")
	}
	cmdCalcFail, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "l4", "10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCalcFail, depsLocalErr, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("hybrid calc local error got %d, want ExitInfra(4)", c)
	}
	cmdListFail, _ := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "l4", "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListFail, depsLocalErr, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("hybrid list local error got %d, want ExitInfra(4)", c)
	}

	// 6. Extra hybrid branches: L4 high-mem warning, CPU 100B policy reject, local CUDA+multi-pillar calc, list bin/sci, T4 range sci, remote failures.
	cmdL4HM, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "l4", "--high-mem", "10"})
	errBuf.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdL4HM, deps, nil, &out, &errBuf); c != ExitOK || !strings.Contains(errBuf.String(), "warning:") {
		t.Fatalf("hybrid L4 high-mem got code=%d err=%s", c, errBuf.String())
	}
	cmdCPU100B, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-cpu-workers", "1", "100B"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdCPU100B, deps, nil, &out, &errBuf); c != ExitInfra {
		t.Fatalf("hybrid CPU 100B policy got %d, want ExitInfra(4)", c)
	}
	cmdMultiCalc, _ := Parse([]string{"calc", "--target", "hybrid", "--engine", "cuda", "--colab-gpu", "l4", "--colab-cpu-workers", "1", "--json", "10"})
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdMultiCalc, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid multi-pillar calc failed code=%d err=%s", c, errBuf.String())
	}
	hListBin := filepath.Join(t.TempDir(), "hl.fibc")
	cmdListBin, _ := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "l4", "--format", "bin", "-o", hListBin, "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListBin, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid list bin failed code=%d err=%s", c, errBuf.String())
	}
	cmdListSci, _ := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "l4", "--format", "sci", "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdListSci, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid list sci failed code=%d err=%s", c, errBuf.String())
	}
	cmdRangeT4Sci, _ := Parse([]string{"range", "--target", "hybrid", "--colab-gpu", "t4", "--format", "sci", "0..10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRangeT4Sci, deps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid T4 range sci failed code=%d err=%s", c, errBuf.String())
	}
	if c := verifyHybridLocalWorkerPrereqs(cmdListSci, colab.AccelCPU, 1, colabExecDeps{}, &errBuf); c != ExitInfra {
		t.Fatalf("verifyHybridLocalWorkerPrereqs cpu missing got %d", c)
	}
	if c := verifyHybridLocalWorkerPrereqs(cmdListSci, colab.AccelL4, 0, colabExecDeps{}, &errBuf); c != ExitInfra {
		t.Fatalf("verifyHybridLocalWorkerPrereqs cuda missing got %d", c)
	}
	errRemoteDeps := deps
	baseHRunner := deps.runner
	errRemoteDeps.runner = &mockColabRunner{
		runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "colab" && containsString(spec.Args, "ssh") {
				return colab.RunResult{ExitCode: 4, Stderr: "remote ssh boom"}, errors.New("exit status 4")
			}
			return baseHRunner.Run(ctx, spec)
		},
	}
	for _, args := range [][]string{
		{"calc", "--target", "hybrid", "--colab-gpu", "l4", "10"},
		{"list", "--target", "hybrid", "--colab-gpu", "l4", "10,20"},
		{"stream", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1", "--format", "digest", "0..20"},
	} {
		cParsed, _ := Parse(args)
		if c := dispatchColabOrHybridWithDeps(t.Context(), cParsed, errRemoteDeps, nil, &out, &errBuf); c == ExitOK || len(mock.active) != 0 {
			t.Fatalf("hybrid remote failure %v got code=%d active=%d", args, c, len(mock.active))
		}
	}
}

func TestHybridExecStrideModAndErrorPaths(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	var mu sync.Mutex
	var calls []string
	deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
	deps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
		return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
	}
	var out, errBuf bytes.Buffer

	cmdStride, _ := Parse([]string{"stride", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1", "--step", "2", "--format", "digest", "--json", "0..20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdStride, deps, nil, &out, &errBuf); c != ExitOK || len(mock.active) != 0 {
		t.Fatalf("hybrid stride failed code=%d active=%d err=%s", c, len(mock.active), errBuf.String())
	}
	cmdMod, err := Parse([]string{"stream", "--target", "hybrid", "--colab-gpu", "l4", "--format", "digest", "--modulus", "10^9+7", "--json", "0..20"})
	if err != nil {
		t.Fatalf("Parse hybrid stream mod: %v", err)
	}
	out.Reset()
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdMod, deps, nil, &out, &errBuf); c != ExitOK || !strings.Contains(out.String(), `"modulus":"10^9+7"`) {
		t.Fatalf("hybrid stream mod failed code=%d out=%s err=%s", c, out.String(), errBuf.String())
	}
	if c := dispatchHybridAction(t.Context(), Command{Action: ActionBench}, deps, nil, &out, &errBuf); c != ExitUsage {
		t.Fatalf("hybrid bench expected ExitUsage(2), got %d", c)
	}
	cmdBadStdin, _ := Parse([]string{"list", "--target", "hybrid", "--colab-cpu-workers", "1", "--stdin"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBadStdin, deps, bytes.NewBufferString("bad\n"), &out, &errBuf); c != ExitUsage {
		t.Fatalf("hybrid bad stdin expected ExitUsage(2), got %d", c)
	}
	lowBalMock := newColabMockCluster()
	lowBalMock.cuBalance = 0.01
	lowDeps := makeTempColabExecDeps(t, lowBalMock)
	lowDeps.localHostProbe = deps.localHostProbe
	cmdBudget, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "l4", "--max-cu", "0.05", "10"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdBudget, lowDeps, nil, &out, &errBuf); c != ExitInfra || lowBalMock.newCallCount != 0 {
		t.Fatalf("hybrid low balance expected ExitInfra(4)/0 new, got %d/%d", c, lowBalMock.newCallCount)
	}
	if _, err := decodeProtocolDigest(nil); err == nil {
		t.Fatal("expected error decoding nil digest")
	}
	if c := commitHybridSciChunks(RangeConfig{}, []chunkResult{{localSci: filepath.Join(t.TempDir(), "missing.sci")}}, &out, &errBuf); c != ExitInfra {
		t.Fatalf("commitHybridSciChunks missing file expected ExitInfra(4), got %d", c)
	}
}

func TestHybridLocalResolversAndEdgeErrors(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	deps.localRunner = nil
	deps.workerResolver = workerResolverDeps{
		goos:         "linux",
		workers:      sysinfo.WorkersInfo{CPUBin: "/tmp/cpu", CPUOK: true, CUDABin: "/tmp/cuda", CUDAOK: true},
		findBin:      func(string) string { return "" },
		lookExe:      func(s string) (string, error) { return s, nil },
		probeGPU:     func(context.Context) (string, uint64) { return "RTX", 16 * sysinfo.GiB },
		autoCUDAMinN: 100,
	}
	host := sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
	if sp, eng, _, err := resolveLocalHybridCalcSpec(t.Context(), CalcConfig{CommonConfig: CommonConfig{Engine: EngineCUDA}, N: 200}, host, deps); err != nil || !sp.isCUDA || eng != EngineCUDA {
		t.Fatalf("resolveLocalHybridCalcSpec CUDA got sp=%+v eng=%s err=%v", sp, eng, err)
	}
	if sp, eng, err := resolveLocalHybridListSpec(t.Context(), ListConfig{CommonConfig: CommonConfig{Engine: EngineCUDA}}, 200, host, deps); err != nil || !sp.isCUDA || eng != EngineCUDA {
		t.Fatalf("resolveLocalHybridListSpec CUDA got sp=%+v eng=%s err=%v", sp, eng, err)
	}

	// Fallback auto->CPU when CUDABin missing, and error when explicit EngineCUDA & CUDABin missing.
	depsNoCUDA := deps
	depsNoCUDA.workerResolver.workers.CUDABin = ""
	depsNoCUDA.workerResolver.workers.CUDAOK = false
	if sp, eng, _, err := resolveLocalHybridCalcSpec(t.Context(), CalcConfig{CommonConfig: CommonConfig{Engine: EngineAuto}, N: 200}, host, depsNoCUDA); err != nil || sp.isCUDA || eng != EngineCPU {
		t.Fatalf("resolveLocalHybridCalcSpec fallback got sp=%+v eng=%s err=%v", sp, eng, err)
	}
	if _, _, err := resolveLocalHybridListSpec(t.Context(), ListConfig{CommonConfig: CommonConfig{Engine: EngineCUDA}}, 200, host, depsNoCUDA); err == nil {
		t.Fatal("expected error when explicit EngineCUDA has no CUDA binary")
	}

	// prepareHybridSummary errors + verifyHybridListParity mismatch + failingWriter on emitHybridRangeOutcome.
	var errBuf bytes.Buffer
	badAuth := makeTempColabExecDeps(t, mock)
	badAuth.runner = &mockColabRunner{
		runFn: func(context.Context, colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{ExitCode: 4, Stderr: "no valid default credentials found"}, colab.ErrAuth
		},
	}
	if _, _, code := prepareHybridSummary(t.Context(), Command{Action: ActionCalc}, CommonConfig{Colab: ColabOptions{ColabGPU: "l4", ColabGPUSet: true}}, 10, 0, "", badAuth, &errBuf); code != ExitInfra {
		t.Fatalf("prepareHybridSummary auth err got %d", code)
	}
	badProf := makeTempColabExecDeps(t, mock)
	if _, _, code := prepareHybridSummary(t.Context(), Command{Action: ActionCalc}, CommonConfig{Colab: ColabOptions{ColabGPU: "l4", ColabGPUSet: true, ColabCPUWorkers: 5, ColabCPUWorkersSet: true}}, 10, 0, "", badProf, &errBuf); code != ExitUsage {
		t.Fatalf("prepareHybridSummary bad workers got %d", code)
	}
	plan, _ := dag.BuildPlanWithOptions([]uint64{10}, true)
	if _, code := verifyHybridListParity(plan, []protocol.VerifiedItem{{N: 10, Bitlen: 6, SHA256: "aa"}}, []protocol.VerifiedItem{}, &errBuf); code != ExitVerify {
		t.Fatalf("verifyHybridListParity empty colab expected ExitVerify(3), got %d", code)
	}
	if c := emitHybridRangeOutcome(RangeConfig{CommonConfig: CommonConfig{JSON: true}}, false, 1, hybridQueueOutcome{collabMeta: &ColabJSON{}}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitHybridRangeOutcome failingWriter got %d", c)
	}
	if c := emitHybridRangeOutcome(RangeConfig{}, false, 1, hybridQueueOutcome{collabMeta: &ColabJSON{}}, time.Now(), failingCLIWriter{}, &errBuf); c != ExitInfra {
		t.Fatalf("emitHybridRangeOutcome text failingWriter got %d", c)
	}

	// Remote-build stream + list bin --zstd + localRunner failures on stream & range chunks.
	cmdRB, _ := Parse([]string{"stream", "--target", "hybrid", "--colab-gpu", "l4", "--remote-build", "--json", "0..20"})
	rbDeps := makeTempColabExecDeps(t, mock)
	rbDeps.localHostProbe = func(context.Context, string, string) sysinfo.HostInfo {
		return sysinfo.HostInfo{MemAvailableBytes: 64 * sysinfo.GiB, VRAMFreeBytes: 16 * sysinfo.GiB}
	}
	var mu sync.Mutex
	var calls []string
	rbDeps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
	var out bytes.Buffer
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdRB, rbDeps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid remote-build stream failed code=%d err=%s", c, errBuf.String())
	}
	zstOut := filepath.Join(t.TempDir(), "hl.fibc.zst")
	cmdLZ, _ := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "l4", "--format", "bin", "--zstd", "-o", zstOut, "--preserve-order=false", "10,20"})
	if c := dispatchColabOrHybridWithDeps(t.Context(), cmdLZ, rbDeps, nil, &out, &errBuf); c != ExitOK {
		t.Fatalf("hybrid list zstd failed code=%d err=%s", c, errBuf.String())
	}
	errChunkDeps := rbDeps
	errChunkDeps.localRunner = func(context.Context, bool, cpuWorkerSpec, []string, protocol.Config, bool) (protocol.Result, int, error) {
		return protocol.Result{}, ExitInfra, errors.New("chunk boom")
	}
	for _, args := range [][]string{
		{"stream", "--target", "hybrid", "--colab-gpu", "l4", "--format", "digest", "0..20"},
		{"range", "--target", "hybrid", "--colab-gpu", "l4", "--format", "digest", "0..20"},
	} {
		cParsed, _ := Parse(args)
		if c := dispatchColabOrHybridWithDeps(t.Context(), cParsed, errChunkDeps, nil, &out, &errBuf); c == ExitOK {
			t.Fatalf("expected failure for %v", args)
		}
	}
	if code := checkHybridCalcPairErrors(hybridCalcOutcome{code: ExitOK}, hybridCalcOutcome{code: ExitOK}, colab.NewWallClockBreaker(1, 0, 1, colab.NewClusterGuard(), &errBuf), &errBuf); code != ExitVerify {
		t.Fatalf("empty calc pair items expected ExitVerify(3), got %d", code)
	}
}

func TestHybridCrossPlatformWorkerAndDigest(t *testing.T) {
	t.Parallel()

	for _, badDig := range []*protocol.DigestSummary{
		{Xor64: "zzz"},
		{Xor64: "01", Sum64: "zzz"},
		{Xor64: "01", Sum64: "02", IndexedMixXor64: "zzz"},
	} {
		if _, err := decodeProtocolDigest(badDig); err == nil {
			t.Fatalf("expected bad hex digest failure for %+v", badDig)
		}
	}
	if p, err := translateWorkerPathArg(t.Context(), cpuWorkerSpec{useWSL: true}, "/tmp/wsl"); err != nil || p != "/tmp/wsl" {
		t.Fatalf("translateWorkerPathArg posix got (%q, %v)", p, err)
	}
	if cmd := buildWorkerCmd(t.Context(), cpuWorkerSpec{useWSL: true, wslExe: "wsl.exe", wslHome: "/home/u", binPath: "/bin/x"}, []string{"calc"}); cmd == nil || len(cmd.Args) < 5 {
		t.Fatalf("buildWorkerCmd WSL unexpected: %+v", cmd)
	}
	if cmd := buildWorkerCmd(t.Context(), cpuWorkerSpec{}, nil); cmd == nil {
		t.Fatal("buildWorkerCmd local returned nil")
	}
	if estimateColabComputeSec(ActionCalc, 1_000_000_000, 1, false) != 15.0 {
		t.Fatal("estimateColabComputeSec CPU 1B mismatch")
	}
	if estimateColabComputeSec(ActionCalc, 100_000_000_000, 1, false) != 600.0 ||
		estimateColabComputeSec(ActionCalc, 100_000_000_000, 1, true) != 60.0 ||
		estimateColabComputeSec(ActionCalc, 10_000_000_000, 1, true) != 10.0 ||
		estimateColabComputeSec(ActionCalc, 1_000_000_000, 1, true) != 2.0 ||
		estimateColabComputeSec(ActionCalc, 1_000_000, 1, true) != 1.0 {
		t.Fatal("estimateColabComputeSec GPU/CPU tiers mismatch")
	}
	noBin := func(string) string { return "" }
	if sp, err := selectCPUWorkerSpec(t.Context(), workerResolverDeps{goos: "linux", workers: sysinfo.WorkersInfo{CPUBin: "/bin/c", CPUOK: true}}, false); err != nil || sp.binPath != "/bin/c" {
		t.Fatalf("linux selectCPUWorkerSpec got (%+v, %v)", sp, err)
	}
	if _, err := selectCPUWorkerSpec(t.Context(), workerResolverDeps{goos: "linux", findBin: noBin}, false); err == nil {
		t.Fatal("expected error for missing linux cpu worker")
	}
	if sp, err := selectCPUWorkerSpec(t.Context(), workerResolverDeps{goos: "windows", workers: sysinfo.WorkersInfo{CPUBin: `C:\c.exe`, CPUOK: true}}, false); err != nil || sp.binPath != `C:\c.exe` {
		t.Fatalf("windows selectCPUWorkerSpec got (%+v, %v)", sp, err)
	}
	if _, err := selectCPUWorkerSpec(t.Context(), workerResolverDeps{goos: "windows", findBin: noBin}, false); err == nil {
		t.Fatal("expected error for missing windows cpu worker")
	}
	if _, err := selectWSLWorkerSpec(t.Context(), workerResolverDeps{lookExe: func(string) (string, error) { return "", errors.New("no wsl") }}, "", "cpu", "test"); err == nil {
		t.Fatal("expected wsl.exe missing error")
	}
	if _, err := selectWSLWorkerSpec(t.Context(), workerResolverDeps{lookExe: func(string) (string, error) { return "wsl.exe", nil }, findBin: noBin}, "", "cpu", "test"); err == nil {
		t.Fatal("expected linux bin missing error")
	}
	if _, err := selectWSLWorkerSpec(t.Context(), workerResolverDeps{
		lookExe: func(string) (string, error) { return "wsl.exe", nil },
		toWSL:   func(context.Context, string) (string, error) { return "", errors.New("wslpath fail") },
	}, "bin", "cpu", "test"); err == nil {
		t.Fatal("expected toWSL failure")
	}
	if cudaRuntimeReady(t.Context(), workerResolverDeps{goos: "windows", workers: sysinfo.WorkersInfo{CUDAOK: true}, probeGPU: func(context.Context) (string, uint64) { return "RTX", 1 }, lookExe: func(string) (string, error) { return "", errors.New("no wsl") }}) {
		t.Fatal("expected cudaRuntimeReady=false without wsl.exe")
	}
	if ResolveEngine(t.Context(), ActionCalc, EngineAuto, 1_000_000_000, 0, 0, true) != EngineCUDA ||
		ResolveEngine(t.Context(), ActionCalc, EngineAuto, 1_000_000_000, 0, 0, false) != EngineCPU ||
		ResolveEngine(t.Context(), ActionStream, EngineAuto, 0, 0, 20_000_000, true) != EngineCUDA {
		t.Fatal("ResolveEngine routing mismatch")
	}
	if findWorkerFallback("__nonexistent_worker_xyz__") != "" {
		t.Fatal("expected empty findWorkerFallback for nonexistent binary")
	}
	if _, err := defaultProbeWSLHome(t.Context(), "__missing_wsl_exe__"); err == nil {
		t.Fatal("expected error probing missing wsl executable")
	}
}

func TestDefaultColabExecDepsInitializesWorkerResolver(t *testing.T) {
	t.Parallel()

	d := defaultColabExecDeps()
	if d.workerResolver.findBin == nil || d.workerResolver.lookExe == nil || d.workerResolver.probeGPU == nil {
		t.Fatalf("defaultColabExecDeps missing workerResolver callbacks: %+v", d.workerResolver)
	}
	zero := (colabExecDeps{}).withDefaults()
	if zero.workerResolver.findBin == nil || zero.workerResolver.lookExe == nil {
		t.Fatalf("withDefaults() missing workerResolver callbacks: %+v", zero.workerResolver)
	}
	if _, err := resolveLocalHybridCPUSpec(t.Context(), false, zero); err != nil {
		// Acceptable if binary not on cwd, must not panic on nil findBin.
		_ = err
	}
	_, _ = selectLocalHybridCUDASpec(t.Context(), zero)
}

func TestHybridStrideNonDivisibleLastBitlenAndSci(t *testing.T) {
	t.Parallel()

	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	var mu sync.Mutex
	var calls []string
	deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)

	// stride 0..10 --step 3 visits {0, 3, 6, 9}; last term is 9 != 10 (F(9)=34, bitlen=6, sci=3.400000e+01).
	cmd, err := Parse([]string{"stride", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--step", "3", "--format", "digest", "--json", "0..10"})
	if err != nil {
		t.Fatalf("Parse hybrid stride 0..10 --step 3 failed: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf)
	if code != ExitOK {
		t.Fatalf("hybrid stride 0..10 --step 3 failed: code=%d err=%q out=%q", code, errBuf.String(), out.String())
	}
	var res RangeJSON
	if jErr := json.Unmarshal(out.Bytes(), &res); jErr != nil {
		t.Fatalf("invalid stride JSON %q: %v", out.String(), jErr)
	}
	if res.Count != 4 || res.LastBitlen != 6 || res.LastSci != "3.400000e+01" {
		t.Fatalf("hybrid stride 0..10 --step 3 got count=%d last_bitlen=%d last_sci=%q, want (4, 6, 3.400000e+01)",
			res.Count, res.LastBitlen, res.LastSci)
	}

	// Single-term non-divisible stride 10..20 --step 100 visits {10} (F(10)=55, bitlen=6, sci=5.500000e+01).
	cmdSingle, err := Parse([]string{"stride", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--step", "100", "--format", "none", "--json", "10..20"})
	if err != nil {
		t.Fatalf("Parse hybrid stride 10..20 --step 100 failed: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := dispatchColabOrHybridWithDeps(t.Context(), cmdSingle, deps, nil, &out, &errBuf); code != ExitOK {
		t.Fatalf("hybrid stride 10..20 --step 100 failed: code=%d err=%q", code, errBuf.String())
	}
	var singleRes RangeJSON
	if jErr := json.Unmarshal(out.Bytes(), &singleRes); jErr != nil {
		t.Fatalf("invalid single stride JSON %q: %v", out.String(), jErr)
	}
	if singleRes.Count != 1 || singleRes.LastBitlen != 6 || singleRes.LastSci != "5.500000e+01" {
		t.Fatalf("hybrid stride 10..20 --step 100 got count=%d last_bitlen=%d last_sci=%q, want (1, 6, 5.500000e+01)",
			singleRes.Count, singleRes.LastBitlen, singleRes.LastSci)
	}
}

func TestHybridPairCrossCancellation(t *testing.T) {
	t.Parallel()

	// 1. Local fails fast -> Colab peer receives context cancellation promptly (calc & list).
	t.Run("local_fail_cancels_colab_calc", func(t *testing.T) {
		t.Parallel()
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		baseRunner := deps.runner
		colabStarted := make(chan struct{}, 1)
		colabCanceled := make(chan struct{}, 1)
		deps.runner = &mockColabRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if containsString(spec.Args, "ssh") {
					select {
					case colabStarted <- struct{}{}:
					default:
					}
					<-ctx.Done()
					select {
					case colabCanceled <- struct{}{}:
					default:
					}
					return colab.RunResult{ExitCode: 1}, ctx.Err()
				}
				return baseRunner.Run(ctx, spec)
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				select {
				case colabStarted <- struct{}{}:
				default:
				}
				<-ctx.Done()
				select {
				case colabCanceled <- struct{}{}:
				default:
				}
				return nil, ctx.Err()
			},
		}
		deps.localRunner = func(ctx context.Context, _ bool, _ cpuWorkerSpec, _ []string, _ protocol.Config, _ bool) (protocol.Result, int, error) {
			select {
			case <-colabStarted:
			case <-ctx.Done():
				return protocol.Result{}, ExitCanceled, ctx.Err()
			}
			return protocol.Result{}, ExitVerify, errors.New("local verification failure")
		}
		cmd, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--format", "none", "10"})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var out, errBuf bytes.Buffer
		code := dispatchColabOrHybridWithDeps(ctx, cmd, deps, nil, &out, &errBuf)
		if code != ExitVerify {
			t.Fatalf("expected root ExitVerify(3), got %d (err=%q)", code, errBuf.String())
		}
		select {
		case <-colabCanceled:
		default:
			t.Fatal("expected Colab peer to be canceled when local peer failed")
		}
	})

	// 2. Colab fails fast -> local peer receives context cancellation promptly and Colab root code is preserved.
	t.Run("colab_fail_cancels_local_calc", func(t *testing.T) {
		t.Parallel()
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		baseRunner := deps.runner
		deps.runner = &mockColabRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if containsString(spec.Args, "ssh") {
					return colab.RunResult{ExitCode: 1, Stderr: "remote ssh broken"}, errors.New("ssh failed")
				}
				return baseRunner.Run(ctx, spec)
			},
			streamFn: baseRunner.StartStream,
		}
		localCanceled := make(chan struct{}, 1)
		deps.localRunner = func(ctx context.Context, _ bool, _ cpuWorkerSpec, _ []string, _ protocol.Config, _ bool) (protocol.Result, int, error) {
			<-ctx.Done()
			select {
			case localCanceled <- struct{}{}:
			default:
			}
			return protocol.Result{}, ExitCanceled, ctx.Err()
		}
		cmd, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--format", "none", "10"})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var out, errBuf bytes.Buffer
		code := dispatchColabOrHybridWithDeps(ctx, cmd, deps, nil, &out, &errBuf)
		if code != ExitInfra {
			t.Fatalf("expected Colab root ExitInfra(4), got %d (err=%q)", code, errBuf.String())
		}
		select {
		case <-localCanceled:
		default:
			t.Fatal("expected local peer to be canceled when Colab peer failed")
		}
	})

	// 3. List pair cross-cancellation: Colab fails fast -> local list peer receives cancellation promptly.
	t.Run("colab_fail_cancels_local_list", func(t *testing.T) {
		t.Parallel()
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		baseRunner := deps.runner
		deps.runner = &mockColabRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if containsString(spec.Args, "ssh") {
					return colab.RunResult{ExitCode: 1, Stderr: "remote ssh broken"}, errors.New("ssh failed")
				}
				return baseRunner.Run(ctx, spec)
			},
			streamFn: baseRunner.StartStream,
		}
		localCanceled := make(chan struct{}, 1)
		deps.localRunner = func(ctx context.Context, _ bool, _ cpuWorkerSpec, _ []string, _ protocol.Config, _ bool) (protocol.Result, int, error) {
			<-ctx.Done()
			select {
			case localCanceled <- struct{}{}:
			default:
			}
			return protocol.Result{}, ExitCanceled, ctx.Err()
		}
		cmd, _ := Parse([]string{"list", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--format", "none", "10,20"})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var out, errBuf bytes.Buffer
		code := dispatchColabOrHybridWithDeps(ctx, cmd, deps, nil, &out, &errBuf)
		if code != ExitInfra {
			t.Fatalf("expected Colab root ExitInfra(4) on list, got %d (err=%q)", code, errBuf.String())
		}
		select {
		case <-localCanceled:
		default:
			t.Fatal("expected local list peer to be canceled when Colab peer failed")
		}
	})

	// 4. Hybrid finalize leak check error must return ExitInfra.
	t.Run("hybrid_finalize_leak_check_error", func(t *testing.T) {
		t.Parallel()
		mock := newColabMockCluster()
		deps := makeTempColabExecDeps(t, mock)
		baseRunner := deps.runner
		deps.runner = &mockColabRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if containsString(spec.Args, "sessions") {
					return colab.RunResult{ExitCode: 1, Stderr: "sessions probe down"}, errors.New("sessions error")
				}
				return baseRunner.Run(ctx, spec)
			},
			streamFn: baseRunner.StartStream,
		}
		var mu sync.Mutex
		var calls []string
		deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
		cmd, _ := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--format", "none", "--json", "10"})
		var out, errBuf bytes.Buffer
		code := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, nil, &out, &errBuf)
		if code != ExitInfra {
			t.Fatalf("hybrid calc with failing leak probe got code=%d, want ExitInfra(4) (err=%q)", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "colab leak check failed") {
			t.Fatalf("expected stderr leak warning, got %q", errBuf.String())
		}
	})
}
