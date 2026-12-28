# Does the same pulse train survive import?

Four complete marker windows survive all four labelled CSV variants and a generated Joulescope JLS v2 recording. The small difference in total charge is explained by storing current as binary32 amperes. These controls test file conversion and arithmetic. They cannot establish instrument accuracy or GPIO alignment on a board.

| Source | Sample step | Elapsed interval (s) | Detected pulses | Complete operations | Active charge (µC) | Total charge (µC) |
| --- | ---: | --- | ---: | ---: | ---: | ---: |
| Synthetic CSV, s/A, ms/µA, us/mA or ns/nA | 125 µs | [0, 0.127875) | 4 | 4 | 9.3078125 | 9.6578125 |
| Synthetic JLS v2, F32 A and U1 | 125 µs | [0, 0.127875) | 4 | 4 | 9.30781284114346 | 9.65781284523359 |
| Synthetic 14585A, Channel 2, known s/A | 125 µs | [0, 0.127875) | 4 | unavailable | unavailable | 9.6578125 |
| Real Nordic PPK2, file 4, ms/uA | 10 µs | [0, 26.89375) | 38,227 | unavailable | unavailable | 20264.78829481 |
| Real 14585A, files 0–2, Channel 2 | units unconfirmed | rejected | unavailable | unavailable | unavailable | unavailable |

## Check the arithmetic

The generator writes 1,024 samples at 8 kHz. The level is 3.2 µA except for four 37-tick pulses at 503.125 µA. D0 follows these pulses wherever the format supports a marker. The [checker](check.py) compares each file with itself and checks both sides. Each marked journal must contain the following four half-open intervals in seconds per side.

| Start | End |
| ---: | ---: |
| 0.012625 | 0.017250 |
| 0.044625 | 0.049250 |
| 0.076625 | 0.081250 |
| 0.108625 | 0.113250 |

Each reading holds to the next timestamp. The last reading contributes no duration. For high and low currents H and L in µA the total is `(148 H + 875 L) / 8000` µC. Each marker includes the full `37 H / 8000` µC. Pulse windows report only the excess over L. Only the first pulse window of a group appears in JSON.

The JLS reference rounds each level independently to binary32 in amperes using Python's `struct`. Converting back gives 3.200000037395512 and 503.125018440187 µA. The resulting shift of about 3.45e−7 µC exceeds the numerical tolerance. The test compares each encoding against its own expected integral. Edge positions are exact on this sample grid. Transitions between samples remain unresolved.

The charge columns show reference values. Synthetic counts, flags and zero self-deltas must match exactly. Absolute tolerances are 1e−12 s for times, 1e−9 µs for the sample step, 1e−10 µA for mean current and 1e−10 µC for charge. For file 4 the [field reference](../field.py) checks all 2,689,376 timestamps and averages the first 2,689,375 readings. Tolerances there are 1e−10 s, 1e−6 µs, 1e−8 µA and 1e−8 µC respectively. The self-comparison returns **review** for [boundary, sparse, irregular and poorly resolved pulses](../quality.csv). The pulse count describes the default detector output. There is no digital channel or independent repetition.

## Reproduce

From a checkout with Go and a Python 3.12 virtual environment, run

```sh
go build -o coulombtrail ./cmd/coulombtrail
python -m pip install pyjls==0.19.4
python benchmarks/instruments/check.py --cli ./coulombtrail
```

For the field controls add `--cache ../captures` pointing to files 0, 1, 2 and 4 from the [OpenThread study](https://github.com/xaver-zak/openthread-sleepy-device-power-consumption/tree/a3daa2934e9096a821c4158ce92ae907c8236561). Use the local names and original paths in [captures.csv](../captures.csv). The checker verifies sizes and SHA-256 offline. The three real Keysight headers match the supported layout but omit units. The [seven-file audit](../README.md) assumes seconds and amperes. That assumption cannot confirm instrument settings. This check only inspects those headers and requires rejection without confirmation.

The checker exits 0 only if all selected controls match. A missing CSV current unit, a JLS digital channel starting one sample late, unconfirmed 14585A units, Channel 3 or a marker requested on the 14585A layout must each give exit 2 and empty stdout from the relevant command.

## Choose the input path

- Export Nordic captures to [CSV with units](../../USAGE.md#input) first. Native `.ppk2` files are unsupported.
- For JLS v2 use the [Python adapter](../../tools/jls_compare.py). The checker runs its converter before requesting the CLI journal. Current and optional U1 must share source, rate, sample offset and length. Matching metadata cannot detect a delayed physical edge with unchanged timestamps. The browser and Go CLI need CSV. JLS v1 is unsupported.
- Only use [`-keysight`](../../USAGE.md#compare-keysight-14585a-waveforms) after verifying seconds and amperes for both files. Only the single Channel 2 average-current export is supported. The generator knows its units by construction. Never infer work counts from the pulse groups alone.
