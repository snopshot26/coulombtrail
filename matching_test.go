package coulombtrail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestAmplitudeGrouping(t *testing.T) {
	// Alternate two equal-width levels. Each event has two different samples
	// so a peak measurement would give the wrong amplitude.
	capture := func(floor, low, high int) []byte {
		var buf bytes.Buffer
		fmt.Fprintln(&buf, "Time(s),Current(uA),D0")
		for i := 0; i <= 120; i++ {
			u, bit := floor, 0
			if j := i % 20; j == 5 || j == 6 {
				level := []int{low, high}[(i/20)%2]
				u, bit = floor+level+2*j-11, 1
			}
			fmt.Fprintf(&buf, "%d,%d,%d\n", i, u, bit)
		}
		return buf.Bytes()
	}
	before, after := capture(3, 10, 30), capture(5, 33, 10)
	plain, err := CompareBytes(before, after, Options{Marker: "D0"})
	if err != nil || len(plain.Groups) != 1 || plain.Groups[0].BeforeCount != 6 {
		t.Fatalf("default grouping: %v", err)
	}
	raw, err := json.Marshal(plain)
	if err != nil || bytes.Contains(raw, []byte("amplitude")) {
		t.Fatalf("default schema changed: %v", err)
	}
	r, err := CompareBytes(before, after, Options{Marker: "D0", GroupByAmplitude: true})
	if err != nil || !r.GroupByAmplitude || len(r.Groups) != 2 || r.Status != "compared" {
		t.Fatalf("amplitude grouping: %v", err)
	}
	if !reflect.DeepEqual(r.Marker, plain.Marker) || !reflect.DeepEqual(r.Before, plain.Before) || !reflect.DeepEqual(r.After, plain.After) {
		t.Fatal("regrouping changed measured charge")
	}
	sum := r.After.BackgroundUA - r.Before.BackgroundUA
	for i, g := range r.Groups {
		if g.BeforeCount != 3 || g.AfterCount != 3 || g.PeriodMS == nil || g.BeforeAmplitudeUA == nil || g.AfterAmplitudeUA == nil {
			t.Fatalf("missing train: %+v", g)
		}
		near(t, *g.PeriodMS, 40000)
		near(t, *g.BeforeAmplitudeUA, []float64{30, 10}[i])
		near(t, *g.AfterAmplitudeUA, []float64{33, 10}[i])
		near(t, g.BeforeWindow.ChargeUC, 2**g.BeforeAmplitudeUA)
		near(t, g.AfterWindow.ChargeUC, 2**g.AfterAmplitudeUA)
		sum += g.DeltaUA
	}
	near(t, sum, r.DeltaUA)

	r, err = CompareBytes(before, capture(3, 10, 50), Options{GroupByAmplitude: true})
	if err != nil || len(r.Groups) != 3 || r.Groups[0].BeforeAmplitudeUA != nil || r.Groups[1].AfterAmplitudeUA != nil {
		t.Fatalf("incompatible levels paired: %v", err)
	}
}

func TestAmplitudeToleranceAcrossTimeUnits(t *testing.T) {
	// Four pulses at 85 and 100 µA sit exactly on the inclusive 15% limit.
	// Splitting them leaves two sparse trains and changes a pass to review.
	capture := func(unit string, ticksPerUS float64) []byte {
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "Time(%s),Current(uA)\n", unit)
		for i := 0; i <= 100; i++ {
			u := 0
			if i < 80 && (i%20 == 5 || i%20 == 6) {
				u = []int{85, 100}[(i/20)%2]
			}
			fmt.Fprintf(&buf, "%.9f,%d\n", float64(i)*ticksPerUS, u)
		}
		return buf.Bytes()
	}
	r, err := CompareBytes(capture("us", 1), capture("s", 1e-6), Options{
		GroupByAmplitude: true, BudgetUA: new(float64),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "pass" || len(r.Groups) != 1 || r.Groups[0].BeforeCount != 4 || r.Groups[0].AfterCount != 4 {
		t.Fatalf("at tolerance: %s, %d groups, warnings %v", r.Status, len(r.Groups), r.Warnings)
	}
	g := train{width: 1, amplitude: 100}
	if !math.IsInf(g.distance(1, 84.999999999, true), 1) {
		t.Fatal("accepted amplitude beyond tolerance")
	}
}

func TestPairAssignment(t *testing.T) {
	before := []*train{{width: 100}, {width: 120}}
	// 109 is closer to 100, but 90 can only pair with 100.
	after := []*train{{width: 109}, {width: 90}}
	if got := matchTrains(before, after, false); !reflect.DeepEqual(got, []int{1, 0}) {
		t.Fatalf("lost compatible pair: %v", got)
	}
	// Both assignments have two pairs. Reserve 100 for the closer match.
	after[1].width = 103
	if got := matchTrains(before, after, false); !reflect.DeepEqual(got, []int{1, 0}) {
		t.Fatalf("nonminimal error: %v", got)
	}
	p := 1.
	after[0].period = &p
	if got := matchTrains(before, after, false); !reflect.DeepEqual(got, []int{-1, 0}) {
		t.Fatalf("known and unknown periods paired: %v", got)
	}
	after[1] = after[0]
	before[0].period = &p
	for range 3 {
		if got := matchTrains(before, after, false); !reflect.DeepEqual(got, []int{0, -1}) {
			t.Fatalf("tie changed: %v", got)
		}
	}
}

func TestAssignmentAgainstExhaustiveSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(79))
	groups := func() []*train {
		out := make([]*train, rng.Intn(6))
		for i := range out {
			period := float64(90 + rng.Intn(20))
			out[i] = &train{width: float64(90 + rng.Intn(25)), amplitude: float64(90 + rng.Intn(25)), period: &period}
		}
		return out
	}
	for trial := 0; trial < 200; trial++ {
		a, b := groups(), groups()
		amp := trial%2 == 0
		var search func(int, int) float64
		search = func(i, used int) float64 {
			if i == len(b) {
				return 0
			}
			best := maxGroups + search(i+1, used)
			for j, g := range a {
				if used&(1<<j) == 0 {
					best = min(best, pairCost(g, b[i], amp)+search(i+1, used|(1<<j)))
				}
			}
			return best
		}
		var cost float64
		used := make([]bool, len(a))
		for i, j := range matchTrains(a, b, amp) {
			if j < 0 {
				cost += maxGroups
				continue
			}
			if used[j] {
				t.Fatal("reused group")
			}
			used[j] = true
			cost += pairCost(a[j], b[i], amp)
		}
		near(t, cost, search(0, 0))
	}
}

func TestAmplitudeGroupLimit(t *testing.T) {
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(s),Current(uA)")
	for i := 0; i <= maxGroups; i++ {
		for j := 0; j < 10; j++ {
			u := 0.
			if j == 2 || j == 3 {
				u = math.Pow(1.25, float64(i))
			}
			fmt.Fprintf(&data, "%d,%g\n", 10*i+j, u)
		}
		if i+1 == maxGroups {
			r, err := CompareBytes(data.Bytes(), data.Bytes(), Options{GroupByAmplitude: true})
			if err != nil || len(r.Groups) != maxGroups || r.Status != "review" {
				t.Fatalf("at limit: %v", err)
			}
		}
	}
	if r, err := CompareBytes(data.Bytes(), data.Bytes(), Options{GroupByAmplitude: true}); r != nil || err == nil || !strings.Contains(err.Error(), "too many pulse groups") {
		t.Fatalf("over limit: %v", err)
	}
}
