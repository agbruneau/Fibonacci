package testutil

import (
	"os"
	"testing"
)

func TestUnsetenvRestoresState(t *testing.T) {
	const keySet = "FIBCALC_TESTUTIL_UNSETENV_SET"
	const keyAbsent = "FIBCALC_TESTUTIL_UNSETENV_ABSENT"

	t.Setenv(keySet, "original")
	if err := os.Unsetenv(keyAbsent); err != nil {
		t.Fatalf("setup unset %s: %v", keyAbsent, err)
	}

	t.Run("unsets previously set variable", func(t *testing.T) {
		Unsetenv(t, keySet)
		if _, ok := os.LookupEnv(keySet); ok {
			t.Fatalf("%s still present after Unsetenv", keySet)
		}
	})
	if got, ok := os.LookupEnv(keySet); !ok || got != "original" {
		t.Fatalf("%s after cleanup = (%q, %v), want (\"original\", true)", keySet, got, ok)
	}

	t.Run("unsets previously absent variable", func(t *testing.T) {
		Unsetenv(t, keyAbsent)
		if _, ok := os.LookupEnv(keyAbsent); ok {
			t.Fatalf("%s unexpectedly present after Unsetenv", keyAbsent)
		}
	})
	if _, ok := os.LookupEnv(keyAbsent); ok {
		t.Fatalf("%s should remain absent after cleanup", keyAbsent)
	}
}
