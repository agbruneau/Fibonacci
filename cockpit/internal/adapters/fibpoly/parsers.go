package fibpoly

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

// Certified scale mapping for FibPolyglotte/contracts/echelle.ts (FR-POLY-03).
// echelle.ts strictly requires decimal integers and rejects human suffixes like "1M" with exit 2.
var scaleLabelToDecimal = map[string]string{
	"1M":          "1000000",
	"10M":         "10000000",
	"100M":        "100000000",
	"1B":          "1000000000",
	"10B":         "10000000000",
	"1000000":     "1000000",
	"10000000":    "10000000",
	"100000000":   "100000000",
	"1000000000":  "1000000000",
	"10000000000": "10000000000",
}

var decimalToScaleLabel = map[string]string{
	"1000000":     "1M",
	"10000000":    "10M",
	"100000000":   "100M",
	"1000000000":  "1B",
	"10000000000": "10B",
}

// ConvertScaleLabels converts human scale labels ("1M", "10M", "100M", "1B", "10B")
// or already-decimal certified indices ("1000000".."10000000000") into the exact decimal
// integer strings accepted by FibPolyglotte/contracts/echelle.ts (FR-POLY-03).
func ConvertScaleLabels(labels []string) ([]string, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(labels))
	seen := make(map[string]struct{}, len(labels))
	for _, raw := range labels {
		key := strings.ToUpper(strings.TrimSpace(raw))
		dec, ok := scaleLabelToDecimal[key]
		if !ok {
			return nil, &CodedError{
				Code:    config.ErrUsage,
				Field:   "scales",
				Message: fmt.Sprintf("palier echelle non certifié %q (attendus : 1M, 10M, 100M, 1B, 10B ou 1000000..10000000000)", raw),
			}
		}
		if _, dup := seen[dec]; dup {
			continue
		}
		seen[dec] = struct{}{}
		out = append(out, dec)
	}
	return out, nil
}

// ScaleLabelForN returns the human label ("1M".."10B") for a certified decimal index, or "".
func ScaleLabelForN(n string) string {
	return decimalToScaleLabel[strings.TrimSpace(n)]
}

// --- differentiel.ts DTOs and parser ---

// DifferentielGroup represents one symmetric equivalence class of implementations
// reported by contracts/differentiel.ts. No group is marked as arbiter or reference.
type DifferentielGroup struct {
	Targets     []string `json:"targets"`
	ExitCode    *int     `json:"exit_code"`
	StdoutBytes int      `json:"stdout_bytes"`
	StdoutKind  string   `json:"stdout_kind"` // "hex" | "text"
	StdoutHead  string   `json:"stdout_head"`
	StderrHead  string   `json:"stderr_head"`
	RawPreview  string   `json:"raw_preview"`
}

// DifferentielGap represents one input on which implementations diverged into >= 2 groups.
type DifferentielGap struct {
	Dimension string              `json:"dimension"`
	Entry     string              `json:"entry"`
	Groups    []DifferentielGroup `json:"groups"`
}

// DifferentielDimensionSummary summarizes tested entries and detected gaps for one dimension.
type DifferentielDimensionSummary struct {
	Name    string `json:"name"`
	Entries int    `json:"entries"`
	Gaps    int    `json:"gaps"`
}

// DifferentielReport is the structured result parsed from contracts/differentiel.ts stdout.
type DifferentielReport struct {
	WitnessPassed bool                           `json:"witness_passed"`
	Targets       []string                       `json:"targets"`
	Source        string                         `json:"source"`
	Revision      string                         `json:"revision,omitempty"`
	RevisionSHA7  string                         `json:"revision_sha7,omitempty"`
	Gaps          []DifferentielGap              `json:"gaps"`
	Dimensions    []DifferentielDimensionSummary `json:"dimensions"`
	TotalEntries  int                            `json:"total_entries"`
	TotalGaps     int                            `json:"total_gaps"`
}

