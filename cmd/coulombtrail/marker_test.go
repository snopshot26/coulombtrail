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
