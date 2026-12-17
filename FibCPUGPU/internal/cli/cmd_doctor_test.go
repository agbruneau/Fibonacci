package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

func TestRunDoctorWithSyntheticStates(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		host     sysinfo.HostInfo
		workers  sysinfo.WorkersInfo
		spillErr error
		jsonOut  bool
		wantCode int
		wantOK   bool
	}{
		{
			name: "healthy_ram_with_workers",
			host: sysinfo.HostInfo{
				OS:                "windows",
				CPUCores:          24,
				MemTotalBytes:     64 * sysinfo.GiB,
				MemAvailableBytes: 48 * sysinfo.GiB,
				MemoryMode100B:    sysinfo.MemoryModeRAM,
				SpillDir:          "/tmp",
				SpillFSType:       "NTFS",
			},
			workers: sysinfo.WorkersInfo{
				CPUBin:  "build/fibcpugpu-cpu.exe",
				CPUOK:   true,
				CUDABin: "build/fibcpugpu-cuda",
				CUDAOK:  true,
			},
			jsonOut:  true,
			wantCode: ExitOK,
			wantOK:   true,
		},
		{
			name: "healthy_spill_odirect",
			host: sysinfo.HostInfo{
				OS:                   "linux",
				CPUCores:             24,
				MemTotalBytes:        31 * sysinfo.GiB,
				MemAvailableBytes:    29 * sysinfo.GiB,
				MemoryMode100B:       sysinfo.MemoryModeSpillODirect,
				WSLConfigRecommended: true,
				SpillDir:             "/tmp",
			},
			workers: sysinfo.WorkersInfo{
				CPUBin: "build/fibcpugpu-cpu",
				CPUOK:  true,
			},
			jsonOut:  true,
			wantCode: ExitOK,
			wantOK:   true,
		},
		{
			name: "degraded_missing_cpu_worker",
			host: sysinfo.HostInfo{
				OS:                "linux",
				CPUCores:          24,
				MemTotalBytes:     64 * sysinfo.GiB,
				MemAvailableBytes: 48 * sysinfo.GiB,
				MemoryMode100B:    sysinfo.MemoryModeRAM,
				SpillDir:          "/tmp",
				SpillFSType:       "ext4",
			},
			workers:  sysinfo.WorkersInfo{},
			jsonOut:  true,
			wantCode: ExitInfra,
			wantOK:   false,
		},
		{
			name: "degraded_ram_insufficient",
			host: sysinfo.HostInfo{
				OS:                "linux",
				CPUCores:          8,
				MemTotalBytes:     16 * sysinfo.GiB,
				MemAvailableBytes: 12 * sysinfo.GiB,
				MemoryMode100B:    sysinfo.MemoryModeInsufficient,
				SpillDir:          "/tmp",
				SpillFSType:       "ext4",
			},
			jsonOut:  true,
			wantCode: ExitInfra,
			wantOK:   false,
		},
		{
			name: "degraded_fat32_text",
			host: sysinfo.HostInfo{
				OS:                "windows",
				CPUCores:          24,
				MemTotalBytes:     64 * sysinfo.GiB,
				MemAvailableBytes: 48 * sysinfo.GiB,
				MemoryMode100B:    sysinfo.MemoryModeRAM,
				SpillDir:          `G:\spill`,
				SpillFSType:       "FAT32",
			},
			spillErr: errors.New("FAT32 rejected"),
			jsonOut:  false,
			wantCode: ExitInfra,
			wantOK:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := runDoctorWithProbes(
				context.Background(),
				DoctorConfig{JSON: tc.jsonOut},
				&out,
				&errBuf,
				func(context.Context) sysinfo.HostInfo { return tc.host },
				func(context.Context) sysinfo.WorkersInfo { return tc.workers },
				func(string) error { return tc.spillErr },
			)
			if code != tc.wantCode {
				t.Fatalf("code=%d, want %d (out=%q err=%q)", code, tc.wantCode, out.String(), errBuf.String())
			}
			if tc.jsonOut {
				var rep DoctorReport
				if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
					t.Fatalf("invalid doctor JSON %q: %v", out.String(), err)
				}
				if rep.OK != tc.wantOK {
					t.Fatalf("rep.OK=%v, want %v", rep.OK, tc.wantOK)
				}
				for _, chk := range rep.Checks {
					if strings.Contains(chk.Detail, "J0") || strings.Contains(chk.Detail, "T04") || strings.Contains(chk.Detail, "T07") {
						t.Fatalf("stale milestone wording in check %s: %q", chk.ID, chk.Detail)
					}
					if chk.ID == "worker_cpu" && chk.OK != tc.workers.CPUOK {
						t.Fatalf("worker_cpu OK=%v, want %v", chk.OK, tc.workers.CPUOK)
					}
					if chk.ID == "worker_cuda" && chk.OK != tc.workers.CUDAOK {
						t.Fatalf("worker_cuda OK=%v, want %v", chk.OK, tc.workers.CUDAOK)
					}
				}
			}
		})
	}

	// Generic write failure (non-EPIPE) in doctor JSON and text -> ExitInfra with diagnostic on stderr.
	var errOut bytes.Buffer
	ioFail := errFailWriter{err: errors.New("disk full")}
	c := runDoctorWithProbes(
		context.Background(),
		DoctorConfig{JSON: true},
		ioFail,
		&errOut,
		func(context.Context) sysinfo.HostInfo { return sysinfo.HostInfo{MemoryMode100B: sysinfo.MemoryModeRAM} },
		func(context.Context) sysinfo.WorkersInfo { return sysinfo.WorkersInfo{} },
		func(string) error { return nil },
	)
	if c != ExitInfra || errOut.Len() == 0 {
		t.Errorf("doctor JSON write err got (%d, %q)", c, errOut.String())
	}

	errOut.Reset()
	c = runDoctorWithProbes(
		context.Background(),
		DoctorConfig{JSON: false},
		ioFail,
		&errOut,
		func(context.Context) sysinfo.HostInfo { return sysinfo.HostInfo{MemoryMode100B: sysinfo.MemoryModeRAM} },
		func(context.Context) sysinfo.WorkersInfo { return sysinfo.WorkersInfo{} },
		func(string) error { return nil },
	)
	if c != ExitInfra || errOut.Len() == 0 {
		t.Errorf("doctor text write err got (%d, %q)", c, errOut.String())
	}

	// Dispatch unknown action & Run non-EPIPE write errors & small stream preflight checks.
	var dummyOut, dummyErr bytes.Buffer
	if uc := dispatchAction(context.Background(), Command{Action: Action(99)}, nil, &dummyOut, &dummyErr); uc != ExitUsage {
		t.Errorf("unknown action got code=%d, want ExitUsage (2)", uc)
	}
	if hc := Run(context.Background(), []string{"--help"}, nil, ioFail, &dummyErr); hc != ExitInfra {
		t.Errorf("help io error got code=%d, want ExitInfra (4)", hc)
	}
	if vc := Run(context.Background(), []string{"--version"}, nil, ioFail, &dummyErr); vc != ExitInfra {
		t.Errorf("version io error got code=%d, want ExitInfra (4)", vc)
	}
	if sw := streamWordBytes(ModulusSpec{ID: ModulusID1e9p7, Value: ModulusVal1e9p7}); sw != 4 {
		t.Errorf("streamWordBytes(10^9+7) = %d, want 4", sw)
	}
	if sw := streamWordBytes(ModulusSpec{ID: ModulusIDCustom, Value: 65537}); sw != 4 {
		t.Errorf("streamWordBytes(65537) = %d, want 4", sw)
	}
	if sw := streamWordBytes(ModulusSpec{ID: ModulusIDPow2_64}); sw != 8 {
		t.Errorf("streamWordBytes(2^64) = %d, want 8", sw)
	}

	// Cover preflightCommandGuards branches across range/stride/stream/calc.
	if err := preflightCommandGuards(Command{Action: ActionRange, Range: RangeConfig{Start: 0, End: 10, Format: FormatSci}}); err != nil {
		t.Errorf("range sci empty output guard err=%v", err)
	}
	if err := preflightCommandGuards(Command{Action: ActionStride, Stride: RangeConfig{Start: 0, End: 10, Step: 2, StepSet: true, Format: FormatBin}}); err != nil {
		t.Errorf("stride tiny bin stdout guard err=%v", err)
	}
	if err := preflightCommandGuards(Command{Action: ActionStream, Stream: StreamConfig{Start: 0, End: 10, Format: FormatDigest, Output: "unused"}}); err != nil {
		t.Errorf("stream digest guard err=%v", err)
	}
	if err := preflightCommandGuards(Command{Action: ActionStream, Stream: StreamConfig{Start: 0, End: 100_000_000_000, Format: FormatSciBin, Precision: 34, Output: "out.fibs"}}); err == nil {
		t.Error("expected stream 100B sci-bin P=34 disk budget guard error")
	}
	if err := preflightCommandGuards(Command{Action: ActionStream, Stream: StreamConfig{Start: 0, End: 10, Format: FormatMod, Modulus: ModulusSpec{ID: ModulusID1e9p7, Value: ModulusVal1e9p7}, Output: ""}}); err != nil {
		t.Errorf("stream mod empty output guard err=%v", err)
	}
	if dl, msg := checkCanceledOrExpired(context.Background()); dl != ExitOK || msg != "" {
		t.Errorf("active ctx got (%d, %q)", dl, msg)
	}
	expCtx, expCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expCancel()
	if dl, _ := checkCanceledOrExpired(expCtx); dl != ExitCanceled {
		t.Errorf("expired deadline got %d, want ExitCanceled", dl)
	}
}

type errFailWriter struct {
	err error
}

func (w errFailWriter) Write([]byte) (int, error) { return 0, w.err }
