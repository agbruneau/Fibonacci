package fibcpu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

const (
	// DefaultCalibrationMaxAge is FibCPU's default profile freshness window (168h = 7 days).
	DefaultCalibrationMaxAge = 168 * time.Hour
	// calibrationFileName is the constant read-only home calibration filename (SEC-FS-01).
	calibrationFileName = ".fibcalc_calibration.json"
	// currentCalibrationProfileVersion matches FibCPU/internal/calibration.CurrentProfileVersion.
	currentCalibrationProfileVersion = 5
)

// Injectable seams for unit tests (never modify the real user home directory).
var (
	userHomeDir = os.UserHomeDir
	nowFunc     = time.Now
)

// CalibrationProfile is the cockpit view of ~/.fibcalc_calibration.json (FR-CPU-02).
type CalibrationProfile struct {
	ProfileVersion  int            `json:"profile_version"`
	CPUModel        string         `json:"cpu_model"`
	NumCPU          int            `json:"num_cpu"`
	CPUHeuristicKey string         `json:"cpu_heuristic_key"`
	Confidence      float64        `json:"confidence"`
	Fresh           bool           `json:"fresh"`
	AgeHours        float64        `json:"age_hours"`
	CalibratedAt    string         `json:"calibrated_at,omitempty"`
	Thresholds      map[string]int `json:"thresholds"`
}

type rawFibCPUCalibration struct {
	ProfileVersion           int       `json:"profile_version"`
	CPUModel                 string    `json:"cpu_model"`
	NumCPU                   int       `json:"num_cpu"`
	CPUHeuristicKey          string    `json:"cpu_heuristic_key"`
	OptimalParallelThreshold int       `json:"optimal_parallel_threshold"`
	OptimalFFTThreshold      int       `json:"optimal_fft_threshold"`
	OptimalStrassenThreshold int       `json:"optimal_strassen_threshold"`
	CalibratedAt             time.Time `json:"calibrated_at"`
	Confidence               float64   `json:"confidence"`
}

// ReadHomeCalibration reads the constant read-only path ~/.fibcalc_calibration.json
// (SEC-FS-01 exception) and evaluates its freshness against maxAge (default 168h).
func ReadHomeCalibration(maxAge time.Duration) (CalibrationProfile, error) {
	if maxAge <= 0 {
		maxAge = DefaultCalibrationMaxAge
	}
	home, err := userHomeDir()
	if err != nil {
		return CalibrationProfile{}, fmt.Errorf("fibcpu: resolve user home directory: %w", err)
	}
	path := filepath.Join(home, calibrationFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return CalibrationProfile{}, err
	}

	var raw rawFibCPUCalibration
	if err := json.Unmarshal(data, &raw); err != nil {
		return CalibrationProfile{}, fmt.Errorf("fibcpu: decode calibration profile: %w", err)
	}

	var ageHours float64
	fresh := false
	calibratedAt := ""
	if !raw.CalibratedAt.IsZero() {
		calibratedAt = raw.CalibratedAt.UTC().Format(time.RFC3339)
		age := nowFunc().Sub(raw.CalibratedAt)
		if age < 0 {
			age = 0
		}
		ageHours = age.Hours()
		fresh = age <= maxAge && raw.ProfileVersion >= currentCalibrationProfileVersion
	}

	return CalibrationProfile{
		ProfileVersion:  raw.ProfileVersion,
		CPUModel:        raw.CPUModel,
		NumCPU:          raw.NumCPU,
		CPUHeuristicKey: raw.CPUHeuristicKey,
		Confidence:      raw.Confidence,
		Fresh:           fresh,
		AgeHours:        ageHours,
		CalibratedAt:    calibratedAt,
		Thresholds: map[string]int{
			"parallel": raw.OptimalParallelThreshold,
			"fft":      raw.OptimalFFTThreshold,
			"strassen": raw.OptimalStrassenThreshold,
		},
	}, nil
}

// CalibrateOptions configures FibCPU calibration execution.
type CalibrateOptions struct {
	Mode          string
	Isolated      bool
	ProfileMaxAge string
}

// RunCalibration executes FibCPU calibration in either "calibrate" (--calibrate)
// or "auto" (--auto-calibrate) mode. In "auto" mode it always passes
// `-n 0 -algo fast -q -profile-max-age 1ns` (K07) and when isolated is true it
// confines output to `.cockpit-data/profiles/cal_<job_id>.json` so
// ~/.fibcalc_calibration.json remains strictly untouched (AC-11, RF-BE-09).
func (a *Adapter) RunCalibration(
	ctx context.Context,
	mode string,
	isolated bool,
	jobID string,
	sink adapters.EventSink,
) (config.TargetExecutionResult, error) {
	return a.Calibrate(ctx, jobID, CalibrateOptions{
		Mode:     mode,
		Isolated: isolated,
	}, sink)
}

