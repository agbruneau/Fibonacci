package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

func TestNoGoroutineLeak(t *testing.T) {
	// Intentionally non-parallel so global runtime.NumGoroutine() measures only this test.
	runtime.GC()
	time.Sleep(10 * time.Millisecond)
	before := runtime.NumGoroutine()

	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"--version"}, nil, &out, &errBuf); code != ExitOK {
		t.Fatalf("--version failed: code=%d err=%q", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	golden := filepath.Join("..", "..", "contracts", "fib_94.fibc")
	if code := Run(context.Background(), []string{"verify", "--no-fibcpu", "--json", golden}, nil, &out, &errBuf); code != ExitOK {
		t.Fatalf("verify golden failed: code=%d err=%q", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runDoctorWithProbes(
		context.Background(),
		DoctorConfig{JSON: true},
		&out,
		&errBuf,
		func(context.Context) sysinfo.HostInfo {
			return sysinfo.HostInfo{OS: "linux", CPUCores: 24, MemTotalBytes: 64 * sysinfo.GiB, MemAvailableBytes: 48 * sysinfo.GiB, MemoryMode100B: sysinfo.MemoryModeRAM, SpillDir: "/tmp"}
		},
		func(context.Context) sysinfo.WorkersInfo {
			return sysinfo.WorkersInfo{CPUBin: "fibcpugpu-cpu", CPUOK: true}
		},
		func(string) error { return nil },
	); code != ExitOK {
		t.Fatalf("doctor probe failed: code=%d err=%q", code, errBuf.String())
	}

	// Exercise canceled and expired contexts through Run.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = Run(canceledCtx, []string{"doctor", "--json"}, nil, &out, &errBuf)

	expiredCtx, cancelExp := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExp()
	_ = Run(expiredCtx, []string{"calc", "--timeout", "1ms", "10"}, nil, &out, &errBuf)

	// Exercise mocked hybrid calc path (0 CU) with concurrent pair + breaker goroutines.
	mock := newColabMockCluster()
	deps := makeTempColabExecDeps(t, mock)
	var mu sync.Mutex
	var calls []string
	deps.localRunner = makeMockLocalRunner(&mu, &calls, 0, false, false)
	cmd, err := Parse([]string{"calc", "--target", "hybrid", "--colab-gpu", "none", "--colab-cpu-workers", "1", "--format", "none", "--json", "10"})
	if err != nil {
		t.Fatalf("Parse hybrid calc failed: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := dispatchColabOrHybridWithDeps(context.Background(), cmd, deps, nil, &out, &errBuf); code != ExitOK {
		t.Fatalf("mocked hybrid calc failed: code=%d err=%q", code, errBuf.String())
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	after := runtime.NumGoroutine()
	for after > before && time.Now().Before(deadline) {
		runtime.GC()
		runtime.Gosched()
		time.Sleep(10 * time.Millisecond)
		after = runtime.NumGoroutine()
	}
	if after > before {
		t.Fatalf("goroutine leak detected: before=%d after=%d delta=%d", before, after, after-before)
	}
}