var (
	reDiffSearch   = regexp.MustCompile(`^recherche sur ((?:go|rust|ts|py)(?:, (?:go|rust|ts|py))*), (.+)$`)
	reDiffRevSrc   = regexp.MustCompile(`^révision (\S+) \(([0-9a-fA-F]+)\)$`)
	reDiffGapHdr   = regexp.MustCompile(`^écart \(([^)]+)\) : (.+)$`)
	reDiffGroup    = regexp.MustCompile(`^  ((?:go|rust|ts|py)(?:, (?:go|rust|ts|py))*)\s+(code (?:null|-?\d+), stdout \d+ o .+)$`)
	reDiffPreview  = regexp.MustCompile(`^code (null|-?\d+), stdout (\d+) o (.+)$`)
	reDiffDimSum   = regexp.MustCompile(`^(grammaire|valeurs|environnement|descripteurs) : (\d+) entrées?, (\d+) écarts?$`)
	reDiffTotalSum = regexp.MustCompile(`^(\d+) entrées?, (\d+) écarts?, sur ([a-z, ]+)$`)
)

// ParseDifferentielOutput parses the line-by-line stdout of `node contracts/differentiel.ts`
// into strictly symmetric groups without an arbiter (FR-POLY-02).
func ParseDifferentielOutput(r io.Reader) (DifferentielReport, error) {
	if r == nil {
		return DifferentielReport{}, fmt.Errorf("fibpoly: nil reader for differentiel output")
	}

	report := DifferentielReport{
		Gaps:       []DifferentielGap{},
		Dimensions: []DifferentielDimensionSummary{},
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 8192), 1024*1024)

	var currentGap *DifferentielGap
	flushGap := func() {
		if currentGap != nil {
			report.Gaps = append(report.Gaps, *currentGap)
			currentGap = nil
		}
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			continue
		}

		if line == "témoin : passé" {
			report.WitnessPassed = true
			continue
		}

		if m := reDiffSearch.FindStringSubmatch(line); len(m) == 3 {
			flushGap()
			report.Targets = splitCSVTargets(m[1])
			report.Source = strings.TrimSpace(m[2])
			if rm := reDiffRevSrc.FindStringSubmatch(report.Source); len(rm) == 3 {
				report.Revision = rm[1]
				report.RevisionSHA7 = rm[2]
			}
			continue
		}

		if m := reDiffGapHdr.FindStringSubmatch(line); len(m) == 3 {
			flushGap()
			currentGap = &DifferentielGap{
				Dimension: m[1],
				Entry:     m[2],
				Groups:    []DifferentielGroup{},
			}
			continue
		}

		if currentGap != nil {
			if m := reDiffGroup.FindStringSubmatch(line); len(m) == 3 {
				grp, err := parseDifferentielGroup(m[1], m[2])
				if err != nil {
					return DifferentielReport{}, err
				}
				currentGap.Groups = append(currentGap.Groups, grp)
				continue
			}
		}

		if m := reDiffDimSum.FindStringSubmatch(line); len(m) == 4 {
			flushGap()
			entries, _ := strconv.Atoi(m[2])
			gaps, _ := strconv.Atoi(m[3])
			report.Dimensions = append(report.Dimensions, DifferentielDimensionSummary{
				Name:    m[1],
				Entries: entries,
				Gaps:    gaps,
			})
			continue
		}

		if m := reDiffTotalSum.FindStringSubmatch(line); len(m) == 4 {
			flushGap()
			report.TotalEntries, _ = strconv.Atoi(m[1])
			report.TotalGaps, _ = strconv.Atoi(m[2])
			if len(report.Targets) == 0 {
				report.Targets = splitCSVTargets(m[3])
			}
			continue
		}
	}
	flushGap()

	if err := scanner.Err(); err != nil {
		return DifferentielReport{}, fmt.Errorf("fibpoly: lecture sortie differentiel: %w", err)
	}
	return report, nil
}

func parseDifferentielGroup(membersRaw, rawPreview string) (DifferentielGroup, error) {
	grp := DifferentielGroup{
		Targets:    splitCSVTargets(membersRaw),
		RawPreview: rawPreview,
	}
	m := reDiffPreview.FindStringSubmatch(rawPreview)
	if len(m) != 4 {
		return grp, fmt.Errorf("fibpoly: aperçu de groupe différentiel invalide: %q", rawPreview)
	}
	if m[1] != "null" {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			return grp, fmt.Errorf("fibpoly: code de groupe invalide %q: %w", m[1], err)
		}
		grp.ExitCode = &code
	}
	stdoutBytes, err := strconv.Atoi(m[2])
	if err != nil {
		return grp, fmt.Errorf("fibpoly: taille stdout invalide %q: %w", m[2], err)
	}
	grp.StdoutBytes = stdoutBytes

	rest := m[3]
	const sep = ", stderr "
	if idx := strings.LastIndex(rest, sep); idx >= 0 {
		outPart := rest[:idx]
		errPart := rest[idx+len(sep):]
		if strings.HasPrefix(outPart, "hex:") {
			grp.StdoutKind = "hex"
			grp.StdoutHead = strings.TrimPrefix(outPart, "hex:")
		} else {
			grp.StdoutKind = "text"
			if unq, unqErr := strconv.Unquote(outPart); unqErr == nil {
				grp.StdoutHead = unq
			} else {
				grp.StdoutHead = outPart
			}
		}
		if unq, unqErr := strconv.Unquote(errPart); unqErr == nil {
			grp.StderrHead = unq
		} else {
			grp.StderrHead = errPart
		}
	}
	return grp, nil
}

