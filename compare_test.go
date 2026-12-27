package coulombtrail

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
)

func near(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-8 || math.IsNaN(got) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDemo(t *testing.T) {
	var a, b bytes.Buffer
	if err := WriteDemo(&a, false); err != nil {
		t.Fatal(err)
	}
	if err := WriteDemo(&b, true); err != nil {
		t.Fatal(err)
	}
	budget := 1.
	r, err := CompareBytes(a.Bytes(), b.Bytes(), Options{BudgetUA: &budget})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "fail" || len(r.Groups) != 2 {
		t.Fatalf("unexpected status %s or groups %d: %v", r.Status, len(r.Groups), r.Warnings)
	}
	near(t, r.Before.MeanUA, 11)
	near(t, r.After.MeanUA, 13)
	near(t, r.DeltaUA, 2)
	near(t, r.ExtraUCPerHour, 7200)
	g := r.Groups[0]
	if g.BeforeWindow != nil || g.AfterCount != 20 || g.AfterWindow == nil || g.PeriodMS == nil {
		t.Fatal("expected a new regular pulse train")
	}
	near(t, *g.PeriodMS, 500)
	near(t, g.AfterWindow.ChargeUC, 1)
	near(t, g.DurationUS, 1000)
	sum := r.After.BackgroundUA - r.Before.BackgroundUA
	for _, g := range r.Groups {
		sum += g.DeltaUA
	}
	near(t, sum, r.DeltaUA)
	for _, trace := range []Trace{r.Before, r.After} {
		if len(trace.Overview) != overviewSize {
			t.Fatal("unexpected bin count")
		}
		mean := 0.
		for _, bin := range trace.Overview {
			mean += bin[3] / overviewSize
		}
		near(t, mean, trace.MeanUA)
	}
}

func TestUnitsAndWeighting(t *testing.T) {
	a := []byte("\ufeffD0;Current [mA];Time (μs)\n1;0,001;0\n0;0,002;1000\n0;0,010;2100\n")
	b := []byte("\"Timestamp(ms)\",\"Current(nA)\"\n0,\"1000\"\n1,2000\n2.1,10000\n")
	r, err := CompareBytes(a, b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	near(t, r.Before.MeanUA, 3.2/2.1)
	near(t, r.DeltaUA, 0)
	near(t, r.After.PeakUA, 10)
	if r.Status != "review" {
		t.Fatalf("unexpected status %s", r.Status)
	}
}

func TestRejectBrokenInputs(t *testing.T) {
	for _, csv := range []string{
		"Time,Current\n0,0\n1,1",
		"Time(s),Current(A),Current(uA)\n0,0,0\n1,1,1",
		"Time(s),Current(A)\n1,1\n1,2",
		"Time(s),Current(A)\n1,NaN\n2,2",
		"Time(s),Current(A)\n1,1\n2,Inf",
		"Time(s),Current(A)\n1,0\n2,0\n3,0\n5,0",
		"Time(s),Current(A)\n1,0\n2,0,1",
	} {
		if _, err := CompareBytes([]byte(csv), []byte(csv), Options{}); err == nil {
			t.Errorf("accepted %q", csv)
		}
	}
}

func TestWidePulseAndEscaping(t *testing.T) {
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(s),Current(uA)")
	for i := 0; i < 10000; i++ {
		v := 0
		if i >= 100 && i < 3100 {
			v = 10
		}
		fmt.Fprintf(&data, "%d,%d\n", i, v)
	}
	r, err := CompareBytes(data.Bytes(), data.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := r.Groups[0].BeforeWindow
	if !w.Truncated || len(w.Samples) > historySize+contextRows {
		t.Fatal("window size")
	}
	var html bytes.Buffer
	r.Before.Name = "</script><script>alert(1)</script>"
	if err := WriteHTML(&html, r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html.String(), r.Before.Name) || strings.Contains(html.String(), "__REPORT_JSON__") {
		t.Fatal("invalid report embedding")
	}
}
