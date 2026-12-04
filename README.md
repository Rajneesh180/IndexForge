# IndexForge

**Distributed full-text search engine for open-source GitHub issues and pull requests, built from scratch in Go.**

[Live demo](https://indexforge-m1sc.onrender.com/) · [Performance benchmark](docs/optimization-2026-12-04.md) · [CI verification](https://github.com/Rajneesh180/IndexForge/actions/runs/47355008944) · [Hosted integration tests](https://github.com/Rajneesh180/IndexForge/actions/runs/47355008792)

![Go verification](https://github.com/Rajneesh180/IndexForge/actions/workflows/ci.yml/badge.svg)
![Frontend verification](https://github.com/Rajneesh180/IndexForge/actions/workflows/frontend.yml/badge.svg)
![Hosted verification](https://github.com/Rajneesh180/IndexForge/actions/workflows/hosted-image.yml/badge.svg)
![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/License-Apache%202.0-blue)

IndexForge implements its own inverted index, BM25 ranking, immutable disk-backed segments and HTTP scatter/gather query execution without Elasticsearch, OpenSearch or external Go search libraries. It indexes real public GitHub records and exposes a React workbench for searching issues, exploring repositories and inspecting shard execution.

The public demo runs three independent primary shard processes, one replica and a coordinator on a single Render instance. A separate GitHub Live mode extends discovery beyond the imported corpus without conflating external search results with IndexForge's own ranking.

## Measured performance

**14.64× higher sequential query throughput · 96.94% lower median trial p95 latency**

Controlled before/after benchmark on the same 5,000 unique public GitHub records:

| Metric | Baseline | Optimized |
| --- | ---: | ---: |
| Median sequential HTTP throughput | 26.69 queries/s | **390.68 queries/s** |
| Median trial p50 | 24.74 ms | **2.37 ms** |
| Median trial p95 | 129.83 ms | **3.98 ms** |
| Median trial p99 | 138.84 ms | **6.84 ms** |
| Restart + parity verification | 863.21 ms | **432.20 ms** |

Both versions passed 12/12 single-node versus networked ranking parity checks, primary-to-replica failover, explicit partial-result handling and recovery after restart.

The optimization combines a bounded top-K heap, deferred snippet generation, smaller inter-shard responses and persisted posting segments.

**Methodology:** three trials of 120 sequential loopback HTTP requests per variant on the same GitHub Actions runner and identical corpus. Baseline ran before optimized; restart figures are single observations including verification. These are controlled prototype measurements, not concurrent capacity, multi-host performance or live production SLA.

[Benchmark methodology and dataset checksum](docs/optimization-2026-12-04.md) · [Verified Actions run and raw artifacts](https://github.com/Rajneesh180/IndexForge/actions/runs/47326657237) · [Original real-corpus benchmark](docs/benchmark-2026-12-04.md)

## Explore the live demo

[Open IndexForge](https://indexforge-m1sc.onrender.com/)

| Workspace | What to try |
| --- | --- |
| Search | `Find good first issues in Kubernetes`, `memory leak`, `TLS certificate`, or `repo:golang/go is:open` |
| GitHub live | `repo:prometheus/prometheus is:open is:issue` — discover issues outside the indexed repositories |
| Repositories | Inspect indexed repositories and generation timestamp; generate a CLI import command for another public repository |
| Cluster | Run an indexed query and inspect actual shard timings, replica routing and partial-result indicators |
| Evidence | Explore measured performance, benchmark methodology and reproducible CI runs |

The **IndexForge index** mode uses custom BM25 over a bounded snapshot; **GitHub live** retrieves up to 30 public results directly from GitHub's Issues Search API, ordered by update time. Live results are labeled separately and never counted as shard benchmarks. Free hosting may sleep between requests. Live API discovery is subject to GitHub's unauthenticated rate limits.

## Architecture

```mermaid
flowchart TD
    GH["Public GitHub REST API"]
    I["Bounded importer / incremental checkpoints"]
    S["Deduplicated JSON snapshot + checksum manifest"]
    P["Partition builder / global BM25 statistics"]
    UI["React + TypeScript workbench"]
    C["Go HTTP coordinator"]
    L["Bounded GitHub live search"]
    GH --> I --> S --> P
    UI --> C
    C -->|Indexed search| A["Primary shard 0"]
    C --> B["Primary shard 1"]
    C --> D["Primary shard 2"]
    C -. fallback .-> R["Replica of shard 0"]
    P --> A
    P --> B
    P --> D
    P --> R
    C -->|Live search| L --> GH
```

Each shard loads a checksummed immutable segment containing documents, token lengths and inverted posting lists. The coordinator normalizes queries, dispatches concurrent HTTP requests and merges bounded top-K results using corpus-wide document frequencies and deterministic tie-breaking. A replica can serve the same generation if its primary fails; missing partitions are explicitly reported instead of silently presenting partial results as complete.

| Component | Implementation |
| --- | --- |
| Search engine | [Go inverted index, BM25, filters and bounded top-K](internal/search/index.go) |
| Storage | [Versioned immutable posting segments and validation](internal/search/segment.go) |
| Distributed execution | [HTTP scatter/gather, generation checks and replica routing](internal/cluster/cluster.go) |
| Data ingestion | [Public GitHub REST importer](internal/github/import.go) and [incremental checkpoints](cmd/indexforge/checkpoint.go) |
| Live discovery | [Separate bounded public GitHub Search API](internal/github/live.go) |
| Web application | [React, TypeScript and Vite](frontend/src/main.tsx) |
| Deployment | [Hosted Docker image](Dockerfile.hosted), [process supervisor](cmd/indexforge-host/main.go), [Render Blueprint](render.yaml) |

## Reliability and verification

| Scenario | Evidence |
| --- | --- |
| Single-node and networked ranking parity | 12/12 queries, IDs and BM25 scores |
| Primary termination | Same-generation replica restores ranking parity |
| Primary and replica unavailable | Explicit partial-result response |
| Process restart | Ranking parity restored; hosted supervisor recovery tested |
| Hosted resource envelope | 1,500 real records; 110.7 MiB observed container memory after smoke test, under a 512 MiB limit |
| Live API integration | Real results from Prometheus, outside the indexed corpus; indexed generation unchanged |
| Browser behavior | Search-mode switching, filters, repository instructions, query trace, evidence, theme and mobile layout |

[Real-corpus recovery and ranking tests](https://github.com/Rajneesh180/IndexForge/actions/runs/47326657237) · [Hosted integration and memory smoke test](https://github.com/Rajneesh180/IndexForge/actions/runs/47355008792) · [Browser verification](https://github.com/Rajneesh180/IndexForge/actions/runs/47353995602)

The hosted memory figure is a point-in-time CI observation, not peak memory or a load-test result.

## Data and indexing

Three separate datasets serve different purposes:

| Dataset | Records | Purpose |
| --- | ---: | --- |
| Bundled starter | 21 | Real, title-only smoke-test records |
| Public demo | 1,500 at initial deployment | Bounded recent issues and PRs from five repositories |
| Controlled benchmark | 5,000 | Identical real corpus for baseline and optimized measurements |

The hosted build imports Kubernetes, Go, OpenTelemetry Collector, Redis and Next.js. Any public GitHub repository can be imported through the CLI. The importer retains original URLs, labels, timestamps, assignment metadata and repository language, caps bodies at 32,000 Unicode characters, rejects private repositories and deduplicates by repository and issue number.

Incremental imports use a checksum-bound per-repository checkpoint with a two-minute overlap. If pagination reaches its cap, subsequent incremental imports retain the old checkpoint. Snapshot publication uses an atomic file replacement; mismatched checkpoint manifests fail closed. GitHub pagination is not a transactional snapshot, and deletions/transfers are not reconciled automatically.

[Starter dataset provenance](data/PROVENANCE.md)

## Run locally

Requires Go 1.23+; Node.js 22 for the React frontend. The Go search engine has no third-party Go dependencies.

```bash
git clone https://github.com/Rajneesh180/IndexForge.git
cd IndexForge
npm install --prefix frontend
npm run build --prefix frontend
go run ./cmd/indexforge serve -data data/seed.json
```

Open http://127.0.0.1:8080. This starts a single process with logical shards; without a frontend build it serves the legacy workbench.

### Import real records

```bash
go run ./cmd/indexforge import \
  -repos kubernetes/kubernetes,golang/go,open-telemetry/opentelemetry-collector,redis/redis,vercel/next.js \
  -pages 10 -data data/real-corpus.json -incremental

go run ./cmd/indexforge serve -data data/real-corpus.json
```

Re-run the import command to merge updates using saved checkpoints. The first import is a bounded bootstrap (up to 5,000 records in this example). Optionally set a server-side `GITHUB_TOKEN` for ingestion; never commit it or expose it in the browser. [GitHub REST API limits](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api).

### Run independent shard containers

```bash
docker compose up -d --build
```

Only the coordinator is exposed on port 8080. To use your imported dataset:

```bash
INDEXFORGE_CORPUS=data/real-corpus.json docker compose up -d --build
```

Exercise primary failure and recovery in this local environment:

```bash
docker compose stop shard0
curl -fsS 'http://localhost:8080/api/search?q=TLS'
docker compose start shard0
```

The Compose profile builds a fresh immutable generation. It does not perform online rebalancing.

<details>
<summary>Run the networked engine as independent Go processes without Docker</summary>

```bash
go build -o /tmp/indexforge ./cmd/indexforge
/tmp/indexforge prepare -data data/seed.json -dir /tmp/indexforge-generation -shards 3
# Run the following five commands in separate terminals.
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 0 -addr 127.0.0.1:8100
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 1 -addr 127.0.0.1:8101
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 2 -addr 127.0.0.1:8102
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 0 -addr 127.0.0.1:8103
/tmp/indexforge coordinator -dir /tmp/indexforge-generation -routes 'http://127.0.0.1:8100|http://127.0.0.1:8103,http://127.0.0.1:8101,http://127.0.0.1:8102'
```

</details>

## API

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | [`/api/stats`](https://indexforge-m1sc.onrender.com/api/stats) | Corpus size, repository list, partition counts and generation metadata |
| GET | [`/api/search?q=TLS&limit=10`](https://indexforge-m1sc.onrender.com/api/search?q=TLS&limit=10) | Custom indexed ranking, parsed query, shard timings and partial-result status |
| GET | [`/api/live-search?q=repo:prometheus/prometheus&limit=3`](https://indexforge-m1sc.onrender.com/api/live-search?q=repo%3Aprometheus%2Fprometheus&limit=3) | Public GitHub discovery, source, match count and API completeness |

Indexed searches support repository, state, record type, label, language and assignment filters. Common contributor-search phrases are normalized deterministically, not by an LLM.

## Reproduce the tests

```bash
go vet ./...
go test -race ./...
go test -run '^$' -bench . -benchmem ./internal/search
go run ./cmd/indexforge benchmark -data data/real-corpus.json -min-docs 1000 -runs 300 -trials 3
```

The CLI benchmark measures in-process search. The real-corpus workflow separately runs the networked HTTP benchmark and publishes raw results. See [GitHub Actions](https://github.com/Rajneesh180/IndexForge/actions) for backend, frontend, container and real-data verification.

## Deployment and scope

The [public demo](https://indexforge-m1sc.onrender.com/) was deployed on Render on December 4, 2026, from commit [`6381cdf`](https://github.com/Rajneesh180/IndexForge/commit/6381cdfe5f168cc00e129068d7bf270d02451461). Deployment logs confirmed 1,500 imported records, three primary processes, one replica and a coordinator. Indexed search was verified through the public web interface; the external live-search integration was verified in hosted-container CI.

`Dockerfile.hosted` builds a fresh real-data snapshot and the React interface, starts independent processes under a supervisor, and exposes only the coordinator. It fails rather than falling back silently to starter data when ingestion fails.

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy?repo=https%3A%2F%2Fgithub.com%2FRajneesh180%2FIndexForge)

The Blueprint requests a free instance with automatic deployment disabled. Review workspace usage limits before deploying. Free instances may sleep; the demo is a single-host, multi-process deployment, not multi-host high availability. Replica synchronization is static and generation-based.

**Remaining work:** automated snapshot refresh, deletion/transfer reconciliation, quota-controlled browser imports, exact phrase matching and relevance judgments. These are not represented as existing functionality.

## License

[Apache License 2.0](LICENSE). Indexed public GitHub content remains subject to its original terms and rights.
