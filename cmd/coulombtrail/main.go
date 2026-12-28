// Command coulombtrail compares current captures or generates a synthetic pair.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	trail "github.com/snopshot26/coulombtrail"
)

const keysightUnits = "Keysight 14585A Channel 2 input in seconds and amperes."

const usage = `Usage:
  coulombtrail demo [-out demo]
  coulombtrail compare [-conditions file] [-budget-ua N] [-threshold-ua N] [-group-by-amplitude] [-keysight] [-marker D0 [-budget-uc N] [-operations file.csv]] [-json path|-] [-html path] before.csv after.csv
  coulombtrail batch [-budget-ua N] [-threshold-ua N] [-group-by-amplitude] [-keysight] [-marker D0 [-budget-uc N]] [-bootstrap N] [-json path|-] pairs.csv

Specify each compare or batch flag only once.
Batch expects a before,after header and at least two distinct pairs.
Paths are relative to the manifest. Every pair must meet the limits.
With 10+ independent pairs, -bootstrap adds descriptive 95% intervals
for mean changes (1000–100000 resamples, at most 10000000 pair draws).

Use -conditions with compare to verify a local setup file for this pair.
Use -keysight to confirm 14585A Channel 2 inputs in seconds and amperes (no marker).
Use -group-by-amplitude to distinguish similar widths by mean excess current.
Use -marker with the name of an active-high 0/1 column in both captures.
Use -operations with compare and -marker to stream all high runs to a new CSV.
Optional checks with -marker for compare and batch request review on mismatch.
-expect-operations N requires exactly N complete operations per capture.
-min-operation-us N and -max-operation-us N set inclusive duration bounds
in microseconds for each complete operation. All three values must be positive.
-budget-ua limits the increase in whole-trace mean current (µA).
-budget-uc limits the increase in mean charge per complete operation (µC).
Either limit can fail. Quality warnings override both limits.
Exit codes: 0 success, 1 over budget, 2 input/output error, 3 review required.`

func main() {
	code, err := run(os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coulombtrail:", err)
		code = 2
	}
	os.Exit(code)
}

func run(args []string, out io.Writer) (int, error) {
	if len(args) == 0 {
		return 2, errors.New(usage)
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, usage)
		return 0, err
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "demo":
		dir := flags.String("out", "demo", "directory")
		if err := flags.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprintln(out, usage)
				return 0, nil
			}
			return 2, err
		}
		if flags.NArg() != 0 {
			return 2, errors.New(usage)
		}
		if err := os.MkdirAll(*dir, 0755); err != nil {
			return 2, err
		}
		for i, name := range []string{"before.csv", "after.csv"} {
			path := filepath.Join(*dir, name)
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if err != nil {
				return 2, err
			}
			err = trail.WriteDemo(f, i == 1)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				os.Remove(path)
				return 2, errors.Join(err, closeErr)
			}
			fmt.Fprintln(out, path)
		}
		return 0, nil
	case "compare", "batch":
		return compare(flags, args[1:], out)
	default:
		return 2, errors.New(usage)
	}
}

// Preserve symlink/.. components for the OS. Cleaning the path first can
// select a different directory for conflict checks or temporary files.
func splitReportPath(path string) (dir, name string) {
	dir, name = filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	return dir, name
}

