package coulombtrail

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"testing"
)

// Each iteration scans 100,000 samples from memory, including validation
// and hashing. Generate input outside the timing loop.
func BenchmarkScanCSV(b *testing.B) {
	for _, marker := range []string{"", "D0"} {
		var data bytes.Buffer
		name, suffix := "PPK2", ""
		if marker != "" {
			name, suffix = "Digital", ",D0,D1,D2,D3,D4,D5,D6,D7"
		}
		fmt.Fprintln(&data, "Timestamp(ms),Current(uA)"+suffix)
		for i := 0; i < 100000; i++ {
			fmt.Fprintf(&data, "%d.%02d,36.%03d", i/100, i%100, i%1000)
			if marker != "" {
				fmt.Fprintf(&data, ",%d,0,0,0,0,0,0,0", i/100%2)
			}
			data.WriteByte('\n')
		}
		b.Run(name, func(b *testing.B) {
			reader := bytes.NewReader(data.Bytes())
			b.ReportAllocs()
			b.SetBytes(int64(data.Len()))
			for i := 0; i < b.N; i++ {
				if _, err := scan(reader, Options{Marker: marker}, func(float64, float64, float64, bool, timestamp) error { return nil }); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCSVNumber(t *testing.T) {
	for _, text := range []string{
		"0", "0.", "0002.10", "36.036", "0.0000000000001", "999999999999999",
		"9007199254740993", "1700000000.0000001000001234", "-0", "-.25", "+1e-7", ".031E+9",
	} {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatal(err)
		}
		for _, scale := range []float64{1, 1e-3, 1e3, 1e6} {
			got, err := number([]byte(text), scale)
			if err != nil || math.Float64bits(got) != math.Float64bits(value*scale) {
				t.Errorf("%s × %g: got %g, %v, want %g", text, scale, got, err, value*scale)
			}
		}
	}
	for _, text := range []string{"", ".", "0..0", "1.2.3", "1 2", "0x1p2", "1_2", "0e", "NaN", "+Inf", "1e999", "1e308"} {
		if _, err := number([]byte(text), 1e6); err == nil {
			t.Errorf("accepted %q at scale 1e6", text)
		}
	}
}

func TestCSVMarkerAcrossScanBuffers(t *testing.T) {
	// Two femtoseconds at a large origin disappear in float64. Keep the
	// source decimal through buffer refills, including its decimal comma.
	var data bytes.Buffer
	fmt.Fprintln(&data, "Time(us);Current(uA);D0")
	for i := 0; i <= 1002; i++ {
		edge, bit := "000000000", 1
		switch i {
		case 0:
			bit = 0
		case 1:
			edge = "000000002"
		case 1001:
			edge, bit = "000000004", 0
		case 1002:
			bit = 0
		}
		fmt.Fprintf(&data, "%d,%s;36,036;%d\n", int64(1e12)+int64(i), edge, bit)
	}
	source := data.Bytes()
	original := bytes.Clone(source)
	r, err := CompareBytes(source, source, Options{Marker: "D0", MaxOperationUS: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(source, original) {
		t.Fatal("decimal normalization changed source bytes")
	}
	for _, m := range []MarkerStats{r.Marker.Before, r.Marker.After} {
		if m.CompleteCount != 1 || m.TooLongCount != 1 {
			t.Errorf("lost exact marker edges: %+v", m)
		}
	}
}
