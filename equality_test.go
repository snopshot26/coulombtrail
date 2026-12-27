package coulombtrail

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestLongTraceBudgetEquality(t *testing.T) {
	capture := func(ua int) []byte {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(us),Current(uA)")
		for i := 0; i <= 100000; i++ {
			fmt.Fprintf(&data, "%d,%d\n", i, ua)
		}
		return data.Bytes()
	}
	budget := 5.
	r, err := CompareBytes(capture(10000), capture(10005), Options{BudgetUA: &budget})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "pass" {
		t.Fatalf("expected pass at equality, got %s for Δ=%g", r.Status, r.DeltaUA)
	}
}

func TestLastSampleRisingEdge(t *testing.T) {
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(s),Current(uA)")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&data, "%d,1\n", i)
	}
	before := bytes.Clone(data.Bytes())
	fmt.Fprintln(&data, "100,10")
	r, err := CompareBytes(before, data.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "review" || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "capture boundary") {
		t.Fatalf("expected boundary review, got %s %v", r.Status, r.Warnings)
	}
	if r.After.MeanUA != 1 || r.After.PeakUA != 10 || len(r.Groups) != 0 {
		t.Fatal("last sample should affect peak only, with no pulse charge or duration")
	}
}

func TestOverviewBoundaryPeaks(t *testing.T) {
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(ms),Current(uA)")
	for i := 0; i <= 100; i++ {
		current := 1
		if i%10 == 3 {
			current = 500
		}
		fmt.Fprintf(&data, "%d,%d\n", i, current)
	}
	r, err := CompareBytes(data.Bytes(), data.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, bin := range r.Before.Overview {
		want := 1.
		if i%10 == 3 {
			want = 500
		}
		if bin[1] != want || bin[2] != want {
			t.Errorf("bin %d has min/max %g/%g, want %g", i, bin[1], bin[2], want)
		}
		near(t, bin[3], want)
	}
}
