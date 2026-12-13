package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli"
)

func TestStreamSubcommandAllFormatsAndGuards(t *testing.T) {
	tmpDir := t.TempDir()
	var out, errBuf bytes.Buffer

	// 1. digest default (mod 2^64) -> precision must be null, modulus must be "2^64"
	if code := cli.Run(context.Background(), []string{"stream", "0..1000", "--format", "digest", "--json", "-q"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || errBuf.Len() != 0 {
		t.Fatalf("stream digest default failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	var doc cli.StreamJSON
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("invalid StreamJSON %q: %v", out.String(), err)
	}
	if doc.SchemaVersion != 1 || doc.Command != "stream" || doc.Count != 1001 || doc.Modulus == nil || *doc.Modulus != "2^64" || doc.Precision != nil || doc.Digest == nil {
		t.Fatalf("unexpected stream digest JSON: %+v", doc)
	}

	// 2. digest with --precision 34 -> modulus must be null, precision must be 34
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"stream", "0..500", "--format", "digest", "--precision", "34", "--json", "-q"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || errBuf.Len() != 0 {
		t.Fatalf("stream digest --precision 34 failed: code=%d err=%q", code, errBuf.String())
	}
	var docSci cli.StreamJSON
	if err := json.Unmarshal(out.Bytes(), &docSci); err != nil {
		t.Fatalf("invalid StreamJSON %q: %v", out.String(), err)
	}
	if docSci.Modulus != nil || docSci.Precision == nil || *docSci.Precision != 34 || docSci.Digest == nil {
		t.Fatalf("unexpected stream digest sci JSON: %+v", docSci)
	}

	// 3. digest non-JSON summary path
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(context.Background(), []string{"stream", "0..100", "--modulus", "10^9+7"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || !strings.Contains(out.String(), "digest=") {
		t.Fatalf("stream digest text failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 4. sci stdout, sci -o, sci --zstd stdout, sci --zstd -o (verify zero leftover .tmp)
	for _, args := range [][]string{
		{"stream", "0..300", "--format", "sci", "--precision", "7"},
		{"stream", "0..300", "--format", "sci", "--precision", "7", "-o", filepath.Join(tmpDir, "out.sci"), "--json", "-q"},
		{"stream", "0..300", "--format", "sci", "--precision", "19", "--zstd"},
		{"stream", "0..300", "--format", "sci", "--precision", "34", "--zstd", "-o", filepath.Join(tmpDir, "out.sci.zst"), "--json", "-q"},
		{"stream", "0..300", "--format", "sci", "--precision", "7", "-o", filepath.Join(tmpDir, "out_text.sci")},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("stream %v failed: code=%d err=%q", args, code, errBuf.String())
		}
	}
	entries, rErr := os.ReadDir(tmpDir)
	if rErr != nil {
		t.Fatalf("ReadDir: %v", rErr)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file %q", e.Name())
		}
	}

	// 5. sci-bin & mod (Mode A -o + verify, and Mode B stdout)
	fibsPath := filepath.Join(tmpDir, "s.fibs")
	fibmPath := filepath.Join(tmpDir, "m.fibm")
	for _, tc := range []struct {
		args   []string
		verify string
	}{
		{[]string{"stream", "0..300", "--format", "sci-bin", "--precision", "19", "-o", fibsPath, "--json", "-q"}, fibsPath},
		{[]string{"stream", "0..300", "--format", "mod", "--modulus", "crt2x32", "-o", fibmPath, "--json", "-q"}, fibmPath},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc.args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("stream %v failed: code=%d err=%q", tc.args, code, errBuf.String())
		}
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), []string{"verify", "--json", "-q", tc.verify}, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK {
			t.Fatalf("verify %s failed: code=%d err=%q", tc.verify, code, errBuf.String())
		}
	}
	for _, args := range [][]string{
		{"stream", "0..10", "--format", "sci-bin"},
		{"stream", "0..10", "--format", "mod", "--modulus", "18446744073709551557"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), args, strings.NewReader(""), &out, &errBuf); code != cli.ExitOK || out.Len() < 64 {
			t.Fatalf("stream stdout %v failed: code=%d len=%d err=%q", args, code, out.Len(), errBuf.String())
		}
	}

	// 6. Infra & preflight guards -> ExitInfra (4), Cancel -> ExitCanceled (5), EPIPE -> ExitInfra (4)
	missingDir := filepath.Join(tmpDir, "missing_dir_t06", "x.fibs")
	for _, tc := range [][]string{
		{"stream", "0..10", "--engine", "cuda"},
		{"stream", "5260000000001..5260000000010", "--format", "sci"},
		{"stream", "0..10", "--format", "sci-bin", "-o", missingDir},
		{"stream", "0..10", "--format", "sci", "--zstd", "-o", missingDir},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc, strings.NewReader(""), &out, &errBuf); code != cli.ExitInfra {
			t.Fatalf("%v got code=%d, want ExitInfra (4)", tc, code)
		}
	}

	for _, tc := range [][]string{
		{"stream", "0..10", "--format", "digest", "--json", "-q"},
		{"stream", "0..10", "--format", "sci"},
		{"stream", "0..10", "--format", "sci-bin"},
		{"stream", "0..10", "--format", "mod"},
	} {
		errBuf.Reset()
		if code := cli.Run(context.Background(), tc, strings.NewReader(""), errWriter{err: syscall.EPIPE}, &errBuf); code != cli.ExitInfra {
			t.Fatalf("stream %v EPIPE got code=%d, want 4", tc, code)
		}
	}

	ctxCancel, cancel := context.WithCancel(context.Background())
	cancel()
	errBuf.Reset()
	if code := cli.Run(ctxCancel, []string{"stream", "0..10"}, strings.NewReader(""), &out, &errBuf); code != cli.ExitCanceled {
		t.Fatalf("canceled stream got code=%d, want 5", code)
	}
}
