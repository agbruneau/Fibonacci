package conformance_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func expectedRangeIndices(start, end uint64) []uint64 {
	out := make([]uint64, 0, end-start+1)
	for n := start; n <= end; n++ {
		out = append(out, n)
	}
	return out
}

func TestStreamingListFIBCParity(t *testing.T) {
	env := sharedEnv(t)
	listTargets := env.TargetsForList()
	if len(listTargets) == 0 {
		t.Fatal("no list-capable targets discovered")
	}

	// Confirm cuda-cufft is explicitly excluded from list-capable targets and rejects ComputeListFIBC.
	t.Run("CudaCuFFTListUnsupported", func(t *testing.T) {
		info, ok := env.Target(runner.FibGPUCudaCuFFT)
		if !ok {
			t.Fatalf("missing target info for %s", runner.FibGPUCudaCuFFT)
		}
		if info.SupportsList {
			t.Fatalf("%s SupportsList = true, want false", runner.FibGPUCudaCuFFT)
		}
		if info.Available {
			ctx := testContext(t, 15*time.Second)
			if _, _, err := env.ComputeListFIBC(ctx, runner.FibGPUCudaCuFFT, "0..5", fibc.DefaultPrimes[:]); err == nil {
				t.Fatalf("expected ComputeListFIBC(%s) to return error", runner.FibGPUCudaCuFFT)
			}
		}
	})

	oracle := loadPolyOracle(t, env)

	specs := []struct {
		name    string
		spec    string
		indices []uint64
	}{
		{
			name:    "prefix_0_100",
			spec:    "0..100",
			indices: expectedRangeIndices(0, 100),
		},
		{
			name:    "subrange_90_100",
			spec:    "90..100",
			indices: expectedRangeIndices(90, 100),
		},
		{
			name:    "arbitrary_non_contiguous",
			spec:    "0,1,2,10,93,94,1000",
			indices: []uint64{0, 1, 2, 10, 93, 94, 1000},
		},
	}

	ctx := testContext(t, 3*time.Minute)

	for _, sc := range specs {
		t.Run(sc.name, func(t *testing.T) {
			type listOut struct {
				info runner.TargetInfo
				sum  fibc.StreamListSummary
				err  error
			}
			outs := make([]listOut, len(listTargets))

			runBounded(6, len(listTargets), func(i int) {
				info := listTargets[i]
				sum, _, err := computeListFIBCSafe(ctx, env, info.ID, sc.spec, fibc.DefaultPrimes[:])
				outs[i] = listOut{info: info, sum: sum, err: err}
			})

			var refSHA [32]byte
			var refBytes uint64
			var refTarget runner.TargetID
			hasRef := false

			for _, out := range outs {
				id := out.info.ID
				if out.err != nil {
					t.Errorf("target %s spec=%q failed: %v", id, sc.spec, out.err)
					continue
				}
				sum := out.sum
				if len(sum.Frames) != len(sc.indices) {
					t.Errorf("target %s spec=%q frame count=%d, want %d", id, sc.spec, len(sum.Frames), len(sc.indices))
					continue
				}

				for idx, wantN := range sc.indices {
					fr := sum.Frames[idx]
					if fr.N != wantN {
						t.Errorf("target %s spec=%q frame[%d].N=%d, want %d", id, sc.spec, idx, fr.N, wantN)
						break
					}
					if err := fibc.VerifyResidues(fr.N, fibc.DefaultPrimes[:], fr.Residues); err != nil {
						t.Errorf("target %s spec=%q frame[%d] (N=%d) VerifyResidues failed: %v", id, sc.spec, idx, fr.N, err)
						break
					}
					assertBitlenBounds(t, fr.N, fr.Bitlen, fmt.Sprintf("%s/%s[%d]", id, sc.spec, idx))

					if oraFr, ok := oracle[fr.N]; ok {
						if fr.SHA256 != oraFr.SHA256 {
							t.Errorf("target %s spec=%q frame[%d] (N=%d) SHA256=%x != oracle.fibc %x",
								id, sc.spec, idx, fr.N, fr.SHA256, oraFr.SHA256)
							break
						}
					}
				}

				if !hasRef {
					refSHA = sum.SHA256
					refBytes = sum.TotalBytes
					refTarget = id
					hasRef = true
				} else {
					if sum.SHA256 != refSHA {
						t.Errorf("spec=%q stream SHA256 mismatch: %s (%x) != %s (%x)", sc.spec, id, sum.SHA256, refTarget, refSHA)
					}
					if sum.TotalBytes != refBytes {
						t.Errorf("spec=%q stream TotalBytes mismatch: %s (%d) != %s (%d)", sc.spec, id, sum.TotalBytes, refTarget, refBytes)
					}
				}
			}
		})
	}
}
