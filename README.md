# CoulombTrail

**Did the firmware save charge or skip work?** Compare two current recordings from the same board. Use a GPIO marker to count complete windows, measure charge per operation and track current between operations. Without a marker, explore the current waveform and recurring pulses.

[**Compare two CSVs in your browser**](https://snopshot26.github.io/coulombtrail/) · [Sample recordings](https://snopshot26.github.io/coulombtrail/sample.zip) · [Joulescope JLS](USAGE.md#compare-joulescope-files) · [CLI and CSV guide](USAGE.md) · [Changes and upgrade guide](CHANGELOG.md)

## Explain a 2 µA increase without a board

Run this synthetic example from a fresh checkout with Go 1.22+. The last command intentionally exits **1**.

```sh
go build -o coulombtrail ./cmd/coulombtrail
./coulombtrail demo -out demo
./coulombtrail compare -marker D0 -expect-operations 20 -budget-uc 0.5 -json demo/change.json demo/before.csv demo/after.csv
```

Both recordings contain **20 complete operations in 10 seconds**. Mean charge rises from 0.003 to 1.003 µC per operation. The extra 1 µC exceeds the 0.5 µC allowance. At two operations per second, that explains the full rise from 11 to 13 µA.

Rerun `compare` with `-expect-operations 21` and omit `-json demo/change.json`. The same files now give **review (3)**. Check the workload log and marker edges before judging the firmware. A smaller count can make the average look better.

[Verify the arithmetic with Python and try a real Nordic CSV](benchmarks/FIRST-CHECK.md) · [Check all four exit codes in CI](examples/firmware-ci/)

[![Two synthetic ten-second traces. Large spikes stay the same while new smaller pulses add 2 microamps.](assets/current.gif)](https://snopshot26.github.io/coulombtrail/)

## The tallest spikes are a distraction

The [synthetic example](demo.go) simulates a sensor that wakes every second. Its next firmware build adds a smaller event twice a second.

| Contribution to mean current | Before | After | Difference |
| --- | ---: | ---: | ---: |
| Background | 3 µA | 3 µA | 0 µA |
| 4 mA for 2 ms every second | 8 µA | 8 µA | 0 µA |
| 1 mA for 1 ms every 500 ms | 0 µA | 2 µA | **+2 µA** |
| **Total** | **11 µA** | **13 µA** | **+2 µA** |

Select **P01** under **Event families** in the [analyzer](https://snopshot26.github.io/coulombtrail/). Each new pulse adds 1 µC. Twenty pulses in ten seconds account for the entire increase. A 500 ms period gives you a place to start looking in the firmware.

## Same width, two current levels

If 1 ms pulses alternate between 10 and 30 µA above baseline, width alone combines them. Check **Group pulses by width and amplitude** in the browser or add [`-group-by-amplitude`](USAGE.md#separate-pulses-with-similar-widths) to `compare` or `batch`. The report shows the mean excess current of each family before and after the change.

CoulombTrail matches as many compatible families as possible, then minimizes their total relative error. Splitting a group can change a review verdict. The integrated charge is unchanged. To connect a group to a specific operation, measure a marker.

## Did the instrument capture every operation?

A clipped marker can make the mean charge look better. In **Compare CSVs**, enter `D0`, expand **Check marker timing** and try the sample pair with 20 operations between 900 and 1,100 µs. Set the minimum to 1,100 µs to reproduce a timing mismatch. The report counts out-of-range operations and requests review before trusting the budget.

On the CLI add `-min-operation-us 900 -max-operation-us 1100` before the filenames in the first example. Choose bounds from the expected behavior and sample interval. A count and duration check cannot detect every gap or a fixed time offset between channels. [Read the current breakdown](USAGE.md#explain-the-change-in-mean-current).

## Measure a firmware operation, even below the pulse threshold

Select **Compare CSVs** and use the files from the [sample ZIP](https://snopshot26.github.io/coulombtrail/sample.zip). Enter `D0` under **Operation marker column**. In the preloaded example, choose **After #20** under **Inspect operation**. Its marker is high from 9.8 to 9.801 s. The [full journal](USAGE.md#export-every-marker-run) lists each window, including clipped runs.

| D0 high | Before | After |
| --- | ---: | ---: |
| Complete operations | 20 | 20 |
| Mean duration | 1 ms | 1 ms |
| Charge per operation | 0.003 µC | 1.003 µC |
| Charge outside those windows | 109.94 µC | 109.94 µC |

Here the count and duration stayed flat. All 20 µC of additional charge fell inside the marked windows. The measured charge includes any concurrent work. [Use your own GPIO channel](USAGE.md#measure-charge-per-operation) to bracket a sensor read, packet send or flash write. An operation cut off at either boundary triggers review.

## Check it against hardware measurements

[Reproduce an independent check](FIELD-CHECK.md) on two public nRF5340DK captures totaling 7,959,072 samples. The mean currents agree with a separate Python calculation. The result is **review** because the recordings are different lengths and several pulse groups are uncertain.

[Seven real recordings](benchmarks/) cover 23,275,976 samples. All four pairs required review. The [streaming benchmark](benchmarks/stream/) separately tests synthetic inputs up to 100 million rows, including journal encoding to a counting writer. It excludes disk writes and browser memory.

## Bring two recordings

Choose **Compare CSVs**. Use a time column and a current column with units, such as `Timestamp(ms),Current(µA)`. Keep the supply, sample rate and workload consistent. The browser runs the same Go implementation as the CLI, compiled to WebAssembly. Files stay in the tab. A worker reads each file twice in 512 KiB chunks, so a long recording can stay on disk. Use the CLI for a custom detection threshold or automation.

For [Keysight 14585A Channel 2](USAGE.md#compare-keysight-14585a-waveforms), verify seconds and amperes against the instrument settings. Export Nordic captures to CSV first. For a firmware decision, [check the conditions](examples/conditions/) and verify completed work independently.

## Catch a regression hidden by the average

In this [synthetic test pair](https://github.com/snopshot26/coulombtrail/releases/latest/download/same-mean.zip), a device draws **13 µA in both builds**. The second build does half as many operations. Each one now costs an extra 1 µC.

| One second of activity | Before | After |
| --- | ---: | ---: |
| D0 operations | 10 | 5 |
| Mean charge per operation | 1.006 µC | 2.006 µC |
| Mean current | 13 µA | 13 µA |

Unpack the test pair beside the [CLI](https://github.com/snopshot26/coulombtrail/releases/latest). This comparison intentionally exits 1. The current limit passes and the charge increase exceeds the 0.5 µC allowance.

```sh
./coulombtrail compare -marker D0 -budget-ua 0 -budget-uc 0.5 -html audit.html before.csv after.csv
```

The same two limits are available in the browser. Inspect the highest-charge complete interval to see where to look in the original trace. This window includes other work that ran concurrently.

## Catch the one bad run in a series

Unpack [three synthetic pairs](https://github.com/snopshot26/coulombtrail/releases/latest/download/repeats.zip) or generate them with `python3 tools/repeat_example.py repeats`. Run the [CLI](https://github.com/snopshot26/coulombtrail/releases/latest) from the parent directory.

```sh
./coulombtrail batch -marker D0 -budget-uc 0.5 -json series.json repeats/pairs.csv
```

| Pair | Change per operation | Verdict |
| --- | ---: | --- |
| 1 | −0.2 µC | Pass |
| 2 | +0.1 µC | Pass |
| 3 | +1.0 µC | Fail |

The median increase is just 0.1 µC. The third pair exceeds the 0.5 µC limit, so the command exits 1. Open that pair in the [browser](https://snopshot26.github.io/coulombtrail/) to inspect the pulses. For your own runs, put `before,after` on the first line of the manifest and a different pair of paths on each row. Match the board and workload within each pair.

## How much do repeated runs vary?

Unzip the [20-pair synthetic dataset](https://github.com/snopshot26/coulombtrail/releases/latest/download/paired-demo.zip) next to your CLI.

```sh
./coulombtrail batch -bootstrap 10000 -marker D0 -budget-uc 0.25 paired-demo/pairs.csv
```

The average increase is **0.10 µC per operation**. Resampling the pairs gives a 95% interval of **0.02 to 0.18 µC** for that mean. Ten individual pairs exceed the 0.25 µC budget and the command exits 1. This example uses constructed changes of −0.10 and +0.30 µC in equal numbers. The [interval](USAGE.md#estimate-uncertainty-across-runs) assumes independent measurements and cannot account for thermal drift.

## Compare Joulescope recordings

With the [optional Python adapter](tools/jls_compare.py), compare two completed JLS v2 files directly from the command line. If your recording has an aligned digital channel and the firmware runs a known number of operations, check the count as well. [Setup, example files and limitations](USAGE.md#compare-joulescope-files).

## Use the CLI in a build

Build as above for this checkout. Once the [latest release](https://github.com/snopshot26/coulombtrail/releases/latest) shows v0.8.0, download its CLI or run `go install github.com/snopshot26/coulombtrail/cmd/coulombtrail@v0.8.0`. Add `-html comparison.html` before the filenames for a standalone report. Keep reports private because they can include filenames and signal samples. [Exit codes and budgets](USAGE.md#compare-captures) · [Go API](compare.go)

## How much can the trace tell you?

The analyzer integrates current over sample intervals, estimates a quiet floor and groups excess charge by pulse width. It shows a representative window per group. Similar pulses can come from different tasks. Range switching can produce apparent spikes. Repeat the measurement and correlate it with firmware events before assigning a cause.

The [analysis notes](USAGE.md) explain thresholds, rejected gaps and quality warnings. To reproduce the browser build, run `sh web/build.sh` with Python 3 and Go installed. Serve `docs/` over HTTP. The [WebAssembly test](web/test-wasm.cjs) compares the live engine with native Go on the same CSV files.

For byte comparisons with the published page, match the [build](.github/workflows/check.yml) commit, Git history depth (one commit), Go toolchain and compression library. Start with a clean checkout. The sample ZIP uses fixed timestamps and file permissions. The Go WebAssembly module includes build information.

## Verify a release

[Distribution checks](https://github.com/snopshot26/coulombtrail/actions/workflows/distribution.yml) rebuild the archives and compare every attached file byte for byte on release publication. The package test runs the actual binaries on Linux and macOS (x86-64 and ARM64) and Windows (x86-64). It checks a known change in current and a failing budget on the generated capture pair.

Starting with v0.6.0, check out the matching tag on Linux with Python 3.12 and Go 1.27.5. Download all release assets into `downloaded/`, excluding GitHub's automatic source archives. From a clean checkout and fresh environment run

```sh
python -m pip install numpy==2.5.5 pyjls==0.19.4
python tools/distribution.py rebuilt --verify downloaded
```
