package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestKeysightCLI(t *testing.T) {
	manifest := batchFixture(t, twoPairs)
	path := func(name string) string { return filepath.Join(filepath.Dir(manifest), name) }
	for _, name := range []string{"a", "b", "c", "d"} {
		writeBatchFile(t, path(name), "14585A Exported Waveform\nSampling Period:1E-6\nDate:Mon Jun 23 11:33:55 2025\n"+
			"Time,File1 Instrument A Channel 2 Current Avg\n0,1E-6\n1E-6,2E-6\n")
	}
	for _, args := range [][]string{
		{"compare", "-keysight", "-json", "-", path("a"), path("b")},
		{"batch", "-keysight", "-json", "-", manifest},
	} {
		var out bytes.Buffer
		code, err := run(args, &out)
		var report struct{ Keysight bool }
		if err != nil || code != 3 || json.Unmarshal(out.Bytes(), &report) != nil || !report.Keysight {
			t.Fatalf("%s: code %d, err %v, output %s", args[0], code, err, out.String())
		}
		out.Reset()
		args = append([]string{args[0], "-marker", "D0"}, args[1:]...)
		if code, err := run(args, &out); err == nil || code != 2 || out.Len() != 0 {
			t.Fatalf("expected input error: code %d, err %v, output %s", code, err, out.String())
		}
	}
}
