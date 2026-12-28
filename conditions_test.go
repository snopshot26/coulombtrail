package coulombtrail

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Two equal-length traces with different display units and two complete events.
func conditionPair() ([]byte, []byte, string) {
	var a, b bytes.Buffer
	a.WriteString("Time(ms),Current(µA),D0\n")
	b.WriteString("\ufeffTime(us);Current(mA);D0\r\n")
	for i := 0; i <= 100; i++ {
		bit := 0
		if i == 20 || i == 60 {
			bit = 1
		}
		fmt.Fprintf(&a, "%d,3,%d\n", i, bit)
		fmt.Fprintf(&b, "%d;0,004;%d\r\n", i*1000, bit)
	}
	return a.Bytes(), b.Bytes(), conditionJSON(a.Bytes(), b.Bytes())
}

func conditionJSON(a, b []byte) string {
	const side = `"board":"private setup","scenario":"routine","supply_v":3,"sample_rate_hz":1000,"channel":"I1","marker":"D0","duty_cycle":0,"expected_operations":2`
	return fmt.Sprintf(`{"version":1,"goal":"firmware",
        "before":{"sha256":"%x","source":"operator","firmware":"old","time_unit":"ms","current_unit":"uA",%s},
        "after":{"sha256":"%x","source":"instrument","firmware":"new","time_unit":"us","current_unit":"mA",%s}}`, sha256.Sum256(a), side, sha256.Sum256(b), side)
}

func conditionOptions(t *testing.T, s string) Options {
	t.Helper()
	c, err := ParseConditions(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	budget := 2.
	return Options{Marker: "D0", BudgetUA: &budget, Conditions: c}
}

func TestConditionGoalAndPolicy(t *testing.T) {
	a, b, raw := conditionPair()
	same := strings.Replace(raw, `"new"`, `"old"`, 1)
	for _, tc := range []struct{ input, want string }{
		{raw, "pass"}, {same, "review"},
		{strings.Replace(raw, "firmware", "repeat", 1), "review"},
		{strings.Replace(same, "firmware", "repeat", 1), "pass"},
		{strings.Replace(raw, `"supply_v":3`, `"supply_v":3.0`, 1), "pass"},
		{strings.ReplaceAll(raw, `"duty_cycle":0`, `"duty_cycle":1`), "pass"},
	} {
		opts := conditionOptions(t, tc.input)
		r, err := CompareBytes(a, b, opts)
		if err != nil || r.Status != tc.want || r.Conditions == nil || r.Conditions.Goal != opts.Conditions.goal {
			t.Fatalf("%s: %v %v", tc.want, r, err)
		}
		if tc.want == "review" && r.WarningDetails[0].Code != "conditions_goal" {
			t.Fatal(r.WarningDetails)
		}
		encoded, err := json.Marshal(r)
		if err != nil || bytes.Contains(encoded, []byte("private setup")) || bytes.Contains(encoded, []byte(fmt.Sprintf("%x", sha256.Sum256(a)))) {
			t.Fatal("private declarations in report", err)
		}
	}
	opts := conditionOptions(t, raw)
	*opts.BudgetUA = 0
	if r, err := CompareBytes(a, b, opts); err != nil || r.Status != "fail" {
		t.Fatal(r, err)
	}
	opts.BudgetUA = nil
	if r, err := CompareBytes(a, b, opts); err != nil || r.Status != "compared" {
		t.Fatal(r, err)
	}
}

func TestConditionReviews(t *testing.T) {
	a, b, raw := conditionPair()
	for _, tc := range []struct{ from, to, field string }{
		{"private setup", "Private setup", "board"}, {"routine", "other", "scenario"},
		{"I1", "I2", "channel"}, {"D0", "D1", "marker"}, {":1000", ":1001", "sample_rate_hz"},
		{":3,", ":3.00000000000000001,", "supply_v"}, {":0,", ":0.1,", "duty_cycle"},
		{":2}", ":3}", "expected_operations"},
	} {
		opts := conditionOptions(t, strings.Replace(raw, tc.from, tc.to, 1))
		*opts.BudgetUA = 0 // Even an exceeded limit must yield to review.
		r, err := CompareBytes(a, b, opts)
		if err != nil || r.Status != "review" {
			t.Fatal(tc, r, err)
		}
		d := r.WarningDetails[0]
		if d.Code != "conditions_mismatch" || d.Field != tc.field || d.Scope != "pair" || d.Action == "" {
			t.Fatal(tc, r.WarningDetails)
		}
		encoded, err := json.Marshal(d)
		if err != nil || bytes.Contains(encoded, []byte("measured")) || bytes.Contains(encoded, []byte("expected\"")) {
			t.Fatal(string(encoded), err)
		}
	}
	for _, field := range setupFields[1:] {
		var data map[string]any
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			t.Fatal(err)
		}
		for _, side := range []string{"before", "after"} {
			delete(data[side].(map[string]any), field)
			s, _ := json.Marshal(data)
			opts := conditionOptions(t, string(s))
			opts.ExpectOperations = 2 // A CLI setting cannot supply missing metadata.
			r, err := CompareBytes(a, b, opts)
			if err != nil || r.Status != "review" {
				t.Fatal(field, r, err)
			}
			for i, scope := range []string{"before", "after"} {
				d := r.WarningDetails[i]
				if d.Scope != scope || d.Code != "conditions_unknown" || d.Field != field {
					t.Fatal(field, r.WarningDetails)
				}
				if side == scope {
					break
				}
			}
		}
	}
}

