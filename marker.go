package coulombtrail

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

func (o Options) validateMarkerChecks() error {
	if o.ExpectOperations == 0 && o.MinOperationUS == 0 && o.MaxOperationUS == 0 {
		return nil
	}
	if o.Marker == "" {
		return fmt.Errorf("-expect-operations, -min-operation-us and -max-operation-us require -marker")
	}
	if o.ExpectOperations < 0 {
		return fmt.Errorf("-expect-operations must be positive when set")
	}
	if int64(o.ExpectOperations) > 1<<53-1 {
		return fmt.Errorf("-expect-operations cannot exceed 9007199254740991 for exact browser reporting")
	}
	for _, us := range []float64{o.MinOperationUS, o.MaxOperationUS} {
		if us < 0 || math.IsNaN(us) || math.IsInf(us, 0) {
			return fmt.Errorf("operation duration bounds must be positive and finite when set")
		}
	}
	if o.MaxOperationUS > 0 && o.MinOperationUS > o.MaxOperationUS {
		return fmt.Errorf("-min-operation-us cannot exceed -max-operation-us")
	}
	return nil
}

// MarkerComparison compares gross charge per complete active-high operation.
// The delta is unavailable if either side has no complete operation.
type MarkerComparison struct {
	Column            string      `json:"column"`
	BudgetUC          *float64    `json:"budget_uc"`
	ExpectOperations  int         `json:"expect_operations,omitempty"`
	MinOperationUS    float64     `json:"min_operation_us,omitempty"`
	MaxOperationUS    float64     `json:"max_operation_us,omitempty"`
	Before            MarkerStats `json:"before"`
	After             MarkerStats `json:"after"`
	DeltaMeanChargeUC *float64    `json:"delta_mean_charge_uc"`
	// Older schema 1 reports omit the current breakdown.
	CurrentChange *MarkerCurrentChange `json:"current_change,omitempty"`
}

// MarkerCurrentChange partitions the change in whole-recording mean current
// into CompleteUA + IncompleteUA + RestUA. Only CompleteUA splits further,
// into RateUA + ChargeUA. Both terms are nil without two measured means.
// All charges are gross, including any work concurrent with the marker.
type MarkerCurrentChange struct {
	BeforeRateHz    float64  `json:"before_rate_hz"`
	AfterRateHz     float64  `json:"after_rate_hz"`
	CompleteUA      float64  `json:"complete_ua"`
	RateUA          *float64 `json:"rate_ua"`
	ChargeUA        *float64 `json:"charge_ua"`
	IncompleteUA    float64  `json:"incomplete_ua"`
	RestUA          float64  `json:"rest_ua"`
	FewerOperations bool     `json:"fewer_operations"`
}

func (m *MarkerComparison) currentChange(beforeS, afterS float64) *MarkerCurrentChange {
	a, b := m.Before, m.After
	f0 := float64(a.CompleteCount) / beforeS
	f1 := float64(b.CompleteCount) / afterS
	change := &MarkerCurrentChange{
		BeforeRateHz:    f0,
		AfterRateHz:     f1,
		CompleteUA:      b.CompleteChargeUC/afterS - a.CompleteChargeUC/beforeS,
		IncompleteUA:    b.IncompleteChargeUC/afterS - a.IncompleteChargeUC/beforeS,
		RestUA:          b.RestChargeUC/afterS - a.RestChargeUC/beforeS,
		FewerOperations: b.CompleteCount < a.CompleteCount,
	}
	if a.MeanChargeUC != nil && b.MeanChargeUC != nil {
		// Average the two orders of changing rate and charge. This splits
		// the interaction equally and reversing the pair negates both terms.
		rate := (f1 - f0) * (*a.MeanChargeUC + *b.MeanChargeUC) / 2
		charge := (f0 + f1) * (*b.MeanChargeUC - *a.MeanChargeUC) / 2
		change.RateUA, change.ChargeUA = &rate, &charge
	}
	return change
}

// Operation records gross charge over [StartS, EndS) in elapsed seconds.
type Operation struct {
	StartS   float64 `json:"start_s"`
	EndS     float64 `json:"end_s"`
	ChargeUC float64 `json:"charge_uc"`
}

