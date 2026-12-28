package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestMarkerWeighting(t *testing.T) {
	// Two complete operations of unequal length. The last sample closes
	// the second operation but its current contributes no charge.
	before := []byte("\ufeff TX enable ;Time(ms);Current(mA)\n" +
		"0;100;0,005\n\"1\";101;0,002\n1;102,1;-0,001\n0;103;0,006\n1;104;0,004\n0;105;1\n")
	after := []byte("Time(ms),Current(uA),TX enable\n0,5,0\n1,3,1\n2.1,-1,1\n3,6,0\n4,4,1\n5,1000,0\n")
	threshold := 2000.
	r, err := CompareBytes(before, after, Options{Marker: "TX enable", ThresholdUA: &threshold})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Groups) != 0 || r.Marker == nil || r.Marker.Column != "TX enable" {
		t.Fatalf("unexpected marker or groups: %v %v", r.Marker, r.Groups)
	}
	for i, m := range []MarkerStats{r.Marker.Before, r.Marker.After} {
		if m.CompleteCount != 2 || m.IncompleteCount != 0 {
			t.Fatal(m)
		}
		active := []float64{.0053, .0064}[i]
		near(t, m.ActiveChargeUC, active)
		near(t, m.ActiveDurationS, .003)
		near(t, *m.ActiveMeanUA, active/.003)
		near(t, m.RestChargeUC, .011)
		near(t, m.RestDurationS, .002)
		near(t, *m.RestMeanUA, 5.5)
		near(t, *m.MeanChargeUC, active/2)
		near(t, *m.MeanDurationS, .0015)
		trace := []Trace{r.Before, r.After}[i]
		near(t, m.ActiveChargeUC+m.RestChargeUC, trace.MeanUA*trace.DurationS)
	}
	near(t, *r.Marker.DeltaMeanChargeUC, .00055)
}

func TestMarkerEdges(t *testing.T) {
	capture := func(levels string) []byte {
		var buf bytes.Buffer
		fmt.Fprintln(&buf, "Time(s),D0,Current(uA)")
		for i, bit := range levels {
			fmt.Fprintf(&buf, "%d,%c,2\n", i, bit)
		}
		return buf.Bytes()
	}
	low := strings.Repeat("0", 97)
	before := capture("011" + low)
	budget := 0.
	for _, c := range []struct {
		levels                        string
		complete, incomplete, seconds int
		meanDuration                  float64
		status                        string
	}{
		{"011" + low, 1, 0, 2, 2, "pass"},
		{low + "010", 1, 0, 1, 1, "pass"},
		{low + "000", 0, 0, 0, 0, "review"},
		{low + "001", 0, 1, 0, 0, "review"},
		{strings.Repeat("1", 100), 0, 1, 99, 0, "review"},
		{"1" + low + "11", 0, 2, 2, 0, "review"},
		{"110100" + low[:92] + "11", 1, 2, 4, 1, "review"},
	} {
		r, err := CompareBytes(before, capture(c.levels), Options{Marker: "D0", BudgetUA: &budget})
		if err != nil {
			t.Fatal(err)
		}
		m := r.Marker.After
		if r.Status != c.status || m.CompleteCount != c.complete || m.IncompleteCount != c.incomplete {
			t.Fatalf("levels %s: got %s %+v %v", c.levels, r.Status, m, r.Warnings)
		}
		near(t, m.ActiveChargeUC, 2*float64(c.seconds))
		near(t, m.RestChargeUC, 2*float64(99-c.seconds))
		if (m.RestMeanUA == nil) != (c.seconds == 99) || (m.ActiveMeanUA == nil) != (c.seconds == 0) {
			t.Fatalf("missing mean current: %+v", m)
		}
		if c.complete == 0 {
			if m.MeanDurationS != nil || m.MeanChargeUC != nil || r.Marker.DeltaMeanChargeUC != nil {
				t.Fatalf("expected null means and delta: %+v", r.Marker)
			}
		} else {
			near(t, *m.MeanDurationS, c.meanDuration)
			near(t, *m.MeanChargeUC, c.meanDuration*2)
			near(t, *r.Marker.DeltaMeanChargeUC, c.meanDuration*2-4)
		}
	}
}

func TestMarkerValidationAndOptIn(t *testing.T) {
	const valid = "Time(s),Current(uA),D0\n0,1,0\n1,1,1\n2,1,0\n"
	for _, tc := range []struct{ column, after, want string }{
		{"D0", strings.Replace(valid, "D0", "d0", 1), "missing marker"},
		{"D0", strings.Replace(valid, "D0", "D0, D0 ", 1), "ambiguous marker"},
		{"Time(s)", valid, "separate"},
		{"Current(uA)", valid, "separate"},
		{" ", valid, "blank"},
	} {
		_, err := CompareBytes([]byte(valid), []byte(tc.after), Options{Marker: tc.column})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.column, err)
		}
	}
	for _, bad := range []string{"", "1.0", "-1", "+1", "01", "true", "\"2\""} {
		other := []byte(strings.Replace(valid, "2,1,0", "2,1,"+bad, 1))
		_, err := CompareBytes([]byte(valid), other, Options{Marker: "D0"})
		if err == nil || !strings.Contains(err.Error(), "after: line 4: marker") {
			t.Errorf("%q: %v", bad, err)
		}
		r, err := CompareBytes([]byte(valid), other, Options{})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(r)
		if err != nil || bytes.Contains(data, []byte(`"marker"`)) {
			t.Fatal("expected original unmarked JSON")
		}
	}
}

