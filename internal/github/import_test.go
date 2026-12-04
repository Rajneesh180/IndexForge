package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestImport(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/acme/project" {
			w.Write([]byte(`{"private":false,"full_name":"acme/project"}`))
			return
		}
		if r.URL.Path != "/repos/acme/project/issues" || r.URL.Query().Get("state") != "all" || r.Header.Get("Authorization") != "Bearer test" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Write([]byte(`[{"number":12,"title":"Fix cache","html_url":"https://github.com/acme/project/issues/12","state":"open","updated_at":"2026-01-01T00:00:00Z","labels":[{"name":"bug"}]},{"number":13,"title":"Patch cache","html_url":"https://github.com/acme/project/pull/13","state":"closed","pull_request":{},"updated_at":"2026-01-01T00:00:00Z"}]`))
	}))
	defer s.Close()
	d, e := (Client{Base: s.URL, Token: "test"}).Fetch(context.Background(), "acme/project", 2, "")
	if e != nil || len(d) != 2 || d[0].Kind != "issue" || d[1].Kind != "pr" || d[0].Labels[0] != "bug" {
		t.Fatal(d, e)
	}
}
func TestRateLimit(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "60"); w.WriteHeader(429) }))
	defer s.Close()
	d, e := (Client{Base: s.URL}).Fetch(context.Background(), "acme/project", 1, "")
	if e == nil || d != nil {
		t.Fatal(d, e)
	}
}

func TestRejectPrivate(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/project" {
			t.Error("private issue endpoint must not be accessed")
		}
		w.Write([]byte(`{"private":true,"full_name":"acme/project"}`))
	}))
	defer s.Close()
	d, e := (Client{Base: s.URL}).Fetch(context.Background(), "acme/project", 1, "")
	if e == nil || d != nil {
		t.Fatal("private corpus accepted")
	}
}

func TestIncrementalPaginationCompleteness(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		if r.URL.Path == "/repos/acme/project" {
			w.Write([]byte(`{"private":false,"full_name":"acme/project"}`))
			return
		}
		if r.URL.Query().Get("since") != "2026-12-04T10:00:00Z" {
			t.Error("missing cutoff")
		}
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<https://api.github.com/repos/acme/project/issues?page=2>; rel="next"`)
			w.Write([]byte(`[{"number":1,"title":"updated one"}]`))
		} else {
			w.Write([]byte(`[{"number":2,"title":"updated two"}]`))
		}
	}))
	defer s.Close()
	c:=Client{Base:s.URL}
	for _,tc:=range []struct{cap,want int;complete bool}{{1,1,false},{2,2,true}} {
		d,complete,err:=c.FetchWithStatus(context.Background(),"acme/project",tc.cap,"2026-12-04T10:00:00Z")
		if err!=nil || len(d)!=tc.want || complete!=tc.complete {t.Fatalf("cap %d: records %d complete %t error %v",tc.cap,len(d),complete,err)}
	}
}
