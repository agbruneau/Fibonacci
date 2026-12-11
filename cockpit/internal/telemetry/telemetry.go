package telemetry

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// Default telemetry polling intervals (FR-ENV-05, Q11).
const (
	DefaultIdleInterval   = 2 * time.Second
	DefaultActiveInterval = 500 * time.Millisecond
	DefaultWSLInterval    = 5 * time.Second
)

// HostSample represents one host CPU/RAM/WSL telemetry snapshot (PRD §7.3 telemetry.host).
type HostSample struct {
	CPUPct           float64 `json:"cpu_pct"`
	RAMUsedBytes     string  `json:"ram_used_bytes"`      // uint64 ASCII
	RAMTotalBytes    string  `json:"ram_total_bytes"`     // uint64 ASCII
	WSLMemAvailBytes string  `json:"wsl_mem_avail_bytes"` // uint64 ASCII ("0" when unavailable)
}

// GPUSample represents one local NVIDIA GPU telemetry sample (PRD §7.3 telemetry.gpu).
type GPUSample struct {
	Name         string  `json:"name"`
	UtilPct      float64 `json:"util_pct"`
	VRAMUsedMiB  int     `json:"vram_used_mib"`
	VRAMTotalMiB int     `json:"vram_total_mib"`
	TempC        int     `json:"temp_c"`
	PowerW       float64 `json:"power_w"`
}

// ActivityState exposes live scheduler occupancy to adapt telemetry cadence without
// contaminating benchmarks (FR-ENV-05, Q11, RF-BE-09).
type ActivityState interface {
	IsHeavyRAMHeld() bool
	IsBenchmarkActive() bool
	HasActiveCUDAJob() bool
	HasActiveFlintJob() bool
	HasActiveAnyJob() bool
}

// Event wraps a typed telemetry SSE event ("telemetry.host", "telemetry.gpu", or "locks.updated").
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Options configures intervals and optional probe overrides (for deterministic unit tests).
type Options struct {
	IdleInterval   time.Duration
	ActiveInterval time.Duration
	WSLInterval    time.Duration
	HostProbe      func(ctx context.Context) (HostSample, error)
	WSLProbe       func(ctx context.Context) (string, error)
	GPUProbe       func(ctx context.Context) (GPUSample, error)
}

// Service manages lazy, subscriber-driven host and GPU telemetry without CGO.
// Zero polling occurs when no SSE client is subscribed (RF-BE-09).
type Service struct {
	state ActivityState
	opts  Options

	mu       sync.Mutex
	closed   bool
	nextID   int
	subs     map[int]chan Event
	loopStop context.CancelFunc
	loopDone chan struct{}

	hasLastHost  bool
	lastHost     Event
	hasLastGPU   bool
	lastGPU      Event
	hasLastLocks bool
	lastLocks    Event

	lastWSLMem   string
	lastWSLProbe time.Time
}

// NewService constructs a telemetry Service with PRD default cadences and native CGO-free probes.
func NewService(stateProvider ActivityState) *Service {
	return NewServiceWithOptions(stateProvider, Options{})
}

// NewServiceWithOptions constructs a telemetry Service with custom intervals and probe seams.
func NewServiceWithOptions(stateProvider ActivityState, opts Options) *Service {
	if opts.IdleInterval <= 0 {
		opts.IdleInterval = DefaultIdleInterval
	}
	if opts.ActiveInterval <= 0 {
		opts.ActiveInterval = DefaultActiveInterval
	}
	if opts.WSLInterval <= 0 {
		opts.WSLInterval = DefaultWSLInterval
	}
	if opts.HostProbe == nil {
		sampler := newHostSampler()
		opts.HostProbe = sampler.Sample
	}
	if opts.WSLProbe == nil {
		opts.WSLProbe = probeWSLMemAvailable
	}
	if opts.GPUProbe == nil {
		opts.GPUProbe = QueryNvidiaSMI
	}
	return &Service{
		state: stateProvider,
		opts:  opts,
		subs:  make(map[int]chan Event),
	}
}

// Subscribe registers a listener and lazily starts the polling loop when the first subscriber joins.
// The returned unsubscribe function removes the subscriber and stops polling once zero subscribers remain.
func (s *Service) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	id := s.nextID
	s.nextID++
	s.subs[id] = ch

	// Deliver latest cached snapshots immediately to every subscriber (including 2nd+ subscribers).
	if s.hasLastHost {
		select {
		case ch <- s.lastHost:
		default:
		}
	}
	if s.hasLastGPU {
		select {
		case ch <- s.lastGPU:
		default:
		}
	}
	if s.hasLastLocks {
		select {
		case ch <- s.lastLocks:
		default:
		}
	}

	if len(s.subs) == 1 && s.loopStop == nil {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		s.loopStop = cancel
		s.loopDone = done
		go s.pollLoop(ctx, done)
	}
	s.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			s.mu.Lock()
			if c, ok := s.subs[id]; ok {
				delete(s.subs, id)
				close(c)
			}
			var stop context.CancelFunc
			var done chan struct{}
			if len(s.subs) == 0 && s.loopStop != nil {
				stop = s.loopStop
				done = s.loopDone
				s.loopStop = nil
				s.loopDone = nil
				s.hasLastHost = false
				s.hasLastGPU = false
			}
			s.mu.Unlock()

			if stop != nil {
				stop()
				<-done
			}
		})
	}
	return ch, unsub
}

