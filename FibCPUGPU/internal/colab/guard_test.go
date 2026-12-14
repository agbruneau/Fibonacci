package colab

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionAndClusterGuardWithoutCancel(t *testing.T) {
	t.Parallel()

	// 1. Single SessionGuard armed BEFORE new, closed even when parent ctx is canceled.
	var stoppedCount atomic.Int32
	var stopCtxHadDeadline atomic.Bool
	var stopCtxErrDuringStop atomic.Bool
	mr := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, " new ") {
				return RunResult{ExitCode: 1, Stderr: "interrupted"}, context.Canceled
			}
			if strings.Contains(joined, " stop ") {
				stoppedCount.Add(1)
				_, hasDL := ctx.Deadline()
				stopCtxHadDeadline.Store(hasDL)
				stopCtxErrDuringStop.Store(ctx.Err() != nil)
				return RunResult{ExitCode: 0}, nil
			}
			return RunResult{}, nil
		},
	}
	client := NewClient(mr, "")
	parentCtx, cancel := context.WithCancel(context.Background())
	cancel()

	var errBuf bytes.Buffer
	_, _, provErr := ProvisionSession(parentCtx, client, ProvisionOptions{
		Accelerator: "l4",
	}, &errBuf)
	if !errors.Is(provErr, ErrCanceled) {
		t.Fatalf("ProvisionSession canceled err = %v, want ErrCanceled", provErr)
	}
	if stoppedCount.Load() != 1 {
		t.Fatalf("expected SessionGuard.Close to stop aborted session once, got %d", stoppedCount.Load())
	}
	if !stopCtxHadDeadline.Load() || stopCtxErrDuringStop.Load() {
		t.Fatalf("stop ctx must be detached via WithoutCancel(30s): hasDL=%v ctxErr=%v", stopCtxHadDeadline.Load(), stopCtxErrDuringStop.Load())
	}

	// 2. ClusterGuard parallel Close() under WithoutCancel(30s).
	var maxConcurrent atomic.Int32
	var current atomic.Int32
	mrPar := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			if strings.Contains(strings.Join(spec.Args, " "), " stop ") {
				cur := current.Add(1)
				for {
					prev := maxConcurrent.Load()
					if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(25 * time.Millisecond)
				current.Add(-1)
			}
			return RunResult{}, nil
		},
	}
	cPar := NewClient(mrPar, "")
	pCtx, pCancel := context.WithCancel(context.Background())
	cg := NewClusterGuard()
	cg.Add(NewSessionGuard(pCtx, cPar, "gpu-1", true, &errBuf))
	cg.Add(NewSessionGuard(pCtx, cPar, "cpu-1", true, &errBuf))
	cg.Add(NewSessionGuard(pCtx, cPar, "cpu-2", true, &errBuf))
	pCancel()
	if cErr := cg.Close(); cErr != nil {
		t.Fatalf("ClusterGuard.Close err = %v", cErr)
	}
	if maxConcurrent.Load() < 2 {
		t.Fatalf("expected parallel stop across cluster guards, maxConcurrent=%d", maxConcurrent.Load())
	}

	// 3. HTTP 503 policy in hybrid mode with GPU active: CPU worker 2 fails with 503 -> graceful fallback k_ok=1, 0 orphans.
	var stoppedMu sync.Mutex
	var stopped503 []string
	mr503Graceful := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, " new ") {
				if strings.Contains(joined, "cpu2-") {
					return RunResult{ExitCode: 1, Stderr: "HTTP 503 Service Unavailable"}, errors.New("exit 1")
				}
				return RunResult{}, nil
			}
			if strings.Contains(joined, " stop -s ") {
				parts := strings.Fields(joined)
				stoppedMu.Lock()
				stopped503 = append(stopped503, parts[len(parts)-1])
				stoppedMu.Unlock()
				return RunResult{ExitCode: 1, Stderr: "Session not found"}, errors.New("exit 1")
			}
			return RunResult{}, nil
		},
	}
	errBuf.Reset()
	clusterRes, err := ProvisionCluster(context.Background(), NewClient(mr503Graceful, ""), ClusterProvisionOptions{
		GPUAccelerator: "l4",
		CPUWorkers:     2,
		HybridMode:     true,
	}, &errBuf)
	if err != nil {
		t.Fatalf("hybrid graceful 503 fallback unexpected err = %v", err)
	}
	if clusterRes.GPUWorker == nil || clusterRes.ActiveCPUWorkers != 1 || len(clusterRes.Warnings) != 1 {
		t.Fatalf("unexpected clusterRes after 503 fallback: %+v", clusterRes)
	}
	stoppedMu.Lock()
	nStopped := len(stopped503)
	stoppedMu.Unlock()
	if !strings.Contains(errBuf.String(), "HTTP 503") || nStopped != 1 {
		t.Fatalf("expected stderr warning and failed CPU worker guard close, stderr=%q stopped=%d", errBuf.String(), nStopped)
	}

	// 4. HTTP 503 on GPU VM -> atomic ClusterGuard.Close() + error (exit 4).
	var gpuCleanupCalls atomic.Int32
	mr503GPU := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, " new ") {
				return RunResult{ExitCode: 1, Stderr: "HTTP 503 Service Unavailable"}, errors.New("exit 1")
			}
			if strings.Contains(joined, " stop ") {
				gpuCleanupCalls.Add(1)
			}
			return RunResult{}, nil
		},
	}
	if _, gErr := ProvisionCluster(context.Background(), NewClient(mr503GPU, ""), ClusterProvisionOptions{
		GPUAccelerator: "l4",
		CPUWorkers:     1,
		HybridMode:     true,
	}, &errBuf); !IsHTTP503(gErr) {
		t.Fatalf("expected HTTP 503 error on GPU failure, got %v", gErr)
	}
	if gpuCleanupCalls.Load() != 1 {
		t.Fatalf("expected GPU guard Close() on 503 failure, got %d", gpuCleanupCalls.Load())
	}

	// 5. HTTP 503 on 1st CPU worker when no GPU is active -> atomic Close() + error.
	var firstWorkerCleanup atomic.Int32
	mr503CPU1 := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, " new ") {
				return RunResult{ExitCode: 1, Stderr: "HTTP 503"}, errors.New("exit 1")
			}
			if strings.Contains(joined, " stop ") {
				firstWorkerCleanup.Add(1)
			}
			return RunResult{}, nil
		},
	}
	if _, c1Err := ProvisionCluster(context.Background(), NewClient(mr503CPU1, ""), ClusterProvisionOptions{
		CPUWorkers: 2,
		HybridMode: true,
	}, &errBuf); !IsHTTP503(c1Err) || firstWorkerCleanup.Load() != 1 {
		t.Fatalf("expected HTTP 503 + Close on 1st CPU worker failure, err=%v calls=%d", c1Err, firstWorkerCleanup.Load())
	}

	// 6. --keep rejected whenever total VMs > 1; accepted for 1 VM.
	if _, kErr := ProvisionCluster(context.Background(), client, ClusterProvisionOptions{
		GPUAccelerator: "t4",
		CPUWorkers:     1,
		Keep:           true,
		HybridMode:     true,
	}, &errBuf); !errors.Is(kErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --keep with >1 VM, got %v", kErr)
	}
	mrKeep := &mockRunner{}
	keepRes, err := ProvisionCluster(context.Background(), NewClient(mrKeep, ""), ClusterProvisionOptions{
		GPUAccelerator: "t4",
		Keep:           true,
	}, &errBuf)
	if err != nil {
		t.Fatalf("--keep single VM err = %v", err)
	}
	if kcErr := keepRes.Guard.Close(); kcErr != nil {
		t.Fatalf("keep Guard.Close err = %v", kcErr)
	}
	for _, call := range mrKeep.calls() {
		if strings.Contains(strings.Join(call.Spec.Args, " "), " stop ") {
			t.Fatalf("--keep single VM must disarm guard and never stop on Close: %+v", call)
		}
	}

	// 7. StopAll two passes: pass 1 `stop --all`, pass 2 `stop -s <endpoint>` for `[?]` orphans.
	sessionsSeq := 0
	mrStopAll := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case strings.HasSuffix(joined, " sessions"):
				sessionsSeq++
				switch sessionsSeq {
				case 1:
					return RunResult{Stdout: "[s1] ep-1 | Hardware: L4\n[?] ep-orphan | Hardware: CPU\n"}, nil
				case 2:
					return RunResult{Stdout: "[?] ep-orphan | Hardware: CPU\n"}, nil
				default:
					return RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
				}
			case strings.Contains(joined, " stop --all"):
				return RunResult{}, nil
			case strings.Contains(joined, " stop -s ep-orphan"):
				return RunResult{}, nil
			default:
				return RunResult{ExitCode: 1}, errors.New("unexpected call: " + joined)
			}
		},
	}
	stopRes, err := NewClient(mrStopAll, "").StopAll(context.Background())
	if err != nil {
		t.Fatalf("StopAll two-pass err = %v", err)
	}
	if len(stopRes.Stopped) != 2 || len(stopRes.Remaining) != 0 {
		t.Fatalf("StopAll two-pass res = %+v, want 2 stopped and 0 remaining", stopRes)
	}

	// 8. ProvisionSession reuse path, ClusterGuard helpers, validation, and nil receivers.
	mrReuse := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			if strings.HasSuffix(strings.Join(spec.Args, " "), " sessions") {
				return RunResult{Stdout: "[existing-1] ep-ex | Hardware: L4 | Status: Running\n"}, nil
			}
			return RunResult{}, nil
		},
	}
	reusedGuard, reused, rErr := ProvisionSession(context.Background(), NewClient(mrReuse, ""), ProvisionOptions{Session: "existing-1"}, &errBuf)
	if rErr != nil || !reused || reusedGuard.IsArmed() || reusedGuard.SessionName() != "existing-1" {
		t.Fatalf("ProvisionSession reuse = (armed=%v reused=%v name=%q err=%v)", reusedGuard.IsArmed(), reused, reusedGuard.SessionName(), rErr)
	}
	cgHelpers := NewClusterGuard()
	cgHelpers.Add(NewSessionGuard(context.Background(), NewClient(mrReuse, ""), "s-disarm", true, &errBuf))
	if len(cgHelpers.Guards()) != 1 || !cgHelpers.Guards()[0].IsArmed() {
		t.Fatalf("ClusterGuard.Guards unexpected: %+v", cgHelpers.Guards())
	}
	cgHelpers.DisarmAll()
	if cgHelpers.Guards()[0].IsArmed() {
		t.Fatal("DisarmAll must disarm registered guards")
	}
	_ = cgHelpers.Close()

	var nilSG *SessionGuard
	var nilCG *ClusterGuard
	if nilSG.SessionName() != "" || nilSG.IsArmed() || nilSG.Close() != nil || nilCG.Guards() != nil || nilCG.Close() != nil {
		t.Fatal("nil guard methods should be safe no-ops")
	}
	nilSG.Disarm()
	nilCG.DisarmAll()
	nilCG.Add(nil)

	for _, badOpts := range []ClusterProvisionOptions{
		{GPUAccelerator: "t4", CPUWorkers: 4},
		{GPUAccelerator: "none", CPUWorkers: 0},
		{GPUAccelerator: "rtx5090", CPUWorkers: 1},
	} {
		if _, pErr := ProvisionCluster(context.Background(), client, badOpts, &errBuf); !errors.Is(pErr, ErrInvalidCommand) {
			t.Fatalf("expected ErrInvalidCommand for %+v, got %v", badOpts, pErr)
		}
	}
	if _, tpuErr := ProvisionCluster(context.Background(), client, ClusterProvisionOptions{GPUAccelerator: "tpu-v5e", CPUWorkers: 1}, &errBuf); !errors.Is(tpuErr, ErrTPUForbidden) {
		t.Fatalf("expected ErrTPUForbidden for tpu-v5e, got %v", tpuErr)
	}
	if _, nErr := ProvisionCluster(context.Background(), nil, ClusterProvisionOptions{GPUAccelerator: "t4"}, &errBuf); !errors.Is(nErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for nil client, got %v", nErr)
	}
	if _, _, pErr := ProvisionSession(context.Background(), nil, ProvisionOptions{}, &errBuf); !errors.Is(pErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for nil client in ProvisionSession, got %v", pErr)
	}
	mrSessFail := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			return RunResult{ExitCode: 1, Stderr: "HTTP 502 Bad Gateway"}, errors.New("exit 1")
		},
	}
	if _, _, pErr := ProvisionSession(context.Background(), NewClient(mrSessFail, ""), ProvisionOptions{Session: "s"}, &errBuf); !errors.Is(pErr, ErrInfra) {
		t.Fatalf("expected ErrInfra when Sessions probe fails, got %v", pErr)
	}
	if _, _, pErr := ProvisionSession(context.Background(), NewClient(mrSessFail, ""), ProvisionOptions{Accelerator: "t4"}, &errBuf); pErr == nil || !strings.Contains(pErr.Error(), "cleanup failed") {
		t.Fatalf("expected combined cleanup error in ProvisionSession, got %v", pErr)
	}
	keptGuard, keptReused, kErr := ProvisionSession(context.Background(), NewClient(&mockRunner{}, ""), ProvisionOptions{Accelerator: "t4", Keep: true}, &errBuf)
	if kErr != nil || keptReused || keptGuard.IsArmed() {
		t.Fatalf("expected Keep ProvisionSession disarmed guard, got (armed=%v reused=%v err=%v)", keptGuard.IsArmed(), keptReused, kErr)
	}
}
