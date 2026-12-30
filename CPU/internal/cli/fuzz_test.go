package cli

import "testing"

func FuzzParseListSpec(f *testing.F) {
	f.Add("", "")
	f.Add("10", "")
	f.Add("0..10", "")
	f.Add("1,2,3,5", "")
	f.Add("", "5..20")
	f.Add("1..5,6", "")
	f.Add("10..5", "")
	f.Add("1,1", "")
	f.Add("010", "")
	f.Add("10", "1..5")

	f.Fuzz(func(t *testing.T, listStr, rangeStr string) {
		spec, err := ParseListSpec(listStr, rangeStr)
		if err != nil {
			return
		}
		if listStr != "" && rangeStr != "" {
			t.Fatalf("ParseListSpec accepted both list=%q and range=%q", listStr, rangeStr)
		}
		if spec.IsRange && spec.Start > spec.End {
			t.Fatalf("ParseListSpec returned inverted range %d..%d", spec.Start, spec.End)
		}
		_ = spec.Count()
		_ = spec.MaxN()
	})
}