// EmitLocks caches and broadcasts a "locks.updated" event to all active telemetry subscribers
// without starting host/GPU polling when zero subscribers are connected.
func (s *Service) EmitLocks(snap any) {
	ev := Event{Type: "locks.updated", Payload: snap}
	s.mu.Lock()
	s.hasLastLocks = true
	s.lastLocks = ev
	if !s.closed {
		for _, ch := range s.subs {
			select {
			case ch <- ev:
			default:
			}
		}
	}
	s.mu.Unlock()
}

// Close shuts down the telemetry service, stops polling, and closes all subscriber channels.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	for id, ch := range s.subs {
		delete(s.subs, id)
		close(ch)
	}
	stop := s.loopStop
	done := s.loopDone
	s.loopStop = nil
	s.loopDone = nil
	s.mu.Unlock()

	if stop != nil {
		stop()
		<-done
	}
}

func (s *Service) pollLoop(ctx context.Context, done chan struct{}) {
	defer close(done)

	// Emit an initial sample immediately upon first subscriber connection.
	s.pollOnce(ctx)

	for {
		interval := s.currentInterval()
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.pollOnce(ctx)
		}
	}
}

func (s *Service) currentInterval() time.Duration {
	if s.state == nil {
		return s.opts.IdleInterval
	}
	// Under benchmark or heavyRamMu (>=1B), slow back to idle cadence (RF-BE-09, P6).
	if s.state.IsBenchmarkActive() || s.state.IsHeavyRAMHeld() {
		return s.opts.IdleInterval
	}
	if s.state.HasActiveAnyJob() {
		return s.opts.ActiveInterval
	}
	return s.opts.IdleInterval
}

func (s *Service) pollOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	benchActive := s.state != nil && s.state.IsBenchmarkActive()

	hostSample, err := s.opts.HostProbe(probeCtx)
	if err == nil {
		// WSL MemAvailable: probed during active cpu-flint jobs, throttled to >= WSLInterval (5s),
		// and suspended only during jitter-sensitive benchmark jobs (Q11, P6).
		if s.state != nil && s.state.HasActiveFlintJob() && !benchActive {
			now := time.Now()
			if s.lastWSLProbe.IsZero() || now.Sub(s.lastWSLProbe) >= s.opts.WSLInterval {
				s.lastWSLProbe = now
				if wslMem, wErr := s.opts.WSLProbe(probeCtx); wErr == nil && wslMem != "" {
					s.lastWSLMem = wslMem
				}
			}
			hostSample.WSLMemAvailBytes = s.lastWSLMem
		}
		if hostSample.WSLMemAvailBytes == "" {
			hostSample.WSLMemAvailBytes = "0"
		}
		s.broadcast(Event{Type: "telemetry.host", Payload: hostSample})
	}

	// nvidia-smi: polled during active local CUDA jobs (at IdleInterval if HeavyRAM without benchmark),
	// and suspended only during jitter-sensitive benchmark jobs (RF-BE-09, Q11, P6).
	if s.state != nil && s.state.HasActiveCUDAJob() && !benchActive {
		if gpuSample, gErr := s.opts.GPUProbe(probeCtx); gErr == nil {
			s.broadcast(Event{Type: "telemetry.gpu", Payload: gpuSample})
		}
	}
}

func (s *Service) broadcast(ev Event) {
	s.mu.Lock()
	switch ev.Type {
	case "telemetry.host":
		s.hasLastHost = true
		s.lastHost = ev
	case "telemetry.gpu":
		s.hasLastGPU = true
		s.lastGPU = ev
	case "locks.updated":
		s.hasLastLocks = true
		s.lastLocks = ev
	}
	for _, ch := range s.subs {
		select {
		case ch <- ev:
		default:
			// Drop oldest/skip if subscriber is slow so polling never blocks.
		}
	}
	s.mu.Unlock()
}

var reWSLMemAvailKB = regexp.MustCompile(`MemAvailable:\s+(\d+)\s*kB`)

func probeWSLMemAvailable(ctx context.Context) (string, error) {
	if runtime.GOOS != "windows" {
		return "", nil
	}
	var out bytes.Buffer
	_, err := proc.RunStreamed(
		ctx,
		proc.CommandSpec{
			Bin:  "wsl",
			Args: []string{"-e", "grep", "MemAvailable", "/proc/meminfo"},
		},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&out, io.LimitReader(r, 4096))
			return copyErr
		},
		nil,
	)
	if err != nil {
		return "", err
	}
	m := reWSLMemAvailKB.FindStringSubmatch(out.String())
	if len(m) != 2 {
		return "", nil
	}
	kb, parseErr := strconv.ParseUint(m[1], 10, 64)
	if parseErr != nil {
		return "", parseErr
	}
	return config.FormatUint64Decimal(kb * 1024), nil
}
