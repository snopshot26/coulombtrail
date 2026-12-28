# Check a firmware budget in CI

A lower mean current can hide skipped work. This example requires **ten complete
operations** per second-long capture. It allows increases of at most 1 µA in
whole-recording mean current and 0.05 µC in mean charge per operation. Both
limits apply to each pair, measured as candidate minus reference.

## Run the synthetic checks

From the repository root with Go 1.22+ and Python 3.9+ on a POSIX shell, run

```sh
go build -o coulombtrail ./cmd/coulombtrail
python3 examples/firmware-ci/check.py ./coulombtrail --keep firmware-inputs
```

Use a new directory or omit `--keep` for a temporary one. The script generates
1 kHz CSVs, [conditions files](../conditions/README.md) bound to their exact
bytes and batch manifests. It invokes the built CLI and checks the exit codes,
JSON and expected errors. Look for `All synthetic firmware checks passed.`
The script exits zero **only if the negative controls also behave as expected**.

For example, add this step after checkout and Go and Python setup on a Linux
CI runner. No instrument, third-party Python packages or uploads are needed.

```yaml
- name: Verify firmware decisions on synthetic captures
  run: |
    go build -o coulombtrail ./cmd/coulombtrail
    python3 examples/firmware-ci/check.py ./coulombtrail
```

## Inspect one decision

After the run with `--keep`, execute these commands from the repository root.
Each deliberately returns 3. Run them separately in an interactive shell.

```sh
./coulombtrail compare -marker D0 -expect-operations 10 -budget-ua 1 -budget-uc 0.05 \
  -conditions firmware-inputs/review.json firmware-inputs/review-before.csv firmware-inputs/review-after.csv
```

```sh
./coulombtrail batch -marker D0 -expect-operations 10 -budget-ua 1 -budget-uc 0.05 \
  -bootstrap 1000 firmware-inputs/review.csv
```

The schedule sets D0 high for 10 ms every 100 ms. The candidate loses the last
operation and draws an extra 8 µA during each remaining one. Mean current falls
by 0.28 µA while charge rises by 0.08 µC per operation. **Review overrides the
budget violation.** Check the `after/marker_count` warning against the workload
log before claiming savings.

Replace `review` in every filename in either command to try the other cases.

| Name | CLI exit | Evidence and next action |
| --- | --- | --- |
| `pass` | 0, pass | Both limits hold. Proceed only with verified work and matching conditions. |
| `fail` | 1, fail | Current rises by 0.8 µA in the offending pair. Its extra 0.08 µC per operation exceeds the charge limit. Stop and inspect the operation windows. |
| `invalid` | 2, error | D0 contains 2. Discard any previous report, fix the export or recapture, then rerun. There is no partial verdict. |
| `review` | 3, review | Nine operations instead of ten. Check triggers, marker edges and skipped work, then repeat the pair. |

## Check repeated runs

* Without `-bootstrap 1000`, `one.csv` gives 2 and `two.csv` passes.
  `repeated.csv` gives 2 because it reuses a file. A filesystem copy can evade
  batch identity checks. Record independent runs.
* With the option, `nine.csv` gives 2. At ten pairs `pass.csv` and `fail.csv`
  have descriptive 95% [paired intervals](../../USAGE.md#estimate-uncertainty-across-runs)
  for both mean changes. One failure blocks the batch even with a zero median.
* `mixed.csv` and `reverse.csv` contain passes, a failure and a review in
  opposite orders. Both give 3. Add `-json -` before the manifest to inspect
  `bootstrap.unavailable_reason`. Both interval fields are absent. The
  synthetic rows exercise the calculation and provide no hardware evidence.

## Use private captures

Keep captures, conditions, manifests and reports on a trusted runner. Single-pair
reports include signal samples and filenames. Batch output includes paths.
Avoid printing these to shared logs or uploading them as artifacts.

Use the actual CLI exit code for a firmware job. For example, in a private
workspace with a fresh output directory and the same targets as above, run

```sh
umask 077
./coulombtrail compare -marker D0 -expect-operations 10 -budget-ua 1 -budget-uc 0.05 \
  -conditions setup.json before.csv after.csv >decision.txt 2>diagnostics.txt
```

Make this the last command in the step so every nonzero exit blocks promotion.
Choose the count from an independent workload log and set both budgets before
collecting data. Without a budget an ordinary comparison can also exit zero.

Verify **each pair** with `compare -conditions` before using a batch for a
firmware decision. Wrong digests give 2, while reused bytes within a pair or a
supply mismatch give 3. Resolve all setup warnings first. `batch` rejects
`-conditions` and cannot establish comparable setups or independent repeats.
Keep the exact verified files unchanged and match the settings across the
series. An interval cannot override a stopped job.
