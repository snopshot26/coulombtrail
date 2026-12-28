package coulombtrail

import (
	"strings"
	"testing"
)

const waveform = "14585A Exported Waveform\r\nSampling Period:2.048E-05\r\nDate:Mon Jun 23 11:33:55 2025\r\n" +
	"Time,File1 Instrument A Channel 2 Current Avg\r\n0,1E-6\r\n2.048E-05,3E-6\r\n4.096E-05,0\r\n"

func TestKeysightWaveform(t *testing.T) {
	a := []byte(waveform)
	b := []byte("\ufeff" + strings.Replace(waveform, "3E-6", "5E-6", 1))
	r, err := CompareBytes(a, b, Options{Keysight: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Keysight || r.Before.Samples != 3 || r.After.Samples != 3 {
		t.Fatalf("incorrect waveform metadata")
	}
	near(t, r.Before.MeanUA, 2)
	near(t, r.After.MeanUA, 3)
	near(t, r.DeltaUA, 1)
	near(t, r.Before.IntervalUS, 20.48)
	near(t, r.After.DurationS, 4.096e-5)
	if _, err := CompareBytes(a, b, Options{}); err == nil {
		t.Fatal("accepted unconfirmed waveform units")
	}
	if _, err := CompareBytes(a, b, Options{Keysight: true, Marker: "D0"}); err == nil {
		t.Fatal("accepted marker")
	}
}

func TestRejectInvalidWaveform(t *testing.T) {
	for _, change := range [][2]string{
		{"14585A", "14585B"}, {"Sampling Period:", "Period:"}, {"2.048E-05", "0"},
		{"2.048E-05", "-1"}, {"2.048E-05", "NaN"}, {"2.048E-05", "+Inf"},
		{"2.048E-05", "2.049E-05"}, {"Date:", "Device:"}, {"Channel 2", "Channel 3"},
		{"Current Avg", "Voltage Avg"}, {"Current Avg", "Current Avg,D0"},
		{"4.096E-05", "4.095E-05"}, {"4.096E-05,0", "4.096E-05,0,1"},
	} {
		b := strings.Replace(waveform, change[0], change[1], 1)
		if _, err := CompareBytes([]byte(waveform), []byte(b), Options{Keysight: true}); err == nil || !strings.Contains(err.Error(), "after: line") {
			t.Errorf("replaced %q with %q, got %v", change[0], change[1], err)
		}
	}
	for _, b := range []string{"14585A Exported Waveform\n", "Time(s),Current(A)\n0,1\n1,2\n"} {
		if _, err := CompareBytes([]byte(waveform), []byte(b), Options{Keysight: true}); err == nil {
			t.Errorf("accepted %q", b)
		}
	}
}

func TestKeysightPeriodBoundary(t *testing.T) {
	const header = "14585A Exported Waveform\nSampling Period:1\nDate:test\nTime,File1 Instrument A Channel 2 Current Avg\n0,1E-6\n"
	for _, interval := range []string{"0.999999", "1.000001", "0.9999989", "1.0000011"} {
		data := []byte(header + interval + ",2E-6\n")
		_, err := CompareBytes(data, data, Options{Keysight: true})
		within := interval == "0.999999" || interval == "1.000001"
		if within != (err == nil) {
			t.Errorf("interval %s, within tolerance %t, got %v", interval, within, err)
		}
	}
}
