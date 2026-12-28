# When does amplitude help?

[All 11 synthetic controls](results.csv) · [Generator and audit](audit.py) · [Grouping rules](../../USAGE.md#separate-pulses-with-similar-widths)

Two sources alternate at 10 and 30 µA above idle, each lasting four samples. Width alone puts all nine cross-source pairs together. Adding `-group-by-amplitude` separates all nine. Both runs report 867 µC. The same flag splits a single source as its level drifts. Use an independent marker to identify firmware operations. A clean `compared` status can still hide mixed sources.

| Control | Pair error | Width | Width + amplitude |
| --- | --- | ---: | ---: |
| Two widths, same level | False merges | 0/9 | 0/9 |
| Two levels, same width | False merges | 9/9 | 0/9 |
| Five low pulses and one high | False merges | 5/5 | 0/5 |
| Level rises from 10 to 15 µA above idle | False splits | 0/15 | 9/15 |
| Same pulses in reverse order | False splits | 0/15 | 8/15 |
| Width rises from 10 to 15 samples | False splits | 9/15 | 9/15 |
| Same widths in reverse order | False splits | 8/15 | 8/15 |

Order matters because group means update online. With amplitude enabled, rising levels form groups of three and three. Falling levels form groups of four and two. The smaller group triggers review because its period is unknown. The isolated high pulse in the sparse control does too.

## Repeat from the repository root

Use Python 3.11 or newer with the standard library.

```sh
go build -o coulombtrail ./cmd/coulombtrail
python3 benchmarks/families/audit.py --cli ./coulombtrail > observed.csv
diff -u benchmarks/families/results.csv observed.csv
```

Each trace starts with 100 idle samples at 1 µA. Pulses start 48 samples apart. The one-second step makes durations exact. For each prefix ending after a pulse slot, the CLI compares the file with itself. The audit checks a stable floor and 1.5 µA threshold and tracks which group's count increased by one, keyed by the first window start. The table shows final statuses. This tests grouping within a trace. Pairing across different recordings is outside this experiment.

- **False merges** count pairs of different labels assigned to the same group, out of all different-label pairs. **False splits** count same-label pairs assigned to different groups, out of all same-label pairs. Each unordered pair counts once. A zero denominator means the rate is undefined.
- **Detection losses** are separate. Two four-sample pulses overlapping by two samples produce one continuous detection. Six labels yield five detections, with only four isolated pulses scored. A 0.25 µA pulse above idle goes undetected, leaving four of five labels scored. Both modes retain the full current integral.
- **Group limit** uses fixed widths and rounded levels growing by a factor of 1.25, an artificial stress case. A single full report suffices here because counts and first windows establish either one group or all singletons. Width alone produces one group. With amplitude, 96 levels trigger review and 97 cause exit 2 without JSON. Empty result fields indicate rejection.
- **Charge** in `raw_uc` sums all left-held samples except the final endpoint, including idle. For every accepted prefix the audit checks both reported means times duration against this sum within 1e−10 µC absolute or 1e−12 relative. Means must agree exactly between modes whenever both return reports. The rejected row retains only the independent charge.
