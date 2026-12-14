package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Tier controls the scale of high-value tests via FIB_TEST_TIER.
type Tier string

const (
	TierStandard Tier = "standard"
	TierHigh     Tier = "high"
	TierExtreme  Tier = "extreme"
	TierUltra    Tier = "ultra"
)

func tierRank(t Tier) int {
	switch t {
	case TierUltra:
		return 4
	case TierExtreme:
		return 3
	case TierHigh:
		return 2
	default:
		return 1
	}
}

// ParseTier parses a tier name case-insensitively, defaulting to TierStandard for
// empty or unrecognized values.
func ParseTier(raw string) Tier {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(TierHigh):
		return TierHigh
	case string(TierExtreme):
		return TierExtreme
	case string(TierUltra):
		return TierUltra
	default:
		return TierStandard
	}
}

// CurrentTier reads FIB_TEST_TIER from the environment (default TierStandard).
func CurrentTier() Tier {
	return ParseTier(os.Getenv("FIB_TEST_TIER"))
}

// TierAtLeast reports whether CurrentTier() is at least min.
func TierAtLeast(min Tier) bool {
	return tierRank(CurrentTier()) >= tierRank(min)
}

// ReportRow captures one structured measurement or verification result for reporting.
type ReportRow struct {
	Test         string  `json:"test"`
	Target       string  `json:"target"`
	N            uint64  `json:"n"`
	Bitlen       uint64  `json:"bitlen"`
	SHA256Prefix string  `json:"sha256_prefix"`
	Sci          string  `json:"sci,omitempty"`
	DurationMS   float64 `json:"duration_ms"`
	Status       string  `json:"status"`
}

// ReportRecorder collects ReportRows concurrently and can flush them as JSON and Markdown.
type ReportRecorder struct {
	mu   sync.Mutex
	rows []ReportRow
}

// NewReportRecorder creates an empty thread-safe ReportRecorder.
func NewReportRecorder() *ReportRecorder {
	return &ReportRecorder{}
}

// Record appends a row to the recorder.
func (r *ReportRecorder) Record(row ReportRow) {
	if r == nil {
		return
	}
	if len(row.SHA256Prefix) > 16 {
		row.SHA256Prefix = row.SHA256Prefix[:16]
	}
	r.mu.Lock()
	r.rows = append(r.rows, row)
	r.mu.Unlock()
}

// Rows returns a snapshot copy of all recorded rows.
func (r *ReportRecorder) Rows() []ReportRow {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ReportRow, len(r.rows))
	copy(out, r.rows)
	return out
}

// WriteJSON writes all recorded rows as pretty-printed JSON.
func (r *ReportRecorder) WriteJSON(w io.Writer) error {
	rows := r.Rows()
	if rows == nil {
		rows = []ReportRow{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(rows)
}

// WriteMarkdown writes all recorded rows as a GitHub-flavored Markdown table.
func (r *ReportRecorder) WriteMarkdown(w io.Writer) error {
	rows := r.Rows()
	if _, err := io.WriteString(w, "| Test | Target | N | Bitlen | SHA256 | Sci | Duration (ms) | Status |\n"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "| --- | --- | ---: | ---: | --- | --- | ---: | --- |\n"); err != nil {
		return err
	}
	for _, row := range rows {
		sha := row.SHA256Prefix
		if sha == "" {
			sha = "-"
		} else {
			sha = "`" + sha + "`"
		}
		sci := row.Sci
		if sci == "" {
			sci = "-"
		}
		if _, err := fmt.Fprintf(
			w,
			"| %s | %s | %d | %d | %s | %s | %.3f | %s |\n",
			escapeMDCell(row.Test),
			escapeMDCell(row.Target),
			row.N,
			row.Bitlen,
			sha,
			escapeMDCell(sci),
			row.DurationMS,
			escapeMDCell(row.Status),
		); err != nil {
			return err
		}
	}
	return nil
}

// Flush writes the report to the path configured in FIB_REPORT_PATH (no-op if unset).
// If FIB_REPORT_PATH ends with ".md", Markdown is written there and JSON to the sibling ".json" path;
// otherwise JSON is written to FIB_REPORT_PATH (or ".json" if no extension) and Markdown to the sibling ".md" path.
func (r *ReportRecorder) Flush() error {
	path := strings.TrimSpace(os.Getenv("FIB_REPORT_PATH"))
	if path == "" {
		return nil
	}
	return r.FlushTo(path)
}

// FlushTo writes both JSON and Markdown report files derived from path.
func (r *ReportRecorder) FlushTo(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(path))
	var jsonPath, mdPath string
	switch ext {
	case ".json":
		jsonPath = path
		mdPath = strings.TrimSuffix(path, filepath.Ext(path)) + ".md"
	case ".md":
		mdPath = path
		jsonPath = strings.TrimSuffix(path, filepath.Ext(path)) + ".json"
	default:
		jsonPath = path + ".json"
		mdPath = path + ".md"
	}

	if err := os.MkdirAll(filepath.Dir(jsonPath), 0o755); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	if err := writeReportFile(jsonPath, r.WriteJSON); err != nil {
		return fmt.Errorf("write JSON report %s: %w", jsonPath, err)
	}
	if err := writeReportFile(mdPath, r.WriteMarkdown); err != nil {
		return fmt.Errorf("write Markdown report %s: %w", mdPath, err)
	}
	return nil
}

func writeReportFile(path string, fn func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if wErr := fn(f); wErr != nil {
		_ = f.Close()
		return wErr
	}
	return f.Close()
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "|", `\|`)
}
