package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildLiveQueryContributorSearch(t *testing.T) {
	got,fields,err:=BuildLiveQuery("Find good first issues in Kubernetes",[]string{"kubernetes/kubernetes"})
	if err!=nil {t.Fatal(err)}
	for _,want:=range []string{"repo:kubernetes/kubernetes","is:open","is:issue",`label:"good first issue"`} {if !strings.Contains(got,want){t.Fatalf("query %q missing %q",got,want)}}
	if fields["repo"]!="kubernetes/kubernetes" || fields["label"]!="good first issue" {t.Fatal(fields)}
}
func TestBuildLiveQueryUnindexedRepository(t *testing.T) {
	got,fields,err:=BuildLiveQuery("Find unassigned good first issues in grafana/grafana",[]string{"kubernetes/kubernetes"})
	if err!=nil {t.Fatal(err)}
	for _,want:=range []string{"repo:grafana/grafana","no:assignee",`label:"good first issue"`} {if !strings.Contains(got,want){t.Fatalf("query %q missing %q",got,want)}}
	if fields["repo"]!="grafana/grafana" {t.Fatal(fields)}
}
func TestBuildLiveQueryRejectsInvalidInput(t *testing.T) {
	for _,input:=range []string{"","repo:../../private",strings.Repeat("x",513)} {if _,_,err:=BuildLiveQuery(input,nil);err==nil{t.Fatalf("accepted %q",input)}}
}
func TestSearchIssuesUsesPublicUnauthenticatedAPI(t *testing.T) {
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/search/issues" || r.Header.Get("Authorization")!="" {t.Errorf("unexpected request %s",r.URL)}
		q:=r.URL.Query().Get("q")
		if !strings.Contains(q,"repo:acme/project") || !strings.Contains(q,"is:open") {t.Errorf("query %q",q)}
		w.Header().Set("X-RateLimit-Remaining","8")
		w.Write([]byte(`{"total_count":2,"incomplete_results":false,"items":[
		{"number":7,"title":"Fix shutdown leak","body":"Exporter shutdown blocks","state":"open","html_url":"https://github.com/acme/project/issues/7","repository_url":"https://api.github.com/repos/acme/project","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-03T00:00:00Z","labels":[{"name":"bug"}],"assignees":[]},
		{"number":8,"title":"Improve docs","body":"","state":"closed","html_url":"https://github.com/acme/project/pull/8","repository_url":"https://api.github.com/repos/acme/project","pull_request":{},"assignees":null}
		]}`))
	}))
	defer s.Close()
	result,err:=searchIssuesAt(context.Background(),s.URL,"repo:acme/project is:open",map[string]string{"repo":"acme/project"},10)
	if err!=nil {t.Fatal(err)}
	if result.Source!="github_live" || result.TotalCount!=2 || len(result.Hits)!=2 || result.Hits[0].Repo!="acme/project" || result.Hits[1].Kind!="pr" || result.RateLimitRemaining!=8 || result.Hits[0].Body!="" {t.Fatalf("%+v",result)}
}
