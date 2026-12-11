package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHelperProcess is invoked as a subprocess by proc tests when COCKPIT_PROC_HELPER is set.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("COCKPIT_PROC_HELPER")
	if mode == "" {
		return
	}

	switch mode {
	case "flood":
		chunk := bytes.Repeat([]byte("A"), 1024)
		errChunk := bytes.Repeat([]byte("E"), 1024)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 256; i++ {
				_, _ = os.Stdout.Write(chunk)
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 256; i++ {
				_, _ = os.Stderr.Write(errChunk)
			}
		}()
		wg.Wait()
		os.Exit(0)

	case "stdout_256k":
		chunk := bytes.Repeat([]byte("B"), 1024)
		for i := 0; i < 256; i++ {
			if _, err := os.Stdout.Write(chunk); err != nil {
				os.Exit(2)
			}
		}
		os.Exit(0)

	case "spawn_child_ignore_int":
		signal.Ignore(os.Interrupt)
		pidFile := os.Getenv("COCKPIT_CHILD_PID_FILE")
		child := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
		child.Env = append(os.Environ(), "COCKPIT_PROC_HELPER=grandchild_sleep")
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "spawn child failed: %v\n", err)
			os.Exit(3)
		}
		if pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		_, _ = fmt.Fprintf(os.Stdout, "READY %d\n", child.Process.Pid)
		_ = os.Stdout.Sync()
		time.Sleep(30 * time.Second)
		os.Exit(0)

	case "grandchild_sleep":
		signal.Ignore(os.Interrupt)
		time.Sleep(30 * time.Second)
		os.Exit(0)

	case "fake_wsl_pgid":
		signal.Ignore(os.Interrupt)
		_, _ = fmt.Fprintln(os.Stderr, wslPGIDPrefix+"4242")
		_, _ = fmt.Fprintln(os.Stderr, "worker started")
		_, _ = fmt.Fprintln(os.Stdout, "READY")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
}

func helperSpec(mode string, extraEnv ...string) CommandSpec {
	env := append(os.Environ(), "COCKPIT_PROC_HELPER="+mode)
	env = append(env, extraEnv...)
	return CommandSpec{
		Bin:  os.Args[0],
		Args: []string{"-test.run=TestHelperProcess"},
		Env:  env,
	}
}

func TestLimitedBufferCapsAt32KiB(t *testing.T) {
	buf := NewLimitedBuffer(0) // default 32 KiB
	payload := bytes.Repeat([]byte("x"), 64*1024)

	n, err := buf.Write(payload)
	if err != nil {
		t.Fatalf("Write returned unexpected error: %v", err)
	}
	if n != len(payload) {
		t.Fatalf("Write reported %d bytes, want %d", n, len(payload))
	}
	if got := len(buf.Bytes()); got != 32768 {
		t.Fatalf("len(Bytes()) = %d, want 32768", got)
	}
	if !buf.Truncated() {
		t.Fatalf("expected Truncated() == true")
	}
	if buf.DroppedBytes() != 32768 {
		t.Fatalf("DroppedBytes() = %d, want 32768", buf.DroppedBytes())
	}
}

func TestLineCapWriterCapsAt4096LinesAnd2MiB(t *testing.T) {
	t.Run("cap_4096_lines", func(t *testing.T) {
		var count int
		w := NewLineCapWriter(0, 0, func(line string) {
			count++
		})
		for i := 0; i < 5000; i++ {
			_, err := fmt.Fprintf(w, "line-%d\n", i)
			if err != nil {
				t.Fatalf("Write failed: %v", err)
			}
		}
		w.Flush()

		if count != 4096 {
			t.Fatalf("callback count = %d, want 4096", count)
		}
		if w.Dropped() != 904 {
			t.Fatalf("Dropped() = %d, want 904", w.Dropped())
		}
		if !w.Truncated() {
			t.Fatalf("expected Truncated() == true")
		}
	})

	t.Run("cap_2MiB_over_100_lines", func(t *testing.T) {
		var count int
		var totalBytes int
		w := NewLineCapWriter(4096, 2<<20, func(line string) {
			count++
			totalBytes += len(line)
		})
		// 100 lines of 32 KiB each = ~3.125 MiB (> 2 MiB cap).
		bigLine := strings.Repeat("Z", 32*1024) + "\n"
		for i := 0; i < 100; i++ {
			if _, err := w.Write([]byte(bigLine)); err != nil {
				t.Fatalf("Write failed: %v", err)
			}
		}
		w.Flush()

		if totalBytes > 2<<20 {
			t.Fatalf("emitted bytes %d exceeds 2 MiB cap", totalBytes)
		}
		if count != 64 {
			t.Fatalf("expected 64 lines of 32 KiB to fit in 2 MiB, got %d", count)
		}
		if w.Dropped() != 36 {
			t.Fatalf("Dropped() = %d, want 36", w.Dropped())
		}
	})
}

