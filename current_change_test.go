package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func checkContribution(t *testing.T, got, want float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > 1e-10 {
		t.Fatalf("got %g, want %g", got, want)
	}
}

func TestMarkerCurrentChange(t *testing.T) {
	// Each complete window lasts one second. Clipped windows also last
	// one second at each end. The final observation carries no current.
	type signal struct {
		seconds, count, high, low int
		clip, overlap             bool
	}
	capture := func(s signal) []byte {
		var csv bytes.Buffer
		fmt.Fprintln(&csv, "Time(s),Current(uA),D0")
		for i := 0; i <= s.seconds; i++ {
			ua, bit := s.low, 0
			if i > 0 && i%10 == 0 && i/10 <= s.count {
				ua, bit = s.high, 1
			}
			if s.clip && (i == 0 || i >= s.seconds-1) {
				ua, bit = 4, 1
			}
			// Another source straddles the first falling edge.
			if s.overlap && (i == 10 || i == 11) {
				ua += 20
			}
			fmt.Fprintf(&csv, "%d,%d,%d\n", i, ua, bit)
		}
		return csv.Bytes()
	}
	before := capture(signal{seconds: 100, count: 2, high: 10})
	zero, threshold := 0., 100.
	for _, tc := range []struct {
		name                       string
		after                      signal
		rate, charge, clipped, low float64
		status                     string
	}{
		{"cost", signal{seconds: 100, count: 2, high: 20}, 0, .2, 0, 0, "fail"},
		{"rate", signal{seconds: 100, count: 4, high: 10}, .2, 0, 0, 0, "fail"},
		{"low", signal{seconds: 100, count: 2, high: 10, low: 2}, 0, 0, 0, 1.96, "fail"},
		{"missed", signal{seconds: 100, count: 1, high: 10}, -.1, 0, 0, 0, "review"},
		{"overlap", signal{seconds: 100, count: 2, high: 10, overlap: true}, 0, .2, 0, .2, "fail"},
		{"mix", signal{seconds: 100, count: 3, high: 20, low: 1, clip: true}, .15, .25, .08, .95, "review"},
		{"longer", signal{seconds: 200, count: 4, high: 10}, 0, 0, 0, 0, "review"},
		{"signed", signal{seconds: 100, count: 2, high: -10}, 0, -.4, 0, 0, "pass"},
		{"zero charge", signal{seconds: 100, count: 2}, 0, -.2, 0, 0, "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := capture(tc.after)
			opts := Options{Marker: "D0", BudgetUA: &zero, ThresholdUA: &threshold}
			if tc.name == "missed" {
				opts.ExpectOperations = 2
			}
			check := func(a, b []byte, sign float64) *Report {
				t.Helper()
				r, err := CompareBytes(a, b, opts)
				if err != nil {
					t.Fatal(err)
				}
				c := r.Marker.CurrentChange
				if c == nil || c.RateUA == nil || c.ChargeUA == nil {
					t.Fatal("missing split")
				}
				if c.FewerOperations != (r.Marker.After.CompleteCount < r.Marker.Before.CompleteCount) {
					t.Fatal("wrong work count flag")
				}
				checkContribution(t, c.BeforeRateHz, float64(r.Marker.Before.CompleteCount)/r.Before.DurationS)
				checkContribution(t, c.AfterRateHz, float64(r.Marker.After.CompleteCount)/r.After.DurationS)
				checkContribution(t, *c.RateUA, sign*tc.rate)
				checkContribution(t, *c.ChargeUA, sign*tc.charge)
				checkContribution(t, c.CompleteUA, *c.RateUA+*c.ChargeUA)
				checkContribution(t, c.IncompleteUA, sign*tc.clipped)
				checkContribution(t, c.RestUA, sign*tc.low)
				checkContribution(t, r.DeltaUA, c.CompleteUA+c.IncompleteUA+c.RestUA)
				return r
			}
			r := check(before, after, 1)
			if r.Status != tc.status {
				t.Fatalf("%s, warnings %v", r.Status, r.Warnings)
			}
			check(after, before, -1)
			if tc.after.overlap {
				opts.ThresholdUA = nil
				opts.GroupByAmplitude = true
				if len(check(before, after, 1).Groups) == 0 {
					t.Fatal("expected overlapping pulse classification")
				}
			}
		})
	}
}

func TestMarkerCurrentChangeWithoutMeans(t *testing.T) {
	complete := []byte("Time(s),Current(uA),D0\n0,3,0\n1,5,1\n2,7,0\n")
	high := []byte("Time(s),Current(uA),D0\n0,3,1\n1,5,1\n2,7,1\n")
	low := []byte("Time(s),Current(uA),D0\n0,3,0\n1,5,0\n2,7,0\n")
	for _, tc := range []struct {
		a, b                []byte
		full, partial, rest float64
	}{
		{complete, high, -2.5, 4, -1.5},
		{high, complete, 2.5, -4, 1.5},
		{high, low, 0, -4, 4},
	} {
		r, err := CompareBytes(tc.a, tc.b, Options{Marker: "D0"})
		if err != nil || r.Status != "review" {
			t.Fatalf("%v %v", r, err)
		}
		c := r.Marker.CurrentChange
		data, err := json.Marshal(c)
		if err != nil || !bytes.Contains(data, []byte(`"rate_ua":null`)) || !bytes.Contains(data, []byte(`"charge_ua":null`)) {
			t.Fatalf("%s %v", data, err)
		}
		checkContribution(t, c.CompleteUA, tc.full)
		checkContribution(t, c.IncompleteUA, tc.partial)
		checkContribution(t, c.RestUA, tc.rest)
		checkContribution(t, r.DeltaUA, c.CompleteUA+c.IncompleteUA+c.RestUA)
	}
}

func TestMarkerCurrentChangeInvalid(t *testing.T) {
	const valid = "Time(s),Current(uA),D0\n0,0,0\n1,5,1\n2,0,0\n"
	for _, bad := range []string{"1,,1", "1,NaN,1", "1,+Inf,1", "1,5,", "NaN,5,1"} {
		csv := strings.Replace(valid, "1,5,1", bad, 1)
		r, err := CompareBytes([]byte(valid), []byte(csv), Options{Marker: "D0"})
		if err == nil || r != nil || !strings.Contains(err.Error(), "after: line 3:") {
			t.Fatalf("%q: %v %v", bad, r, err)
		}
	}
}

func TestSmallClippedCharge(t *testing.T) {
	// Recovering clipped charge by subtracting complete from active would lose it.
	input := []byte("Time(s),Current(uA),D0\n0,1e-8,1\n1,0,0\n2,1e12,1\n3,0,0\n")
	r, err := CompareBytes(input, input, Options{Marker: "D0"})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Marker.Before.IncompleteChargeUC; got != 1e-8 {
		t.Fatal(got)
	}
}
