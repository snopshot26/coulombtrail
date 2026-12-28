package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWarningDetails(t *testing.T) {
	// Before has a constant high marker and a long pulse at the start.
	// After has three short, irregular pulses. Its marker includes a short
	// operation, a long one and an edge too long for exact decimal checks.
	const header = "Time(us),Current(uA),D0\n"
	var a, b bytes.Buffer
	a.WriteString(header)
	b.WriteString(header)
	for i := 0; i <= 100; i++ {
		current := 0
		if i < 40 || i == 100 {
			current = 10
		}
		fmt.Fprintf(&a, "%d,%d,1\n", i, current)
	}
	for i := 0; i < 90; i++ {
		current, bit := 0, 0
		if i == 10 || i == 20 || i == 50 {
			current = 10
		}
		if i == 1 || i == 3 || i == 4 || i == 5 || i == 7 {
			bit = 1
		}
		if i == 7 {
			b.WriteString(strings.Repeat("0", 129))
		}
		fmt.Fprintf(&b, "%d,%d,%d\n", min(2*i, 177), current, bit)
	}
	budget := -10.
	r, err := CompareBytes(a.Bytes(), b.Bytes(), Options{
		BudgetUA: &budget, Marker: "D0", ExpectOperations: 3,
		MinOperationUS: 4, MaxOperationUS: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		scope, code string
		measured    float64
		rule        string
		expected    float64
		unit        string
	}{
		{"before", "marker_incomplete", 1, "=", 0, "operations"},
		{"before", "marker_no_complete", 0, ">=", 1, "operations"},
		{"before", "marker_count", 0, "=", 3, "operations"},
		{"before", "pulse_boundary", 2, "=", 0, "endpoints"},
		{"before", "pulse_duty", 40, "<=", 35, "%"},
		{"before", "sparse_group", 1, ">=", 3, "pulses"},
		{"after", "marker_duration_unchecked", 1, "=", 0, "operations"},
		{"after", "marker_too_short", 2, ">=", 4, "µs"},
		{"after", "marker_too_long", 6, "<=", 4, "µs"},
		{"after", "sample_jitter", 50, "<=", 20, "%"},
		{"after", "few_samples", 90, ">=", 100, "samples"},
		{"after", "irregular_spacing", 50, ">=", 80, "%"},
		{"after", "narrow_pulse", 1, ">=", 1.9, "samples/pulse"},
		{"pair", "duration_mismatch", 7700. / 177, "<=", 10, "%"},
		{"pair", "interval_mismatch", 50, "<=", 10, "%"},
	}
	if r.Status != "review" || len(r.Warnings) != len(want) || len(r.WarningDetails) != len(want) {
		t.Fatalf("expected all review causes, got %s %v", r.Status, r.Warnings)
	}
	for i, w := range want {
		d := r.WarningDetails[i]
		if d.Scope != w.scope || d.Code != w.code || d.Rule != w.rule || d.Expected != w.expected || d.Unit != w.unit || d.Action == "" || d.Metric == "" {
			t.Errorf("warning %d = %+v, want %+v", i, d, w)
		}
		near(t, d.Measured, w.measured)
		if w.scope == "pair" {
			if d.Code == "duration_mismatch" {
				if d.Before != r.Before.DurationS || d.After != r.After.DurationS || d.PairUnit != "s" {
					t.Errorf("duration pair %+v", d)
				}
			} else if d.Before != r.Before.IntervalUS || d.After != r.After.IntervalUS || d.PairUnit != "µs" {
				t.Errorf("interval pair %+v", d)
			}
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Schema   int
		Status   string
		Warnings []string
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Schema != 1 || old.Status != "review" || !slices.Equal(old.Warnings, r.Warnings) {
		t.Fatalf("legacy reader: %+v %v", old, err)
	}
	if !bytes.Contains(raw, []byte(`"measured":0`)) || !bytes.Contains(raw, []byte(`"expected":0`)) {
		t.Fatal("zero evidence missing from JSON")
	}
}

func TestNoWarningDetailsWhenClean(t *testing.T) {
	var data bytes.Buffer
	if err := WriteDemo(&data, false); err != nil {
		t.Fatal(err)
	}
	r, err := CompareBytes(data.Bytes(), data.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r)
	if err != nil || bytes.Contains(raw, []byte("warning_details")) || !bytes.Contains(raw, []byte(`"warnings":[]`)) {
		t.Fatal("clean reports must keep the original JSON shape", err)
	}
}
