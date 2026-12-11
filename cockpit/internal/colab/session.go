package colab

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// Colab proxy token expiry and polling cadence bounds (DashboardPRD.md FR-GPU-03, K13, Q12).
const (
	// ProxyExpiryWarningSec triggers a visual alert at 50 minutes (SSH proxy token expires at ~60 min).
	ProxyExpiryWarningSec int64 = 50 * 60

	// ProxyHardExpirySec is the approximate Google Colab SSH proxy token lifetime (~60 min).
	ProxyHardExpirySec int64 = 60 * 60

	// MinStatusPollInterval enforces a minimum 60-second cadence between colab status polls (Q12).
	MinStatusPollInterval = 60 * time.Second
)

// ColabSession describes an active or orphan [?] Google Colab runtime session with tracked age.
type ColabSession struct {
	Name         string `json:"name"`
	Accelerator  string `json:"accelerator"`
	Orphan       bool   `json:"orphan"`
	AgeSec       int64  `json:"age_sec"`
	ProxyWarning bool   `json:"proxy_warning,omitempty"`
}

type trackedSession struct {
	name        string
	accelerator string
	orphan      bool
	keep        bool
	firstSeen   time.Time
}

// SessionMonitor tracks active and --keep Colab sessions, detects orphans [?],
// raises proxy expiry warnings at >= 50 min (3000 s), and enforces the >= 60 s poll cadence.
type SessionMonitor struct {
	mu       sync.Mutex
	now      func() time.Time
	sessions map[string]trackedSession
}

// SessionTracker is an alias for SessionMonitor.
type SessionTracker = SessionMonitor

// NewSessionMonitor returns a SessionMonitor using wall clock time.Now.
func NewSessionMonitor() *SessionMonitor {
	return NewSessionMonitorWithClock(time.Now)
}

// NewSessionMonitorWithClock returns a SessionMonitor with an injectable clock for deterministic tests.
func NewSessionMonitorWithClock(now func() time.Time) *SessionMonitor {
	if now == nil {
		now = time.Now
	}
	return &SessionMonitor{
		now:      now,
		sessions: make(map[string]trackedSession),
	}
}

// TrackKeep records the start timestamp of a --keep Colab session if not already tracked.
func (m *SessionMonitor) TrackKeep(name, accelerator string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.sessions[name]; ok {
		existing.keep = true
		if accelerator != "" {
			existing.accelerator = accelerator
		}
		m.sessions[name] = existing
		return
	}
	m.sessions[name] = trackedSession{
		name:        name,
		accelerator: accelerator,
		keep:        true,
		firstSeen:   m.now().UTC(),
	}
}

// Untrack removes a single session from tracking.
func (m *SessionMonitor) Untrack(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, name)
}

// Clear removes all tracked sessions (e.g. after a successful colab stop-all).
func (m *SessionMonitor) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.sessions)
}

// SyncFromStatus reconciles raw sessions from `fibgpu colab status --json` against local tracking,
// computing AgeSec and ProxyWarning (>= 3000 s) for every active session.
func (m *SessionMonitor) SyncFromStatus(raw []ColabSession) []ColabSession {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now().UTC()
	present := make(map[string]struct{}, len(raw))
	out := make([]ColabSession, 0, len(raw))

	for _, s := range raw {
		present[s.Name] = struct{}{}
		ts, ok := m.sessions[s.Name]
		if !ok {
			firstSeen := now
			if s.AgeSec > 0 {
				firstSeen = now.Add(-time.Duration(s.AgeSec) * time.Second)
			}
			ts = trackedSession{
				name:        s.Name,
				accelerator: s.Accelerator,
				orphan:      s.Orphan,
				firstSeen:   firstSeen,
			}
		} else {
			if s.Accelerator != "" {
				ts.accelerator = s.Accelerator
			}
			ts.orphan = s.Orphan
			localAge := int64(now.Sub(ts.firstSeen).Seconds())
			if s.AgeSec > localAge {
				ts.firstSeen = now.Add(-time.Duration(s.AgeSec) * time.Second)
			}
		}
		m.sessions[s.Name] = ts

		ageSec := int64(now.Sub(ts.firstSeen).Seconds())
		if ageSec < 0 {
			ageSec = 0
		}
		if s.AgeSec > ageSec {
			ageSec = s.AgeSec
		}

		out = append(out, ColabSession{
			Name:         ts.name,
			Accelerator:  ts.accelerator,
			Orphan:       ts.orphan,
			AgeSec:       ageSec,
			ProxyWarning: ageSec >= ProxyExpiryWarningSec,
		})
	}

	// Prune sessions that are no longer reported by Colab status.
	for name := range m.sessions {
		if _, ok := present[name]; !ok {
			delete(m.sessions, name)
		}
	}

	return out
}

// CheckProxyWarnings returns all currently tracked sessions whose age is >= 50 minutes (3000 s).
func (m *SessionMonitor) CheckProxyWarnings() []ColabSession {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now().UTC()
	var warnings []ColabSession
	for _, ts := range m.sessions {
		ageSec := int64(now.Sub(ts.firstSeen).Seconds())
		if ageSec < 0 {
			ageSec = 0
		}
		if ageSec >= ProxyExpiryWarningSec {
			warnings = append(warnings, ColabSession{
				Name:         ts.name,
				Accelerator:  ts.accelerator,
				Orphan:       ts.orphan,
				AgeSec:       ageSec,
				ProxyWarning: true,
			})
		}
	}
	slices.SortFunc(warnings, func(a, b ColabSession) int {
		return strings.Compare(a.Name, b.Name)
	})
	return warnings
}

// ActiveSessions returns a deterministic snapshot of all currently tracked sessions with live AgeSec and ProxyWarning.
func (m *SessionMonitor) ActiveSessions() []ColabSession {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now().UTC()
	out := make([]ColabSession, 0, len(m.sessions))
	for _, ts := range m.sessions {
		ageSec := int64(now.Sub(ts.firstSeen).Seconds())
		if ageSec < 0 {
			ageSec = 0
		}
		out = append(out, ColabSession{
			Name:         ts.name,
			Accelerator:  ts.accelerator,
			Orphan:       ts.orphan,
			AgeSec:       ageSec,
			ProxyWarning: ageSec >= ProxyExpiryWarningSec,
		})
	}
	slices.SortFunc(out, func(a, b ColabSession) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// ShouldPoll reports whether at least MinStatusPollInterval (60 s) has elapsed since lastPoll.
func (m *SessionMonitor) ShouldPoll(lastPoll time.Time) bool {
	return m.ShouldPollInterval(lastPoll, MinStatusPollInterval)
}

// ShouldPollInterval reports whether at least interval (defaulting to MinStatusPollInterval) has elapsed since lastPoll.
func (m *SessionMonitor) ShouldPollInterval(lastPoll time.Time, interval time.Duration) bool {
	if lastPoll.IsZero() {
		return true
	}
	if interval <= 0 {
		interval = MinStatusPollInterval
	}
	return m.now().Sub(lastPoll) >= interval
}
