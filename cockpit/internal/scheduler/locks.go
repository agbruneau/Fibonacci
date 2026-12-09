package scheduler

import (
	"context"
	"errors"
	"sync"
)

// Sentinel errors returned by the scheduler.
var (
	ErrLockBusy           = errors.New("scheduler: build lock is busy")
	ErrShuttingDown       = errors.New("scheduler: server is shutting down")
	ErrJobNotFound        = errors.New("scheduler: job not found")
	ErrJobAlreadyTerminal = errors.New("scheduler: job is already in a terminal state")
)

// LockSet specifies which of the 5 canonical scheduler locks a job requires (§4.6A).
type LockSet struct {
	Build    bool
	GPUColab bool
	HeavyRAM bool
	GPULocal bool
	CPUSlots bool
}

// LockSnapshot reports the current occupancy of all 5 canonical locks.
type LockSnapshot struct {
	BuildHeld    bool `json:"build_held"`
	GPUColabHeld bool `json:"gpu_colab_held"`
	HeavyRAMHeld bool `json:"heavy_ram_held"`
	GPULocalHeld bool `json:"gpu_local_held"`
	CPUUsed      int  `json:"cpu_used"`
	CPUCapacity  int  `json:"cpu_capacity"`
}

// HeldNames returns the canonical names of locks requested by set.
func (set LockSet) HeldNames() []string {
	var out []string
	if set.Build {
		out = append(out, "buildMu")
	}
	if set.GPUColab {
		out = append(out, "gpuColabMu")
	}
	if set.HeavyRAM {
		out = append(out, "heavyRamMu")
	}
	if set.GPULocal {
		out = append(out, "gpuLocalMu")
	}
	if set.CPUSlots {
		out = append(out, "cpuPool")
	}
	return out
}

// LockManager enforces the strict total acquisition order:
// buildMu -> gpuColabMu -> heavyRamMu -> gpuLocalMu -> cpuPool.
// Build locks are exclusive against other builds and local runs; gpuColabMu is decoupled from local locks.
type LockManager struct {
	mu           sync.Mutex
	changed      chan struct{}
	buildHeld    bool
	buildReaders int
	gpuColabHeld bool
	heavyRamHeld bool
	gpuLocalHeld bool
	cpuUsed      int
	cpuCap       int
}

// NewLockManager constructs a LockManager with the given cpuPool capacity (minimum 1).
func NewLockManager(cpuCap int) *LockManager {
	if cpuCap < 1 {
		cpuCap = 1
	}
	return &LockManager{
		changed: make(chan struct{}),
		cpuCap:  cpuCap,
	}
}

func (m *LockManager) notifyLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// SetCPUCapacity dynamically updates the cpuPool capacity (>= 1).
func (m *LockManager) SetCPUCapacity(n int) {
	if n < 1 {
		n = 1
	}
	m.mu.Lock()
	m.cpuCap = n
	m.notifyLocked()
	m.mu.Unlock()
}

// CPUCapacity returns the current cpuPool capacity.
func (m *LockManager) CPUCapacity() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cpuCap
}

// Snapshot returns an atomic view of lock occupancy.
func (m *LockManager) Snapshot() LockSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return LockSnapshot{
		BuildHeld:    m.buildHeld,
		GPUColabHeld: m.gpuColabHeld,
		HeavyRAMHeld: m.heavyRamHeld,
		GPULocalHeld: m.gpuLocalHeld,
		CPUUsed:      m.cpuUsed,
		CPUCapacity:  m.cpuCap,
	}
}

// TryAcquireBuild performs a non-blocking exclusive TryLock on buildMu (RF-BE-03).
// Returns ErrLockBusy if another build or local run currently holds buildMu.
func (m *LockManager) TryAcquireBuild() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.buildHeld || m.buildReaders > 0 {
		return ErrLockBusy
	}
	m.buildHeld = true
	return nil
}

