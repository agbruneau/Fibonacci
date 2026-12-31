package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/agbruneau/Fib/Colab/internal/report"
)

// sanitizeText neutralizes ANSI CSI escape sequences (ECMA-48 ESC '[' params
// intermediates final) and ASCII control bytes (< 0x20, 0x7f) so untrusted
// remote fields cannot inject terminal escapes or break single-line text logs.
func sanitizeText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if end, ok := matchANSICSI(s, i); ok {
			i = end
			continue
		}
		ch := s[i]
		if ch < 0x20 || ch == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func matchANSICSI(s string, start int) (int, bool) {
	if s[start] != 0x1b || start+1 >= len(s) || s[start+1] != '[' {
		return start, false
	}
	j := start + 2
	for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
		j++
	}
	for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
		j++
	}
	if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
		return j, true
	}
	return start, false
}

func sanitizeSlice(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = sanitizeText(v)
	}
	return out
}

func emitJSON(w io.Writer, v any) error {
	raw, err := report.MarshalCanonicalJSON(v)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func emitVersion(w io.Writer, version, commit, goVersion, rateVersion string, asJSON bool) error {
	if asJSON {
		return emitJSON(w, report.VersionReport{
			SchemaVersion: report.SchemaVersion,
			Version:       version,
			Commit:        commit,
			GoVersion:     goVersion,
			RateVersion:   rateVersion,
			OK:            true,
		})
	}
	_, err := fmt.Fprintf(w, "fibcolab %s (commit %s)\n", sanitizeText(version), sanitizeText(commit))
	return err
}

func emitAuthCheck(w io.Writer, rep *report.AuthCheckReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	if _, err := fmt.Fprintf(w, "auth-check: ok=%t bin=%s version=%s auth=%s email=%s balance_cu=%.2f active=%d orphans=%d\n",
		rep.OK, sanitizeText(rep.ColabBin), sanitizeText(rep.ColabVersion), sanitizeText(rep.AuthMode),
		sanitizeText(rep.Email), rep.UsageBalanceCU, len(rep.Sessions), len(rep.OrphanSessions)); err != nil {
		return err
	}
	if rep.RemediationHint != "" {
		if _, err := fmt.Fprintf(w, "remediation: %s\n", sanitizeText(rep.RemediationHint)); err != nil {
			return err
		}
	}
	return nil
}

func emitPlan(w io.Writer, rep *report.PlanReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	seqSuffix := ""
	if rep.Sequence != "" {
		seqSuffix = fmt.Sprintf(" sequence=%s lucas_bitlen=%d lucas_limbs=%d", sanitizeText(rep.Sequence), rep.LucasBitlen, rep.LucasLimbs)
	}
	var err error
	if rep.Provider == "ssh" {
		estUSD := "unrated"
		if rep.HourlyRateUSD > 0 {
			estUSD = fmt.Sprintf("%.4f", rep.EstimatedMaxUSD)
		}
		_, err = fmt.Fprintf(w, "plan N=%d provider=ssh mode=%s%s profile=%s regime=%s strategy=%s bitlen=%d limbs=%d fibc_bytes=%d peak_ram=%d peak_disk=%d timeout=%ds est_max_usd=%s feasible=%t\n",
			rep.N, sanitizeText(rep.Mode), seqSuffix, sanitizeText(rep.GPUProfile), sanitizeText(rep.Regime),
			sanitizeText(rep.Strategy), rep.Bitlen, rep.Limbs, rep.ResultBytes, rep.PeakRAMBytes, rep.PeakDiskBytes,
			rep.DerivedTimeoutSec, estUSD, rep.Feasible)
	} else {
		estCU := "unmeasured"
		if rep.BurnRateCUHour > 0 {
			estCU = fmt.Sprintf("%.4f", rep.EstimatedMaxCU)
		}
		_, err = fmt.Fprintf(w, "plan N=%d mode=%s%s profile=%s regime=%s strategy=%s bitlen=%d limbs=%d fibc_bytes=%d peak_ram=%d peak_disk=%d timeout=%ds est_max_cu=%s feasible=%t\n",
			rep.N, sanitizeText(rep.Mode), seqSuffix, sanitizeText(rep.GPUProfile), sanitizeText(rep.Regime),
			sanitizeText(rep.Strategy), rep.Bitlen, rep.Limbs, rep.ResultBytes, rep.PeakRAMBytes, rep.PeakDiskBytes,
			rep.DerivedTimeoutSec, estCU, rep.Feasible)
	}
	if err != nil {
		return err
	}
	for _, warn := range rep.Warnings {
		if _, wErr := fmt.Fprintf(w, "warn: %s\n", sanitizeText(warn)); wErr != nil {
			return wErr
		}
	}
	if rep.Reason != "" {
		if _, rErr := fmt.Fprintf(w, "reason: %s\n", sanitizeText(rep.Reason)); rErr != nil {
			return rErr
		}
	}
	return nil
}

func emitProbe(w io.Writer, rep *report.ProbeReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	if _, err := fmt.Fprintf(w, "probe session=%s gpu=%s (%s cc=%s) ram_avail=%d tmp_fs=%s tmp_free=%d nvcc=%q avx2=%t bmi2=%t io_uring=%t punch_hole=%t io_backend=%s arch=%s stopped=%t ok=%t\n",
		sanitizeText(rep.Session), sanitizeText(rep.GPUTier), sanitizeText(rep.GPUName), sanitizeText(rep.GPUComputeCap),
		rep.RAMAvailBytes, sanitizeText(rep.TmpFSType), rep.TmpFreeBytes, sanitizeText(rep.NVCCVersion),
		rep.AVX2, rep.BMI2, rep.IOUringOK, rep.PunchHoleOK, sanitizeText(rep.IOBackendMode), sanitizeText(rep.RemoteArch),
		rep.SessionStopped, rep.OK); err != nil {
		return err
	}
	if rep.TeardownNotice != "" {
		if _, err := fmt.Fprintf(w, "notice: %s\n", sanitizeText(rep.TeardownNotice)); err != nil {
			return err
		}
	}
	return nil
}

func emitRun(w io.Writer, rep *report.RunReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	var err error
	cmd := sanitizeText(rep.Command)
	status := sanitizeText(rep.ProofStatus)
	sess := sanitizeText(rep.Session)
	switch rep.Sequence {
	case "lucas":
		_, err = fmt.Fprintf(w, "%s L(%d) = %s (status=%s, lucc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			cmd, rep.N, sanitizeText(rep.LucasSci), status, sanitizeText(rep.LUCCSHA256), rep.Ed25519Verified, sess, rep.SessionStopped, rep.RemotePurged)
	case "pair":
		_, err = fmt.Fprintf(w, "%s F(%d) = %s, L(%d) = %s (status=%s, fibc_sha256=%s, lucc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			cmd, rep.N, sanitizeText(rep.Sci), rep.N, sanitizeText(rep.LucasSci), status, sanitizeText(rep.FIBCSHA256), sanitizeText(rep.LUCCSHA256), rep.Ed25519Verified, sess, rep.SessionStopped, rep.RemotePurged)
	default:
		_, err = fmt.Fprintf(w, "%s F(%d) = %s (status=%s, fibc_sha256=%s, ed25519=%t, session=%s, stopped=%t, purged=%t)\n",
			cmd, rep.N, sanitizeText(rep.Sci), status, sanitizeText(rep.FIBCSHA256), rep.Ed25519Verified, sess, rep.SessionStopped, rep.RemotePurged)
	}
	if err != nil {
		return err
	}
	if rep.TeardownNotice != "" {
		if _, nErr := fmt.Fprintf(w, "notice: %s\n", sanitizeText(rep.TeardownNotice)); nErr != nil {
			return nErr
		}
	}
	return nil
}

func emitCampaign(w io.Writer, rep *report.CampaignReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	seqSuffix := ""
	if rep.Sequence != "" {
		seqSuffix = " sequence=" + sanitizeText(rep.Sequence)
	}
	if _, err := fmt.Fprintf(w, "campaign provider=%s profile=%s%s dry_run=%t status=%s steps=%d arch=%s io_backend=%s est_max_usd=%.4f purged=%t ok=%t\n",
		sanitizeText(rep.Provider), sanitizeText(rep.Profile), seqSuffix, rep.DryRun, sanitizeText(rep.OverallStatus),
		len(rep.Steps), sanitizeText(rep.RemoteArch), sanitizeText(rep.IOBackendMode), rep.EstimatedMaxUSD, rep.RemotePurged, rep.OK); err != nil {
		return err
	}
	if rep.Reason != "" {
		if _, err := fmt.Fprintf(w, "reason: %s\n", sanitizeText(rep.Reason)); err != nil {
			return err
		}
	}
	if rep.TeardownNotice != "" {
		if _, err := fmt.Fprintf(w, "notice: %s\n", sanitizeText(rep.TeardownNotice)); err != nil {
			return err
		}
	}
	return nil
}

func emitSession(w io.Writer, rep *report.SessionReport, asJSON bool) error {
	if asJSON {
		return emitJSON(w, rep)
	}
	switch rep.Action {
	case "url":
		_, err := fmt.Fprintf(w, "%s\n", sanitizeText(rep.URL))
		return err
	case "stop":
		_, err := fmt.Fprintf(w, "stop: stopped=%v failed=%v ok=%t\n", sanitizeSlice(rep.StoppedSessions), sanitizeSlice(rep.FailedSessions), rep.OK)
		return err
	default:
		_, err := fmt.Fprintf(w, "session %s: session=%s endpoint=%s active=%d ok=%t\n",
			sanitizeText(rep.Action), sanitizeText(rep.Session), sanitizeText(rep.Endpoint), len(rep.Sessions), rep.OK)
		return err
	}
}
