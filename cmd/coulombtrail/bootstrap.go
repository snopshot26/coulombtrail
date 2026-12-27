package main

import (
	"fmt"
	"io"
	"math"
	"math/rand"
	"sort"
)

const (
	maxPairDraws  = 10_000_000
	bootstrapSeed = 1
)

type bootstrapReport struct {
	Method            string        `json:"method"`
	Confidence        float64       `json:"confidence"`
	Resamples         int           `json:"resamples"`
	Seed              int64         `json:"seed"`
	UnavailableReason string        `json:"unavailable_reason,omitempty"`
	DeltaUA           *meanInterval `json:"delta_ua,omitempty"`
	DeltaMeanChargeUC *meanInterval `json:"delta_mean_charge_uc,omitempty"`
}

type meanInterval struct {
	Mean       float64 `json:"mean"`
	Lower      float64 `json:"lower"`
	Upper      float64 `json:"upper"`
	Degenerate bool    `json:"degenerate"`
}

func (r *batchReport) pairedBootstrap(currents, charges []float64, resamples int) *bootstrapReport {
	b := &bootstrapReport{Method: "paired_percentile", Confidence: .95, Resamples: resamples, Seed: bootstrapSeed}
	if r.Status == "review" || (r.Marker != nil && len(charges) != len(currents)) {
		b.UnavailableReason = "one or more pairs require review or lack complete measurements"
		return b
	}
	b.DeltaUA = bootstrapMean(currents, resamples)
	if r.Marker != nil {
		b.DeltaMeanChargeUC = bootstrapMean(charges, resamples)
	}
	return b
}

// Compensate for cancellation between positive and negative changes.
type deltaSum struct {
	sum, correction float64
}

func (s *deltaSum) add(x float64) {
	next := s.sum + x
	if math.Abs(s.sum) >= math.Abs(x) {
		s.correction += (s.sum - next) + x
	} else {
		s.correction += (x - next) + s.sum
	}
	s.sum = next
}

func (s deltaSum) mean(n int) float64 {
	return (s.sum + s.correction) / float64(n)
}

func bootstrapMean(deltas []float64, resamples int) *meanInterval {
	n := len(deltas)
	var observed deltaSum
	for _, d := range deltas {
		observed.add(d)
	}

	// Reset for each metric so both use the same sequence of manifest rows.
	rng := rand.New(rand.NewSource(bootstrapSeed))
	means := make([]float64, resamples)
	for i := range means {
		var draw deltaSum
		for range deltas {
			draw.add(deltas[rng.Intn(n)])
		}
		means[i] = draw.mean(n)
	}
	sort.Float64s(means)
	lower, upper := quantile40(means, 1), quantile40(means, 39)
	return &meanInterval{Mean: observed.mean(n), Lower: lower, Upper: upper, Degenerate: lower == upper}
}

// Linearly interpolate the sorted means at zero-based rank (N-1)*k/40.
// The central 95% uses k=1 and k=39.
func quantile40(sorted []float64, k int) float64 {
	rank := (len(sorted) - 1) * k
	i := rank / 40
	return sorted[i] + float64(rank%40)/40*(sorted[i+1]-sorted[i])
}

func (b *bootstrapReport) writeText(w io.Writer) {
	if b.UnavailableReason != "" {
		fmt.Fprintf(w, "Paired bootstrap unavailable: %s\n", b.UnavailableReason)
		return
	}
	fmt.Fprintf(w, "Descriptive 95%% paired bootstrap intervals (%d resamples, seed %d)\n", b.Resamples, b.Seed)
	show := func(label, unit string, d *meanInterval) {
		note := ""
		format := "%+.6g"
		if d.Degenerate {
			note = " (degenerate)"
		} else if fmt.Sprintf(format, d.Lower) == fmt.Sprintf(format, d.Upper) {
			// Don't round a narrow interval down to a single value.
			format = "%+g"
		}
		fmt.Fprintf(w, "  %s mean change %s [%s, %s] %s%s\n", label, fmt.Sprintf(format, d.Mean),
			fmt.Sprintf(format, d.Lower), fmt.Sprintf(format, d.Upper), unit, note)
	}
	show("Current", "µA", b.DeltaUA)
	if b.DeltaMeanChargeUC != nil {
		show("Charge", "µC per operation", b.DeltaMeanChargeUC)
	}
}
