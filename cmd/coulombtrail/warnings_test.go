package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	trail "github.com/snopshot26/coulombtrail"
)

func TestWarningOutput(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	writeBatchFile(t, b, "Time(s),Current(uA)\n0,56\n1,56\n")
	single := []string{"compare", a, b}
	batchArgs := []string{"batch", manifest}
	var out bytes.Buffer
	for _, args := range [][]string{single, batchArgs} {
		out.Reset()
		code, err := run(args, &out)
		if code != 3 || err != nil {
			t.Fatal(code, err)
		}
		for _, snippet := range []string{
			"Review: After: Fewer than 100 samples. Capture a longer trace.",
			"[after/few_samples] trace length (samples) 2, expected >= 100",
			"[pair/duration_mismatch] relative difference (%) 99, expected <= 10 (before 100 s, after 1 s)",
			"Repeat both captures with the same start trigger and workload window.",
		} {
			if !strings.Contains(out.String(), snippet) {
				t.Errorf("missing %q in %q", snippet, out.String())
			}
		}
	}
	var singleJSON trail.Report
	var batchJSON batchReport
	for _, test := range []struct {
		args   []string
		target any
	}{
		{[]string{"compare", "-json", "-", a, b}, &singleJSON},
		{[]string{"batch", "-json", "-", manifest}, &batchJSON},
	} {
		out.Reset()
		code, err := run(test.args, &out)
		if code != 3 || err != nil || json.Unmarshal(out.Bytes(), test.target) != nil || bytes.Count(out.Bytes(), []byte(`"warning_details"`)) != 1 {
			t.Fatalf("expected one pair with details, got %v %v %s", code, err, out.String())
		}
	}
	first := batchJSON.Pairs[0]
	if len(first.WarningDetails) != 2 || !slices.Equal(first.WarningDetails, singleJSON.WarningDetails) || !slices.Equal(first.Warnings, singleJSON.Warnings) || len(batchJSON.Pairs[1].WarningDetails) != 0 {
		t.Fatalf("batch and compare disagree: %+v", batchJSON.Pairs)
	}
}
