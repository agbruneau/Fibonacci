package telemetry_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/telemetry"
)

type fakeActivityState struct {
	heavy atomic.Bool
	bench atomic.Bool
	cuda  atomic.Bool
	flint atomic.Bool
	any   atomic.Bool
}

func (f *fakeActivityState) IsHeavyRAMHeld() bool    { return f.heavy.Load() }
func (f *fakeActivityState) IsBenchmarkActive() bool { return f.bench.Load() }
func (f *fakeActivityState) HasActiveCUDAJob() bool  { return f.cuda.Load() }
func (f *fakeActivityState) HasActiveFlintJob() bool { return f.flint.Load() }
func (f *fakeActivityState) HasActiveAnyJob() bool   { return f.any.Load() }

func TestTelemetryZeroPollingWithoutSubscribers(t *testing.T) {
	state := &fakeActivityState{}
	state.any.Store(true)
	state.cuda.Store(true)
	state.flint.Store(true)

	var hostCalls, wslCalls, gpuCalls atomic.Int32
	svc := telemetry.NewServiceWithOptions(state, telemetry.Options{
		IdleInterval:   20 * time.Millisecond,
		ActiveInterval: 10 * time.Millisecond,
		WSLInterval:    30 * time.Millisecond,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			hostCalls.Add(1)
			return telemetry.HostSample{CPUPct: 12.5, RAMUsedBytes: "1000", RAMTotalBytes: "2000"}, nil
		},
		WSLProbe: func(ctx context.Context) (string, error) {
			wslCalls.Add(1)
			return "4096", nil
		},
		GPUProbe: func(ctx context.Context) (telemetry.GPUSample, error) {
			gpuCalls.Add(1)
			return telemetry.GPUSample{Name: "RTX 5080"}, nil
		},
	})
	defer svc.Close()

	// 0 subscribers for 250 ms -> 0 probe calls (RF-BE-09).
	time.Sleep(250 * time.Millisecond)
	if hostCalls.Load() != 0 || wslCalls.Load() != 0 || gpuCalls.Load() != 0 {
		t.Fatalf("expected 0 probe calls without subscribers, got host=%d wsl=%d gpu=%d",
			hostCalls.Load(), wslCalls.Load(), gpuCalls.Load())
	}
}

func TestTelemetryCadenceAndWSLThrottle(t *testing.T) {
	state := &fakeActivityState{}

	var hostCalls, wslCalls, gpuCalls atomic.Int32
	svc := telemetry.NewServiceWithOptions(state, telemetry.Options{
		IdleInterval:   160 * time.Millisecond,
		ActiveInterval: 30 * time.Millisecond,
		WSLInterval:    180 * time.Millisecond,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			hostCalls.Add(1)
			return telemetry.HostSample{CPUPct: 20, RAMUsedBytes: "100", RAMTotalBytes: "200"}, nil
		},
		WSLProbe: func(ctx context.Context) (string, error) {
			wslCalls.Add(1)
			return "8192", nil
		},
		GPUProbe: func(ctx context.Context) (telemetry.GPUSample, error) {
			gpuCalls.Add(1)
			return telemetry.GPUSample{Name: "RTX 5080", UtilPct: 50}, nil
		},
	})
	defer svc.Close()

	// 1. Exploratory flint job: host polls at ~30 ms, WSL throttled to >= 180 ms, GPU not polled (no CUDA job).
	state.any.Store(true)
	state.flint.Store(true)
	ch, unsub := svc.Subscribe()
	go func() {
		for range ch {
		}
	}()

	time.Sleep(240 * time.Millisecond)
	unsub()

	hCount := hostCalls.Load()
	wCount := wslCalls.Load()
	gCount := gpuCalls.Load()

	if hCount < 4 {
		t.Fatalf("expected >= 4 host samples at active cadence, got %d", hCount)
	}
	if wCount < 1 || wCount > 3 {
		t.Fatalf("expected WSL MemAvailable throttled (1..3 calls in 240ms with 180ms cap), got %d", wCount)
	}
	if gCount != 0 {
		t.Fatalf("expected 0 GPU polls when no CUDA job is active, got %d", gCount)
	}

	// 2. Active CUDA job -> GPU polled!
	state.flint.Store(false)
	state.cuda.Store(true)
	ch2, unsub2 := svc.Subscribe()
	go func() {
		for range ch2 {
		}
	}()
	time.Sleep(120 * time.Millisecond)
	unsub2()

	if gpuCalls.Load() == 0 {
		t.Fatalf("expected GPU polls during active local CUDA job")
	}

	// 3. After unsubscribe, polling stops completely.
	hostBefore := hostCalls.Load()
	gpuBefore := gpuCalls.Load()
	time.Sleep(100 * time.Millisecond)
	if hostCalls.Load() != hostBefore || gpuCalls.Load() != gpuBefore {
		t.Fatalf("polling continued after last subscriber unsubscribed")
	}
}

