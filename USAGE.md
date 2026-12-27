# Running CoulombTrail

Use Go 1.22 or newer. Analysis runs locally with the standard library. Build the binary to preserve gate exit codes in CI.

```sh
go build -o coulombtrail ./cmd/coulombtrail
./coulombtrail demo -out demo
./coulombtrail compare -html report.html -json report.json demo/before.csv demo/after.csv
./coulombtrail compare -budget-ua 1 -json - demo/before.csv demo/after.csv > gate.json
```

The last command deliberately exits 1. Both synthetic captures have 10 s at 10 kHz, a 3 µA floor and a 4 mA excess for 2 ms every second. The second adds 1 mA for 1 ms every 500 ms. The 20 new pulses add 20 µC in 10 s. The mean rises from 11 to 13 µA, equivalent to an extra 7,200 µC per hour **if the workload repeats**.

The demo command refuses to overwrite existing captures. Report files replace previous outputs on successful writes. Use distinct paths in existing directories. Reports include source basenames and raw samples.

## Compare captures

Record the same board, supply voltage, range, sample rate and workload duration. Leave quiet margins around several complete cycles. Use repeated measurements to confirm findings.

```sh
./coulombtrail compare -threshold-ua 25 -budget-ua 0.5 -html comparison.html old.csv new.csv
```

Put flags before paths. The optional absolute threshold in µA must exceed both estimated floors. Use `-budget-ua` to limit the increase in whole-recording mean current. Use `-budget-uc` with `-marker` to limit the increase in mean charge per complete operation. Both compare **after minus before**. A zero limit allows no increase and a negative limit requires an improvement. The analyzer allows 1e-9 µA or 1e-9 µC of numerical tolerance in the corresponding comparison.

| Exit | JSON status | Meaning |
| --- | --- | --- |
| 0 | compared or pass | Ungated comparison or within all supplied limits |
| 1 | fail | At least one limit exceeded |
| 2 | No new verdict | Invalid arguments, rejected data or I/O failure. Read stderr and discard old reports |
| 3 | review | Quality warnings override the verdict. Inspect warnings and repeat the measurement |

Use `-json -` for JSON alone on stdout. Requested reports are written even on exit 1 or 3.

## Measure charge per operation

Drive a spare digital output high while a firmware operation runs. Record that signal alongside current. Use the same marker in both builds, even if one build draws too little current to trigger pulse detection.

```sh
./coulombtrail compare -marker D0 -html operations.html -json operations.json demo/before.csv demo/after.csv
```

In the browser, choose **Compare CSVs**, select both files and enter `D0` in **Operation marker column**. The sample pair includes 20 complete 1 ms operations per capture. Their mean charge rises from 0.003 to 1.003 µC. The extra 1 µC per operation accounts for 20 µC across the recording. Rest charge stays at 109.94 µC.

- Supply a unique, case-sensitive column name in both headers, for example `-marker "Radio TX"`. Column positions may differ. Surrounding whitespace is trimmed. Every value must be `0` or `1`, including the last sample. Missing, duplicate or invalid channels yield exit 2. Omit the option to ignore digital channels.
- Each reading holds until the next timestamp. Current in µA times elapsed seconds gives charge in µC. A complete operation begins at a sampled 0 → 1 edge and ends at the next 1 → 0 edge. A falling edge on the last sample closes an operation. No time is inferred beyond that sample.
- A run already high at the first sample or still high at the last counts as incomplete, including a final rising edge. An always-high trace has one incomplete run. Any incomplete run or a trace without a complete operation triggers **review** (exit 3). Mean charge and mean duration use complete operations only.
- Active and rest totals include all high and low intervals respectively, including measured portions of incomplete operations. Each level's mean current equals its charge divided by its duration. The two charges sum to the overall measured charge. The marker counts all current during the operation, including background and concurrent tasks. Pulse families can overlap those intervals, so adding their contributions again would double-count charge.

### Set a charge limit

In the browser, enter the marker column and an **Allowed increase in mean charge per operation**. For the same comparison on the command line, run

```sh
./coulombtrail compare -marker D0 -budget-uc 0.5 -budget-ua 3 demo/before.csv demo/after.csv
```

The demo passes the 3 µA current limit and exceeds the 0.5 µC per-operation limit, so this command exits 1. You can omit either budget. Supplying `-budget-uc` without a marker gives exit 2. A quality warning always takes precedence, including when a capture lacks a complete cycle. Inspect the operation counts too. A change in frequency can hide a cost increase in the whole-recording average.

**Highest charge** locates the complete operation with the largest signed charge in each capture. The first exact tie wins. When all charges are negative, the highest is the one closest to zero. Use its start and exclusive end times to find the operation in the source data. The charge limit applies to the mean across complete operations. The analyzer retains running totals, one open operation and one maximum per trace regardless of capture length.

## Input

Export a CSV with a header and at least two observations, as in this Nordic PPK2-style excerpt.

```csv
Timestamp(ms),Current(µA),D0
0.00,3.2,0
0.01,3.1,0
0.02,3.3,0
```

