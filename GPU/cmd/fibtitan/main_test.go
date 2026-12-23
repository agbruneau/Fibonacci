package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

func TestMainRunHelper(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"version"}, &out, &errOut); code != 0 {
		t.Fatalf("run(version) = %d, want 0 (stderr=%q)", code, errOut.String())
	}
	if !strings.Contains(out.String(), "fibtitan") {
		t.Errorf("unexpected version output: %q", out.String())
	}

	var out2, errOut2 bytes.Buffer
	if code := run(context.Background(), []string{"unknown-subcommand"}, &out2, &errOut2); code != 2 {
		t.Fatalf("run(unknown) = %d, want 2", code)
	}

	var out3, errOut3 bytes.Buffer
	if code := runWithSignals([]string{"help"}, &out3, &errOut3); code != 0 {
		t.Fatalf("runWithSignals(help) = %d, want 0", code)
	}

	origArgs := os.Args
	origExit := exitFunc
	var captured int
	exitFunc = func(code int) { captured = code }
	os.Args = []string{"fibtitan", "--version"}
	defer func() {
		os.Args = origArgs
		exitFunc = origExit
	}()
	main()
	if captured != 0 {
		t.Errorf("main(--version) exit code = %d, want 0", captured)
	}
}
