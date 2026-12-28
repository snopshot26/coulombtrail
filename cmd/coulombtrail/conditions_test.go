package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	trail "github.com/snopshot26/coulombtrail"
)

func TestConditionsCLI(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if code, err := run([]string{"demo", "-out", dir}, &out); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	example := filepath.Join("..", "..", "examples", "conditions", "demo.json")
	raw, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "conditions.json")
	before, after := filepath.Join(dir, "before.csv"), filepath.Join(dir, "after.csv")
	check := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		code, err := run(args, &out)
		if code != want || (want == 2) != (err != nil) || (want == 2 && out.Len() != 0) {
			t.Fatalf("%v: got %d %v", args, code, err)
		}
		return out.String()
	}
	check(0, "compare", "-conditions", example, "-marker", "D0", "-budget-ua", "3", before, after)
	gated := check(1, "compare", "-conditions", example, "-marker", "D0", "-budget-uc", "0.5", "-json", "-", before, after)
	var r trail.Report
	if err := json.Unmarshal([]byte(gated), &r); err != nil || r.Status != "fail" || r.Conditions == nil || r.Conditions.Goal != "firmware" {
		t.Fatal(err, r.Status)
	}
	legacy := check(0, "compare", "-marker", "D0", "-json", "-", before, after)
	if strings.Contains(legacy, "conditions") {
		t.Fatal("legacy report changed")
	}
	missing := bytes.ReplaceAll(raw, []byte(`"supply_v": 3.0,`), nil)
	if err := os.WriteFile(path, missing, 0600); err != nil {
		t.Fatal(err)
	}
	review := check(3, "compare", "-conditions", path, "-marker", "D0", "-budget-ua", "0", before, after)
	for _, want := range []string{"review", "[before/conditions_unknown]", "[after/conditions_unknown]", "Confirm supply_v"} {
		if !strings.Contains(review, want) {
			t.Fatal(review)
		}
	}
	check(2, "compare", "-conditions", path, "-json", path, before, after)
	check(2, "compare", "-conditions", path, "-html", path, before, after)
	check(2, "compare", "-conditions", path, after, before)
	check(2, "compare", "-conditions=", before, after)
	check(2, "compare", "-conditions", path, "-conditions", example, before, after)
	check(2, "batch", "-conditions", path, before)
	if current, err := os.ReadFile(path); err != nil || !bytes.Equal(current, missing) {
		t.Fatal("conditions file overwritten")
	}
	wrong := bytes.ReplaceAll(missing, []byte(`"uA"`), []byte(`"mA"`))
	if err := os.WriteFile(path, wrong, 0600); err != nil {
		t.Fatal(err)
	}
	check(2, "compare", "-conditions", path, "-marker", "D0", "-json", "-", before, after)
}
