package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/cli"
)

type failingWriter struct{}

func (failingWriter) Write(_ []byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func assertPureASCIIAndLF(t *testing.T, s string) {
	t.Helper()
	if strings.Contains(s, "\r") {
		t.Errorf("output contains CR byte: %q", s)
	}
	if strings.Contains(s, "\x1b") {
		t.Errorf("output contains ANSI escape sequence: %q", s)
	}
	if strings.HasPrefix(s, "\xef\xbb\xbf") {
		t.Errorf("output contains UTF-8 BOM: %q", s)
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			t.Errorf("output contains non-ASCII byte 0x%02x at %d in %q", s[i], i, s)
		}
	}
}

func TestRenderRunHumanAndJSON(t *testing.T) {
	t.Parallel()

	roe := 0.12
	cross := true
	res := cli.RunResult{
		N:                    1000000,
		Engine:               cli.EngineCPUFlint,
		Target:               cli.TargetLocal,
		Accelerator:          "local",
		Bitlen:               694241,
		NumLimbs:             10848,
		SHA256:               strings.Repeat("a", 64),
		Sci:                  "1.953282e+208987",
		MaxROE:               nil,
		Verified:             true,
		ChallengePrimesCount: 8,
		CassiniOK:            true,
		DoublingOK:           true,
		FibCPUCrossCheck:     nil,
		ComputeMS:            1.5,
		VerifyMS:             0.25,
		WallMS:               2.0,
		CUDelta:              -0.5, // Must clamp to 0 per ADR-0001 D8.
	}

	var human bytes.Buffer
	if err := cli.RenderRun(&human, res, false); err != nil {
		t.Fatalf("RenderRun human error: %v", err)
	}
	assertPureASCIIAndLF(t, human.String())
	for _, want := range []string{"sci=1.953282e+208987\n", "max_roe=null\n", "fibcpu_cross_check=null\n", "cu_delta=0\n", "accelerator=local\n"} {
		if !strings.Contains(human.String(), want) {
			t.Errorf("human output missing %q:\n%s", want, human.String())
		}
	}

	res.MaxROE = &roe
	res.FibCPUCrossCheck = &cross
	var jsonBuf bytes.Buffer
	if err := cli.RenderRun(&jsonBuf, res, true); err != nil {
		t.Fatalf("RenderRun json error: %v", err)
	}
	assertPureASCIIAndLF(t, jsonBuf.String())
	var decoded map[string]any
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if decoded["schema_version"] != float64(2) {
		t.Errorf("schema_version = %v, want 2", decoded["schema_version"])
	}
	if decoded["cu_delta"] != float64(0) {
		t.Errorf("clamped cu_delta = %v, want 0", decoded["cu_delta"])
	}
	if decoded["max_roe"] != float64(0.12) {
		t.Errorf("max_roe = %v, want 0.12", decoded["max_roe"])
	}
}

