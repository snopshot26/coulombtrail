# Seven current recordings, two instrument formats

Long recordings are expensive to convert and easy to mislabel. CoulombTrail reads the original CSVs from [this OpenThread power study](https://github.com/xaver-zak/openthread-sleepy-device-power-consumption/tree/a3daa2934e9096a821c4158ce92ae907c8236561). The [manifest](captures.csv) lists every CSV at that revision and pins the SHA-256 of each file. The seven inputs contain **23,275,976 samples** in 523,608,983 bytes. No source captures are bundled here.

[Run the audit](field.py) · [Reference and CLI results](audit.csv) · [Every timed run](times.csv) · [Compare your own recordings](https://snopshot26.github.io/coulombtrail/)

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

The independent Python reader checks every timestamp against a uniform 20.48 µs or 10 µs clock. Each value holds until the next sample. The last value has no known duration, so the reference uses the arithmetic mean of the first N−1 samples. The Go analyzer integrates timed intervals. All seven sample counts and durations matched within the [audit tolerances](field.py). The largest mean discrepancy was below 0.000000000024 µA. This checks numerical agreement, **not instrument accuracy**.

All four comparisons returned **review** with quality warnings. The script pairs 0 with 1 and 3 with 4 to exercise ingestion. It pairs 2 with itself to check for zero drift and counts that recording once. The devices and test conditions vary. None of the pairings establish a firmware regression. The [40 vs 120 byte analysis](../FIELD-CHECK.md) explains the unequal durations and power sweeps for 6 and 5.

## How much time does one comparison take?

We timed only files **6 and 5**, a total of **7,959,072** PPK2 samples. Six pairs, both executables warmed up once, alternating which goes first. Wall time includes process launch, reading both files, event analysis, JSON serialization and collection of stdout. It excludes Python's JSON parsing, checksum and independent reference calculation.

| CLI | Median | Range |
| --- | ---: | ---: |
| [v0.7.0](https://github.com/snopshot26/coulombtrail/tree/v0.7.0) | 12.72 s | 10.99–18.48 s |
| Current checkout | 5.62 s | 4.17–7.65 s |

Current code finished sooner in all six pairs. The median paired time change was −57.63%. All twelve JSON outputs were byte-identical, including warnings. The new parser reads ordinary numeric fields directly from scanner buffers. Quoted records, long decimals and exponent notation keep their general parsing paths. These timings do not predict Keysight, browser or storage performance on another system.

## Reproduce on Linux

Use Go and Python 3.11+ from the repository root. The audit needs about 500 MiB for the verified data cache. Remove `--fetch` for an offline run after downloading once. Omit `--baseline` to check numerical results alone. Use a new output directory each time.

```sh
git clone --depth 1 --branch v0.7.0 https://github.com/snopshot26/coulombtrail.git ../coulombtrail-070
(cd ../coulombtrail-070 && go build -trimpath -buildvcs=false -ldflags='-s -w' -o ../ct-old ./cmd/coulombtrail)
go build -trimpath -buildvcs=false -ldflags='-s -w' -o ../ct-current ./cmd/coulombtrail
python3 benchmarks/field.py ../ct-current ../captures ../results --fetch --baseline ../ct-old
```

Measured on Linux x86-64, Intel Core i7-9750H, Go 1.27.5. The process was pinned to a single logical CPU with `taskset -c 2` on a shared host. Other work ran concurrently. File cache state, CPU frequency and competing processes affect elapsed time. The results retain every timed pair.
