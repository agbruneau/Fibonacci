package config

import (
	"math"
	"testing"
)

func TestParseListSpec(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		spec, err := ParseListSpec("", "")
		if err != nil || spec.Count() != 0 {
			t.Fatalf("empty: got (%+v, %v)", spec, err)
		}
	})

	t.Run("single N as 0..N", func(t *testing.T) {
		t.Parallel()
		spec, err := ParseListSpec("100", "")
		if err != nil || !spec.IsRange || spec.Start != 0 || spec.End != 100 || spec.Count() != 101 || spec.MaxN() != 100 {
			t.Fatalf("list 100: got (%+v, %v)", spec, err)
		}
	})

	t.Run("list range A..B", func(t *testing.T) {
		t.Parallel()
		spec, err := ParseListSpec("10..25", "")
		if err != nil || !spec.IsRange || spec.Start != 10 || spec.End != 25 || spec.Count() != 16 || spec.MaxN() != 25 {
			t.Fatalf("list 10..25: got (%+v, %v)", spec, err)
		}
	})

	t.Run("range flag A..B", func(t *testing.T) {
		t.Parallel()
		spec, err := ParseListSpec("", "5..5")
		if err != nil || !spec.IsRange || spec.Start != 5 || spec.End != 5 || spec.Count() != 1 {
			t.Fatalf("range 5..5: got (%+v, %v)", spec, err)
		}
	})

	t.Run("arbitrary comma indices", func(t *testing.T) {
		t.Parallel()
		spec, err := ParseListSpec("0,10,93,5", "")
		if err != nil || spec.IsRange || spec.Count() != 4 || spec.MaxN() != 93 {
			t.Fatalf("list indices: got (%+v, %v)", spec, err)
		}
		want := []uint64{0, 10, 93, 5}
		for i, w := range want {
			if spec.Indices[i] != w {
				t.Errorf("index[%d] = %d, want %d", i, spec.Indices[i], w)
			}
		}
	})

	t.Run("invalid specs", func(t *testing.T) {
		t.Parallel()
		bad := []struct {
			list, rng string
		}{
			{"10", "0..10"},
			{"10..5", ""},
			{"", "10..5"},
			{"", "100"},
			{"1..2..3", ""},
			{"1..5,6", ""},
			{"1,,2", ""},
			{"1,abc", ""},
			{"abc..10", ""},
			{"10..abc", ""},
			{"-5", ""},
			{"+5", ""},
			{"010", ""},
			{"00", ""},
			{"0x10", ""},
			{"0b10", ""},
			{"1_000", ""},
			{"1e9", ""},
			{" 5 , 6 ", ""},
			{"5,5,10", ""},
			{"010..20", ""},
			{"10..020", ""},
			{" 5", ""},
			{"   ", ""},
			{"", " 0..5 "},
		}
		for _, tc := range bad {
			if _, err := ParseListSpec(tc.list, tc.rng); err == nil {
				t.Errorf("ParseListSpec(%q, %q) = nil, want error", tc.list, tc.rng)
			}
		}
	})

	t.Run("inverted ListSpec count", func(t *testing.T) {
		t.Parallel()
		s := ListSpec{IsRange: true, Start: 10, End: 5}
		if s.Count() != 0 {
			t.Errorf("Count() = %d, want 0", s.Count())
		}
	})

	t.Run("full uint64 range count saturates without overflow", func(t *testing.T) {
		t.Parallel()
		s := ListSpec{IsRange: true, Start: 0, End: math.MaxUint64}
		if got := s.Count(); got != math.MaxUint64 {
			t.Errorf("Count() = %d, want math.MaxUint64 (%d)", got, uint64(math.MaxUint64))
		}
	})

	t.Run("EffectiveFormat and EffectivePrecision", func(t *testing.T) {
		t.Parallel()
		if (AppConfig{Format: "BIN"}).EffectiveFormat() != FormatBin {
			t.Error("EffectiveFormat BIN")
		}
		if (AppConfig{Format: "sci"}).EffectiveFormat() != FormatSci {
			t.Error("EffectiveFormat sci")
		}
		if (AppConfig{}).EffectiveFormat() != FormatNone {
			t.Error("EffectiveFormat default")
		}
		if (AppConfig{Precision: 0}).EffectivePrecision() != DefaultPrecision {
			t.Error("EffectivePrecision default")
		}
		if (AppConfig{Precision: 99}).EffectivePrecision() != MaxPrecision {
			t.Error("EffectivePrecision clamp")
		}
		if (AppConfig{Precision: 12}).EffectivePrecision() != 12 {
			t.Error("EffectivePrecision 12")
		}
	})
}
