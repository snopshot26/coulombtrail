# Joulescope reference inputs

These two small gzip files contain synthetic JLS v2 data from the official
pyjls 0.19.4 writer. Each holds 100,000 readings at 10 kHz. The marker is high
for 20 samples in each 1,000. The current is 3 µA at rest and rises by 500 µA
in the first recording or 1,000 µA in the second. The marker crosses a read
block boundary.

To generate equivalent signals, call `generate(path, extra=0)` and
`generate(path, extra=500)` from [test_jls_compare.py](../test_jls_compare.py).
The writer can interleave blocks differently between runs. The distribution
uses these fixed bytes, checks the clock and compares every sample and marker
bit against the expected waveform before creating the ZIP. The adapter tests
also write fresh recordings to exercise the actual writer and reader.
