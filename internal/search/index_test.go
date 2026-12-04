package search

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Tiny unit-test fixtures only; never included in a demo or benchmark corpus.
func fixture() []Document {
	return []Document{{Repo: "kubernetes/kubernetes", Number: 1, Title: "TLS certificate rotation", Kind: "issue", State: "open", Labels: []string{"good first issue"}}, {Repo: "golang/go", Number: 2, Title: "Go TLS certificate validation", Kind: "issue", State: "closed"}, {Repo: "kubernetes/kubernetes", Number: 3, Title: "kubelet memory pressure", Kind: "pr", State: "open"}, {Repo: "redis/redis", Number: 4, Title: "Stream processing latency", Kind: "issue", State: "open"}}
}
func TestShardParity(t *testing.T) {
	a, _ := Build(fixture(), 1)
	b, _ := Build(fixture(), 4)
	for _, q := range []string{"TLS certificate", "repo:kubernetes/kubernetes is:pr", "good first issues in kubernetes", "", "missing"} {
		if !reflect.DeepEqual(a.Search(Parse(q), 20), b.Search(Parse(q), 20)) {
			t.Fatalf("shard ranking mismatch: %q", q)
		}
	}
}
func TestFilters(t *testing.T) {
	x, _ := Build(fixture(), 3)
	for _, q := range []string{`repo:kubernetes/kubernetes label:"good first issue"`, "good first issues in kubernetes", "TLS is:open"} {
		hits := x.Search(Parse(q), 10)
		if len(hits) != 1 || hits[0].Number != 1 {
			t.Fatalf("bad filters %q: %+v", q, hits)
		}
	}
	if h := x.Search(Parse("TLS is:closed"), 20); len(h) != 1 || h[0].Number != 2 {
		t.Fatal(h)
	}
}
func TestUpdateAndPersistence(t *testing.T) {
	d := fixture()
	old := d[0]
	newer := old
	newer.Title = "replacement text"
	newer.UpdatedAt = time.Now().UTC()
	d = append(d, newer, old)
	p := filepath.Join(t.TempDir(), "snapshot.json")
	if err := Save(p, d); err != nil {
		t.Fatal(err)
	}
	loaded, e := Load(p)
	if e != nil {
		t.Fatal(e)
	}
	x, e := Build(loaded, 4)
	if e != nil {
		t.Fatal(e)
	}
	if x.Stats().Documents != 4 {
		t.Fatal(x.Stats())
	}
	if h := x.Search(Parse("rotation"), 20); len(h) != 0 {
		t.Fatal(h)
	}
	if h := x.Search(Parse("replacement"), 20); len(h) != 1 || h[0].Number != 1 {
		t.Fatal(h)
	}
}
func TestSeed(t *testing.T) {
	d, e := Load("../../data/seed.json")
	if e != nil {
		t.Fatal(e)
	}
	x, e := Build(d, 4)
	if e != nil {
		t.Fatal(e)
	}
	if x.Stats().Documents != 21 || len(x.Stats().Repositories) != 4 {
		t.Fatal(x.Stats())
	}
	h := x.Search(Parse("good first issues in kubernetes"), 20)
	if len(h) != 2 {
		t.Fatal(h)
	}
	h = x.Search(Parse("TLS repo:open-telemetry/opentelemetry-collector"), 20)
	if len(h) != 1 || h[0].Number != 16536 {
		t.Fatal(h)
	}
}
func BenchmarkSearchSeed(b *testing.B) {
	d, e := Load("../../data/seed.json")
	if e != nil {
		b.Fatal(e)
	}
	x, _ := Build(d, 4)
	q := Parse("TLS certificate")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		x.Search(q, 10)
	}
}
