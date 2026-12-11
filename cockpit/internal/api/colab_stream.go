package api

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
)

// ColabSessionsEvent is the SSE payload published under event "colab.sessions"
// on GET /api/v1/telemetry/stream (matching web/src/types/sse.ts ColabSessionsEventPayload).
type ColabSessionsEvent struct {
	CUBalance     *float64             `json:"cu_balance"`
	CURatePerHour *float64             `json:"cu_rate_per_hour,omitempty"`
	Sessions      []colab.ColabSession `json:"sessions"`
	ProxyWarnings []colab.ColabSession `json:"proxy_warnings,omitempty"`
}

// colabTelemetryHub lazily polls Colab status/usage at >= 60 s cadence ONLY when
// colab_enabled == true AND at least one SSE client is subscribed, and emits immediate
// updates after status/usage/stop-all calls or Colab job completions (0 CU when disabled).
type colabTelemetryHub struct {
	svc          *colab.Service
	isEnabled    func() bool
	pollInterval time.Duration

	mu          sync.Mutex
	closed      bool
	nextSubID   int
	subs        map[int]chan ColabSessionsEvent
	lastPoll    time.Time
	hasSnapshot bool
	lastEvent   ColabSessionsEvent
	loopStop    context.CancelFunc
	loopDone    chan struct{}

	wakeCh       chan struct{}
	forceRefresh atomic.Bool
}

func newColabTelemetryHub(svc *colab.Service, isEnabled func() bool, pollInterval time.Duration) *colabTelemetryHub {
	if isEnabled == nil {
		isEnabled = func() bool { return false }
	}
	if pollInterval <= 0 {
		pollInterval = colab.MinStatusPollInterval
	}
	return &colabTelemetryHub{
		svc:          svc,
		isEnabled:    isEnabled,
		pollInterval: pollInterval,
		subs:         make(map[int]chan ColabSessionsEvent),
		lastEvent: ColabSessionsEvent{
			Sessions: []colab.ColabSession{},
		},
		wakeCh: make(chan struct{}, 1),
	}
}

// Subscribe registers an SSE listener for "colab.sessions" events and lazily starts
// the background monitor loop while at least one subscriber is attached.
func (h *colabTelemetryHub) Subscribe() (<-chan ColabSessionsEvent, func()) {
	ch := make(chan ColabSessionsEvent, 16)

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	id := h.nextSubID
	h.nextSubID++
	h.subs[id] = ch

	// Deliver cached snapshot immediately (0 CU) if Colab is enabled and we already have fresh data.
	if h.hasSnapshot && h.isEnabled() {
		ev := h.snapshotLocked()
		select {
		case ch <- ev:
		default:
		}
	}

	if len(h.subs) == 1 && h.loopStop == nil {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		h.loopStop = cancel
		h.loopDone = done
		go h.pollLoop(ctx, done)
	}
	h.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			h.mu.Lock()
			if c, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(c)
			}
			var stop context.CancelFunc
			var done chan struct{}
			if len(h.subs) == 0 && h.loopStop != nil {
				stop = h.loopStop
				done = h.loopDone
				h.loopStop = nil
				h.loopDone = nil
			}
			h.mu.Unlock()

			if stop != nil {
				stop()
				<-done
			}
		})
	}
	return ch, unsub
}

// Close shuts down the background monitor loop and closes all subscriber channels.
func (h *colabTelemetryHub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	for id, ch := range h.subs {
		delete(h.subs, id)
		close(ch)
	}
	stop := h.loopStop
	done := h.loopDone
	h.loopStop = nil
	h.loopDone = nil
	h.mu.Unlock()

	if stop != nil {
		stop()
		<-done
	}
}

// NotifyEnabledChanged wakes connected SSE streams when opt-in is enabled (and stops polling when disabled).
func (h *colabTelemetryHub) NotifyEnabledChanged(enabled bool) {
	if !enabled {
		h.forceRefresh.Store(false)
		return
	}
	h.signalWake()
}

