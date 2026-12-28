# Acting on a review

`compare` and `batch` exit **3** when a recording needs review, even if a budget is exceeded. Resolve acquisition issues and check that both runs did the same work before drawing conclusions about firmware. A warning-free trace alone cannot establish that.

For example, [recordings 3 and 4](benchmarks/README.md#why-all-four-pairs-require-review) differ in duration by 29.94%. Their boards also differ. Match the board, workload and capture window before repeating the experiment. Increasing the sample rate can resolve their narrow pulses but cannot fix the window mismatch.

## Read a warning

The CLI preserves each original message. The following line identifies the scope, code, measured value, acceptable range and next action. In schema 1 JSON, `warning_details[i]` explains `warnings[i]` on a comparison or a batch pair. For example, a two-sample recording could produce this detail.

```json
{
  "code": "few_samples",
  "scope": "before",
  "metric": "trace length",
  "measured": 2,
  "rule": ">=",
  "expected": 100,
  "unit": "samples",
  "action": "Extend the recording to include multiple workload cycles."
}
```

Use `status` for the verdict and `code` and `scope` for automation. Display text can change. Scopes are `before`, `after` and `pair`. The rule describes the **acceptable** relation of `measured` to `expected` in the same `unit`. Values can round at a boundary. Keep the reported verdict. A zero is a measurement. Older reports and reports without warnings omit `warning_details`. Readers should tolerate new fields and codes.

## Timing and capture quality

| Code | Evidence and acceptable range | What to check |
| --- | --- | --- |
| `few_samples` | At least 100 samples | Include more workload cycles. |
| `sample_jitter` | Largest deviation from median spacing at most 20% | Check clock stability and timestamp precision. Larger gaps can cause an input error. |
| `pulse_boundary` | Zero endpoints above the current threshold | Include idle time at both ends. The last observation can flag a clipped pulse even when it adds no charge. |
| `pulse_duty` | At most 35% of elapsed time above threshold | Check the estimated current floor against a known idle interval. |
| `duration_mismatch` | Recording durations within 10% | Use the same trigger and workload window. |
| `interval_mismatch` | Median sample intervals within 10% | Match sampling rate and export settings. |

Both pair checks divide the absolute difference by the larger measurement. Details include the original `before` and `after` values with `pair_unit` of seconds or microseconds.

## Pulse groups

Each code reports the worst affected group per trace. Different warnings can refer to different groups. A pulse group alone does not identify a firmware operation.

| Code | Evidence and acceptable range | What to check |
| --- | --- | --- |
| `sparse_group` | At least three pulses in the smallest group | Record more repetitions before estimating a period. |
| `irregular_spacing` | At least 80% of sampled spacings within 10% of the median in each group with three or more pulses | Inspect for mixed sources using amplitude grouping or a marker. Up to 1,024 spacings are sampled per group. |
| `narrow_pulse` | Mean width at least 1.9 median sample intervals in each group | Increase the sample rate. The original message rounds this cutoff to two samples. |

## Active-high marker

| Code | Evidence and acceptable range | What to check |
| --- | --- | --- |
| `marker_incomplete` | Zero incomplete operations | Start and stop with the marker low. |
| `marker_no_complete` | At least one complete operation | Verify the digital channel and capture both edges. |
| `marker_count` | Complete operation count equals `-expect-operations` | Compare edges with the workload log. Look for skipped or repeated work. |
| `marker_duration_unchecked` | Zero unchecked durations | Re-export edge timestamps with at most 128 characters and exponents from −512 to 512. |
| `marker_too_short` | Shortest complete operation at least `-min-operation-us` | Inspect glitches and early completion. |
| `marker_too_long` | Longest complete operation at most `-max-operation-us` | Check missing edges, merged runs and stalls. |

Duration bounds allow 1 fs for formatting. The analyzer checks exact decimal edges before displaying rounded microseconds. An unchecked duration stays outside the reported extremes. See [usage and acquisition checks](USAGE.md).