// Calibrate executes FibCPU calibration with explicit CalibrateOptions, forwarding
// -profile-max-age whenever opts.ProfileMaxAge is non-empty.
func (a *Adapter) Calibrate(
	ctx context.Context,
	jobID string,
	opts CalibrateOptions,
	sink adapters.EventSink,
) (config.TargetExecutionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "calibrate" && mode != "auto" {
		return config.TargetExecutionResult{
			TargetID:     runner.FibCPUFast,
			Status:       "failed",
			ErrorCode:    config.ErrUsage,
			ErrorMessage: fmt.Sprintf("invalid calibration mode %q (want \"calibrate\" or \"auto\")", mode),
			ExitCode:     -1,
		}, fmt.Errorf("fibcpu: invalid calibration mode %q", mode)
	}

	binPath, ok := a.resolveBinary(runner.FibCPUFast)
	if !ok {
		return config.TargetExecutionResult{
			TargetID:         runner.FibCPUFast,
			Status:           "failed",
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     "FibCPU binary fibcalc not found",
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}, errors.New("fibcpu: fibcalc binary missing")
	}

	maxAge := strings.TrimSpace(opts.ProfileMaxAge)
	args := make([]string, 0, 14)
	if mode == "auto" {
		// K07: -auto-calibrate chains into runCalculate; always force -n 0 -algo fast -q -profile-max-age <age|1ns>.
		effectiveMaxAge := "1ns"
		if maxAge != "" {
			effectiveMaxAge = maxAge
		}
		args = append(args, "-auto-calibrate", "-n", "0", "-algo", "fast", "-q", "-profile-max-age", effectiveMaxAge)
	} else {
		args = append(args, "-calibrate", "-machine")
		if maxAge != "" {
			args = append(args, "-profile-max-age", maxAge)
		}
	}

	var profileFileID string
	if opts.Isolated {
		if a.fs == nil {
			return config.TargetExecutionResult{
				TargetID:     runner.FibCPUFast,
				Status:       "failed",
				ErrorCode:    config.ErrConfig,
				ErrorMessage: "FileStore required for isolated calibration profile",
				ExitCode:     -1,
			}, errors.New("fibcpu: nil FileStore for isolated calibration")
		}
		safeID := sanitizeJobIDSegment(jobID)
		profileFileID = "cal_" + safeID + ".json"
		if err := fibcapi.ValidateFileID(profileFileID); err != nil {
			return config.TargetExecutionResult{
				TargetID:     runner.FibCPUFast,
				Status:       "failed",
				ErrorCode:    config.ErrUsage,
				ErrorMessage: err.Error(),
				ExitCode:     -1,
			}, err
		}
		args = append(args, "-calibration-profile", filepath.Join(a.fs.ProfilesDir(), profileFileID))
	}

	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        args,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(binPath, args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       runner.FibCPUFast,
		"command_preview": cmdPreview,
		"started_at":      nowFunc().UTC().Format(time.RFC3339),
	})

	lineWriter := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		publishEvent(sink, jobID, "target.log", map[string]any{
			"job_id":    jobID,
			"target_id": runner.FibCPUFast,
			"stream":    "stderr",
			"line":      proc.RedactSecrets(line),
			"level":     "info",
		})
	})

	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(io.Discard, r)
			return nil
		},
		func(r io.Reader) error {
			_, _ = io.Copy(lineWriter, r)
			lineWriter.Flush()
			return nil
		},
	)

	wallMS := float64(execRes.Duration.Microseconds()) / 1000.0
	res := config.TargetExecutionResult{
		TargetID:       runner.FibCPUFast,
		ExitCode:       execRes.ExitCode,
		CommandPreview: cmdPreview,
		BinaryStale:    a.isTargetStale(runner.FibCPUFast),
		WallMS:         wallMS,
		CUDelta:        0,
	}

	if execRes.Canceled {
		res.Status = "canceled"
		res.ErrorCode = config.ErrCanceled
		res.ErrorMessage = "calibration canceled"
		return res, runErr
	}
	if execRes.TimedOut {
		res.Status = "timed_out"
		res.ErrorCode = config.ErrTimeout
		res.ErrorMessage = "calibration timed out"
		return res, runErr
	}
	if runErr != nil || execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPU, execRes.ExitCode, execRes.StderrTail, "calibrate")
		res.Status = "failed"
		res.ErrorCode = norm.Code
		res.ErrorMessage = norm.Message
		res.SuggestedActions = norm.SuggestedActions
		res.StderrExcerpt = norm.StderrExcerpt
		return res, runErr
	}

	res.Status = "succeeded"
	return res, nil
}
