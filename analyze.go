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

func (g *train) estimatePeriod() {
	if g.count < 3 {
		return
	}
	median := g.periods.median()
	inliers := 0
	for _, v := range g.periods.values {
		if closeTo(v, median, .1) {
			inliers++
		}
	}
	if 5*inliers >= 4*len(g.periods.values) {
		ms := median * 1e3
		g.period = &ms
	}
}

type analysis struct {
	Trace
	marker           MarkerStats
	trains           []*train
	groupByAmplitude bool
	warnings         []string
	history          [historySize][2]float64
	active           Window
	first            int
	pending          []*Window
}

func (a *analysis) warn(msg string) { a.warnings = append(a.warnings, msg) }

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
func (a *analysis) integrate(f io.ReadSeeker, checksum []byte, opts Options) error {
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
	var clipped, jitter bool
	digest, err := scan(f, opts.Marker, func(t, u, interval float64, high bool, raw timestamp) error {
		if a.Samples > 0 {
			start, current := prev[0], prev[1]
			dt := t - start
			ratio := dt * 1e6 / a.IntervalUS
			if ratio > 1.5+1e-8 {
				return fmt.Errorf("gap at %.9g s (%.3gx typical interval); repeat capture", start, ratio)
			}
			if ratio < .8 || ratio > 1.2 {
				jitter = true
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
						clipped = true
					}
				}
				onTime += dt
				a.active.ChargeUC += (current - a.FloorUA) * dt
			} else if err := a.finish(start); err != nil {
				return err
			}
		}
		if opts.Marker != "" {
			operations.observe(t, interval, prev[1], high, raw)
		}
		prev = [2]float64{t, u}
		a.remember(prev)
		return nil
	})
	if err != nil {
		return err
	}
	if !bytes.Equal(checksum, digest) {
		return errors.New("CSV changed during analysis")
	}
	// A final rising edge is clipped even though it has no measured duration.
	if prev[1] > a.ThresholdUA {
		clipped = true
	}
	if err := a.finish(prev[0]); err != nil {
		return err
	}
	if opts.Marker != "" {
		a.marker = operations.finish()
		if a.marker.IncompleteCount > 0 {
			a.warn("Marker high at a capture boundary. Incomplete operations are excluded from per-operation means.")
		}
		if a.marker.CompleteCount == 0 {
			a.warn("No complete marker operations. Record a low to high to low transition.")
		}
		if opts.ExpectOperations > 0 && a.marker.CompleteCount != opts.ExpectOperations {
			a.warn(fmt.Sprintf("Expected %d complete marker operations, observed %d.", opts.ExpectOperations, a.marker.CompleteCount))
		}
		if operations.unchecked {
			a.warn("Could not check all marker durations. Re-export edge timestamps with shorter decimals or smaller exponents.")
		}
		if a.marker.TooShortCount > 0 {
			a.warn(fmt.Sprintf("Complete marker operations shorter than %g µs: %d.", opts.MinOperationUS, a.marker.TooShortCount))
		}
		if a.marker.TooLongCount > 0 {
			a.warn(fmt.Sprintf("Complete marker operations longer than %g µs: %d.", opts.MaxOperationUS, a.marker.TooLongCount))
		}
	}
	if jitter {
		a.warn("Sample spacing varies by over 20%. Check the capture clock.")
	}
	if clipped {
		a.warn("A pulse touches the capture boundary. Record more context.")
	}
	if onTime > .35*a.DurationS {
		a.warn("Pulse duty exceeds 35%. Check the background estimate.")
	}
	if a.Samples < 100 {
		a.warn("Fewer than 100 samples. Capture a longer trace.")
	}
	a.MeanUA = charge.sum / a.DurationS
	a.BackgroundUA = a.MeanUA
	var sparse, narrow, irregular bool
	for _, g := range a.trains {
		a.BackgroundUA -= g.charge / a.DurationS
		g.estimatePeriod()
		if g.count < 3 {
			sparse = true
		} else if g.period == nil {
			irregular = true
		}
		if g.width*1e6 < 1.9*a.IntervalUS {
			narrow = true
		}
	}
	if sparse {
		a.warn("A pulse group has fewer than three events. Its period is unknown.")
	}
	if irregular {
		a.warn("Irregular pulse spacing. Similar widths may combine several sources.")
	}
	if narrow {
		a.warn("A group averages fewer than two samples per pulse. Increase the sample rate.")
	}
	return nil
}

func analyze(f io.ReadSeeker, path string, opts Options) (*analysis, error) {
	a := new(analysis)
	a.groupByAmplitude = opts.GroupByAmplitude
	a.Name = filepath.Base(path)
	a.PeakUA = math.Inf(-1)
	dt, amps := reservoir{limit: 65536}, reservoir{limit: 65536}
	digest, err := scan(f, opts.Marker, func(t, u, _ float64, _ bool, _ timestamp) error {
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
	if err := a.integrate(f, digest, opts); err != nil {
		return nil, err
	}
	return a, nil
}
