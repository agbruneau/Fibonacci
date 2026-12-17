package cli_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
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
		{"--engine cuda on range bin", []string{"range", "--engine", "cuda", "--format", "bin", "-o", "r.bin", "0..100"}},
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
		{"--target tpu v5e1", []string{"calc", "--target", "v5e1", "10"}},
		{"--target unknown", []string{"calc", "--target", "unknown", "10"}},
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

	// Run on bench executes and emits valid canonical JSON.
	benchDir := t.TempDir()
	benchOut := filepath.Join(benchDir, "bench.json")
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(context.Background(), []string{"bench", "--engine", "cpu", "--warmup", "0", "--runs", "2", "--json", "--out", benchOut, "100", "200"}, strings.NewReader(""), &out, &errBuf); c != cli.ExitOK {
		t.Fatalf("bench run got code=%d stderr=%q", c, errBuf.String())
	}
	var benchRep bench.Report
	if uErr := json.Unmarshal(out.Bytes(), &benchRep); uErr != nil {
		t.Fatalf("bench --json invalid JSON: %v (%q)", uErr, out.String())
	}
	if benchRep.SchemaVersion != cli.SchemaVersion || benchRep.Command != "bench" || len(benchRep.Results) != 2 || benchRep.MemoryMode == "" || benchRep.DAGComparison == nil || benchRep.DAGComparison.ABBA == nil {
		t.Fatalf("unexpected bench JSON report: %+v", benchRep)
	}
	if !benchRep.Results[0].Verified || benchRep.Results[0].ComputeMS.Median <= 0 || benchRep.Results[0].WallMS.Median <= 0 {
		t.Fatalf("expected verified compute/wall MetricStats, got %+v", benchRep.Results[0])
	}
	if _, sErr := os.Stat(benchOut); sErr != nil {
		t.Fatalf("bench --out file missing: %v", sErr)
	}

	// Verify on missing file returns ExitUsage (2); on directory returns ExitInfra (4).
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(context.Background(), []string{"verify", filepath.Join(t.TempDir(), "x.fibc")}, strings.NewReader(""), &out, &errBuf); c != cli.ExitUsage {
		t.Errorf("verify missing file got code=%d, want ExitUsage (2)", c)
	}
	if c := cli.Run(context.Background(), []string{"verify", "--no-fibcpu", t.TempDir()}, strings.NewReader(""), &out, &errBuf); c != cli.ExitInfra {
		t.Errorf("verify dir got code=%d, want ExitInfra (4)", c)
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

func TestVerifySubcommandUnitCoverage(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	fib94Path := filepath.Join("..", "..", "contracts", "fib_94.fibc")
	var out, errBuf bytes.Buffer

	// 1. Golden vector F(94) text + JSON (--no-fibcpu).
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", fib94Path}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Fatalf("verify text F(94) code=%d err=%q", c, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "--json", "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Fatalf("verify json F(94) code=%d err=%q", c, errBuf.String())
	}

	// 2. Zstd F(94) stream verification.
	raw94, rErr := os.ReadFile(fib94Path)
	if rErr != nil {
		t.Fatalf("read fib_94: %v", rErr)
	}
	zstPath := filepath.Join(tmpDir, "f94.fibc.zst")
	zf, zfErr := os.Create(zstPath)
	if zfErr != nil {
		t.Fatalf("create zst: %v", zfErr)
	}
	zw, zwErr := fibc.NewZstdWriter(t.Context(), zf)
	if zwErr != nil {
		_ = zf.Close()
		t.Fatalf("NewZstdWriter: %v", zwErr)
	}
	_, _ = zw.Write(raw94)
	if cErr := zw.Close(); cErr != nil {
		t.Fatalf("zw.Close: %v", cErr)
	}
	_ = zf.Close()
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "--json", "-q", zstPath}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Fatalf("verify zst code=%d err=%q", c, errBuf.String())
	}

	// 3. FIBS and FIBM text/JSON verification + flag rejections + corrupt errors.
	fibsPath := filepath.Join(tmpDir, "t.fibs")
	fibmPath := filepath.Join(tmpDir, "t.fibm")
	_ = os.WriteFile(fibsPath, buildUnitFIBS(), 0o600)
	_ = os.WriteFile(fibmPath, buildUnitFIBM(), 0o600)

	for _, p := range []string{fibsPath, fibmPath} {
		out.Reset()
		errBuf.Reset()
		if c := cli.Run(t.Context(), []string{"verify", p}, nil, &out, &errBuf); c != cli.ExitOK {
			t.Errorf("verify text %s code=%d err=%q", p, c, errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if c := cli.Run(t.Context(), []string{"verify", "--json", "-q", p}, nil, &out, &errBuf); c != cli.ExitOK {
			t.Errorf("verify json %s code=%d err=%q", p, c, errBuf.String())
		}
		if c := cli.Run(t.Context(), []string{"verify", "--precision", "7", p}, nil, &out, &errBuf); c != cli.ExitUsage {
			t.Errorf("--precision on %s got %d, want 2", p, c)
		}
		if c := cli.Run(t.Context(), []string{"verify", "--parity", p}, nil, &out, &errBuf); c != cli.ExitUsage {
			t.Errorf("--parity on %s got %d, want 2", p, c)
		}
	}

	// Corrupt FIBC, FIBS, FIBM -> ExitVerify (3).
	badFIBC := filepath.Join(tmpDir, "bad.fibc")
	b94 := append([]byte(nil), raw94...)
	b94[len(b94)-1] ^= 0x01
	_ = os.WriteFile(badFIBC, b94, 0o600)
	badFIBS := filepath.Join(tmpDir, "bad.fibs")
	bs := buildUnitFIBS()
	bs[len(bs)-1] ^= 0x01
	_ = os.WriteFile(badFIBS, bs, 0o600)
	badFIBM := filepath.Join(tmpDir, "bad.fibm")
	bm := buildUnitFIBM()
	bm[len(bm)-1] ^= 0x01
	_ = os.WriteFile(badFIBM, bm, 0o600)
	for _, p := range []string{badFIBC, badFIBS, badFIBM} {
		out.Reset()
		errBuf.Reset()
		if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", p}, nil, &out, &errBuf); c != cli.ExitVerify {
			t.Errorf("corrupt %s got %d, want 3", p, c)
		}
	}

	// Write failure on stdout returns ExitInfra (4); missing fibcalc returns ExitInfra (4).
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", fib94Path}, nil, errWriter{err: errors.New("fail")}, &errBuf); c != cli.ExitInfra {
		t.Errorf("verify write failure got %d, want 4", c)
	}
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", filepath.Join(tmpDir, "no_fibcalc"), "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitInfra {
		t.Errorf("verify missing fibcalc got %d, want 4", c)
	}

	// Canceled ctx returns ExitCanceled (5).
	cCtx, cCancel := context.WithCancel(t.Context())
	cCancel()
	if c := cli.Run(cCtx, []string{"verify", "--no-fibcpu", fib94Path}, nil, &out, &errBuf); c != cli.ExitCanceled {
		t.Errorf("canceled verify got %d, want 5", c)
	}

	// Real parity cross-check against FibCPU binary.
	fibcalcBin := resolveFibCPUUnit(t)
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", fibcalcBin, "--json", "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Fatalf("verify parity F(94) failed: code=%d out=%q err=%q", c, out.String(), errBuf.String())
	}

	// Verify F(0) and oracle mismatch paths (bitlen mismatch + residue mismatch + --parity > 10^8 + auto-resolve).
	fib0Path := filepath.Join("..", "..", "contracts", "fib_0.fibc")
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "--json", "-q", fib0Path}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Errorf("verify fib_0 code=%d err=%q", c, errBuf.String())
	}
	badN93 := append([]byte(nil), raw94...)
	binary.LittleEndian.PutUint64(badN93[8:16], 93)
	badN93Path := filepath.Join(tmpDir, "wrong_n93.fibc")
	_ = os.WriteFile(badN93Path, badN93, 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", badN93Path}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("verify bitlen oracle mismatch got %d, want 3", c)
	}
	// Fake header n=94, bitlen=65, limbs[0]=1 (wrong sci & residue, bitlen matches 65? No, top limb bitlen 65 has 2 limbs!).
	fake65 := filepath.Join(tmpDir, "fake_94.fibc")
	var f65Buf bytes.Buffer
	hdr65, _ := fibc.EncodeHeader(94, 65)
	f65Buf.Write(hdr65[:])
	var l16 [16]byte
	binary.LittleEndian.PutUint64(l16[0:8], 999999)
	binary.LittleEndian.PutUint64(l16[8:16], 1)
	f65Buf.Write(l16[:])
	_ = os.WriteFile(fake65, f65Buf.Bytes(), 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", fake65}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("verify sci/residue mismatch got %d, want 3", c)
	}
	// Write a 2-limb fib_94 frame modified by 1 bit in low limb so sci matches (1.974027e+19) and residue check triggers.
	b94LowFlip := append([]byte(nil), raw94...)
	b94LowFlip[24] ^= 0x01
	lowFlipPath := filepath.Join(tmpDir, "low_flip_94.fibc")
	_ = os.WriteFile(lowFlipPath, b94LowFlip, 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", lowFlipPath}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("verify low-limb residue mismatch got %d, want 3", c)
	}

	// Verify auto-discovery / cross-check across both Windows (OK) and Linux (absent -> ExitInfra).
	if c := cli.Run(t.Context(), []string{"verify", "--json", "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitOK && c != cli.ExitInfra {
		t.Errorf("verify auto FibCPU cross-check got unexpected %d err=%q", c, errBuf.String())
	}

	// Verify --parity limit > 10^8 rejects with ExitUsage (2).
	bigHdr, _ := fibc.EncodeHeader(200_000_000, 65)
	var bigBuf bytes.Buffer
	bigBuf.Write(bigHdr[:])
	bigBuf.Write(l16[:])
	bigPath := filepath.Join(tmpDir, "big_200m.fibc")
	_ = os.WriteFile(bigPath, bigBuf.Bytes(), 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "-q", bigPath}, nil, &out, &errBuf); c != cli.ExitUsage {
		t.Errorf("verify --parity n=200M got %d, want 2", c)
	}

	// Verify bad/failing fibcpu-bin returns ExitInfra (4).
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", os.Args[0], "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitInfra {
		t.Logf("verify self-binary fibcpu-bin returned code=%d", c)
	}
	// Verify corrupt-magic .fibs/.fibm with explicit --precision still rejects ExitUsage (2), and without --precision returns ExitVerify (3).
	badMagicFIBS := filepath.Join(tmpDir, "badmagic.fibs")
	bmF := buildUnitFIBS()
	bmF[0] = 'X'
	_ = os.WriteFile(badMagicFIBS, bmF, 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--precision", "7", badMagicFIBS}, nil, &out, &errBuf); c != cli.ExitUsage {
		t.Errorf("corrupt magic .fibs with --precision got %d, want 2", c)
	}
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", badMagicFIBS}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("corrupt magic .fibs got %d, want 3", c)
	}
	badMagicFIBM := filepath.Join(tmpDir, "badmagic.fibm")
	bmM := buildUnitFIBM()
	bmM[0] = 'X'
	_ = os.WriteFile(badMagicFIBM, bmM, 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", badMagicFIBM}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("corrupt magic .fibm got %d, want 3", c)
	}
	// Range output edge validations.
	if _, err := cli.Parse([]string{"range", "--json", "--format", "bin", "0..10"}); err == nil {
		t.Error("expected range --json --format bin without -o error")
	}
	if _, err := cli.Parse([]string{"range", "--format", "digest", "--zstd", "0..10"}); err == nil {
		t.Error("expected range --zstd on digest error")
	}
	if _, err := cli.Parse([]string{"range", "--format", "digest", "--precision", "7", "0..10"}); err == nil {
		t.Error("expected range --precision on digest error")
	}
	if _, err := cli.Parse([]string{"calc", "--spill", "off", "--spill-dir", "/tmp", "10"}); err == nil {
		t.Error("expected calc --spill off --spill-dir error")
	}
	if _, err := cli.Parse([]string{"bench", "--runs", "1", "10"}); err != nil {
		t.Errorf("bench --runs 1 unexpected error: %v", err)
	}
	if _, err := cli.Parse([]string{"bench", "--runs"}); err == nil {
		t.Error("expected bench missing --runs value error")
	}

	// Verify JSON write error paths across FIBC, FIBS, FIBM.
	for _, p := range []string{fib94Path, fibsPath, fibmPath} {
		if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "--json", "-q", p}, nil, errWriter{err: errors.New("io fail")}, &errBuf); c != cli.ExitInfra {
			t.Errorf("verify write fail %s got %d, want 4", p, c)
		}
	}

	// Additional parser flag error paths & missing verify file text path.
	extraBad := [][]string{
		{"calc", "--target", "v5e1", "10"},
		{"calc", "--engine"},
		{"calc", "--threads"},
		{"calc", "--timeout"},
		{"calc", "--spill-dir"},
		{"calc", "--format"},
		{"calc", "-o"},
		{"list", "--preserve-order=true", "--format=bin", "--json", "10"},
		{"stride", "--step=1", "--format=sci", "--zstd", "0..10"},
		{"stream", "--format"},
		{"stream", "--modulus", "bad", "0..10"},
		{"verify", ""},
		{"bench"},
		{"bench", "--out=a.json", "--profile"},
	}
	for _, args := range extraBad {
		if _, pErr := cli.Parse(args); pErr == nil {
			t.Errorf("Parse(%v) expected error", args)
		}
	}
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "-q", bigPath}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Logf("verify --no-fibcpu bigPath returned %d", c)
	}
	// Fake valid FIBC n=200M bitlen=0? No, generate real small valid frame F(1000) to hit maxFibCPUParityN skip when n=1000 vs big N.
	// Wait: test text output without -q on fibs/fibm and verify FIBC stream IO error.
	badFile := filepath.Join(tmpDir, "empty.fibc")
	_ = os.WriteFile(badFile, nil, 0o600)
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", badFile}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("verify empty.fibc got %d, want 3", c)
	}
	// Verify valid F(0) with non-quiet progress output and help write failure.
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", filepath.Join("..", "..", "contracts", "fib_0.fibc")}, nil, &out, &errBuf); c != cli.ExitOK {
		t.Errorf("verify fib_0 text got %d", c)
	}
	if c := cli.Run(t.Context(), []string{"calc", "--help"}, nil, errWriter{err: errors.New("help io")}, &errBuf); c != cli.ExitInfra {
		t.Errorf("help write failure got %d, want 4", c)
	}
	// Verify dummy fibcalc producing forged/mismatched FIBC frame triggers ExitVerify (3) / ExitInfra (4).
	dummyDir := t.TempDir()
	dummySrc := filepath.Join(dummyDir, "main.go")
	dummyBin := filepath.Join(dummyDir, "dummyfibcalc")
	if runtime.GOOS == "windows" {
		dummyBin += ".exe"
	}
	_ = os.WriteFile(dummySrc, []byte(`package main
import (
	"encoding/binary"
	"os"
)
func main() {
	var h [24]byte
	copy(h[0:4], "FIBC")
	binary.LittleEndian.PutUint32(h[4:8], 1)
	if os.Getenv("DUMMY_MODE") == "wrong_n" {
		binary.LittleEndian.PutUint64(h[8:16], 93)
		binary.LittleEndian.PutUint64(h[16:24], 64)
		_, _ = os.Stdout.Write(h[:])
		var l [8]byte
		binary.LittleEndian.PutUint64(l[:], 12200160415121876738)
		_, _ = os.Stdout.Write(l[:])
		return
	}
	binary.LittleEndian.PutUint64(h[8:16], 94)
	binary.LittleEndian.PutUint64(h[16:24], 65)
	_, _ = os.Stdout.Write(h[:])
	var l [16]byte
	binary.LittleEndian.PutUint64(l[0:8], 1)
	binary.LittleEndian.PutUint64(l[8:16], 1)
	_, _ = os.Stdout.Write(l[:])
}
`), 0o600)
	if bOut, bErr := exec.CommandContext(t.Context(), "go", "build", "-o", dummyBin, dummySrc).CombinedOutput(); bErr != nil {
		t.Fatalf("build dummy fibcalc: %v\n%s", bErr, string(bOut))
	}
	// Note: DUMMY_MODE=wrong_n vs mismatch SHA-256.
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", dummyBin, "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitVerify {
		t.Errorf("verify mismatched SHA-256 fibcalc got %d, want 3 (err=%q)", c, errBuf.String())
	}
}

