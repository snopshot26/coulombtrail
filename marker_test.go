package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	previous := [2]float64{}
	for i := 0; i <= count*2; i++ {
		m.observe(float64(i), i%2 != 0, previous)
		previous[0] = float64(i)
	}
	stats := m.finish()
	if stats.CompleteCount != count || stats.IncompleteCount != 0 || stats.MeanChargeUC == nil {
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
