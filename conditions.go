package coulombtrail

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Conditions binds one versioned experiment to the original CSV bytes.
// Construct it with ParseConditions. The zero value is invalid.
type Conditions struct {
	goal          string
	before, after declaration
}

// ConditionSummary identifies a requested check without copying private setup
// labels or capture digests into the report. Report.Status is the only verdict.
type ConditionSummary struct {
	Version int    `json:"version"`
	Goal    string `json:"goal"`
}

type declaration struct {
	// Absent fields stay absent. Canonical decimal values preserve exact
	// equality of requested settings even beyond floating-point precision.
	fields map[string]string
	rate   float64
	count  int64
}

var setupFields = []string{
	"sha256", "source", "board", "firmware", "scenario", "supply_v", "sample_rate_hz",
	"channel", "time_unit", "current_unit", "marker", "duty_cycle", "expected_operations",
}

var timeScales = map[string]float64{"s": 1, "ms": 1e-3, "us": 1e-6, "ns": 1e-9}
var currentScales = map[string]float64{"A": 1e6, "mA": 1e3, "uA": 1, "nA": 1e-3}

// ParseConditions reads one local version 1 JSON object (at most 64 KiB).
// Omit unknown setup fields. Every supplied field must have a valid value.
func ParseConditions(r io.Reader) (*Conditions, error) {
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit || !utf8.Valid(data) || !json.Valid(data) {
		return nil, fmt.Errorf("expected one UTF-8 JSON object of at most 64 KiB")
	}
	root, err := conditionFields(data, []string{"version", "goal", "before", "after"})
	if err != nil {
		return nil, err
	}
	if string(root["version"]) != "1" {
		return nil, fmt.Errorf("expected conditions version 1")
	}
	var c Conditions
	if json.Unmarshal(root["goal"], &c.goal) != nil || (c.goal != "firmware" && c.goal != "repeat") {
		return nil, fmt.Errorf("goal must be firmware or repeat")
	}
	c.before, err = parseDeclaration(root["before"])
	if err != nil {
		return nil, fmt.Errorf("before: %w", err)
	}
	c.after, err = parseDeclaration(root["after"])
	if err != nil {
		return nil, fmt.Errorf("after: %w", err)
	}
	return &c, nil
}

// A normal struct decoder matches keys case-insensitively and accepts the
// last value of a repeated key. Either can conceal a setup mistake.
func conditionFields(raw []byte, allowed []string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return nil, fmt.Errorf("expected an object")
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok || !slices.Contains(allowed, name) {
			return nil, fmt.Errorf("unknown field at byte %d", d.InputOffset())
		}
		if _, exists := fields[name]; exists {
			return nil, fmt.Errorf("duplicate field %s", name)
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		fields[name] = value
	}
	return fields, nil
}

func parseDeclaration(raw []byte) (declaration, error) {
	var d declaration
	fields, err := conditionFields(raw, setupFields)
	if err != nil {
		return d, err
	}
	d.fields = make(map[string]string)
	for _, k := range setupFields {
		v, ok := fields[k]
		if !ok {
			if k == "sha256" {
				return d, fmt.Errorf("missing sha256")
			}
			continue
		}
		switch k {
		case "expected_operations":
			count, err := strconv.ParseInt(string(v), 10, 64)
			if err != nil || count <= 0 || count > 1<<53-1 {
				return d, fmt.Errorf("%s must be an integer from 1 to 9007199254740991", k)
			}
			d.count = count
			d.fields[k] = string(v)
		case "supply_v", "sample_rate_hz", "duty_cycle":
			n, ok := boundedDecimal(string(v))
			if !ok {
				return d, fmt.Errorf("invalid decimal for %s", k)
			}
			f, _ := n.Float64()
			if math.IsInf(f, 0) || (f == 0 && n.Sign() != 0) {
				return d, fmt.Errorf("%s outside numeric range", k)
			}
			if k == "duty_cycle" {
				if n.Sign() < 0 || n.Cmp(big.NewRat(1, 1)) > 0 {
					return d, fmt.Errorf("duty_cycle must be between 0 and 1")
				}
			} else if n.Sign() <= 0 {
				return d, fmt.Errorf("%s must be positive", k)
			}
			if k == "sample_rate_hz" {
				d.rate = f
			}
			d.fields[k] = n.RatString()
		default:
			var s string
			if json.Unmarshal(v, &s) != nil || strings.TrimSpace(s) == "" || strings.ContainsRune(s, utf8.RuneError) {
				return d, fmt.Errorf("%s must be a nonempty string", k)
			}
			switch k {
			case "sha256":
				if _, err := hex.DecodeString(s); err != nil || len(s) != 64 || s != strings.ToLower(s) {
					return d, fmt.Errorf("sha256 must have 64 lowercase hexadecimal digits")
				}
			case "source":
				if s != "operator" && s != "instrument" {
					return d, fmt.Errorf("source must be operator or instrument")
				}
			case "time_unit":
				if timeScales[s] == 0 {
					return d, fmt.Errorf("unsupported time_unit")
				}
			case "current_unit":
				if currentScales[s] == 0 {
					return d, fmt.Errorf("unsupported current_unit")
				}
			}
			d.fields[k] = s
		}
	}
	return d, nil
}

