package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

const (
	defaultSSEHeartbeat     = 15 * time.Second
	defaultProgressThrottle = 200 * time.Millisecond
	sseHistoryLimit         = 256
	sseSubBuffer            = 64
	sseProgressKeyCap       = 512
)

type sseEvent struct {
	ID    uint64
	Event string
	Data  []byte
}

type progressThrottleState struct {
	lastSent  time.Time
	lastPhase string
}

// SSEHub fans out job, progress, log, and Colab status updates to fetch()-streaming
// SSE clients with Last-Event-ID replay, >= 200 ms per-target progress throttling,
// immediate shutdown closing, and periodic heartbeats.
type SSEHub struct {
	mu                sync.Mutex
	nextID            uint64
	history           []sseEvent
	subs              map[uint64]chan sseEvent
	nextSubID         uint64
	closed            bool
	cachedColab       *domain.ColabStatusDTO
	heartbeatInterval time.Duration
	progressThrottle  time.Duration
	lastProgress      map[string]progressThrottleState
	nowFn             func() time.Time
}

// NewSSEHub constructs an SSEHub with the default 15-second heartbeat and 200 ms progress throttle.
func NewSSEHub() *SSEHub {
	return &SSEHub{
		history:           make([]sseEvent, 0, sseHistoryLimit),
		subs:              make(map[uint64]chan sseEvent),
		heartbeatInterval: defaultSSEHeartbeat,
		progressThrottle:  defaultProgressThrottle,
		lastProgress:      make(map[string]progressThrottleState),
		nowFn:             time.Now,
	}
}

// SetHeartbeatInterval overrides the heartbeat cadence (useful in unit tests).
func (h *SSEHub) SetHeartbeatInterval(d time.Duration) {
	if d <= 0 {
		return
	}
	h.mu.Lock()
	h.heartbeatInterval = d
	h.mu.Unlock()
}

// SetProgressThrottle overrides the per-target progress throttling window (useful in tests).
func (h *SSEHub) SetProgressThrottle(d time.Duration) {
	if d < 0 {
		return
	}
	h.mu.Lock()
	h.progressThrottle = d
	h.mu.Unlock()
}

// SetClock overrides the wall clock used for progress throttling (useful in tests).
func (h *SSEHub) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	h.nowFn = fn
	h.mu.Unlock()
}

// Close terminates all active SSE subscriber streams immediately (< 50 ms) so
// http.Server.Shutdown does not block waiting for heartbeats during CTRL_CLOSE_EVENT.
func (h *SSEHub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	for subID, ch := range h.subs {
		delete(h.subs, subID)
		close(ch)
	}
	h.mu.Unlock()
}

// PublishJob emits a "job.updated" event.
func (h *SSEHub) PublishJob(job domain.JobDTO) {
	h.publish("job.updated", job)
}

// PublishProgress emits a "target.progress" event throttled to >= 200 ms (<= 5 Hz)
// per (job_id, target_id), while immediately forwarding phase transitions and
// terminal events (step >= total).
func (h *SSEHub) PublishProgress(p domain.TargetProgressDTO) {
	if !h.allowProgressPublish(p) {
		return
	}
	h.publish("target.progress", p)
}

func (h *SSEHub) allowProgressPublish(p domain.TargetProgressDTO) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	now := h.nowFn()
	key := p.JobID + "|" + p.TargetID
	isTerminal := p.Total > 0 && p.Step >= p.Total
	prev, exists := h.lastProgress[key]
	if exists && !isTerminal && prev.lastPhase == p.Phase && h.progressThrottle > 0 && now.Sub(prev.lastSent) < h.progressThrottle {
		return false
	}
	if len(h.lastProgress) >= sseProgressKeyCap && !exists {
		clear(h.lastProgress)
	}
	h.lastProgress[key] = progressThrottleState{
		lastSent:  now,
		lastPhase: p.Phase,
	}
	return true
}

// PublishLog emits a "target.log" event.
func (h *SSEHub) PublishLog(l domain.TargetLogDTO) {
	h.publish("target.log", l)
}

