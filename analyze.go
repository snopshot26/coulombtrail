package coulombtrail

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"path/filepath"
	"sort"
)

const (
	overviewSize = 1000
	contextRows  = 64
	historySize  = 2048 + contextRows
	maxGroups    = 96
)

// A deterministic reservoir avoids sampling the same phase of a periodic signal.
type reservoir struct {
	values   []float64
	n, limit int
	rng      *rand.Rand
}

func (r *reservoir) add(x float64) {
	r.n++
	if len(r.values) < r.limit {
		r.values = append(r.values, x)
		return
	}
	if r.rng == nil {
		r.rng = rand.New(rand.NewSource(37))
	}
	if i := r.rng.Intn(r.n); i < r.limit {
		r.values[i] = x
	}
}
func (r *reservoir) median() float64 {
	sort.Float64s(r.values)
	return r.values[len(r.values)/2]
}

type train struct {
	count               int
	width, charge, last float64
	amplitude           float64
	periods             reservoir
	period              *float64
	window              *Window
}

func closeTo(a, b, relative float64) bool { return math.Abs(a-b) <= relative*math.Max(a, b) }

func (g *train) add(w Window) {
	if g.count == 0 {
		g.window = &w
		g.periods.limit = 1024
	} else {
		g.periods.add(w.StartS - g.last)
	}
	g.last = w.StartS
	g.count++
	width := w.EndS - w.StartS
	g.width += (width - g.width) / float64(g.count)
	g.amplitude += (w.ChargeUC/width - g.amplitude) / float64(g.count)
	g.charge += w.ChargeUC
}

// estimatePeriod returns the percentage of sampled spacings that agree
// with the median. Call only for groups with at least three pulses.
func (g *train) estimatePeriod() float64 {
	median := g.periods.median()
	inliers := 0
	for _, v := range g.periods.values {
		if closeTo(v, median, .1) {
			inliers++
		}
	}
	percent := 100 * float64(inliers) / float64(len(g.periods.values))
	if percent >= minRegularPercent {
		ms := median * 1e3
		g.period = &ms
	}
	return percent
}

type analysis struct {
	Trace
	input            scanResult
	marker           MarkerStats
	trains           []*train
	groupByAmplitude bool
	warnings         []warning
	history          [historySize][2]float64
	active           Window
	first            int
	pending          []*Window
}

func (a *analysis) finish(t float64) error {
	if a.active.ChargeUC == 0 {
		return nil
	}
	w := a.active
	a.active = Window{}
	w.EndS = t
	width := t - w.StartS
	amplitude := w.ChargeUC / width
	var match *train
	best := math.Inf(1)
	for _, g := range a.trains {
		d := g.distance(width, amplitude, a.groupByAmplitude)
		if d < best {
			match, best = g, d
			if !a.groupByAmplitude {
				break // Preserve first compatible width in the default mode.
			}
		}
	}
	if match != nil {
		match.add(w)
		return nil
	}
	if len(a.trains) >= maxGroups {
		return fmt.Errorf("too many pulse groups (limit %d); check the threshold and input quality", maxGroups)
	}
	start := max(0, a.first-contextRows, a.Samples-historySize)
	w.Truncated = start > a.first
	for i := start; i < a.Samples; i++ {
		w.Samples = append(w.Samples, a.history[i%historySize])
	}
	g := new(train)
	g.add(w)
	a.trains = append(a.trains, g)
	a.pending = append(a.pending, g.window)
	return nil
}

func (a *analysis) remember(row [2]float64) {
	a.history[a.Samples%historySize] = row
	keep := a.pending[:0]
	for _, w := range a.pending {
		w.Samples = append(w.Samples, row)
		// Retain at most contextRows raw samples after the event.
		i := len(w.Samples) - contextRows
		if i < 0 || w.Samples[i][0] < w.EndS {
			keep = append(keep, w)
		}
	}
	a.pending = keep
	a.Samples++
}

