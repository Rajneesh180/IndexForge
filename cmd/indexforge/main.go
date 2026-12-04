package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io/fs"
	"fmt"
	"indexforge/internal/cluster"
	"indexforge/internal/github"
	"indexforge/internal/search"
	"indexforge/web"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: indexforge import|serve|benchmark|prepare|shard|coordinator")
	}
	switch os.Args[1] {
	case "import":
		f := flag.NewFlagSet("import", flag.ExitOnError)
		repos := f.String("repos", "", "comma separated owner/repo names")
		path := f.String("data", "data/index.json", "snapshot file")
		pages := f.Int("pages", 1, "pages per repository (100 items each)")
		since := f.String("since", "", "RFC3339 update cutoff, optional")
		incremental := f.Bool("incremental", false, "resume per-repository update checkpoints")
		f.Parse(os.Args[2:])
		if *repos == "" {
			log.Fatal("-repos required")
		}
		if *incremental && *since != "" { log.Fatal("-incremental and -since are mutually exclusive") }
		existing, e := search.Load(*path)
		if e != nil && !os.IsNotExist(e) {
			log.Fatal(e)
		}
		checkpoints := map[string]string{}
		if *incremental {
			previous, readErr := os.ReadFile(*path)
			if readErr != nil && !os.IsNotExist(readErr) {log.Fatal(readErr)}
			sum := sha256.Sum256(previous)
			checkpoints, e = loadCheckpoints(*path+".manifest.json",hex.EncodeToString(sum[:]))
			if e!=nil {log.Fatal(e)}
		}
		completeness := map[string]bool{}
		merged := map[string]search.Document{}
		for _, d := range existing {
			merged[d.ID()] = d
		}
		c := github.Client{Token: os.Getenv("GITHUB_TOKEN")}
		for _, repo := range strings.Split(*repos, ",") {
			repo = strings.ToLower(strings.TrimSpace(repo))
			cutoff := *since
			if *incremental {cutoff=checkpoints[repo]}
			started:=time.Now().UTC()
			docs, complete, e := c.FetchWithStatus(context.Background(), repo, *pages, cutoff)
			if e != nil {
				log.Fatal(e)
			}
			for _, d := range docs {
				if old, ok := merged[d.ID()]; !ok || !d.UpdatedAt.Before(old.UpdatedAt) {
					merged[d.ID()] = d
				}
			}
			completeness[repo]=complete
			if *incremental {
				checkpoints[repo]=nextCheckpoint(cutoff,complete,started)
				if cutoff!="" && !complete {log.Printf("%s: update page cap reached; checkpoint unchanged; increase -pages",repo)}
			}
			log.Printf("fetched %d records from %s (complete traversal: %t)", len(docs), repo,complete)
		}
		docs := make([]search.Document, 0, len(merged))
		for _, d := range merged {
			docs = append(docs, d)
		}
		sort.Slice(docs, func(i, j int) bool { return docs[i].ID() < docs[j].ID() })
		if _, e = search.Build(docs, 1); e != nil {
			log.Fatal(e)
		}
		if e = search.Save(*path, docs); e != nil {
			log.Fatal(e)
		}
		raw, e := os.ReadFile(*path)
		if e != nil {
			log.Fatal(e)
		}
		sum := sha256.Sum256(raw)
		manifest := map[string]any{"source": "GitHub REST API /repos/{owner}/{repo}/issues", "fetched_at": time.Now().UTC(), "requested_repositories": strings.Split(*repos, ","), "pages_per_repository_cap": *pages, "since": *since, "unique_records": len(docs), "snapshot_sha256": hex.EncodeToString(sum[:]), "merged_existing_records": len(existing), "body_cap_unicode_characters": 32000, "complete_traversal_by_repo":completeness, "checkpoints":checkpoints, "incremental":*incremental}
		mf, e := json.MarshalIndent(manifest, "", "  ")
		if e != nil {
			log.Fatal(e)
		}
		if e = writeManifest(*path+".manifest.json", append(mf, '\n')); e != nil {
			log.Fatal(e)
		}
		log.Printf("saved %d unique records", len(docs))
	case "prepare":
		f := flag.NewFlagSet("prepare", flag.ExitOnError)
		src := f.String("data", "data/seed.json", "source snapshot")
		dir := f.String("dir", "data/generation", "new generation directory")
		n := f.Int("shards", 3, "independent shards")
		f.Parse(os.Args[2:])
		m, e := cluster.Prepare(*src, *dir, *n)
		if e != nil {
			log.Fatal(e)
		}
		log.Printf("prepared %d documents across %d shards: %s", m.Corpus.Count, len(m.Counts), m.Generation)
	case "shard":
		f := flag.NewFlagSet("shard", flag.ExitOnError)
		dir := f.String("dir", "data/generation", "generation directory")
		id := f.Int("id", 0, "shard id")
		addr := f.String("addr", "127.0.0.1:8100", "listen address")
		f.Parse(os.Args[2:])
		m, x, e := cluster.LoadShard(*dir, *id)
		if e != nil {
			log.Fatal(e)
		}
		serveHTTP(*addr, cluster.ShardHandler(m, *id, x))
	case "coordinator":
		f := flag.NewFlagSet("coordinator", flag.ExitOnError)
		dir := f.String("dir", "data/generation", "generation directory")
		routes := f.String("routes", "http://127.0.0.1:8100,http://127.0.0.1:8101,http://127.0.0.1:8102", "comma-separated shards; pipe separates primary and replicas")
		addr := f.String("addr", "127.0.0.1:8080", "listen address")
		timeout := f.Duration("timeout", 500*time.Millisecond, "per node timeout")
		f.Parse(os.Args[2:])
		m, e := cluster.LoadManifest(*dir)
		if e != nil {
			log.Fatal(e)
		}
		c := &cluster.Coordinator{Manifest: m, Timeout: *timeout}
		for _, route := range strings.Split(*routes, ",") {
			p := strings.Split(route, "|")
			if len(p) > 4 {
				log.Fatal("at most three replicas")
			}
			for _, v := range p {
				if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
					log.Fatal("invalid route")
				}
			}
			c.Routes = append(c.Routes, cluster.Route{Primary: p[0], Replicas: p[1:]})
		}
		if len(c.Routes) != len(m.Counts) {
			log.Fatal("route count must match manifest")
		}
		if *timeout < time.Millisecond || *timeout > 2*time.Second {
			log.Fatal("timeout must be 1ms–2s")
		}
		serveHTTP(*addr, webHandler(func() any { return c.Stats() }, func(ctx context.Context, input string, k int) map[string]any {
			res := c.Search(ctx, input, k)
			for i := range res.Hits {
				res.Hits[i].Body = ""
			}
			return map[string]any{"hits": res.Hits, "query": res.Query, "elapsed_ms": res.ElapsedMS, "partial": res.Partial, "shards": res.Shards, "generation": res.Generation}
		}, func(ctx context.Context, input string, k int) (any,error) {
			return github.SearchIssues(ctx,input,k,m.Corpus.Repos)
		}))
	case "benchmark":
		benchmark(os.Args[2:])
	case "serve":
		f := flag.NewFlagSet("serve", flag.ExitOnError)
		path := f.String("data", "data/seed.json", "snapshot file")
		n := f.Int("shards", 4, "logical shards")
		addr := f.String("addr", "127.0.0.1:8080", "listen address")
		f.Parse(os.Args[2:])
		docs, e := search.Load(*path)
		if e != nil {
			log.Fatal(e)
		}
		x, e := search.Build(docs, *n)
		if e != nil {
			log.Fatal(e)
		}
		log.Printf("loaded %d records", x.Stats().Documents)
		serveHTTP(*addr, handler(x))
	default:
		log.Fatal("unknown command")
	}
}
func serveHTTP(addr string, h http.Handler) {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}
func handler(x *search.Index) http.Handler {
	return webHandler(func() any { return x.Stats() }, func(ctx context.Context, input string, k int) map[string]any {
		q := x.Normalize(search.Parse(input))
		start := time.Now()
		hits := x.SearchGlobal(q, k, x.Corpus())
		elapsed := float64(time.Since(start).Nanoseconds()) / 1e6
		for i := range hits {
			hits[i].Body = ""
		}
		return map[string]any{"hits": hits, "query": q, "elapsed_ms": elapsed, "partial": false}
	}, func(ctx context.Context, input string, k int) (any,error) {
		return github.SearchIssues(ctx,input,k,x.Corpus().Repos)
	}))
}

