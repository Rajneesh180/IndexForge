# Optimized engine benchmark — 2026-12-04

[Verified GitHub Actions run 47326657237](https://github.com/Rajneesh180/IndexForge/actions/runs/47326657237)
 
Compared pinned baseline `754714c2c04c59d2410cc1fdf857d2e864af57ca` with optimized engine `ad2dcf2c0afcde86c0ea86e896134220f489d86a`. Both used the same 5,000 real GitHub records and CI runner. Corpus SHA-256: `d8221253bfd7997303e5655604ad0711f73137964f021e8d41edbc5c54746808`. Partition sizes: 1664, 1675, 1661.

| Metric | Baseline | Optimized |
|---|---:|---:|
| Median sequential HTTP queries/s | 26.69 | 390.68 |
| Median trial p50 (ms) | 24.74 | 2.37 |
| Median trial p95 (ms) | 129.83 | 3.98 |
| Median trial p99 (ms) | 138.84 | 6.84 |
| Restart + parity verification (ms) | 863.21 | 432.20 |

14.64x median sequential throughput, 96.94% lower median trial p95. Each variant: 3 trials of 120 sequential loopback HTTP queries. Both passed 12-query single-node ranking parity, primary failover, explicit partial results and restart recovery. Median trial percentiles are not pooled percentiles; restart measurements are single observations and include query verification. Baseline executed before optimized; this is not a randomized trial, multi-host result, or production SLA. The workflow artifacts contain the raw reports and provenance manifest.

Changes: bounded top-K heap, deferred excerpt generation, smaller inter-shard replies, persistent posting segments. No synthetic or duplicated records were used in the performance corpus.
