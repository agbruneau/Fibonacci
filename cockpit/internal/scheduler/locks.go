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
	onChange     func(LockSnapshot)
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

// SetOnChange registers a non-blocking callback invoked outside m.mu whenever lock occupancy changes.
func (m *LockManager) SetOnChange(fn func(LockSnapshot)) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *LockManager) notifyLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *LockManager) snapshotLocked() LockSnapshot {
	return LockSnapshot{
		BuildHeld:    m.buildHeld,
		GPUColabHeld: m.gpuColabHeld,
		HeavyRAMHeld: m.heavyRamHeld,
		GPULocalHeld: m.gpuLocalHeld,
		CPUUsed:      m.cpuUsed,
		CPUCapacity:  m.cpuCap,
	}
}

func (m *LockManager) emitChange(snap LockSnapshot) {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
}

// SetCPUCapacity dynamically updates the cpuPool capacity (>= 1).
func (m *LockManager) SetCPUCapacity(n int) {
	if n < 1 {
		n = 1
	}
	m.mu.Lock()
	changed := m.cpuCap != n
	m.cpuCap = n
	m.notifyLocked()
	snap := m.snapshotLocked()
	m.mu.Unlock()
	if changed {
		m.emitChange(snap)
	}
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
	return m.snapshotLocked()
}

// TryAcquireBuild performs a non-blocking exclusive TryLock on buildMu (RF-BE-03).
// Returns ErrLockBusy if another build or local run currently holds buildMu.
func (m *LockManager) TryAcquireBuild() error {
	m.mu.Lock()
	if m.buildHeld || m.buildReaders > 0 {
		m.mu.Unlock()
		return ErrLockBusy
	}
	m.buildHeld = true
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.emitChange(snap)
	return nil
}

// waitUntil waits until cond() returns true under m.mu or ctx is canceled.
// Returns the snapshot captured right after cond() succeeded.
func (m *LockManager) waitUntil(ctx context.Context, cond func() bool) (LockSnapshot, error) {
	for {
		m.mu.Lock()
		if cond() {
			snap := m.snapshotLocked()
			m.mu.Unlock()
			return snap, nil
		}
		ch := m.changed
		m.mu.Unlock()

		select {
		case <-ctx.Done():
			return LockSnapshot{}, ctx.Err()
		case <-ch:
		}
	}
}

// releaseLocked releases the locks represented by held and optionally decrements buildReaders once.
// Caller must hold m.mu.
func (m *LockManager) releaseLocked(held LockSet, heldBuildReader bool) (bool, LockSnapshot) {
	changed := false
	if held.Build && m.buildHeld {
		m.buildHeld = false
		changed = true
	} else if heldBuildReader && m.buildReaders > 0 {
		m.buildReaders--
		changed = true
	}
	if held.GPUColab && m.gpuColabHeld {
		m.gpuColabHeld = false
		changed = true
	}
	if held.HeavyRAM && m.heavyRamHeld {
		m.heavyRamHeld = false
		changed = true
	}
	if held.GPULocal && m.gpuLocalHeld {
		m.gpuLocalHeld = false
		changed = true
	}
	if held.CPUSlots && m.cpuUsed > 0 {
		m.cpuUsed--
		changed = true
	}
	if changed {
		m.notifyLocked()
	}
	return changed, m.snapshotLocked()
}

// Acquire acquires all locks requested in set in strict canonical order.
// On context cancellation, any partially acquired locks (and at most one buildReader) are rolled back cleanly.
func (m *LockManager) Acquire(ctx context.Context, set LockSet) error {
	var held LockSet
	heldBuildReader := false

	rollback := func() {
		m.mu.Lock()
		changed, snap := m.releaseLocked(held, heldBuildReader)
		m.mu.Unlock()
		if changed {
			m.emitChange(snap)
		}
	}

	// 1. buildMu (exclusive for builds, shared reader for local execution).
	if set.Build {
		snap, err := m.waitUntil(ctx, func() bool {
			if m.buildHeld || m.buildReaders > 0 {
				return false
			}
			m.buildHeld = true
			return true
		})
		if err != nil {
			rollback()
			return err
		}
		held.Build = true
		m.emitChange(snap)
	} else if needsBuildReader(set) {
		if _, err := m.waitUntil(ctx, func() bool {
			if m.buildHeld {
				return false
			}
			m.buildReaders++
			return true
		}); err != nil {
			rollback()
			return err
		}
		heldBuildReader = true
	}

	// 2. gpuColabMu (decoupled from local heavyRamMu/gpuLocalMu/cpuPool).
	if set.GPUColab {
		snap, err := m.waitUntil(ctx, func() bool {
			if m.gpuColabHeld {
				return false
			}
			m.gpuColabHeld = true
			return true
		})
		if err != nil {
			rollback()
			return err
		}
		held.GPUColab = true
		m.emitChange(snap)
	}

	// 3. heavyRamMu
	if set.HeavyRAM {
		snap, err := m.waitUntil(ctx, func() bool {
			if m.heavyRamHeld {
				return false
			}
			m.heavyRamHeld = true
			return true
		})
		if err != nil {
			rollback()
			return err
		}
		held.HeavyRAM = true
		m.emitChange(snap)
	}

	// 4. gpuLocalMu
	if set.GPULocal {
		snap, err := m.waitUntil(ctx, func() bool {
			if m.gpuLocalHeld {
				return false
			}
			m.gpuLocalHeld = true
			return true
		})
		if err != nil {
			rollback()
			return err
		}
		held.GPULocal = true
		m.emitChange(snap)
	}

	// 5. cpuPool
	if set.CPUSlots {
		snap, err := m.waitUntil(ctx, func() bool {
			if m.cpuUsed >= m.cpuCap {
				return false
			}
			m.cpuUsed++
			return true
		})
		if err != nil {
			rollback()
			return err
		}
		held.CPUSlots = true
		m.emitChange(snap)
	}

	return nil
}

// Release frees all locks represented by set and wakes waiting callers.
func (m *LockManager) Release(set LockSet) {
	m.mu.Lock()
	changed, snap := m.releaseLocked(set, !set.Build && needsBuildReader(set))
	m.mu.Unlock()
	if changed {
		m.emitChange(snap)
	}
}

func needsBuildReader(set LockSet) bool {
	return set.HeavyRAM || set.GPULocal || set.CPUSlots
}
