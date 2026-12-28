# What is one complete operation worth?

[Raw synthetic signals](signals.json) · [Exact interval reference](reference.py) · [Expected results](expected.csv)

Each row in the input gives a case, decimal timestamps in milliseconds, currents in microamps, marker levels at those timestamps and the expected outcome. A dash represents a missing marker. `NA` represents a missing current. The last current is deliberately extreme in some cases. It contributes no charge.

To check the table, run `python3 benchmarks/operations/reference.py` from the checkout or extracted CLI folder with Python 3.11 or newer. To check the Go summaries too, run

```sh
# Source checkout only. Skip the build for an extracted CLI.
go build -o coulombtrail ./cmd/coulombtrail
python3 benchmarks/operations/reference.py --cli ./coulombtrail
```

The calculation uses rational arithmetic on the decimal input. Each interval carries the previous current and level. Adjacent high rows form one event. The interval column lists elapsed start and end in seconds, charge in µC and a completeness bit. An event at the left boundary has no observed rising edge. A high final sample has no observed falling edge, even if its gross duration is zero. Incomplete events contribute to the high-level integral and stay out of per-operation statistics. Low and high charge sum exactly to the full left-hold integral. The first of equal maxima wins.

For `two-tied`, 8 µA over 2 ms and 16 µA over 1 ms each contribute 0.016 µC. The low intervals add 0.007 µC. For `always-high` the table leaves the mean and maximum blank. In `zero-charge` both are measured zeros.

These are short controls. The CLI must require review on all 13 valid inputs and issue an input error for each of the five invalid inputs. The reference rejects the deliberate fourfold gap. The comparison uses an absolute tolerance of 1e−10 in seconds or µC for numerical output and checks missing values explicitly. The [seven field recordings](../README.md) have no GPIO labels and cannot validate this event list.

Run `python3 benchmarks/operations/check_journal.py --cli ./coulombtrail` to compare different signals on the two sides. This checks each CSV row, separates complete, clipped and low charge, and verifies the [mean current breakdown](../../USAGE.md#explain-the-change-in-mean-current) against both change orders using rational arithmetic. The same absolute tolerance applies in µA and Hz. Use `go test -run CurrentChange ./...` for longer synthetic controls including missed work and overlapping pulses.
