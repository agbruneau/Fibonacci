package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/cockpit/internal/telemetry"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// SSEHub defaults (DashboardPRD.md §7.3, Q20).
const (
	DefaultSSERingSize       = 4096
	DefaultSSERetention      = 10 * time.Minute
	DefaultHeartbeatInterval = 15 * time.Second
)

type sseEvent struct {
	seq       uint64
	eventType string
	data      []byte
}

type jobStream struct {
	ring        []sseEvent
	head        int
	count       int
	nextSeq     uint64
	terminal    bool
	completedAt time.Time
	subs        map[int]chan sseEvent
	nextSubID   int
}

func newJobStream(ringSize int) *jobStream {
	return &jobStream{
		ring:    make([]sseEvent, ringSize),
		nextSeq: 1,
		subs:    make(map[int]chan sseEvent),
	}
}

func (js *jobStream) minSeq() uint64 {
	if js.count == 0 {
		return 0
	}
	oldestIdx := (js.head - js.count + len(js.ring)) % len(js.ring)
	return js.ring[oldestIdx].seq
}

func (js *jobStream) maxSeq() uint64 {
	if js.count == 0 {
		return 0
	}
	lastIdx := (js.head - 1 + len(js.ring)) % len(js.ring)
	return js.ring[lastIdx].seq
}

func (js *jobStream) appendEvent(ev sseEvent) {
	js.ring[js.head] = ev
	js.head = (js.head + 1) % len(js.ring)
	if js.count < len(js.ring) {
		js.count++
	}
}

func (js *jobStream) replayAfter(lastSeq uint64) (events []sseEvent, evicted bool) {
	if js.count == 0 {
		return nil, lastSeq > 0
	}
	oldest := js.minSeq()
	if lastSeq > 0 && lastSeq+1 < oldest {
		return nil, true
	}
	if lastSeq > js.maxSeq() {
		return nil, true
	}
	startIdx := (js.head - js.count + len(js.ring)) % len(js.ring)
	for i := 0; i < js.count; i++ {
		ev := js.ring[(startIdx+i)%len(js.ring)]
		if ev.seq > lastSeq {
			events = append(events, ev)
		}
	}
	return events, false
}

// SSEHub manages per-job 4,096-event ring buffers (10-minute post-completion retention),
// Last-Event-ID replay, job.snapshot catch-up, and 15-second heartbeats (ADR-C02, AC-09).
type SSEHub struct {
	ringSize          int
	retention         time.Duration
	heartbeatInterval time.Duration
	now               func() time.Time

	mu        sync.Mutex
	streams   map[string]*jobStream
	telSeq    atomic.Uint64
	stopCh    chan struct{}
	closeOnce sync.Once
}

// NewSSEHub constructs an SSEHub with PRD defaults unless overridden.
func NewSSEHub(ringSize int, retention, heartbeat time.Duration) *SSEHub {
	if ringSize <= 0 {
		ringSize = DefaultSSERingSize
	}
	if retention <= 0 {
		retention = DefaultSSERetention
	}
	if heartbeat <= 0 {
		heartbeat = DefaultHeartbeatInterval
	}
	return &SSEHub{
		ringSize:          ringSize,
		retention:         retention,
		heartbeatInterval: heartbeat,
		now:               time.Now,
		streams:           make(map[string]*jobStream),
		stopCh:            make(chan struct{}),
	}
}

// Close unblocks all active SSE stream loops immediately for deterministic graceful shutdown.
func (h *SSEHub) Close() {
	if h == nil {
		return
	}
	h.closeOnce.Do(func() {
		close(h.stopCh)
	})
}

// PersistingEventSink wraps SSEHub to forward live events immediately while persisting
// redacted target.log entries to store.Store so GET /api/v1/jobs/{id} returns bounded logs.
type PersistingEventSink struct {
	hub   *SSEHub
	store store.Store
}

// NewPersistingEventSink constructs a PersistingEventSink implementing scheduler.EventSink.
func NewPersistingEventSink(hub *SSEHub, st store.Store) *PersistingEventSink {
	return &PersistingEventSink{
		hub:   hub,
		store: st,
	}
}

// Publish broadcasts immediately to SSEHub and persists redacted target.log entries to store.
func (s *PersistingEventSink) Publish(jobID, eventType string, payload any) {
	if s.hub != nil {
		s.hub.Publish(jobID, eventType, payload)
	}
	if s.store == nil || jobID == "" || eventType != "target.log" {
		return
	}
	entry, ok := extractLogEntry(payload)
	if !ok {
		return
	}
	entry.Line = proc.RedactSecrets(entry.Line)
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if entry.Stream == "" {
		entry.Stream = "stdout"
	}
	if entry.Level == "" {
		entry.Level = "info"
	}
	_ = s.store.AppendJobLog(jobID, entry)
}