func TestRedactSecretsMasksTokensAndKeys(t *testing.T) {
	input := strings.Join([]string{
		"X-Cockpit-Token: 0123456789abcdef0123456789abcdef",
		"Authorization: Bearer eyJhbGciOiJSUzI1NiJ9.secret.sig",
		"oauth=ya29.a0AfH6SMBxSecretTokenValue12345",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmU=\n-----END OPENSSH PRIVATE KEY-----",
		"safe_field=hello_world",
	}, "\n")

	out := RedactSecrets(input)

	for _, leaked := range []string{
		"0123456789abcdef0123456789abcdef",
		"eyJhbGciOiJSUzI1NiJ9.secret.sig",
		"ya29.a0AfH6SMBxSecretTokenValue12345",
		"b3BlbnNzaC1rZXktdjEAAAAABG5vbmU=",
	} {
		if strings.Contains(out, leaked) {
			t.Errorf("secret %q leaked in redacted output:\n%s", leaked, out)
		}
	}
	if !strings.Contains(out, RedactedPlaceholder) {
		t.Errorf("expected %q placeholder in output", RedactedPlaceholder)
	}
	if !strings.Contains(out, "safe_field=hello_world") {
		t.Errorf("non-secret text was unexpectedly altered:\n%s", out)
	}
}

func TestRedactSecretsMasksTicketAndRefreshToken(t *testing.T) {
	input := strings.Join([]string{
		"GET /api/v1/exports/out.fibc?ticket=abc123_XYZ-9.0",
		"refresh_token=1//0gREFRESH_TOKEN-secret_value.99",
		"keep=normal_value",
	}, "\n")

	out := RedactSecrets(input)

	for _, leaked := range []string{
		"abc123_XYZ-9.0",
		"1//0gREFRESH_TOKEN-secret_value.99",
	} {
		if strings.Contains(out, leaked) {
			t.Errorf("secret %q leaked in redacted output:\n%s", leaked, out)
		}
	}
	if !strings.Contains(out, "ticket="+RedactedPlaceholder) {
		t.Errorf("expected ticket=%s in output:\n%s", RedactedPlaceholder, out)
	}
	if !strings.Contains(out, "refresh_token="+RedactedPlaceholder) {
		t.Errorf("expected refresh_token=%s in output:\n%s", RedactedPlaceholder, out)
	}
	if !strings.Contains(out, "keep=normal_value") {
		t.Errorf("non-secret text altered:\n%s", out)
	}
}

func TestRunStreamedConcurrentPipesNoDeadlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var stdoutBytes, stderrBytes int64
	start := time.Now()
	res, err := RunStreamed(
		ctx,
		helperSpec("flood"),
		func(r io.Reader) error {
			n, copyErr := io.Copy(io.Discard, r)
			stdoutBytes = n
			return copyErr
		},
		func(r io.Reader) error {
			n, copyErr := io.Copy(io.Discard, r)
			stderrBytes = n
			return copyErr
		},
	)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunStreamed failed: %v (res=%+v)", err, res)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if stdoutBytes != 256*1024 || stderrBytes != 256*1024 {
		t.Fatalf("got stdout=%d stderr=%d, want 262144 each", stdoutBytes, stderrBytes)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("concurrent pipe test took too long (%v), possible pipe deadlock", elapsed)
	}
	if len(res.StderrTail) > DefaultMaxStderrBytes {
		t.Fatalf("StderrTail len %d > %d", len(res.StderrTail), DefaultMaxStderrBytes)
	}
}

func TestRunStreamedDrainsStdoutOnEarlyParseError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	parseBoom := errors.New("early FIBC header mismatch")
	res, err := RunStreamed(
		ctx,
		helperSpec("stdout_256k"),
		func(r io.Reader) error {
			buf := make([]byte, 64)
			if _, readErr := io.ReadFull(r, buf); readErr != nil {
				return readErr
			}
			return parseBoom
		},
		nil,
	)
	if !errors.Is(err, parseBoom) {
		t.Fatalf("expected error wrapping %v, got %v", parseBoom, err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("expected child process to finish writing cleanly (exit 0) because stdout was drained, got exit %d", res.ExitCode)
	}
}

