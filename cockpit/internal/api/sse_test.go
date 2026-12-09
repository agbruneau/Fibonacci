package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

func TestSSEHubReplayLastEventIDAndJobSnapshot(t *testing.T) {
	// Small ring size (4) with fast heartbeat (40ms) to deterministically test replay, eviction, heartbeat, and snapshot.
	hub := api.NewSSEHub(4, 10*time.Minute, 40*time.Millisecond)

	jobID := "019b0000-0000-7000-8000-000000000010"
	activeSnap := config.JobRecord{
		ID:    jobID,
		Kind:  config.JobKindRun,
		State: config.JobStateRunning,
	}

	// Publish 3 events (seq 1, 2, 3).
	hub.Publish(jobID, "job.state", map[string]any{"state": "queued"})
	hub.Publish(jobID, "job.state", map[string]any{"state": "running"})
	hub.Publish(jobID, "target.log", map[string]any{"line": "hello"})

	// 1. Reconnect with Last-Event-ID: 1 -> must replay seq 2 and seq 3, receive heartbeat, then close on job.completed (seq 4).
	ctx1, cancel1 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel1()
	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+jobID+"/events", nil).WithContext(ctx1)
	req1.Header.Set("Last-Event-ID", "1")
	rec1 := httptest.NewRecorder()

	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		hub.StreamJob(rec1, req1, jobID, func() (config.JobRecord, bool) {
			return activeSnap, true
		})
	}()

	// Wait long enough for at least one ": ping\n\n" heartbeat, then publish job.completed.
	time.Sleep(110 * time.Millisecond)
	hub.Publish(jobID, "job.completed", map[string]any{"job_id": jobID, "state": "succeeded"})
	<-done1

	body1 := rec1.Body.String()
	if strings.Contains(body1, "id: 1\n") {
		t.Fatalf("replay should NOT re-send event id: 1:\n%s", body1)
	}
	if !strings.Contains(body1, "id: 2\nevent: job.state") ||
		!strings.Contains(body1, "id: 3\nevent: target.log") ||
		!strings.Contains(body1, "id: 4\nevent: job.completed") {
		t.Fatalf("expected replayed events 2, 3 and live event 4:\n%s", body1)
	}
	if !strings.Contains(body1, ": ping\n\n") {
		t.Fatalf("expected heartbeat ': ping\\n\\n' in SSE stream:\n%s", body1)
	}

	// 2. Evicted Last-Event-ID on an active job -> emits immediate event: job.snapshot.
	jobID2 := "019b0000-0000-7000-8000-000000000011"
	for i := 0; i < 7; i++ {
		hub.Publish(jobID2, "target.log", map[string]any{"i": i})
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+jobID2+"/events", nil).WithContext(ctx2)
	req2.Header.Set("Last-Event-ID", "1") // evicted from 4-event ring (minSeq == 4)
	rec2 := httptest.NewRecorder()

	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		hub.StreamJob(rec2, req2, jobID2, func() (config.JobRecord, bool) {
			return config.JobRecord{ID: jobID2, Kind: config.JobKindRun, State: config.JobStateRunning}, true
		})
	}()
	time.Sleep(30 * time.Millisecond)
	hub.Publish(jobID2, "job.completed", map[string]any{"job_id": jobID2, "state": "succeeded"})
	<-done2

	body2 := rec2.Body.String()
	if !strings.Contains(body2, "event: job.snapshot\n") {
		t.Fatalf("expected job.snapshot on evicted Last-Event-ID:\n%s", body2)
	}

	// 3. Connecting to an already-terminal job emits immediate event: job.snapshot and closes immediately.
	termID := "019b0000-0000-7000-8000-000000000012"
	req3 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/jobs/"+termID+"/events", nil)
	rec3 := httptest.NewRecorder()
	hub.StreamJob(rec3, req3, termID, func() (config.JobRecord, bool) {
		return config.JobRecord{ID: termID, Kind: config.JobKindRun, State: config.JobStateSucceeded}, true
	})
	if !strings.Contains(rec3.Body.String(), "event: job.snapshot\n") {
		t.Fatalf("expected immediate job.snapshot for terminal job:\n%s", rec3.Body.String())
	}
}
