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

func TestMarkerChecksCLI(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	before, after := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	raw, err := os.ReadFile(after)
	if err != nil {
		t.Fatal(err)
	}
	// A missed falling edge merges two adjacent operations.
	writeBatchFile(t, after, strings.Replace(string(raw), "2,56,0\n", "2,56,1\n", 1))
	flags := []string{"-marker", "D0", "-expect-operations", "50", "-min-operation-us", "999999.5", "-max-operation-us", "1000000", "-budget-ua", "0", "-json", "-"}
	var out bytes.Buffer
	code, err := run(append(append([]string{"compare"}, flags...), before, after), &out)
	if err != nil || code != 3 || !strings.Contains(out.String(), `"expect_operations":50`) ||
		!strings.Contains(out.String(), `"min_operation_us":999999.5`) || !strings.Contains(out.String(), `"too_long_count":1`) {
		t.Fatalf("compare: %d %v %s", code, err, out.String())
	}
	out.Reset()
	code, err = run(append(append([]string{"batch"}, flags...), manifest), &out)
	var r batchReport
	if err != nil || code != 3 || json.Unmarshal(out.Bytes(), &r) != nil || r.Status != "review" ||
		r.Marker.ExpectOperations != 50 || r.Marker.MinOperationUS != 999999.5 || r.Marker.MaxOperationUS != 1000000 ||
		r.Pairs[0].Marker.AfterTooLongCount != 1 || r.Pairs[0].Marker.AfterComplete != 49 ||
		r.Pairs[0].Status != "review" || r.Pairs[1].Status != "fail" || len(r.Pairs[0].Warnings) != 2 {
		t.Fatalf("batch: %d %v %s", code, err, out.String())
	}
	out.Reset()
	code, err = run([]string{"batch", "-marker", "D0", "-min-operation-us", "1000001", manifest}, &out)
	if err != nil || code != 3 || !strings.Contains(out.String(), "shorter than 1.000001e+06 µs: 48") {
		t.Fatalf("batch text: %d %v %s", code, err, out.String())
	}
}

func TestInvalidMarkerCheckFlags(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	for _, flags := range [][]string{
		{"-expect-operations", "1"}, {"-min-operation-us", "2"}, {"-max-operation-us", "2"},
		{"-marker", "D0", "-expect-operations", "0"}, {"-marker", "D0", "-expect-operations", "1.5"},
		{"-marker", "D0", "-min-operation-us", "0"}, {"-marker", "D0", "-max-operation-us", "-1"},
		{"-marker", "D0", "-min-operation-us", "NaN"}, {"-marker", "D0", "-max-operation-us", "+Inf"},
		{"-marker", "D0", "-min-operation-us", "2", "-max-operation-us", "1"},
	} {
		for command, paths := range map[string][]string{"batch": {manifest}, "compare": {filepath.Join(dir, "a"), filepath.Join(dir, "b")}} {
			var out bytes.Buffer
			args := append(append([]string{command}, flags...), paths...)
			if code, err := run(args, &out); err == nil || code != 2 || out.Len() != 0 {
				t.Errorf("%v: %d %v %s", args, code, err, out.String())
			}
		}
	}
}

func TestCurrentChangeCLI(t *testing.T) {
	dir := t.TempDir()
	capture := func(name, bits string) string {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(s),Current(uA),D0")
		for i, bit := range bits + strings.Repeat("0", 96) {
			fmt.Fprintf(&data, "%d,2,%c\n", i, bit)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	before := capture("base.csv", "01010")
	after := capture("missed.csv", "01000")
	empty := capture("empty.csv", "00000")
	for _, tc := range []struct {
		after string
		check bool
		code  int
		text  string
	}{
		{after, false, 0, "rate -0.02 µA, charge per operation +0 µA"},
		{after, true, 3, "[after/marker_count]"},
		{empty, false, 3, "Rate and charge split unavailable"},
	} {
		args := []string{"compare", "-marker", "D0", "-budget-ua", "0"}
		if tc.check {
			args = append(args, "-expect-operations", "2")
		}
		var out bytes.Buffer
		code, err := run(append(args, before, tc.after), &out)
		if err != nil || code != tc.code {
			t.Fatalf("%d %v %s", code, err, out.String())
		}
		for _, want := range []string{tc.text, "Fewer complete operations", "skipped work", "marker low", "Do not add pulse groups"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("missing %q: %s", want, out.String())
			}
		}
	}
}
