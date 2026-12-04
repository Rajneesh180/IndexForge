// Package cluster implements immutable-generation shard deployment and HTTP scatter/gather.
package cluster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"indexforge/internal/search"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Manifest struct {
	Generation string        `json:"generation"`
	Corpus     search.Corpus `json:"corpus"`
	Counts     []int         `json:"counts"`
	Checksums  []string      `json:"checksums"`
	CorpusSHA  string        `json:"corpus_sha256"`
	PreparedAt time.Time     `json:"prepared_at"`
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// Prepare publishes a complete new directory in one rename. Existing generations are never overwritten.
func Prepare(source, dir string, n int) (Manifest, error) {
	var m Manifest
	if n < 1 || n > 16 {
		return m, fmt.Errorf("shard count must be 1–16")
	}
	raw, e := os.ReadFile(source)
	if e != nil {
		return m, e
	}
	var docs []search.Document
	if e = json.Unmarshal(raw, &docs); e != nil {
		return m, e
	}
	x, e := search.Build(docs, n)
	if e != nil {
		return m, e
	}
	m.Corpus = x.Corpus()
	if m.Corpus.Count == 0 {
		return m, fmt.Errorf("empty corpus")
	}
	m.CorpusSHA = digest(raw)
	m.PreparedAt = time.Now().UTC()
	m.Counts = make([]int, n)
	m.Checksums = make([]string, n)
	if _, e = os.Stat(dir); !os.IsNotExist(e) {
		return m, fmt.Errorf("generation directory already exists or is inaccessible")
	}
	if e = os.MkdirAll(filepath.Dir(dir), 0755); e != nil {
		return m, e
	}
	tmp, e := os.MkdirTemp(filepath.Dir(dir), ".generation-")
	if e != nil {
		return m, e
	}
	defer os.RemoveAll(tmp)
	for i,count := range x.Stats().Shards {
		b, err := x.MarshalSegment(i)
		if err != nil { return m,err }
		f, err := os.Create(filepath.Join(tmp,fmt.Sprintf("shard-%d.json",i)))
		if err != nil { return m,err }
		if _,err = f.Write(b);err==nil {err=f.Sync()}
		closeErr:=f.Close()
		if err!=nil {return m,err}
		if closeErr!=nil {return m,closeErr}
		m.Checksums[i]=digest(b)
		m.Counts[i]=count
	}
	// Flush the directory entries before publishing the immutable generation.
	td, err := os.Open(tmp)
	if err != nil {return m,err}
	err=td.Sync()
	td.Close()
	if err!=nil {return m,err}
	identity, _ := json.Marshal(m)
	m.Generation = digest(identity)
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return m, e
	}
	f, e := os.Create(filepath.Join(tmp, "manifest.json"))
	if e != nil {
		return m, e
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return m, e
	}
	if ce != nil {
		return m, ce
	}
	td, e = os.Open(tmp)
	if e != nil {return m,e}
	e=td.Sync()
	td.Close()
	if e!=nil {return m,e}
	if e = os.Rename(tmp, dir); e != nil {
		return m, e
	}
	parent, e := os.Open(filepath.Dir(dir))
	if e != nil {
		return m, e
	}
	defer parent.Close()
	return m, parent.Sync()
}
func LoadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil {
		return m, e
	}
	e = json.Unmarshal(b, &m)
	if e != nil {
		return m, e
	}
	g := m.Generation
	m.Generation = ""
	identity, _ := json.Marshal(m)
	m.Generation = g
	if digest(identity) != g || len(m.Counts) == 0 || len(m.Counts) != len(m.Checksums) || m.Corpus.Count < 1 {
		return m, fmt.Errorf("invalid manifest")
	}
	return m, nil
}
func LoadShard(dir string, id int) (Manifest, *search.Index, error) {
	m, e := LoadManifest(dir)
	if e != nil {
		return m, nil, e
	}
	if id < 0 || id >= len(m.Counts) {
		return m, nil, fmt.Errorf("invalid shard id")
	}
	b, e := os.ReadFile(filepath.Join(dir, fmt.Sprintf("shard-%d.json", id)))
	if e != nil {
		return m, nil, e
	}
	if digest(b) != m.Checksums[id] {
		return m, nil, fmt.Errorf("shard checksum mismatch")
	}
	x,e:=search.LoadSegment(b)
	if e!=nil {return m,nil,e}
	for _,v:=range x.Documents() {
		if search.Partition(v.ID(),len(m.Counts))!=id {
			return m,nil,fmt.Errorf("wrong partition")
		}
	}
	if x.Stats().Documents!=m.Counts[id] {return m,nil,fmt.Errorf("shard count mismatch")}
	return m, x, e
}

