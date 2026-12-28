# Independent check on Nordic Power Profiler Kit II exports

I compared two public recordings from the [OpenThread Sleepy End Device dataset](https://github.com/xaver-zak/openthread-sleepy-device-power-consumption/tree/a3daa2934e9096a821c4158ce92ae907c8236561). The nRF5340 development kit sends UDP packets with different payloads. The files are maintained by the dataset author.

| Payload | Samples | Duration | Mean current |
| --- | ---: | ---: | ---: |
| 40 bytes | 4,209,088 | 42.09087 s | 130.692645 µA |
| 120 bytes | 3,749,984 | 37.49983 s | 192.732365 µA |

**Result — review required.** The measured difference is +62.039719 µA. Durations differ by more than 10%, event spacing varies and some pulses are poorly resolved. The recordings cover power sweeps. This pair cannot isolate the effect of payload size or establish a firmware regression.

## Reproduce the result

Download the [40-byte CSV](https://raw.githubusercontent.com/xaver-zak/openthread-sleepy-device-power-consumption/a3daa2934e9096a821c4158ce92ae907c8236561/power_profiler_kit_II/nrf5340dk/sed/nrf5340dk-sed-power_sweep_40B_UDP_send.csv) and the [120-byte CSV](https://raw.githubusercontent.com/xaver-zak/openthread-sleepy-device-power-consumption/a3daa2934e9096a821c4158ce92ae907c8236561/power_profiler_kit_II/nrf5340dk/sed/nrf5340dk-sed-power_sweep_120B_UDP_send.csv) as `40.csv` and `120.csv`. The two files total about 125 MB. Keep the original bytes and line endings. From a checkout with Go and Python 3.11+ run

```sh
# Skip this build step when running from the extracted CLI ZIP.
go build -o coulombtrail ./cmd/coulombtrail
python3 tools/check_ppk2.py ./coulombtrail 40.csv 120.csv
```

The checker verifies file hashes, checks every timestamp against the 100 kHz clock and independently computes the arithmetic mean of the samples with a following interval. It compares both values and the delta to the Go report within 0.00000001 µA. That tolerance tests arithmetic agreement. Instrument accuracy is a separate question.

To see event groups, [open the analyzer](https://snopshot26.github.io/coulombtrail/) and compare the same CSVs in that order. The CLI also supports `-html comparison.html` for local review. Expect exit code 3. The calculation check does not verify the inferred identity of any pulse.

## Verify marked windows independently

The original files contain no digital channels. For an arithmetic check, [check_markers.py](tools/check_markers.py) adds an artificial D0 signal to temporary copies. Every second, starting at 100 ms, it marks 25 ms of measured current. The pulses have no known relationship to the firmware. Allow about 141 MB of temporary disk space.

```sh
python3 tools/check_markers.py ./coulombtrail 40.csv 120.csv
```

The reference sums integer nanoamps separately inside and outside those windows. Each sample with a successor represents 10 µs. It checks the counts, durations, charge totals, per-window means and difference against the CLI. In a local run, the WebAssembly worker and native engine returned identical JSON for the marked files.

| File | Complete windows | Charge inside | Mean per window |
| --- | ---: | ---: | ---: |
| 40.csv | 42 | 135.45307641 µC | 3.22507325 µC |
| 120.csv | 38 | 181.92606812 µC | 4.78752811 µC |

The checker also verifies the start, end and gross charge of each file’s highest-charge marked window. The first recording peaks at 18.55688378 µC from 24.100 to 24.125 s. The second peaks at 30.25543560 µC from 29.100 to 29.125 s.

The verdict remains **review**. A test with a physical GPIO trace is still needed to check alignment between the firmware and the current samples.