func TestTelemetryThrottlesDuringBenchmark(t *testing.T) {
	state := &fakeActivityState{}
	state.any.Store(true)
	state.cuda.Store(true)
	state.flint.Store(true)
	state.heavy.Store(true)
	state.bench.Store(true) // benchmark/calibration active (P6)

	var hostCalls, gpuCalls, wslCalls atomic.Int32
	svc := telemetry.NewServiceWithOptions(state, telemetry.Options{
		IdleInterval:   200 * time.Millisecond,
		ActiveInterval: 25 * time.Millisecond,
		WSLInterval:    50 * time.Millisecond,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			hostCalls.Add(1)
			return telemetry.HostSample{CPUPct: 95, RAMUsedBytes: "100", RAMTotalBytes: "200"}, nil
		},
		WSLProbe: func(ctx context.Context) (string, error) {
			wslCalls.Add(1)
			return "4096", nil
		},
		GPUProbe: func(ctx context.Context) (telemetry.GPUSample, error) {
			gpuCalls.Add(1)
			return telemetry.GPUSample{Name: "RTX 5080"}, nil
		},
	})
	defer svc.Close()

	ch, unsub := svc.Subscribe()
	go func() {
		for range ch {
		}
	}()
	time.Sleep(260 * time.Millisecond)
	unsub()

	// Under benchmark, cadence drops to IdleInterval (200 ms -> <= 3 polls in 260 ms) and nvidia-smi/WSL are suspended (0 calls).
	if hostCalls.Load() > 3 {
		t.Fatalf("expected host polling throttled to idle cadence under benchmark, got %d calls in 260ms", hostCalls.Load())
	}
	if gpuCalls.Load() != 0 {
		t.Fatalf("expected nvidia-smi suspended under benchmark (RF-BE-09, P6), got %d calls", gpuCalls.Load())
	}
	if wslCalls.Load() != 0 {
		t.Fatalf("expected WSL probe suspended under benchmark (P6), got %d calls", wslCalls.Load())
	}
}

func TestTelemetryKeepsGPUActiveAtIdleIntervalDuringNonBenchmarkHeavyRAM(t *testing.T) {
	state := &fakeActivityState{}
	state.any.Store(true)
	state.cuda.Store(true)
	state.heavy.Store(true)
	state.bench.Store(false) // interactive CUDA N>=1B run (non-benchmark)

	var hostCalls, gpuCalls atomic.Int32
	svc := telemetry.NewServiceWithOptions(state, telemetry.Options{
		IdleInterval:   150 * time.Millisecond,
		ActiveInterval: 25 * time.Millisecond,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			hostCalls.Add(1)
			return telemetry.HostSample{CPUPct: 50, RAMUsedBytes: "100", RAMTotalBytes: "200"}, nil
		},
		GPUProbe: func(ctx context.Context) (telemetry.GPUSample, error) {
			gpuCalls.Add(1)
			return telemetry.GPUSample{Name: "RTX 5080", UtilPct: 92}, nil
		},
	})
	defer svc.Close()

	ch, unsub := svc.Subscribe()
	go func() {
		for range ch {
		}
	}()
	time.Sleep(240 * time.Millisecond)
	unsub()

	if hostCalls.Load() > 3 {
		t.Fatalf("expected idle cadence under HeavyRAM non-benchmark, got %d host calls", hostCalls.Load())
	}
	if gpuCalls.Load() == 0 {
		t.Fatalf("expected telemetry.gpu to remain active at IdleInterval during non-benchmark HeavyRAM CUDA run, got 0 calls")
	}
}