func extractLogEntry(payload any) (store.LogEntry, bool) {
	switch p := payload.(type) {
	case store.LogEntry:
		return p, true
	case *store.LogEntry:
		if p == nil {
			return store.LogEntry{}, false
		}
		return *p, true
	case map[string]any:
		var entry store.LogEntry
		if v, ok := p["target_id"]; ok && v != nil {
			entry.TargetID = runner.TargetID(fmt.Sprint(v))
		}
		if v, ok := p["stream"]; ok && v != nil {
			entry.Stream = fmt.Sprint(v)
		}
		if v, ok := p["line"]; ok && v != nil {
			entry.Line = fmt.Sprint(v)
		}
		if v, ok := p["level"]; ok && v != nil {
			entry.Level = fmt.Sprint(v)
		}
		if v, ok := p["timestamp"]; ok && v != nil {
			entry.Timestamp = fmt.Sprint(v)
		}
		return entry, true
	default:
		raw, err := json.Marshal(payload)
		if err != nil {
			return store.LogEntry{}, false
		}
		var entry store.LogEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return store.LogEntry{}, false
		}
		return entry, true
	}
}

// Publish records an event into the job's 4,096-event ring buffer and broadcasts it to subscribers.
func (h *SSEHub) Publish(jobID, eventType string, payload any) {
	if jobID == "" || eventType == "" {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}

	now := h.now()
	h.mu.Lock()
	h.pruneExpiredLocked(now)
	js, ok := h.streams[jobID]
	if !ok {
		js = newJobStream(h.ringSize)
		h.streams[jobID] = js
	}
	ev := sseEvent{
		seq:       js.nextSeq,
		eventType: eventType,
		data:      raw,
	}
	js.nextSeq++
	js.appendEvent(ev)
	if eventType == "job.completed" {
		js.terminal = true
		js.completedAt = now
	}
	for _, ch := range js.subs {
		select {
		case ch <- ev:
		default:
			// Slow consumer; will recover via Last-Event-ID / job.snapshot on reconnect.
		}
	}
	h.mu.Unlock()
}

func (h *SSEHub) pruneExpiredLocked(now time.Time) {
	for id, js := range h.streams {
		if js.terminal && len(js.subs) == 0 && now.Sub(js.completedAt) > h.retention {
			delete(h.streams, id)
		}
	}
}

// StreamJob streams SSE events for jobID with Last-Event-ID replay, job.snapshot fallback,
// and periodic ": ping\n\n" heartbeats.
func (h *SSEHub) StreamJob(
	w http.ResponseWriter,
	r *http.Request,
	jobID string,
	snapshotFn func() (config.JobRecord, bool),
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "streaming SSE non supporté")
		return
	}

	snap, exists := snapshotFn()
	if !exists {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("job %q introuvable", jobID))
		return
	}

	var lastID uint64
	hasLastID := false
	if rawLast := strings.TrimSpace(r.Header.Get("Last-Event-ID")); rawLast != "" {
		if parsed, err := strconv.ParseUint(rawLast, 10, 64); err == nil {
			lastID = parsed
			hasLastID = true
		}
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	select {
	case <-h.stopCh:
		return
	default:
	}

	h.mu.Lock()
	js, hasStream := h.streams[jobID]
	if !hasStream && !config.IsTerminalJobState(snap.State) {
		js = newJobStream(h.ringSize)
		h.streams[jobID] = js
		hasStream = true
	}

	// If job is already terminal and either no live stream remains or client has no replayable events,
	// emit an immediate job.snapshot + synthetic job.completed and close cleanly (PRD §7.3, AC-09).
	if config.IsTerminalJobState(snap.State) {
		var replay []sseEvent
		var evicted bool
		var snapSeq uint64 = 1
		if hasStream {
			snapSeq = js.nextSeq
			if hasLastID {
				replay, evicted = js.replayAfter(lastID)
			}
		}
		h.mu.Unlock()

		if hasLastID && !evicted && len(replay) > 0 {
			sawCompleted := false
			for _, ev := range replay {
				if err := writeSSEFrame(w, ev.seq, ev.eventType, ev.data); err != nil {
					return
				}
				if ev.eventType == "job.completed" {
					sawCompleted = true
				}
			}
			if !sawCompleted {
				_ = writeSyntheticCompleted(w, snapSeq, snap)
			}
			flusher.Flush()
			return
		}

		// Emit job.snapshot + synthetic job.completed immediately for already-terminal jobs or evicted Last-Event-ID.
		if rawSnap, err := json.Marshal(snap); err == nil {
			if err := writeSSEFrame(w, snapSeq, "job.snapshot", rawSnap); err == nil {
				_ = writeSyntheticCompleted(w, snapSeq+1, snap)
			}
			flusher.Flush()
		}
		return
	}

	// Active job: register live subscriber BEFORE releasing lock so zero events are missed.
	subCh := make(chan sseEvent, 128)
	subID := js.nextSubID
	js.nextSubID++
	js.subs[subID] = subCh

	var replay []sseEvent
	var evicted bool
	snapSeq := js.maxSeq()
	wasTerminal := js.terminal
	if hasLastID {
		replay, evicted = js.replayAfter(lastID)
	} else {
		replay, _ = js.replayAfter(0)
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if cur, ok := h.streams[jobID]; ok {
			delete(cur.subs, subID)
		}
		h.mu.Unlock()
	}()

	var lastSent uint64
	if evicted {
		latestSnap, found := snapshotFn()
		if found {
			if rawSnap, err := json.Marshal(latestSnap); err == nil {
				if err := writeSSEFrame(w, snapSeq, "job.snapshot", rawSnap); err != nil {
					return
				}
				lastSent = snapSeq
				if config.IsTerminalJobState(latestSnap.State) {
					_ = writeSyntheticCompleted(w, snapSeq+1, latestSnap)
					flusher.Flush()
					return
				}
				flusher.Flush()
			}
		}
	} else {
		for _, ev := range replay {
			if err := writeSSEFrame(w, ev.seq, ev.eventType, ev.data); err != nil {
				return
			}
			lastSent = ev.seq
			if ev.eventType == "job.completed" {
				flusher.Flush()
				return
			}
		}
		if wasTerminal {
			if latestSnap, found := snapshotFn(); found && config.IsTerminalJobState(latestSnap.State) {
				_ = writeSyntheticCompleted(w, snapSeq+1, latestSnap)
				flusher.Flush()
				return
			}
		}
		flusher.Flush()
	}

	ticker := time.NewTicker(h.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.stopCh:
			return
		case <-ticker.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev := <-subCh:
			if ev.seq <= lastSent {
				continue
			}
			if err := writeSSEFrame(w, ev.seq, ev.eventType, ev.data); err != nil {
				return
			}
			flusher.Flush()
			lastSent = ev.seq
			if ev.eventType == "job.completed" {
				return
			}
		}
	}
}

