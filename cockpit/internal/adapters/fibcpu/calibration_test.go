package fibcpu

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

func TestReadHomeCalibrationParsesConfidenceAndFreshness(t *testing.T) {
	// Not parallel because it swaps package-level userHomeDir / nowFunc hooks.
	fakeHome := t.TempDir()
	origHome := userHomeDir
	origNow := nowFunc
	t.Cleanup(func() {
		userHomeDir = origHome
		nowFunc = origNow
	})
	userHomeDir = func() (string, error) { return fakeHome, nil }
	baseNow := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return baseNow }

	// 1. Missing profile -> os.ErrNotExist (maps to 404 ERR_NOT_FOUND).
	if _, err := ReadHomeCalibration(DefaultCalibrationMaxAge); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing calibration got %v, want os.ErrNotExist", err)
	}

	// 2. Fresh v5 profile (24h old <= 168h, confidence=0.72).
	profilePath := filepath.Join(fakeHome, calibrationFileName)
	rawFresh := map[string]any{
		"profile_version":            5,
		"cpu_model":                  "amd64-24-cores",
		"num_cpu":                    24,
		"cpu_heuristic_key":          "amd64-avx2",
		"optimal_parallel_threshold": 4096,
		"optimal_fft_threshold":      500000,
		"optimal_strassen_threshold": 1024,
		"calibrated_at":              baseNow.Add(-24 * time.Hour).Format(time.RFC3339),
		"confidence":                 0.72,
	}
	payload, _ := json.Marshal(rawFresh)
	if err := os.WriteFile(profilePath, payload, 0o600); err != nil {
		t.Fatalf("write calibration profile: %v", err)
	}

	prof, err := ReadHomeCalibration(DefaultCalibrationMaxAge)
	if err != nil {
		t.Fatalf("ReadHomeCalibration(fresh): %v", err)
	}
	if prof.ProfileVersion != 5 || prof.NumCPU != 24 || prof.CPUHeuristicKey != "amd64-avx2" {
		t.Errorf("unexpected metadata: %+v", prof)
	}
	if prof.Confidence != 0.72 || !prof.Fresh || prof.AgeHours < 23.9 || prof.AgeHours > 24.1 {
		t.Errorf("unexpected freshness/confidence: %+v", prof)
	}
	if prof.Thresholds["parallel"] != 4096 || prof.Thresholds["fft"] != 500000 || prof.Thresholds["strassen"] != 1024 {
		t.Errorf("unexpected thresholds: %+v", prof.Thresholds)
	}

	// 3. Stale profile (200h old > 168h -> Fresh=false).
	nowFunc = func() time.Time { return baseNow.Add(176 * time.Hour) }
	profStale, err := ReadHomeCalibration(DefaultCalibrationMaxAge)
	if err != nil {
		t.Fatalf("ReadHomeCalibration(stale): %v", err)
	}
	if profStale.Fresh {
		t.Errorf("expected Fresh=false at 200h age, got %+v", profStale)
	}
}

func TestFibCPUAutoCalibrateIsolatedLeavesHomeProfileUntouched(t *testing.T) {
	// Not parallel because it swaps userHomeDir.
	fakeHome := t.TempDir()
	origHome := userHomeDir
	t.Cleanup(func() { userHomeDir = origHome })
	userHomeDir = func() (string, error) { return fakeHome, nil }

	homeProfilePath := filepath.Join(fakeHome, calibrationFileName)
	homeContent := []byte(`{"profile_version":5,"confidence":0.95}`)
	if err := os.WriteFile(homeProfilePath, homeContent, 0o600); err != nil {
		t.Fatalf("write home profile: %v", err)
	}
	beforeInfo, err := os.Stat(homeProfilePath)
	if err != nil {
		t.Fatalf("stat home profile: %v", err)
	}
	beforeHash := sha256.Sum256(homeContent)

	disc, fs := setupTestFibCPUDiscovery(t)
	var capturedArgs []string
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		capturedArgs = append([]string(nil), spec.Args...)
		// Simulate writing to the isolated profile path passed via -calibration-profile.
		idx := slices.Index(spec.Args, "-calibration-profile")
		if idx >= 0 && idx+1 < len(spec.Args) {
			_ = os.WriteFile(spec.Args[idx+1], []byte(`{"profile_version":5,"confidence":0.88}`), 0o600)
		}
		return proc.ExecResult{ExitCode: 0, Duration: 5 * time.Millisecond}, nil
	}

	adp := NewAdapterWithRunner(disc, fs, fakeRun)
	res, err := adp.RunCalibration(t.Context(), "auto", true, "job-iso-42", nil)
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("RunCalibration failed: res=%+v err=%v", res, err)
	}

	// Assert exact K07 + AC-11 + RF-BE-09 flags.
	wantSeq := []string{"-auto-calibrate", "-n", "0", "-algo", "fast", "-q", "-profile-max-age", "1ns", "-calibration-profile"}
	for i, w := range wantSeq {
		if i >= len(capturedArgs) || capturedArgs[i] != w {
			t.Fatalf("capturedArgs=%v, want prefix %v", capturedArgs, wantSeq)
		}
	}
	wantIsoPath := filepath.Join(fs.ProfilesDir(), "cal_job-iso-42.json")
	if capturedArgs[len(wantSeq)] != wantIsoPath {
		t.Fatalf("isolated profile path=%q, want %q", capturedArgs[len(wantSeq)], wantIsoPath)
	}
	if !strings.HasPrefix(capturedArgs[len(wantSeq)], fs.ProfilesDir()) {
		t.Fatalf("profile path escaped profilesDir: %q", capturedArgs[len(wantSeq)])
	}

	// Assert ~/.fibcalc_calibration.json mtime and SHA-256 are strictly unchanged.
	afterInfo, err := os.Stat(homeProfilePath)
	if err != nil {
		t.Fatalf("stat home profile after: %v", err)
	}
	afterBytes, err := os.ReadFile(homeProfilePath)
	if err != nil {
		t.Fatalf("read home profile after: %v", err)
	}
	if !afterInfo.ModTime().Equal(beforeInfo.ModTime()) {
		t.Errorf("home calibration mtime changed: %v -> %v", beforeInfo.ModTime(), afterInfo.ModTime())
	}
	if sha256.Sum256(afterBytes) != beforeHash {
		t.Error("home calibration SHA-256 changed")
	}
}
