package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	trail "github.com/snopshot26/coulombtrail"
)

type deltaStats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	Max    float64 `json:"max"`
}

// The input is scratch space, so sorting never changes manifest order.
func summarize(deltas []float64) deltaStats {
	sort.Float64s(deltas)
	n := len(deltas)
	return deltaStats{deltas[0], (deltas[(n-1)/2] + deltas[n/2]) / 2, deltas[n-1]}
}

type batchReport struct {
	Keysight         bool             `json:"keysight,omitempty"`
	GroupByAmplitude bool             `json:"group_by_amplitude,omitempty"`
	Schema           int              `json:"schema"`
	Status           string           `json:"status"`
	PairCount        int              `json:"pair_count"`
	BudgetUA         *float64         `json:"budget_ua"`
	ThresholdUA      *float64         `json:"threshold_ua"`
	DeltaUA          deltaStats       `json:"delta_ua"`
	Marker           *batchMarker     `json:"marker,omitempty"`
	Bootstrap        *bootstrapReport `json:"bootstrap,omitempty"`
	Pairs            []pairResult     `json:"pairs"`
}

type batchMarker struct {
	Column            string      `json:"column"`
	BudgetUC          *float64    `json:"budget_uc"`
	ExpectOperations  int         `json:"expect_operations,omitempty"`
	MinOperationUS    float64     `json:"min_operation_us,omitempty"`
	MaxOperationUS    float64     `json:"max_operation_us,omitempty"`
	DeltaMeanChargeUC *deltaStats `json:"delta_mean_charge_uc"`
}

type pairResult struct {
	Before         string                `json:"before"`
	After          string                `json:"after"`
	Status         string                `json:"status"`
	Warnings       []string              `json:"warnings"`
	WarningDetails []trail.WarningDetail `json:"warning_details,omitempty"`
	BeforeMeanUA   float64               `json:"before_mean_ua"`
	AfterMeanUA    float64               `json:"after_mean_ua"`
	DeltaUA        float64               `json:"delta_ua"`
	Marker         *pairMarker           `json:"marker,omitempty"`
}

type pairMarker struct {
	BeforeComplete      int      `json:"before_complete"`
	AfterComplete       int      `json:"after_complete"`
	BeforeTooShortCount int      `json:"before_too_short_count,omitempty"`
	AfterTooShortCount  int      `json:"after_too_short_count,omitempty"`
	BeforeTooLongCount  int      `json:"before_too_long_count,omitempty"`
	AfterTooLongCount   int      `json:"after_too_long_count,omitempty"`
	BeforeMeanChargeUC  *float64 `json:"before_mean_charge_uc"`
	AfterMeanChargeUC   *float64 `json:"after_mean_charge_uc"`
	DeltaMeanChargeUC   *float64 `json:"delta_mean_charge_uc"`
}

func readBatch(manifest string, opts trail.Options, output string, resamples int) (*batchReport, error) {
	// Track filesystem identities, including aliases across different rows.
	type file struct {
		path string
		info os.FileInfo
	}
	var seen []file
	if output != "" && output != "-" {
		info, missing, err := reportTarget(output)
		if err != nil {
			return nil, err
		}
		if missing == "" {
			seen = append(seen, file{output, info})
		}
	}
	register := func(path string) error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		for _, other := range seen {
			if os.SameFile(info, other.info) {
				return fmt.Errorf("%q conflicts with %q", path, other.path)
			}
		}
		seen = append(seen, file{path, info})
		return nil
	}
	if err := register(manifest); err != nil {
		return nil, err
	}
	f, err := os.Open(manifest)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.FieldsPerRecord = 2
	header, err := reader.Read()
	if err != nil || header[0] != "before" || header[1] != "after" {
		return nil, errors.New("expected manifest header before,after")
	}

	report := &batchReport{Schema: 1, Status: "compared", BudgetUA: opts.BudgetUA, ThresholdUA: opts.ThresholdUA}
	report.GroupByAmplitude = opts.GroupByAmplitude
	report.Keysight = opts.Keysight
	dir, _ := filepath.Split(manifest)
	var currents, charges []float64
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("manifest: %w", err)
		}
		if resamples > 0 && len(report.Pairs) >= maxPairDraws/resamples {
			return nil, fmt.Errorf("-bootstrap requires pair count × resamples <= %d", maxPairDraws)
		}
		line, _ := reader.FieldPos(0)
		var paths [2]string
		for i, name := range row {
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("manifest line %d: empty capture path", line)
			}
			paths[i] = name
			if !filepath.IsAbs(name) {
				// Preserve symlink/.. resolution, as for report paths.
				paths[i] = dir + name
			}
			if err := register(paths[i]); err != nil {
				return nil, fmt.Errorf("manifest line %d: %w", line, err)
			}
		}
		r, err := trail.Compare(paths[0], paths[1], opts)
		if err != nil {
			return nil, fmt.Errorf("manifest line %d (%q, %q): %w", line, row[0], row[1], err)
		}
		p := pairResult{
			Before: row[0], After: row[1], Status: r.Status, Warnings: r.Warnings, WarningDetails: r.WarningDetails,
			BeforeMeanUA: r.Before.MeanUA, AfterMeanUA: r.After.MeanUA, DeltaUA: r.DeltaUA,
		}
		currents = append(currents, p.DeltaUA)
		if m := r.Marker; m != nil {
			if report.Marker == nil {
				report.Marker = &batchMarker{
					Column: m.Column, BudgetUC: m.BudgetUC, ExpectOperations: m.ExpectOperations,
					MinOperationUS: m.MinOperationUS, MaxOperationUS: m.MaxOperationUS,
				}
			}
			p.Marker = &pairMarker{
				BeforeComplete: m.Before.CompleteCount, AfterComplete: m.After.CompleteCount,
				BeforeTooShortCount: m.Before.TooShortCount, AfterTooShortCount: m.After.TooShortCount,
				BeforeTooLongCount: m.Before.TooLongCount, AfterTooLongCount: m.After.TooLongCount,
				BeforeMeanChargeUC: m.Before.MeanChargeUC, AfterMeanChargeUC: m.After.MeanChargeUC,
				DeltaMeanChargeUC: m.DeltaMeanChargeUC,
			}
			if m.DeltaMeanChargeUC != nil {
				charges = append(charges, *m.DeltaMeanChargeUC)
			}
		}
		// All pairs share the same budgets. Never gate on an aggregate.
		if report.Status == "compared" || report.Status == "pass" || p.Status == "review" {
			report.Status = p.Status
		}
		report.Pairs = append(report.Pairs, p)
	}
	report.PairCount = len(report.Pairs)
	if resamples > 0 {
		if report.PairCount < 10 {
			return nil, errors.New("-bootstrap needs at least 10 distinct capture pairs")
		}
		// Both metrics must still be in manifest order, before summarize sorts them.
		report.Bootstrap = report.pairedBootstrap(currents, charges, resamples)
	}
	if report.PairCount < 2 {
		return nil, errors.New("batch needs at least two distinct capture pairs")
	}
	report.DeltaUA = summarize(currents)
	if len(charges) == report.PairCount {
		stats := summarize(charges)
		report.Marker.DeltaMeanChargeUC = &stats
	}
	return report, nil
}

