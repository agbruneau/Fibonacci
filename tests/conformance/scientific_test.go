package conformance_test

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/runner"
)

func assertSciFormat(t *testing.T, n uint64, precision int, got string, label string) {
	t.Helper()
	if n == 0 {
		if got != "0" {
			t.Errorf("%s: F(0) P=%d sci=%q, want \"0\"", label, precision, got)
		}
		return
	}
	var pattern string
	if precision == 1 {
		pattern = `^[1-9]e\+[0-9]{2,}$`
	} else {
		pattern = fmt.Sprintf(`^[1-9]\.[0-9]{%d}e\+[0-9]{2,}$`, precision-1)
	}
	re := regexp.MustCompile(pattern)
	if !re.MatchString(got) {
		t.Errorf("%s: F(%d) P=%d sci=%q does not match %s", label, n, precision, got, pattern)
	}
}

func TestScientificNotationParityAllTargets(t *testing.T) {
	env := sharedEnv(t)
	avail := env.AvailableTargets()
	if len(avail) == 0 {
		t.Fatal("no available targets discovered")
	}

	vecByN := make(map[uint64]fibGPUVector)
	for _, v := range loadFibGPUVectors(t, env) {
		vecByN[v.N] = v
	}

	values := []uint64{0, 1, 2, 10, 93, 94, 1000, 100000}
	precisions := []int{1, 7, 15, 34}
	if testing.Short() {
		values = []uint64{0, 1, 10, 94, 1000}
		precisions = []int{1, 7, 34}
	}

	type sciJob struct {
		n uint64
		p int
	}
	var jobs []sciJob
	for _, n := range values {
		for _, p := range precisions {
			jobs = append(jobs, sciJob{n: n, p: p})
		}
	}

	ctx := testContext(t, 3*time.Minute)

	// Run per-target concurrently (CUDA targets serialize via cudaMu), collecting
	// outputs into a deterministic [targetIdx][jobIdx] matrix to compare cleanly.
	type cell struct {
		val string
		err error
	}
	grid := make([][]cell, len(avail))
	for i := range grid {
		grid[i] = make([]cell, len(jobs))
	}

	// Execute all (target, job) pairs using bounded parallelism.
	type flatTask struct {
		ti int
		ji int
	}
	tasks := make([]flatTask, 0, len(avail)*len(jobs))
	for ti := range avail {
		for ji := range jobs {
			tasks = append(tasks, flatTask{ti: ti, ji: ji})
		}
	}

	runBounded(8, len(tasks), func(idx int) {
		ft := tasks[idx]
		id := avail[ft.ti].ID
		job := jobs[ft.ji]
		val, _, err := computeSciSafe(ctx, env, id, job.n, job.p)
		grid[ft.ti][ft.ji] = cell{val: val, err: err}
	})

	for ji, job := range jobs {
		t.Run(fmt.Sprintf("N=%d/P=%d", job.n, job.p), func(t *testing.T) {
			var refVal string
			var refTarget runner.TargetID
			hasRef := false

			vec, hasVec := vecByN[job.n]

			for ti, info := range avail {
				c := grid[ti][ji]
				if c.err != nil {
					t.Errorf("target %s failed: %v", info.ID, c.err)
					continue
				}
				assertSciFormat(t, job.n, job.p, c.val, string(info.ID))

				if job.p == 7 && hasVec && c.val != vec.Sci {
					t.Errorf("target %s F(%d) P=7 sci=%q != vectors.json %q", info.ID, job.n, c.val, vec.Sci)
				}

				if !hasRef {
					refVal = c.val
					refTarget = info.ID
					hasRef = true
				} else if c.val != refVal {
					t.Errorf("F(%d) P=%d sci mismatch: %s=%q != %s=%q", job.n, job.p, info.ID, c.val, refTarget, refVal)
				}
			}
		})
	}
}

func TestScientificRoundingAndCarryEdgeCases(t *testing.T) {
	env := sharedEnv(t)
	avail := env.AvailableTargets()
	if len(avail) == 0 {
		t.Fatal("no available targets discovered")
	}

	cases := []struct {
		name      string
		n         uint64
		precision int
		want      string
	}{
		{name: "zero_p1", n: 0, precision: 1, want: "0"},
		{name: "zero_p7", n: 0, precision: 7, want: "0"},
		{name: "zero_p34", n: 0, precision: 34, want: "0"},
		{name: "one_p1_two_digit_exp", n: 1, precision: 1, want: "1e+00"},
		{name: "half_to_even_tie_up_F10_55", n: 10, precision: 1, want: "6e+01"},
		{name: "half_to_even_tie_down_F20_6765", n: 20, precision: 3, want: "6.76e+03"},
		{name: "carry_overflow_F16_987_p1", n: 16, precision: 1, want: "1e+03"},
		{name: "carry_no_overflow_F16_987_p2", n: 16, precision: 2, want: "9.9e+02"},
		{name: "boundary_128bit_F185_p7", n: 185, precision: 7, want: "2.056972e+38"},
		{name: "beyond_float64_F10000_p17", n: 10000, precision: 17, want: "3.3644764876431783e+2089"},
	}

	ctx := testContext(t, 2*time.Minute)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			type out struct {
				val string
				err error
			}
			outs := make([]out, len(avail))
			runBounded(8, len(avail), func(i int) {
				val, _, err := computeSciSafe(ctx, env, avail[i].ID, tc.n, tc.precision)
				outs[i] = out{val: val, err: err}
			})

			for i, info := range avail {
				if outs[i].err != nil {
					t.Errorf("target %s failed: %v", info.ID, outs[i].err)
					continue
				}
				assertSciFormat(t, tc.n, tc.precision, outs[i].val, string(info.ID))
				if outs[i].val != tc.want {
					t.Errorf("target %s F(%d) P=%d = %q, want %q", info.ID, tc.n, tc.precision, outs[i].val, tc.want)
				}
			}
		})
	}
}
