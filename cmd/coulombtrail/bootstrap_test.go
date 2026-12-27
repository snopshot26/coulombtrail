package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapPercentiles(t *testing.T) {
	values := []float64{-20, 0, 40}
	if lo, hi := quantile40(values, 1), quantile40(values, 39); lo != -19 || hi != 38 {
		t.Fatalf("interpolated limits: %g, %g", lo, hi)
	}
	if d := bootstrapMean([]float64{1e20, 1, -1e20, -2, 1, 2, 3, 4, 5, 6}, 1000); d.Mean != 2 {
		t.Fatalf("lost signed changes: %+v", d)
	}
	// Seed 1, in this order, gives integer sums -211 and 374 at
	// zero-based ranks 25 and 975 of the 1001 resamples.
	d := bootstrapMean([]float64{2, 16, -4, 41, 9, 74, -100, 1, 30, 53}, 1001)
	if *d != (meanInterval{12.2, -21.1, 37.4, false}) {
		t.Fatalf("unexpected seeded sample: %+v", d)
	}
}

func TestBootstrapNarrowIntervalText(t *testing.T) {
	var out bytes.Buffer
	b := bootstrapReport{Resamples: 1000, Seed: 1, DeltaUA: &meanInterval{1.0000002, 1.0000001, 1.0000003, false}}
	b.writeText(&out)
	if !strings.Contains(out.String(), "+1.0000002 [+1.0000001, +1.0000003]") {
		t.Fatalf("narrow interval rounded away: %s", out.String())
	}
}

func bootstrapFixture(t *testing.T, count int) string {
	t.Helper()
	dir := t.TempDir()
	var rows strings.Builder
	rows.WriteString("before,after\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&rows, "a%d,b%d\n", i, i)
		// Pair deltas alternate -8 and +2. Each operation lasts two
		// seconds, with twice as many operations in the positive group.
		before := 100 + i*10
		after := before - 8 + 10*(i%2)
		for side, current := range map[string]int{"a": before, "b": after} {
			var data strings.Builder
			data.WriteString("Time(s),Current(uA),D0\n")
			for s := 0; s <= 120; s++ {
				marker := 0
				if pos := s % (8 - 4*(i%2)); pos == 1 || pos == 2 {
					marker = 1
				}
				fmt.Fprintf(&data, "%d,%d,%d\n", s, current, marker)
			}
			writeBatchFile(t, filepath.Join(dir, fmt.Sprintf("%s%d", side, i)), data.String())
		}
	}
	path := filepath.Join(dir, "pairs.csv")
	writeBatchFile(t, path, rows.String())
	return path
}

func TestPairedBootstrap(t *testing.T) {
	path := bootstrapFixture(t, 10)
	// K positive rows in a draw follows Binomial(10, 1/2). Its 2.5th
	// and 97.5th percentiles are 2 and 8. The sampled mean is K-8.
	args := []string{"batch", "-marker", "D0", "-budget-ua", "1", "-bootstrap", "10000", "-json", "-", path}
	var out, repeat bytes.Buffer
	code, err := run(args, &out)
	var r batchReport
	if code != 1 || err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Bootstrap == nil ||
		r.Status != "fail" || len(r.Pairs) != 10 || r.DeltaUA != (deltaStats{-8, -3, 2}) {
		t.Fatalf("expected failure despite improved mean: %d %v %s", code, err, out.String())
	}
	b := r.Bootstrap
	if b.Seed != 1 || b.Resamples != 10000 || b.Method != "paired_percentile" || b.Confidence != .95 ||
		b.DeltaUA == nil || *b.DeltaUA != (meanInterval{-3, -6, 0, false}) ||
		b.DeltaMeanChargeUC == nil || *b.DeltaMeanChargeUC != (meanInterval{-6, -12, 0, false}) {
		t.Fatalf("unexpected bootstrap: %s", out.String())
	}
	if code, err = run(args, &repeat); code != 1 || err != nil || !bytes.Equal(out.Bytes(), repeat.Bytes()) {
		t.Fatalf("not reproducible: %d %v %s", code, err, repeat.String())
	}
}

