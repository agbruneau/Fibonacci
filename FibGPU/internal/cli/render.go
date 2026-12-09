package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// SchemaVersion is the JSON output schema version (v2: binary-only FIBC + O(1) sci).
const SchemaVersion = 2

// RunResult represents the output payload for fibgpu run.
type RunResult struct {
	SchemaVersion        int      `json:"schema_version"`
	N                    uint64   `json:"n"`
	Engine               string   `json:"engine"`
	Target               string   `json:"target"`
	Accelerator          string   `json:"accelerator"`
	Bitlen               uint64   `json:"bitlen"`
	NumLimbs             uint64   `json:"num_limbs"`
	SHA256               string   `json:"sha256"`
	Sci                  string   `json:"sci"`
	MaxROE               *float64 `json:"max_roe"`
	Verified             bool     `json:"verified"`
	ChallengePrimesCount int      `json:"challenge_primes_count"`
	CassiniOK            bool     `json:"cassini_ok"`
	DoublingOK           bool     `json:"doubling_ok"`
	FibCPUCrossCheck     *bool    `json:"fibcpu_cross_check"`
	ComputeMS            float64  `json:"compute_ms"`
	VerifyMS             float64  `json:"verify_ms"`
	WallMS               float64  `json:"wall_ms"`
	CUDelta              float64  `json:"cu_delta"`
}

// ListResult represents the summary output payload for fibgpu list.
type ListResult struct {
	SchemaVersion int     `json:"schema_version"`
	Engine        string  `json:"engine"`
	Target        string  `json:"target"`
	Mode          string  `json:"mode"`
	Format        string  `json:"format"`
	Precision     int     `json:"precision,omitempty"`
	Count         uint64  `json:"count"`
	FirstN        uint64  `json:"first_n"`
	LastN         uint64  `json:"last_n"`
	LastBitlen    uint64  `json:"last_bitlen"`
	LastSci       string  `json:"last_sci,omitempty"`
	TotalBits     uint64  `json:"total_bits"`
	ExportBin     string  `json:"export_bin,omitempty"`
	ComputeMS     float64 `json:"compute_ms"`
	WallMS        float64 `json:"wall_ms"`
}

