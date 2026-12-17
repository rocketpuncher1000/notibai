package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var api = "https://api.github.com" // a variable so tests can use a local server

// Task is one thing on GitHub, before ranking.
type Task struct {
	URL, Title, Repo, HeadRepo, Branch, Checks string
	Source                                     string // review, assigned, mentioned, authored, new, notification
	Author                                     string // who opened a new pull request
	Updated                                    time.Time
	Files                                      []string // paths a pull request changes; first 100
}

type Result struct {
	Tasks    []Task
	Errors   []string
	OK       bool // false when the task list should not replace the previous one
	Expired  bool // GitHub no longer accepts the token
	Interval time.Duration
}

// Client is used by one sync at a time, so its cache needs no lock.
type Client struct {
	token, Login string
	http         *http.Client
	lastModified string
	notes        []Task
	pollEvery    time.Duration
	NewPRs       []string // owner/repo of cloned repositories to look for new pull requests in; empty turns it off
}

func NewClient(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 20 * time.Second}, pollEvery: time.Minute}
}

func (c *Client) do(ctx context.Context, method, url string, body io.Reader, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "notibai")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return c.http.Do(req)
}

var errExpired = errors.New("GitHub no longer accepts this sign-in. Sign out and sign in again.")

// Verify checks the token and that it is a classic token with the scopes we need.
func (c *Client) Verify(ctx context.Context) error {
	res, err := c.do(ctx, "GET", api+"/user", nil, nil)
	if err != nil {
		return reachError(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		if res.StatusCode == http.StatusUnauthorized {
			return errExpired
		}
		return fmt.Errorf("GitHub rejected the token (%s).", res.Status)
	}
	scopes := map[string]bool{}
	for _, s := range strings.Split(res.Header.Get("X-OAuth-Scopes"), ",") {
		scopes[strings.TrimSpace(s)] = true
	}
	if !scopes["repo"] {
		return errors.New("The sign-in needs the repo scope.")
	}
	var u struct{ Login string }
	if err := json.NewDecoder(res.Body).Decode(&u); err != nil {
		return err
	}
	c.Login = u.Login
	return nil
}

// Fetch gets searches and notifications. It never returns partial data as OK.
func (c *Client) Fetch(ctx context.Context) Result {
	r := Result{OK: true}
	if c.Login == "" {
		if err := c.Verify(ctx); err != nil {
			return Result{Errors: []string{err.Error()}, Interval: time.Minute, Expired: errors.Is(err, errExpired)}
		}
	}
	tasks, warn, err := c.search(ctx)
	if err != nil {
		r.OK = false
		r.Expired = errors.Is(err, errExpired)
		r.Errors = append(r.Errors, err.Error())
	}
	if warn != "" {
		r.Errors = append(r.Errors, warn)
	}
	if len(c.NewPRs) > 0 && r.OK {
		tasks = append(tasks, c.newPRs(ctx)...)
	}
	if err := c.notifications(ctx); err != nil {
		r.Errors = append(r.Errors, err.Error())
	}
	r.Tasks = append(tasks, c.notes...)
	r.Interval = c.pollEvery
	return r
}

const query = `query($review:String!,$assigned:String!,$mentioned:String!,$authored:String!){
 review: search(query:$review,type:ISSUE,first:50){nodes{...t}}
 assigned: search(query:$assigned,type:ISSUE,first:50){nodes{...t}}
 mentioned: search(query:$mentioned,type:ISSUE,first:50){nodes{...t}}
 authored: search(query:$authored,type:ISSUE,first:50){nodes{...t}}
}
fragment t on SearchResultItem{
 ... on Issue{url title updatedAt repository{nameWithOwner}}
 ... on PullRequest{url title updatedAt repository{nameWithOwner} headRefName headRepository{nameWithOwner}
  files(first:100){nodes{path}}
  commits(last:1){nodes{commit{statusCheckRollup{state}}}}}
}`

type node struct {
	URL, Title     string
	UpdatedAt      time.Time
	Repository     struct{ NameWithOwner string }
	HeadRefName    string
	HeadRepository *struct{ NameWithOwner string }
	Files          *struct{ Nodes []struct{ Path string } }
	Commits        struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct{ State string }
			}
		}
	}
}

