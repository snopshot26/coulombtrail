package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	trail "github.com/snopshot26/coulombtrail"
)

func TestMarkerCLI(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.csv"), filepath.Join(dir, "report.html")
	const data = "Time(s),Current(uA),D2\n0,1,0\n1,1,1\n2,1,0\n"
	if err := os.WriteFile(input, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := run([]string{"compare", "-marker", "D2", "-html", output, input, input}, &out)
	if err != nil || code != 3 || !strings.Contains(out.String(), `Marker "D2"`) || !strings.Contains(out.String(), "1 complete, 0 incomplete") {
		t.Fatalf("%d %v: %s", code, err, out.String())
	}
	report, err := os.ReadFile(output)
	if err != nil || !bytes.Contains(report, []byte(`"marker":{"column":"D2"`)) {
		t.Fatal("missing marker in HTML", err)
	}
	out.Reset()
	code, err = run([]string{"compare", "-marker", "D2", "-json", "-", input, input}, &out)
	var r trail.Report
	if err != nil || code != 3 || json.Unmarshal(out.Bytes(), &r) != nil || r.Marker == nil || r.Marker.Before.CompleteCount != 1 {
		t.Fatalf("%d %v: %s", code, err, out.String())
	}
	for _, name := range []string{"", "D3"} {
		out.Reset()
		code, err = run([]string{"compare", "-marker", name, "-json", "-", input, input}, &out)
		if code != 2 || err == nil || out.Len() > 0 {
			t.Fatalf("%q: %d %v %s", name, code, err, out.String())
		}
	}
}

func TestChargeLimitCLI(t *testing.T) {
	input := filepath.Join(t.TempDir(), "input.csv")
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(s),Current(uA),D2")
	for i := 0; i <= 100; i++ {
		fmt.Fprintf(&data, "%d,2,%d\n", i, i%2)
	}
	if err := os.WriteFile(input, data.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := run([]string{"compare", "-budget-uc", "0", input, input}, &out)
	if err == nil || code != 2 || !strings.Contains(err.Error(), "-marker") || out.Len() != 0 {
		t.Fatalf("expected marker error: %d %v", code, err)
	}
	code, err = run([]string{"compare", "-marker", "D2", "-budget-uc", "-1", "-budget-ua", "0", input, input}, &out)
	if err != nil || code != 1 || !strings.Contains(out.String(), "limit -1 µC per operation (over)") || !strings.Contains(out.String(), "limit +0 µA (within)") || !strings.Contains(out.String(), "2 µC from 1 to 2 s") {
		t.Fatalf("expected failure: %d %v %s", code, err, out.String())
	}
	out.Reset()
	code, err = run([]string{"compare", "-marker", "D2", "-budget-uc", "0", "-json", "-", input, input}, &out)
	if err != nil || code != 0 || !json.Valid(out.Bytes()) || !bytes.Contains(out.Bytes(), []byte(`"budget_uc":0`)) {
		t.Fatalf("expected pass: %d %v", code, err)
	}
}

func TestBudgetDisplay(t *testing.T) {
	var out bytes.Buffer
	delta := 1.0000001
	printLimit(&out, "Mean charge", "µC per operation", &delta, 1)
	if !strings.Contains(out.String(), "+1.0000001 µC per operation, limit +1 µC per operation (over)") {
		t.Fatal(out.String())
	}
	out.Reset()
	printLimit(&out, "Mean charge", "µC per operation", nil, 0)
	if !strings.Contains(out.String(), "unavailable") {
		t.Fatal(out.String())
	}
}
