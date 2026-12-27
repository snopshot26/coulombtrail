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

const twoPairs = "before,after\na,b\nc,d\n"

func writeBatchFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func batchFixture(t *testing.T, rows string) string {
	t.Helper()
	dir := t.TempDir()
	for name, current := range map[string]int{"a": 60, "b": 56, "c": 10, "d": 17, "e": 11, "f,g": 8, "empty": 4} {
		var data strings.Builder
		data.WriteString("Time(s),Current(uA),D0\n")
		for i := 0; i <= 100; i++ {
			bit := i % 2
			if name == "empty" {
				bit = 0
			}
			fmt.Fprintf(&data, "%d,%d,%d\n", i, current, bit)
		}
		writeBatchFile(t, filepath.Join(dir, name), data.String())
	}
	path := filepath.Join(dir, "pairs.csv")
	writeBatchFile(t, path, rows)
	return path
}

func TestBatchLeavesInputDirectoryLinkIntact(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	link := filepath.Join(t.TempDir(), "inputs")
	if err := os.Symlink(filepath.Dir(manifest), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var out bytes.Buffer
	path := filepath.Join(link, "pairs.csv")
	code, err := run([]string{"batch", "-json", link, path}, &out)
	if code != 2 || err == nil || out.Len() != 0 {
		t.Fatalf("expected rejection: %d %v %s", code, err, out.String())
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != twoPairs {
		t.Fatalf("input directory link was replaced: %v", err)
	}
}

func TestBatchPairedDeltas(t *testing.T) {
	manifest := batchFixture(t, twoPairs+"e,\"f,g\"\n")
	var out bytes.Buffer
	code, err := run([]string{"batch", "-marker", "D0", "-budget-ua", "7", "-budget-uc", "0", "-threshold-ua", "70", "-json", "-", manifest}, &out)
	var r batchReport
	if code != 1 || err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.PairCount != 3 || len(r.Pairs) != 3 || r.Status != "fail" {
		t.Fatalf("expected charge failure: %d %v %s", code, err, out.String())
	}
	// Median of signed deltas is -3. Subtracting side medians would give +6.
	want := deltaStats{-4, -3, 7}
	if r.DeltaUA != want || r.Marker == nil || r.Marker.DeltaMeanChargeUC == nil || *r.Marker.DeltaMeanChargeUC != want {
		t.Fatalf("wrong paired stats: %s", out.String())
	}
	if r.Pairs[0].Status != "pass" || r.Pairs[1].Status != "fail" || r.Pairs[2].After != "f,g" ||
		r.Pairs[1].Marker.BeforeComplete != 50 || strings.Contains(out.String(), "overview") {
		t.Fatalf("unexpected pair details: %s", out.String())
	}
}

func TestBatchEvenAndBudgets(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	path := filepath.Join(filepath.Dir(manifest), "report.json")
	for _, tc := range []struct {
		flags  []string
		code   int
		status string
	}{
		{nil, 0, "compared"},
		{[]string{"-budget-ua", "7"}, 0, "pass"},
		{[]string{"-budget-ua", "6", "-marker", "D0", "-budget-uc", "7"}, 1, "fail"},
	} {
		var out bytes.Buffer
		args := append([]string{"batch", "-json", path}, tc.flags...)
		code, err := run(append(args, manifest), &out)
		data, readErr := os.ReadFile(path)
		var r batchReport
		if code != tc.code || err != nil || readErr != nil || json.Unmarshal(data, &r) != nil || r.Status != tc.status ||
			!strings.HasPrefix(out.String(), tc.status+"  2 pairs") || !strings.Contains(out.String(), "median +1.5") {
			t.Fatalf("%v: %d %v %v %s %s", tc.flags, code, err, readErr, out.String(), data)
		}
	}
}

func TestBatchReviewOverridesFailure(t *testing.T) {
	for _, rows := range []string{"a,empty\nc,d\n", "c,d\na,empty\n"} {
		manifest := batchFixture(t, "before,after\n"+rows)
		var out bytes.Buffer
		code, err := run([]string{"batch", "-marker", "D0", "-budget-uc", "-1", "-json", "-", manifest}, &out)
		if code != 3 || err != nil || !strings.Contains(out.String(), "No complete marker operations") ||
			strings.Count(out.String(), `"delta_mean_charge_uc":null`) != 2 || !strings.Contains(out.String(), `"status":"fail"`) {
			t.Fatalf("missing charge included or failure hid review: %d %v %s", code, err, out.String())
		}
	}
}

func TestBatchRejectsInvalidInputAtomically(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	output := filepath.Join(dir, "report.json")
	writeBatchFile(t, output, "old report")
	writeBatchFile(t, filepath.Join(dir, "bad"), "invalid capture")
	reject := func(rows, dest string, flags ...string) {
		t.Helper()
		writeBatchFile(t, manifest, rows)
		old, err := os.ReadFile(dest)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		args := append([]string{"batch", "-json", dest}, flags...)
		code, err := run(append(args, manifest), &out)
		data, readErr := os.ReadFile(dest)
		if code != 2 || err == nil || out.Len() != 0 || readErr != nil || !bytes.Equal(data, old) {
			t.Fatalf("%q %q: %d %v %s, read %v", rows, dest, code, err, out.String(), readErr)
		}
	}
	for _, rows := range []string{"", "after,before\na,b\nc,d\n", "before,after\na,b\n", twoPairs + "e,\n", twoPairs + "e,f,g\n", twoPairs + "e,missing\n", twoPairs + "e,bad\n", twoPairs + "e,./a\n", twoPairs + "e,e\n"} {
		reject(rows, output)
	}
	for _, flags := range [][]string{{"-budget-uc", "1"}, {"-budget-ua", "NaN"}, {"-marker", "D1"}, {"-threshold-ua", "60"}, {"-html", "ignored"}} {
		reject(twoPairs, output, flags...)
	}
	reject(twoPairs, manifest)
	reject(twoPairs, filepath.Join(dir, "d"))
	for name, link := range map[string]func(string, string) error{"hard": os.Link, "sym": os.Symlink} {
		alias := filepath.Join(dir, name)
		if err := link(filepath.Join(dir, "b"), alias); err != nil {
			t.Log(err)
			continue
		}
		reject(twoPairs, alias)
		reject(twoPairs+"e,"+name+"\n", output)
	}
}