func TestConditionMarkerAndRate(t *testing.T) {
	a, b, raw := conditionPair()
	opts := conditionOptions(t, raw)
	opts.Marker = ""
	if r, err := CompareBytes(a, b, opts); err != nil || r.Status != "review" || r.WarningDetails[0].Code != "conditions_unverified" {
		t.Fatal(r, err)
	}
	opts = conditionOptions(t, strings.ReplaceAll(raw, ":2}", ":3}"))
	for _, count := range []int{0, 3} {
		opts.ExpectOperations = count
		r, err := CompareBytes(a, b, opts)
		if err != nil || r.Status != "review" || len(r.WarningDetails) != 2 {
			t.Fatal(r, err)
		}
		for _, d := range r.WarningDetails {
			if d.Code != "marker_count" || d.Measured != 2 || d.Expected != 3 {
				t.Fatal(d)
			}
		}
	}
	// The configured rate is the denominator. 1000 vs 990 exceeds 1%.
	for _, rate := range []string{"990", "991", "1010", "1011"} {
		opts = conditionOptions(t, strings.ReplaceAll(raw, ":1000", ":"+rate))
		r, err := CompareBytes(a, b, opts)
		outside := rate == "990" || rate == "1011"
		if err != nil || outside != (r.Status == "review") {
			t.Fatal(rate, r, err)
		}
		if outside && (len(r.WarningDetails) != 2 || r.WarningDetails[0].Code != "conditions_rate") {
			t.Fatal(r.WarningDetails)
		}
	}
}

func TestConditionBinding(t *testing.T) {
	a, b, raw := conditionPair()
	opts := conditionOptions(t, raw)
	for _, change := range []string{"time_unit", "current_unit", "swapped", "raw bytes", "zero value"} {
		left, right := a, b
		bad := opts
		missing := strings.ReplaceAll(raw, `"supply_v":3,`, "")
		switch change {
		case "time_unit":
			bad = conditionOptions(t, strings.Replace(missing, `"us"`, `"ms"`, 1))
		case "current_unit":
			bad = conditionOptions(t, strings.Replace(missing, `"mA"`, `"uA"`, 1))
		case "swapped":
			left, right = b, a
		case "raw bytes":
			right = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
		case "zero value":
			bad.Conditions = &Conditions{}
		}
		if r, err := CompareBytes(left, right, bad); err == nil || r != nil {
			t.Fatal(change, r, err)
		}
	}
	reuse := strings.NewReplacer(`"us"`, `"ms"`, `"mA"`, `"uA"`).Replace(conditionJSON(a, a))
	r, err := CompareBytes(a, a, conditionOptions(t, reuse))
	if err != nil || r.Status != "review" || r.WarningDetails[0].Code != "conditions_reused" {
		t.Fatal(r, err)
	}
	opts.Conditions = nil
	r, err = CompareBytes(a, a, opts)
	if err != nil || r.Status != "pass" || r.Conditions != nil {
		t.Fatal(r, err)
	}
}

