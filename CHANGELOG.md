# Changelog

## v0.8.0

A lower mean current can hide skipped work. With a GPIO marker, you can now [separate changes in operation rate from changes in charge per operation](USAGE.md#explain-the-change-in-mean-current). The report also accounts for clipped runs and time spent with the marker low. Inspect individual runs in HTML or the browser, or [export every run](USAGE.md#export-every-marker-run) with `compare -marker D0 -operations runs.csv`. The preview shows at most 22 runs per side.

### What the checks found

- In the [synthetic demo](benchmarks/FIRST-CHECK.md), both captures have 20 complete operations. An extra 1 µC each at two operations per second explains the full 2 µA rise. Expecting 21 operations instead gives **review**. [Labelled controls](benchmarks/operations/) check individual intervals and charge against an independent calculation.
- Across [seven public recordings](benchmarks/) with 23,275,976 samples, all seven means agreed with the Python reference within 1e−8 µA. [All four comparisons required review](benchmarks/quality.csv). None of the files has a digital channel. The tolerance checks arithmetic only. Instrument accuracy and any firmware savings remain unverified.
- [Synthetic streaming tests](benchmarks/stream/) reached 100 million rows. Both comparisons with journal encoding took longer at that size, even without disk writes. Interrupted CSV reads now preserve the read or cancellation error.

### Upgrade from v0.7.0

1. Keep the original captures, workload log, settings and earlier reports. Build from [this checkout](README.md) or, once [v0.8.0 is available](https://github.com/snopshot26/coulombtrail/releases/latest), verify its CLI ZIP against its `SHA256SUMS.txt` and unpack it in a fresh directory. For JLS use the adapter from the same checkout or the matching release’s `joulescope-tools.zip`. Use new report paths. The operations CSV requires an unused path on a filesystem supporting hard links.
2. Remove repeated flags from scripts and CI defaults. `compare`, `batch` and the JLS adapter now reject duplicates with **exit 2**. A later budget could previously override a stricter one. Confirm seconds and amperes against instrument settings before using [`-keysight`](USAGE.md#compare-keysight-14585a-waveforms).
3. For a firmware comparison, verify completed work independently. Set `-expect-operations` from the workload log and use [`compare -conditions`](examples/conditions/) to check the exact CSVs and declared setup. The browser and `batch` skip this setup check. A budget can pass with fewer operations. Marker charge includes concurrent activity.
4. Allow additional fields in [schema 1](USAGE.md#report-schema-and-go-api). Keep `warnings` and use [`warning_details`](WARNINGS.md) when present. [In CI](examples/firmware-ci/), **3** means review even when a limit is exceeded, **2** means discard any output, **1** means a failed budget and **0** can mean an ungated comparison. Check the status before accepting a pass.

### Roll back to v0.7.0

Download the [v0.7.0 archives and checksums](https://github.com/snopshot26/coulombtrail/releases/tag/v0.7.0). Verify and extract the matching CLI and any JLS tools into a separate `v0.7.0/` directory. Restore the previous scripts and report reader. Remove `-conditions`, `-operations` and `-keysight`. Use only inputs supported by that version. Keep duplicate flags out of old scripts too.

For the preserved demo pair, run this from the parent directory with a fresh output name. Expect **fail (1)**.

```sh
./v0.7.0/coulombtrail compare -marker D0 -expect-operations 20 -budget-uc 0.5 -json rollback.json demo/before.csv demo/after.csv
```

Recheck setup and warnings manually before resuming automation. The old CLI cannot enforce the conditions file or produce the operation journal.
