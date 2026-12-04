package github

import (
	"context"
	"encoding/json"
	"fmt"
	"indexforge/internal/search"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var repositoryInText = regexp.MustCompile(`(?i)(?:^|\s)([a-z0-9_.-]+/[a-z0-9_.-]+)(?:$|\s)`)
var validRepository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var validAssignee = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
var validLanguage = regexp.MustCompile(`^[A-Za-z0-9_+#.-]+$`)

type LiveSearchResult struct {
	Source string `json:"source"`
	Query map[string]string `json:"query"`
	TotalCount int `json:"total_count"`
	IncompleteResults bool `json:"incomplete_results"`
	Hits []search.Hit `json:"hits"`
	ElapsedMS float64 `json:"elapsed_ms"`
	RateLimitRemaining int `json:"rate_limit_remaining"`
	RateLimitReset string `json:"rate_limit_reset,omitempty"`
}

type issueSearchResponse struct {
	TotalCount int `json:"total_count"`
	IncompleteResults bool `json:"incomplete_results"`
	Items []struct {
		Number int `json:"number"`
		Title string `json:"title"`
		Body string `json:"body"`
		State string `json:"state"`
		HTMLURL string `json:"html_url"`
		RepositoryURL string `json:"repository_url"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Assignees *[]struct { Login string `json:"login"` } `json:"assignees"`
		Labels []struct { Name string `json:"name"` } `json:"labels"`
		PullRequest json.RawMessage `json:"pull_request"`
	} `json:"items"`
}

func BuildLiveQuery(input string, indexedRepos []string) (string, map[string]string, error) {
	if len(input)>512 {return "",nil,fmt.Errorf("query exceeds 512 bytes")}
	q:=search.Normalize(search.Parse(input),indexedRepos)
	if q.Repo=="" {
		if match:=repositoryInText.FindStringSubmatch(input);len(match)==2 {
			q.Repo=match[1]
			repoParts:=strings.SplitN(strings.ToLower(match[1]),"/",2)
			filtered:=make([]string,0)
			for _,token:=range search.Tokens(q.Text) {
				if token!=repoParts[0] && token!=repoParts[1] {filtered=append(filtered,token)}
			}
			q.Text=strings.Join(filtered," ")
		}
	}
	parts:=make([]string,0,8)
	fields:=map[string]string{}
	if text:=strings.Join(search.Tokens(q.Text)," ");text!="" {parts=append(parts,text);fields["text"]=text}
	if q.Repo!="" {
		if !validRepository.MatchString(q.Repo) {return "",nil,fmt.Errorf("repository must use owner/repo format")}
		q.Repo=strings.ToLower(q.Repo)
		parts=append(parts,"repo:"+q.Repo);fields["repo"]=q.Repo
	}
	if q.State!="" {
		state:=strings.ToLower(q.State)
		if state!="open" && state!="closed" {return "",nil,fmt.Errorf("state must be open or closed")}
		parts=append(parts,"is:"+state);fields["state"]=state
	}
	if q.Kind!="" {
		kind:=strings.ToLower(q.Kind)
		if kind!="issue" && kind!="pr" {return "",nil,fmt.Errorf("record type must be issue or pr")}
		if kind=="pr" {parts=append(parts,"is:pr")} else {parts=append(parts,"is:issue")}
		fields["kind"]=kind
	}
	if q.Label!="" {parts=append(parts,"label:"+strconv.Quote(q.Label));fields["label"]=q.Label}
	if q.Assignment!="" {
		if strings.EqualFold(q.Assignment,"none") {parts=append(parts,"no:assignee");fields["assignee"]="none"
		} else if validAssignee.MatchString(q.Assignment) {parts=append(parts,"assignee:"+q.Assignment);fields["assignee"]=q.Assignment
		} else {return "",nil,fmt.Errorf("invalid assignee")}
	}
	if q.Language!="" {
		if !validLanguage.MatchString(q.Language) {return "",nil,fmt.Errorf("invalid language")}
		parts=append(parts,"language:"+q.Language);fields["language"]=q.Language
	}
	query:=strings.Join(parts," ")
	if query=="" {return "",nil,fmt.Errorf("enter search terms or a repository qualifier")}
	if len(query)>256 {return "",nil,fmt.Errorf("GitHub search query exceeds 256 bytes; narrow your search")}
	return query,fields,nil
}

// SearchIssues deliberately sends no authorization header. GitHub therefore
// returns public search results only; browser requests never receive credentials.
func SearchIssues(ctx context.Context,input string,limit int,indexedRepos []string)(LiveSearchResult,error) {
	query,fields,err:=BuildLiveQuery(input,indexedRepos)
	if err!=nil {return LiveSearchResult{},err}
	if limit<1 || limit>30 {return LiveSearchResult{},fmt.Errorf("live result limit must be 1–30")}
	return searchIssuesAt(ctx,"https://api.github.com",query,fields,limit)
}

func searchIssuesAt(ctx context.Context,base,query string,fields map[string]string,limit int)(LiveSearchResult,error) {
	start:=time.Now()
	values:=url.Values{}
	values.Set("q",query);values.Set("per_page",strconv.Itoa(limit));values.Set("sort","updated");values.Set("order","desc")
	req,err:=http.NewRequestWithContext(ctx,http.MethodGet,strings.TrimRight(base,"/")+"/search/issues?"+values.Encode(),nil)
	if err!=nil {return LiveSearchResult{},err}
	req.Header.Set("Accept","application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version","2022-11-28")
	req.Header.Set("User-Agent","IndexForge/0.2")
	res,err:=(&http.Client{Timeout:9*time.Second}).Do(req)
	if err!=nil {return LiveSearchResult{},err}
	defer res.Body.Close()
	if res.StatusCode!=http.StatusOK {return LiveSearchResult{},apiError(res)}
	var payload issueSearchResponse
	if err=json.NewDecoder(io.LimitReader(res.Body,8<<20)).Decode(&payload);err!=nil {return LiveSearchResult{},err}
	hits:=make([]search.Hit,0,len(payload.Items))
	for _,item:=range payload.Items {
		u,parseErr:=url.Parse(item.RepositoryURL)
		if parseErr!=nil || u.Host!="api.github.com" {continue}
		path:=strings.Split(strings.Trim(u.Path,"/"),"/")
		if len(path)!=3 || path[0]!="repos" || item.Number<1 || item.Title=="" {continue}
		repo:=strings.ToLower(path[1]+"/"+path[2])
		kind:="issue"
		if len(item.PullRequest)>0 && string(item.PullRequest)!="null" {kind="pr"}
		labels:=make([]string,0,len(item.Labels))
		for _,label:=range item.Labels {labels=append(labels,label.Name)}
		var assignees *[]string
		if item.Assignees!=nil {
			names:=make([]string,0,len(*item.Assignees))
			for _,a:=range *item.Assignees {names=append(names,a.Login)}
			assignees=&names
		}
		body:=item.Body
		if runes:=[]rune(body);len(runes)>32000 {body=string(runes[:32000])}
		doc:=search.Document{Repo:repo,Number:item.Number,Title:item.Title,Body:body,URL:item.HTMLURL,State:item.State,Kind:kind,Labels:labels,CreatedAt:item.CreatedAt,UpdatedAt:item.UpdatedAt,Assignees:assignees}
		hit:=search.Hit{Document:doc,Snippet:search.Snippet(body,fields["text"])}
		hit.Body=""
		hits=append(hits,hit)
	}
	remaining,_:=strconv.Atoi(res.Header.Get("X-RateLimit-Remaining"))
	return LiveSearchResult{Source:"github_live",Query:fields,TotalCount:payload.TotalCount,IncompleteResults:payload.IncompleteResults,Hits:hits,ElapsedMS:float64(time.Since(start).Nanoseconds())/1e6,RateLimitRemaining:remaining,RateLimitReset:res.Header.Get("X-RateLimit-Reset")},nil
}
