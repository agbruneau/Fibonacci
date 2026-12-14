package conformance_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

var (
	envOnce sync.Once
	envInst *runner.Environment
	envErr  error

	oracleOnce   sync.Once
	oracleFrames map[uint64]fibc.FrameSummary
	oracleErr    error

	gpuVectorsOnce sync.Once
	gpuVectors     []fibGPUVector
	gpuVectorsErr  error

	// cudaMu serializes CUDA target invocations so concurrent subtests do not
	// contend on GPU context initialization or VRAM.
	cudaMu sync.Mutex
)

type fibGPUVector struct {
	File     string `json:"file"`
	N        uint64 `json:"n"`
	Bitlen   uint64 `json:"bitlen"`
	NumLimbs uint64 `json:"num_limbs"`
	ByteLen  uint64 `json:"byte_len"`
	SHA256   string `json:"sha256"`
	Sci      string `json:"sci"`
}

func sharedEnv(t *testing.T) *runner.Environment {
	t.Helper()
	envOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		envInst, envErr = runner.Discover(ctx)
	})
	if envErr != nil {
		t.Fatalf("runner.Discover failed: %v", envErr)
	}
	return envInst
}

func testContext(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

func requireTarget(t *testing.T, env *runner.Environment, id runner.TargetID) runner.TargetInfo {
	t.Helper()
	info, ok := env.Target(id)
	if !ok {
		t.Fatalf("unknown target %q", id)
	}
	if !info.Available {
		t.Skipf("target %s unavailable: %s", id, info.SkipReason)
	}
	return info
}

func isCUDATarget(id runner.TargetID) bool {
	return id == runner.FibGPUCudaNTT || id == runner.FibGPUCudaCuFFT || id == runner.FibCPUGPUCUDA
}

func computeFIBCSafe(ctx context.Context, env *runner.Environment, id runner.TargetID, n uint64, primes []uint64) (runner.ComputeResult, error) {
	if isCUDATarget(id) {
		cudaMu.Lock()
		defer cudaMu.Unlock()
	}
	return env.ComputeFIBC(ctx, id, n, primes)
}

func computeSciSafe(ctx context.Context, env *runner.Environment, id runner.TargetID, n uint64, precision int) (string, time.Duration, error) {
	if isCUDATarget(id) {
		cudaMu.Lock()
		defer cudaMu.Unlock()
	}
	return env.ComputeSci(ctx, id, n, precision)
}

func computeListFIBCSafe(ctx context.Context, env *runner.Environment, id runner.TargetID, spec string, primes []uint64) (fibc.StreamListSummary, time.Duration, error) {
	if isCUDATarget(id) {
		cudaMu.Lock()
		defer cudaMu.Unlock()
	}
	return env.ComputeListFIBC(ctx, id, spec, primes)
}

func loadPolyOracle(t *testing.T, env *runner.Environment) map[uint64]fibc.FrameSummary {
	t.Helper()
	oracleOnce.Do(func() {
		oraclePath := filepath.Join(env.FibPolyDir, "contracts", "oracle.fibc")
		f, err := os.Open(oraclePath)
		if err != nil {
			oracleErr = err
			return
		}
		defer f.Close()

		stream, err := fibc.ValidateStreamList(f, fibc.DefaultPrimes[:])
		if err != nil {
			oracleErr = err
			return
		}
		frames := make(map[uint64]fibc.FrameSummary, len(stream.Frames))
		for _, fr := range stream.Frames {
			if err := fibc.VerifyResidues(fr.N, fibc.DefaultPrimes[:], fr.Residues); err != nil {
				oracleErr = err
				return
			}
			frames[fr.N] = fr
		}
		oracleFrames = frames
	})
	if oracleErr != nil {
		t.Fatalf("load FibPolyglotte/contracts/oracle.fibc: %v", oracleErr)
	}
	return oracleFrames
}

func loadFibGPUVectors(t *testing.T, env *runner.Environment) []fibGPUVector {
	t.Helper()
	gpuVectorsOnce.Do(func() {
		vecPath := filepath.Join(env.FibGPUDir, "contracts", "vectors.json")
		raw, err := os.ReadFile(vecPath)
		if err != nil {
			gpuVectorsErr = err
			return
		}
		var vecs []fibGPUVector
		if err := json.Unmarshal(raw, &vecs); err != nil {
			gpuVectorsErr = err
			return
		}
		gpuVectors = vecs
	})
	if gpuVectorsErr != nil {
		t.Fatalf("load FibGPU/contracts/vectors.json: %v", gpuVectorsErr)
	}
	return gpuVectors
}

func runBounded(workers, count int, fn func(i int)) {
	if workers <= 1 || count <= 1 {
		for i := range count {
			fn(i)
		}
		return
	}
	if workers > count {
		workers = count
	}
	jobs := make(chan int, count)
	for i := range count {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				fn(idx)
			}
		}()
	}
	wg.Wait()
}
