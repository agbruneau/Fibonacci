package store

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// ErrInvalidExportFormat is returned when ExportHistory receives an unsupported format.
var ErrInvalidExportFormat = errors.New("invalid export format")

var historyCSVHeaders = []string{
	"job_id",
	"kind",
	"job_state",
	"created_at",
	"finished_at",
	"n",
	"target_id",
	"target_status",
	"error_code",
	"compute_ms",
	"compute_ms_includes_io",
	"verify_ms",
	"wall_ms",
	"bitlen",
	"num_limbs",
	"sha256",
	"sci",
	"cu_delta",
	"parity_unanimous",
	"command_preview",
}

// ExportHistory serializes jobs into w in "json", "csv" (RFC 4180), or "md" (ReportRecorder-compatible
// Markdown table plus equivalent CLI commands, FR-HIST-03).
func ExportHistory(w io.Writer, jobs []config.JobRecord, format string) error {
	if w == nil {
		return errors.New("store: export writer must not be nil")
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return exportHistoryJSON(w, jobs)
	case "csv":
		return exportHistoryCSV(w, jobs)
	case "md":
		return exportHistoryMarkdown(w, jobs)
	default:
		return fmt.Errorf("%w: %q (expected json, csv, or md)", ErrInvalidExportFormat, format)
	}
}

// BuildReportRecorder populates a tests/runner.ReportRecorder from a slice of JobRecord entries.
func BuildReportRecorder(jobs []config.JobRecord) *runner.ReportRecorder {
	rec := runner.NewReportRecorder()
	for _, job := range jobs {
		n, _ := extractJobN(job)
		testName := job.ID
		if job.Kind != "" {
			testName = job.Kind + ":" + job.ID
		}

		if len(job.Results) == 0 {
			rec.Record(runner.ReportRow{
				Test:   testName,
				Target: "-",
				N:      n,
				Status: job.State,
			})
			continue
		}

		for _, res := range job.Results {
			target := string(res.TargetID)
			if target == "" {
				target = "-"
			}
			bitlen, _ := strconv.ParseUint(res.Bitlen, 10, 64)
			durationMS := res.WallMS
			if res.ComputeMS != nil {
				durationMS = *res.ComputeMS
			}
			status := res.Status
			if status == "" {
				status = job.State
			}
			if res.ErrorCode != "" {
				status = fmt.Sprintf("%s (%s)", status, res.ErrorCode)
			}

			rec.Record(runner.ReportRow{
				Test:         testName,
				Target:       target,
				N:            n,
				Bitlen:       bitlen,
				SHA256Prefix: res.SHA256,
				Sci:          res.Sci,
				DurationMS:   durationMS,
				Status:       status,
			})
		}
	}
	return rec
}

func exportHistoryJSON(w io.Writer, jobs []config.JobRecord) error {
	sanitized := make([]config.JobRecord, 0, len(jobs))
	for _, job := range jobs {
		cp := cloneJobRecord(job)
		stripDecimalPreview(&cp)
		sanitized = append(sanitized, cp)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(sanitized)
}

func exportHistoryCSV(w io.Writer, jobs []config.JobRecord) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(historyCSVHeaders); err != nil {
		return fmt.Errorf("store: write csv header: %w", err)
	}

	for _, job := range jobs {
		nStr := ""
		if n, ok := extractJobN(job); ok {
			nStr = config.FormatUint64Decimal(n)
		}
		parityStr := ""
		if job.Parity != nil && job.Parity.Evaluated {
			parityStr = strconv.FormatBool(job.Parity.Unanimous)
		}

		if len(job.Results) == 0 {
			row := []string{
				job.ID,
				job.Kind,
				job.State,
				job.CreatedAt,
				job.FinishedAt,
				nStr,
				"",
				"",
				"",
				"",
				"",
				"",
				"",
				"",
				"",
				"",
				"",
				strconv.FormatFloat(job.TotalCUDelta, 'f', 4, 64),
				parityStr,
				"",
			}
			if err := cw.Write(row); err != nil {
				return fmt.Errorf("store: write csv job row: %w", err)
			}
			continue
		}

		for _, res := range job.Results {
			computeStr := ""
			if res.ComputeMS != nil {
				computeStr = strconv.FormatFloat(*res.ComputeMS, 'f', 3, 64)
			}
			verifyStr := ""
			if res.VerifyMS != nil {
				verifyStr = strconv.FormatFloat(*res.VerifyMS, 'f', 3, 64)
			}

			row := []string{
				job.ID,
				job.Kind,
				job.State,
				job.CreatedAt,
				job.FinishedAt,
				nStr,
				string(res.TargetID),
				res.Status,
				string(res.ErrorCode),
				computeStr,
				strconv.FormatBool(res.ComputeMSIncludesIO),
				verifyStr,
				strconv.FormatFloat(res.WallMS, 'f', 3, 64),
				res.Bitlen,
				res.NumLimbs,
				res.SHA256,
				res.Sci,
				strconv.FormatFloat(res.CUDelta, 'f', 4, 64),
				parityStr,
				res.CommandPreview,
			}
			if err := cw.Write(row); err != nil {
				return fmt.Errorf("store: write csv target row: %w", err)
			}
		}
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("store: flush csv export: %w", err)
	}
	return nil
}

func exportHistoryMarkdown(w io.Writer, jobs []config.JobRecord) error {
	rec := BuildReportRecorder(jobs)
	if err := rec.WriteMarkdown(w); err != nil {
		return fmt.Errorf("store: write markdown table: %w", err)
	}

	type cmdLine struct {
		jobID  string
		target string
		cmd    string
	}
	var cmds []cmdLine
	for _, job := range jobs {
		for _, res := range job.Results {
			cmd := strings.TrimSpace(res.CommandPreview)
			if cmd == "" {
				continue
			}
			target := string(res.TargetID)
			if target == "" {
				target = "-"
			}
			cmds = append(cmds, cmdLine{
				jobID:  job.ID,
				target: target,
				cmd:    sanitizeInlineCommand(cmd),
			})
		}
	}

	if len(cmds) > 0 {
		if _, err := io.WriteString(w, "\n## Equivalent CLI Commands\n\n"); err != nil {
			return fmt.Errorf("store: write markdown commands header: %w", err)
		}
		for _, c := range cmds {
			if _, err := fmt.Fprintf(w, "- `%s` (`%s`): `` %s ``\n", c.jobID, c.target, c.cmd); err != nil {
				return fmt.Errorf("store: write markdown command line: %w", err)
			}
		}
	}
	return nil
}

func sanitizeInlineCommand(cmd string) string {
	cmd = strings.ReplaceAll(cmd, "\r\n", " ")
	cmd = strings.ReplaceAll(cmd, "\n", " ")
	cmd = strings.ReplaceAll(cmd, "\r", " ")
	cmd = strings.ReplaceAll(cmd, "`", "'")
	return cmd
}
