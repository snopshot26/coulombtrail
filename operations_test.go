package coulombtrail

import (
	"context"
	"errors"
	"io"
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
