//go:build windows

package adapters

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWindowsHelperProcess(t *testing.T) {
	idx := slices.Index(os.Args, "--")
	if idx < 0 || idx+1 >= len(os.Args) {
		return
	}
	switch os.Args[idx+1] {
	case "spawn-grandchild":
		// Wait until parent signals that job.attach(childPid) completed.
		reader := bufio.NewReader(os.Stdin)
		if _, err := reader.ReadString('\n'); err != nil {
			os.Exit(2)
		}
		exe, exeErr := os.Executable()
		if exeErr != nil {
			os.Exit(3)
		}
		gc := exec.CommandContext(context.Background(), exe, "-test.run=^TestWindowsHelperProcess$", "--", "sleep-forever")
		if gcErr := gc.Start(); gcErr != nil {
			os.Exit(4)
		}
		fmt.Printf("GRANDCHILD_PID=%d\n", gc.Process.Pid)
		_ = gc.Wait()
		os.Exit(0)
	case "sleep-forever":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
}

func TestWindowsNestedJobObjectKillsGrandchild(t *testing.T) {
	// Root Job Object handle must remain open for process lifetime; never close it.
	if supErr := InitProcessSupervision(); supErr != nil {
		t.Logf("InitProcessSupervision returned non-fatal error: %v", supErr)
	} else if !hasRootJobHandle() {
		t.Fatal("expected non-zero rootJobHandle after InitProcessSupervision")
	}
	// Second call must be idempotent and return identical result without failing.
	_ = InitProcessSupervision()

	job, err := newPreallocatedJobObject()
	if err != nil {
		t.Fatalf("newPreallocatedJobObject: %v", err)
	}
	defer job.release()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestWindowsHelperProcess$", "--", "spawn-grandchild")
	configureLocalProcess(cmd)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}

	if startErr := cmd.Start(); startErr != nil {
		t.Fatalf("cmd.Start: %v", startErr)
	}
	if attachErr := job.attach(cmd.Process.Pid); attachErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("job.attach(%d): %v", cmd.Process.Pid, attachErr)
	}

	// Signal child to spawn grandchild strictly after job.attach completes.
	if _, writeErr := stdinPipe.Write([]byte("go\n")); writeErr != nil {
		job.terminate()
		_ = cmd.Wait()
		t.Fatalf("stdinPipe.Write: %v", writeErr)
	}
	_ = stdinPipe.Close()

	var gcPID int
	scanner := bufio.NewScanner(stdoutPipe)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if after, ok := strings.CutPrefix(line, "GRANDCHILD_PID="); ok {
			gcPID, err = strconv.Atoi(after)
			if err != nil || gcPID <= 0 {
				job.terminate()
				_ = cmd.Wait()
				t.Fatalf("invalid grandchild PID %q: %v", after, err)
			}
			break
		}
	}
	if gcPID == 0 {
		job.terminate()
		_ = cmd.Wait()
		t.Fatalf("child did not report GRANDCHILD_PID (scan err=%v)", scanner.Err())
	}

	gcHandle, openErr := syscall.OpenProcess(winProcessQueryLimitedInfo, false, uint32(gcPID))
	if openErr != nil {
		job.terminate()
		_ = cmd.Wait()
		t.Fatalf("OpenProcess grandchild %d: %v", gcPID, openErr)
	}
	defer func() { _ = syscall.CloseHandle(gcHandle) }()

	var code uint32
	if exitErr := syscall.GetExitCodeProcess(gcHandle, &code); exitErr != nil {
		job.terminate()
		_ = cmd.Wait()
		t.Fatalf("GetExitCodeProcess grandchild %d: %v", gcPID, exitErr)
	}
	if code != winProcessStillActive {
		job.terminate()
		_ = cmd.Wait()
		t.Fatalf("expected grandchild %d STILL_ACTIVE (%d), got %d", gcPID, winProcessStillActive, code)
	}

	// Kill and close the child job object; both child and grandchild must terminate within 2s.
	job.terminate()
	_ = cmd.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if gErr := syscall.GetExitCodeProcess(gcHandle, &code); gErr != nil || code != winProcessStillActive {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("grandchild %d still active after 2s following job.terminate()", gcPID)
}