- One Time or Timestamp column in s, ms, us or ns and one Current column in A, mA, uA or nA. Parentheses, brackets, spaces and underscores are accepted. Micro can be u, µ or μ.
- UTF-8 with optional BOM. Comma, semicolon or tab separator. Use decimal points, or decimal commas with semicolon or tab separators. No thousands separators. Unselected extra channels are ignored. Keep a constant field count, one record per line under 64 KiB.
- Repeated or decreasing times, nonfinite readings and intervals above 1.5 times the median stop analysis. Check export precision. A uniformly decimated file can still look regular.
- Review covers fewer than 100 samples, interval variations over 20%, boundary pulses, duty above 35%, groups with fewer than three pulses, irregular periods, or widths averaging under 1.9 samples. Differences above 10% of the larger recording duration or sample interval also trigger review.

## Method and limitations

A first pass estimates the median interval, median current floor and median absolute deviation (MAD) using deterministic reservoirs of up to 65,536 readings. A second pass checks the file digest and integrates every sample with a left hold until the next timestamp. The last reading has no inferred duration. The overall mean is charge divided by elapsed time and is independent of pulse classification.

Pulses span consecutive intervals strictly above threshold. Automatic detection uses each floor plus the greater of 0.5 µA and eight MADs. Event charge integrates current above the floor. Group contribution is total excess charge divided by full trace duration. Background is the residual, including the floor under pulses and all activity below threshold. The background change plus group changes equals the measured delta within rounding.

Events join the first group with mean width within 15% of the larger width. For three or more events a period is reported if at least 80% of sampled start-to-start intervals agree with the median within 10%. At most 1,024 intervals per group are sampled. Groups across traces are matched greedily by closest compatible width and period using the same tolerances. Unknown periods only match other unknown periods. A changed rhythm can appear as removed and added groups.

This assumes mostly quiet time. High duty can bias the floor and hide pulses. Overlapping events merge. Equal-width tasks may mix. Small pulses can remain in background. A group describes timing and cannot identify a task or distinguish regulator activity from a range change. Check GPIO markers or another instrument. The gate tests one pair without estimating run-to-run uncertainty or battery life.

## Report schema and Go API

Schema 1 uses units in field names. Times are relative to each capture's first observation.

- Root fields are `schema`, `status`, nullable `budget_ua`, `delta_ua`, `extra_uc_per_hour`, `warnings`, `before`, `after` and `groups`.
- With `Options{Marker: "D0"}` or `-marker D0`, the additional root field `marker` contains `column`, nullable `budget_uc`, `before`, `after` and `delta_mean_charge_uc` (after minus before). It is omitted by default.
- Each marker side has `complete_count`, `incomplete_count`, `mean_charge_uc`, `mean_duration_s`, `active_charge_uc`, `active_duration_s`, `active_mean_ua`, `rest_charge_uc`, `rest_duration_s` and `rest_mean_ua`. A level with zero duration has null mean current. With no complete operation, both per-operation means and their charge comparison are null.
- Each marker side also has `max_operation` with `start_s`, exclusive `end_s` and gross `charge_uc`. This field is null when there are no complete operations. Older schema 1 reports may omit `max_operation` and `budget_uc`.
- Each trace has `name`, `samples`, `duration_s`, `interval_us`, `mean_ua`, `background_ua`, `floor_ua`, `threshold_ua`, `peak_ua` and `overview`. Up to 1,000 equal time bins store [start seconds, minimum µA, maximum µA, weighted mean µA].
- Groups are sorted by absolute change. Each has a local `id`, `duration_us`, nullable `period_ms`, `before_count`, `after_count`, `before_ua`, `after_ua`, `delta_ua`, `before_window` and `after_window`. Matched groups use after timing. Missing sides have null windows and zero contribution.
- First event windows give `start_s`, exclusive `end_s`, excess `charge_uc`, `truncated` and raw `samples` as [seconds, µA]. A rolling buffer keeps 2,112 observations with up to 64 additional context samples. Long pulses may show only their tail. The integral always uses the full event. More than 96 width groups per file stops analysis.

Import `github.com/snopshot26/coulombtrail`. Call `Compare(beforePath, afterPath, Options{})` for seekable files or `CompareBytes(beforeCSV, afterCSV, Options{})` for in-memory slices. Both return `(*Report, error)`. Set `Options.BudgetUA`, `Options.BudgetUC` and `Options.ThresholdUA` using pointers to finite float64 values. A nil pointer leaves a limit unset. Set `Options.Marker` when using `Options.BudgetUC`. Read the maximum from `report.Marker.Before.MaxOperation` or `report.Marker.After.MaxOperation` after checking for nil. Check status even when the error is nil. Use `WriteHTML(writer, report)` or the standard JSON encoder. Run `go test ./...` and `go vet ./...` to verify changes.

## Build portable CLI archives

From the checkout, run `sh web/build.sh` to prepare the Go license notice, then
`python3 tools/build_cli.py dist`. The script invokes the local Go toolchain with
CGO disabled for Linux and macOS (amd64 and arm64) and Windows (amd64).
Each ZIP contains the executable, CLI guide, measurement notes and Go notices.
Cross-compilation alone cannot confirm execution on each platform.
