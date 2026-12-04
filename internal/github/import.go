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
	"strings"
	"time"
)

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type Client struct {
	HTTP  *http.Client
	Token string
	Base  string
}

func (c Client) Fetch(ctx context.Context, repo string, pages int, since string) ([]search.Document, error) {
	docs, _, err := c.FetchWithStatus(ctx, repo, pages, since)
	return docs, err
}

func (c Client) FetchWithStatus(ctx context.Context, repo string, pages int, since string) ([]search.Document, bool, error) {
	complete := false
	docs, err := c.fetch(ctx, repo, pages, since, &complete)
	return docs, complete && err == nil, err
}

func (c Client) fetch(ctx context.Context, repo string, pages int, since string, complete *bool) ([]search.Document, error) {
	if !repoPattern.MatchString(repo) || pages < 1 || pages > 100 {
		return nil, fmt.Errorf("invalid repository or page count")
	}
	if since != "" {
		if _, e := time.Parse(time.RFC3339, since); e != nil {
			return nil, e
		}
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if c.Base == "" {
		c.Base = "https://api.github.com"
	}
	// Refuse private repositories even if a supplied token can read them.
	metaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/repos/"+repo, nil)
	if err != nil {
		return nil, err
	}
	c.headers(metaReq)
	metaRes, err := c.HTTP.Do(metaReq)
	if err != nil {
		return nil, err
	}
	if metaRes.StatusCode != http.StatusOK {
		err = apiError(metaRes)
		metaRes.Body.Close()
		return nil, err
	}
	var meta struct {
		Private  *bool  `json:"private"`
		FullName string `json:"full_name"`
		Language string `json:"language"`
	}
	err = json.NewDecoder(io.LimitReader(metaRes.Body, 1<<20)).Decode(&meta)
	metaRes.Body.Close()
	if err != nil {
		return nil, err
	}
	if meta.Private == nil || *meta.Private || !strings.EqualFold(meta.FullName, repo) {
		return nil, fmt.Errorf("repository must be public and match requested owner/name")
	}
	var docs []search.Document
	for page := 1; page <= pages; page++ {
		q := url.Values{"state": {"all"}, "sort": {"updated"}, "direction": {"desc"}, "per_page": {"100"}, "page": {fmt.Sprint(page)}}
		if since != "" {
			q.Set("since", since)
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/repos/"+repo+"/issues?"+q.Encode(), nil)
		if e != nil {
			return nil, e
		}
		c.headers(req)
		res, e := c.HTTP.Do(req)
		if e != nil {
			return nil, e
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return nil, apiError(res)
		}
		var items []struct {
			Number             int
			Title, Body, State string
			URL                string                    `json:"html_url"`
			Created            time.Time                 `json:"created_at"`
			Assignees          *[]struct{ Login string } `json:"assignees"`
			Updated            time.Time                 `json:"updated_at"`
			PR                 json.RawMessage           `json:"pull_request"`
			Labels             []struct{ Name string }
		}
		e = json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&items)
		res.Body.Close()
		if e != nil {
			return nil, e
		}
		for _, i := range items {
			kind := "issue"
			if len(i.PR) > 0 && string(i.PR) != "null" {
				kind = "pr"
			}
			labels := []string{}
			for _, l := range i.Labels {
				labels = append(labels, l.Name)
			}
			body := i.Body
			if runes := []rune(body); len(runes) > 32000 {
				body = string(runes[:32000])
			}
			var assigned *[]string
			if i.Assignees != nil {
				a := []string{}
				for _, v := range *i.Assignees {
					a = append(a, v.Login)
				}
				assigned = &a
			}
			docs = append(docs, search.Document{CreatedAt: i.Created, Assignees: assigned, Language: meta.Language, Repo: strings.ToLower(repo), Number: i.Number, Title: i.Title, Body: body, URL: i.URL, State: i.State, Kind: kind, Labels: labels, UpdatedAt: i.Updated})
		}
		if !strings.Contains(res.Header.Get("Link"), `rel="next"`) {
			*complete = true
			break
		}
	}
	return docs, nil
}

func (c Client) headers(req *http.Request) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "IndexForge/0.1")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
}
func apiError(res *http.Response) error {
	return fmt.Errorf("GitHub %d (remaining %s, reset %s, retry-after %s)", res.StatusCode, res.Header.Get("X-RateLimit-Remaining"), res.Header.Get("X-RateLimit-Reset"), res.Header.Get("Retry-After"))
}
