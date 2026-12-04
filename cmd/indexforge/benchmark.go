package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"indexforge/internal/search"
	"log"
	"os"
	"reflect"
	"runtime"
	"sort"
	"time"
)

// Benchmark only a supplied, unmodified corpus. It never generates or duplicates documents.
func benchmark(args []string) {
	f := flag.NewFlagSet("benchmark", flag.ExitOnError)
	path := f.String("data", "data/index.json", "real GitHub corpus JSON")
	runs := f.Int("runs", 100, "query iterations per trial")
	trials := f.Int("trials", 3, "number of trials")
	n := f.Int("shards", 4, "logical shards")
	minDocs := f.Int("min-docs", 1000, "minimum unique records required for this benchmark")
	f.Parse(args)
	if *runs < 1 || *runs > 100000 || *trials < 1 || *trials > 20 || *minDocs < 1 {
		log.Fatal("invalid benchmark options")
	}
	bytes, err := os.ReadFile(*path)
	if err != nil {
		log.Fatal(err)
	}
	var docs []search.Document
	if err = json.Unmarshal(bytes, &docs); err != nil {
		log.Fatal(err)
	}
	started := time.Now()
	x, err := search.Build(docs, *n)
	if err != nil {
		log.Fatal(err)
	}
	buildMS := float64(time.Since(started).Nanoseconds()) / 1e6
	stats := x.Stats()
	if stats.Documents < *minDocs {
		log.Fatalf("need at least %d real unique documents, found %d", *minDocs, stats.Documents)
	}
	one, err := search.Build(docs, 1)
	if err != nil {
		log.Fatal(err)
	}
	queries := []string{"TLS certificate", "memory leak", "runtime panic", "retry timeout", "good first issues in kubernetes", "cache performance", "is:open repo:golang/go", "is:pr"}
	for _, q := range queries {
		if !reflect.DeepEqual(one.Search(search.Parse(q), 10), x.Search(search.Parse(q), 10)) {
			log.Fatalf("shard ranking parity failed for %q", q)
		}
	}
	type trial struct {
		Number     int     `json:"trial"`
		Queries    int     `json:"queries"`
		Throughput float64 `json:"sequential_queries_per_second"`
		P50        float64 `json:"p50_ms"`
		P95        float64 `json:"p95_ms"`
		P99        float64 `json:"p99_ms"`
	}
	samples := []trial{}
	for t := 1; t <= *trials; t++ {
		for _, q := range queries {
			x.Search(search.Parse(q), 10)
		}
		elapsed := make([]float64, 0, *runs)
		total := time.Now()
		for i := 0; i < *runs; i++ {
			q := search.Parse(queries[i%len(queries)])
			start := time.Now()
			x.Search(q, 10)
			elapsed = append(elapsed, float64(time.Since(start).Nanoseconds())/1e6)
		}
		seconds := time.Since(total).Seconds()
		sort.Float64s(elapsed)
		pct := func(p int) float64 { return elapsed[(p*len(elapsed)+99)/100-1] }
		samples = append(samples, trial{t, *runs, float64(*runs) / seconds, pct(50), pct(95), pct(99)})
	}
	sum := sha256.Sum256(bytes)
	report := map[string]any{"corpus_sha256": hex.EncodeToString(sum[:]), "corpus": stats, "build_ms": buildMS, "queries": queries, "shard_parity": true, "trials": samples, "go_version": runtime.Version(), "os": runtime.GOOS, "architecture": runtime.GOARCH, "gomaxprocs": runtime.GOMAXPROCS(0), "measured_at": time.Now().UTC(), "scope": "in-process sequential queries; no network, replication, or production traffic"}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err = enc.Encode(report); err != nil {
		log.Fatal(fmt.Errorf("report: %w", err))
	}
}
