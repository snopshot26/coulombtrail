# Long captures and the optional operation journal

The [raw trials](runs.jsonl) measure two scans of each input through `CompareStreamsContext` on Linux. Both synthetic modes detect marker runs and build the same bounded report preview. Turning the journal on also checks every event and runs the CLI's buffered CSV encoder. A counting writer discards the bytes. This measures generation, analysis, validation and encoding. Disk writes, atomic publication and browser memory are outside this test.

## Repeat the experiment

Use Linux, Go and Python 3.11+ from the repository root. The first command needs no capture files. For the second command, prepare the [seven verified recordings](../README.md#reproduce-on-linux) in `../captures` and use a fresh result directory. Choose CPUs available on your system.

```sh
GOMAXPROCS=2 taskset -c 1,2,3 python3 benchmarks/stream/run.py . ../stream-check
GOMAXPROCS=2 taskset -c 1,2,3 python3 benchmarks/stream/run.py ../captures ../stream-full --full
```

[run.py](run.py) builds a CLI and a Go test executable. A temporary build overlay places [the probe](probe_test.go) in the CLI package for access to its actual `writeOperation` function. The working tree stays unchanged. The runner checks for 16 MiB free before each trial after building. Allow additional space for Go's build cache and binaries. No large synthetic file is written.

### Field recordings

The full run checks all file hashes and 523,608,983 bytes before timing, warming the filesystem cache. One comparison per pair in order 0→1, 2→2, 3→4, 6→5 covers 23,275,976 unique samples. The CLI must refuse files 0–2 without explicit units. For the arithmetic check we apply the [original audit's](../audit.csv) conditional interpretation of seconds and amperes to Keysight Channel 2. Those units are unconfirmed. Nordic PPK2 files 3–6 state their units. All four comparisons must return `review`. None has a marker channel, so there is no field journal.

The checks require exact counts and a zero self-difference, with absolute tolerances of 1e−8 µA for means and differences, 1e−10 s for durations and 1e−6 µs for sample spacing. Agreement says nothing about calibration or firmware efficiency.

### Synthetic control

The left input contains N samples at integer seconds from 0 to N−1. A repeating 16-sample cycle draws 5 µA with D0 high on phases 4 through 7, and 1 µA with D0 low elsewhere. The last sample has no weight. For k = N/16, expect k complete runs, 20 µC each, 12k−1 µC at rest and **2N−1 µC** overall. The mean tolerance is 1e−12 µA. Counts, run boundaries, durations and integer charge sums must match exactly.

The right input always has 160 samples and 10 runs. Mismatched durations deliberately trigger `review`. The synthetic input rewinds on each scan and retains at most one unfinished row. Integer seconds keep all charge sums exactly representable. This artificial clock exercises one pulse family with regular sampling. It does not model a field acquisition rate.

One 100,000-row warm-up per mode precedes the 10 million and 100 million row series. Each size uses two pairs, off→on then on→off, each trial in a fresh process. Report hashes must match across all four trials at that size. The prespecified synthetic memory check requires a peak below 128 MiB at the final snapshot. Two pairs describe these runs only.

### Reading the data

- `command_ns` includes launch, synthesis or file opening, both passes, report hashing, checks and process exit. `samples_s` divides both sides' sample counts by this wall time, counting each side once. `AnalyzeNS` covers the comparison and optional buffered output including flush.
- `Before` and `After` follow the sides of the comparison. Completed comparisons have two pass records per side. Canceled trials stop during the selected left pass, leaving `After` null. Passes start at rewind and end before the next rewind or after return. First passes include reservoir processing. The final pass includes comparison finalization and flush. `InputBytes` counts bytes read in that pass.
- `AllocBytes` and `Mallocs` are process-wide Go runtime counter differences, including probe work. `HeapEnd` is allocated heap in bytes at the boundary, including objects awaiting collection. It is neither a peak nor a retained-heap estimate. The top-level allocation interval includes setup outside the pass boundaries.
- Linux `getrusage` reports cumulative high-water RSS in KiB at each pass boundary (`MaxRSSKiB`) and after report hashing (`PeakRSSKiB`). The maximum can include memory used during process launch before exec. It is never reset between passes.
- Successful `Events` and `ChargeUC` are per-side complete counts and sums, also checked against every sink callback when enabled. `CSVBytes` includes the header and both sides. `exit` is the probe exit code. A correctly identified `review` passes the test.
- `CancelNS` measures time from synchronous cancellation inside the first read that reaches 64 KiB of the selected left pass to library return. Three trials per mode and pass use 100,000 rows each. The probe requires a cancellation error and no report. Counts and bytes already streamed are tentative. This does not measure blocked reads, slow sinks, OS signals or browser cancellation.

## Interrupted records

The [earlier run](pre-fix.jsonl) on revision `c65d7e6` stopped at the first cancellation. The Go scanner returned a partial row after the interrupted read. The parser reported a field count error at line 7857 and hid the cancellation. No time was recorded for the failed trial. The corrected parser checks for a read error before handling a token, including during the Keysight header. Malformed rows at normal EOF still produce format errors. The full series was restarted from the first pair with the fix in place.

## Observed on one host

The results below use the corrected parser (SHA-256 of `csv.go` is `c0df0b4c4555fbce6c01d5e20ecdb4a3715d77af6aeae8106343ec78b16dade0`), Go 1.27.5, Python 3.14.6 and Linux 7.1.5 x86-64 on an Intel Core i7-9750H. CPU affinity was 1,2,3 with GOMAXPROCS=2. Other work ran on the shared host. [The data](runs.jsonl) retain all trials in execution order, omitting the local free-space counter.

All four field pairs returned `review` and reproduced the reference means. Command times in order were 11.66, 11.29, 6.36 and 7.43 seconds. The self-comparison returned exactly zero difference.

In the synthetic runs the preview stayed at 31 entries. At 100 million rows the long input contributed 6,250,000 complete runs and 199,999,999 µC overall. One scan of that input read 1,288,888,913 bytes. Including the short side, the full journal encoded 400,105,955 bytes.

Each cell lists pair one followed by pair two. The order within pair two was reversed. Allocated MB are cumulative decimal megabytes.

| Left samples | CSV | Command seconds | Million samples/s | Allocated MB | Allocations |
|---|---|---:|---:|---:|---:|
| 10M | off | 9.40 / 9.11 | 1.063 / 1.097 | 45.250 / 45.256 | 625,277 / 625,284 |
| 10M | on | 8.76 / 9.58 | 1.141 / 1.044 | 45.378 / 45.378 | 626,265 / 626,265 |
| 100M | off | 114.41 / 96.51 | 0.874 / 1.036 | 405.256 / 405.256 | 6,250,292 / 6,250,287 |
| 100M | on | 124.35 / 118.66 | 0.804 / 0.843 | 406.111 / 406.111 | 6,261,480 / 6,261,483 |

The journal changed command time by −6.8% and +5.1% at 10M, then +8.7% and +23.0% at 100M. Those differences include event checks and variation in host load. Every completed comparison reproduced its pre-fix report hash. The 12 cancellation trials returned in 45.7–206.5 µs with no report.

At 100M the long input's heap snapshots were 2.58–2.64 MB after the first pass and 1.81–1.95 MB after the second. Cumulative allocation rose with the event count in both modes. Every trial reported a process high-water mark of 22,072 KiB. A separate launch control confirmed that Python memory before exec can dominate this reading. Sampling the Go process's `VmHWM` in `/proc/<pid>/status` every 250 ms gave observed maxima of 14,068, 12,564, 11,896 and 11,856 KiB for the four 100M trials in execution order. Sampling can miss a late peak. The 128 MiB threshold is an observation check, with no hard cap imposed.