func (c *Client) search(ctx context.Context) ([]Task, string, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": map[string]string{
		"review":    "is:open is:pr archived:false review-requested:@me",
		"assigned":  "is:open archived:false assignee:@me",
		"mentioned": "is:open archived:false mentions:@me",
		"authored":  "is:open is:pr archived:false author:@me",
	}})
	if err != nil {
		return nil, "", err
	}
	res, err := c.do(ctx, "POST", api+"/graphql", bytes.NewReader(body), nil)
	if err != nil {
		return nil, "", reachError(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return nil, "", errExpired
	}
	if res.StatusCode != 200 {
		return nil, "", fmt.Errorf("GitHub search failed (%s).", res.Status)
	}
	var out struct {
		Data   map[string]*struct{ Nodes []node }
		Errors []struct{ Message string }
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, "", err
	}
	warn := ""
	if len(out.Errors) > 0 {
		warn = out.Errors[0].Message
	}
	var tasks []Task
	for _, source := range []string{"review", "assigned", "mentioned", "authored"} {
		s := out.Data[source]
		if s == nil {
			return nil, "", fmt.Errorf("GitHub search failed: %s", warn)
		}
		for _, n := range s.Nodes {
			if n.URL == "" {
				continue // hidden from this token, for example by organization SSO
			}
			t := Task{URL: n.URL, Title: n.Title, Repo: n.Repository.NameWithOwner, Updated: n.UpdatedAt, Source: source, Branch: n.HeadRefName}
			if n.HeadRepository != nil {
				t.HeadRepo = n.HeadRepository.NameWithOwner
			}
			if n.Files != nil {
				for _, f := range n.Files.Nodes {
					t.Files = append(t.Files, f.Path)
				}
			}
			if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
				t.Checks = n.Commits.Nodes[0].Commit.StatusCheckRollup.State
			}
			tasks = append(tasks, t)
		}
	}
	return tasks, warn, nil
}

type notification struct {
	Reason     string
	UpdatedAt  time.Time `json:"updated_at"`
	Subject    struct{ Title, URL, Type string }
	Repository struct {
		FullName string `json:"full_name"`
		HTMLURL  string `json:"html_url"`
	}
}

func (c *Client) notifications(ctx context.Context) error {
	hdr := map[string]string{}
	if c.lastModified != "" {
		hdr["If-Modified-Since"] = c.lastModified
	}
	res, err := c.do(ctx, "GET", api+"/notifications?per_page=50", nil, hdr)
	if err != nil {
		return reachError(err)
	}
	defer res.Body.Close()
	if s, err := strconv.Atoi(res.Header.Get("X-Poll-Interval")); err == nil {
		c.pollEvery = max(time.Duration(s)*time.Second, time.Minute)
	}
	switch res.StatusCode {
	case http.StatusNotModified:
		return nil
	case http.StatusOK:
	default:
		return fmt.Errorf("Notifications unavailable (%s). The token needs the notifications or repo scope.", res.Status)
	}
	var list []notification
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return err
	}
	c.lastModified = res.Header.Get("Last-Modified")
	c.notes = c.notes[:0:0]
	for _, n := range list {
		source := "notification"
		if n.Reason == "mention" || n.Reason == "team_mention" {
			source = "mentioned"
		}
		c.notes = append(c.notes, Task{
			URL:     webURL(n.Subject.URL, n.Repository.HTMLURL),
			Title:   n.Subject.Title,
			Repo:    n.Repository.FullName,
			Updated: n.UpdatedAt,
			Source:  source,
		})
	}
	return nil
}

// webURL turns an API subject URL into the page a person can open.
func webURL(subject, repoPage string) string {
	rest, ok := strings.CutPrefix(subject, api+"/repos/")
	p := strings.Split(rest, "/")
	if ok && len(p) == 4 {
		switch p[2] {
		case "pulls":
			return "https://github.com/" + p[0] + "/" + p[1] + "/pull/" + p[3]
		case "issues":
			return "https://github.com/" + p[0] + "/" + p[1] + "/issues/" + p[3]
		}
	}
	return repoPage
}
