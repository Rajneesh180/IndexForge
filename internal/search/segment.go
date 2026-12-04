package search

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Version 1 stores documents, exact token lengths and posting frequencies.
// The generation manifest authenticates the complete serialized segment with a checksum.
type segment struct {
	Version int                       `json:"version"`
	Docs    map[string]Document       `json:"documents"`
	Lengths map[string]int            `json:"lengths"`
	Terms   map[string]map[string]int `json:"postings"`
}

// MarshalSegment serializes an existing partition without retokenizing documents.
func (x *Index) MarshalSegment(id int) ([]byte, error) {
	if id < 0 || id >= len(x.shards) {
		return nil, fmt.Errorf("invalid partition %d", id)
	}
	s := x.shards[id]
	return json.Marshal(segment{1, s.docs, s.lengths, s.postings})
}

// LoadSegment reconstructs the searchable in-memory structures from an immutable
// persisted segment. It does not tokenize document bodies or rebuild posting lists.
func LoadSegment(raw []byte) (*Index, error) {
	var s segment
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Version != 1 || s.Docs == nil || s.Lengths == nil || s.Terms == nil || len(s.Docs) != len(s.Lengths) {
		return nil, fmt.Errorf("invalid segment version or shape")
	}
	x := &Index{
		shards: []shard{{docs:s.Docs, lengths:s.Lengths, postings:s.Terms}},
		count: len(s.Docs), df: make(map[string]int, len(s.Terms)),
	}
	repos := map[string]bool{}
	sums := make(map[string]int,len(s.Docs))
	for id,d := range s.Docs {
		l,ok := s.Lengths[id]
		if id != d.ID() || d.Repo == "" || d.Number < 1 || d.Title == "" || !ok || l < 0 {
			return nil, fmt.Errorf("invalid document or length for %q",id)
		}
		repos[d.Repo] = true
		x.total += l
	}
	for term,posts := range s.Terms {
		if term == "" || len(posts) == 0 {
			return nil, fmt.Errorf("empty term or posting list")
		}
		x.df[term] = len(posts)
		for id,tf := range posts {
			l,ok := s.Lengths[id]
			if !ok || tf <= 0 || tf > l-sums[id] {
				return nil, fmt.Errorf("invalid posting %q/%q",term,id)
			}
			sums[id] += tf
		}
	}
	for id,l := range s.Lengths {
		if sums[id] != l {
			return nil, fmt.Errorf("posting length mismatch for %q",id)
		}
	}
	for r := range repos { x.repos = append(x.repos,r) }
	sort.Strings(x.repos)
	return x,nil
}
