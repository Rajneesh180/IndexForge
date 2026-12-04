package search

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"time"
)

// Synthetic fixtures are used only for algorithm correctness, never benchmarks.
func TestBoundedTopKMatchesFullSort(t *testing.T) {
	rng := rand.New(rand.NewSource(19))
	for _, filterOnly := range []bool{false, true} {
		for _, k := range []int{1, 3, 10, 100} {
			all := make([]Hit, 450)
			for i := range all {
				all[i] = Hit{Document: Document{Repo:"example/test", Number:i+1, Title:fmt.Sprint(i), UpdatedAt:time.Unix(int64(rng.Intn(6)),0)}, Score:float64(rng.Intn(8))}
			}
			want := append([]Hit(nil), all...)
			sort.Slice(want, func(i,j int) bool { return Better(want[i],want[j],filterOnly) })
			h := &topHits{filterOnly:filterOnly}
			for _, candidate := range all { h.add(candidate,k) }
			sort.Slice(h.hits,func(i,j int) bool { return Better(h.hits[i],h.hits[j],filterOnly) })
			if !reflect.DeepEqual(want[:k],h.hits) { t.Fatalf("top-k mismatch: k=%d filterOnly=%t",k,filterOnly) }
		}
	}
}
