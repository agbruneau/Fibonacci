package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli"
)

type errWriter struct {
	err error
}

func (w errWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestParseUint64SuffixAndGrammar(t *testing.T) {
	t.Parallel()

	suffixValid := []struct {
		raw  string
		want uint64
	}{
		{"0", 0},
		{"007", 7},
		{"93", 93},
		{"1K", 1_000},
		{"10M", 10_000_000},
		{"100B", 100_000_000_000},
		{"18446744073709551615", ^uint64(0)},
	}
	for _, tc := range suffixValid {
		got, err := cli.ParseUint64Suffix(tc.raw)
		if err != nil {
			t.Errorf("ParseUint64Suffix(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseUint64Suffix(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	suffixInvalid := []string{
		"",
		"1b",
		"1k",
		"1m",
		"+5",
		"1M+2000",
		"-1",
		"1_000",
		"1,000",
		"0x10",
		"1e9",
		" 5 ",
		"18446744073709551616",
		"20000000000B",
		"99999999999999999999B",
	}
	for _, raw := range suffixInvalid {
		if got, err := cli.ParseUint64Suffix(raw); err == nil {
			t.Errorf("ParseUint64Suffix(%q) = %d, expected error", raw, got)
		}
	}

	validCmds := []struct {
		name string
		args []string
	}{
		{"root --help", []string{"--help"}},
		{"root -h", []string{"-h"}},
		{"calc --help", []string{"calc", "--help"}},
		{"calc -h", []string{"calc", "-h"}},
		{"list --help", []string{"list", "--help"}},
		{"range --help", []string{"range", "--help"}},
		{"stride --help", []string{"stride", "--help"}},
		{"stream --help", []string{"stream", "--help"}},
		{"verify --help", []string{"verify", "--help"}},
		{"bench --help", []string{"bench", "--help"}},
		{"doctor --help", []string{"doctor", "--help"}},
		{"version --version", []string{"--version"}},
		{"version -V", []string{"-V"}},
		{"calc --flag=val and --precision with --format none --json", []string{"calc", "--engine=cpu", "--threads=4", "--format=none", "--precision=15", "--json", "-q", "100B"}},
		{"calc -o --zstd --spill", []string{"calc", "--format", "bin", "-o", "out.fibc.zst", "--zstd", "--spill", "auto", "--spill-dir", "/tmp", "--timeout", "10m", "10M"}},
		{"list --preserve-order=false", []string{"list", "--format", "bin", "--output", "out.fibc", "--preserve-order=false", "100K,1K,10K"}},
		{"list --stdin", []string{"list", "--stdin", "--format", "sci", "--precision", "7"}},
		{"range none --tile-s 64 --tile-k 2", []string{"range", "--tile-s", "64", "--tile-k", "2", "--format", "none", "--json", "0..1K"}},
		{"range digest --tile-s 65536 --tile-k 4096", []string{"range", "--tile-s=65536", "--tile-k=4096", "--format", "digest", "--json", "10..100"}},
		{"range bin -o --zstd --force-large", []string{"range", "--format", "bin", "-o", "r.fibc.zst", "--zstd", "--force-large", "0..100"}},
		{"range sci", []string{"range", "--format", "sci", "--precision", "12", "0..100"}},
		{"stride digest", []string{"stride", "--step", "7", "--format", "digest", "--json", "0..100"}},
		{"stride bin", []string{"stride", "--step=10K", "--format=bin", "-o", "s.fibc", "0..100K"}},
		{"stream digest default", []string{"stream", "0..100M", "--json"}},
		{"stream digest --precision 7", []string{"stream", "--format", "digest", "--precision", "7", "--json", "0..100M"}},
		{"stream digest --modulus 2^61-1", []string{"stream", "--format", "digest", "--modulus", "2^61-1", "--json", "0..100M"}},
		{"stream mod custom prime", []string{"stream", "--format", "mod", "--modulus", "18446744073709551557", "-o", "m.fibm", "--json", "0..100"}},
		{"stream mod crt2x32", []string{"stream", "--format", "mod", "--modulus", "crt2x32", "-o", "c.fibm", "0..100"}},
		{"stream sci --zstd", []string{"stream", "--format", "sci", "--precision", "34", "--zstd", "-o", "s.sci.zst", "0..100"}},
		{"stream sci-bin", []string{"stream", "--format", "sci-bin", "--precision", "18", "-o", "s.fibs", "0..100"}},
		{"verify --fibcpu-bin", []string{"verify", "--fibcpu-bin", "/tmp/fibcalc", "--parity", "--json", "f.fibc"}},
		{"verify --no-fibcpu", []string{"verify", "--no-fibcpu", "-q", "f.fibc"}},
		{"bench --calibrate --profile", []string{"bench", "--calibrate", "--profile", "p.json", "--json"}},
		{"bench runs", []string{"bench", "--warmup", "1", "--runs", "3", "--out", "b.json", "10M", "100M"}},
		{"doctor --json -q", []string{"doctor", "--json", "-q"}},
	}

	for _, tc := range validCmds {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := cli.Parse(tc.args); err != nil {
				t.Fatalf("Parse(%v) unexpected error: %v", tc.args, err)
			}
		})
	}

	invalidCmds := []struct {
		name string
		args []string
	}{
		{"empty args", nil},
		{"unknown --help", []string{"unknown", "--help"}},
		{"bogus --help", []string{"--bogus", "--help"}},
		{"--version extra", []string{"--version", "extra"}},
		{"help after --", []string{"calc", "--", "-h"}},
		{"invalid N 1b", []string{"calc", "1b"}},
		{"invalid N +5", []string{"calc", "+5"}},
		{"invalid N 1M+2000", []string{"calc", "1M+2000"}},
		{"invalid N -1", []string{"calc", "--", "-1"}},
		{"invalid N 1_000", []string{"calc", "1_000"}},
		{"invalid N 1e9", []string{"calc", "1e9"}},
		{"invalid N empty", []string{"calc", ""}},
		{"invalid N u64 overflow", []string{"calc", "18446744073709551616"}},
		{"invalid N suffix overflow", []string{"calc", "20000000000B"}},
		{"--tile-s 32", []string{"range", "--tile-s", "32", "0..100"}},
		{"--tile-s 100", []string{"range", "--tile-s", "100", "0..100"}},
		{"--tile-s 131072", []string{"range", "--tile-s", "131072", "0..100"}},
		{"--tile-k 1", []string{"range", "--tile-k", "1", "0..100"}},
		{"--tile-k 3", []string{"range", "--tile-k", "3", "0..100"}},
		{"--tile-k 8192", []string{"range", "--tile-k", "8192", "0..100"}},
		{"--no-fibcpu on calc", []string{"calc", "--no-fibcpu", "10"}},
		{"--no-fibcpu on list", []string{"list", "--no-fibcpu", "10"}},
		{"--no-fibcpu on bench", []string{"bench", "--no-fibcpu", "10"}},
		{"--engine cuda on range", []string{"range", "--engine", "cuda", "0..100"}},
		{"--engine cuda on stride", []string{"stride", "--step", "2", "--engine", "cuda", "0..100"}},
		{"--precision and --modulus on stream digest", []string{"stream", "--format", "digest", "--precision", "7", "--modulus", "2^64", "0..100"}},
		{"--zstd on calc --format none", []string{"calc", "--zstd", "10"}},
		{"--zstd on calc --format sci", []string{"calc", "--format", "sci", "-o", "a.sci", "--zstd", "10"}},
		{"--zstd on range --format none", []string{"range", "--zstd", "0..10"}},
		{"--zstd on range --format digest", []string{"range", "--format", "digest", "--zstd", "0..10"}},
		{"--zstd on stride --format digest", []string{"stride", "--step", "2", "--format", "digest", "--zstd", "0..10"}},
		{"--zstd on stream --format digest", []string{"stream", "--format", "digest", "--zstd", "0..10"}},
		{"--zstd on stream --format sci-bin", []string{"stream", "--format", "sci-bin", "-o", "a.fibs", "--zstd", "0..10"}},
		{"--zstd on stream --format mod", []string{"stream", "--format", "mod", "-o", "a.fibm", "--zstd", "0..10"}},
		{"--target colab", []string{"calc", "--target", "colab", "10"}},
		{"--target hybrid", []string{"calc", "--target", "hybrid", "10"}},
		{"calc --json with bin no -o", []string{"calc", "--format", "bin", "--json", "10"}},
		{"calc --json with sci no -o", []string{"calc", "--format", "sci", "--json", "10"}},
		{"calc --precision with bin no --json", []string{"calc", "--format", "bin", "-o", "a.fibc", "--precision", "7", "10"}},
		{"calc --spill-dir with --spill off", []string{"calc", "--spill", "off", "--spill-dir", "/tmp", "10"}},
		{"list --stdin and positional", []string{"list", "--stdin", "1,2"}},
		{"list empty element", []string{"list", "1,,2"}},
		{"list --preserve-order=bad", []string{"list", "--preserve-order=bad", "1,2"}},
		{"range A > B", []string{"range", "10..5"}},
		{"stride missing --step", []string{"stride", "0..10"}},
		{"stride --step 0", []string{"stride", "--step", "0", "0..10"}},
		{"stream --modulus 0", []string{"stream", "--modulus", "0", "0..10"}},
		{"stream --modulus 1", []string{"stream", "--modulus", "1", "0..10"}},
		{"stream --modulus on sci", []string{"stream", "--format", "sci", "--modulus", "2^64", "0..10"}},
		{"stream --precision on mod", []string{"stream", "--format", "mod", "--precision", "7", "0..10"}},
		{"verify --parity and --no-fibcpu", []string{"verify", "--parity", "--no-fibcpu", "a.fibc"}},
		{"verify --fibcpu-bin and --no-fibcpu", []string{"verify", "--fibcpu-bin", "f", "--no-fibcpu", "a.fibc"}},
		{"bench --runs 0", []string{"bench", "--runs", "0", "10"}},
		{"bench --profile without --calibrate", []string{"bench", "--profile", "p.json", "10"}},
		{"bench -o forbidden", []string{"bench", "-o", "x", "10"}},
		{"doctor extra positional", []string{"doctor", "10"}},
	}

	for _, tc := range invalidCmds {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := cli.Parse(tc.args); err == nil {
				t.Errorf("Parse(%v) expected error, got nil", tc.args)
			}
			var stdout, stderr bytes.Buffer
			code := cli.Run(t.Context(), tc.args, strings.NewReader(""), &stdout, &stderr)
			if code != cli.ExitUsage || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "fibcpugpu: invalid") {
				t.Errorf("Run(%v) got code=%d stdout=%q stderr=%q, want ExitUsage empty stdout prefix 'fibcpugpu: invalid'",
					tc.args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunHelpVersionJSONAndPipes(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	code := cli.Run(t.Context(), []string{"--version"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitOK || !strings.HasPrefix(out.String(), "fibcpugpu ") || errBuf.Len() != 0 {
		t.Fatalf("--version got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Closed stderr must never fail --version.
	out.Reset()
	code = cli.Run(t.Context(), []string{"--version"}, strings.NewReader(""), &out, errWriter{err: errors.New("closed")})
	if code != cli.ExitOK || !strings.HasPrefix(out.String(), "fibcpugpu ") {
		t.Fatalf("--version with failing stderr got code=%d out=%q", code, out.String())
	}

	// EPIPE on stdout must return ExitInfra (4).
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"--help"}, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf)
	if code != cli.ExitInfra {
		t.Fatalf("--help with EPIPE got code=%d, want ExitInfra (4)", code)
	}

	// WriteJSON disables HTML escaping and converts non-ASCII to \uXXXX.
	var jsonBuf bytes.Buffer
	payload := struct {
		SchemaVersion int    `json:"schema_version"`
		Text          string `json:"text"`
	}{
		SchemaVersion: cli.SchemaVersion,
		Text:          "a<b&c>\u00e9",
	}
	if err := cli.WriteJSON(&jsonBuf, payload); err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}
	got := jsonBuf.String()
	if !strings.Contains(got, `"text":"a<b&c>\u00e9"`) || !strings.HasSuffix(got, "\n") {
		t.Fatalf("WriteJSON unexpected output: %q", got)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("WriteJSON output is not valid JSON: %v", err)
	}

	// WriteJSON with EPIPE returns error recognized by IsEPIPE.
	jErr := cli.WriteJSON(errWriter{err: syscall.EPIPE}, payload)
	if !cli.IsEPIPE(jErr) {
		t.Fatalf("expected IsEPIPE(true), got %v", jErr)
	}

	// Run on subcommands not yet wired in T01 returns ExitInfra cleanly.
	for _, sub := range [][]string{
		{"calc", "10"},
		{"list", "10,20"},
		{"range", "0..10"},
		{"stride", "--step", "2", "0..10"},
		{"stream", "0..10"},
		{"verify", filepath.Join(t.TempDir(), "x.fibc")},
		{"bench", "10"},
		{"doctor"},
	} {
		out.Reset()
		errBuf.Reset()
		c := cli.Run(context.Background(), sub, strings.NewReader(""), &out, &errBuf)
		if c != cli.ExitInfra {
			t.Errorf("unwired subcommand %v got code=%d, want ExitInfra (4)", sub, c)
		}
	}

	// IsTerminal returns false on nil, regular file, and os.DevNull.
	if cli.IsTerminal(nil) {
		t.Error("IsTerminal(nil) must be false")
	}
	if devNull, err := os.Open(os.DevNull); err == nil {
		defer func() { _ = devNull.Close() }()
		if cli.IsTerminal(devNull) {
			t.Error("IsTerminal(os.DevNull) must be false")
		}
	}
}

func TestParseAdditionalCoverage(t *testing.T) {
	t.Parallel()

	// Verify list --stdin parsing from ParseListInputs helper.
	vals, err := cli.ReadStdinIndices(strings.NewReader("10\n20K\n\n1M\n"))
	if err != nil {
		t.Fatalf("ReadStdinIndices unexpected error: %v", err)
	}
	if len(vals) != 3 || vals[0] != 10 || vals[1] != 20_000 || vals[2] != 1_000_000 {
		t.Fatalf("ReadStdinIndices got %v", vals)
	}
	if _, badErr := cli.ReadStdinIndices(strings.NewReader("10\nbad\n")); badErr == nil {
		t.Error("expected ReadStdinIndices error on bad line")
	}
	if _, emptyErr := cli.ReadStdinIndices(strings.NewReader("   \n")); emptyErr == nil {
		t.Error("expected ReadStdinIndices error on empty input")
	}
	if _, nilErr := cli.ReadStdinIndices(nil); nilErr == nil {
		t.Error("expected ReadStdinIndices error on nil reader")
	}

	// Duration validation.
	cmd, err := cli.Parse([]string{"calc", "--timeout", "45s", "10"})
	if err != nil || cmd.Calc.Timeout != 45*time.Second {
		t.Fatalf("calc timeout got %+v, err=%v", cmd.Calc, err)
	}
}

func TestParsersValidationAndCoverage(t *testing.T) {
	t.Parallel()

	// Strict integer and range helpers.
	if _, e := cli.ParseUint64Strict(""); e == nil {
		t.Error("ParseUint64Strict empty should fail")
	}
	if _, e := cli.ParseUint64Strict("12a"); e == nil {
		t.Error("ParseUint64Strict non-digit should fail")
	}
	if _, e := cli.ParseUint64Strict("99999999999999999999999"); e == nil {
		t.Error("ParseUint64Strict overflow should fail")
	}
	if _, e := cli.ParseIntNonNegativeStrict("--threads", ""); e == nil {
		t.Error("ParseIntNonNegativeStrict empty should fail")
	}
	if _, e := cli.ParseIntNonNegativeStrict("--threads", "-1"); e == nil {
		t.Error("ParseIntNonNegativeStrict negative should fail")
	}
	if _, e := cli.ParseIntNonNegativeStrict("--threads", "99999999999999999999"); e == nil {
		t.Error("ParseIntNonNegativeStrict overflow should fail")
	}
	if _, _, e := cli.ParseRange("10"); e == nil {
		t.Error("ParseRange without .. should fail")
	}
	if _, _, e := cli.ParseRange("bad..10"); e == nil {
		t.Error("ParseRange bad start should fail")
	}
	if _, _, e := cli.ParseRange("0..bad"); e == nil {
		t.Error("ParseRange bad end should fail")
	}

	// ParseModulus coverage.
	for _, m := range []string{"2^64", "10^9+7", "2^61-1", "crt2x32", "1000000007", "2305843009213693951", "97"} {
		if _, mErr := cli.ParseModulus(m); mErr != nil {
			t.Errorf("ParseModulus(%q) unexpected error: %v", m, mErr)
		}
	}

	// Valid rich invocations across subcommands.
	validCmds := [][]string{
		{"calc", "--target=local", "--engine=cuda", "--threads=4", "--spill=on", "--spill-dir=/tmp/sp", "--format=bin", "-o", "out.fibc", "--zstd", "-q", "10"},
		{"list", "--preserve-order", "--preserve-order=true", "--format", "sci", "--precision=12", "-o=out.txt", "1,2,3"},
		{"list", "--stdin", "--json"},
		{"range", "--tile-s", "256", "--tile-k=16", "--force-large", "--format", "digest", "0..100"},
		{"stride", "--step=7", "--format", "sci", "--precision", "8", "-o", "s.txt", "0..100"},
		{"stream", "--format=sci", "--precision=10", "-o", "st.txt.zst", "--zstd", "0..10"},
		{"stream", "--format", "mod", "--modulus", "97", "--timeout=5s", "0..10"},
		{"verify", "--parity", "--precision", "9", "--fibcpu-bin", "fibcalc", "--json", "-q", "f.fibc"},
		{"bench", "--warmup=2", "--runs=3", "--out=b.json", "--calibrate", "--profile=p.json", "10", "20"},
		{"doctor", "--json", "-q"},
	}
	for _, args := range validCmds {
		if _, pErr := cli.Parse(args); pErr != nil {
			t.Errorf("Parse(%v) unexpected error: %v", args, pErr)
		}
	}

	// Error edge cases across flag helpers.
	errCases := [][]string{
		{"calc", "--target=", "10"},
		{"calc", "--target"},
		{"calc", "--engine=bogus", "10"},
		{"calc", "--threads=-2", "10"},
		{"calc", "--timeout=0s", "10"},
		{"calc", "--timeout=bad", "10"},
		{"calc", "--spill=maybe", "10"},
		{"calc", "--spill"},
		{"calc", "--json=1", "10"},
		{"calc", "--precision=0", "10"},
		{"calc", "--precision=35", "10"},
		{"calc", "--precision=bad", "10"},
		{"calc", "--precision"},
		{"calc", "--zstd=1", "10"},
		{"calc", "--format=xml", "10"},
		{"calc", "--bogus", "10"},
		{"calc", "bad"},
		{"list", "--stdin=1", "10"},
		{"list", "--bogus", "10"},
		{"range", "--step", "2", "0..10"},
		{"range", "--tile-s", "63", "0..10"},
		{"range", "--tile-s", "65", "0..10"},
		{"range", "--tile-s", "bad", "0..10"},
		{"range", "--tile-k", "3", "0..10"},
		{"range", "--tile-k", "1", "0..10"},
		{"range", "--tile-k", "bad", "0..10"},
		{"range", "--force-large=1", "0..10"},
		{"range", "--bogus", "0..10"},
		{"range", "bad"},
		{"stride", "--step", "bad", "0..10"},
		{"stride", "--step"},
		{"stream", "--bogus", "0..10"},
		{"stream", "--modulus"},
		{"stream", "bad"},
		{"verify", "--parity=1", "f.fibc"},
		{"verify", "--precision=bad", "f.fibc"},
		{"verify", "--fibcpu-bin"},
		{"verify", "--bogus", "f.fibc"},
		{"bench", "--warmup", "bad", "10"},
		{"bench", "--runs", "bad", "10"},
		{"bench", "--out"},
		{"bench", "--calibrate=1"},
		{"bench", "bad"},
		{"doctor", "--json=1"},
		{"doctor", "--bogus"},
		{"calc", "10", "--", "--help"},
	}
	for _, args := range errCases {
		if _, pErr := cli.Parse(args); pErr == nil {
			t.Errorf("Parse(%v) expected error, got nil", args)
		}
	}
}

func TestOutputAndSignalsCoverage(t *testing.T) {
	t.Parallel()

	var errBuf bytes.Buffer
	cli.RenderError(nil, "ignored")
	cli.RenderWarning(nil, "ignored")
	cli.RenderProgress(nil, "ignored")
	cli.RenderWarning(&errBuf, "hello\tworld\n\x00\u00e9")
	cli.RenderProgress(&errBuf, "step 1\r\ndone")
	out := errBuf.String()
	if !strings.Contains(out, "[fibcpugpu] warning: hello world ???") || !strings.Contains(out, "[fibcpugpu] step 1  done") {
		t.Fatalf("unexpected render output: %q", out)
	}

	var jsonBuf bytes.Buffer
	err := cli.WriteJSON(&jsonBuf, map[string]string{"emoji": "\U0001f680", "bmp": "\u00e9"})
	if err != nil {
		t.Fatalf("WriteJSON surrogate failed: %v", err)
	}
	if !strings.Contains(jsonBuf.String(), `\ud83d\ude80`) {
		t.Fatalf("expected UTF-16 surrogate pair in ASCII JSON, got %q", jsonBuf.String())
	}
	if badErr := cli.WriteJSON(&jsonBuf, func() {}); badErr == nil {
		t.Error("expected WriteJSON error on unmarshalable func")
	}

	// IsEPIPE checks.
	if cli.IsEPIPE(nil) {
		t.Error("IsEPIPE(nil) must be false")
	}
	if cli.IsEPIPE(errors.New("plain error")) {
		t.Error("IsEPIPE(plain) must be false")
	}
	if !cli.IsEPIPE(syscall.Errno(109)) || !cli.IsEPIPE(syscall.Errno(232)) {
		t.Error("IsEPIPE must recognize Windows broken pipe errnos 109 and 232")
	}

	// Canceled context + write error on version.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	var buf bytes.Buffer
	if c := cli.Run(canceledCtx, []string{"calc", "10"}, nil, &buf, &buf); c != cli.ExitCanceled {
		t.Errorf("canceled context got code=%d, want ExitCanceled (5)", c)
	}
	if c := cli.Run(t.Context(), []string{"--version"}, nil, errWriter{err: errors.New("write fail")}, &buf); c != cli.ExitInfra {
		t.Errorf("--version write fail got code=%d, want ExitInfra (4)", c)
	}
}
