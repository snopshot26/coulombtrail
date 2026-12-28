// Package coulombtrail compares two sampled firmware current traces.
// All timestamps in reports are relative to the start of each recording.
package coulombtrail

// Options controls event detection and optional limits on mean increases.
// A nil threshold selects a separate robust threshold per trace.
type Options struct {
	BudgetUA *float64
	// BudgetUC limits the mean charge increase per operation and requires Marker.
	BudgetUC    *float64
	ThresholdUA *float64
	// Marker names an optional active-high 0/1 column shared by both traces.
	Marker string
	// Optional acquisition checks per trace require Marker. Zero disables a
	// check. Duration bounds in microseconds include both endpoints.
	ExpectOperations int
	MinOperationUS   float64
	MaxOperationUS   float64
	// GroupByAmplitude also considers mean excess current when grouping pulses.
	GroupByAmplitude bool
	// Keysight confirms seconds and amperes for 14585A Channel 2 waveforms.
	Keysight bool
	// Conditions requests a setup and workload check for this specific pair.
	Conditions *Conditions
}

// Report is the versioned, self-contained representation shared by JSON and HTML.
type Report struct {
	Schema           int               `json:"schema"`
	Status           string            `json:"status"`
	BudgetUA         *float64          `json:"budget_ua"`
	DeltaUA          float64           `json:"delta_ua"`
	ExtraUCPerHour   float64           `json:"extra_uc_per_hour"`
	Warnings         []string          `json:"warnings"`
	Before           Trace             `json:"before"`
	After            Trace             `json:"after"`
	Groups           []Group           `json:"groups"`
	Marker           *MarkerComparison `json:"marker,omitempty"`
	Keysight         bool              `json:"keysight,omitempty"`
	GroupByAmplitude bool              `json:"group_by_amplitude,omitempty"`
	// WarningDetails follows Warnings in order. Older reports omit it.
	WarningDetails []WarningDetail   `json:"warning_details,omitempty"`
	Conditions     *ConditionSummary `json:"conditions,omitempty"`
	// OperationPreview is a bounded subset of the marker journal, in order.
	// Absent when no high runs were observed or in earlier schema 1 reports.
	OperationPreview []OperationEvent `json:"operation_preview,omitempty"`
}

// WarningDetail explains one review condition. Rule describes the acceptable
// relation between Measured and Expected. Pair differences also give both raw
// measurements in PairUnit. Categorical conditions have a Field and no Rule
// or numeric evidence. Use Code and Scope for automation, Status for gates.
type WarningDetail struct {
	Code     string  `json:"code"`
	Scope    string  `json:"scope"`
	Metric   string  `json:"metric"`
	Measured float64 `json:"measured"`
	Rule     string  `json:"rule"`
	Expected float64 `json:"expected"`
	Unit     string  `json:"unit"`
	Before   float64 `json:"before,omitempty"`
	After    float64 `json:"after,omitempty"`
	PairUnit string  `json:"pair_unit,omitempty"`
	Action   string  `json:"action"`
	Field    string  `json:"field,omitempty"`
}

// Trace summarizes the original intervals. Overview rows contain elapsed
// seconds, minimum, maximum and time-weighted mean current in microamps.
type Trace struct {
	Name         string       `json:"name"`
	Samples      int          `json:"samples"`
	DurationS    float64      `json:"duration_s"`
	IntervalUS   float64      `json:"interval_us"`
	MeanUA       float64      `json:"mean_ua"`
	BackgroundUA float64      `json:"background_ua"`
	FloorUA      float64      `json:"floor_ua"`
	ThresholdUA  float64      `json:"threshold_ua"`
	PeakUA       float64      `json:"peak_ua"`
	Overview     [][4]float64 `json:"overview"`
}

// Group compares compatible pulse trains. PeriodMS is nil for sparse or
// irregular groups. Contribution is excess pulse charge / trace duration.
type Group struct {
	ID           string   `json:"id"`
	DurationUS   float64  `json:"duration_us"`
	PeriodMS     *float64 `json:"period_ms"`
	BeforeCount  int      `json:"before_count"`
	AfterCount   int      `json:"after_count"`
	BeforeUA     float64  `json:"before_ua"`
	AfterUA      float64  `json:"after_ua"`
	DeltaUA      float64  `json:"delta_ua"`
	BeforeWindow *Window  `json:"before_window"`
	AfterWindow  *Window  `json:"after_window"`
	// Mean excess current per pulse, only for present sides in amplitude mode.
	BeforeAmplitudeUA *float64 `json:"before_amplitude_ua,omitempty"`
	AfterAmplitudeUA  *float64 `json:"after_amplitude_ua,omitempty"`
}

// Window contains raw [elapsed seconds, microamps] samples around one
// event, its exclusive end time, and the charge above the estimated floor.
type Window struct {
	StartS    float64      `json:"start_s"`
	EndS      float64      `json:"end_s"`
	ChargeUC  float64      `json:"charge_uc"`
	Samples   [][2]float64 `json:"samples"`
	Truncated bool         `json:"truncated"`
}
