# Verified real-corpus benchmark — 2026-12-04

[GitHub Actions run 47323524857](https://github.com/Rajneesh180/IndexForge/actions/runs/47323524857) · [tested commit](https://github.com/Rajneesh180/IndexForge/commit/754714c2c04c59d2410cc1fdf857d2e864af57ca)

- 5,000 unique public GitHub records fetched via the REST API, partition counts 1,666 / 1,673 / 1,661.
- Corpus SHA-256: `5db81096cb88fc1c4c5972a74d3607f00a4dba63b518bbc9417d80c32ab54452`.
- 12/12 query ranking parity with the single-node baseline, comparing IDs and BM25 scores.
- Primary termination → replica parity; primary + replica termination → explicit partial results; restart → parity restored. All passed.
- Restart and 12-query parity verification: 698.27 ms.

| Trial | Requests | p50 ms | p95 ms | p99 ms | Sequential HTTP queries/s |
|---|---:|---:|---:|---:|---:|
| 1 | 120 | 23.43 | 113.40 | 122.70 | 30.06 |
| 2 | 120 | 18.92 | 117.66 | 124.78 | 30.90 |
| 3 | 120 | 22.11 | 112.64 | 125.37 | 31.18 |

Scope: independent processes over loopback HTTP on one GitHub-hosted CI runner; not production multi-host performance. Medians of trial percentiles are not pooled percentiles. No distributed speedup, production capacity or SLA is claimed.