func TestTelemetryDeliversInitialSnapshotToSecondSubscriber(t *testing.T) {
	state := &fakeActivityState{}
	state.any.Store(true)
	state.cuda.Store(true)

	svc := telemetry.NewServiceWithOptions(state, telemetry.Options{
		IdleInterval:   2 * time.Second,
		ActiveInterval: 2 * time.Second,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			return telemetry.HostSample{CPUPct: 15, RAMUsedBytes: "100", RAMTotalBytes: "200"}, nil
		},
		GPUProbe: func(ctx context.Context) (telemetry.GPUSample, error) {
			return telemetry.GPUSample{Name: "RTX 5080", UtilPct: 40}, nil
		},
	})
	defer svc.Close()

	svc.EmitLocks(map[string]any{"gpu_local_held": true, "cpu_used": 1})

	ch1, unsub1 := svc.Subscribe()
	defer unsub1()

	// Drain initial events on subscriber 1 so caches are populated.
	seenHost1 := false
	seenGPU1 := false
	deadline := time.After(2 * time.Second)
	for !(seenHost1 && seenGPU1) {
		select {
		case ev := <-ch1:
			if ev.Type == "telemetry.host" {
				raw, err := json.Marshal(ev.Payload)
				if err != nil {
					t.Fatalf("marshal HostSample: %v", err)
				}
				if !strings.Contains(string(raw), `"wsl_mem_avail_bytes":"0"`) {
					t.Fatalf("HostSample JSON missing wsl_mem_avail_bytes:\"0\": %s", string(raw))
				}
				seenHost1 = true
			}
			if ev.Type == "telemetry.gpu" {
				seenGPU1 = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for initial host/gpu snapshots on sub1")
		}
	}

	// Second subscriber joins while IdleInterval=2s; must immediately receive cached host, gpu, locks.
	ch2, unsub2 := svc.Subscribe()
	defer unsub2()

	got := map[string]bool{}
	fastDeadline := time.After(300 * time.Millisecond)
	for len(got) < 3 {
		select {
		case ev := <-ch2:
			got[ev.Type] = true
		case <-fastDeadline:
			t.Fatalf("second subscriber did not immediately receive initial snapshots, got=%v", got)
		}
	}
	for _, want := range []string{"telemetry.host", "telemetry.gpu", "locks.updated"} {
		if !got[want] {
			t.Errorf("second subscriber missing cached %q event", want)
		}
	}
}

func TestTelemetryEmitsLocksUpdatedEvent(t *testing.T) {
	svc := telemetry.NewServiceWithOptions(nil, telemetry.Options{
		IdleInterval:   2 * time.Second,
		ActiveInterval: 2 * time.Second,
		HostProbe: func(ctx context.Context) (telemetry.HostSample, error) {
			return telemetry.HostSample{CPUPct: 1, RAMUsedBytes: "10", RAMTotalBytes: "20"}, nil
		},
	})
	defer svc.Close()

	ch, unsub := svc.Subscribe()
	defer unsub()

	svc.EmitLocks(map[string]any{"heavy_ram_held": true, "cpu_capacity": 4})

	timeout := time.After(1 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == "locks.updated" {
				m, ok := ev.Payload.(map[string]any)
				if !ok || m["heavy_ram_held"] != true {
					t.Fatalf("unexpected locks.updated payload: %#v", ev.Payload)
				}
				return
			}
		case <-timeout:
			t.Fatalf("timed out waiting for locks.updated event")
		}
	}
}

func TestParseNvidiaSMICSV(t *testing.T) {
	sample, err := telemetry.ParseNvidiaSMICSV("NVIDIA GeForce RTX 5080 Laptop GPU, 84, 5755, 16303, 62, 118.40")
	if err != nil {
		t.Fatalf("ParseNvidiaSMICSV failed: %v", err)
	}
	if sample.Name != "NVIDIA GeForce RTX 5080 Laptop GPU" {
		t.Fatalf("Name = %q", sample.Name)
	}
	if math.Abs(sample.UtilPct-84) > 1e-6 {
		t.Fatalf("UtilPct = %v, want 84", sample.UtilPct)
	}
	if sample.VRAMUsedMiB != 5755 || sample.VRAMTotalMiB != 16303 {
		t.Fatalf("VRAM = %d/%d, want 5755/16303", sample.VRAMUsedMiB, sample.VRAMTotalMiB)
	}
	if sample.TempC != 62 {
		t.Fatalf("TempC = %d, want 62", sample.TempC)
	}
	if math.Abs(sample.PowerW-118.40) > 1e-6 {
		t.Fatalf("PowerW = %v, want 118.40", sample.PowerW)
	}

	if _, err := telemetry.ParseNvidiaSMICSV("bad,line"); err == nil {
		t.Fatalf("expected error on malformed nvidia-smi CSV line")
	}
}
