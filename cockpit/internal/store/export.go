package store

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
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
	"compute_ms_p95",
	"warmup",
	"runs",
	"host_os",
	"host_arch",
	"cpu_model",
	"cpu_cores",
	"ram_gib",
	"gpu_name",
	"gpu_vram_mib",
	"git_commit",
	"git_dirty",
	"stale_targets",
	"toolchains",
}

// ExportHistory serializes jobs into w in "json", "csv" (RFC 4180), or "md" (ReportRecorder-compatible
// Markdown table plus benchmark campaign tables, environment provenance, and equivalent CLI commands).
func ExportHistory(w io.Writer, jobs []config.JobRecord, format string) error {
	return ExportHistoryWithCampaigns(w, jobs, nil, format)
}

// ExportHistoryWithCampaigns serializes jobs enriched with optional persisted benchmark campaigns
// (keyed by job_id) into w in "json", "csv", or "md" format.
func ExportHistoryWithCampaigns(
	w io.Writer,
	jobs []config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
	format string,
) error {
	if w == nil {
		return errors.New("store: export writer must not be nil")
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return exportHistoryJSON(w, jobs, campaigns)
	case "csv":
		return exportHistoryCSV(w, jobs, campaigns)
	case "md":
		return exportHistoryMarkdown(w, jobs, campaigns)
	default:
		return fmt.Errorf("%w: %q (expected json, csv, or md)", ErrInvalidExportFormat, format)
	}
}

// BuildReportRecorder populates a tests/runner.ReportRecorder from a slice of JobRecord entries.
func BuildReportRecorder(jobs []config.JobRecord) *runner.ReportRecorder {
	return BuildReportRecorderWithCampaigns(jobs, nil)
}

