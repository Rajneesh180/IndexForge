# IndexForge

A distributed full-text search engine in Go for public GitHub issues and pull requests. A single-process baseline and a networked multi-process prototype are implemented. Independent processes and Docker cluster behavior are verified in CI; no multi-host production deployment is claimed.

## Real data
The bundled 21-record, title-only snapshot is sourced from public GitHub issues across four repositories. It is a starter smoke-test dataset, not a representative benchmark. See [provenance](data/PROVENANCE.md). The importer fetches official GitHub REST API records, rejects private repositories, retains original URLs, labels, timestamps and assignees when available, and deduplicates by repository and issue number. Bodies are capped at 32,000 Unicode characters. The snapshot is committed atomically after a successful import; a companion manifest records provenance and checksum. Use `-incremental` on repeated imports to maintain per-repository checkpoints in the checksum-bound manifest. The first run bootstraps a bounded latest-record window; it does not claim full historical coverage. Later runs use a two-minute overlap and retain the old checkpoint if a page cap is reached; increase `-pages` to complete the interval. Timestamp-based GitHub pagination is not a transactional snapshot, and deletions/transfers are not reconciled. A mismatched manifest and snapshot fail closed; restore matching files or re-bootstrap with a normal import.

## Run
Go 1.23 or newer, with no external Go dependencies.
```sh
go run ./cmd/indexforge serve -data data/seed.json
```
Open http://127.0.0.1:8080. Example: `good first issues in Kubernetes`, `TLS certificate`, `repo:golang/go is:open`.

To fetch a bounded real corpus from five public repositories (up to 5,000 records, not a guaranteed count), run:
```sh
go run ./cmd/indexforge import -repos kubernetes/kubernetes,golang/go,open-telemetry/opentelemetry-collector,redis/redis,vercel/next.js -pages 10 -data data/real-corpus.json
```
An optional GITHUB_TOKEN increases API budget; never expose it in the browser or repository. The example requests up to 55 API calls. Rate limit responses stop the importer with diagnostic headers. [Official rate-limit documentation](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api).

## Networked prototype
```sh
go build -o /tmp/indexforge ./cmd/indexforge
/tmp/indexforge prepare -data data/seed.json -dir /tmp/indexforge-generation -shards 3
# Separate processes:
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 0 -addr 127.0.0.1:8100
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 1 -addr 127.0.0.1:8101
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 2 -addr 127.0.0.1:8102
/tmp/indexforge shard -dir /tmp/indexforge-generation -id 0 -addr 127.0.0.1:8103
/tmp/indexforge coordinator -dir /tmp/indexforge-generation -routes 'http://127.0.0.1:8100|http://127.0.0.1:8103,http://127.0.0.1:8101,http://127.0.0.1:8102'
```
Immutable generation directories contain checksummed document partitions and corpus-wide BM25 statistics. Versioned on-disk segments persist documents, token lengths and inverted posting lists. Shards validate checksums, posting references and frequency totals on startup without retokenizing bodies. Generations created before segment format v1 must be regenerated. The coordinator fans out HTTP queries, merges results and tries configured same-generation replicas. Missing partitions are reported explicitly. Replication is static snapshot replication, not an online consensus system.

### Local container cluster

Run `docker compose up -d --build` to build one immutable generation and start three shard containers, a replica and the coordinator. Only the coordinator exposes a local port (8080). To use imported records, first import to `data/index.json` and run `INDEXFORGE_CORPUS=data/index.json docker compose up -d --build`. A new image rebuilds the generation; this is not online rebalancing. Stop and restart a shard using `docker compose stop shard0` and `docker compose start shard0`. Container verification uses the small starter dataset; the separate real-corpus workflow measures networked behavior on imported records.

## Verification

[Original measurements](docs/benchmark-2026-12-04.md) · [Controlled optimization benchmark on 5,000 real GitHub records](docs/optimization-2026-12-04.md).
```sh
go vet ./...
go test -race ./...
go run ./cmd/indexforge benchmark -data data/real-corpus.json -min-docs 1000 -runs 300 -trials 3
```
The benchmark measures sequential in-process queries and compares single versus logical-shard ranking; it is not network throughput. The real-corpus workflow fetches actual records and publishes separate in-process and networked-process benchmark reports. Networked tests on the small local starter dataset are smoke checks only.

## Frontend and next milestones
A React + TypeScript + Vite application is now implemented. Build it with `npm install --prefix frontend && npm run build --prefix frontend` before building the Go binary; assets are embedded and served from the same origin. Without a frontend build, Go serves the legacy workbench. The browser verification workflow exercises search, repository management instructions, query trace, evidence, dark mode and mobile layout. Public import is intentionally CLI-only. The separate GitHub live search mode uses a bounded public Issues Search API request (up to 30 results, unauthenticated, per-process quota gate) and sorts by update time. GitHub results are not BM25 scores and do not populate shard measurements. The design target separates Search, Repositories, Cluster and Evidence. Show the parsed filters, source-linked results, unknown metadata and snapshot freshness; expose actual shard timing and partial-result warnings. Do not substitute simulated metrics for measured values. The browser suite and networked benchmark have passed in CI. Remaining: public deployment, deletion reconciliation, online replica synchronization and relevance judgments.

## Hosted demonstration (deployment profile)

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy?repo=https%3A%2F%2Fgithub.com%2FRajneesh180%2FIndexForge)

Review the Blueprint before approving: it must create only the new `indexforge` free web service, using `Dockerfile.hosted`. Confirm the workspace has sufficient free hours and build/bandwidth allowances and that no billable resources are selected. Do not change existing services. Once deployed, verify `/api/stats`, `/api/search?q=TLS`, and `/api/live-search?q=repo%3Aprometheus%2Fprometheus%20is%3Aopen%20is%3Aissue&limit=3`. Live search uses GitHub's unauthenticated public API and may be rate limited.

`Dockerfile.hosted` builds the React interface and imports up to 1,500 actual public GitHub records from five repositories during the image build. It prepares a checksummed generation and starts three independent shard processes, one replica and the public coordinator in a single container. A supervisor restarts exited child processes. The indexed snapshot is fixed at build time; no unauthenticated live ingestion or failure controls are exposed. No private repository is accessed.

`render.yaml` explicitly selects the free compute plan and disables automatic deploys. Render's free instance hours are shared across services in a workspace; confirm available quota before creating a service, particularly if CommerceFlow is hosted there. The profile is a single-host demonstration, not multi-host high availability. Free hosting can sleep or exhaust its quota. The image verification workflow uses a 512 MiB memory limit and 0.5 CPU, not a guarantee of performance on Render's smaller free CPU allocation. The hosted image fails its build rather than silently substituting the starter snapshot if the API import fails.

To run locally: `DOCKER_BUILDKIT=1 docker build -f Dockerfile.hosted -t indexforge-hosted . && docker run --rm -p 8080:8080 --memory=512m indexforge-hosted`. A GitHub API token can be provided as a BuildKit secret, not a build argument or committed file. [Hosted image CI](https://github.com/Rajneesh180/IndexForge/actions/runs/47328960131) verified 1,500 records, 25,892 vocabulary terms, three responding shards, and 109.9 MiB container memory at the post-query observation (512 MiB configured limit). This is a smoke-test measurement, not peak memory or a load-test claim. Public deployment is not yet verified.

## License

IndexForge source code is licensed under Apache-2.0. Indexed GitHub records remain subject to their respective original terms and rights.