type Request struct {
	Generation string       `json:"generation"`
	Query      search.Query `json:"query"`
	Limit      int          `json:"limit"`
}
type Reply struct {
	Generation string       `json:"generation"`
	Shard      int          `json:"shard"`
	Hits       []search.Hit `json:"hits"`
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}
func ShardHandler(m Manifest, id int, x *search.Index) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"generation": m.Generation, "shard": id, "documents": m.Counts[id]})
	})
	mux.HandleFunc("POST /search", func(w http.ResponseWriter, r *http.Request) {
		var q Request
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if e := d.Decode(&q); e != nil || q.Limit < 1 || q.Limit > 100 || len(q.Query.Text) > 512 {
			http.Error(w, "invalid query", 400)
			return
		}
		if q.Generation != m.Generation {
			http.Error(w, "generation mismatch", 409)
			return
		}
		hits := x.SearchGlobal(q.Query, q.Limit, m.Corpus)
		for i := range hits {
			hits[i].Body = "" // Only excerpts cross the network.
		}
		write(w, Reply{m.Generation, id, hits})
	})
	return mux
}

type Route struct {
	Primary  string   `json:"primary"`
	Replicas []string `json:"replicas"`
}
type Coordinator struct {
	Manifest Manifest
	Routes   []Route
	Timeout  time.Duration
	Client   *http.Client
}
type ShardStatus struct {
	ID        int     `json:"id"`
	Endpoint  string  `json:"endpoint,omitempty"`
	Replica   bool    `json:"replica"`
	Error     string  `json:"error,omitempty"`
	ElapsedMS float64 `json:"elapsed_ms"`
}
type Result struct {
	Hits       []search.Hit  `json:"hits"`
	Query      search.Query  `json:"query"`
	ElapsedMS  float64       `json:"elapsed_ms"`
	Generation string        `json:"generation"`
	Partial    bool          `json:"partial"`
	Shards     []ShardStatus `json:"shards"`
}

func (c *Coordinator) Search(ctx context.Context, input string, k int) Result {
	start := time.Now()
	q := search.Normalize(search.Parse(input), c.Manifest.Corpus.Repos)
	out := Result{Hits: []search.Hit{}, Query: q, Generation: c.Manifest.Generation, Shards: make([]ShardStatus, len(c.Routes))}
	type response struct {
		status ShardStatus
		hits   []search.Hit
	}
	ch := make(chan response, len(c.Routes))
	payload, _ := json.Marshal(Request{c.Manifest.Generation, q, k})
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 500 * time.Millisecond
	}
	for i, route := range c.Routes {
		go func(id int, route Route) {
			st := ShardStatus{ID: id}
			begin := time.Now()
			for j, endpoint := range append([]string{route.Primary}, route.Replicas...) {
				if endpoint == "" {
					continue
				}
				attempt, cancel := context.WithTimeout(ctx, timeout)
				req, e := http.NewRequestWithContext(attempt, "POST", strings.TrimRight(endpoint, "/")+"/search", bytes.NewReader(payload))
				var result Reply
				if e == nil {
					req.Header.Set("Content-Type", "application/json")
					var res *http.Response
					res, e = client.Do(req)
					if e == nil {
						if res.StatusCode != 200 {
							e = fmt.Errorf("HTTP %d", res.StatusCode)
						} else {
							e = json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&result)
						}
						res.Body.Close()
					}
				}
				cancel()
				if e == nil && (result.Generation != c.Manifest.Generation || result.Shard != id || len(result.Hits) > k) {
					e = fmt.Errorf("invalid shard reply")
				}
				if e == nil {
					st.Error = ""
					st.Endpoint = endpoint
					st.Replica = j > 0
					st.ElapsedMS = float64(time.Since(begin).Nanoseconds()) / 1e6
					ch <- response{st, result.Hits}
					return
				}
				st.Error = e.Error()
				if ctx.Err() != nil {
					break
				}
			}
			if st.Error == "" {
				st.Error = "no available shard"
			}
			st.ElapsedMS = float64(time.Since(begin).Nanoseconds()) / 1e6
			ch <- response{st, nil}
		}(i, route)
	}
	for range c.Routes {
		r := <-ch
		out.Shards[r.status.ID] = r.status
		if r.status.Endpoint == "" {
			out.Partial = true
		}
		out.Hits = append(out.Hits, r.hits...)
	}
	sort.Slice(out.Hits, func(i, j int) bool { return search.Better(out.Hits[i], out.Hits[j], len(search.Tokens(q.Text)) == 0) })
	if len(out.Hits) > k {
		out.Hits = out.Hits[:k]
	}
	out.ElapsedMS = float64(time.Since(start).Nanoseconds()) / 1e6
	return out
}
func (c *Coordinator) Stats() map[string]any {
	return map[string]any{"documents": c.Manifest.Corpus.Count, "repositories": c.Manifest.Corpus.Repos, "shards": c.Manifest.Counts, "vocabulary": len(c.Manifest.Corpus.DF), "generation": c.Manifest.Generation, "mode": "networked", "prepared_at": c.Manifest.PreparedAt}
}
