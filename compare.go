package coulombtrail

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
)

// BudgetTolerance is the absolute allowance for rounding in either budget's units.
const BudgetTolerance = 1e-9

// Compare reads each seekable CSV twice and produces a bounded-size report.
// Incomplete or malformed captures return an error instead of a budget verdict.
func Compare(before, after string, options Options) (*Report, error) {
	return CompareContext(context.Background(), before, after, options, nil)
}

// CompareContext is the file-based equivalent of CompareStreamsContext.
func CompareContext(ctx context.Context, before, after string, options Options, sink OperationSink) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	left, err := os.Open(before)
	if err != nil {
		return nil, err
	}
	defer left.Close()
	right, err := os.Open(after)
	if err != nil {
		return nil, err
	}
	defer right.Close()
	return CompareStreamsContext(ctx, left, right, before, after, options, sink)
}

// CompareBytes runs the same analyzer on CSV data held in memory.
func CompareBytes(before, after []byte, opts Options) (*Report, error) {
	return CompareStreams(bytes.NewReader(before), bytes.NewReader(after), "before.csv", "after.csv", opts)
}

// CompareStreams reads each input twice from the beginning. Supply display names
// separately so reports can identify files without needing filesystem access.
func CompareStreams(left, right io.ReadSeeker, before, after string, options Options) (*Report, error) {
	return CompareStreamsContext(context.Background(), left, right, before, after, options, nil)
}

type contextReader struct {
	io.ReadSeeker
	ctx context.Context
}

func (r contextReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.ReadSeeker.Read(buf)
}

