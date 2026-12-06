package colab_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibAccel/internal/colab"
)

func TestSessionGuardCancelDuringNewAndWithoutCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	var stopCalled atomic.Int32
	var stopCtxAlive atomic.Bool
	var stopHasDeadline atomic.Bool
	var stoppedSession string
	var mu sync.Mutex

	runner := &fakeRunner{
		handler: func(callCtx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			sub := spec.Args[1]
			switch sub {
			case "new":
				cancel()
				return colab.RunResult{ExitCode: 1}, callCtx.Err()
			case "stop":
				stopCalled.Add(1)
				stopCtxAlive.Store(callCtx.Err() == nil)
				_, hasDL := callCtx.Deadline()
				stopHasDeadline.Store(hasDL)
				mu.Lock()
				stoppedSession = spec.Args[len(spec.Args)-1]
				mu.Unlock()
				return colab.RunResult{Stdout: "[colab] Session terminated.\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}

	client := colab.NewClient(runner, "")
	var errOut bytes.Buffer
	guard, reused, err := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Session: "fibaccel-cancelnew",
	}, &errOut)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ProvisionSession err = %v, want context.Canceled", err)
	}
	if guard != nil || reused {
		t.Fatalf("expected nil guard and reused=false on failed ProvisionSession")
	}
	if stopCalled.Load() != 1 {
		t.Fatalf("stopCalled = %d, want 1", stopCalled.Load())
	}
	if !stopCtxAlive.Load() || !stopHasDeadline.Load() {
		t.Fatalf("stop must execute under WithoutCancel + deadline: alive=%v deadline=%v", stopCtxAlive.Load(), stopHasDeadline.Load())
	}
	if stoppedSession != "fibaccel-cancelnew" {
		t.Fatalf("stoppedSession = %q, want fibaccel-cancelnew", stoppedSession)
	}
	if errOut.Len() != 0 {
		t.Fatalf("unexpected stderr on clean stop: %q", errOut.String())
	}
}

func TestSessionGuardCancelAfterCreation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	var stopCtxDeadline time.Duration
	var stopCalled atomic.Int32

	runner := &fakeRunner{
		handler: func(callCtx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch spec.Args[1] {
			case "new":
				return colab.RunResult{Stdout: "[colab] Session READY.\n"}, nil
			case "stop":
				stopCalled.Add(1)
				if callCtx.Err() != nil {
					t.Errorf("stop context should not be canceled")
				}
				dl, ok := callCtx.Deadline()
				if !ok {
					t.Errorf("stop context should have 30s deadline")
				} else {
					stopCtxDeadline = time.Until(dl)
				}
				return colab.RunResult{Stdout: "[colab] Session terminated.\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}

	client := colab.NewClient(runner, "")
	var errOut bytes.Buffer
	guard, reused, err := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Session:     "fibaccel-after",
		Accelerator: "cpu",
	}, &errOut)
	if err != nil || reused || guard == nil {
		t.Fatalf("ProvisionSession = (%v, %v, %v)", guard, reused, err)
	}

	cancel()
	if closeErr := guard.Close(); closeErr != nil {
		t.Fatalf("guard.Close failed: %v", closeErr)
	}
	if stopCalled.Load() != 1 {
		t.Fatalf("stopCalled = %d, want 1", stopCalled.Load())
	}
	if stopCtxDeadline < 20*time.Second || stopCtxDeadline > 31*time.Second {
		t.Fatalf("stopCtxDeadline = %v, want ~30s", stopCtxDeadline)
	}
}

func TestSessionGuardToleratesMissingSessionAndPrintsRecoveryOnFailure(t *testing.T) {
	t.Parallel()

	notFoundRunner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{
				ExitCode: 1,
				Stderr:   "[colab] Session 'fibaccel-never' not found.\n",
			}, errors.New("exit status 1")
		},
	}
	var errBuf bytes.Buffer
	g1 := colab.NewSessionGuard(context.Background(), colab.NewClient(notFoundRunner, ""), "fibaccel-never", true, &errBuf)
	if err := g1.Close(); err != nil {
		t.Fatalf("expected non-existent session error to be tolerated, got %v", err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected no recovery warning when session never existed, got %q", errBuf.String())
	}

	failRunner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{
				ExitCode: 1,
				Stderr:   "Bad gateway (HTTP 502)\n",
			}, errors.New("exit status 1")
		},
	}
	var recBuf bytes.Buffer
	g2 := colab.NewSessionGuard(context.Background(), colab.NewClient(failRunner, ""), "fibaccel-stuck", true, &recBuf)
	if err := g2.Close(); !errors.Is(err, colab.ErrInfra) {
		t.Fatalf("expected ErrInfra on failed stop, got %v", err)
	}
	msg := recBuf.String()
	if !strings.Contains(msg, "fibaccel-stuck") || !strings.Contains(msg, "fibaccel colab stop-all --yes") {
		t.Fatalf("recovery message %q missing session name or stop-all --yes hint", msg)
	}
}