func TestCancelTerminatesProcessTreeWindowsAndPOSIX(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	spec := helperSpec("spawn_child_ignore_int", "COCKPIT_CHILD_PID_FILE="+pidFile)
	spec.GracePeriod = 200 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	readyCh := make(chan struct{})
	start := time.Now()
	res, err := RunStreamed(
		ctx,
		spec,
		func(r io.Reader) error {
			buf := make([]byte, 64)
			for {
				n, readErr := r.Read(buf)
				if n > 0 && strings.Contains(string(buf[:n]), "READY") {
					select {
					case <-readyCh:
					default:
						close(readyCh)
						cancel()
					}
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
	if err == nil {
		t.Fatalf("expected cancellation error, got nil")
	}
	if !res.Canceled {
		t.Fatalf("expected res.Canceled == true, got %+v", res)
	}
	if elapsed > 6*time.Second {
		t.Fatalf("cancellation exceeded 6s budget: %v", elapsed)
	}

	rawPID, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatalf("expected grandchild PID file to exist: %v", readErr)
	}
	childPID, parseErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if parseErr != nil || childPID <= 0 {
		t.Fatalf("invalid grandchild PID %q: %v", string(rawPID), parseErr)
	}

	// Give the OS a brief moment to reap the terminated process.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !isProcessAlive(childPID) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("grandchild PID %d is still alive after process-tree cancel (OS=%s)", childPID, runtime.GOOS)
}

func TestCancelWSLSendsPGIDKillBeforeJobTerminate(t *testing.T) {
	// 1. Verify setsid wrapper builds safe argv with zero forbidden shell flags.
	bin, args := BuildWSLWrappedArgs(CommandSpec{
		Bin:   "/mnt/c/Github/Fibonacci/FibGPU/build/fibgpu",
		Args:  []string{"run", "--target", "local", "1000"},
		IsWSL: true,
	})
	if bin != "wsl" {
		t.Fatalf("expected wrapped bin \"wsl\", got %q", bin)
	}
	if len(args) < 7 || args[0] != "-e" || args[1] != "setsid" || args[2] != "-w" {
		t.Fatalf("expected wsl -e setsid -w wrapper, got %v", args)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "ba"+"sh") || strings.Contains(joined, "-l"+"c") {
		t.Fatalf("WSL wrapper must never use forbidden login shell: %v", args)
	}
	if args[len(args)-1] != "1000" {
		t.Fatalf("expected user args preserved as trailing argv elements, got %v", args)
	}

	// 2. Verify cancellation sequence: wsl -e kill -INT -4242 -> grace -> wsl -e kill -KILL -4242.
	type killCall struct {
		args []string
		at   time.Time
	}
	var mu sync.Mutex
	var calls []killCall

	origKill := wslKillRunner
	origWrap := wslBypassWrapForTest
	wslKillRunner = func(ctx context.Context, killArgs ...string) error {
		mu.Lock()
		calls = append(calls, killCall{
			args: append([]string(nil), killArgs...),
			at:   time.Now(),
		})
		mu.Unlock()
		return nil
	}
	wslBypassWrapForTest = true
	defer func() {
		wslKillRunner = origKill
		wslBypassWrapForTest = origWrap
	}()

	spec := helperSpec("fake_wsl_pgid")
	spec.IsWSL = true
	spec.GracePeriod = 150 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	res, err := RunStreamed(
		ctx,
		spec,
		func(r io.Reader) error {
			buf := make([]byte, 32)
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
	if err == nil || !res.Canceled {
		t.Fatalf("expected canceled result, got res=%+v err=%v", res, err)
	}
	if strings.Contains(res.StderrTail, wslPGIDPrefix) {
		t.Fatalf("internal PGID marker must be stripped from StderrTail, got %q", res.StderrTail)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("expected 2 WSL kill calls (-INT then -KILL), got %d: %+v", len(calls), calls)
	}
	wantINT := []string{"-e", "kill", "-INT", "-4242"}
	wantKILL := []string{"-e", "kill", "-KILL", "-4242"}
	if strings.Join(calls[0].args, " ") != strings.Join(wantINT, " ") {
		t.Fatalf("first WSL kill call = %v, want %v", calls[0].args, wantINT)
	}
	if strings.Join(calls[1].args, " ") != strings.Join(wantKILL, " ") {
		t.Fatalf("second WSL kill call = %v, want %v", calls[1].args, wantKILL)
	}
	if delta := calls[1].at.Sub(calls[0].at); delta < 100*time.Millisecond {
		t.Fatalf("expected grace period between -INT and -KILL, got %v", delta)
	}
}