// OperationEvent is one measured high run. Index starts at 1 on each side,
// including clipped runs. DurationS sums sample intervals. Complete means
// both edges were observed, even if the falling edge was the last sample.
type OperationEvent struct {
	Operation
	Side         string  `json:"side"`
	Index        int     `json:"index"`
	DurationS    float64 `json:"duration_s"`
	Complete     bool    `json:"complete"`
	ClippedStart bool    `json:"clipped_start"`
	ClippedEnd   bool    `json:"clipped_end"`
}

// OperationSink receives tentative events synchronously in capture order,
// side "before" then "after". An error aborts comparison. Discard all events
// if comparison fails. A nil sink disables the stream.
type OperationSink func(OperationEvent) error

// Keep both boundary runs and the first maximum available for inspection
// without growing the HTML or JSON with the number of operations.
type operationSample struct {
	first      []OperationEvent
	peak, last OperationEvent
}

func (s *operationSample) add(e OperationEvent) {
	if e.Index <= 20 {
		s.first = append(s.first, e)
	}
	if e.Complete && (!s.peak.Complete || e.ChargeUC > s.peak.ChargeUC) {
		s.peak = e
	}
	s.last = e
}

func (s *operationSample) events() []OperationEvent {
	rows := s.first
	if s.peak.Index > len(rows) && s.peak.Index != s.last.Index {
		rows = append(rows, s.peak)
	}
	if s.last.Index > len(s.first) {
		rows = append(rows, s.last)
	}
	return rows
}

// MarkerStats partitions the entire recording by digital level. Only runs
// with both observed edges enter the means and the maximum. Exact ties keep the first run.
type MarkerStats struct {
	CompleteCount   int        `json:"complete_count"`
	IncompleteCount int        `json:"incomplete_count"`
	TooShortCount   int        `json:"too_short_count,omitempty"`
	TooLongCount    int        `json:"too_long_count,omitempty"`
	MeanChargeUC    *float64   `json:"mean_charge_uc"`
	MeanDurationS   *float64   `json:"mean_duration_s"`
	MaxOperation    *Operation `json:"max_operation"`
	ActiveChargeUC  float64    `json:"active_charge_uc"`
	ActiveDurationS float64    `json:"active_duration_s"`
	ActiveMeanUA    *float64   `json:"active_mean_ua"`
	RestChargeUC    float64    `json:"rest_charge_uc"`
	RestDurationS   float64    `json:"rest_duration_s"`
	RestMeanUA      *float64   `json:"rest_mean_ua"`
	// These two totals partition ActiveChargeUC.
	CompleteChargeUC   float64 `json:"complete_charge_uc"`
	IncompleteChargeUC float64 `json:"incomplete_charge_uc"`
}

// Kahan summation keeps long captures from drifting across the budget.
type compensatedSum struct {
	sum, correction float64
}

func (s *compensatedSum) add(value float64) {
	increment := value - s.correction
	next := s.sum + increment
	s.correction = (next - s.sum) - increment
	s.sum = next
}

// Keep a single open run, regardless of the number of operations.
type markerAccumulator struct {
	sink                         OperationSink
	high                         bool
	start                        float64
	runCharge, runTime           compensatedSum
	activeCharge, activeTime     compensatedSum
	restCharge, restTime         compensatedSum
	completeCharge, completeTime compensatedSum
	incompleteCharge             compensatedSum
	complete, incomplete         int
	minUS, maxUS                 *big.Rat
	startText                    string
	unchecked                    int
	shortestUS, longestUS        *big.Rat
	tooShort, tooLong            int
	maximum                      Operation
}

func newMarkerAccumulator(opts Options) markerAccumulator {
	// Compare against the same decimal bounds printed in reports. Keep a
	// fixed 1 fs allowance for formatting, independent of the capture clock.
	bound := func(us float64, direction int64) *big.Rat {
		if us == 0 {
			return nil
		}
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(us, 'g', -1, 64))
		return r.Add(r, big.NewRat(direction, 1e9))
	}
	return markerAccumulator{minUS: bound(opts.MinOperationUS, -1), maxUS: bound(opts.MaxOperationUS, 1)}
}

func boundedDecimal(s string) (*big.Rat, bool) {
	// Bound the work even for a small decimal with a huge negative exponent.
	if len(s) > 128 {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(s[i+1:])
		if err != nil || exp < -512 || exp > 512 {
			return nil, false
		}
	}
	return new(big.Rat).SetString(s)
}

