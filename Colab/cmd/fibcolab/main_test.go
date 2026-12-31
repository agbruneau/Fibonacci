package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunMainSmoke(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if rc := runMain([]string{"version"}, &stdout, &stderr); rc != 0 {
		t.Fatalf("version rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stdout.String(), "fibcolab") {
		t.Errorf("unexpected version output: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if rc := runMain([]string{"version", "--json"}, &stdout, &stderr); rc != 0 {
		t.Fatalf("version --json rc=%d stderr=%s", rc, stderr.String())
	}
	var ver map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &ver); err != nil {
		t.Fatalf("version --json unmarshal failed: %v (raw=%s)", err, stdout.String())
	}
	if ver["schema_version"] != "fibcolab-v1" || ver["ok"] != true {
		t.Errorf("unexpected version --json payload: %+v", ver)
	}

	stdout.Reset()
	stderr.Reset()
	if rc := runMain([]string{"help", "plan"}, &stdout, &stderr); rc != 0 {
		t.Fatalf("help plan rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stdout.String(), "--gpu-profile") {
		t.Errorf("help plan missing --gpu-profile: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if rc := runMain([]string{"plan", "10B", "--gpu-profile", "L4", "--json"}, &stdout, &stderr); rc != 0 {
		t.Fatalf("plan 10B rc=%d stderr=%s", rc, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"n": "10000000000"`) {
		t.Errorf("expected string-encoded n in plan output: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if rc := runMain([]string{"run", "1M", "--tpu", "v5e1"}, &stdout, &stderr); rc != 2 {
		t.Errorf("--tpu rc=%d, want 2", rc)
	}
}
