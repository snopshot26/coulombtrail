//go:build linux && streambench

// run.py overlays this test into cmd/coulombtrail to reuse its CSV encoder.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	trail "github.com/snopshot26/coulombtrail"
)

// The scanner only needs rewinding. A partial line can span several Reads.
type wave struct {
	rows, i int
	line    [64]byte
	pending []byte
}

func (w *wave) Seek(off int64, whence int) (int64, error) {
	if off != 0 || whence != io.SeekStart {
		return 0, errors.New("only rewind supported")
	}
	w.i = 0
	w.pending = append(w.line[:0], "Time(s),Current(uA),D0\n"...)
	return 0, nil
}

func (w *wave) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if len(w.pending) == 0 {
			if w.i == w.rows {
				if n == 0 {
					return 0, io.EOF
				}
				break
			}
			w.pending = strconv.AppendInt(w.line[:0], int64(w.i), 10)
			if w.i%16 >= 4 && w.i%16 < 8 {
				w.pending = append(w.pending, ",5,1\n"...)
			} else {
				w.pending = append(w.pending, ",1,0\n"...)
			}
			w.i++
		}
		k := copy(p[n:], w.pending)
		n += k
		w.pending = w.pending[k:]
	}
	return n, nil
}

type pass struct {
	InputBytes, AllocBytes, Mallocs, HeapEnd, MaxRSSKiB uint64
	ElapsedNS                                           int64
}

type probe struct {
	previous *probe
	io.ReadSeeker
	Passes     []pass
	start      time.Time
	mem        runtime.MemStats
	cancel     context.CancelFunc
	cancelPass int
	canceled   time.Time
}

// Charge the first pass's post-scan reservoir processing to the first pass.
func (p *probe) finish() {
	if len(p.Passes) == 0 {
		return
	}
	x := &p.Passes[len(p.Passes)-1]
	x.ElapsedNS = time.Since(p.start).Nanoseconds()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	x.AllocBytes = mem.TotalAlloc - p.mem.TotalAlloc
	x.Mallocs = mem.Mallocs - p.mem.Mallocs
	x.HeapEnd = mem.HeapAlloc
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		panic(err)
	}
	x.MaxRSSKiB = uint64(usage.Maxrss)
}

func (p *probe) Seek(off int64, whence int) (int64, error) {
	if p.previous != nil {
		p.previous.finish()
		p.previous = nil
	}
	p.finish()
	p.Passes = append(p.Passes, pass{})
	runtime.ReadMemStats(&p.mem)
	p.start = time.Now()
	return p.ReadSeeker.Seek(off, whence)
}

func (p *probe) Read(b []byte) (int, error) {
	n, err := p.ReadSeeker.Read(b)
	x := &p.Passes[len(p.Passes)-1]
	x.InputBytes += uint64(n)
	if len(p.Passes) == p.cancelPass && x.InputBytes >= 65536 && p.canceled.IsZero() {
		p.canceled = time.Now()
		p.cancel()
	}
	return n, err
}

type byteCounter int64

func (c *byteCounter) Write(b []byte) (int, error) {
	*c += byteCounter(len(b))
	return len(b), nil
}

type config struct {
	Rows, CancelPass  int
	Journal, Keysight bool
	Left, Right       string
}

type measurement struct {
	Before, After                 []pass
	AnalyzeNS, CancelNS           int64
	CSVBytes                      byteCounter
	Events                        [2]int
	ChargeUC                      [2]float64
	Rows                          [2]int
	MeanUA, DurationS, IntervalUS [2]float64
	Status, ReportSHA256          string
	DeltaUA                       float64
	Preview                       int
	PeakRSSKiB                    int64
	AllocBytes, Mallocs           uint64
}