// RecordStatus updates cached session state from GET /api/v1/colab/status and broadcasts immediately.
func (h *colabTelemetryHub) RecordStatus(resp colab.StatusResponse) {
	sessions := nonNilSessions(resp.Sessions)
	var warns []colab.ColabSession
	if h.svc != nil {
		warns = h.svc.Sessions().CheckProxyWarnings()
	}

	h.mu.Lock()
	h.lastEvent.Sessions = sessions
	h.lastEvent.ProxyWarnings = warns
	h.lastPoll = time.Now()
	h.hasSnapshot = true
	ev := cloneColabEvent(h.lastEvent)
	h.mu.Unlock()

	h.broadcast(ev)
}

// RecordUsage updates cached CU balance/rate from GET /api/v1/colab/usage and broadcasts immediately.
func (h *colabTelemetryHub) RecordUsage(resp colab.UsageResponse) {
	var warns []colab.ColabSession
	if h.svc != nil {
		warns = h.svc.Sessions().CheckProxyWarnings()
	}

	h.mu.Lock()
	bal := resp.CUBalance
	rate := resp.CURatePerHour
	h.lastEvent.CUBalance = &bal
	h.lastEvent.CURatePerHour = &rate
	if h.lastEvent.Sessions == nil {
		h.lastEvent.Sessions = []colab.ColabSession{}
	}
	h.lastEvent.ProxyWarnings = warns
	h.hasSnapshot = true
	ev := cloneColabEvent(h.lastEvent)
	h.mu.Unlock()

	h.broadcast(ev)
}

// RecordStopAll updates cached sessions from POST /api/v1/colab/stop-all (200 or 409)
// without triggering any extra CLI call, and broadcasts immediately.
func (h *colabTelemetryHub) RecordStopAll(resp colab.StopAllResponse) {
	h.mu.Lock()
	prevByName := make(map[string]colab.ColabSession, len(h.lastEvent.Sessions))
	for _, s := range h.lastEvent.Sessions {
		prevByName[s.Name] = s
	}

	remaining := make([]colab.ColabSession, 0, len(resp.Remaining))
	for _, name := range resp.Remaining {
		if prev, ok := prevByName[name]; ok {
			remaining = append(remaining, prev)
		} else {
			remaining = append(remaining, colab.ColabSession{
				Name:   name,
				Orphan: true,
			})
		}
	}
	h.lastEvent.Sessions = remaining
	if h.svc != nil {
		h.lastEvent.ProxyWarnings = h.svc.Sessions().CheckProxyWarnings()
	} else {
		h.lastEvent.ProxyWarnings = nil
	}
	h.hasSnapshot = true
	ev := cloneColabEvent(h.lastEvent)
	h.mu.Unlock()

	h.broadcast(ev)
}

// RefreshAfterJob invalidates poll freshness after a Colab run/bench job completes and triggers
// an immediate status+usage refresh if Colab is enabled and at least one SSE subscriber is listening.
func (h *colabTelemetryHub) RefreshAfterJob() {
	if !h.isEnabled() || h.svc == nil {
		return
	}
	h.mu.Lock()
	h.lastPoll = time.Time{}
	hasSubs := len(h.subs) > 0
	h.mu.Unlock()

	if hasSubs {
		h.forceRefresh.Store(true)
		h.signalWake()
	}
}

func (h *colabTelemetryHub) signalWake() {
	select {
	case h.wakeCh <- struct{}{}:
	default:
	}
}

func (h *colabTelemetryHub) pollLoop(ctx context.Context, done chan struct{}) {
	defer close(done)

	h.maybePoll(ctx, h.forceRefresh.Swap(false))

	ticker := time.NewTicker(h.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wakeCh:
			h.maybePoll(ctx, h.forceRefresh.Swap(false))
		case <-ticker.C:
			h.maybePoll(ctx, h.forceRefresh.Swap(false))
		}
	}
}