// A new report's identity is its parent directory and missing filename.
func reportTarget(path string) (os.FileInfo, string, error) {
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("output %q is not a regular file", path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return info, "", err
	}
	// A dangling symlink could point at another, still missing report.
	if _, err := os.Lstat(path); err == nil {
		return nil, "", fmt.Errorf("output %q has an unresolved target", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	dir, name := splitReportPath(path)
	info, err = os.Stat(dir)
	return info, name, err
}

func checkPaths(paths []string, inputs int) error {
	type entry struct {
		info os.FileInfo
		name string
	}
	var seen []entry
	for i, path := range paths {
		var info os.FileInfo
		var name string
		var err error
		if i < inputs {
			info, err = os.Stat(path)
		} else {
			info, name, err = reportTarget(path)
		}
		if err != nil {
			return err
		}
		if i >= inputs {
			for j, other := range seen {
				if name == other.name && os.SameFile(info, other.info) {
					return fmt.Errorf("output %q conflicts with %q", path, paths[j])
				}
			}
		}
		seen = append(seen, entry{info, name})
	}
	return nil
}

// Stage reports alongside their destinations. A short write leaves the
// previous report intact.
func save(path string, write func(io.Writer) error) error {
	dir, _ := splitReportPath(path)
	f, err := os.CreateTemp(dir, ".coulombtrail-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}

// Check parsed values so that a repeated flag cannot silently replace a
// limit. Leave argument boundaries and boolean syntax to the flag package.
type singleFlag struct {
	flag.Value
	seen bool
}

func (v *singleFlag) Set(s string) error {
	if v.seen {
		return errors.New("specify this flag only once")
	}
	v.seen = true
	return v.Value.Set(s)
}

func (v *singleFlag) IsBoolFlag() bool {
	b, ok := v.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func compare(flags *flag.FlagSet, args []string, out io.Writer) (int, error) {
	budget := flags.Float64("budget-ua", 0, "maximum mean current increase")
	operationBudget := flags.Float64("budget-uc", 0, "maximum mean charge increase per operation")
	threshold := flags.Float64("threshold-ua", 0, "absolute event threshold")
	var opts trail.Options
	flags.BoolVar(&opts.Keysight, "keysight", false, "confirm 14585A Channel 2 waveform units of seconds and amperes")
	flags.BoolVar(&opts.GroupByAmplitude, "group-by-amplitude", false, "also group pulses by mean excess current")
	flags.Func("marker", "active-high operation column", func(name string) error {
		if name == "" {
			return errors.New("marker column name cannot be blank")
		}
		opts.Marker = name
		return nil
	})
	flags.Func("expect-operations", "complete operations per trace", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return errors.New("expected a positive integer")
		}
		opts.ExpectOperations = n
		return nil
	})
	duration := func(dst *float64) func(string) error {
		return func(s string) error {
			us, err := strconv.ParseFloat(s, 64)
			if err != nil || us <= 0 || math.IsNaN(us) || math.IsInf(us, 0) {
				return errors.New("expected a positive finite duration in microseconds")
			}
			*dst = us
			return nil
		}
	}
	flags.Func("min-operation-us", "minimum duration", duration(&opts.MinOperationUS))
	flags.Func("max-operation-us", "maximum duration", duration(&opts.MaxOperationUS))
	var html, conditions, operations string
	var resamples int
	nargs := 1
	if flags.Name() == "compare" {
		flags.Func("operations", "new operation CSV path", func(path string) error {
			if path == "" || path == "-" {
				return errors.New("provide one new file path for -operations")
			}
			operations = path
			return nil
		})
		flags.Func("conditions", "local experiment settings for this pair", func(path string) error {
			if path == "" {
				return errors.New("provide one conditions file")
			}
			conditions = path
			return nil
		})
		flags.StringVar(&html, "html", "", "HTML report path")
		nargs = 2
	} else {
		flags.Func("bootstrap", "paired resamples", func(s string) error {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1000 || n > 100000 {
				return errors.New("expected an integer from 1000 to 100000")
			}
			resamples = n
			return nil
		})
	}
	js := flags.String("json", "", "JSON report path or -")
	flags.VisitAll(func(f *flag.Flag) {
		f.Value = &singleFlag{Value: f.Value}
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, usage)
			return 0, nil
		}
		return 2, err
	}
	if flags.NArg() != nargs {
		return 2, errors.New(usage)
	}
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "budget-ua":
			opts.BudgetUA = budget
		case "budget-uc":
			opts.BudgetUC = operationBudget
		case "threshold-ua":
			opts.ThresholdUA = threshold
		}
	})
	if flags.Name() == "batch" {
		return batch(flags.Arg(0), opts, *js, resamples, out)
	}
	paths := append([]string{}, flags.Args()...)
	if conditions != "" {
		f, err := os.Open(conditions)
		if err != nil {
			return 2, err
		}
		opts.Conditions, err = trail.ParseConditions(f)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			return 2, fmt.Errorf("conditions: %w", errors.Join(err, closeErr))
		}
		paths = append(paths, conditions)
	}
	inputs := len(paths)
	if html != "" {
		paths = append(paths, html)
	}
	if *js != "" && *js != "-" {
		paths = append(paths, *js)
	}
	if operations != "" {
		if opts.Marker == "" {
			return 2, errors.New("-operations requires -marker")
		}
		paths = append(paths, operations)
	}
	if err := checkPaths(paths, inputs); err != nil {
		return 2, err
	}
	if operations != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGPIPE)
		defer stop()
		return compareOperations(ctx, operations, flags.Arg(0), flags.Arg(1), opts, func(r *trail.Report) (int, error) {
			w := bufio.NewWriter(out)
			code, err := writeComparison(w, r, html, *js)
			if err != nil {
				return 2, err
			}
			if err := w.Flush(); err != nil {
				return 2, err
			}
			return code, nil
		})
	}
	r, err := trail.Compare(flags.Arg(0), flags.Arg(1), opts)
	if err != nil {
		return 2, err
	}
	return writeComparison(out, r, html, *js)
}