func TestStreamProbe(t *testing.T) {
	var cfg config
	if err := json.Unmarshal([]byte(os.Getenv("STREAM_CONFIG")), &cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left := probe{cancel: cancel, cancelPass: cfg.CancelPass}
	right := probe{previous: &left}
	opts := trail.Options{Keysight: cfg.Keysight}
	const ref = 160
	if cfg.Rows > 0 {
		if cfg.Rows%16 != 0 {
			t.Fatal("expected full periods")
		}
		left.ReadSeeker = &wave{rows: cfg.Rows}
		right.ReadSeeker = &wave{rows: ref}
		opts.Marker = "D0"
	} else {
		for p, name := range map[*probe]string{&left: cfg.Left, &right: cfg.Right} {
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			p.ReadSeeker = f
		}
	}
	var m measurement
	var sink trail.OperationSink
	var w *bufio.Writer
	var begin, end runtime.MemStats
	runtime.ReadMemStats(&begin)
	start := time.Now()
	if cfg.Journal {
		w = bufio.NewWriterSize(&m.CSVBytes, 64*1024)
		if _, err := w.WriteString(operationHeader); err != nil {
			t.Fatal(err)
		}
		sink = func(e trail.OperationEvent) error {
			i := 0
			if e.Side == "after" {
				i = 1
			} else if e.Side != "before" {
				return errors.New("bad side")
			}
			s := float64(16*m.Events[i] + 4)
			if e.Index != m.Events[i]+1 || e.StartS != s || e.EndS != s+4 || e.DurationS != 4 || e.ChargeUC != 20 || !e.Complete || e.ClippedStart || e.ClippedEnd {
				return fmt.Errorf("unexpected event %+v", e)
			}
			m.Events[i]++
			m.ChargeUC[i] += e.ChargeUC
			return writeOperation(w, e)
		}
	}
	r, err := trail.CompareStreamsContext(ctx, &left, &right, cfg.Left, cfg.Right, opts, sink)
	returned := time.Now()
	if err == nil && w != nil {
		if err = w.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	m.AnalyzeNS = time.Since(start).Nanoseconds()
	runtime.ReadMemStats(&end)
	m.AllocBytes = end.TotalAlloc - begin.TotalAlloc
	m.Mallocs = end.Mallocs - begin.Mallocs
	if len(right.Passes) == 0 {
		left.finish()
	}
	right.finish()
	m.Before, m.After = left.Passes, right.Passes
	if cfg.CancelPass != 0 {
		if !errors.Is(err, context.Canceled) || r != nil || left.canceled.IsZero() {
			t.Fatalf("expected cancellation, got %v", err)
		}
		m.CancelNS = returned.Sub(left.canceled).Nanoseconds()
		m.Status = "canceled"
	} else {
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Before) != 2 || len(m.After) != 2 {
			t.Fatal("expected two passes")
		}
		m.Status = r.Status
		m.DeltaUA = r.DeltaUA
		m.Preview = len(r.OperationPreview)
		if cfg.Rows == 0 && r.Marker != nil {
			t.Fatal("unexpected marker")
		}
		for i, x := range []trail.Trace{r.Before, r.After} {
			m.Rows[i], m.MeanUA[i], m.DurationS[i], m.IntervalUS[i] = x.Samples, x.MeanUA, x.DurationS, x.IntervalUS
			if cfg.Rows == 0 {
				continue
			}
			n := []int{cfg.Rows, ref}[i]
			k := n / 16
			b := []trail.MarkerStats{r.Marker.Before, r.Marker.After}[i]
			if x.Samples != n || x.DurationS != float64(n-1) || math.Abs(x.MeanUA-float64(2*n-1)/float64(n-1)) > 1e-12 ||
				b.CompleteCount != k || b.IncompleteCount != 0 || b.CompleteChargeUC != float64(20*k) || b.RestChargeUC != float64(12*k-1) ||
				b.MeanChargeUC == nil || *b.MeanChargeUC != 20 || b.MaxOperation == nil || b.MaxOperation.ChargeUC != 20 {
				t.Fatalf("bad side %d: %+v", i, b)
			}
			if cfg.Journal && (m.Events[i] != k || m.ChargeUC[i] != b.CompleteChargeUC) {
				t.Fatal("wrong journal totals")
			}
			m.Events[i], m.ChargeUC[i] = k, b.CompleteChargeUC
		}
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		m.ReportSHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		t.Fatal(err)
	}
	m.PeakRSSKiB = usage.Maxrss
	if err := json.NewEncoder(os.Stdout).Encode(m); err != nil {
		t.Fatal(err)
	}
}