func TestConditionsKeysight(t *testing.T) {
	a, b := []byte(waveform), []byte(strings.Replace(waveform, "3E-6", "4E-6", 1))
	raw := strings.NewReplacer(`"us"`, `"s"`, `"ms"`, `"s"`, `"mA"`, `"A"`, `"uA"`, `"A"`, ":1000", ":48828.125").Replace(conditionJSON(a, b))
	opts := conditionOptions(t, raw)
	opts.Marker = ""
	opts.Keysight = true
	r, err := CompareBytes(a, b, opts)
	if err != nil || r.Status != "review" || r.WarningDetails[0].Code != "conditions_unverified" {
		t.Fatal(r, err)
	}
	opts.Keysight = false
	if _, err := CompareBytes(a, b, opts); err == nil {
		t.Fatal("implicit Keysight confirmation")
	}
}

func TestInvalidConditions(t *testing.T) {
	_, _, raw := conditionPair()
	for _, tc := range [][2]string{
		{"1,", "2,"}, {"1,", `"1",`}, {"1,", `1,"version":1,`},
		{"goal", "Goal"}, {"goal", "extra"}, {"firmware", "other"}, {"before", "Before"},
		{"board", "BOARD"}, {"board", "unknown"}, {"board", `board":"ok","\u0062oard`},
		{`"private setup"`, "null"}, {`"private setup"`, "true"}, {`"private setup"`, `"   "`},
		{"operator", "unknown"}, {"operator", "Operator"}, {"ms", "MS"}, {"mA", "MA"}, {"uA", "µA"},
		{":3,", ":0,"}, {":3,", `:"3",`}, {":3,", ":1e400,"}, {":3,", ":1e-400,"},
		{":0,", ":1.00000000000000001,"}, {":0,", ":-0.1,"}, {":0,", ":null,"},
		{":1000", ":0"}, {":1000", ":false"}, {":2}", ":0}"}, {":2}", ":2.5}"}, {":2}", ":9007199254740992}"},
		{`"sha256":"`, `"sha256":"x`}, {"sha256", "hash"},
	} {
		bad := strings.Replace(raw, tc[0], tc[1], 1)
		if _, err := ParseConditions(strings.NewReader(bad)); err == nil || bad == raw {
			t.Errorf("accepted %q -> %q", tc[0], tc[1])
		}
	}
	for _, s := range []string{"", "null", "{}", raw + " {}", raw + strings.Repeat(" ", 65536), strings.Replace(raw, "routine", "\xff", 1)} {
		if _, err := ParseConditions(strings.NewReader(s)); err == nil {
			t.Error("expected invalid JSON input")
		}
	}
}

func TestConditionsRateBoundary(t *testing.T) {
	for _, hz := range []float64{98.99999999, 99, 101, 101.00000001} {
		var a, b bytes.Buffer
		a.WriteString("Time(ms),Current(uA),D0\n")
		b.WriteString("Time(us),Current(mA),D0\n")
		for i := 0; i <= 100; i++ {
			bit := 0
			if i == 20 || i == 60 {
				bit = 1
			}
			fmt.Fprintf(&a, "%.17g,3,%d\n", 1000*float64(i)/hz, bit)
			fmt.Fprintf(&b, "%.17g,0.004,%d\n", 1e6*float64(i)/hz, bit)
		}
		raw := strings.ReplaceAll(conditionJSON(a.Bytes(), b.Bytes()), ":1000", ":100")
		r, err := CompareBytes(a.Bytes(), b.Bytes(), conditionOptions(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		if (r.Status == "pass") != (hz >= 99 && hz <= 101) {
			t.Errorf("%g Hz: %s %v", hz, r.Status, r.WarningDetails)
		}
	}
}