// BuildReportRecorderWithCampaigns populates a tests/runner.ReportRecorder from jobs,
// expanding benchmark campaigns into per-(scale, target) rows instead of empty "-" rows.
func BuildReportRecorderWithCampaigns(
	jobs []config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
) *runner.ReportRecorder {
	rec := runner.NewReportRecorder()
	for _, job := range jobs {
		n, _ := extractJobN(job)
		testName := job.ID
		if job.Kind != "" {
			testName = job.Kind + ":" + job.ID
		}

		if len(job.Results) == 0 {
			if camp, ok := resolveCampaignForJob(job, campaigns); ok && campaignHasEntries(camp) {
				for _, sc := range camp.Scales {
					scaleN, _ := strconv.ParseUint(sc.N, 10, 64)
					sha := ""
					parityLabel := formatParityLabel(sc.Parity, job.Parity)
					if sc.Parity != nil && sc.Parity.Evaluated && sc.Parity.Unanimous && sc.Parity.Mode == "sha256" {
						sha = sc.Parity.Value
					}
					for _, entry := range sc.Entries {
						target := string(entry.TargetID)
						if target == "" {
							target = "-"
						}
						durationMS := entry.WallMS.Median
						if entry.ComputeMS != nil {
							durationMS = entry.ComputeMS.Median
						}
						status := job.State
						if status == "" {
							status = config.JobStateSucceeded
						}
						if parityLabel != "" {
							status = fmt.Sprintf("%s (parity=%s)", status, parityLabel)
						}
						rec.Record(runner.ReportRow{
							Test:         testName,
							Target:       target,
							N:            scaleN,
							SHA256Prefix: sha,
							DurationMS:   durationMS,
							Status:       status,
						})
					}
				}
				continue
			}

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

func resolveCampaignForJob(
	job config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
) (config.BenchmarkCampaignResult, bool) {
	if campaigns != nil {
		if camp, ok := campaigns[job.ID]; ok {
			if camp.EnvProvenance == nil && job.EnvProvenance != nil {
				camp.EnvProvenance = config.CloneEnvProvenance(job.EnvProvenance)
			}
			return camp, true
		}
	}
	if job.ExtraKind == config.ExtraKindBenchmarkCampaign && len(job.ExtraResult) > 0 {
		var camp config.BenchmarkCampaignResult
		if err := json.Unmarshal(job.ExtraResult, &camp); err == nil {
			if camp.JobID == "" {
				camp.JobID = job.ID
			}
			if camp.EnvProvenance == nil && job.EnvProvenance != nil {
				camp.EnvProvenance = config.CloneEnvProvenance(job.EnvProvenance)
			}
			return camp, true
		}
	}
	return config.BenchmarkCampaignResult{}, false
}

func campaignHasEntries(c config.BenchmarkCampaignResult) bool {
	for _, sc := range c.Scales {
		if len(sc.Entries) > 0 {
			return true
		}
	}
	return false
}

func effectiveEnvProvenance(job config.JobRecord, camp *config.BenchmarkCampaignResult) *config.EnvProvenance {
	if job.EnvProvenance != nil {
		return job.EnvProvenance
	}
	if camp != nil && camp.EnvProvenance != nil {
		return camp.EnvProvenance
	}
	gitCommit := job.GitCommit
	gitDirty := job.GitDirty
	if gitCommit == "" && camp != nil {
		gitCommit = camp.GitCommit
		gitDirty = camp.GitDirty
	}
	if gitCommit != "" || gitDirty {
		return &config.EnvProvenance{
			GitCommit: gitCommit,
			GitDirty:  gitDirty,
		}
	}
	return nil
}

func formatParityBool(scaleParity, jobParity *config.ParityResult) string {
	if scaleParity != nil && scaleParity.Evaluated {
		return strconv.FormatBool(scaleParity.Unanimous)
	}
	if jobParity != nil && jobParity.Evaluated {
		return strconv.FormatBool(jobParity.Unanimous)
	}
	return ""
}

func formatParityLabel(scaleParity, jobParity *config.ParityResult) string {
	p := scaleParity
	if p == nil || !p.Evaluated {
		p = jobParity
	}
	if p == nil || !p.Evaluated {
		return ""
	}
	if p.Unanimous {
		return "ok"
	}
	return "mismatch"
}

func formatToolchainsKV(tc map[string]string) string {
	if len(tc) == 0 {
		return ""
	}
	keys := make([]string, 0, len(tc))
	for k := range tc {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+tc[k])
	}
	return strings.Join(parts, "; ")
}

func provenanceCSVFields(prov *config.EnvProvenance) []string {
	if prov == nil {
		return []string{"", "", "", "", "", "", "", "", "", "", ""}
	}
	coresStr := ""
	if prov.CPUCores > 0 {
		coresStr = strconv.Itoa(prov.CPUCores)
	}
	ramStr := ""
	if prov.RAMGiB > 0 {
		ramStr = strconv.FormatFloat(prov.RAMGiB, 'f', 2, 64)
	}
	vramStr := ""
	if prov.GPUVRAMMiB > 0 {
		vramStr = strconv.Itoa(prov.GPUVRAMMiB)
	}
	dirtyStr := ""
	if prov.GitCommit != "" || prov.GitDirty {
		dirtyStr = strconv.FormatBool(prov.GitDirty)
	}
	return []string{
		prov.HostOS,
		prov.HostArch,
		prov.CPUModel,
		coresStr,
		ramStr,
		prov.GPUName,
		vramStr,
		prov.GitCommit,
		dirtyStr,
		strings.Join(prov.StaleTargets, ";"),
		formatToolchainsKV(prov.Toolchains),
	}
}

func exportHistoryJSON(
	w io.Writer,
	jobs []config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
) error {
	sanitized := make([]config.JobRecord, 0, len(jobs))
	for _, job := range jobs {
		cp := cloneJobRecord(job)
		stripDecimalPreview(&cp)
		if camp, ok := resolveCampaignForJob(cp, campaigns); ok {
			if cp.EnvProvenance == nil && camp.EnvProvenance != nil {
				cp.EnvProvenance = config.CloneEnvProvenance(camp.EnvProvenance)
			}
			if camp.EnvProvenance == nil && cp.EnvProvenance != nil {
				camp.EnvProvenance = config.CloneEnvProvenance(cp.EnvProvenance)
			}
			if raw, mErr := json.Marshal(camp); mErr == nil {
				cp.ExtraKind = config.ExtraKindBenchmarkCampaign
				cp.ExtraResult = raw
			}
		}
		sanitized = append(sanitized, cp)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(sanitized)
}

func exportHistoryCSV(
	w io.Writer,
	jobs []config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(historyCSVHeaders); err != nil {
		return fmt.Errorf("store: write csv header: %w", err)
	}

	for _, job := range jobs {
		nStr := ""
		if n, ok := extractJobN(job); ok {
			nStr = config.FormatUint64Decimal(n)
		}
		parityStr := formatParityBool(nil, job.Parity)

		if len(job.Results) == 0 {
			if camp, ok := resolveCampaignForJob(job, campaigns); ok && campaignHasEntries(camp) {
				provCols := provenanceCSVFields(effectiveEnvProvenance(job, &camp))
				createdAt := job.CreatedAt
				if createdAt == "" {
					createdAt = camp.CreatedAt
				}
				warmupStr := strconv.Itoa(camp.Warmup)
				runsStr := strconv.Itoa(camp.Runs)
				for _, sc := range camp.Scales {
					scaleParityStr := formatParityBool(sc.Parity, job.Parity)
					shaStr := ""
					if sc.Parity != nil && sc.Parity.Evaluated && sc.Parity.Unanimous && sc.Parity.Mode == "sha256" {
						shaStr = sc.Parity.Value
					}
					for _, entry := range sc.Entries {
						computeMed := ""
						computeP95 := ""
						if entry.ComputeMS != nil {
							computeMed = strconv.FormatFloat(entry.ComputeMS.Median, 'f', 3, 64)
							computeP95 = strconv.FormatFloat(entry.ComputeMS.P95, 'f', 3, 64)
						}
						targetStatus := job.State
						if targetStatus == "" {
							targetStatus = config.JobStateSucceeded
						}
						row := []string{
							job.ID,
							job.Kind,
							job.State,
							createdAt,
							job.FinishedAt,
							sc.N,
							string(entry.TargetID),
							targetStatus,
							"",
							computeMed,
							strconv.FormatBool(entry.ComputeMSIncludesIO),
							"",
							strconv.FormatFloat(entry.WallMS.Median, 'f', 3, 64),
							"",
							"",
							shaStr,
							"",
							strconv.FormatFloat(entry.CUDelta, 'f', 4, 64),
							scaleParityStr,
							"",
							computeP95,
							warmupStr,
							runsStr,
						}
						row = append(row, provCols...)
						if err := cw.Write(row); err != nil {
							return fmt.Errorf("store: write csv campaign row: %w", err)
						}
					}
				}
				continue
			}

			provCols := provenanceCSVFields(effectiveEnvProvenance(job, nil))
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
				"",
				"",
				"",
			}
			row = append(row, provCols...)
			if err := cw.Write(row); err != nil {
				return fmt.Errorf("store: write csv job row: %w", err)
			}
			continue
		}

		provCols := provenanceCSVFields(effectiveEnvProvenance(job, nil))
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
				"",
				"",
				"",
			}
			row = append(row, provCols...)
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

func exportHistoryMarkdown(
	w io.Writer,
	jobs []config.JobRecord,
	campaigns map[string]config.BenchmarkCampaignResult,
) error {
	rec := BuildReportRecorderWithCampaigns(jobs, campaigns)
	if err := rec.WriteMarkdown(w); err != nil {
		return fmt.Errorf("store: write markdown table: %w", err)
	}

	// Emit detailed Benchmark Campaigns section for any benchmark job with campaign stats.
	type resolvedCamp struct {
		job  config.JobRecord
		camp config.BenchmarkCampaignResult
	}
	var resolvedCamps []resolvedCamp
	for _, job := range jobs {
		if camp, ok := resolveCampaignForJob(job, campaigns); ok && campaignHasEntries(camp) {
			resolvedCamps = append(resolvedCamps, resolvedCamp{job: job, camp: camp})
		}
	}

	if len(resolvedCamps) > 0 {
		if _, err := io.WriteString(w, "\n## Benchmark Campaigns\n\n"); err != nil {
			return fmt.Errorf("store: write markdown campaigns header: %w", err)
		}
		if _, err := io.WriteString(w, "| Job | Scale (N) | Target | Compute median (ms) | Compute p95 (ms) | Wall median (ms) | CU delta | Parity |\n| --- | ---: | --- | ---: | ---: | ---: | ---: | --- |\n"); err != nil {
			return fmt.Errorf("store: write markdown campaigns table header: %w", err)
		}
		for _, rc := range resolvedCamps {
			for _, sc := range rc.camp.Scales {
				parity := formatParityLabel(sc.Parity, rc.job.Parity)
				if parity == "" {
					parity = "-"
				}
				for _, entry := range sc.Entries {
					cMed := "-"
					cP95 := "-"
					if entry.ComputeMS != nil {
						cMed = strconv.FormatFloat(entry.ComputeMS.Median, 'f', 3, 64)
						cP95 = strconv.FormatFloat(entry.ComputeMS.P95, 'f', 3, 64)
					}
					wMed := strconv.FormatFloat(entry.WallMS.Median, 'f', 3, 64)
					cu := strconv.FormatFloat(entry.CUDelta, 'f', 4, 64)
					if _, err := fmt.Fprintf(w, "| `%s` | %s | `%s` | %s | %s | %s | %s | %s |\n",
						rc.job.ID, sc.N, entry.TargetID, cMed, cP95, wMed, cu, parity); err != nil {
						return fmt.Errorf("store: write markdown campaign row: %w", err)
					}
				}
			}
		}
	}

	// Emit Environment Provenance section whenever provenance metadata is attached.
	type provEntry struct {
		jobID string
		prov  *config.EnvProvenance
	}
	var provEntries []provEntry
	for _, job := range jobs {
		var campPtr *config.BenchmarkCampaignResult
		if camp, ok := resolveCampaignForJob(job, campaigns); ok {
			campPtr = &camp
		}
		if prov := effectiveEnvProvenance(job, campPtr); prov != nil {
			provEntries = append(provEntries, provEntry{jobID: job.ID, prov: prov})
		}
	}

	if len(provEntries) > 0 {
		if _, err := io.WriteString(w, "\n## Environment Provenance\n\n"); err != nil {
			return fmt.Errorf("store: write markdown provenance header: %w", err)
		}
		for _, pe := range provEntries {
			p := pe.prov
			if _, err := fmt.Fprintf(w, "### Job `%s`\n\n", pe.jobID); err != nil {
				return fmt.Errorf("store: write markdown provenance job header: %w", err)
			}
			if p.HostOS != "" || p.HostArch != "" {
				if _, err := fmt.Fprintf(w, "- **Host**: `%s/%s`\n", p.HostOS, p.HostArch); err != nil {
					return err
				}
			}
			if p.CPUModel != "" || p.CPUCores > 0 {
				if _, err := fmt.Fprintf(w, "- **CPU**: %s (%d cores)\n", fallbackDash(p.CPUModel), p.CPUCores); err != nil {
					return err
				}
			}
			if p.RAMGiB > 0 {
				if _, err := fmt.Fprintf(w, "- **RAM**: %.2f GiB\n", p.RAMGiB); err != nil {
					return err
				}
			}
			if p.GPUName != "" || p.GPUVRAMMiB > 0 {
				if _, err := fmt.Fprintf(w, "- **GPU**: %s (%d MiB VRAM)\n", fallbackDash(p.GPUName), p.GPUVRAMMiB); err != nil {
					return err
				}
			}
			if p.GitCommit != "" || p.GitDirty {
				dirtyTag := "clean"
				if p.GitDirty {
					dirtyTag = "dirty"
				}
				if _, err := fmt.Fprintf(w, "- **Git**: `%s` (%s)\n", fallbackDash(p.GitCommit), dirtyTag); err != nil {
					return err
				}
			}
			if len(p.StaleTargets) > 0 {
				if _, err := fmt.Fprintf(w, "- **Stale targets**: `%s`\n", strings.Join(p.StaleTargets, "`, `")); err != nil {
					return err
				}
			}
			if len(p.Toolchains) > 0 {
				if _, err := fmt.Fprintf(w, "- **Toolchains**: %s\n", formatToolchainsKV(p.Toolchains)); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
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

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func sanitizeInlineCommand(cmd string) string {
	cmd = strings.ReplaceAll(cmd, "\r\n", " ")
	cmd = strings.ReplaceAll(cmd, "\n", " ")
	cmd = strings.ReplaceAll(cmd, "\r", " ")
	cmd = strings.ReplaceAll(cmd, "`", "'")
	return cmd
}
