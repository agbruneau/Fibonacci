//go:build windows

package proc

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTerminateFallsBackPromptlyWhenGenerateConsoleCtrlEventFails(t *testing.T) {
	orig := sendCtrlBreak
	var called atomic.Int32
	sendCtrlBreak = func(pid uint32) error {
		called.Add(1)
		return errors.New("simulated ERROR_INVALID_HANDLE (no attached console)")
	}
	defer func() { sendCtrlBreak = orig }()

	spec := helperSpec("spawn_child_ignore_int")
	// Use a long grace period (5s) so prompt fallback on CTRL_BREAK failure is unmistakably verified.
	spec.GracePeriod = 5 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	start := time.Now()
	res, err := RunStreamed(
		ctx,
		spec,
		func(r io.Reader) error {
			buf := make([]byte, 64)
			for {
				n, readErr := r.Read(buf)
				if n > 0 && strings.Contains(string(buf[:n]), "READY") {
					cancel()
				}
				if readErr != nil {
					if errors.Is(readErr, io.EOF) {
						return nil
					}
					return readErr
				}
			}
		},
		nil,
	)
	elapsed := time.Since(start)

	if err == nil || !res.Canceled {
		t.Fatalf("expected canceled result, got res=%+v err=%v", res, err)
	}
	if called.Load() != 1 {
		t.Fatalf("expected sendCtrlBreak to be invoked once, got %d", called.Load())
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("expected prompt fallback when CTRL_BREAK fails instead of waiting 5s grace, took %v", elapsed)
	}
}
