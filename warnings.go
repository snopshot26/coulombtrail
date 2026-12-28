package coulombtrail

import (
	"fmt"
	"math"
)

// Keep the legacy message and its evidence together until Compare assigns a side.
type warning struct {
	text   string
	detail WarningDetail
}

func (a *analysis) warn(text string, detail WarningDetail) {
	a.warnings = append(a.warnings, warning{text, detail})
}

func (a *analysis) checkMarker(ops markerAccumulator, opts Options) {
	m := a.marker
	if m.IncompleteCount > 0 {
		a.warn("Marker high at a capture boundary. Incomplete operations are excluded from per-operation means.", WarningDetail{
			Code: "marker_incomplete", Metric: "incomplete runs", Unit: "operations",
			Measured: float64(m.IncompleteCount), Rule: "=", Expected: 0,
			Action: "Start and stop recording while the marker is low.",
		})
	}
	if m.CompleteCount == 0 {
		a.warn("No complete marker operations. Record a low to high to low transition.", WarningDetail{
			Code: "marker_no_complete", Metric: "complete runs", Unit: "operations",
			Measured: 0, Rule: ">=", Expected: 1,
			Action: "Check the marker channel and capture both edges of a full operation.",
		})
	}
	if opts.ExpectOperations > 0 && m.CompleteCount != opts.ExpectOperations {
		a.warn(fmt.Sprintf("Expected %d complete marker operations, observed %d.", opts.ExpectOperations, m.CompleteCount), WarningDetail{
			Code: "marker_count", Metric: "complete runs", Unit: "operations",
			Measured: float64(m.CompleteCount), Rule: "=", Expected: float64(opts.ExpectOperations),
			Action: "Compare marker edges with the workload log and check for skipped or repeated work.",
		})
	}
	if ops.unchecked > 0 {
		a.warn("Could not check all marker durations. Re-export edge timestamps with shorter decimals or smaller exponents.", WarningDetail{
			Code: "marker_duration_unchecked", Metric: "unchecked durations", Unit: "operations",
			Measured: float64(ops.unchecked), Rule: "=", Expected: 0,
			Action: "Use timestamps up to 128 characters with exponents from -512 to 512.",
		})
	}
	if m.TooShortCount > 0 {
		us, _ := ops.shortestUS.Float64()
		a.warn(fmt.Sprintf("Complete marker operations shorter than %g µs: %d.", opts.MinOperationUS, m.TooShortCount), WarningDetail{
			Code: "marker_too_short", Metric: "shortest complete run", Unit: "µs",
			Measured: us, Rule: ">=", Expected: opts.MinOperationUS,
			Action: "Check for marker glitches or early completion against the expected workload.",
		})
	}
	if m.TooLongCount > 0 {
		us, _ := ops.longestUS.Float64()
		a.warn(fmt.Sprintf("Complete marker operations longer than %g µs: %d.", opts.MaxOperationUS, m.TooLongCount), WarningDetail{
			Code: "marker_too_long", Metric: "longest complete run", Unit: "µs",
			Measured: us, Rule: "<=", Expected: opts.MaxOperationUS,
			Action: "Check for missing falling edges, merged operations or stalled work.",
		})
	}
}

const minRegularPercent = 80

// Preserve one warning per condition, using the worst affected group on this side.
func (a *analysis) checkGroups() {
	const minEvents = 3
	const minSamplesPerPulse = 1.9
	fewest, spacing, width := minEvents, 100., math.Inf(1)
	for _, g := range a.trains {
		fewest = min(fewest, g.count)
		if g.count >= minEvents {
			spacing = min(spacing, g.estimatePeriod())
		}
		width = min(width, g.width*1e6)
	}
	if fewest < minEvents {
		a.warn("A pulse group has fewer than three events. Its period is unknown.", WarningDetail{
			Code: "sparse_group", Metric: "smallest group", Unit: "pulses",
			Measured: float64(fewest), Rule: ">=", Expected: minEvents,
			Action: "Capture more repetitions before estimating a period.",
		})
	}
	if spacing < minRegularPercent {
		a.warn("Irregular pulse spacing. Similar widths may combine several sources.", WarningDetail{
			Code: "irregular_spacing", Metric: "lowest share of spacings within 10% of the median", Unit: "%",
			Measured: spacing, Rule: ">=", Expected: minRegularPercent,
			Action: "Check for mixed sources with amplitude grouping or a digital marker.",
		})
	}
	if width < minSamplesPerPulse*a.IntervalUS {
		a.warn("A group averages fewer than two samples per pulse. Increase the sample rate.", WarningDetail{
			Code: "narrow_pulse", Metric: "smallest group mean width", Unit: "samples/pulse",
			Measured: width / a.IntervalUS, Rule: ">=", Expected: minSamplesPerPulse,
			Action: "Recapture at a higher sample rate to resolve short pulses.",
		})
	}
}