// StreamTelemetry streams host/GPU telemetry SSE events, subscribing lazily to tel ONLY while connected.
func (h *SSEHub) StreamTelemetry(w http.ResponseWriter, r *http.Request, tel *telemetry.Service) {
	h.StreamTelemetryWithColab(w, r, tel, nil)
}

// StreamTelemetryWithColab multiplexes host/GPU telemetry and opt-in Colab session/balance
// SSE events ("colab.sessions") on GET /api/v1/telemetry/stream with zero polling when idle.
func (h *SSEHub) StreamTelemetryWithColab(
	w http.ResponseWriter,
	r *http.Request,
	tel *telemetry.Service,
	colabHub *colabTelemetryHub,
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "streaming SSE non supporté")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	select {
	case <-h.stopCh:
		return
	default:
	}

	var telCh <-chan telemetry.Event
	if tel != nil {
		var unsubTel func()
		telCh, unsubTel = tel.Subscribe()
		defer unsubTel()
	}

	var colabCh <-chan ColabSessionsEvent
	if colabHub != nil {
		var unsubColab func()
		colabCh, unsubColab = colabHub.Subscribe()
		defer unsubColab()
	}

	ticker := time.NewTicker(h.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.stopCh:
			return
		case <-ticker.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-telCh:
			if !open {
				telCh = nil
				if colabCh == nil {
					return
				}
				continue
			}
			raw, err := json.Marshal(ev.Payload)
			if err != nil {
				continue
			}
			seq := h.telSeq.Add(1)
			if err := writeSSEFrame(w, seq, ev.Type, raw); err != nil {
				return
			}
			flusher.Flush()
		case colabEv, open := <-colabCh:
			if !open {
				colabCh = nil
				if telCh == nil {
					return
				}
				continue
			}
			raw, err := json.Marshal(colabEv)
			if err != nil {
				continue
			}
			seq := h.telSeq.Add(1)
			if err := writeSSEFrame(w, seq, "colab.sessions", raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSyntheticCompleted(w http.ResponseWriter, seq uint64, snap config.JobRecord) error {
	raw, err := json.Marshal(map[string]any{
		"job_id":         snap.ID,
		"state":          snap.State,
		"finished_at":    snap.FinishedAt,
		"total_cu_delta": snap.TotalCUDelta,
	})
	if err != nil {
		return err
	}
	return writeSSEFrame(w, seq, "job.completed", raw)
}

func writeSSEFrame(w http.ResponseWriter, seq uint64, eventType string, data []byte) error {
	_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", seq, eventType, data)
	return err
}
