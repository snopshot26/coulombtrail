package coulombtrail

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

const eventCSV = "Time(s),D0,Current(uA)\n10,0,1\n11,1,-2\n12,0,1\n13,1,-2\n14,0,1\n15,1,1\n"

func TestOperationStream(t *testing.T) {
	before := strings.NewReader(eventCSV)
	after := strings.NewReader("Time(s),D0,Current(uA)\n10,1,3\n11,1,4\n")
	want := []OperationEvent{
		{Side: "before", Index: 1, Operation: Operation{1, 2, -2}, DurationS: 1, Complete: true},
		{Side: "before", Index: 2, Operation: Operation{3, 4, -2}, DurationS: 1, Complete: true},
		{Side: "before", Index: 3, Operation: Operation{5, 5, 0}, ClippedEnd: true},
		{Side: "after", Index: 1, Operation: Operation{0, 1, 3}, DurationS: 1, ClippedStart: true, ClippedEnd: true},
	}
	n := 0
	r, err := CompareStreamsContext(context.Background(), before, after, "a", "b", Options{Marker: "D0"}, func(e OperationEvent) error {
		if n >= len(want) || e != want[n] {
			t.Fatalf("event %d: %+v", n, e)
		}
		n++
		return nil
	})
	if err != nil || n != len(want) || r.Status != "review" {
		t.Fatal(n, err)
	}
	a, b := r.Marker.Before, r.Marker.After
	if *a.MaxOperation != want[0].Operation || *a.MeanChargeUC != -2 || b.MaxOperation != nil || b.MeanChargeUC != nil {
		t.Fatal(a, b)
	}
}

func TestOperationAbort(t *testing.T) {
	for _, tc := range []struct {
		marker string
		stopAt int
		err    error
	}{
		{"", 0, nil}, // Invalid even before reading.
		{"D0", 0, context.Canceled},
		{"D0", 1, context.Canceled},
		{"D0", 6, context.Canceled}, // Last clipped event.
		{"D0", 2, io.ErrShortWrite},
		{"D0", 6, io.ErrShortWrite},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		if tc.stopAt == 0 && tc.err != nil {
			cancel()
		}
		n := 0
		r, err := CompareStreamsContext(ctx, strings.NewReader(eventCSV), strings.NewReader(eventCSV), "a", "b", Options{Marker: tc.marker}, func(OperationEvent) error {
			n++
			if n == tc.stopAt {
				if tc.err == context.Canceled {
					cancel()
				} else {
					return tc.err
				}
			}
			return nil
		})
		cancel()
		if r != nil || err == nil || n != tc.stopAt || (tc.err != nil && !errors.Is(err, tc.err)) {
			t.Fatalf("%+v: %d events, %v", tc, n, err)
		}
	}
}

type cancelReader struct {
	*strings.Reader
	pass, cancelAt, reads int
	cancel                context.CancelFunc
}

func (r *cancelReader) Seek(offset int64, whence int) (int64, error) {
	r.pass++
	return r.Reader.Seek(offset, whence)
}

func (r *cancelReader) Read(p []byte) (int, error) {
	if r.pass == r.cancelAt {
		r.reads++
		r.cancel()
	}
	return r.Reader.Read(p)
}

func TestCancelEachPassWithoutEvents(t *testing.T) {
	for _, pass := range []int{1, 2} {
		ctx, cancel := context.WithCancel(context.Background())
		raw := strings.Repeat("\n", 20000) + eventCSV
		left := &cancelReader{Reader: strings.NewReader(raw), cancelAt: pass, cancel: cancel}
		r, err := CompareStreamsContext(ctx, left, strings.NewReader(raw), "a", "b", Options{}, nil)
		cancel()
		if r != nil || !errors.Is(err, context.Canceled) || left.reads != 1 || left.pass != pass {
			t.Fatal(pass, left.reads, left.pass, err)
		}
	}
}

func TestOperationPreview(t *testing.T) {
	var input strings.Builder
	input.WriteString("Time(s),D0,Current(uA)\n")
	for i := 0; i <= 10001; i++ {
		// First and final high runs are clipped. Tied complete peaks #31 and #32.
		current := -3
		if i == 60 || i == 62 {
			current = -2
		}
		bit := 1 - i%2
		if i == 10001 {
			bit = 1
		}
		fmt.Fprintf(&input, "%d,%d,%d\n", i, bit, current)
	}
	left, right := input.String(), eventCSV
	var want []OperationEvent
	r, err := CompareStreamsContext(context.Background(), strings.NewReader(left), strings.NewReader(right),
		"a", "b", Options{Marker: "D0"}, func(e OperationEvent) error {
			if e.Index <= 20 || e.Index == 31 || e.Index == 5001 {
				want = append(want, e)
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := CompareBytes([]byte(left), []byte(right), Options{Marker: "D0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 25 || !slices.Equal(want, r.OperationPreview) || !slices.Equal(want, plain.OperationPreview) {
		t.Fatalf("got %+v and %+v, want %+v", r.OperationPreview, plain.OperationPreview, want)
	}
}

// A read ending mid-record leaves a partial token in bufio.Scanner.
type splitReader struct {
	*strings.Reader
	pass, stop, cut int
	cancel          context.CancelFunc
	failure         error
}

func (r *splitReader) Seek(offset int64, whence int) (int64, error) {
	r.pass++
	return r.Reader.Seek(offset, whence)
}

func (r *splitReader) Read(p []byte) (int, error) {
	if r.pass != r.stop {
		return r.Reader.Read(p)
	}
	n, _ := r.Reader.Read(p[:r.cut])
	if r.cancel != nil {
		r.cancel()
	}
	return n, r.failure
}

func TestInterruptedCSVRecord(t *testing.T) {
	for _, input := range []struct {
		raw      string
		cut      int
		keysight bool
	}{
		{eventCSV, 4, false}, // CSV header.
		{eventCSV, len("Time(s),D0,Current(uA)\n10,0,1\n11,"), false},
		// A complete-looking final token still carries the read failure.
		{eventCSV, len("Time(s),D0,Current(uA)\n10,0,1\n11,1,-2"), false},
		{"14585A Exported Waveform\n", 5, true},
	} {
		for _, pass := range []int{1, 2} {
			if input.keysight && pass == 2 {
				continue
			}
			for _, failure := range []error{nil, io.ErrUnexpectedEOF} {
				ctx, cancel := context.WithCancel(context.Background())
				left := &splitReader{Reader: strings.NewReader(input.raw), stop: pass, cut: input.cut, failure: failure}
				want := failure
				if failure == nil {
					left.cancel = cancel
					want = context.Canceled
				}
				r, err := CompareStreamsContext(ctx, left, strings.NewReader(eventCSV), "a", "b", Options{Keysight: input.keysight}, nil)
				cancel()
				if r != nil || !errors.Is(err, want) {
					t.Errorf("pass %d cut %d: got %v, want %v", pass, input.cut, err, want)
				}
			}
		}
	}
	// A malformed last row at ordinary EOF remains a CSV error.
	bad := eventCSV + "16,0"
	if r, err := CompareBytes([]byte(bad), []byte(eventCSV), Options{}); r != nil || !errors.Is(err, csv.ErrFieldCount) {
		t.Fatalf("bad CSV: %v", err)
	}
}
