package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGate(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.csv"), filepath.Join(dir, "b.csv")
	write := func(path string, u, n int) {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(s),Current(uA)")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&data, "%d,%d\n", i, u)
		}
		if err := os.WriteFile(path, data.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(a, 2, 100)
	write(b, 3, 100)
	for _, c := range []struct {
		limit string
		want  int
	}{{"1", 0}, {"0", 1}, {"NaN", 2}, {"bad", 2}} {
		var out bytes.Buffer
		code, err := run([]string{"compare", "-budget-ua", c.limit, "-json", "-", a, b}, &out)
		if code != c.want || (code < 2 && (!json.Valid(out.Bytes()) || err != nil)) {
			t.Fatalf("budget %s: %d, %v", c.limit, code, err)
		}
	}
	write(b, 3, 10)
	var out bytes.Buffer
	if code, err := run([]string{"compare", "-budget-ua", "0", a, b}, &out); code != 3 || err != nil {
		t.Fatalf("expected review, got %d %v", code, err)
	}
	if _, err := run([]string{"compare", "-html", a, a, b}, &out); err == nil {
		t.Fatal("input overwrite accepted")
	}
}

func TestDuplicateFlagsCLI(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	before, after := filepath.Join(dir, "c"), filepath.Join(dir, "d")
	report := filepath.Join(dir, "report.json")
	for _, args := range [][]string{
		{"compare", "-marker", "D0", "-budget-uc", "0.5", "-budget-uc", "7", "-json", report, before, after},
		{"batch", "-budget-ua", "-1", "--budget-ua=7", "-json", report, manifest},
		{"compare", "-marker=D1", "--marker", "D0", before, after},
		{"batch", "-expect-operations=49", "-marker", "D0", "-expect-operations", "50", manifest},
		{"compare", "-min-operation-us=1", "-min-operation-us=2", before, after},
		{"batch", "-max-operation-us=1", "-max-operation-us=2", manifest},
		{"compare", "-threshold-ua", "70", "-threshold-ua=70", before, after},
		{"batch", "-bootstrap=1000", "-bootstrap", "2000", "missing.csv"},
		{"compare", "-keysight", "--keysight=false", before, after},
		{"batch", "-group-by-amplitude=false", "-group-by-amplitude", manifest},
		{"compare", "-html", report, "-html", report, before, after},
		{"batch", "-json", "-", "--json", report, manifest},
	} {
		writeBatchFile(t, report, "previous")
		var out bytes.Buffer
		code, err := run(args, &out)
		if code != 2 || err == nil || !strings.Contains(err.Error(), "only once") || out.Len() != 0 {
			t.Errorf("%v: %d %v (%d output bytes)", args, code, err, out.Len())
		}
		if data, err := os.ReadFile(report); err != nil || string(data) != "previous" {
			t.Errorf("report changed for %v: %v", args, err)
		}
	}
}

func TestCLIFlagValues(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	var out bytes.Buffer
	args := []string{"batch", "--keysight=false", "-group-by-amplitude", "-budget-ua", "-1", "--", manifest}
	if code, err := run(args, &out); code != 1 || err != nil || !strings.HasPrefix(out.String(), "fail") {
		t.Fatal(code, err, out.String())
	}
}