func batch(manifest string, opts trail.Options, output string, resamples int, out io.Writer) (int, error) {
	report, err := readBatch(manifest, opts, output, resamples)
	if err != nil {
		return 2, err
	}
	encode := func(w io.Writer) error { return json.NewEncoder(w).Encode(report) }
	if output == "-" {
		if err := encode(out); err != nil {
			return 2, err
		}
	} else {
		if output != "" {
			if err := save(output, encode); err != nil {
				return 2, err
			}
		}
		if err := report.writeText(out); err != nil {
			return 2, err
		}
	}
	return verdict(report.Status)
}

func (r *batchReport) writeText(out io.Writer) error {
	w := bufio.NewWriter(out)
	fmt.Fprintf(w, "%s  %d pairs  (after − before)\n", r.Status, r.PairCount)
	if r.Keysight {
		fmt.Fprintln(w, keysightUnits)
	}
	if r.GroupByAmplitude {
		fmt.Fprintln(w, "Pulse grouping uses width and mean excess amplitude.")
	}
	show := func(label, unit string, d *deltaStats) {
		if d == nil {
			fmt.Fprintf(w, "%s  n/a\n", label)
			return
		}
		fmt.Fprintf(w, "%s  min %+.6g, median %+.6g, max %+.6g %s\n", label, displayDelta(d.Min), displayDelta(d.Median), displayDelta(d.Max), unit)
	}
	show("Mean current change", "µA", &r.DeltaUA)
	if r.Marker != nil {
		show(fmt.Sprintf("Marker %q mean charge change", r.Marker.Column), "µC per operation", r.Marker.DeltaMeanChargeUC)
		printMarkerChecks(w, r.Marker.ExpectOperations, r.Marker.MinOperationUS, r.Marker.MaxOperationUS)
	}
	if r.Bootstrap != nil {
		r.Bootstrap.writeText(w)
	}
	for i, p := range r.Pairs {
		fmt.Fprintf(w, "%d  %s  %q → %q  %.6g → %.6g µA (%+.6g µA)\n", i+1, p.Status, p.Before, p.After, p.BeforeMeanUA, p.AfterMeanUA, displayDelta(p.DeltaUA))
		if r.BudgetUA != nil {
			printLimit(w, "  Mean current", "µA", &p.DeltaUA, *r.BudgetUA)
		}
		if m := p.Marker; m != nil {
			fmt.Fprintf(w, "  %d → %d complete operations\n", m.BeforeComplete, m.AfterComplete)
			if r.Marker.BudgetUC != nil {
				printLimit(w, "  Mean charge", "µC per operation", m.DeltaMeanChargeUC, *r.Marker.BudgetUC)
			} else if m.DeltaMeanChargeUC != nil {
				fmt.Fprintf(w, "  Mean charge change %+.6g µC per operation\n", displayDelta(*m.DeltaMeanChargeUC))
			} else {
				fmt.Fprintln(w, "  Mean charge change n/a")
			}
		}
		printWarnings(w, "  ", p.Warnings, p.WarningDetails)
	}
	return w.Flush()
}