func TestSessionGuardConcurrentCloseIdempotence(t *testing.T) {
	t.Parallel()

	var stopCalls atomic.Int32
	runner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			stopCalls.Add(1)
			time.Sleep(10 * time.Millisecond)
			return colab.RunResult{Stdout: "[colab] Session terminated.\n"}, nil
		},
	}

	guard := colab.NewSessionGuard(context.Background(), colab.NewClient(runner, ""), "fibaccel-race", true, nil)

	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range 3 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = guard.Close()
		}(i)
	}
	wg.Wait()

	if stopCalls.Load() != 1 {
		t.Fatalf("stopCalls = %d, want 1 under 3 concurrent Close calls", stopCalls.Load())
	}
	for i, e := range errs {
		if e != nil {
			t.Errorf("goroutine %d Close err = %v", i, e)
		}
	}
}

func TestSessionGuardNeverDestroysReusedOrKeepSessions(t *testing.T) {
	t.Parallel()

	var stopCalls atomic.Int32
	runner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch spec.Args[1] {
			case "sessions":
				return colab.RunResult{
					Stdout: "[shared-gpu] m-s-shared1 | Hardware: A100 | Shape: High-RAM | Variant: GPU\n",
				}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] Session READY.\n"}, nil
			case "stop":
				stopCalls.Add(1)
				return colab.RunResult{}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}
	client := colab.NewClient(runner, "")
	ctx := context.Background()

	// Reused --session must not invoke colab new or colab stop.
	guardReused, reused, err := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Session: "shared-gpu",
	}, nil)
	if err != nil || !reused || guardReused.IsArmed() {
		t.Fatalf("reused ProvisionSession = (%v, %v, %v)", guardReused.IsArmed(), reused, err)
	}
	if closeErr := guardReused.Close(); closeErr != nil {
		t.Fatalf("guardReused.Close err = %v", closeErr)
	}

	// Created with --keep must invoke colab new, never colab stop.
	guardKeep, reusedKeep, keepErr := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Keep: true,
	}, nil)
	if keepErr != nil || reusedKeep || guardKeep.IsArmed() {
		t.Fatalf("keep ProvisionSession = (%v, %v, %v)", guardKeep.IsArmed(), reusedKeep, keepErr)
	}
	if closeErr := guardKeep.Close(); closeErr != nil {
		t.Fatalf("guardKeep.Close err = %v", closeErr)
	}

	// Explicitly disarmed guard must also leave session alive.
	gDisarm := colab.NewSessionGuard(ctx, client, "manual", true, nil)
	gDisarm.Disarm()
	if closeErr := gDisarm.Close(); closeErr != nil {
		t.Fatalf("gDisarm.Close err = %v", closeErr)
	}

	if stopCalls.Load() != 0 {
		t.Fatalf("stopCalls = %d, want 0 for reused/--keep/disarmed sessions", stopCalls.Load())
	}
	for _, call := range runner.snapshotCalls() {
		if slices.Contains(call.spec.Args, "stop") {
			t.Fatalf("unexpected stop call: %v", call.spec.Args)
		}
	}
}

func TestSessionGuardNilAndGeneratedName(t *testing.T) {
	t.Parallel()

	var nilGuard *colab.SessionGuard
	if nilGuard.SessionName() != "" || nilGuard.IsArmed() {
		t.Fatal("nil SessionGuard accessors must return zero values")
	}
	nilGuard.Disarm()
	if err := nilGuard.Close(); err != nil {
		t.Fatalf("nil Guard Close = %v", err)
	}

	if _, _, err := colab.ProvisionSession(context.Background(), nil, colab.ProvisionOptions{}, nil); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Fatalf("nil client err = %v, want ErrInvalidCommand", err)
	}

	runner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{Stdout: "[colab] ok\n"}, nil
		},
	}
	g, reused, err := colab.ProvisionSession(context.Background(), colab.NewClient(runner, ""), colab.ProvisionOptions{}, nil)
	if err != nil || reused {
		t.Fatalf("ProvisionSession auto name = (%v, %v)", reused, err)
	}
	if !strings.HasPrefix(g.SessionName(), "fibaccel-") || len(g.SessionName()) != len("fibaccel-")+6 {
		t.Fatalf("unexpected generated session name %q", g.SessionName())
	}
	if closeErr := g.Close(); closeErr != nil {
		t.Fatalf("g.Close err = %v", closeErr)
	}
}
