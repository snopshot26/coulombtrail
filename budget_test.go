package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func TestOperationBudgets(t *testing.T) {
	capture := func(ua int) []byte {
		var csv bytes.Buffer
		fmt.Fprintln(&csv, "Time(s),Current(uA),D0")
		for i := 0; i <= 100; i++ {
			high := 0
			if i == 1 || i >= 98 && i < 100 {
				high = 1
			}
			fmt.Fprintf(&csv, "%d,%d,%d\n", i, ua, high)
		}
		return csv.Bytes()
	}
	// Current rises by 2 µA. Operations last 1 and 2 s, so mean charge
	// rises by 3 µC and maximum charge by 4 µC.
	before, after := capture(1), capture(3)
	limit := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		ua, uc *float64
		want   string
	}{
		{nil, nil, "compared"},
		{nil, limit(3), "pass"},
		{nil, limit(3 - 5e-10), "pass"},
		{nil, limit(3 - 2e-9), "fail"},
		{limit(2), limit(3), "pass"},
		{limit(1), limit(3), "fail"},
		{limit(2), limit(0), "fail"},
		{limit(1), limit(1), "fail"},
	} {
		r, err := CompareBytes(before, after, Options{Marker: "D0", BudgetUA: tc.ua, BudgetUC: tc.uc})
		if err != nil {
			t.Fatal(err)
		}
		if r.Status != tc.want {
			t.Errorf("expected %s, got %s", tc.want, r.Status)
		}
		if (r.Marker.BudgetUC == nil) != (tc.uc == nil) || tc.uc != nil && (*r.Marker.BudgetUC != *tc.uc || r.Marker.BudgetUC == tc.uc) {
			t.Fatal("incorrect operation budget snapshot")
		}
		near(t, *r.Marker.DeltaMeanChargeUC, 3)
		if op := r.Marker.After.MaxOperation; op == nil || *op != (Operation{StartS: 98, EndS: 100, ChargeUC: 6}) {
			t.Fatalf("maximum: %+v", op)
		}
	}
	r, err := CompareBytes(after, before, Options{Marker: "D0", BudgetUC: limit(-3)})
	if err != nil || r.Status != "pass" {
		t.Fatalf("negative limit: %v %v", r, err)
	}
	// Clipping one run leaves the other measurable. Both limits are
	// exceeded, yet the boundary warning takes precedence.
	clipped := bytes.Replace(after, []byte("100,3,0"), []byte("100,3,1"), 1)
	r, err = CompareBytes(before, clipped, Options{Marker: "D0", BudgetUA: limit(0), BudgetUC: limit(0)})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "review" || len(r.Warnings) != 1 || r.Marker.After.IncompleteCount != 1 || r.Marker.After.MaxOperation.ChargeUC != 3 || *r.Marker.DeltaMeanChargeUC != 1.5 {
		t.Fatalf("unexpected clipped verdict: %s %+v %v", r.Status, r.Marker.After, r.Warnings)
	}
	for _, opts := range []Options{{BudgetUC: limit(0)}, {Marker: "D0", BudgetUC: limit(math.NaN())}, {Marker: "D0", BudgetUC: limit(math.Inf(-1))}} {
		if _, err := CompareBytes(before, after, opts); err == nil {
			t.Fatal("accepted invalid budget")
		}
	}
}

func TestClippedAndNegativeOperations(t *testing.T) {
	before := []byte("Time(s),Current(uA),D0\n10,90,1\n11,1,0\n12,-8,1\n13,1,0\n14,-2,1\n15,1,0\n16,-2,1\n17,1,0\n18,90,1\n19,90,1\n")
	after := []byte("Time(s),Current(uA),D0\n0,0,0\n1,0,0\n")
	budget := -1.
	r, err := CompareBytes(before, after, Options{Marker: "D0", BudgetUC: &budget, BudgetUA: &budget})
	if err != nil {
		t.Fatal(err)
	}
	m := r.Marker
	if r.Status != "review" || m.Before.IncompleteCount != 2 || m.After.MaxOperation != nil || m.DeltaMeanChargeUC != nil {
		t.Fatalf("unexpected marker: %+v", m)
	}
	if op := m.Before.MaxOperation; op == nil || *op != (Operation{StartS: 4, EndS: 5, ChargeUC: -2}) {
		t.Fatalf("maximum: %+v", op)
	}
	data, err := json.Marshal(m)
	if err != nil || !bytes.Contains(data, []byte(`"max_operation":null`)) || !bytes.Contains(data, []byte(`"delta_mean_charge_uc":null`)) {
		t.Fatal("missing null fields")
	}
}

func TestMarkerLateMillisecondBudget(t *testing.T) {
	capture := func(start int, amps string) []byte {
		var csv bytes.Buffer
		fmt.Fprintln(&csv, "Time(ms),Current(A),D0")
		for i := 0; i <= 9000; i++ {
			bit := 0
			if i == start {
				bit = 1
			}
			fmt.Fprintf(&csv, "%d,%s,%d\n", i, amps, bit)
		}
		return csv.Bytes()
	}
	// Subtracting elapsed seconds at these positions can flip both verdicts.
	a, b, c := capture(8002, "1"), capture(8001, "1"), capture(8002, "1.000000000002")
	limit := 0.
	opts := Options{Marker: "D0", BudgetUC: &limit}
	tie, err := CompareBytes(a, b, opts)
	if err != nil {
		t.Fatal(err)
	}
	if tie.Status != "pass" || *tie.Marker.DeltaMeanChargeUC != 0 {
		t.Fatalf("equal operations: %s, delta %.12g", tie.Status, *tie.Marker.DeltaMeanChargeUC)
	}
	for _, m := range []MarkerStats{tie.Marker.Before, tie.Marker.After} {
		if m.MaxOperation.ChargeUC != 1000 || *m.MeanDurationS != .001 || m.ActiveChargeUC != 1000 {
			t.Fatalf("unexpected operation: %+v", m)
		}
	}
	increase, err := CompareBytes(b, c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if increase.Status != "fail" || math.Abs(*increase.Marker.DeltaMeanChargeUC-2e-9) > 1e-12 {
		t.Fatalf("increased charge: %s, delta %.12g", increase.Status, *increase.Marker.DeltaMeanChargeUC)
	}
}