// VerifyResult represents the output payload for fibgpu verify.
type VerifyResult struct {
	SchemaVersion        int     `json:"schema_version"`
	File                 string  `json:"file"`
	N                    uint64  `json:"n"`
	Bitlen               uint64  `json:"bitlen"`
	NumLimbs             uint64  `json:"num_limbs"`
	SHA256               string  `json:"sha256"`
	Sci                  string  `json:"sci"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool   `json:"fibcpu_cross_check"`
	ParityOK             *bool   `json:"parity_ok"`
	VerifyMS             float64 `json:"verify_ms"`
}

// BenchStats holds summary statistics for a series of benchmark measurements.
type BenchStats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

// BenchEntry holds benchmark measurements for a single N value.
type BenchEntry struct {
	N         uint64     `json:"n"`
	Verified  bool       `json:"verified"`
	ComputeMS BenchStats `json:"compute_ms"`
	WallMS    BenchStats `json:"wall_ms"`
}

// BenchResult represents the output payload for fibgpu bench.
type BenchResult struct {
	SchemaVersion int          `json:"schema_version"`
	Engine        string       `json:"engine"`
	Target        string       `json:"target"`
	Accelerator   string       `json:"accelerator"`
	Warmup        int          `json:"warmup"`
	Runs          int          `json:"runs"`
	CUBefore      *float64     `json:"cu_before"`
	CUAfter       *float64     `json:"cu_after"`
	CUDelta       float64      `json:"cu_delta"`
	Results       []BenchEntry `json:"results"`
}

// ColabSession describes an active or orphan Colab runtime session.
type ColabSession struct {
	Name        string `json:"name"`
	Accelerator string `json:"accelerator"`
	Orphan      bool   `json:"orphan"`
}

// ColabStatusResult represents the output payload for fibgpu colab status.
type ColabStatusResult struct {
	SchemaVersion int            `json:"schema_version"`
	Action        string         `json:"action"`
	Sessions      []ColabSession `json:"sessions"`
}

// ColabUsageResult represents the output payload for fibgpu colab usage.
type ColabUsageResult struct {
	SchemaVersion     int     `json:"schema_version"`
	Action            string  `json:"action"`
	CUBalance         float64 `json:"cu_balance"`
	CURatePerHour     float64 `json:"cu_rate_per_hour"`
	ActiveAssignments int     `json:"active_assignments"`
}

// ColabStopAllResult represents the output payload for fibgpu colab stop-all.
type ColabStopAllResult struct {
	SchemaVersion int      `json:"schema_version"`
	Action        string   `json:"action"`
	Stopped       []string `json:"stopped"`
	Remaining     []string `json:"remaining"`
}

// DoctorCheck describes one check performed by fibgpu colab doctor.
type DoctorCheck struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ColabDoctorResult represents the output payload for fibgpu colab doctor.
type ColabDoctorResult struct {
	SchemaVersion int           `json:"schema_version"`
	Action        string        `json:"action"`
	Checks        []DoctorCheck `json:"checks"`
}

// RenderError writes a single fatal error line to stderr, ignoring write failures (e.g. closed fd 2).
func RenderError(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "fibgpu: %s\n", sanitizeSingleLineASCII(msg))
}

// RenderWarning writes a single warning line to stderr, ignoring write failures.
func RenderWarning(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "[fibgpu] warning: %s\n", sanitizeSingleLineASCII(msg))
}

// RenderProgress writes a single progress line to stderr, ignoring write failures.
func RenderProgress(errOut io.Writer, msg string) {
	if errOut == nil {
		return
	}
	_, _ = fmt.Fprintf(errOut, "[fibgpu] %s\n", sanitizeSingleLineASCII(msg))
}

// RenderRun writes a RunResult in JSON or deterministic LF key=value format.
func RenderRun(out io.Writer, res RunResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	if res.CUDelta < 0 {
		res.CUDelta = 0
	}
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "n=%d\n", res.N)
	fmt.Fprintf(&buf, "engine=%s\n", sanitizeSingleLineASCII(res.Engine))
	fmt.Fprintf(&buf, "target=%s\n", sanitizeSingleLineASCII(res.Target))
	fmt.Fprintf(&buf, "accelerator=%s\n", sanitizeSingleLineASCII(res.Accelerator))
	fmt.Fprintf(&buf, "verified=%t\n", res.Verified)
	fmt.Fprintf(&buf, "bitlen=%d\n", res.Bitlen)
	fmt.Fprintf(&buf, "num_limbs=%d\n", res.NumLimbs)
	fmt.Fprintf(&buf, "sha256=%s\n", sanitizeSingleLineASCII(res.SHA256))
	fmt.Fprintf(&buf, "sci=%s\n", sanitizeSingleLineASCII(res.Sci))
	fmt.Fprintf(&buf, "max_roe=%s\n", formatFloatPtr(res.MaxROE))
	fmt.Fprintf(&buf, "cassini_ok=%t\n", res.CassiniOK)
	fmt.Fprintf(&buf, "doubling_ok=%t\n", res.DoublingOK)
	fmt.Fprintf(&buf, "fibcpu_cross_check=%s\n", formatBoolPtr(res.FibCPUCrossCheck))
	fmt.Fprintf(&buf, "compute_ms=%s\n", formatFloat(res.ComputeMS))
	fmt.Fprintf(&buf, "verify_ms=%s\n", formatFloat(res.VerifyMS))
	fmt.Fprintf(&buf, "wall_ms=%s\n", formatFloat(res.WallMS))
	fmt.Fprintf(&buf, "cu_delta=%s\n", formatFloat(res.CUDelta))
	return writeASCII(out, buf.String())
}

// RenderList writes a ListResult in JSON or deterministic LF key=value format.
func RenderList(out io.Writer, res ListResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "engine=%s\n", sanitizeSingleLineASCII(res.Engine))
	fmt.Fprintf(&buf, "target=%s\n", sanitizeSingleLineASCII(res.Target))
	fmt.Fprintf(&buf, "mode=%s\n", sanitizeSingleLineASCII(res.Mode))
	fmt.Fprintf(&buf, "format=%s\n", sanitizeSingleLineASCII(res.Format))
	if res.Precision > 0 {
		fmt.Fprintf(&buf, "precision=%d\n", res.Precision)
	}
	fmt.Fprintf(&buf, "count=%d\n", res.Count)
	fmt.Fprintf(&buf, "first_n=%d\n", res.FirstN)
	fmt.Fprintf(&buf, "last_n=%d\n", res.LastN)
	fmt.Fprintf(&buf, "last_bitlen=%d\n", res.LastBitlen)
	if res.LastSci != "" {
		fmt.Fprintf(&buf, "last_sci=%s\n", sanitizeSingleLineASCII(res.LastSci))
	}
	fmt.Fprintf(&buf, "total_bits=%d\n", res.TotalBits)
	if res.ExportBin != "" {
		fmt.Fprintf(&buf, "export_bin=%s\n", sanitizeSingleLineASCII(res.ExportBin))
	}
	fmt.Fprintf(&buf, "compute_ms=%s\n", formatFloat(res.ComputeMS))
	fmt.Fprintf(&buf, "wall_ms=%s\n", formatFloat(res.WallMS))
	return writeASCII(out, buf.String())
}

// RenderVerify writes a VerifyResult in JSON or deterministic LF key=value format.
func RenderVerify(out io.Writer, res VerifyResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "file=%s\n", sanitizeSingleLineASCII(res.File))
	fmt.Fprintf(&buf, "n=%d\n", res.N)
	fmt.Fprintf(&buf, "bitlen=%d\n", res.Bitlen)
	fmt.Fprintf(&buf, "num_limbs=%d\n", res.NumLimbs)
	fmt.Fprintf(&buf, "sha256=%s\n", sanitizeSingleLineASCII(res.SHA256))
	fmt.Fprintf(&buf, "sci=%s\n", sanitizeSingleLineASCII(res.Sci))
	fmt.Fprintf(&buf, "verified=%t\n", res.Verified)
	fmt.Fprintf(&buf, "challenge_primes_count=%d\n", res.ChallengePrimesCount)
	fmt.Fprintf(&buf, "fibcpu_cross_check=%s\n", formatBoolPtr(res.FibCPUCrossCheck))
	fmt.Fprintf(&buf, "parity_ok=%s\n", formatBoolPtr(res.ParityOK))
	fmt.Fprintf(&buf, "verify_ms=%s\n", formatFloat(res.VerifyMS))
	return writeASCII(out, buf.String())
}

// RenderBench writes a BenchResult in JSON or deterministic LF key=value format.
func RenderBench(out io.Writer, res BenchResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	if res.CUDelta < 0 {
		res.CUDelta = 0
	}
	if res.Results == nil {
		res.Results = []BenchEntry{}
	}
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "engine=%s\n", sanitizeSingleLineASCII(res.Engine))
	fmt.Fprintf(&buf, "target=%s\n", sanitizeSingleLineASCII(res.Target))
	fmt.Fprintf(&buf, "accelerator=%s\n", sanitizeSingleLineASCII(res.Accelerator))
	fmt.Fprintf(&buf, "warmup=%d\n", res.Warmup)
	fmt.Fprintf(&buf, "runs=%d\n", res.Runs)
	fmt.Fprintf(&buf, "cu_before=%s\n", formatFloatPtr(res.CUBefore))
	fmt.Fprintf(&buf, "cu_after=%s\n", formatFloatPtr(res.CUAfter))
	fmt.Fprintf(&buf, "cu_delta=%s\n", formatFloat(res.CUDelta))
	for _, entry := range res.Results {
		fmt.Fprintf(&buf,
			"n=%d verified=%t compute_ms_min=%s compute_ms_median=%s compute_ms_p95=%s compute_ms_max=%s "+
				"wall_ms_min=%s wall_ms_median=%s wall_ms_p95=%s wall_ms_max=%s\n",
			entry.N,
			entry.Verified,
			formatFloat(entry.ComputeMS.Min),
			formatFloat(entry.ComputeMS.Median),
			formatFloat(entry.ComputeMS.P95),
			formatFloat(entry.ComputeMS.Max),
			formatFloat(entry.WallMS.Min),
			formatFloat(entry.WallMS.Median),
			formatFloat(entry.WallMS.P95),
			formatFloat(entry.WallMS.Max),
		)
	}
	return writeASCII(out, buf.String())
}

// RenderColabStatus writes a ColabStatusResult in JSON or deterministic LF key=value format.
func RenderColabStatus(out io.Writer, res ColabStatusResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	res.Action = ColabActionStatus
	if res.Sessions == nil {
		res.Sessions = []ColabSession{}
	}
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	buf.WriteString("action=status\n")
	fmt.Fprintf(&buf, "sessions=%d\n", len(res.Sessions))
	for _, s := range res.Sessions {
		fmt.Fprintf(&buf, "session=%s accelerator=%s orphan=%t\n",
			sanitizeSingleLineASCII(s.Name),
			sanitizeSingleLineASCII(s.Accelerator),
			s.Orphan,
		)
	}
	return writeASCII(out, buf.String())
}

// RenderColabUsage writes a ColabUsageResult in JSON or deterministic LF key=value format.
func RenderColabUsage(out io.Writer, res ColabUsageResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	res.Action = ColabActionUsage
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	buf.WriteString("action=usage\n")
	fmt.Fprintf(&buf, "cu_balance=%s\n", formatFloat(res.CUBalance))
	fmt.Fprintf(&buf, "cu_rate_per_hour=%s\n", formatFloat(res.CURatePerHour))
	fmt.Fprintf(&buf, "active_assignments=%d\n", res.ActiveAssignments)
	return writeASCII(out, buf.String())
}

// RenderColabStopAll writes a ColabStopAllResult in JSON or deterministic LF key=value format.
func RenderColabStopAll(out io.Writer, res ColabStopAllResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	res.Action = ColabActionStopAll
	if res.Stopped == nil {
		res.Stopped = []string{}
	}
	if res.Remaining == nil {
		res.Remaining = []string{}
	}
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	buf.WriteString("action=stop-all\n")
	fmt.Fprintf(&buf, "stopped=%s\n", sanitizeSingleLineASCII(strings.Join(res.Stopped, ",")))
	fmt.Fprintf(&buf, "remaining=%s\n", sanitizeSingleLineASCII(strings.Join(res.Remaining, ",")))
	return writeASCII(out, buf.String())
}

// RenderColabDoctor writes a ColabDoctorResult in JSON or deterministic LF key=value format.
func RenderColabDoctor(out io.Writer, res ColabDoctorResult, asJSON bool) error {
	res.SchemaVersion = SchemaVersion
	res.Action = ColabActionDoctor
	if res.Checks == nil {
		res.Checks = []DoctorCheck{}
	}
	if asJSON {
		return writeJSONLine(out, res)
	}
	var buf strings.Builder
	for _, c := range res.Checks {
		fmt.Fprintf(&buf, "check=%s ok=%t detail=%s\n",
			sanitizeSingleLineASCII(c.ID),
			c.OK,
			sanitizeSingleLineASCII(c.Detail),
		)
	}
	return writeASCII(out, buf.String())
}

func writeJSONLine(out io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return writeASCII(out, escapeJSONNonASCII(buf.String()))
}

// escapeJSONNonASCII replaces non-ASCII runes inside JSON string literals with lossless
// \uXXXX (or UTF-16 surrogate pair) escapes so stdout remains strictly 7-bit ASCII LF-only.
func escapeJSONNonASCII(s string) string {
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			hasNonASCII = true
			break
		}
	}
	if !hasNonASCII {
		return s
	}
	var buf strings.Builder
	buf.Grow(len(s) + 16)
	for _, r := range s {
		switch {
		case r < 0x80:
			buf.WriteByte(byte(r))
		case r <= 0xFFFF:
			fmt.Fprintf(&buf, "\\u%04x", r)
		default:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&buf, "\\u%04x\\u%04x", r1, r2)
		}
	}
	return buf.String()
}

func writeASCII(out io.Writer, s string) error {
	if out == nil {
		return nil
	}
	clean := strings.ReplaceAll(s, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	_, err := io.WriteString(out, toPrintableASCIIPreservingLF(clean))
	return err
}

func toPrintableASCIIPreservingLF(s string) string {
	var buf strings.Builder
	buf.Grow(len(s))
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b == '\n' || (b >= 0x20 && b <= 0x7e):
			buf.WriteByte(b)
		case b == '\t':
			buf.WriteByte(' ')
		default:
			buf.WriteByte('?')
		}
	}
	return buf.String()
}

func sanitizeSingleLineASCII(s string) string {
	trimmed := strings.TrimSpace(s)
	var buf strings.Builder
	buf.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		switch {
		case b == '\r' || b == '\n' || b == '\t':
			buf.WriteByte(' ')
		case b >= 0x20 && b <= 0x7e:
			buf.WriteByte(b)
		default:
			buf.WriteByte('?')
		}
	}
	return buf.String()
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatFloatPtr(p *float64) string {
	if p == nil {
		return "null"
	}
	return formatFloat(*p)
}

func formatBoolPtr(p *bool) string {
	if p == nil {
		return "null"
	}
	return strconv.FormatBool(*p)
}