func TestRenderVerifyBenchAndColab(t *testing.T) {
	t.Parallel()

	parity := true
	vRes := cli.VerifyResult{
		File:                 "contracts/fib_10.fibc",
		N:                    10,
		Bitlen:               6,
		NumLimbs:             1,
		SHA256:               strings.Repeat("b", 64),
		Sci:                  "5.500000e+01",
		Verified:             true,
		ChallengePrimesCount: 8,
		FibCPUCrossCheck:     &parity,
		ParityOK:             nil,
		VerifyMS:             0.42,
	}
	var out bytes.Buffer
	if err := cli.RenderVerify(&out, vRes, false); err != nil {
		t.Fatalf("RenderVerify human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if !strings.Contains(out.String(), "parity_ok=null\n") {
		t.Errorf("expected parity_ok=null in:\n%s", out.String())
	}

	out.Reset()
	if err := cli.RenderVerify(&out, vRes, true); err != nil {
		t.Fatalf("RenderVerify json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())

	// Non-ASCII UTF-8 paths (BMP + supplementary plane) must stay pure 7-bit ASCII in JSON
	// via \uXXXX escapes and round-trip losslessly via json.Unmarshal (GO-ANOM-14).
	utf8Path := "donn\u00e9es/fib_\U0001f680.fibc"
	vUTF8 := vRes
	vUTF8.File = utf8Path
	out.Reset()
	if err := cli.RenderVerify(&out, vUTF8, true); err != nil {
		t.Fatalf("RenderVerify UTF-8 json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	var decodedVerify cli.VerifyResult
	if err := json.Unmarshal(out.Bytes(), &decodedVerify); err != nil {
		t.Fatalf("unmarshal escaped UTF-8 JSON: %v", err)
	}
	if decodedVerify.File != utf8Path {
		t.Fatalf("UTF-8 JSON round-trip mismatch: got %q, want %q", decodedVerify.File, utf8Path)
	}

	bRes := cli.BenchResult{
		Engine:      cli.EngineCPUFlint,
		Target:      cli.TargetLocal,
		Accelerator: "local",
		Warmup:      1,
		Runs:        5,
		CUDelta:     -1,
		Results: []cli.BenchEntry{
			{
				N:         1000,
				Verified:  true,
				ComputeMS: cli.BenchStats{Min: 1, Median: 1.1, P95: 1.5, Max: 1.5},
				WallMS:    cli.BenchStats{Min: 2, Median: 2.1, P95: 2.5, Max: 2.5},
			},
		},
	}
	out.Reset()
	if err := cli.RenderBench(&out, bRes, false); err != nil {
		t.Fatalf("RenderBench human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if !strings.Contains(out.String(), "cu_before=null\n") || !strings.Contains(out.String(), "n=1000 verified=true ") {
		t.Errorf("unexpected RenderBench human output:\n%s", out.String())
	}

	out.Reset()
	bRes.Results = nil
	if err := cli.RenderBench(&out, bRes, true); err != nil {
		t.Fatalf("RenderBench json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if !strings.Contains(out.String(), `"results":[]`) {
		t.Errorf("expected empty JSON array for results: %s", out.String())
	}

	out.Reset()
	if err := cli.RenderColabStatus(&out, cli.ColabStatusResult{
		Sessions: []cli.ColabSession{{Name: "s1", Accelerator: "cpu", Orphan: true}},
	}, false); err != nil {
		t.Fatalf("RenderColabStatus human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())

	out.Reset()
	if err := cli.RenderColabStatus(&out, cli.ColabStatusResult{}, true); err != nil {
		t.Fatalf("RenderColabStatus json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())

	out.Reset()
	if err := cli.RenderColabUsage(&out, cli.ColabUsageResult{CUBalance: 100.5, CURatePerHour: 0.14, ActiveAssignments: 0}, false); err != nil {
		t.Fatalf("RenderColabUsage human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())

	out.Reset()
	if err := cli.RenderColabUsage(&out, cli.ColabUsageResult{}, true); err != nil {
		t.Fatalf("RenderColabUsage json error: %v", err)
	}

	out.Reset()
	if err := cli.RenderColabStopAll(&out, cli.ColabStopAllResult{Stopped: []string{"s1"}, Remaining: nil}, false); err != nil {
		t.Fatalf("RenderColabStopAll human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())

	out.Reset()
	if err := cli.RenderColabStopAll(&out, cli.ColabStopAllResult{}, true); err != nil {
		t.Fatalf("RenderColabStopAll json error: %v", err)
	}

	out.Reset()
	if err := cli.RenderColabDoctor(&out, cli.ColabDoctorResult{
		Checks: []cli.DoctorCheck{{ID: "wsl", OK: true, Detail: "Ubuntu 24.04"}},
	}, false); err != nil {
		t.Fatalf("RenderColabDoctor human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if out.String() != "check=wsl ok=true detail=Ubuntu 24.04\n" {
		t.Errorf("unexpected doctor human output: %q", out.String())
	}

	out.Reset()
	if err := cli.RenderList(&out, cli.ListResult{
		Engine:     cli.EngineCPUFlint,
		Target:     cli.TargetLocal,
		Mode:       cli.ListModeRange,
		Format:     cli.ListFormatBin,
		Precision:  7,
		Count:      11,
		FirstN:     0,
		LastN:      10,
		LastBitlen: 6,
		LastSci:    "5.500000e+01",
		TotalBits:  35,
		ExportBin:  "out.fibc",
		ComputeMS:  0.12,
		WallMS:     0.45,
	}, false); err != nil {
		t.Fatalf("RenderList human error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if !strings.Contains(out.String(), "count=11\n") || !strings.Contains(out.String(), "last_sci=5.500000e+01\n") {
		t.Errorf("unexpected RenderList human output:\n%s", out.String())
	}

	out.Reset()
	if err := cli.RenderList(&out, cli.ListResult{Engine: cli.EngineCPUFlint, Target: cli.TargetLocal, Mode: cli.ListModeRange, Format: cli.ListFormatNone, Count: 11}, true); err != nil {
		t.Fatalf("RenderList json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
	if !strings.Contains(out.String(), `"schema_version":2`) {
		t.Errorf("expected schema_version 2 in RenderList JSON: %s", out.String())
	}

	out.Reset()
	if err := cli.RenderColabDoctor(&out, cli.ColabDoctorResult{}, true); err != nil {
		t.Fatalf("RenderColabDoctor json error: %v", err)
	}
	assertPureASCIIAndLF(t, out.String())
}

func TestRenderStderrAndBrokenWriters(t *testing.T) {
	t.Parallel()

	var errBuf bytes.Buffer
	cli.RenderError(&errBuf, "line1\r\nline2\t\xc3\xa9")
	cli.RenderWarning(&errBuf, "warn\nmsg")
	cli.RenderProgress(&errBuf, "step 1")
	assertPureASCIIAndLF(t, errBuf.String())
	if !strings.Contains(errBuf.String(), "fibgpu: line1  line2 ??\n") {
		t.Errorf("unexpected sanitized error line: %q", errBuf.String())
	}

	// Broken stderr writer and nil writers must never panic.
	cli.RenderError(failingWriter{}, "ignored")
	cli.RenderWarning(failingWriter{}, "ignored")
	cli.RenderProgress(failingWriter{}, "ignored")
	cli.RenderError(nil, "ignored")
	cli.RenderWarning(nil, "ignored")
	cli.RenderProgress(nil, "ignored")
	if err := cli.RenderRun(nil, cli.RunResult{}, false); err != nil {
		t.Errorf("RenderRun(nil) unexpected error: %v", err)
	}
}