func TestBootstrapDegenerateAndOptional(t *testing.T) {
	path := bootstrapFixture(t, 10)
	for i := 1; i < 10; i += 2 {
		writeBatchFile(t, filepath.Join(filepath.Dir(path), fmt.Sprintf("a%d", i)), readCapture(t, path, "a0"))
		writeBatchFile(t, filepath.Join(filepath.Dir(path), fmt.Sprintf("b%d", i)), readCapture(t, path, "b0"))
	}
	var out bytes.Buffer
	code, err := run([]string{"batch", "-json", "-", path}, &out)
	if code != 0 || err != nil || strings.Contains(out.String(), "bootstrap") {
		t.Fatalf("default output: %d %v %s", code, err, out.String())
	}
	out.Reset()
	dest := filepath.Join(filepath.Dir(path), "report.json")
	code, err = run([]string{"batch", "-budget-ua", "-8", "-bootstrap", "1000", "-json", dest, path}, &out)
	var r batchReport
	data, readErr := os.ReadFile(dest)
	if code != 0 || err != nil || readErr != nil || json.Unmarshal(data, &r) != nil || r.Status != "pass" ||
		r.Bootstrap == nil || r.Bootstrap.DeltaUA == nil || *r.Bootstrap.DeltaUA != (meanInterval{-8, -8, -8, true}) ||
		r.Bootstrap.DeltaMeanChargeUC != nil || !strings.Contains(out.String(), "[-8, -8] µA (degenerate)") {
		t.Fatalf("constant changes: %d %v %v %s %s", code, err, readErr, out.String(), data)
	}
}

func readCapture(t *testing.T, path, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(path), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBootstrapReview(t *testing.T) {
	path := bootstrapFixture(t, 10)
	raw := readCapture(t, path, "b9")
	for _, data := range []string{
		strings.ReplaceAll(raw, ",1\n", ",0\n"), // No complete operations.
		strings.TrimSuffix(raw, "0\n") + "1\n",  // Incomplete final operation, numeric charge delta.
	} {
		writeBatchFile(t, filepath.Join(filepath.Dir(path), "b9"), data)
		var out bytes.Buffer
		code, err := run([]string{"batch", "-bootstrap", "1000", "-marker", "D0", "-budget-ua", "-10", "-json", "-", path}, &out)
		var r batchReport
		if code != 3 || err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Status != "review" ||
			len(r.Pairs) != 10 || r.Pairs[0].Status != "fail" || r.Bootstrap == nil || r.Bootstrap.UnavailableReason == "" ||
			r.Bootstrap.DeltaUA != nil || r.Bootstrap.DeltaMeanChargeUC != nil {
			t.Fatalf("must withhold both intervals: %d %v %s", code, err, out.String())
		}
	}
}

func TestBootstrapInvalid(t *testing.T) {
	path := bootstrapFixture(t, 9)
	dest := filepath.Join(filepath.Dir(path), "report.json")
	writeBatchFile(t, dest, "original")
	for _, n := range []string{"-1", "0", "999", "100001", "1.5", "NaN", "1000"} {
		var out bytes.Buffer
		code, err := run([]string{"batch", "-bootstrap", n, "-json", dest, path}, &out)
		if code != 2 || err == nil || out.Len() != 0 || readCapture(t, path, "report.json") != "original" ||
			(strings.Contains(err.Error(), "at least 10") != (n == "1000")) {
			t.Fatalf("expected rejection of %s with nine pairs: %d %v %s", n, code, err, out.String())
		}
	}
	var out bytes.Buffer
	if code, err := run([]string{"batch", "-bootstrap", "100000", bootstrapFixture(t, 101)}, &out); code != 2 ||
		err == nil || !strings.Contains(err.Error(), "10000000") || out.Len() != 0 {
		t.Fatalf("expected draw limit: %d %v %s", code, err, out.String())
	}
}
