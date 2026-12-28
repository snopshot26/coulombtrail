# Why did the current rise, and when should I stop?

For a quick look at a spike or a clipped recording, zoom in on the instrument
plot. For a mean over a known interval, a short Python integration can be
enough. Use the CLI when you need to apply the same count and charge limits
to each pair and stop a build on a questionable recording.

Try both paths from a fresh checkout with Go 1.22+ and Python 3.11+.
No hardware or third-party Python packages are required. Run commands separately in an
interactive shell so you can inspect intentional nonzero exits. The
[Python check](first_check.py) reads CSVs directly and never runs the CLI.
Omit `--report` to calculate from the samples alone.

## A marked operation costs more

If you ran the README example, keep its original `demo/change.json` and skip
the first block. Otherwise, generate the two synthetic captures locally.
The example allows up to 0.5 µC extra per complete operation.

```sh
go build -o coulombtrail ./cmd/coulombtrail
./coulombtrail demo -out demo
./coulombtrail compare -marker D0 -expect-operations 20 -budget-uc 0.5 -json demo/change.json demo/before.csv demo/after.csv
```

Expect **fail (1)**. Check the result against the CSVs.

```sh
python3 benchmarks/first_check.py --demo demo --report demo/change.json
```

| Over 10 seconds | Before | After |
| --- | ---: | ---: |
| Complete D0 windows | 20 | 20 |
| Mean charge per window | 0.003 µC | 1.003 µC |
| Charge with D0 low | 109.94 µC | 109.94 µC |
| Mean current | 11 µA | 13 µA |

The [Python calculation](operations/reference.py) groups consecutive D0 highs
and sums current × elapsed seconds until each falling edge. For example, the
first window lasts from 300 to 301 ms. During that millisecond the reference
draws 3 µA and the candidate draws 1,003 µA. Across 20 windows the added charge is 20 µC, or
**+2 µA** averaged over the full ten seconds. Concurrent work would also
count inside the window.

Raise the expected count to 21 without changing the files.

```sh
./coulombtrail compare -marker D0 -expect-operations 21 -budget-uc 0.5 demo/before.csv demo/after.csv
```

Expect **review (3)** on both counts (`marker_count`), even though the charge
still exceeds the limit. Check your workload log, trigger and marker alignment.
This control changed the expectation alone. No operation disappeared from the files.

## Zero difference still needs review

Use the nRF52840 dongle recording from the [OpenThread power study](https://github.com/xaver-zak/openthread-sleepy-device-power-consumption/tree/a3daa2934e9096a821c4158ce92ae907c8236561).
Save the [original PPK2 CSV](https://raw.githubusercontent.com/xaver-zak/openthread-sleepy-device-power-consumption/a3daa2934e9096a821c4158ce92ae907c8236561/power_profiler_kit_II/nrf52840dongle/sed/nrf52840dongle-sed-power_sweep_120B_UDP_send-3_0V-VOUT.csv)
as `demo/4.csv`, or use file 4 from the [audit cache](README.md#reproduce-on-linux).
Keep the original line endings. Check the 44,776,568 bytes and
[SHA-256](captures.csv) before comparing.

```sh
python3 benchmarks/first_check.py --ppk2 demo/4.csv
```

The [Python reader](field.py) checks milliseconds, microamps and a uniform
10 µs step. Each sample holds until the next, so the last sample has no
weight. Expect **2,689,376 samples, 26.89375 s and 753.512928 µA**.
Use the same file on both sides to test arithmetic with a known zero change.

```sh
./coulombtrail compare -budget-ua 0 -json demo/nordic.json demo/4.csv demo/4.csv
```

Expect **review (3)** even with a zero delta. Both sides have a pulse at the
boundary, a group with just one pulse, irregular spacing and a group only
one sample wide on average. Record idle margins, more repetitions and a
higher sample rate. This file has no GPIO column. Asking for `-marker D0`
returns **input error (2)**. There is no second build or independent count
of completed operations here.

```sh
python3 benchmarks/first_check.py --ppk2 demo/4.csv --report demo/nordic.json
```

With `--report`, a checker exit of zero means the numbers and expected report status matched.
The CLI decision still stands. The checker requires exact counts, an exact zero
self-difference and absolute tolerances of 1e−8 µA or µC and 1e−10 s.
These tolerances test arithmetic. Calibration and channel alignment need
separate checks. For a real comparison, repeat the [same workload and setup](../examples/conditions/)
and verify the work independently. Keep reports local because they include
sample values and filenames.