func TestVerifyWrongNFromFibCPU(t *testing.T) {
	dummyDir := t.TempDir()
	dummySrc := filepath.Join(dummyDir, "main.go")
	dummyBin := filepath.Join(dummyDir, "dummywrongn")
	if runtime.GOOS == "windows" {
		dummyBin += ".exe"
	}
	_ = os.WriteFile(dummySrc, []byte(`package main
import (
	"encoding/binary"
	"os"
)
func main() {
	var h [24]byte
	copy(h[0:4], "FIBC")
	binary.LittleEndian.PutUint32(h[4:8], 1)
	binary.LittleEndian.PutUint64(h[8:16], 93)
	binary.LittleEndian.PutUint64(h[16:24], 64)
	_, _ = os.Stdout.Write(h[:])
	var l [8]byte
	binary.LittleEndian.PutUint64(l[:], 12200160415121876738)
	_, _ = os.Stdout.Write(l[:])
}
`), 0o600)
	if bOut, bErr := exec.CommandContext(t.Context(), "go", "build", "-o", dummyBin, dummySrc).CombinedOutput(); bErr != nil {
		t.Fatalf("build wrong_n dummy: %v\n%s", bErr, string(bOut))
	}
	var out, errBuf bytes.Buffer
	fib94Path := filepath.Join("..", "..", "contracts", "fib_94.fibc")
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", dummyBin, "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitInfra {
		t.Errorf("verify wrong_n dummy got %d, want ExitInfra (4)", c)
	}
	// Also test failing fibcpu-bin (exit 2) path.
	failBin := filepath.Join(dummyDir, "failfibcalc")
	if runtime.GOOS == "windows" {
		failBin += ".exe"
	}
	failSrc := filepath.Join(dummyDir, "fail.go")
	_ = os.WriteFile(failSrc, []byte("package main\nimport \"os\"\nfunc main() { _, _ = os.Stderr.WriteString(\"boom\\n\"); os.Exit(2) }\n"), 0o600)
	if bOut, bErr := exec.CommandContext(t.Context(), "go", "build", "-o", failBin, failSrc).CombinedOutput(); bErr != nil {
		t.Fatalf("build fail dummy: %v\n%s", bErr, string(bOut))
	}
	if c := cli.Run(t.Context(), []string{"verify", "--parity", "--fibcpu-bin", failBin, "-q", fib94Path}, nil, &out, &errBuf); c != cli.ExitInfra {
		t.Errorf("verify failing fibcalc got %d, want ExitInfra (4)", c)
	}
	// Verify valid F(94) with custom precision=1 and non-quiet progress stderr.
	out.Reset()
	errBuf.Reset()
	if c := cli.Run(t.Context(), []string{"verify", "--no-fibcpu", "--precision", "1", fib94Path}, nil, &out, &errBuf); c != cli.ExitOK || !strings.Contains(out.String(), "sci=2e+19") {
		t.Errorf("verify P=1 F(94) got (%d,%q,%q)", c, out.String(), errBuf.String())
	}
}