func writeComparison(out io.Writer, r *trail.Report, html, js string) (int, error) {
	if html != "" {
		if err := save(html, func(w io.Writer) error { return trail.WriteHTML(w, r) }); err != nil {
			return 2, err
		}
	}
	encode := func(w io.Writer) error { return json.NewEncoder(w).Encode(r) }
	if js == "-" {
		if err := encode(out); err != nil {
			return 2, err
		}
	} else {
		if js != "" {
			if err := save(js, encode); err != nil {
				return 2, err
			}
		}
		fmt.Fprintf(out, "%s  %.6g → %.6g µA  (%+.6g µA, %+.6g µC/h)\n", r.Status, r.Before.MeanUA, r.After.MeanUA, displayDelta(r.DeltaUA), displayDelta(r.ExtraUCPerHour))
		if r.Conditions != nil {
			fmt.Fprintf(out, "Conditions checked for %s comparison.\n", r.Conditions.Goal)
		}
		fmt.Fprintf(out, "Background %+.6g µA\n", displayDelta(r.After.BackgroundUA-r.Before.BackgroundUA))
		if r.Marker != nil {
			if r.BudgetUA != nil {
				printLimit(out, "Mean current", "µA", &r.DeltaUA, *r.BudgetUA)
			}
			printMarker(out, r.Marker)
		}
		if r.Keysight {
			fmt.Fprintln(out, keysightUnits)
		}
		if r.GroupByAmplitude {
			fmt.Fprintln(out, "Pulse grouping uses width and mean excess amplitude. Matches do not identify sources.")
		}
		for _, g := range r.Groups {
			period := "unknown"
			if g.PeriodMS != nil {
				period = fmt.Sprintf("%.6g ms", *g.PeriodMS)
			}
			fmt.Fprintf(out, "%s  %.6g µs, period %s, %d → %d pulses, %+.6g µA\n", g.ID, g.DurationUS, period, g.BeforeCount, g.AfterCount, g.DeltaUA)
			if r.GroupByAmplitude {
				fmt.Fprintf(out, "  Mean excess amplitude  %s → %s\n", formatValue(g.BeforeAmplitudeUA, "µA"), formatValue(g.AfterAmplitudeUA, "µA"))
			}
		}
		printWarnings(out, "", r.Warnings, r.WarningDetails)
	}
	return verdict(r.Status)
}

func verdict(status string) (int, error) {
	switch status {
	case "fail":
		return 1, nil
	case "review":
		return 3, nil
	}
	return 0, nil
}

func displayDelta(n float64) float64 {
	if math.Abs(n) < trail.BudgetTolerance {
		return 0
	}
	return n
}

func printLimit(out io.Writer, name, unit string, delta *float64, limit float64) {
	result, change := "unavailable", "n/a"
	bound := fmt.Sprintf("%+.6g", limit)
	if delta != nil {
		result = "within"
		change = fmt.Sprintf("%+.6g", displayDelta(*delta))
		if *delta-limit > trail.BudgetTolerance {
			result = "over"
			if change == bound {
				change, bound = fmt.Sprintf("%+g", *delta), fmt.Sprintf("%+g", limit)
			}
		}
	}
	fmt.Fprintf(out, "%s change %s %s, limit %s %s (%s)\n", name, change, unit, bound, unit, result)
}

func formatValue(v *float64, unit string) string {
	if v == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.6g %s", *v, unit)
}

func printMarkerChecks(out io.Writer, count int, minUS, maxUS float64) {
	if count > 0 {
		fmt.Fprintf(out, "  Expected complete operations per trace  %d\n", count)
	}
	if minUS > 0 {
		fmt.Fprintf(out, "  Minimum operation duration  %g µs\n", minUS)
	}
	if maxUS > 0 {
		fmt.Fprintf(out, "  Maximum operation duration  %g µs\n", maxUS)
	}
}