func splitCSVTargets(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// --- echelle.ts DTOs and parser ---

// EchelleBadges summarizes the certification checks inferred from echelle.ts PASS/FAIL output
// (or directly from StreamVerifier/evaluateRun when using the optional Phase 3 TS bridge).
type EchelleBadges struct {
	F2000OK    bool  `json:"f2000_ok"`
	Mod1e9p7OK bool  `json:"mod_1e9p7_ok"`
	Mod998OK   bool  `json:"mod_998244353_ok"`
	Low64OK    bool  `json:"low64_ok"`
	BitlenOK   bool  `json:"bitlen_ok"`
	ExpOK      *bool `json:"exp_ok,omitempty"`
}

// EchelleCell holds the result for one (N, target) cell in contracts/echelle.ts.
type EchelleCell struct {
	N          string        `json:"n"` // uint64 decimal ASCII
	ScaleLabel string        `json:"scale_label,omitempty"`
	Target     string        `json:"target"`
	OK         bool          `json:"ok"`
	Status     string        `json:"status"` // "PASS" | "FAIL"
	Errors     []string      `json:"errors,omitempty"`
	CalcMS     *float64      `json:"calc_ms"`
	WallMS     *float64      `json:"wall_ms"`
	Badges     EchelleBadges `json:"badges"`
	// Optional raw StreamVerifier fields populated by the Phase 3 TS bridge (Task 30):
	Bitlen string `json:"bitlen,omitempty"` // uint64 decimal ASCII
	Low64  string `json:"low64,omitempty"`  // hex "0x..."
	SHA256 string `json:"sha256,omitempty"` // 64 hex
	RF2000 string `json:"r_f2000,omitempty"`
	RMod1  string `json:"r_mod1,omitempty"`
	RMod2  string `json:"r_mod2,omitempty"`
}

// EchelleScaleSummary holds the per-scale SHA-256 parity summary row printed by echelle.ts.
type EchelleScaleSummary struct {
	N            string `json:"n"`          // uint64 decimal ASCII
	ScaleLabel   string `json:"scale_label,omitempty"`
	Bitlen       string `json:"bitlen"`     // uint64 decimal ASCII
	ParityOK     bool   `json:"parity_ok"`
	ParityDetail string `json:"parity_detail"`
	SHA256       string `json:"sha256,omitempty"`
}

// EchelleReport is the structured result parsed from contracts/echelle.ts stdout or TS bridge JSON.
type EchelleReport struct {
	Cells         []EchelleCell         `json:"cells"`
	Summaries     []EchelleScaleSummary `json:"summaries"`
	GlobalPass    bool                  `json:"global_pass"`
	GlobalVerdict string                `json:"global_verdict"`
	Source        string                `json:"source,omitempty"` // "cli" | "ts_bridge"
}

var (
	reEchelleCell    = regexp.MustCompile(`^\[\s*(\d+)\]\s+(go|rust|ts|py)\s+\|\s+calcul\s+(.+?)\s+\|\s+total\s+(.+?)\s+\|\s+(PASS|FAIL(?:\s+\((.*)\))?)$`)
	reEchelleSummary = regexp.MustCompile(`^\s*(\d+)\s+\|\s+(\d+)\s+\|\s+(.+?)\s+\|\s+([0-9a-fA-F]{64}|—|-)$`)
	reEchelleVerdict = regexp.MustCompile(`^Verdict global\s*:\s*(.+)$`)
)

// ParseEchelleOutput parses the line-by-line stdout of `node contracts/echelle.ts` (FR-POLY-03).
func ParseEchelleOutput(r io.Reader) (EchelleReport, error) {
	if r == nil {
		return EchelleReport{}, fmt.Errorf("fibpoly: nil reader for echelle output")
	}

	report := EchelleReport{
		Cells:     []EchelleCell{},
		Summaries: []EchelleScaleSummary{},
		Source:    "cli",
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 8192), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}

		if m := reEchelleCell.FindStringSubmatch(line); len(m) == 7 {
			nStr := m[1]
			target := m[2]
			calcMS, err := parseOptionalMS(m[3])
			if err != nil {
				return EchelleReport{}, fmt.Errorf("fibpoly: echelle calcMs invalide (%s %s): %w", nStr, target, err)
			}
			wallMS, err := parseOptionalMS(m[4])
			if err != nil {
				return EchelleReport{}, fmt.Errorf("fibpoly: echelle wallMs invalide (%s %s): %w", nStr, target, err)
			}

			ok := m[5] == "PASS"
			status := "PASS"
			var errs []string
			if !ok {
				status = "FAIL"
				if rawErrs := strings.TrimSpace(m[6]); rawErrs != "" {
					for _, part := range strings.Split(rawErrs, "; ") {
						if t := strings.TrimSpace(part); t != "" {
							errs = append(errs, t)
						}
					}
				}
			}

			report.Cells = append(report.Cells, EchelleCell{
				N:          nStr,
				ScaleLabel: ScaleLabelForN(nStr),
				Target:     target,
				OK:         ok,
				Status:     status,
				Errors:     errs,
				CalcMS:     calcMS,
				WallMS:     wallMS,
				Badges:     inferEchelleBadges(nStr, ok, errs),
			})
			continue
		}

		if m := reEchelleSummary.FindStringSubmatch(line); len(m) == 5 {
			nStr := m[1]
			detail := strings.TrimSpace(m[3])
			sha := strings.TrimSpace(m[4])
			if sha == "—" || sha == "-" {
				sha = ""
			}
			report.Summaries = append(report.Summaries, EchelleScaleSummary{
				N:            nStr,
				ScaleLabel:   ScaleLabelForN(nStr),
				Bitlen:       m[2],
				ParityOK:     strings.HasPrefix(detail, "OK ("),
				ParityDetail: detail,
				SHA256:       sha,
			})
			continue
		}

		if m := reEchelleVerdict.FindStringSubmatch(line); len(m) == 2 {
			verdict := strings.TrimSpace(m[1])
			report.GlobalVerdict = verdict
			report.GlobalPass = strings.HasPrefix(verdict, "PASS")
			continue
		}
	}

	if err := scanner.Err(); err != nil {
		return EchelleReport{}, fmt.Errorf("fibpoly: lecture sortie echelle: %w", err)
	}
	return report, nil
}

