package coulombtrail

// MarkerComparison compares gross charge per complete active-high operation.
// The delta is unavailable if either side has no complete operation.
type MarkerComparison struct {
	Column            string      `json:"column"`
	Before            MarkerStats `json:"before"`
	After             MarkerStats `json:"after"`
	DeltaMeanChargeUC *float64    `json:"delta_mean_charge_uc"`
}

// MarkerStats partitions the entire recording by digital level. Only runs
// with both observed edges enter MeanChargeUC and MeanDurationS.
type MarkerStats struct {
	CompleteCount   int      `json:"complete_count"`
	IncompleteCount int      `json:"incomplete_count"`
	MeanChargeUC    *float64 `json:"mean_charge_uc"`
	MeanDurationS   *float64 `json:"mean_duration_s"`
	ActiveChargeUC  float64  `json:"active_charge_uc"`
	ActiveDurationS float64  `json:"active_duration_s"`
	ActiveMeanUA    *float64 `json:"active_mean_ua"`
	RestChargeUC    float64  `json:"rest_charge_uc"`
	RestDurationS   float64  `json:"rest_duration_s"`
	RestMeanUA      *float64 `json:"rest_mean_ua"`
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
	runCharge                    compensatedSum
	activeCharge, activeTime     compensatedSum
	restCharge, restTime         compensatedSum
	completeCharge, completeTime compensatedSum
	complete, incomplete         int
}

func (m *markerAccumulator) observe(t float64, high bool, previous [2]float64) {
	// The previous current and bit apply until this edge. The first
	// observation is at elapsed time zero and has no preceding interval.
	dt := t - previous[0]
	if m.high {
		m.activeTime.add(dt)
		m.activeCharge.add(dt * previous[1])
		m.runCharge.add(dt * previous[1])
	} else {
		m.restTime.add(dt)
		m.restCharge.add(dt * previous[1])
	}
	if high == m.high {
		return
	}
	if high {
		m.start = t
		m.runCharge = compensatedSum{}
	} else if m.start == 0 {
		m.incomplete++
	} else {
		m.complete++
		m.completeCharge.add(m.runCharge.sum)
		m.completeTime.add(t - m.start)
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
	return MarkerStats{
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