func (m *markerAccumulator) checkDuration(end timestamp) {
	start, okStart := boundedDecimal(m.startText)
	stop, okStop := boundedDecimal(string(end.text))
	if !okStart || !okStop {
		m.unchecked++
		return
	}
	// All supported units have an integer number of ticks per second.
	usPerTick := big.NewRat(1e6, int64(math.Round(1/end.scale)))
	us := stop.Sub(stop, start)
	us.Mul(us, usPerTick)
	if m.minUS != nil && us.Cmp(m.minUS) < 0 {
		m.tooShort++
		if m.shortestUS == nil || us.Cmp(m.shortestUS) < 0 {
			m.shortestUS = us
		}
	}
	if m.maxUS != nil && us.Cmp(m.maxUS) > 0 {
		m.tooLong++
		if m.longestUS == nil || us.Cmp(m.longestUS) > 0 {
			m.longestUS = us
		}
	}
}

func (m *markerAccumulator) observe(t, dt, current float64, high bool, raw timestamp) error {
	// The previous current and bit apply until this edge. The first
	// observation is at elapsed time zero and has no preceding interval.
	if m.high {
		m.activeTime.add(dt)
		m.activeCharge.add(dt * current)
		m.runCharge.add(dt * current)
		m.runTime.add(dt)
	} else {
		m.restTime.add(dt)
		m.restCharge.add(dt * current)
	}
	if high == m.high {
		return nil
	}
	m.high = high
	if high {
		m.start = t
		if m.minUS != nil || m.maxUS != nil {
			// Only the rising edge must outlive the scan buffer.
			m.startText = string(raw.text)
		}
		m.runCharge = compensatedSum{}
		m.runTime = compensatedSum{}
		return nil
	}
	return m.closeRun(t, raw, false)
}

func (m *markerAccumulator) closeRun(t float64, raw timestamp, clippedEnd bool) error {
	complete := m.start != 0 && !clippedEnd
	if !complete {
		m.incomplete++
		// Keep small clipped runs even when the active total is much larger.
		m.incompleteCharge.add(m.runCharge.sum)
	} else {
		if m.complete == 0 || m.runCharge.sum > m.maximum.ChargeUC {
			m.maximum = Operation{StartS: m.start, EndS: t, ChargeUC: m.runCharge.sum}
		}
		if m.minUS != nil || m.maxUS != nil {
			m.checkDuration(raw)
		}
		m.complete++
		m.completeCharge.add(m.runCharge.sum)
		m.completeTime.add(m.runTime.sum)
	}
	if m.sink != nil {
		return m.sink(OperationEvent{
			Operation:    Operation{StartS: m.start, EndS: t, ChargeUC: m.runCharge.sum},
			Index:        m.complete + m.incomplete,
			DurationS:    m.runTime.sum,
			Complete:     complete,
			ClippedStart: m.start == 0,
			ClippedEnd:   clippedEnd,
		})
	}
	return nil
}

func ratio(sum, weight float64) *float64 {
	if weight == 0 {
		return nil
	}
	value := sum / weight
	return &value
}

func (m *markerAccumulator) stats() MarkerStats {
	var maximum *Operation
	if m.complete > 0 {
		// Keep only the maximum in the report, never the sink or its captures.
		op := m.maximum
		maximum = &op
	}
	return MarkerStats{
		MaxOperation:    maximum,
		CompleteCount:   m.complete,
		IncompleteCount: m.incomplete,
		TooShortCount:   m.tooShort,
		TooLongCount:    m.tooLong,
		MeanChargeUC:    ratio(m.completeCharge.sum, float64(m.complete)),
		MeanDurationS:   ratio(m.completeTime.sum, float64(m.complete)),
		ActiveChargeUC:  m.activeCharge.sum,
		ActiveDurationS: m.activeTime.sum,
		ActiveMeanUA:    ratio(m.activeCharge.sum, m.activeTime.sum),
		RestChargeUC:    m.restCharge.sum,
		RestDurationS:   m.restTime.sum,
		RestMeanUA:      ratio(m.restCharge.sum, m.restTime.sum),

		CompleteChargeUC:   m.completeCharge.sum,
		IncompleteChargeUC: m.incompleteCharge.sum,
	}
}