// waitUntil waits until cond() returns true under m.mu or ctx is canceled.
func (m *LockManager) waitUntil(ctx context.Context, cond func() bool) error {
	for {
		m.mu.Lock()
		if cond() {
			m.mu.Unlock()
			return nil
		}
		ch := m.changed
		m.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

// Acquire acquires all locks requested in set in strict canonical order.
// On context cancellation, any partially acquired locks are rolled back cleanly.
func (m *LockManager) Acquire(ctx context.Context, set LockSet) error {
	var held LockSet
	rollback := func() {
		m.Release(held)
	}

	// 1. buildMu (exclusive for builds, shared reader for local execution).
	if set.Build {
		if err := m.waitUntil(ctx, func() bool {
			if m.buildHeld || m.buildReaders > 0 {
				return false
			}
			m.buildHeld = true
			return true
		}); err != nil {
			rollback()
			return err
		}
		held.Build = true
	} else if needsBuildReader(set) {
		if err := m.waitUntil(ctx, func() bool {
			if m.buildHeld {
				return false
			}
			m.buildReaders++
			return true
		}); err != nil {
			rollback()
			return err
		}
	}

	needReader := !set.Build && needsBuildReader(set)
	releaseReaderOnErr := func() {
		if needReader {
			m.mu.Lock()
			if m.buildReaders > 0 {
				m.buildReaders--
			}
			m.notifyLocked()
			m.mu.Unlock()
		}
	}

	// 2. gpuColabMu (decoupled from local heavyRamMu/gpuLocalMu/cpuPool).
	if set.GPUColab {
		if err := m.waitUntil(ctx, func() bool {
			if m.gpuColabHeld {
				return false
			}
			m.gpuColabHeld = true
			return true
		}); err != nil {
			rollback()
			releaseReaderOnErr()
			return err
		}
		held.GPUColab = true
	}

	// 3. heavyRamMu
	if set.HeavyRAM {
		if err := m.waitUntil(ctx, func() bool {
			if m.heavyRamHeld {
				return false
			}
			m.heavyRamHeld = true
			return true
		}); err != nil {
			rollback()
			releaseReaderOnErr()
			return err
		}
		held.HeavyRAM = true
	}

	// 4. gpuLocalMu
	if set.GPULocal {
		if err := m.waitUntil(ctx, func() bool {
			if m.gpuLocalHeld {
				return false
			}
			m.gpuLocalHeld = true
			return true
		}); err != nil {
			rollback()
			releaseReaderOnErr()
			return err
		}
		held.GPULocal = true
	}

	// 5. cpuPool
	if set.CPUSlots {
		if err := m.waitUntil(ctx, func() bool {
			if m.cpuUsed >= m.cpuCap {
				return false
			}
			m.cpuUsed++
			return true
		}); err != nil {
			rollback()
			releaseReaderOnErr()
			return err
		}
		held.CPUSlots = true
	}

	return nil
}

// Release frees all locks represented by set and wakes waiting callers.
func (m *LockManager) Release(set LockSet) {
	m.mu.Lock()
	changed := false
	if set.Build && m.buildHeld {
		m.buildHeld = false
		changed = true
	} else if !set.Build && needsBuildReader(set) && m.buildReaders > 0 {
		m.buildReaders--
		changed = true
	}
	if set.GPUColab && m.gpuColabHeld {
		m.gpuColabHeld = false
		changed = true
	}
	if set.HeavyRAM && m.heavyRamHeld {
		m.heavyRamHeld = false
		changed = true
	}
	if set.GPULocal && m.gpuLocalHeld {
		m.gpuLocalHeld = false
		changed = true
	}
	if set.CPUSlots && m.cpuUsed > 0 {
		m.cpuUsed--
		changed = true
	}
	if changed {
		m.notifyLocked()
	}
	m.mu.Unlock()
}

func needsBuildReader(set LockSet) bool {
	return set.HeavyRAM || set.GPULocal || set.CPUSlots
}