// Validate both bindings before recording any setup warnings. The same scan
// yields the units and the digest, including line endings and ignored columns.
func (d declaration) bind(input scanResult) error {
	if d.fields["sha256"] != hex.EncodeToString(input.digest) {
		return fmt.Errorf("sha256 does not match capture bytes")
	}
	if unit := d.fields["time_unit"]; unit != "" && timeScales[unit] != input.timeScale {
		return fmt.Errorf("time_unit contradicts capture units")
	}
	if unit := d.fields["current_unit"]; unit != "" && currentScales[unit] != input.currentScale {
		return fmt.Errorf("current_unit contradicts capture units")
	}
	return nil
}

func (c *Conditions) check(r *Report, a, b *analysis, opts Options) error {
	if err := c.before.bind(a.input); err != nil {
		return fmt.Errorf("before: %w", err)
	}
	if err := c.after.bind(b.input); err != nil {
		return fmt.Errorf("after: %w", err)
	}
	r.Conditions = &ConditionSummary{Version: 1, Goal: c.goal}
	c.before.checkTrace(a, opts)
	c.after.checkTrace(b, opts)

	if bytes.Equal(a.input.digest, b.input.digest) {
		r.warn("pair", "Both inputs contain the same capture bytes.", WarningDetail{
			Code: "conditions_reused", Field: "sha256",
			Action: "Record a separate run for each side and update the digests.",
		})
	}
	if opts.Marker == "" {
		r.warn("pair", "No operation marker selected.", WarningDetail{
			Code: "conditions_unverified", Field: "marker",
			Action: "Record an active-high digital channel with current and select it with -marker.",
		})
	}
	for _, k := range setupFields {
		left, right := c.before.fields[k], c.after.fields[k]
		if left == "" || right == "" {
			continue
		}
		switch k {
		case "sha256", "time_unit", "current_unit", "source":
			// Bindings were checked per side. Provenance can differ.
		case "firmware":
			if (left == right) != (c.goal == "repeat") {
				action := "Use different builds for a firmware comparison."
				if c.goal == "repeat" {
					action = "Use the same build for a repeatability check."
				}
				r.warn("pair", "Build IDs disagree with the experiment goal.", WarningDetail{Code: "conditions_goal", Field: k, Action: action})
			}
		default:
			if left != right {
				r.warn("pair", "Different settings for "+k+".", WarningDetail{
					Code: "conditions_mismatch", Field: k,
					Action: "Match " + k + " across both runs and record the workload again.",
				})
			}
		}
	}
	return nil
}

func (d declaration) checkTrace(a *analysis, opts Options) {
	for _, k := range setupFields {
		if _, ok := d.fields[k]; !ok {
			a.warn("Unknown setting for "+k+".", WarningDetail{
				Code: "conditions_unknown", Field: k,
				Action: "Confirm " + k + " from the capture or setup log.",
			})
		}
	}
	measured := 1e6 / a.IntervalUS
	// Subtracting adjacent floating-point timestamps can put an exact
	// boundary a few rounding steps outside the inclusive 1% band.
	const rateRounding = 1e-12
	if d.rate > 0 && math.Abs(measured-d.rate)/d.rate > .01+rateRounding {
		a.warn("Observed sample rate differs from the setting by over 1%.", WarningDetail{
			Code: "conditions_rate", Field: "sample_rate_hz", Metric: "sample rate", Unit: "Hz",
			Measured: measured, Rule: "within 1% of", Expected: d.rate,
			Action: "Check the instrument clock, timestamp units and export decimation.",
		})
	}
	if opts.Marker != "" {
		if marker := d.fields["marker"]; marker != "" && marker != opts.Marker {
			a.warn("Selected marker differs from the declared channel.", WarningDetail{
				Code: "conditions_marker", Field: "marker",
				Action: "Verify the active-high signal and select the declared marker.",
			})
		}
		if d.count != int64(opts.ExpectOperations) {
			a.checkCount(d.count)
		}
	}
}