// CompareStreamsContext adds optional streaming of marker runs to CompareStreams.
// Cancellation is checked between reads in both passes and before each event.
// It cannot interrupt a blocked reader or sink. Events are tentative until the
// comparison returns a nil error, including the digest and conditions checks.
func CompareStreamsContext(ctx context.Context, left, right io.ReadSeeker, before, after string, options Options, sink OperationSink) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctx.Done() != nil {
		left = contextReader{left, ctx}
		right = contextReader{right, ctx}
	}
	for _, v := range []*float64{options.BudgetUA, options.BudgetUC, options.ThresholdUA} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return nil, fmt.Errorf("options must be finite")
		}
	}
	if options.Keysight && options.Marker != "" {
		return nil, fmt.Errorf("-keysight does not support -marker")
	}
	if options.Marker != "" {
		options.Marker = strings.TrimSpace(options.Marker)
		if options.Marker == "" {
			return nil, fmt.Errorf("marker column name cannot be blank")
		}
	}
	if options.BudgetUC != nil && options.Marker == "" {
		return nil, fmt.Errorf("-budget-uc requires -marker")
	}
	if err := options.validateMarkerChecks(); err != nil {
		return nil, err
	}
	if sink != nil && options.Marker == "" {
		return nil, fmt.Errorf("operation sink requires a marker")
	}
	var beforeRuns, afterRuns operationSample
	stream := func(side string, preview *operationSample) OperationSink {
		if options.Marker == "" {
			return nil
		}
		return func(event OperationEvent) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			event.Side = side
			preview.add(event)
			if sink != nil {
				return sink(event)
			}
			return nil
		}
	}
	a, err := analyze(left, before, options, stream("before", &beforeRuns))
	if err != nil {
		return nil, fmt.Errorf("before: %w", err)
	}
	b, err := analyze(right, after, options, stream("after", &afterRuns))
	if err != nil {
		return nil, fmt.Errorf("after: %w", err)
	}
	r := &Report{Schema: 1, Status: "compared", Before: a.Trace, After: b.Trace, DeltaUA: b.MeanUA - a.MeanUA, Warnings: []string{}, Groups: []Group{}}
	r.GroupByAmplitude = options.GroupByAmplitude
	r.Keysight = options.Keysight
	r.ExtraUCPerHour = r.DeltaUA * 3600
	if options.Conditions != nil {
		if err := options.Conditions.check(r, a, b, options); err != nil {
			return nil, fmt.Errorf("conditions: %w", err)
		}
	}
	applyBudget := func(limit, delta *float64) *float64 {
		if limit == nil {
			return nil
		}
		value := *limit
		if delta == nil {
			// Missing complete operations always generate a review warning.
			r.Status = "review"
		} else if *delta-value > BudgetTolerance {
			r.Status = "fail"
		} else if r.Status == "compared" {
			r.Status = "pass"
		}
		return &value
	}
	r.BudgetUA = applyBudget(options.BudgetUA, &r.DeltaUA)
	if options.Marker != "" {
		m := &MarkerComparison{
			Column: options.Marker, Before: a.marker, After: b.marker,
			ExpectOperations: options.ExpectOperations,
			MinOperationUS:   options.MinOperationUS, MaxOperationUS: options.MaxOperationUS,
		}
		if m.Before.MeanChargeUC != nil && m.After.MeanChargeUC != nil {
			delta := *m.After.MeanChargeUC - *m.Before.MeanChargeUC
			m.DeltaMeanChargeUC = &delta
		}
		m.CurrentChange = m.currentChange(a.DurationS, b.DurationS)
		m.BudgetUC = applyBudget(options.BudgetUC, m.DeltaMeanChargeUC)
		r.Marker = m
		r.OperationPreview = append(beforeRuns.events(), afterRuns.events()...)
	}
	for _, w := range a.warnings {
		r.warn("before", "Before: "+w.text, w.detail)
	}
	for _, w := range b.warnings {
		r.warn("after", "After: "+w.text, w.detail)
	}
	r.checkDifference("duration_mismatch", a.DurationS, b.DurationS, "s",
		"Recording lengths differ by over 10%. Match scenario durations.",
		"Repeat both captures with the same start trigger and workload window.")
	r.checkDifference("interval_mismatch", a.IntervalUS, b.IntervalUS, "µs",
		"Sample intervals differ by over 10%. Match the capture rates.",
		"Use the same sampling rate and export settings for both traces.")
	for _, g := range a.trains {
		h := Group{DurationUS: g.width * 1e6, PeriodMS: g.period, BeforeCount: g.count, BeforeUA: g.charge / a.DurationS, BeforeWindow: g.window}
		if options.GroupByAmplitude {
			h.BeforeAmplitudeUA = &g.amplitude
		}
		r.Groups = append(r.Groups, h)
	}
	for i, match := range matchTrains(a.trains, b.trains, options.GroupByAmplitude) {
		g := b.trains[i]
		if match < 0 {
			match = len(r.Groups)
			r.Groups = append(r.Groups, Group{})
		}
		h := &r.Groups[match]
		if options.GroupByAmplitude {
			h.AfterAmplitudeUA = &g.amplitude
		}
		h.DurationUS, h.PeriodMS = g.width*1e6, g.period
		h.AfterCount, h.AfterUA, h.AfterWindow = g.count, g.charge/b.DurationS, g.window
	}
	for i := range r.Groups {
		g := &r.Groups[i]
		g.DeltaUA = g.AfterUA - g.BeforeUA
	}
	sort.SliceStable(r.Groups, func(i, j int) bool { return math.Abs(r.Groups[i].DeltaUA) > math.Abs(r.Groups[j].DeltaUA) })
	for i := range r.Groups {
		r.Groups[i].ID = fmt.Sprintf("P%02d", i+1)
	}
	if len(r.WarningDetails) > 0 {
		r.Status = "review"
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Report) warn(scope, text string, detail WarningDetail) {
	detail.Scope = scope
	r.Warnings = append(r.Warnings, text)
	r.WarningDetails = append(r.WarningDetails, detail)
}

func (r *Report) checkDifference(code string, a, b float64, unit, text, action string) {
	const tolerance = .1
	if !closeTo(a, b, tolerance) {
		r.warn("pair", text, WarningDetail{
			Code: code, Metric: "relative difference", Unit: "%",
			Measured: 100 * math.Abs(a-b) / math.Max(a, b), Rule: "<=", Expected: 100 * tolerance,
			Before: a, After: b, PairUnit: unit, Action: action,
		})
	}
}
