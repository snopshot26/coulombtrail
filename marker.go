package coulombtrail

// MarkerComparison compares gross charge per complete active-high operation.
// The delta is unavailable if either side has no complete operation.
type MarkerComparison struct {
	Column            string      `json:"column"`
	BudgetUC          *float64    `json:"budget_uc"`
	Before            MarkerStats `json:"before"`
	After             MarkerStats `json:"after"`
	DeltaMeanChargeUC *float64    `json:"delta_mean_charge_uc"`
}

// Operation records gross charge over [StartS, EndS) in elapsed seconds.
type Operation struct {
	StartS   float64 `json:"start_s"`
	EndS     float64 `json:"end_s"`
	ChargeUC float64 `json:"charge_uc"`
}

// MarkerStats partitions the entire recording by digital level. Only runs
// with both observed edges enter the means and the maximum. Exact ties keep the first run.
type MarkerStats struct {
	CompleteCount   int        `json:"complete_count"`
	IncompleteCount int        `json:"incomplete_count"`
	MeanChargeUC    *float64   `json:"mean_charge_uc"`
	MeanDurationS   *float64   `json:"mean_duration_s"`
	MaxOperation    *Operation `json:"max_operation"`
	ActiveChargeUC  float64    `json:"active_charge_uc"`
	ActiveDurationS float64    `json:"active_duration_s"`
	ActiveMeanUA    *float64   `json:"active_mean_ua"`
	RestChargeUC    float64    `json:"rest_charge_uc"`
	RestDurationS   float64    `json:"rest_duration_s"`
	RestMeanUA      *float64   `json:"rest_mean_ua"`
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
	high                         bool
	start                        float64
	runCharge, runTime           compensatedSum
	activeCharge, activeTime     compensatedSum
	restCharge, restTime         compensatedSum
	completeCharge, completeTime compensatedSum
	complete, incomplete         int
	maximum                      Operation
}

func (m *markerAccumulator) observe(t, dt, current float64, high bool) {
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
		return
	}
	if high {
		m.start = t
		m.runCharge = compensatedSum{}
		m.runTime = compensatedSum{}
	} else if m.start == 0 {
		m.incomplete++
	} else {
		if m.complete == 0 || m.runCharge.sum > m.maximum.ChargeUC {
			m.maximum = Operation{StartS: m.start, EndS: t, ChargeUC: m.runCharge.sum}
		}
		m.complete++
		m.completeCharge.add(m.runCharge.sum)
		m.completeTime.add(m.runTime.sum)
	}
	m.high = high
}

func ratio(sum, weight float64) *float64 {
	if weight == 0 {
		return nil
	}
	value := sum / weight
	return &value
}

func (m markerAccumulator) finish() MarkerStats {
	if m.high {
		m.incomplete++
	}
	var maximum *Operation
	if m.complete > 0 {
		maximum = &m.maximum
	}
	return MarkerStats{
		MaxOperation:    maximum,
		CompleteCount:   m.complete,
		IncompleteCount: m.incomplete,
		MeanChargeUC:    ratio(m.completeCharge.sum, float64(m.complete)),
		MeanDurationS:   ratio(m.completeTime.sum, float64(m.complete)),
		ActiveChargeUC:  m.activeCharge.sum,
		ActiveDurationS: m.activeTime.sum,
		ActiveMeanUA:    ratio(m.activeCharge.sum, m.activeTime.sum),
		RestChargeUC:    m.restCharge.sum,
		RestDurationS:   m.restTime.sum,
		RestMeanUA:      ratio(m.restCharge.sum, m.restTime.sum),
	}
}