func printMarker(out io.Writer, m *trail.MarkerComparison) {
	fmt.Fprintf(out, "Marker %q  mean charge per complete operation  %s → %s", m.Column, formatValue(m.Before.MeanChargeUC, "µC"), formatValue(m.After.MeanChargeUC, "µC"))
	if m.DeltaMeanChargeUC != nil {
		fmt.Fprintf(out, "  (%+.6g µC)", displayDelta(*m.DeltaMeanChargeUC))
	}
	fmt.Fprintln(out)
	if c := m.CurrentChange; c != nil {
		fmt.Fprintf(out, "  Complete operations/s  %.6g → %.6g\n", c.BeforeRateHz, c.AfterRateHz)
		if c.FewerOperations {
			fmt.Fprintln(out, "  Fewer complete operations. Check for skipped work before claiming savings.")
		}
		fmt.Fprintf(out, "  Mean current change  complete %+.6g µA, incomplete %+.6g µA, marker low %+.6g µA\n",
			displayDelta(c.CompleteUA), displayDelta(c.IncompleteUA), displayDelta(c.RestUA))
		if c.RateUA != nil && c.ChargeUA != nil {
			fmt.Fprintf(out, "    Complete split  rate %+.6g µA, charge per operation %+.6g µA\n",
				displayDelta(*c.RateUA), displayDelta(*c.ChargeUA))
		} else {
			fmt.Fprintln(out, "    Rate and charge split unavailable. Both captures need complete operations.")
		}
		fmt.Fprintln(out, "  Windows include concurrent work. Do not add pulse groups or background.")
	}
	printMarkerChecks(out, m.ExpectOperations, m.MinOperationUS, m.MaxOperationUS)
	if m.BudgetUC != nil {
		printLimit(out, "  Mean charge", "µC per operation", m.DeltaMeanChargeUC, *m.BudgetUC)
	}
	for i, side := range []trail.MarkerStats{m.Before, m.After} {
		fmt.Fprintf(out, "  %s  %d complete, %d incomplete, mean duration %s\n", []string{"Before", "After"}[i], side.CompleteCount, side.IncompleteCount, formatValue(side.MeanDurationS, "s"))
		if op := side.MaxOperation; op != nil {
			fmt.Fprintf(out, "    Highest charge  %.6g µC from %g to %g s\n", op.ChargeUC, op.StartS, op.EndS)
		}
		fmt.Fprintf(out, "    Active  %.6g µC in %.6g s, mean %s\n", side.ActiveChargeUC, side.ActiveDurationS, formatValue(side.ActiveMeanUA, "µA"))
		if m.CurrentChange != nil {
			fmt.Fprintf(out, "      Complete %.6g µC, incomplete %.6g µC\n", side.CompleteChargeUC, side.IncompleteChargeUC)
		}
		fmt.Fprintf(out, "    Rest    %.6g µC in %.6g s, mean %s\n", side.RestChargeUC, side.RestDurationS, formatValue(side.RestMeanUA, "µA"))
	}
}

func printWarnings(out io.Writer, indent string, messages []string, details []trail.WarningDetail) {
	for i, msg := range messages {
		fmt.Fprintln(out, indent+"Review:", msg)
		if i >= len(details) {
			continue // Older schema 1 reports have messages only.
		}
		d := details[i]
		if d.Field != "" && d.Rule == "" {
			fmt.Fprintf(out, "%s  [%s/%s] %s. %s\n", indent, d.Scope, d.Code, d.Field, d.Action)
			continue
		}
		value := fmt.Sprintf("%.6g", d.Measured)
		if value == fmt.Sprintf("%.6g", d.Expected) {
			value = fmt.Sprintf("%g", d.Measured)
		}
		fmt.Fprintf(out, "%s  [%s/%s] %s (%s) %s, expected %s %g", indent, d.Scope, d.Code, d.Metric, d.Unit, value, d.Rule, d.Expected)
		if d.PairUnit != "" {
			fmt.Fprintf(out, " (before %.6g %s, after %.6g %s)", d.Before, d.PairUnit, d.After, d.PairUnit)
		}
		fmt.Fprintln(out, ". "+d.Action)
	}
}