type liveSearchGate struct {
	mu sync.Mutex
	start time.Time
	count int
}
var publicLiveGate liveSearchGate
func (g *liveSearchGate) allow(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.start.IsZero() || now.Sub(g.start)>=time.Minute || now.Before(g.start) {g.start=now;g.count=0}
	if g.count>=8 {return false}
	g.count++
	return true
}

func webHandler(stats func() any, query func(context.Context, string, int) map[string]any, live func(context.Context,string,int)(any,error)) http.Handler {
	m := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(v)
	}
	m.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) { write(w, stats()) })
	m.HandleFunc("GET /api/live-search", func(w http.ResponseWriter,r *http.Request) {
		input:=r.URL.Query().Get("q")
		if len(input)>512 {http.Error(w,"query exceeds 512 bytes",http.StatusBadRequest);return}
		k:=30
		if v:=r.URL.Query().Get("limit");v!="" {
			var err error
			k,err=strconv.Atoi(v)
			if err!=nil || k<1 || k>30 {http.Error(w,"live result limit must be 1–30",http.StatusBadRequest);return}
		}
		if live==nil {http.Error(w,"live search unavailable",http.StatusServiceUnavailable);return}
		if !publicLiveGate.allow(time.Now()) {w.Header().Set("Retry-After","60");http.Error(w,"Live search is temporarily rate limited. Try again in a minute.",http.StatusTooManyRequests);return}
		ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second)
		defer cancel()
		result,err:=live(ctx,input,k)
		if err!=nil {
			status:=http.StatusBadGateway
			if strings.Contains(err.Error(),"query") || strings.Contains(err.Error(),"repository") || strings.Contains(err.Error(),"assignee") || strings.Contains(err.Error(),"language") || strings.Contains(err.Error(),"state") {status=http.StatusBadRequest}
			if strings.Contains(err.Error(),"GitHub 403") || strings.Contains(err.Error(),"GitHub 429") {status=http.StatusServiceUnavailable;w.Header().Set("Retry-After","60")}
			if ctx.Err()!=nil {status=http.StatusGatewayTimeout}
			http.Error(w,err.Error(),status);return
		}
		write(w,result)
	})

	m.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		input := r.URL.Query().Get("q")
		if len(input) > 512 {
			http.Error(w, "query exceeds 512 bytes", 400)
			return
		}
		k := 20
		if v := r.URL.Query().Get("limit"); v != "" {
			var e error
			k, e = strconv.Atoi(v)
			if e != nil || k < 1 || k > 100 {
				http.Error(w, "limit must be 1–100", 400)
				return
			}
		}
		write(w, query(r.Context(), input, k))
	})
	ui, uiErr := fs.Sub(web.Files, "ui")
	_, builtErr := web.Files.ReadFile("ui/index.html")
	built := uiErr == nil && builtErr == nil
	if built {
		m.Handle("GET /assets/", http.FileServer(http.FS(ui)))
	}
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		entry := "index.html"
		if built {
			entry = "ui/index.html"
		}
		b, e := web.Files.ReadFile(entry)
		if e != nil {
			http.Error(w, "unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, string(b))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		policy := "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'"
		if built {
			policy = "default-src 'self'; style-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'"
		}
		w.Header().Set("Content-Security-Policy", policy)
		m.ServeHTTP(w, r)
	})
}