func TestManyZeroChargeOperations(t *testing.T) {
	// Complete zero-charge runs are valid measurements, even when their
	// count exceeds any of the reservoirs used by pulse classification.
	const count = 70000
	var m markerAccumulator
	seen := 0
	m.sink = func(event OperationEvent) error {
		seen++
		if !event.Complete || event.Index != seen || event.DurationS != 1 || event.ChargeUC != 0 {
			t.Fatal(event)
		}
		return nil
	}
	for i := 0; i <= count*2; i++ {
		if err := m.observe(float64(i), float64(min(i, 1)), 0, i%2 != 0, timestamp{}); err != nil {
			t.Fatal(err)
		}
	}
	stats := m.stats()
	if seen != count || stats.CompleteCount != count || stats.IncompleteCount != 0 || stats.MeanChargeUC == nil {
		t.Fatalf("lost operations: %+v", stats)
	}
	near(t, *stats.MeanChargeUC, 0)
	near(t, *stats.MeanDurationS, 1)
}

func TestQuotedTSVEmptyFields(t *testing.T) {
	// D1 is unused. Preserve its position even if it has no name or value.
	good := []byte("Time(s)\tCurrent(uA)\tD0\tD1\tD2\n" +
		"0\t\"1\"\t0\t\t0\n1\t\"1\"\t1\t\t0\n2\t\"1\"\t0\t\t0\n")
	missing := []byte("Time(s)\tCurrent(uA)\tD0\t\tD2\n" +
		"0\t\"1\"\t\t0\t0\n1\t\"1\"\t\t1\t0\n2\t\"1\"\t\t0\t0\n")
	opts := Options{Marker: "D0"}
	if _, err := CompareBytes(missing, missing, opts); err == nil || !strings.Contains(err.Error(), "marker column 3") {
		t.Fatalf("empty D0 must not read the next channel: %v", err)
	}
	r, err := CompareBytes(good, good, opts)
	if err != nil || r.Marker.Before.CompleteCount != 1 {
		t.Fatalf("unexpected result for empty unused channel: %v, %v", r, err)
	}
	near(t, *r.Marker.Before.MeanChargeUC, 1)
}

func TestMarkerAcquisitionChecks(t *testing.T) {
	capture := func(levels string) []byte {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(s),D0,Current(uA)")
		for i, bit := range strings.Repeat("0", 200) + levels {
			fmt.Fprintf(&data, "%d.%d,%c,2\n", i/10, i%10, bit)
		}
		return data.Bytes()
	}
	// Decimal seconds near 20 s give duration roundoff in both directions.
	good := capture("011001100")
	opts := Options{Marker: "D0", ExpectOperations: 2, MinOperationUS: 200000, MaxOperationUS: 200000}
	r, err := CompareBytes(good, good, opts)
	if err != nil || r.Status != "compared" {
		t.Fatalf("inclusive bounds: %v %+v", err, r)
	}
	budget := -1.
	opts.BudgetUC = &budget
	// The mean duration and operation count still match. Check individual runs.
	r, err = CompareBytes(good, capture("010011100"), opts)
	if err != nil || r.Status != "review" || len(r.Warnings) != 2 ||
		!strings.Contains(r.Warnings[0], "After: Complete marker operations shorter than 200000 µs: 1") ||
		!strings.Contains(r.Warnings[1], "After: Complete marker operations longer than 200000 µs: 1") {
		t.Fatalf("duration warnings: %v %+v", err, r)
	}
	m := r.Marker
	if m.After.TooShortCount != 1 || m.After.TooLongCount != 1 || m.After.CompleteCount != 2 {
		t.Fatalf("wrong counts: %+v", m.After)
	}
	near(t, *m.After.MeanChargeUC, .4)
	near(t, m.After.MaxOperation.ChargeUC, .6)
	near(t, *m.DeltaMeanChargeUC, 0)
	// A clipped last operation must count as neither complete nor too short.
	r, err = CompareBytes(capture("011000011"), good, opts)
	if err != nil || r.Status != "review" || len(r.Warnings) != 2 ||
		!strings.Contains(r.Warnings[1], "Before: Expected 2 complete marker operations, observed 1") ||
		r.Marker.Before.IncompleteCount != 1 || r.Marker.Before.TooShortCount != 0 {
		t.Fatalf("missing edge: %v %+v", err, r)
	}
	r, err = CompareBytes(good, capture("010011100"), Options{Marker: "D0"})
	if err != nil || r.Status != "compared" {
		t.Fatalf("default mode: %v %+v", err, r)
	}
	data, err := json.Marshal(r.Marker)
	if err != nil || bytes.Contains(data, []byte("expect_operations")) || bytes.Contains(data, []byte("operation_us")) || bytes.Contains(data, []byte("too_")) {
		t.Fatalf("unexpected default fields: %v %s", err, data)
	}
}