// integrate uses a left hold on [previous timestamp, current timestamp).
// An endpoint observation closes the previous interval but has no weight itself.
func (a *analysis) integrate(f io.ReadSeeker, opts Options, sink OperationSink) error {
	bins := min(overviewSize, a.Samples-1)
	a.Samples = 0
	a.Overview = make([][4]float64, bins)
	for i := range a.Overview {
		a.Overview[i] = [4]float64{float64(i) * a.DurationS / float64(bins), math.Inf(1), math.Inf(-1), 0}
	}
	var prev [2]float64
	var charge compensatedSum
	var onTime float64
	operations := newMarkerAccumulator(opts)
	operations.sink = sink
	var highBoundaries int
	var jitter float64
	input, err := scan(f, opts, func(t, u, interval float64, high bool, raw timestamp) error {
		if a.Samples > 0 {
			start, current := prev[0], prev[1]
			dt := t - start
			ratio := dt * 1e6 / a.IntervalUS
			if ratio > 1.5+1e-8 {
				return fmt.Errorf("gap at %.9g s (%.3gx typical interval); repeat capture", start, ratio)
			}
			if ratio < .8 || ratio > 1.2 {
				jitter = max(jitter, math.Abs(ratio-1))
			}
			charge.add(dt * current)
			// Split intervals crossing bin edges to preserve the integral on zoom-out.
			for i := int(start / a.DurationS * float64(bins)); i < bins; i++ {
				b := &a.Overview[i]
				if b[0] >= t {
					break
				}
				end := float64(i+1) * a.DurationS / float64(bins)
				overlap := min(end, t) - max(b[0], start)
				// Converting timestamps and computing bin edges can place
				// the same boundary a few floating-point steps apart.
				scale := max(end, t)
				ulp := math.Nextafter(scale, math.Inf(1)) - scale
				if overlap <= 0 || (overlap <= 4*ulp && overlap < dt/2) {
					continue
				}
				b[1] = min(b[1], current)
				b[2] = max(b[2], current)
				b[3] += current * (overlap / (end - b[0]))
			}
			if current > a.ThresholdUA {
				if a.active.ChargeUC == 0 {
					a.active.StartS = start
					a.first = a.Samples - 1
					if start == 0 {
						highBoundaries++
					}
				}
				onTime += dt
				a.active.ChargeUC += (current - a.FloorUA) * dt
			} else if err := a.finish(start); err != nil {
				return err
			}
		}
		if opts.Marker != "" {
			if err := operations.observe(t, interval, prev[1], high, raw); err != nil {
				return err
			}
		}
		prev = [2]float64{t, u}
		a.remember(prev)
		return nil
	})
	if err != nil {
		return err
	}
	if !bytes.Equal(a.input.digest, input.digest) {
		return errors.New("CSV changed during analysis")
	}
	// A final rising edge is clipped even though it has no measured duration.
	if prev[1] > a.ThresholdUA {
		highBoundaries++
	}
	if err := a.finish(prev[0]); err != nil {
		return err
	}
	if opts.Marker != "" {
		if operations.high {
			if err := operations.closeRun(prev[0], timestamp{}, true); err != nil {
				return err
			}
		}
		a.marker = operations.stats()
		a.checkMarker(operations, opts)
	}
	const maxDuty = .35
	const minSamples = 100
	if jitter > 0 {
		a.warn("Sample spacing varies by over 20%. Check the capture clock.", WarningDetail{
			Code: "sample_jitter", Metric: "largest deviation from median spacing", Unit: "%",
			Measured: 100 * jitter, Rule: "<=", Expected: 20,
			Action: "Verify timestamp precision and repeat with a stable sample clock.",
		})
	}
	if highBoundaries > 0 {
		a.warn("A pulse touches the capture boundary. Record more context.", WarningDetail{
			Code: "pulse_boundary", Metric: "endpoints above pulse threshold", Unit: "endpoints",
			Measured: float64(highBoundaries), Rule: "=", Expected: 0,
			Action: "Include idle samples before and after the workload.",
		})
	}
	if onTime > maxDuty*a.DurationS {
		a.warn("Pulse duty exceeds 35%. Check the background estimate.", WarningDetail{
			Code: "pulse_duty", Metric: "time above pulse threshold", Unit: "%",
			Measured: 100 * onTime / a.DurationS, Rule: "<=", Expected: 100 * maxDuty,
			Action: "Check the estimated floor against a known idle interval.",
		})
	}
	if a.Samples < minSamples {
		a.warn("Fewer than 100 samples. Capture a longer trace.", WarningDetail{
			Code: "few_samples", Metric: "trace length", Unit: "samples",
			Measured: float64(a.Samples), Rule: ">=", Expected: minSamples,
			Action: "Extend the recording to include multiple workload cycles.",
		})
	}
	a.MeanUA = charge.sum / a.DurationS
	a.BackgroundUA = a.MeanUA
	for _, g := range a.trains {
		a.BackgroundUA -= g.charge / a.DurationS
	}
	a.checkGroups()
	return nil
}

func analyze(f io.ReadSeeker, path string, opts Options, sink OperationSink) (*analysis, error) {
	a := new(analysis)
	a.groupByAmplitude = opts.GroupByAmplitude
	a.Name = filepath.Base(path)
	a.PeakUA = math.Inf(-1)
	dt, amps := reservoir{limit: 65536}, reservoir{limit: 65536}
	input, err := scan(f, opts, func(t, u, _ float64, _ bool, _ timestamp) error {
		if a.Samples > 0 {
			dt.add(t - a.DurationS)
		}
		a.DurationS = t
		a.Samples++
		a.PeakUA = max(a.PeakUA, u)
		amps.add(u)
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.IntervalUS = dt.median() * 1e6
	if a.IntervalUS < .000001 {
		return nil, errors.New("sample interval below 1 ps")
	}
	a.FloorUA = amps.median()
	for i, x := range amps.values {
		amps.values[i] = math.Abs(x - a.FloorUA)
	}
	a.ThresholdUA = a.FloorUA + max(.5, 8*amps.median())
	if threshold := opts.ThresholdUA; threshold != nil {
		if *threshold <= a.FloorUA {
			return nil, fmt.Errorf("threshold must exceed estimated floor %.6g µA", a.FloorUA)
		}
		a.ThresholdUA = *threshold
	}
	a.input = input
	if err := a.integrate(f, opts, sink); err != nil {
		return nil, err
	}
	return a, nil
}