func parseOptionalMS(raw string) (*float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "—" || s == "-" {
		return nil, nil
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, "ms"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func inferEchelleBadges(nStr string, ok bool, errs []string) EchelleBadges {
	nVal, _ := strconv.ParseUint(nStr, 10, 64)
	if ok {
		b := EchelleBadges{
			F2000OK:    true,
			Mod1e9p7OK: true,
			Mod998OK:   true,
			Low64OK:    true,
			BitlenOK:   true,
		}
		if nVal > 0 && nVal <= 10_000_000 {
			t := true
			b.ExpOK = &t
		}
		return b
	}

	// Start optimistic only for checks not contradicted by reported errors unless format/launch failed.
	formatOrLaunchFailed := false
	for _, e := range errs {
		if strings.HasPrefix(e, "FIBC :") || strings.HasPrefix(e, "X-1 :") || strings.Contains(e, "erreur de lancement") {
			formatOrLaunchFailed = true
			break
		}
	}
	if formatOrLaunchFailed {
		return EchelleBadges{}
	}

	b := EchelleBadges{
		F2000OK:    true,
		Mod1e9p7OK: true,
		Mod998OK:   true,
		Low64OK:    true,
		BitlenOK:   true,
	}
	for _, e := range errs {
		switch {
		case strings.Contains(e, "F(2000)"):
			b.F2000OK = false
		case strings.Contains(e, "1000000007"):
			b.Mod1e9p7OK = false
		case strings.Contains(e, "998244353"):
			b.Mod998OK = false
		case strings.Contains(e, "low64"):
			b.Low64OK = false
		case strings.Contains(e, "bitlen"):
			b.BitlenOK = false
		case strings.HasPrefix(e, "--exp"):
			f := false
			b.ExpOK = &f
		}
	}
	return b
}

// --- bench.ts DTOs and parsers ---

// BenchStdEntry holds standard-mode median wall and compute durations for one target.
type BenchStdEntry struct {
	Target    string   `json:"target"`
	WallMS    float64  `json:"wall_ms"`
	ComputeMS *float64 `json:"compute_ms"`
}

// BenchStdRow holds one scenario row from standard `node contracts/bench.ts`.
type BenchStdRow struct {
	Scenario string          `json:"scenario"`
	Entries  []BenchStdEntry `json:"entries"`
}

// BenchABRow holds one scenario row from paired A/B `node contracts/bench.ts --contre REF`.
// ComputeMS is always nil because bench.ts --contre measures wall time only (Q18).
type BenchABRow struct {
	Scenario    string   `json:"scenario"`
	MedianAMS   float64  `json:"median_a_ms"`
	MedianBMS   float64  `json:"median_b_ms"`
	MedianDiff  float64  `json:"median_diff_ms"`
	PercentDiff float64  `json:"percent_diff"`
	FasterCount int      `json:"faster_count"`
	TotalPairs  int      `json:"total_pairs"`
	ComputeMS   *float64 `json:"compute_ms"` // always nil in --contre mode (wall-only, Q18)
}

// BenchABTarget groups all 10 scenario A/B rows for one target language.
type BenchABTarget struct {
	Target string       `json:"target"`
	Rows   []BenchABRow `json:"rows"`
}

// BenchReport represents the parsed output of `contracts/bench.ts` (standard or A/B `--contre`).
type BenchReport struct {
	Mode          string          `json:"mode"` // "standard" | "ab"
	WallOnly      bool            `json:"wall_only"`
	RequestedRuns int             `json:"requested_runs,omitempty"`
	EffectiveRuns int             `json:"effective_runs"`
	RoundedEven   bool            `json:"rounded_even,omitempty"`
	RoundingNote  string          `json:"rounding_note,omitempty"`
	Targets       []string        `json:"targets"`
	Ref           string          `json:"ref,omitempty"`
	RefSHA7       string          `json:"ref_sha7,omitempty"`
	StandardRows  []BenchStdRow   `json:"standard_rows,omitempty"`
	ABTargets     []BenchABTarget `json:"ab_targets,omitempty"`
	Source        string          `json:"source,omitempty"` // "cli" | "ts_bridge"
}

var (
	reBenchStdHeader  = regexp.MustCompile(`^médianes sur (\d+) exécutions \(ms\)`)
	reBenchStdCol     = regexp.MustCompile(`\b(go|rust|ts|py)\s+total\s+calcul\b`)
	reBenchABHeader   = regexp.MustCompile(`^A/B apparié sur (\d+) paires? \(ms, temps total\) : A = (\S+) \(([0-9a-fA-F]+)\), B =`)
	reBenchABTarget   = regexp.MustCompile(`^(go|rust|ts|py)\s+A\s+B\s+B [−-] A\s+%\s+B < A$`)
	reBenchABRow      = regexp.MustCompile(`^(.+?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(\d+)/(\d+)$`)
	reBenchCleanCount = regexp.MustCompile(`^(\d+) entrées? supprimées? de `)
	reFloatToken      = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)
)

// ParseBenchStandardOutput parses standard mode stdout of `node contracts/bench.ts`.
func ParseBenchStandardOutput(r io.Reader) (BenchReport, error) {
	if r == nil {
		return BenchReport{}, fmt.Errorf("fibpoly: nil reader for bench standard output")
	}

	report := BenchReport{
		Mode:         "standard",
		WallOnly:     false,
		StandardRows: []BenchStdRow{},
		Source:       "cli",
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 8192), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if m := reBenchStdHeader.FindStringSubmatch(trimmed); len(m) == 2 {
			report.EffectiveRuns, _ = strconv.Atoi(m[1])
			continue
		}

		if strings.HasPrefix(trimmed, "scénario") {
			matches := reBenchStdCol.FindAllStringSubmatch(trimmed, -1)
			report.Targets = make([]string, 0, len(matches))
			for _, mm := range matches {
				report.Targets = append(report.Targets, mm[1])
			}
			continue
		}

		if len(report.Targets) == 0 {
			continue
		}

		row, ok, err := parseBenchStdRow(line, report.Targets)
		if err != nil {
			return BenchReport{}, err
		}
		if ok {
			report.StandardRows = append(report.StandardRows, row)
		}
	}

	if err := scanner.Err(); err != nil {
		return BenchReport{}, fmt.Errorf("fibpoly: lecture sortie bench standard: %w", err)
	}
	return report, nil
}