func (h *colabTelemetryHub) maybePoll(ctx context.Context, force bool) {
	// Strict 0 CU invariant: NEVER invoke fibgpu colab status/usage while opt-in is disabled.
	if ctx.Err() != nil || h.svc == nil || !h.isEnabled() {
		return
	}

	h.mu.Lock()
	lastPoll := h.lastPoll
	hasSnap := h.hasSnapshot
	prevWarnCount := len(h.lastEvent.ProxyWarnings)
	due := force || h.svc.Sessions().ShouldPollInterval(lastPoll, h.pollInterval)
	if due {
		// Stamp lastPoll BEFORE starting CLI calls so polling maintains exact cadence without drifting to 2x interval.
		h.lastPoll = time.Now()
	}
	h.mu.Unlock()

	if !due {
		// Between 60 s polls, still emit updated proxy warnings locally (0 CU) if a tracked session crosses 50 min.
		warns := h.svc.Sessions().CheckProxyWarnings()
		if hasSnap && len(warns) > prevWarnCount {
			h.mu.Lock()
			h.lastEvent.Sessions = nonNilSessions(h.svc.Sessions().ActiveSessions())
			h.lastEvent.ProxyWarnings = warns
			ev := cloneColabEvent(h.lastEvent)
			h.mu.Unlock()
			h.broadcast(ev)
		}
		return
	}

	var (
		statusResp colab.StatusResponse
		statusErr  error
		usageResp  colab.UsageResponse
		usageErr   error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		sCtx, sCancel := context.WithTimeout(ctx, 12*time.Second)
		defer sCancel()
		statusResp, statusErr = h.svc.Status(sCtx)
	}()
	go func() {
		defer wg.Done()
		uCtx, uCancel := context.WithTimeout(ctx, 12*time.Second)
		defer uCancel()
		usageResp, usageErr = h.svc.Usage(uCtx)
	}()
	wg.Wait()

	if ctx.Err() != nil || !h.isEnabled() {
		return
	}
	if statusErr != nil && usageErr != nil {
		return
	}

	warns := h.svc.Sessions().CheckProxyWarnings()

	h.mu.Lock()
	if statusErr == nil {
		h.lastEvent.Sessions = nonNilSessions(statusResp.Sessions)
	} else if h.lastEvent.Sessions == nil {
		h.lastEvent.Sessions = []colab.ColabSession{}
	}
	if usageErr == nil {
		bal := usageResp.CUBalance
		rate := usageResp.CURatePerHour
		h.lastEvent.CUBalance = &bal
		h.lastEvent.CURatePerHour = &rate
	}
	h.lastEvent.ProxyWarnings = warns
	h.hasSnapshot = true
	ev := cloneColabEvent(h.lastEvent)
	h.mu.Unlock()

	h.broadcast(ev)
}

func (h *colabTelemetryHub) snapshotLocked() ColabSessionsEvent {
	ev := cloneColabEvent(h.lastEvent)
	if h.svc != nil {
		if active := h.svc.Sessions().ActiveSessions(); len(active) > 0 {
			ev.Sessions = active
		}
		ev.ProxyWarnings = h.svc.Sessions().CheckProxyWarnings()
	}
	if ev.Sessions == nil {
		ev.Sessions = []colab.ColabSession{}
	}
	return ev
}

func (h *colabTelemetryHub) broadcast(ev ColabSessionsEvent) {
	h.mu.Lock()
	for _, ch := range h.subs {
		select {
		case ch <- cloneColabEvent(ev):
		default:
		}
	}
	h.mu.Unlock()
}

func nonNilSessions(in []colab.ColabSession) []colab.ColabSession {
	if len(in) == 0 {
		return []colab.ColabSession{}
	}
	out := make([]colab.ColabSession, len(in))
	copy(out, in)
	return out
}

func cloneColabEvent(ev ColabSessionsEvent) ColabSessionsEvent {
	cp := ev
	if ev.CUBalance != nil {
		b := *ev.CUBalance
		cp.CUBalance = &b
	}
	if ev.CURatePerHour != nil {
		r := *ev.CURatePerHour
		cp.CURatePerHour = &r
	}
	cp.Sessions = nonNilSessions(ev.Sessions)
	if len(ev.ProxyWarnings) > 0 {
		cp.ProxyWarnings = make([]colab.ColabSession, len(ev.ProxyWarnings))
		copy(cp.ProxyWarnings, ev.ProxyWarnings)
	}
	return cp
}
