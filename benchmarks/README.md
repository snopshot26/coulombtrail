# Seven current recordings, two instrument formats

Long recordings are expensive to convert and easy to mislabel. CoulombTrail reads the original CSVs from [this OpenThread power study](https://github.com/xaver-zak/openthread-sleepy-device-power-consumption/tree/a3daa2934e9096a821c4158ce92ae907c8236561). The [manifest](captures.csv) lists every CSV at that revision and pins the SHA-256 of each file. The seven inputs contain **23,275,976 samples** in 523,608,983 bytes. No source captures are bundled here.

[Run the audit](field.py) · [Reference and CLI results](audit.csv) · [Warnings by side](quality.csv) · [Every timed run](times.csv) · [Compare your own recordings](https://snopshot26.github.io/coulombtrail/)

## Check the units first

The three Keysight 14585A files identify Channel 2 average current and a sampling period. Their headers omit physical units. For this audit the instrument time is interpreted in seconds and current in amperes. That assumption cannot be verified from the header. In the [browser](https://snopshot26.github.io/coulombtrail/) confirm the units for both files, or pass [`-keysight`](../USAGE.md#compare-keysight-14585a-waveforms). The four Nordic Power Profiler Kit II files specify milliseconds and microamps.

| File | Instrument and recording | Samples | Duration (s) | Mean (µA) |
| --- | --- | ---: | ---: | ---: |
| 0 | Keysight · ESP32 experimental | 2,929,688 | 59.99999 | 304.590990 |
| 1 | Keysight · ESP32 GPIO run | 2,929,688 | 59.99999 | 1,784.590811 |
| 2 | Keysight · nRF5340 sweep | 2,929,688 | 59.99999 | 123.380991 |
| 3 | PPK2 · ESP32-H2 | 3,838,464 | 38.38463 | 2,673.504954 |
| 4 | PPK2 · nRF52840 dongle | 2,689,376 | 26.89375 | 753.512928 |
| 5 | PPK2 · nRF5340 DK, 120 bytes | 3,749,984 | 37.49983 | 192.732365 |
| 6 | PPK2 · nRF5340 DK, 40 bytes | 4,209,088 | 42.09087 | 130.692645 |

The independent Python reader checks every timestamp against a uniform clock, 20.48 µs (48,828.125 Hz) for Keysight or 10 µs (100 kHz) for PPK2. Each value holds until the next sample. The last value has no known duration, so the reference uses the arithmetic mean of the first N−1 samples. The Go analyzer integrates timed intervals. Counts matched exactly. Durations agreed within 1e−10 s and sample intervals within 1e−6 µs. All means and pair differences agreed within 1e−8 µA. The largest mean discrepancy was below 0.000000000024 µA. Instrument accuracy remains unknown.

## Why all four pairs require review

Every comparison exited with code **3**. Both sides of every pair had a pulse group with fewer than three events and irregular pulse spacing. All files except 0 also had a group averaging fewer than two samples per pulse. [quality.csv](quality.csv) preserves every warning in CLI order, including those that apply to the pair as a whole. Its `scope` and [`code`](../WARNINGS.md) come from the analyzer. Use these fields for automation even if a warning is reworded.

| Before → after | Change (µA) | Additional warnings | Limit on firmware comparisons |
| --- | ---: | --- | --- |
| 0 → 1 | +1,479.999821 | None | The experimental and GPIO runs lack evidence of matched workloads. |
| 2 → 2 | 0 exactly | None | Reusing one file checks arithmetic. It gives no independent repeat or second build. |
| 3 → 4 | −1,919.992026 | A pulse touches the boundary of file 4. Durations differ by over 10%. | The boards differ. |
| 6 → 5 | +62.039719 | Durations differ by over 10%. | [Payloads differ during power sweeps](../FIELD-CHECK.md). |

File 2 contributes once to the sample total. None of the seven exports include a digital channel, even the run named GPIO. Pulse groups cannot establish how many operations the firmware completed. To compare builds, repeat the same workload on one board with matching capture settings and a way to verify completed work.

## How much time does one comparison take?

We timed only files **6 and 5**, a total of **7,959,072** PPK2 samples. Six pairs, both executables warmed up once, alternating which goes first. Wall time includes process launch, reading both files, event analysis, JSON serialization and collection of stdout. It excludes Python's JSON parsing, checksum and independent reference calculation.

| CLI | Median | Range |
| --- | ---: | ---: |
| [v0.7.0](https://github.com/snopshot26/coulombtrail/tree/v0.7.0) | 12.72 s | 10.99–18.48 s |
| [Parser revision](https://github.com/snopshot26/coulombtrail/tree/4bcd462) | 5.62 s | 4.17–7.65 s |

The parser revision finished sooner in all six pairs. The median paired time change was −57.63%. All twelve JSON outputs were byte-identical, including warnings. The new parser reads ordinary numeric fields directly from scanner buffers. Quoted records, long decimals and exponent notation keep their general parsing paths. These timings do not predict Keysight, browser or storage performance on another system.

These historical times predate structured warnings. Current reports include `warning_details` for affected pairs and have a different byte count. The audit requires a current CLI. The optional timing check verifies the v0.7.0 output against its recorded SHA-256 and the current output against its own audit SHA-256. It also compares all JSON fields shared with v0.7.0, excluding only the new details. Rerun before reporting performance for a new version.

## Reproduce on Linux

Use Go and Python 3.11+ from the repository root. The audit needs about 500 MiB for the verified data cache. Remove `--fetch` for an offline run after downloading once. Omit `--baseline` to generate only `audit.csv` and `quality.csv`. Use a new output directory each time.

```sh
git clone --depth 1 --branch v0.7.0 https://github.com/snopshot26/coulombtrail.git ../coulombtrail-070
(cd ../coulombtrail-070 && go build -trimpath -buildvcs=false -ldflags='-s -w' -o ../ct-old ./cmd/coulombtrail)
go build -trimpath -buildvcs=false -ldflags='-s -w' -o ../ct-current ./cmd/coulombtrail
python3 benchmarks/field.py ../ct-current ../captures ../results --fetch --baseline ../ct-old
```

Measured on Linux x86-64, Intel Core i7-9750H, Go 1.27.5. The process was pinned to a single logical CPU with `taskset -c 2` on a shared host. Other work ran concurrently. File cache state, CPU frequency and competing processes affect elapsed time. The results retain every timed pair.