func parseBenchStdRow(line string, targets []string) (BenchStdRow, bool, error) {
	needNums := len(targets) * 2
	fields := strings.Fields(line)
	if len(fields) < needNums+1 {
		return BenchStdRow{}, false, nil
	}
	numTokens := fields[len(fields)-needNums:]
	for _, tok := range numTokens {
		if !reFloatToken.MatchString(tok) {
			return BenchStdRow{}, false, nil
		}
	}

	scenarioTokens := fields[:len(fields)-needNums]
	scenario := strings.Join(scenarioTokens, " ")
	entries := make([]BenchStdEntry, 0, len(targets))
	for i, t := range targets {
		wall, err1 := strconv.ParseFloat(numTokens[2*i], 64)
		calc, err2 := strconv.ParseFloat(numTokens[2*i+1], 64)
		if err1 != nil || err2 != nil {
			return BenchStdRow{}, false, fmt.Errorf("fibpoly: ligne bench standard invalide %q", line)
		}
		c := calc
		entries = append(entries, BenchStdEntry{
			Target:    t,
			WallMS:    wall,
			ComputeMS: &c,
		})
	}
	return BenchStdRow{
		Scenario: scenario,
		Entries:  entries,
	}, true, nil
}

// ParseBenchABOutput parses paired A/B stdout of `node contracts/bench.ts --contre REF` (FR-POLY-04, Q18).
// Every row has ComputeMS == nil and report.WallOnly == true.
func ParseBenchABOutput(r io.Reader) (BenchReport, error) {
	if r == nil {
		return BenchReport{}, fmt.Errorf("fibpoly: nil reader for bench A/B output")
	}

	report := BenchReport{
		Mode:      "ab",
		WallOnly:  true,
		ABTargets: []BenchABTarget{},
		Source:    "cli",
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 8192), 1024*1024)

	var current *BenchABTarget
	flush := func() {
		if current != nil {
			report.ABTargets = append(report.ABTargets, *current)
			current = nil
		}
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if m := reBenchABHeader.FindStringSubmatch(trimmed); len(m) == 4 {
			report.EffectiveRuns, _ = strconv.Atoi(m[1])
			report.Ref = m[2]
			report.RefSHA7 = m[3]
			continue
		}

		if m := reBenchABTarget.FindStringSubmatch(trimmed); len(m) == 2 {
			flush()
			target := m[1]
			report.Targets = append(report.Targets, target)
			current = &BenchABTarget{
				Target: target,
				Rows:   []BenchABRow{},
			}
			continue
		}

		if current != nil {
			if m := reBenchABRow.FindStringSubmatch(trimmed); len(m) == 8 {
				medA, errA := strconv.ParseFloat(m[2], 64)
				medB, errB := strconv.ParseFloat(m[3], 64)
				medD, errD := strconv.ParseFloat(m[4], 64)
				pct, errP := strconv.ParseFloat(m[5], 64)
				faster, errF := strconv.Atoi(m[6])
				total, errT := strconv.Atoi(m[7])
				if errA != nil || errB != nil || errD != nil || errP != nil || errF != nil || errT != nil {
					return BenchReport{}, fmt.Errorf("fibpoly: ligne bench A/B invalide %q", trimmed)
				}
				current.Rows = append(current.Rows, BenchABRow{
					Scenario:    strings.TrimSpace(m[1]),
					MedianAMS:   medA,
					MedianBMS:   medB,
					MedianDiff:  medD,
					PercentDiff: pct,
					FasterCount: faster,
					TotalPairs:  total,
					ComputeMS:   nil, // strictly wall-only (Q18)
				})
			}
		}
	}
	flush()

	if err := scanner.Err(); err != nil {
		return BenchReport{}, fmt.Errorf("fibpoly: lecture sortie bench A/B: %w", err)
	}
	return report, nil
}

// ParseCleanOutput extracts the number of removed revision entries from `bench.ts --nettoyer` stdout.
func ParseCleanOutput(stdout string) (removed int, message string) {
	msg := firstNonEmptyLine(stdout)
	if m := reBenchCleanCount.FindStringSubmatch(msg); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n, msg
	}
	return 0, msg
}
