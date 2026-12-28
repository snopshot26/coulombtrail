# Can these captures answer the same question?

Keep [one local JSON file](demo.json) beside the two original CSVs. The example binds the exact bytes from `coulombtrail demo -out captures`. Its board name, supply, build IDs and nominal duty are synthetic declarations. Change them for a real experiment. Do not share private board names or experiment notes.

Try this with a [built CLI](../../USAGE.md) from the checkout or extracted CLI ZIP.

```sh
./coulombtrail demo -out captures
./coulombtrail compare -marker D0 -conditions examples/conditions/demo.json -budget-ua 3 captures/before.csv captures/after.csv
```

Expect `pass`. In a copy of the conditions file, remove `supply_v` from both sides. Use the copy to repeat the comparison. Expect `review` for both sides.

## Version 1

Supply one UTF-8 JSON object up to 64 KiB. Use the exact key names in the example. Unknown or repeated keys, nulls, blank labels and quoted numbers are errors. Use JSON integers for `version` and `expected_operations` (counts up to 9,007,199,254,740,991). Decimal settings must fit the finite numeric range with at most 128 characters and exponents from −512 through 512.

Use `goal: "firmware"` to compare two different build IDs or `goal: "repeat"` to test repeatability with the same build. Keep the roles `before` and `after` explicit. Use `sha256sum captures/before.csv captures/after.csv` or a local equivalent on the original bytes, including the header and line endings. A digest binds a declaration to a file. It cannot attest to the hardware setup.

| Field per side | What to record | Where it comes from |
| --- | --- | --- |
| `sha256` | 64 lowercase hexadecimal digits | Digest of the bytes the analyzer actually reads |
| `source` | `operator` or `instrument` | Provenance of the declarations. Both require a person to confirm them. |
| `board`, `firmware`, `scenario` | Stable, nonempty labels. Include the physical board and hardware revision, build identifier and workload profile. | Setup log |
| `supply_v` | Positive supply setting in volts | Setup log. This is insufficient for computing energy or instantaneous power. |
| `sample_rate_hz` | Positive nominal samples per second | Instrument setting, cross-checked against median sample spacing |
| `channel` | Current input label, for example `I1` | Acquisition setup |
| `time_unit`, `current_unit` | One of `s`, `ms`, `us`, `ns` and one of `A`, `mA`, `uA`, `nA` | Checked against the parsed header. Spell micro as `u` in JSON. For Keysight the operator must explicitly confirm seconds and amperes. |
| `marker` | Active-high digital column used for the operation count | Checked against the selected CSV column |
| `duty_cycle` | Requested workload duty fraction from 0 through 1 | Schedule setting. The measured high-time fraction can differ. |
| `expected_operations` | Positive whole number of complete operations | Independent workload log, cross-checked against observed rising and falling edges |

## Decision table

| Situation | Result when checking conditions |
| --- | --- |
| All known settings agree, distinct captures, same build for a repeat or different builds for firmware | Eligible for the ordinary signal and budget checks |
| Same build in firmware mode or different builds in repeat mode | Review the experiment goal |
| Same data used twice, even with two labels | Review. A copy cannot establish repeatability. |
| Different board, scenario, supply, nominal rate, channel, duty cycle, marker or expected work | Review the differing settings |
| Missing setup fields, including on both sides, or no independently counted operations | Review. Two unknowns do not establish equality. |
| A configured rate differs by more than 1% from the observed rate, or a count disagrees with complete operations | Review the affected recording |
| Unsupported schema, malformed fields, missing or wrong digest, impossible value, or declared units contradict the CSV | Input error. Correct the file or declaration before comparing. |
| No conditions requested | Existing signal-only analysis, including its warnings and budgets |

Omit unknown optional setup fields. Never invent zero values. Supply settings and nominal schedule values must agree exactly. Different declared display units are fine if the headers agree with their own declarations and conversion is supported. Provenance can differ. A strict comparison only permits a budget decision if both the setup and signal checks support it. The 1% rate tolerance is an experiment policy and makes no claim about the instrument's calibration.

For the rate check divide the absolute difference by the configured rate. The inclusive 1% limit allows 1e−12 in that fraction for timestamp rounding. Resolve malformed or mismatched inputs before reporting reviews. A Keysight export with no independent digital channel can be analyzed, but cannot by itself support a strict operation-based firmware verdict.

## Review codes

Read the top-level `status` for the decision. The CLI and JSON identify the affected side and action. Setup differences report field names without copying the declarations. Reports still contain capture basenames, the selected marker and raw signal windows.

| Code | Meaning |
| --- | --- |
| `conditions_unknown` | A declaration is absent on this side. Check its source before filling it in. |
| `conditions_mismatch` | Settings differ between runs. |
| `conditions_goal` | The build IDs do not fit the requested experiment. |
| `conditions_reused` | The original capture bytes are identical. Re-exporting the same run in another format can evade this check. |
| `conditions_unverified` | No marker was selected for analysis. A declaration alone does not select a channel. |
| `conditions_marker` | The selected marker disagrees with this side's declaration. |
| `conditions_rate` | The observed rate in Hz is outside the 1% band around the configured rate. |
| `marker_count` | Observed complete operations disagree with the expected count. An identical `-expect-operations` check is reported only once. |

[Signal and marker checks](../../WARNINGS.md) still apply. Use a consistent marker name. Selecting a column absent from the CSV is an input error.