func TestInvalidMarkerChecks(t *testing.T) {
	for _, opts := range []Options{
		{ExpectOperations: 1}, {MinOperationUS: 1}, {MaxOperationUS: 1},
		{Marker: "D0", ExpectOperations: -1}, {Marker: "D0", MinOperationUS: -1},
		{Marker: "D0", MaxOperationUS: math.Inf(1)}, {Marker: "D0", MinOperationUS: math.NaN()},
		{Marker: "D0", MinOperationUS: 2, MaxOperationUS: 1},
	} {
		if _, err := CompareBytes(nil, nil, opts); err == nil || strings.Contains(err.Error(), "before:") {
			t.Errorf("%+v should fail before reading inputs: %v", opts, err)
		}
	}
}

func TestMarkerBoundsIgnoreTimestampOrigin(t *testing.T) {
	capture := func(origin, period int) []byte {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(s),D0,Current(uA)")
		for i := 0; i < 200; i++ {
			bit := 0
			if i%period == 1 {
				bit = 1
			}
			fmt.Fprintf(&data, "%d.%03d,%d,2\n", origin, i, bit)
		}
		return data.Bytes()
	}
	budget := 0.
	for _, tc := range []struct {
		origin, period int
		minUS, maxUS   float64
		short, long    int
		status         string
	}{
		{0, 10, 1000, 1000, 0, 0, "pass"},
		{20, 10, 1000, 1000, 0, 0, "pass"},
		{1700000000, 10, 1000, 1000, 0, 0, "pass"},
		{1700000000, 200, 1000.05, 0, 1, 0, "review"},
		{1700000000, 200, 0, 999.95, 0, 1, "review"},
	} {
		raw := capture(tc.origin, tc.period)
		r, err := CompareBytes(raw, raw, Options{Marker: "D0", MinOperationUS: tc.minUS, MaxOperationUS: tc.maxUS, BudgetUC: &budget})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []MarkerStats{r.Marker.Before, r.Marker.After} {
			if r.Status != tc.status || m.CompleteCount != 200/tc.period || m.TooShortCount != tc.short || m.TooLongCount != tc.long {
				t.Errorf("%+v: got %s, %+v", tc, r.Status, m)
			}
		}
	}
}

func TestExpectedOperationsSafeInteger(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("int already limits counts to safe values")
	}
	maxSafe := int64(1<<53 - 1)
	opts := Options{Marker: "D0", ExpectOperations: int(maxSafe)}
	if err := opts.validateMarkerChecks(); err != nil {
		t.Fatal(err)
	}
	opts.ExpectOperations++
	if _, err := CompareBytes(nil, nil, opts); err == nil || !strings.Contains(err.Error(), "-expect-operations") {
		t.Fatalf("unsafe integer accepted: %v", err)
	}
}

func TestMarkerDecimalEdges(t *testing.T) {
	// The quoted decimal comma and exponent must survive normalization.
	capture := func(rise string) []byte {
		var data bytes.Buffer
		fmt.Fprintf(&data, "Time(ns);D0;Current(uA)\n-1000;0;2\n%q;1;2\n", rise)
		for i := 1; i <= 100; i++ {
			fmt.Fprintf(&data, "%d;0;2\n", i*1000)
		}
		return data.Bytes()
	}
	opts := Options{Marker: "D0", MinOperationUS: 1, MaxOperationUS: 1}
	r, err := CompareBytes(capture("1,0e-6"), capture("-1,1E-6"), opts)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "review" || len(r.Warnings) != 1 || r.Marker.After.TooLongCount != 1 {
		t.Fatalf("expected only the edge beyond 1 fs to be flagged: %v", r.Warnings)
	}
	for _, rise := range []string{"1e-100000", strings.Repeat("0", 129)} {
		raw := capture(rise)
		r, err := CompareBytes(raw, raw, opts)
		if err != nil || r.Status != "review" || len(r.Warnings) != 2 || !strings.Contains(r.Warnings[0], "Could not check") {
			t.Fatalf("unchecked edges need review: %v %+v", err, r)
		}
		r, err = CompareBytes(raw, raw, Options{Marker: "D0", ExpectOperations: 1})
		if err != nil || r.Status != "compared" {
			t.Fatalf("count-only check: %v %+v", err, r)
		}
	}
}