// PublishColabStatus caches and emits a "colab.status" event.
func (h *SSEHub) PublishColabStatus(st domain.ColabStatusDTO) {
	h.mu.Lock()
	cp := st
	h.cachedColab = &cp
	h.mu.Unlock()
	h.publish("colab.status", st)
}

func (h *SSEHub) publish(eventName string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.nextID++
	ev := sseEvent{
		ID:    h.nextID,
		Event: eventName,
		Data:  data,
	}
	if len(h.history) >= sseHistoryLimit {
		copy(h.history, h.history[1:])
		h.history[len(h.history)-1] = ev
	} else {
		h.history = append(h.history, ev)
	}
	for _, ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Drop for slow consumers rather than blocking engine goroutines.
		}
	}
	h.mu.Unlock()
}

func (h *SSEHub) subscribe(lastEventID uint64) (subID uint64, ch chan sseEvent, replay []sseEvent, headID uint64, colab *domain.ColabStatusDTO) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextSubID++
	subID = h.nextSubID
	ch = make(chan sseEvent, sseSubBuffer)
	headID = h.nextID
	if h.cachedColab != nil {
		cp := *h.cachedColab
		colab = &cp
	}
	if lastEventID > 0 {
		for _, ev := range h.history {
			if ev.ID > lastEventID {
				replay = append(replay, ev)
			}
		}
	}
	if h.closed {
		close(ch)
		return subID, ch, replay, headID, colab
	}
	h.subs[subID] = ch
	return subID, ch, replay, headID, colab
}

func (h *SSEHub) unsubscribe(subID uint64) {
	h.mu.Lock()
	if ch, ok := h.subs[subID]; ok {
		delete(h.subs, subID)
		close(ch)
	}
	h.mu.Unlock()
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// Disable server WriteTimeout for long-lived SSE stream (D2).
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	lastID := parseLastEventID(r.Header.Get("Last-Event-ID"))
	subID, ch, replay, headID, cachedColab := s.cfg.SSE.subscribe(lastID)
	defer s.cfg.SSE.unsubscribe(subID)

	if !s.writeInitialSSE(w, rc, headID, cachedColab, replay) {
		return
	}

	s.cfg.SSE.mu.Lock()
	hb := s.cfg.SSE.heartbeatInterval
	s.cfg.SSE.mu.Unlock()
	streamSSELoop(r, w, rc, ch, hb)
}

func parseLastEventID(raw string) uint64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	v, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (s *Server) writeInitialSSE(w http.ResponseWriter, rc *http.ResponseController, headID uint64, cachedColab *domain.ColabStatusDTO, replay []sseEvent) bool {
	jobs := []domain.JobDTO{}
	if s.cfg.Scheduler != nil {
		jobs = s.cfg.Scheduler.List("all", 50)
	}
	if snapBytes, err := json.Marshal(domain.SSESnapshotDTO{Jobs: jobs, Colab: cachedColab}); err == nil {
		if writeSSEFrame(w, rc, sseEvent{ID: headID, Event: "snapshot", Data: snapBytes}) != nil {
			return false
		}
	}
	for _, ev := range replay {
		if writeSSEFrame(w, rc, ev) != nil {
			return false
		}
	}
	return true
}

func streamSSELoop(r *http.Request, w http.ResponseWriter, rc *http.ResponseController, ch <-chan sseEvent, hb time.Duration) {
	ticker := time.NewTicker(hb)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, wErr := fmt.Fprint(w, ": ping\n\n"); wErr != nil {
				return
			}
			if rc.Flush() != nil {
				return
			}
		case ev, ok := <-ch:
			if !ok || writeSSEFrame(w, rc, ev) != nil {
				return
			}
		}
	}
}

func writeSSEFrame(w http.ResponseWriter, rc *http.ResponseController, ev sseEvent) error {
	if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Event, ev.Data); err != nil {
		return err
	}
	return rc.Flush()
}
