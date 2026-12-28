package coulombtrail

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestEveryByteInterruption(t *testing.T) {
	count := 0
	for _, input := range []struct {
		text string
		opts Options
	}{
		{eventCSV, Options{}},
		{eventCSV, Options{Marker: "D0"}},
		{waveform, Options{Keysight: true}},
		{"Time(s),Current(uA)\n0,1\n1,11\n2,21", Options{}},
	} {
		// No trailing newline must still succeed at ordinary EOF.
		base := strings.TrimRight(input.text, "\r\n")
		if r, err := CompareBytes([]byte(base), []byte(base), input.opts); err != nil || r.DeltaUA != 0 {
			t.Fatal(err)
		}
		for i := 0; i <= len(input.text); i++ {
			for _, pass := range []int{1, 2} {
				for _, before := range []bool{true, false} {
					for _, failure := range []error{nil, io.ErrUnexpectedEOF} {
						ctx, cancel := context.WithCancel(context.Background())
						bad := &splitReader{Reader: strings.NewReader(input.text), stop: pass, cut: i, failure: failure}
						want := failure
						if failure == nil {
							bad.cancel = cancel
							want = context.Canceled
						}
						var left, right io.ReadSeeker = bad, strings.NewReader(input.text)
						if !before {
							left, right = right, left
						}
						var sink OperationSink
						if input.opts.Marker != "" {
							sink = func(e OperationEvent) error {
								if (e.Side == "before") == before {
									t.Fatalf("emitted partial event: cut %d %+v", i, e)
								}
								return nil
							}
						}
						r, err := CompareStreamsContext(ctx, left, right, "a", "b", input.opts, sink)
						cancel()
						if r != nil || !errors.Is(err, want) {
							t.Fatalf("cut %d pass %d before %v: got %v, want %v", i, pass, before, err, want)
						}
						count++
					}
				}
			}
		}
	}
	t.Log("checked", count, "interruptions")
}

func TestSinkCancelsWithFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := CompareStreamsContext(ctx, strings.NewReader(eventCSV), strings.NewReader(eventCSV), "a", "b", Options{Marker: "D0"}, func(OperationEvent) error { cancel(); return io.ErrShortWrite })
	if r != nil || !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
}
