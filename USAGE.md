# Running CoulombTrail

If you extracted a CLI ZIP, open a terminal in that folder. The compiled program runs locally without Go. On Linux and macOS, run `chmod +x ./coulombtrail` if your extractor dropped the execute bit. In PowerShell use `.\coulombtrail.exe`. From a source checkout, build the binary with Go 1.22 or newer to preserve gate exit codes in CI.

```sh
# Source checkout only. Skip this line for the compiled CLI.
go build -o coulombtrail ./cmd/coulombtrail
./coulombtrail demo -out demo
./coulombtrail compare -html report.html -json report.json demo/before.csv demo/after.csv
./coulombtrail compare -budget-ua 1 -json - demo/before.csv demo/after.csv > gate.json
```

The last command deliberately exits 1. Both synthetic captures have 10 s at 10 kHz, a 3 µA floor and a 4 mA excess for 2 ms every second. The second adds 1 mA for 1 ms every 500 ms. The 20 new pulses add 20 µC in 10 s. The mean rises from 11 to 13 µA, equivalent to an extra 7,200 µC per hour **if the workload repeats**.

The demo command refuses to overwrite existing captures. JSON and HTML reports replace previous outputs on successful writes. An [operation CSV](#export-every-marker-run) always requires a new path. Use distinct paths in existing directories. Single-pair reports include source basenames and raw samples.

## Compare captures

Record the same board, supply voltage, range, sample rate and workload duration. Leave quiet margins around several complete cycles. Use repeated measurements to confirm findings.

```sh
./coulombtrail compare -threshold-ua 25 -budget-ua 0.5 -html comparison.html old.csv new.csv
```

Put flags before paths. Specify each flag only once. On a repeated flag, `compare`, `batch` and the JLS adapter exit 2 without writing a report.

The optional absolute threshold in µA must exceed both estimated floors. Use `-budget-ua` to limit the increase in whole-recording mean current. Use `-budget-uc` with `-marker` to limit the increase in mean charge per complete operation. Both compare **after minus before**. A zero limit allows no increase and a negative limit requires an improvement. The analyzer allows 1e-9 µA or 1e-9 µC of numerical tolerance in the corresponding comparison.

| Exit | JSON status | Meaning |
| --- | --- | --- |
| 0 | compared or pass | Ungated comparison or within all supplied limits |
| 1 | fail | At least one limit exceeded |
| 2 | No new verdict | Invalid arguments, rejected data or I/O failure. Read stderr and discard old reports |
| 3 | review | Quality warnings override the verdict. Inspect warnings and repeat the measurement |

Use `-json -` for JSON alone on stdout. Requested reports are written even on exit 1 or 3.

### Verify the experiment before applying a budget

Use the synthetic pair created above with its [local conditions file](examples/conditions/demo.json). The CLI ZIP includes that file and the [warning guide](WARNINGS.md).

```sh
./coulombtrail compare -conditions examples/conditions/demo.json -marker D0 -budget-ua 3 -json checked.json demo/before.csv demo/after.csv
```

The example returns **pass** with 20 complete operations per recording and an increase of 2 µA. For your own captures, follow the [field guide and decision table](examples/conditions/README.md). Bind the exact original bytes to the correct sides. Select the same active-high column with `-marker`. Use a separate workload log to establish how many complete operations to expect.

A different setup, a missing declaration, a repeated file or unverified work gives **review** even if the current drops. Without a selected marker the count cannot be checked. Incorrect digests, conflicting units or malformed declarations give **exit 2**. The supplied voltage is a nominal setting. The analyzer reports current and charge only.

`-conditions` applies to one `compare` call. `batch` rejects this flag. Omitting the flag preserves the original signal and budget checks.

### Separate pulses with similar widths

Use `-group-by-amplitude` when pulses last about as long but draw visibly different currents above the floor.

```sh
./coulombtrail compare -group-by-amplitude -json levels.json old.csv new.csv
./coulombtrail batch -group-by-amplitude runs/pairs.csv
```

For example, alternating 1 ms pulses averaging 10 and 30 µA above the floor form one group by default and two with this flag. Each group then repeats half as often. Pulse amplitude is **excess charge divided by pulse duration**. A group's amplitude averages these values with equal weight per event. Its contribution to whole-recording mean current still uses total excess charge divided by recording duration.

Splitting a group can reveal sparse or irregular timing and trigger review. It can also resolve irregular spacing caused by mixing two regular trains. Measured whole-recording means, marker totals and budget thresholds are unchanged. Use a consistent grouping mode across runs.

## Compare Keysight 14585A waveforms

Check the instrument settings before using `-keysight`. The export omits unit labels. **This flag confirms seconds and amperes for every input file.** The analyzer cannot detect an incorrect unit choice. Reported currents, thresholds and mean budgets still use µA.

```sh
./coulombtrail compare -keysight -json waveform.json old.csv new.csv
./coulombtrail batch -keysight -budget-ua 1 runs/pairs.csv
```

Only the single Channel 2 average-current layout below is supported. The first four lines must appear in this order. The date is metadata and does not align recordings.

```csv
14585A Exported Waveform
Sampling Period:2.048E-05
Date:Mon Jun 23 11:33:55 2025
Time,File1 Instrument A Channel 2 Current Avg
0,0.000002
2.048E-05,0.000003
4.096E-05,0.000002
```

The sampling period must be positive and finite. Every adjacent timestamp difference must agree with it within one part per million. Mixed formats, additional channels, other measurement types and `-marker` are rejected. The default reader still requires explicit units. In Go, set `Options.Keysight` to confirm the units. Both single and batch JSON include `"keysight": true` only in this mode.

## Compare Joulescope files

Use two **completed JLS v2 files**. This optional Python 3.11+ adapter invokes the native CLI. Run from the repository root with a built CLI or unpack [joulescope-tools.zip](https://github.com/snopshot26/coulombtrail/releases) into a fresh folder and copy the executable from the matching release into it. The archive contains two synthetic JLS examples built with the official writer.

```sh
python3 -m pip install pyjls==0.19.4
python3 tools/jls_compare.py --cli ./coulombtrail before.jls after.jls
python3 tools/jls_compare.py --cli ./coulombtrail --marker-id 2 --expect-operations 100 --budget-uc 0.5 --json before.jls after.jls
```

The second example returns 1 because the synthetic pulses add 1 µC per operation. The adapter accepts a single fixed-rate float32 or float64 channel with units `A`. Use `--current-id` if there are multiple candidates. Channel IDs must agree between files when specified. The optional digital marker must be a U1 stream from the same source with the same sample rate, start offset and length as current. The CSV column is labelled D0 regardless of its source ID.

Use known continuous digital recordings. **Missing digital samples may appear as zeros** in the file. If your workload has a known count, use `--expect-operations N` to check it on each side. This checks the count and both boundaries during conversion. A mismatch stops conversion with exit 2. With `--marker-id`, the adapter forwards `--min-operation-us` and `--max-operation-us` to the CLI for duration checks that request review (exit 3) on violations. A gap that preserves the count can still bias charge. Verify the original marker independently.

Each file is copied into temporary storage before opening it with [pyjls](https://github.com/jetperch/jls). Reads use 65,536-sample blocks. A change to the copy during recovery, non-finite current or a failed count check stops comparison with exit 2. Reserve disk space for both temporary CSVs and one JLS copy. Time is relative to the first current sample. UTC alignment, live acquisition and other instrument formats are outside this adapter. The original files stay untouched.

Run `python3 tools/test_jls_compare.py` with the CLI in the current directory to exercise synthetic JLS round trips, offset mismatches, missing samples and truncation.

## Compare repeated runs

Use `batch` to check whether a firmware change stays within budget across independent runs. Record fresh captures under matching conditions. Pair the two builds within each run before inspecting the measurements. For example, save this manifest as `runs/pairs.csv`.

```csv
before,after
01/old.csv,01/new.csv
02/old.csv,02/new.csv
03/old.csv,03/new.csv
```

```sh
./coulombtrail batch -budget-ua 0.5 runs/pairs.csv
./coulombtrail batch -marker D0 -budget-uc 1 -budget-ua 0.5 -json batch.json runs/pairs.csv
```

Use the exact two-column header shown and at least two pairs. Relative capture paths start at the manifest directory. Quote paths containing commas. Each capture must be a distinct regular file. Duplicate paths, symlinks or hard links to another input, and output paths that alias an input are rejected. Copies of the same data cannot be detected by file identity. Use genuine repeats.

The same `compare` flags for budgets, marker, threshold and pulse grouping apply to every pair. Each pair must pass every supplied limit. Even if the median improves, one violation gives exit 1. A warning in any pair takes precedence and gives exit 3. A missing or invalid input anywhere gives exit 2 without printing a partial verdict or replacing an existing report.

The summary gives the minimum, median and maximum of the **signed after-minus-before differences**. Each pair has equal weight regardless of duration or operation count. For an even count the median averages the middle two values. If either side of any pair lacks a complete operation, its charge delta and the whole batch's charge summary are unavailable. Other pairs retain their measurements. The range describes only the observed repeats.

Use `-json -` for JSON alone or `-json path` to save JSON alongside the text output. Batch schema 1 includes `status`, `pair_count`, `budget_ua`, `threshold_ua`, `delta_ua` with `min`, `median` and `max`, and `pairs` in manifest order. Each pair gives the paths as entered, status, warnings, before and after means and delta. With a marker, `marker.delta_mean_charge_uc` holds the summary at the root and a number per pair, or `null` when unavailable. The root marker includes the column and charge budget. Each pair's marker includes complete counts and mean charges. The CLI processes pairs sequentially and keeps compact summaries and file identities. Run `compare` separately for pulse details, raw windows or HTML.

### Estimate uncertainty across runs

With **at least 10 independent pairs** from the same measurement process, add `-bootstrap N` for a descriptive 95% paired percentile bootstrap interval around the mean change. Extend the three-row example with fresh runs first. For example, with 20 matched pairs use

```sh
./coulombtrail batch -bootstrap 10000 -marker D0 -budget-ua 0.5 -json repeats.json runs/pairs.csv
```

For each of the N resamples, draw as many rows as the manifest contains, uniformly with replacement. Average their signed current changes. With a marker, use the same rows to average the changes in mean charge per complete operation. Each row counts equally, even if one capture has many more operations. The point estimate uses every original row once. Each interval uses the 2.5th and 97.5th percentiles of the sorted resampled means, interpolating linearly at zero-based position `(N - 1) × p` for `p = 0.025` and `0.975`. The CLI uses Go's `math/rand.New(rand.NewSource(1))` and `Intn(pair_count)` in manifest order. Keep that order fixed to reproduce the simulation.

Choose an integer from 1,000 through 100,000, with `N × pair_count` at most 10,000,000. Invalid requests, including too few pairs, give exit 2. Any review warning withholds **both** intervals and preserves all pair details. The intervals never change which pairs pass or fail.

With this option, JSON adds `bootstrap` with `method`, `confidence`, `resamples` and `seed`. Its `delta_ua` and optional `delta_mean_charge_uc` each give `mean`, `lower`, `upper` and `degenerate`. When withheld, these fields are omitted and `bootstrap.unavailable_reason` explains why.

Equal endpoints are flagged as degenerate. They do not imply certainty. Coverage can be poor with few pairs or skewed changes. More resamples reduce simulation noise but cannot fix correlated runs, drift, mismatched conditions or instrument bias. These intervals describe uncertainty in the mean across runs. They cannot predict the next run or certify a budget.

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

### Explain the change in mean current

Run the single-pair command above. Look for **Mean current change** in the CLI or `marker.current_change` in JSON. In the demo, the rate stays at 2 operations/s and gross charge increases by 1 µC per operation. All +2 µA comes from the change in charge per operation. The marker-low contribution stays flat.

Each side partitions the measured charge into `complete_charge_uc`, `incomplete_charge_uc` and `rest_charge_uc`. The first two sum to active charge. The third covers all low intervals, which can include unrelated tasks. For each part, divide charge by the **full duration of that recording**, then subtract before from after. The three differences `complete_ua`, `incomplete_ua` and `rest_ua` sum to `delta_ua` up to rounding. Keep pulse groups and their background estimate separate. Adding them would count the same samples twice.

The complete contribution is a product of rate f (complete count / full duration) and mean charge q per complete operation. When both means exist, split the product change equally between the two possible orders of changing f and q. Subscripts 0 and 1 mean before and after.

| Part of `complete_ua` | Contribution in µA |
| --- | --- |
| `rate_ua` | (f₁ − f₀) × (q₀ + q₁) / 2 |
| `charge_ua` | (q₁ − q₀) × (f₀ + f₁) / 2 |

The two parts replace `complete_ua` in the sum. Swapping recordings reverses both signs. The rates appear as `before_rate_hz` and `after_rate_hz`. If either recording has no complete run, the split fields are `null` and the verdict is **review**. The combined complete contribution is still measurable, with zero total complete charge on a side with no complete runs.

**Check the work count first.** `fewer_operations` means the after recording contains fewer complete runs. Check the recording lengths, digital edges and workload log. A budget can pass despite skipped work. Use `-expect-operations` or [check the capture conditions](#verify-the-experiment-before-applying-a-budget) to require the expected count. Gross charge includes concurrent activity. Attribution to individual tasks needs independent evidence. Without a marker, only the waveform and its pulse families are available.

### Inspect a marked run

In the browser or standalone HTML, read the verdict above the graph. For **review**, check the affected side, measured value, acceptable range and recommended action. A pass applies to the requested limits. The browser picker leaves setup conditions unchecked. Use `compare -conditions` with `-html` to include that check.

Choose **Inspect operation** to focus both traces on the selected elapsed time. The highlight belongs to one trace. Runs with the same index on different traces can refer to different work. Read exact marker times and measured charge beside the selector. The graph still shows time bins, so a short run can occupy part of one bin. **Full recording** restores the original scale. Unavailable samples stay blank and clipped runs show which edge was missing.

The preview keeps the first 20 runs, the highest-charge complete run and the final run on each side. Overlaps appear once. Use the CLI for any omitted run. Exported reports include local file names and sample windows. Check them before sharing.

### Export every marker run

Use `-operations` with `compare -marker` to inspect individual operations. The demo writes 40 data rows, first the 20 runs from **before**, then the 20 from **after**.

```sh
./coulombtrail compare -marker D0 -operations runs.csv -json summary.json demo/before.csv demo/after.csv
```

```csv
side,index,start_s,end_s,duration_s,charge_uc,complete,clipped_start,clipped_end
before,1,0.3,0.301,0.001,0.003,true,false,false
```

The index starts at 1 on each side and includes incomplete runs. Start and exclusive end are elapsed seconds from that capture's first sample. Duration sums the measured intervals. Gross charge in µC includes concurrent activity and can be negative. A missing rising edge sets `clipped_start`. A missing falling edge sets `clipped_end`. Both can be true on the same row. A final rising edge has zero duration and charge. A side that stays low has no rows.

For each side, select `complete=true` to reconstruct the operation count, arithmetic mean charge and highest signed charge. Keep the first exact tie. With no complete rows the mean and maximum are unavailable. Sum **all** rows for active charge. See the [independent interval controls](benchmarks/operations/README.md) and run `python3 benchmarks/operations/check_journal.py --cli ./coulombtrail` from a checkout to verify the CSV.

Use a new file in an existing directory on a filesystem that supports hard links. The CLI streams into a temporary file there and publishes it without overwriting an existing name. Reserve disk space for every row. The journal is available on exits 0, 1 and 3. On exit 2 discard any other reports, which are written separately. Interrupting the comparison with Ctrl+C discards the staged journal. Forced termination can leave a hidden temporary file. The flag rejects `-` and is unavailable in `batch`. Omitting it keeps only the compact summary.

### Check the marker capture

If the workload repeats a known number of times, check each capture before using the charge results. The demo has 20 operations lasting 1,000 µs each.

```sh
./coulombtrail compare -marker D0 -expect-operations 20 -min-operation-us 900 -max-operation-us 1100 demo/before.csv demo/after.csv
```

Use any combination of these flags with `-marker` in `compare` or `batch`. The same checks apply independently to both sides of every pair.

- `-expect-operations` sets the exact number of complete operations per trace. Supply a positive integer up to 9,007,199,254,740,991 so browser reports can display the count exactly.
- `-min-operation-us` and `-max-operation-us` set inclusive bounds on **each complete operation** in microseconds. Supply positive finite numbers. Equal bounds are allowed. The analyzer subtracts the two decimal edge timestamps directly and allows 1 femtosecond for formatting, independent of the time origin. An edge longer than 128 characters or with an exponent outside −512 to 512 requests review if its duration needs checking. Charge and mean duration still use floating-point sample intervals.
- Invalid settings give exit 2. A count mismatch or an out-of-range duration requests **review** (exit 3), even when a budget fails. All complete operations still contribute to means and maxima. Incomplete runs trigger their own warning and stay outside these checks.

A missing edge can merge two operations. A short glitch can split one operation into two. Check both count and duration when possible. A clean result cannot guarantee that every edge was captured.

### Set a charge limit

In the browser, enter the marker column and an **Allowed increase in mean charge per operation**. For the same comparison on the command line, run

```sh
./coulombtrail compare -marker D0 -budget-uc 0.5 -budget-ua 3 demo/before.csv demo/after.csv
```

The demo passes the 3 µA current limit and exceeds the 0.5 µC per-operation limit, so this command exits 1. You can omit either budget. Supplying `-budget-uc` without a marker gives exit 2. A quality warning always takes precedence, including when a capture lacks a complete cycle. Inspect the operation counts too. A change in frequency can hide a cost increase in the whole-recording average.

**Highest charge** locates the complete operation with the largest signed charge in each capture. The first exact tie wins. When all charges are negative, the highest is the one closest to zero. Use its start and exclusive end times to find the operation in the source data. The charge limit applies to the mean across complete operations. The analyzer retains running totals, one open operation, one maximum and a bounded preview per trace regardless of capture length.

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

To benchmark the CSV reader, run `go test -run '^$' -bench BenchmarkScanCSV -benchmem .`. Each iteration scans 100,000 synthetic rows from memory, including field validation and hashing. The two cases cover time and current alone and the same fields with eight digital channels and one selected marker. Disk I/O and pulse analysis are outside the timing loop.

## Method and limitations

A first pass estimates the median interval, median current floor and median absolute deviation (MAD) using deterministic reservoirs of up to 65,536 readings. A second pass checks the file digest and integrates every sample with a left hold until the next timestamp. The last reading has no inferred duration. The overall mean is charge divided by elapsed time and is independent of pulse classification.

Pulses span consecutive intervals strictly above threshold. Automatic detection uses each floor plus the greater of 0.5 µA and eight MADs. Event charge integrates current above the floor. Group contribution is total excess charge divided by full trace duration. Background is the residual, including the floor under pulses and all activity below threshold. The background change plus group changes equals the measured delta within rounding.

By default each event joins the first group whose running mean width is within 15% of the event width. With `-group-by-amplitude`, width and mean excess amplitude must each agree within 15%. The group with the smallest sum of relative errors wins, with first appearance breaking ties. All relative errors use the larger of the two measurements as the denominator. Groups form in capture order, so drift or a different event order can change the result. For three or more events a period is reported if at least 80% of sampled start-to-start intervals agree with the median within 10%. At most 1,024 intervals per group are sampled.

Across recordings, groups must meet the same width and optional amplitude tolerances. Known periods must agree within 10%. Unknown periods only match other unknown periods. The analyzer first maximizes the number of one-to-one matches, then minimizes the sum of relative errors in width, known period and optional amplitude across those matches. It resolves ties deterministically using capture order. Equally plausible alternatives can exist. A change in rhythm or, with the flag, level can appear as a removal and an addition.

This assumes mostly quiet time. High duty can bias the floor and hide pulses. Overlapping events merge. Similar widths and amplitudes can still mix. One task with multiple levels can split into several groups. Small pulses can remain in background. A group describes timing and cannot identify a task or distinguish regulator activity from a range change. Check GPIO markers or another instrument. Each gate tests one pair. Neither command estimates battery life.

## Report schema and Go API

The single-pair report uses schema 1 with units in field names. Times are relative to each capture's first observation.

- The optional [`warning_details` array](WARNINGS.md) gives a stable code, scope, measurements and recommended action for each entry of `warnings`. Batch reports include it on each affected pair.
- For a checked comparison, `conditions` adds `version` and `goal`. The report omits private setup labels and digests. Categorical setup warnings identify a `field`, `code`, `scope` and `action` without numeric evidence. See [condition codes](examples/conditions/README.md#review-codes).
- Root fields are `schema`, `status`, nullable `budget_ua`, `delta_ua`, `extra_uc_per_hour`, `warnings`, `before`, `after` and `groups`.
- With `Options{GroupByAmplitude: true}` or `-group-by-amplitude`, both single-pair and batch JSON include `group_by_amplitude: true` at the root. Single-pair groups also include `before_amplitude_ua` and `after_amplitude_ua` for the sides present. All these fields are omitted in default mode.
- With `Options{Marker: "D0"}` or `-marker D0`, the additional root field `marker` contains `column`, nullable `budget_uc`, `before`, `after` and `delta_mean_charge_uc` (after minus before). It is omitted by default.
- Each marker side has `complete_count`, `incomplete_count`, `mean_charge_uc`, `mean_duration_s`, `active_charge_uc`, `active_duration_s`, `active_mean_ua`, `rest_charge_uc`, `rest_duration_s` and `rest_mean_ua`. A level with zero duration has null mean current. With no complete operation, both per-operation means and their charge comparison are null.
- With acquisition checks enabled, `marker` includes the supplied `expect_operations`, `min_operation_us` and `max_operation_us` settings. Each side reports `too_short_count` and `too_long_count` when nonzero. In batch JSON, settings appear on the root marker and each pair’s marker prefixes these counts with `before_` or `after_`.
- Each marker side also has `max_operation` with `start_s`, exclusive `end_s` and gross `charge_uc`. This field is null when there are no complete operations. Older schema 1 reports may omit `max_operation` and `budget_uc`.
- For marked comparisons the optional root array `operation_preview` contains up to 22 [journal entries](#export-every-marker-run) per side in capture order with the original one-based indices. It is omitted when neither side contains a high run and in older schema 1 reports. Use the marker totals for calculations.
- Single-pair reports include the [current breakdown](#explain-the-change-in-mean-current) in `marker.current_change` (`report.Marker.CurrentChange` in Go) and complete and incomplete charge totals on each side. Older schema 1 reports can omit these fields.
- Each trace has `name`, `samples`, `duration_s`, `interval_us`, `mean_ua`, `background_ua`, `floor_ua`, `threshold_ua`, `peak_ua` and `overview`. Up to 1,000 equal time bins store [start seconds, minimum µA, maximum µA, weighted mean µA].
- Groups are sorted by absolute change. Each has a local `id`, `duration_us`, nullable `period_ms`, `before_count`, `after_count`, `before_ua`, `after_ua`, `delta_ua`, `before_window` and `after_window`. Matched groups use after timing. Missing sides have null windows and zero contribution.
- First event windows give `start_s`, exclusive `end_s`, excess `charge_uc`, `truncated` and raw `samples` as [seconds, µA]. A rolling buffer keeps 2,112 observations with up to 64 additional context samples. Long pulses may show only their tail. The integral always uses the full event. More than 96 pulse groups per file stops analysis in either mode.

Import `github.com/snopshot26/coulombtrail`. Call `Compare(beforePath, afterPath, Options{})` for seekable files or `CompareBytes(beforeCSV, afterCSV, Options{})` for in-memory slices. Both return `(*Report, error)`. Set `Options.BudgetUA`, `Options.BudgetUC` and `Options.ThresholdUA` using pointers to finite float64 values. A nil pointer leaves a limit unset. Set `Options.Marker` when using `Options.BudgetUC` or any acquisition check. Set `Options.ExpectOperations` (int), `Options.MinOperationUS` and `Options.MaxOperationUS` (float64) to enable checks. In Go, zero leaves a check disabled. Read the maximum from `report.Marker.Before.MaxOperation` or `report.Marker.After.MaxOperation` after checking for nil. Check status even when the error is nil. Use `WriteHTML(writer, report)` or the standard JSON encoder. Run `go test ./...` and `go vet ./...` to verify changes.

For an optional conditions check, pass the local JSON reader to `ParseConditions(reader)`. Handle its error before setting `Options.Conditions` to the returned pointer. A nil pointer disables this check. `Compare`, `CompareBytes` and `CompareStreams` all verify the same bindings and return no report on invalid input.

Use `CompareContext(ctx, beforePath, afterPath, opts, sink)` or `CompareStreamsContext(ctx, left, right, beforeName, afterName, opts, sink)` for cancellation and optional streaming. A non-nil `func(OperationEvent) error` sink requires a marker. It runs synchronously for each event and can return an error to stop. Treat all rows as tentative until the comparison returns a nil error. Input digests and conditions can still fail after the last event. Cancellation is checked between reads and events. A blocked reader or callback must return before cancellation can take effect.

## Build portable CLI archives

From the checkout, run `sh web/build.sh` to prepare the Go license notice, then
`python3 tools/build_cli.py dist`. The script invokes the local Go toolchain with
CGO disabled for Linux and macOS (amd64 and arm64) and Windows (amd64).
Each CLI ZIP contains the executable, guides, example conditions, reference checks and Go notices.
Cross-compilation alone cannot confirm execution on each platform.