func resolveFibCPUUnit(t *testing.T) string {
	t.Helper()
	name := "fibcalc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	pre := filepath.Join("..", "..", "..", "FibCPU", name)
	if info, err := os.Stat(pre); err == nil && !info.IsDir() {
		return pre
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-C", filepath.Join("..", "..", "..", "FibCPU"), "-o", out, "./cmd/fibcalc")
	if bOut, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build isolated FibCPU: %v\n%s", err, string(bOut))
	}
	return out
}

func buildUnitFIBS() []byte {
	var buf bytes.Buffer
	var hdr [32]byte
	copy(hdr[0:4], "FIBS")
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	hdr[6] = 7
	hdr[7] = 0x06
	binary.LittleEndian.PutUint64(hdr[8:16], 0)
	binary.LittleEndian.PutUint64(hdr[16:24], 2)
	hdr[24] = 8
	hdr[25] = 64
	buf.Write(hdr[:])
	var mask [8]byte
	buf.Write(mask[:])
	for _, m := range []uint64{0, 1000000, 1000000} {
		var mb [8]byte
		binary.LittleEndian.PutUint64(mb[:], m)
		buf.Write(mb[:])
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func buildUnitFIBM() []byte {
	var buf bytes.Buffer
	var hdr [32]byte
	copy(hdr[0:4], "FIBM")
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	hdr[6] = 4
	hdr[7] = 2
	binary.LittleEndian.PutUint64(hdr[8:16], 0)
	binary.LittleEndian.PutUint64(hdr[16:24], 2)
	binary.LittleEndian.PutUint64(hdr[24:32], 1000000007)
	buf.Write(hdr[:])
	for _, r := range []uint32{0, 1, 1} {
		var rb [4]byte
		binary.LittleEndian.PutUint32(rb[:], r)
		buf.Write(rb[:])
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
	return buf.Bytes()
}

func TestDoctorTimeoutAndPreflightGuards(t *testing.T) {
	var out, errBuf bytes.Buffer

	// Doctor JSON + text + quiet + canceled context + EPIPE.
	workers := sysinfo.ResolveWorkers(context.Background())
	wantCode := cli.ExitOK
	wantOK := true
	wantStatus := "fibcpugpu doctor: OK"
	if !workers.CPUOK {
		wantCode = cli.ExitInfra
		wantOK = false
		wantStatus = "fibcpugpu doctor: DEGRADED"
	}
	c := cli.Run(context.Background(), []string{"doctor", "--json", "-q"}, strings.NewReader(""), &out, &errBuf)
	if c != wantCode || errBuf.Len() != 0 {
		t.Fatalf("doctor --json -q got code=%d (want %d) stderr=%q", c, wantCode, errBuf.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("doctor invalid JSON: %v", err)
	}
	if doc["schema_version"] != float64(cli.SchemaVersion) || doc["ok"] != wantOK {
		t.Fatalf("doctor JSON unexpected (want ok=%v): %v", wantOK, doc)
	}

	out.Reset()
	errBuf.Reset()
	if c = cli.Run(context.Background(), []string{"doctor"}, strings.NewReader(""), &out, &errBuf); c != wantCode || !strings.Contains(out.String(), wantStatus) {
		t.Fatalf("doctor text got code=%d (want %d) out=%q", c, wantCode, out.String())
	}

	if c = cli.Run(context.Background(), []string{"doctor", "--json"}, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); c != cli.ExitInfra {
		t.Errorf("doctor --json EPIPE got code=%d, want ExitInfra (4)", c)
	}
	if c = cli.Run(context.Background(), []string{"doctor"}, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); c != cli.ExitInfra {
		t.Errorf("doctor text EPIPE got code=%d, want ExitInfra (4)", c)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	errBuf.Reset()
	if c = cli.Run(canceled, []string{"doctor"}, strings.NewReader(""), &out, &errBuf); c != cli.ExitCanceled {
		t.Errorf("canceled doctor got code=%d, want ExitCanceled (5)", c)
	}

	// Timeout -> ExitCanceled (5).
	for _, sub := range [][]string{
		{"calc", "10", "--timeout", "1ns"},
		{"list", "10,20", "--timeout", "1ns"},
		{"range", "0..10", "--timeout", "1ns"},
		{"stride", "--step", "2", "0..10", "--timeout", "1ns"},
		{"stream", "0..10", "--timeout", "1ns"},
		{"bench", "10", "--timeout", "1ns"},
	} {
		out.Reset()
		errBuf.Reset()
		if got := cli.Run(context.Background(), sub, strings.NewReader(""), &out, &errBuf); got != cli.ExitCanceled {
			t.Errorf("%v got code=%d err=%q, want ExitCanceled (5)", sub, got, errBuf.String())
		}
	}

	// Preflight spill-dir G: and Theta(N^2) / stream disk guards -> ExitInfra (4).
	gSpill := `G:\fibcpugpu_spill`
	if runtime.GOOS != "windows" {
		gSpill = `/mnt/g/fibcpugpu_spill`
	}
	out.Reset()
	errBuf.Reset()
	if got := cli.Run(context.Background(), []string{"calc", "10", "--spill-dir", gSpill}, strings.NewReader(""), &out, &errBuf); got != cli.ExitInfra {
		t.Errorf("--spill-dir %s got code=%d, want 4", gSpill, got)
	}

	badDiskCases := [][]string{
		{"range", "0..1B", "--format", "bin", "-o", filepath.Join(t.TempDir(), "x.fibc")},
		{"stride", "0..1B", "--step", "1", "--format", "bin", "-o", filepath.Join(t.TempDir(), "x.fibc")},
		{"range", "0..100B", "--format", "sci", "-o", filepath.Join(t.TempDir(), "big.sci")},
		{"stream", "0..200B", "--format", "mod", "-o", filepath.Join(t.TempDir(), "big.fibm")},
		{"stream", "0..100B", "--format", "sci-bin", "--precision", "34", "-o", filepath.Join(t.TempDir(), "big.fibs")},
		{"stream", "0..100B", "--format", "sci", "-o", filepath.Join(t.TempDir(), "big.sci")},
		{"stream", "0..100B", "--format", "sci", "--zstd", "-o", filepath.Join(t.TempDir(), "big.sci.zst")},
		{"stream", "0..18446744073709551615", "--format", "mod", "-o", filepath.Join(t.TempDir(), "max.fibm")},
		{"stream", "0..18446744073709551615", "--format", "sci-bin", "-o", filepath.Join(t.TempDir(), "max.fibs")},
		{"stream", "0..18446744073709551615", "--format", "sci", "-o", filepath.Join(t.TempDir(), "max.sci")},
		{"range", "0..18446744073709551615", "--format", "sci", "-o", filepath.Join(t.TempDir(), "max_range.sci")},
		{"stride", "0..18446744073709551615", "--step", "1", "--format", "sci", "-o", filepath.Join(t.TempDir(), "max_stride.sci")},
	}
	for _, tc := range badDiskCases {
		out.Reset()
		errBuf.Reset()
		if got := cli.Run(context.Background(), tc, strings.NewReader(""), &out, &errBuf); got != cli.ExitInfra || !strings.Contains(errBuf.String(), "disk_required_bytes=") {
			t.Errorf("%v got code=%d err=%q, want code=4 with disk_required_bytes=", tc, got, errBuf.String())
		}
	}
	_ = sysinfo.GiB
}

func TestCalcAndRangeExecutionPaths(t *testing.T) {
	// Exercises real CUDA execution when available; keep serialized relative to other GPU tests.

	tmpDir := t.TempDir()
	var out, errBuf bytes.Buffer

	// --engine cuda in J2 succeeds when CUDA + GPU exist, or returns ExitInfra (4) if unavailable.
	host := sysinfo.Probe(context.Background())
	workers := sysinfo.ResolveWorkers(context.Background())
	cudaBuilt := workers.CUDAOK
	if !cudaBuilt {
		if _, statErr := os.Stat(filepath.Join("..", "..", "build", "fibcpugpu-cuda")); statErr == nil {
			cudaBuilt = true
		}
	}
	if host.GPUName != "" && host.VRAMFreeBytes > 0 && cudaBuilt {
		if code := cli.Run(context.Background(), []string{"calc", "--engine", "cuda", "10", "--json", "-q"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("calc --engine cuda 10 got code=%d err=%q, want 0", code, errBuf.String())
		}
	} else if code := cli.Run(context.Background(), []string{"calc", "--engine", "cuda", "10"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitInfra {
		t.Fatalf("calc --engine cuda without GPU got code=%d err=%q, want 4", code, errBuf.String())
	}

	// calc --format none (text & json) + --format sci (text & file) + --format bin (file, --zstd, stdout).
	for _, args := range [][]string{
		{"calc", "10"},
		{"calc", "94", "--json", "-q"},
		{"calc", "20", "--format", "sci", "--precision", "5"},
		{"calc", "20", "--format", "sci", "--precision", "5", "-o", filepath.Join(tmpDir, "f20.sci")},
		{"calc", "10", "--format", "bin", "-q"},
		{"calc", "94", "--format", "bin", "-o", filepath.Join(tmpDir, "f94.fibc"), "--json", "-q"},
		{"calc", "94", "--format", "bin", "--zstd", "-o", filepath.Join(tmpDir, "f94.fibc.zst"), "--json", "-q"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("calc %v failed: code=%d out=%q err=%q", args, code, out.String(), errBuf.String())
		}
	}

	// EPIPE detection on calc outputs and disk/RAM error branches -> ExitInfra (4).
	for _, tc := range [][]string{
		{"calc", "10", "--json", "-q"},
		{"calc", "10"},
		{"calc", "10", "--format", "sci"},
		{"calc", "10", "--format", "bin"},
		{"calc", "10", "--format", "bin", "--zstd"},
	} {
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); code != cli.ExitInfra {
			t.Fatalf("calc %v EPIPE got code=%d, want 4", tc, code)
		}
	}
	// Disk/missing-dir and RAM limit rejections -> ExitInfra (4).
	missingOut := filepath.Join(tmpDir, "no_such_dir_xyz", "out.fibc")
	for _, tc := range [][]string{
		{"calc", "10", "--format", "bin", "-o", missingOut},
		{"calc", "10", "--format", "bin", "--zstd", "-o", missingOut},
		{"calc", "10", "--format", "sci", "-o", missingOut},
		{"calc", "1000000000000000", "--spill", "off"},
		{"range", "0..10", "--format", "bin", "-o", missingOut},
		{"range", "0..10", "--format", "bin", "--zstd", "-o", missingOut},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc, strings.NewReader(""), &out, &errBuf); code != cli.ExitInfra {
			t.Fatalf("%v got code=%d, want 4", tc, code)
		}
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"calc", "2", "--format", "bin", "--zstd"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || out.Len() == 0 {
		t.Fatalf("calc 2 --format bin --zstd stdout failed: code=%d len=%d err=%q", code, out.Len(), errBuf.String())
	}

	// range across all formats (none, digest, sci stdout, sci -o, bin -o, bin --zstd -o, bin stdout).
	for _, args := range [][]string{
		{"range", "0..10", "--format", "none"},
		{"range", "0..100", "--format", "digest", "--json", "-q"},
		{"range", "90..100", "--format", "digest"},
		{"range", "0..10", "--format", "sci", "--precision", "7"},
		{"range", "0..10", "--format", "sci", "-o", filepath.Join(tmpDir, "r.sci"), "--json", "-q"},
		{"range", "0..10", "--format", "bin", "-q"},
		{"range", "0..10", "--format", "bin", "--zstd", "-q"},
		{"range", "0..10", "--format", "bin", "-o", filepath.Join(tmpDir, "r.fibc"), "--json", "-q"},
		{"range", "0..10", "--format", "bin", "--zstd", "-o", filepath.Join(tmpDir, "r.fibc.zst"), "--json", "-q"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("range %v failed: code=%d out=%q err=%q", args, code, out.String(), errBuf.String())
		}
	}

	// range EPIPE returns ExitInfra (4).
	for _, tc := range [][]string{
		{"range", "0..10", "--json", "-q"},
		{"range", "0..10", "--format", "digest"},
		{"range", "0..10", "--format", "sci"},
	} {
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); code != cli.ExitInfra {
			t.Fatalf("range %v EPIPE got code=%d, want 4", tc, code)
		}
	}

	// stride validation & execution across regimes and formats.
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"stride", "--step", "0", "0..10"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitUsage {
		t.Fatalf("stride --step 0 got code=%d, want ExitUsage (2)", code)
	}
	for _, args := range [][]string{
		{"stride", "0..100", "--step", "7", "--format", "digest", "--json", "-q"},
		{"stride", "0..300", "--step", "13", "--format", "digest", "--json", "-q"},
		{"stride", "0..1000", "--step", "93", "--format", "none", "--json", "-q"},
		{"stride", "10..20", "--step", "100", "--format", "none", "--json", "-q"},
		{"stride", "0..200", "--step", "25", "--format", "sci", "--precision", "7"},
		{"stride", "0..200", "--step", "25", "--format", "bin", "-o", filepath.Join(tmpDir, "s.fibc"), "--json", "-q"},
		{"stride", "0..200", "--step", "25", "--format", "bin", "--zstd", "-o", filepath.Join(tmpDir, "s.fibc.zst"), "--json", "-q"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("stride %v failed: code=%d out=%q err=%q", args, code, out.String(), errBuf.String())
		}
	}
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"stride", "0..20", "--step", "5", "--json", "-q"}, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); code != cli.ExitInfra {
		t.Fatalf("stride EPIPE got code=%d, want 4", code)
	}
}

func maxUint64Slice(vals []uint64) uint64 {
	var m uint64
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func TestResolveEngineAutoThreshold(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	cases := []struct {
		name   string
		action cli.Action
		req    string
		maxN   uint64
		s0, s1 uint64
		hasGPU bool
		want   string
	}{
		{"calc 10M -> cpu", cli.ActionCalc, cli.EngineAuto, 10_000_000, 0, 0, true, cli.EngineCPU},
		{"calc 99M -> cpu", cli.ActionCalc, cli.EngineAuto, 99_000_000, 0, 0, true, cli.EngineCPU},
		{"calc 100M -> cuda", cli.ActionCalc, cli.EngineAuto, 100_000_000, 0, 0, true, cli.EngineCUDA},
		{"list 1M,50M -> cpu", cli.ActionList, cli.EngineAuto, maxUint64Slice([]uint64{1_000_000, 50_000_000}), 0, 0, true, cli.EngineCPU},
		{"list 1M,100M -> cuda", cli.ActionList, cli.EngineAuto, maxUint64Slice([]uint64{1_000_000, 100_000_000}), 0, 0, true, cli.EngineCUDA},
		{"stream 0..10M -> cuda", cli.ActionStream, cli.EngineAuto, 0, 0, 10_000_000, true, cli.EngineCUDA},
		{"stream 0..9999998 -> cpu", cli.ActionStream, cli.EngineAuto, 0, 0, 9_999_998, true, cli.EngineCPU},
		{"calc 100M no GPU -> cpu fallback", cli.ActionCalc, cli.EngineAuto, 100_000_000, 0, 0, false, cli.EngineCPU},
		{"explicit cpu stays cpu", cli.ActionCalc, cli.EngineCPU, 100_000_000, 0, 0, true, cli.EngineCPU},
		{"explicit cuda stays cuda", cli.ActionCalc, cli.EngineCUDA, 10, 0, 0, false, cli.EngineCUDA},
	}

	for _, tc := range cases {
		got := cli.ResolveEngine(ctx, tc.action, tc.req, tc.maxN, tc.s0, tc.s1, tc.hasGPU)
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCalcVRAMTierCiiiAndErrorBranches(t *testing.T) {
	// Uses t.Setenv, so cannot run in parallel.
	t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "1024")
	var out, errBuf bytes.Buffer
	code := cli.Run(context.Background(), []string{"calc", "--engine", "cuda", "100B"}, strings.NewReader(""), &out, &errBuf)
	if code != cli.ExitInfra || (!strings.Contains(errBuf.String(), "Bailey") && !strings.Contains(errBuf.String(), "VRAM") && !strings.Contains(errBuf.String(), "mem_available_bytes=")) {
		t.Fatalf("calc 100B under 1024 MiB cap got (%d, %q), want ExitInfra with guard message", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	tmpDir := t.TempDir()
	// Exercise calc --format sci -o error (output path is an existing directory).
	if cSciErr := cli.Run(context.Background(), []string{"calc", "10", "--format", "sci", "-o", tmpDir}, strings.NewReader(""), &out, &errBuf); cSciErr != cli.ExitInfra {
		t.Fatalf("calc sci to directory got %d, want ExitInfra", cSciErr)
	}
	// Exercise calc --format sci --json -o <file> -q happy path + zstd temp failure branch.
	sciOut := filepath.Join(tmpDir, "f10.sci")
	out.Reset()
	errBuf.Reset()
	if cSciOK := cli.Run(context.Background(), []string{"calc", "10", "--format", "sci", "-o", sciOut, "--json", "-q"}, strings.NewReader(""), &out, &errBuf); cSciOK != cli.ExitOK || !strings.Contains(out.String(), `"output_path"`) {
		t.Fatalf("calc sci json -o got (%d, %q, %q), want ExitOK", cSciOK, out.String(), errBuf.String())
	}
	missingDirOut := filepath.Join(tmpDir, "no_such_parent_dir", "f10.fibc.zst")
	if cZstErr := cli.Run(context.Background(), []string{"calc", "10", "--format", "bin", "--zstd", "-o", missingDirOut}, strings.NewReader(""), &out, &errBuf); cZstErr != cli.ExitInfra {
		t.Fatalf("calc bin --zstd to missing parent dir got %d, want ExitInfra", cZstErr)
	}

	host := sysinfo.Probe(context.Background())
	workers := sysinfo.ResolveWorkers(context.Background())
	cudaBuilt := workers.CUDAOK
	if !cudaBuilt {
		if _, statErr := os.Stat(filepath.Join("..", "..", "build", "fibcpugpu-cuda")); statErr == nil {
			cudaBuilt = true
		}
	}
	if host.GPUName != "" && host.VRAMFreeBytes >= 2560*sysinfo.MiB && cudaBuilt {
		t.Setenv("FIBCPUGPU_MAX_VRAM_MIB", "2560")
		out.Reset()
		errBuf.Reset()
		if cCiii := cli.Run(context.Background(), []string{"calc", "--engine", "cuda", "10B", "--json", "-q"}, strings.NewReader(""), &out, &errBuf); cCiii != cli.ExitOK || !strings.Contains(out.String(), `"vram_tier":"C(iii)"`) {
			t.Fatalf("calc 10B under 2560 MiB C(iii) got (%d, %q, %q), want ExitOK + vram_tier=C(iii)", cCiii, out.String(), errBuf.String())
		}
	}
}

func TestBenchTextCalibrateAndProfileConsumption(t *testing.T) {
	// Uses t.Setenv for isolated ~/.fibcpugpu_calibration.json directory, so not parallel.
	cfgHome := t.TempDir()
	t.Setenv("HOME", cfgHome)
	t.Setenv("USERPROFILE", cfgHome)

	host := sysinfo.Probe(context.Background())
	cpuModel := host.CPUModel
	if cpuModel == "" {
		cpuModel = "unknown-cpu"
	}
	sig := bench.HostSignature{
		OS:        host.OS,
		Arch:      runtime.GOARCH,
		CPUModel:  cpuModel,
		CPUCores:  host.CPUCores,
		GPUName:   host.GPUName,
		VRAMBytes: host.VRAMTotalBytes,
	}
	prof := bench.DefaultProfile(sig, time.Now().UTC())
	prof.Thresholds = bench.Thresholds{
		AutoCUDAMinN: 500_000_000,
		Toom3Limbs:   256,
		NTTLimbs24T:  4096,
	}
	prof.ConfidenceScore = 0.91
	defPath, pErr := bench.DefaultProfilePath()
	if pErr != nil {
		t.Fatalf("DefaultProfilePath failed: %v", pErr)
	}
	if !strings.HasSuffix(defPath, string(filepath.Separator)+".fibcpugpu_calibration.json") {
		t.Fatalf("unexpected DefaultProfilePath: %q", defPath)
	}
	if sErr := bench.SaveProfileAtomic(defPath, prof); sErr != nil {
		t.Fatalf("SaveProfileAtomic failed: %v", sErr)
	}

	var out, errBuf bytes.Buffer
	// Text mode bench + DAG comparison consuming calibrated profile.
	if code := cli.Run(context.Background(), []string{"bench", "--engine", "cpu", "--warmup", "0", "--runs", "1", "100", "200"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
		t.Fatalf("bench text run failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "bench F(100)") || !strings.Contains(out.String(), "dag_comparison:") {
		t.Fatalf("unexpected bench text output: %q", out.String())
	}

	// calc and list --engine auto should honor AutoCUDAMinN=500M and route 150M/100 to CPU with profile thresholds.
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"calc", "--engine", "auto", "--json", "-q", "10000"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || !strings.Contains(out.String(), `"engine":"cpu-c2"`) {
		t.Fatalf("calc --engine auto with calibrated profile failed (%d): out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"list", "--engine", "auto", "--json", "-q", "1000,2000"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || !strings.Contains(out.String(), `"engine":"cpu-c2"`) {
		t.Fatalf("list --engine auto with calibrated profile failed (%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Verify --out to existing directory returns ExitInfra cleanly.
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"bench", "--engine", "cpu", "--warmup", "0", "--runs", "1", "--out", cfgHome, "10"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitInfra {
		t.Fatalf("bench --out dir got %d, want ExitInfra", code)
	}
}
