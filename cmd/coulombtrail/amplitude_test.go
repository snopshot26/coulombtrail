package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestAmplitudeFlag(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	dir := filepath.Dir(manifest)
	var data strings.Builder
	data.WriteString("Time(s),Current(uA)\n")
	for i := 0; i <= 100; i++ {
		u := 0
		if i%25 == 5 || i%25 == 6 {
			u = []int{10, 20}[i/25%2]
		}
		fmt.Fprintf(&data, "%d,%d\n", i, u)
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	writeBatchFile(t, a, data.String())
	writeBatchFile(t, b, data.String())
	for _, args := range [][]string{
		{"compare", "-group-by-amplitude", "-json", "-", a, b},
		{"batch", "-group-by-amplitude", "-json", "-", manifest},
	} {
		var out bytes.Buffer
		code, err := run(args, &out)
		var r struct {
			Enabled bool `json:"group_by_amplitude"`
			Groups  []struct {
				Before float64 `json:"before_amplitude_ua"`
				After  float64 `json:"after_amplitude_ua"`
			} `json:"groups"`
		}
		// Each level has only two events so both commands must request review.
		if err != nil || code != 3 || json.Unmarshal(out.Bytes(), &r) != nil || !r.Enabled {
			t.Fatalf("%s: code %d, err %v", args[0], code, err)
		}
		if args[0] == "compare" && (len(r.Groups) != 2 || r.Groups[0].Before != 10 || r.Groups[1].After != 20) {
			t.Fatalf("unexpected amplitudes: %v", r.Groups)
		}
	}
}
