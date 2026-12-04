package search

import (
	"container/heap"
	"encoding/json"
	"errors"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Document struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body,omitempty"`
	URL       string    `json:"url"`
	State     string    `json:"state,omitempty"`
	Kind      string    `json:"kind"`
	Labels    []string  `json:"labels,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	Assignees *[]string `json:"assignees,omitempty"`
	Language  string    `json:"language,omitempty"`
}

func (d Document) ID() string { return strings.ToLower(d.Repo) + "#" + strconv.Itoa(d.Number) }
func Tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

type shard struct {
	docs     map[string]Document
	lengths  map[string]int
	postings map[string]map[string]int
}
type Index struct {
	shards       []shard
	df           map[string]int
	count, total int
	repos        []string
}
type Hit struct {
	Document
	Score   float64 `json:"score"`
	Snippet string  `json:"snippet,omitempty"`
}
type Stats struct {
	Documents    int      `json:"documents"`
	Shards       []int    `json:"shards"`
	Repositories []string `json:"repositories"`
	Vocabulary   int      `json:"vocabulary"`
}

func Build(docs []Document, n int) (*Index, error) {
	if n < 1 || n > 64 {
		return nil, errors.New("shards must be 1–64")
	}
	x := &Index{shards: make([]shard, n), df: map[string]int{}}
	for i := range x.shards {
		x.shards[i] = shard{map[string]Document{}, map[string]int{}, map[string]map[string]int{}}
	}
	latest := map[string]Document{}
	repos := map[string]bool{}
	for _, d := range docs {
		d.Repo = strings.ToLower(strings.TrimSpace(d.Repo))
		if d.Number <= 0 || d.Repo == "" || d.Title == "" {
			return nil, errors.New("invalid document")
		}
		old, ok := latest[d.ID()]
		if !ok || !d.UpdatedAt.Before(old.UpdatedAt) {
			latest[d.ID()] = d
		}
	}
	for id, d := range latest {
		s := &x.shards[Partition(id, n)]
		s.docs[id] = d
		repos[d.Repo] = true
		// Title weighting by repeating its tokens. Labels are searchable as text too.
		tokens := Tokens(d.Title + " " + d.Title + " " + d.Title + " " + d.Body + " " + strings.Join(d.Labels, " "))
		s.lengths[id] = len(tokens)
		x.total += len(tokens)
		x.count++
		tf := map[string]int{}
		for _, t := range tokens {
			tf[t]++
		}
		for t, f := range tf {
			if s.postings[t] == nil {
				s.postings[t] = map[string]int{}
			}
			s.postings[t][id] = f
			x.df[t]++
		}
	}
	for r := range repos {
		x.repos = append(x.repos, r)
	}
	sort.Strings(x.repos)
	return x, nil
}
func (x *Index) Stats() Stats {
	s := Stats{Documents: x.count, Repositories: append([]string{}, x.repos...), Vocabulary: len(x.df)}
	for _, sh := range x.shards {
		s.Shards = append(s.Shards, len(sh.docs))
	}
	return s
}

func Partition(id string, n int) int {
	h := fnv.New32a()
	h.Write([]byte(id))
	return int(h.Sum32() % uint32(n))
}

type Corpus struct {
	Count int            `json:"count"`
	Total int            `json:"total"`
	DF    map[string]int `json:"df"`
	Repos []string       `json:"repos"`
}

func (x *Index) Corpus() Corpus {
	return Corpus{x.count, x.total, x.df, append([]string(nil), x.repos...)}
}
func (x *Index) Documents() []Document {
	out := []Document{}
	for _, s := range x.shards {
		for _, d := range s.docs {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

type Query struct{ Text, Repo, State, Kind, Label, Language, Assignment string }

func Parse(input string) Query {
	q := Query{}
	s := strings.TrimSpace(input)
	var words []string
	// Quoted qualifier values are accepted, including labels containing spaces.
	for len(s) > 0 {
		s = strings.TrimSpace(s)
		if s == "" {
			break
		}
		i := 0
		quoted := false
		for i < len(s) {
			if s[i] == '"' {
				quoted = !quoted
			}
			if !quoted && (s[i] == ' ' || s[i] == '\t') {
				break
			}
			i++
		}
		w := s[:i]
		s = s[i:]
		k, v, ok := strings.Cut(w, ":")
		v = strings.Trim(v, "\"")
		if ok && v != "" {
			switch strings.ToLower(k) {
			case "repo":
				q.Repo = v
				continue
			case "state":
				q.State = v
				continue
			case "is":
				if v == "open" || v == "closed" {
					q.State = v
					continue
				}
				if v == "issue" || v == "pr" {
					q.Kind = v
					continue
				}
			case "label":
				q.Label = v
				continue
			case "language":
				q.Language = v
				continue
			case "assignee":
				q.Assignment = v
				continue
			case "kind":
				q.Kind = v
				continue
			}
		}
		words = append(words, w)
	}
	q.Text = strings.Join(words, " ")
	return q
}
func (x *Index) Normalize(q Query) Query { return Normalize(q, x.repos) }
func Normalize(q Query, repos []string) Query {
	// Deterministic convenience syntax, not an LLM. Preserve explicit qualifiers.
	low := strings.ToLower(q.Text)
	if strings.Contains(low, "unassigned") && q.Assignment == "" {
		q.Assignment = "none"
		low = strings.ReplaceAll(low, "unassigned", "")
	}
	if strings.Contains(low, "open issues") && q.State == "" {
		q.State = "open"
		low = strings.ReplaceAll(low, "open issues", "issues")
	}
	if strings.Contains(low, "closed issues") && q.State == "" {
		q.State = "closed"
		low = strings.ReplaceAll(low, "closed issues", "issues")
	}
	if strings.Contains(low, "go projects") && q.Language == "" {
		q.Language = "Go"
		low = strings.ReplaceAll(low, "go projects", "")
	}

	if strings.Contains(low, "good first issue") && q.Label == "" {
		q.Label = "good first issue"
		if q.State == "" {
			q.State = "open"
		}
		if q.Kind == "" {
			q.Kind = "issue"
		}
		low = strings.ReplaceAll(low, "good first issues", "")
		low = strings.ReplaceAll(low, "good first issue", "")
	}
	if q.Repo == "" {
		for _, r := range repos {
			if strings.Contains(low, r) {
				q.Repo = r
				low = strings.ReplaceAll(low, r, "")
				break
			}
		}
		if q.Repo == "" {
			for _, r := range repos {
				_, name, _ := strings.Cut(r, "/")
				if name != "" {
					trimmed := strings.TrimSpace(low)
					suffix := "in " + name
					if strings.Contains(" "+trimmed+" ", " "+suffix+" ") {
						q.Repo = r
						low = strings.TrimSpace(strings.Replace(" "+trimmed+" ", " "+suffix+" ", " ", 1))
						break
					}
				}
			}
		}
	}
	if q.Label != "" || q.Repo != "" || q.Assignment != "" || q.Language != "" || q.State != "" {
		var kept []string
		for _, w := range Tokens(low) {
			switch w {
			case "find", "show", "me", "the", "in", "for", "issues", "issue", "about", "across", "related", "to":
			default:
				kept = append(kept, w)
			}
		}
		q.Text = strings.Join(kept, " ")
	}
	return q
}
func matches(d Document, q Query) bool {
	if q.Language != "" && !strings.EqualFold(q.Language, d.Language) {
		return false
	}
	if q.Assignment != "" {
		if d.Assignees == nil {
			return false
		}
		if q.Assignment == "none" {
			if len(*d.Assignees) > 0 {
				return false
			}
		} else {
			found := false
			for _, a := range *d.Assignees {
				if strings.EqualFold(a, q.Assignment) {
					found = true
				}
			}
			if !found {
				return false
			}
		}
	}

	if q.Repo != "" && !strings.EqualFold(q.Repo, d.Repo) {
		return false
	}
	if q.State != "" && !strings.EqualFold(q.State, d.State) {
		return false
	}
	if q.Kind != "" && !strings.EqualFold(q.Kind, d.Kind) {
		return false
	}
	if q.Label != "" {
		for _, l := range d.Labels {
			if strings.EqualFold(l, q.Label) {
				return true
			}
		}
		return false
	}
	return true
}
func Better(a, b Hit, filterOnly bool) bool {
	if filterOnly && !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.ID() < b.ID()
}
func (x *Index) Search(q Query, k int) []Hit { return x.SearchGlobal(x.Normalize(q), k, x.Corpus()) }
func (x *Index) SearchGlobal(q Query, k int, corpus Corpus) []Hit {
	if k < 1 || k > 100 {
		k = 20
	}
	terms := map[string]bool{}
	for _, t := range Tokens(q.Text) {
		terms[t] = true
	}
	ordered := make([]string, 0, len(terms))
	for t := range terms {
		ordered = append(ordered, t)
	}
	sort.Strings(ordered)
	avg := math.Max(1, float64(corpus.Total)/math.Max(1, float64(corpus.Count)))
	results := make([][]Hit, len(x.shards))
	var wg sync.WaitGroup
	for i := range x.shards {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := x.shards[i]
			scores := map[string]float64{}
			if len(terms) == 0 {
				for id := range s.docs {
					scores[id] = 0
				}
			}
			for _, t := range ordered {
				df := float64(corpus.DF[t])
				idf := math.Log(1 + (float64(corpus.Count)-df+0.5)/(df+0.5))
				for id, tf := range s.postings[t] {
					f := float64(tf)
					scores[id] += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(s.lengths[id])/avg))
				}
			}
			best := &topHits{hits: make([]Hit, 0, k), filterOnly: len(terms) == 0}
			for id, score := range scores {
				if d := s.docs[id]; matches(d, q) {
					best.add(Hit{Document: d, Score: score}, k)
				}
			}
			results[i] = best.hits
		}(i)
	}
	wg.Wait()
	out := []Hit{}
	for _, h := range results {
		out = append(out, h...)
	}
	sort.Slice(out, func(i, j int) bool { return Better(out[i], out[j], len(terms) == 0) })
	if len(out) > k {
		out = out[:k]
	}
	for i := range out {
		out[i].Snippet = Snippet(out[i].Body, q.Text)
	}
	return out
}

// A worst-first heap keeps only the best k matches. Better defines the
// same total order used by the coordinator, including stable ID tie-breaking.
type topHits struct {
	hits []Hit
	filterOnly bool
}
func (h topHits) Len() int { return len(h.hits) }
func (h topHits) Less(i, j int) bool { return Better(h.hits[j], h.hits[i], h.filterOnly) }
func (h topHits) Swap(i, j int) { h.hits[i], h.hits[j] = h.hits[j], h.hits[i] }
func (h *topHits) Push(x any) { h.hits = append(h.hits, x.(Hit)) }
func (h *topHits) Pop() any {
	i := len(h.hits)-1
	x := h.hits[i]
	h.hits[i] = Hit{}
	h.hits = h.hits[:i]
	return x
}
func (h *topHits) add(x Hit, k int) {
	if len(h.hits) < k {
		heap.Push(h, x)
	} else if Better(x, h.hits[0], h.filterOnly) {
		h.hits[0] = x
		heap.Fix(h, 0)
	}
}

func Load(path string) ([]Document, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	var d []Document
	e = json.Unmarshal(b, &d)
	return d, e
}

// Same-directory temp + fsync + atomic rename; the previous generation survives a failed write.
func Save(path string, docs []Document) error {
	if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".index-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = json.NewEncoder(f).Encode(docs); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	dir, e := os.Open(filepath.Dir(path))
	if e != nil {
		return e
	}
	defer dir.Close()
	return dir.Sync()
}

// Snippet returns a bounded plain-text excerpt; clients render it as text, never HTML.
func Snippet(body, query string) string {
	if body == "" {
		return ""
	}
	r := []rune(strings.Join(strings.Fields(body), " "))
	if len(r) <= 260 {
		return string(r)
	}
	lower := strings.ToLower(string(r))
	pos := -1
	for _, term := range Tokens(query) {
		if i := strings.Index(lower, term); i >= 0 && (pos < 0 || i < pos) {
			pos = i
		}
	}
	start := 0
	if pos >= 0 {
		start = len([]rune(lower[:pos])) - 65
		if start < 0 {
			start = 0
		}
		if start > len(r)-260 {
			start = len(r) - 260
		}
	}
	out := string(r[start : start+260])
	if start > 0 {
		out = "…" + out
	}
	if start+260 < len(r) {
		out += "…"
	}
	return out
}
