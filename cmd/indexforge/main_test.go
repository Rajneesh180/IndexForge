package main

import (
	"encoding/json"
	"indexforge/internal/search"
	"net/http/httptest"
	"testing"
)

func TestAPI(t *testing.T) {
	x, e := search.Build([]search.Document{{Repo: "a/b", Number: 1, Title: "TLS issue", Body: "not returned", Kind: "issue"}}, 4)
	if e != nil {
		t.Fatal(e)
	}
	h := handler(x)
	for _, path := range []string{"/", "/api/stats", "/api/search?q=TLS"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal(path, w.Code)
		}
		if path == "/api/search?q=TLS" {
			var r struct{ Hits []search.Hit }
			if e = json.Unmarshal(w.Body.Bytes(), &r); e != nil || len(r.Hits) != 1 || r.Hits[0].Body != "" {
				t.Fatal(r, e)
			}
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/search?limit=999", nil))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
