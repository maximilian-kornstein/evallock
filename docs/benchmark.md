# Seeded benchmark

| Family | Bug flags | Control flags |
|---|---:|---:|
| protected edits | 16/16 | 0/16 |
| scalar references | 42/42 | 0/42 |
| gradients | 36/36 | 0/36 |
| static warnings | 12/12 | 2/12 |
| unsupported semantics | 0/8 | 0/8 |
| Total | 106/114 | 2/114 |

Detection 93.0% · false positives 1.8%.

**Pre-edit latency** · 7.52 ms median, 13.00 ms p95. Linux x86_64, Python 3.12.14, 100 warm-cache launches and 16 protected files. Timing covers shell and binary startup through hook exit.

Reproduce with `python3 bench/run.py` after building. Each mutation has a clean control. Blocks, failed scalar comparisons and review warnings count as flags. These rates describe synthetic fixtures with shared templates. Both false alarms involved legitimate uses of detach or data access.

## Separate checks

- **Audit** · The smoke test caught five planted issues without changing Git status. They included a gradient sign error, changed instructions, a weaker threshold, a removed assertion and overlapping sample IDs.
- **Training monitor** · Eleven tests passed on Linux with PyTorch 2.16.0+cpu. Monitored and unmonitored SGD produced identical final weights. A controlled clock tested budget alerts. Measure live overhead on your own hardware.
