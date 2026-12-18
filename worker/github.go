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
	Author                                     string // who opened it, when known
	CommentAPI                                 string // API address of the latest comment on a notification where someone may have replied
	Commenter                                  string // who wrote the newest comment, when it was not you
	Updated                                    time.Time
	Files                                      []string // paths a pull request changes; first 100
}

type Result struct {
	Tasks    []Task
	Errors   []string
	OK       bool // false when the task list should not replace the previous one
	Expired  bool // GitHub no longer accepts the token
	Limited  bool // there was more than one sync reads
	Interval time.Duration
}

// Client is used by one sync at a time, so its cache needs no lock.
type Client struct {
	token, Login string
	http         *http.Client
	lastModified string
	notes        []Task
	pollEvery    time.Duration
	moreNotes    bool
	authors      map[string]string // page URL to who opened it, for items that only came from notifications
	comments     map[string]string // comment API address to who wrote it; "" when it could not be read
	NewPRs       []string          // owner/repo of cloned repositories to look for new pull requests in; empty turns it off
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
	tasks, warn, limited, err := c.search(ctx)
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
	c.addAuthors(ctx, tasks)
	c.addComments(ctx)
	r.Tasks = append(tasks, c.notes...)
	r.Limited = limited || c.moreNotes
	r.Interval = c.pollEvery
	return r
}

// Each search and the notification list are read page by page, up to a cap
// that keeps one sync cheap. Reaching a cap is reported, never silent.
const (
	maxSearchPages = 4 // of 50 results
	maxNotePages   = 6 // of 50 notifications
)

const taskFields = `fragment t on SearchResultItem{
 ... on Issue{url title updatedAt author{login} repository{nameWithOwner}}
 ... on PullRequest{url title updatedAt author{login} repository{nameWithOwner} headRefName headRepository{nameWithOwner}
  files(first:100){nodes{path}}
  commits(last:1){nodes{commit{statusCheckRollup{state}}}}}
}`

const page = `{nodes{...t} pageInfo{hasNextPage endCursor}}`

const query = `query($review:String!,$assigned:String!,$mentioned:String!,$authored:String!){
 review: search(query:$review,type:ISSUE,first:50)` + page + `
 assigned: search(query:$assigned,type:ISSUE,first:50)` + page + `
 mentioned: search(query:$mentioned,type:ISSUE,first:50)` + page + `
 authored: search(query:$authored,type:ISSUE,first:50)` + page + `
}
` + taskFields

const moreQuery = `query($q:String!,$after:String!){
 search: search(query:$q,type:ISSUE,first:50,after:$after)` + page + `
}
` + taskFields

type searchPage struct {
	Nodes    []node
	PageInfo struct {
		HasNextPage bool
		EndCursor   string
	}
}

type node struct {
	URL, Title     string
	UpdatedAt      time.Time
	Author         *struct{ Login string } // null for a deleted account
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

// search returns every page of the four searches. limited means a cap cut one short.
func (c *Client) search(ctx context.Context) (tasks []Task, warn string, limited bool, err error) {
	// Newest first, so a cap drops the stalest results.
	queries := map[string]string{
		"review":    "is:open is:pr archived:false review-requested:@me sort:updated-desc",
		"assigned":  "is:open archived:false assignee:@me sort:updated-desc",
		"mentioned": "is:open archived:false mentions:@me sort:updated-desc",
		"authored":  "is:open is:pr archived:false author:@me sort:updated-desc",
	}
	first, warn, err := c.graphql(ctx, query, queries)
	if err != nil {
		return nil, "", false, err
	}
	for _, source := range []string{"review", "assigned", "mentioned", "authored"} {
		s := first[source]
		if s == nil {
			return nil, "", false, fmt.Errorf("GitHub search failed: %s", warn)
		}
		for pages := 1; ; pages++ {
			tasks = appendTasks(tasks, source, s.Nodes)
			if !s.PageInfo.HasNextPage {
				break
			}
			if pages == maxSearchPages {
				limited = true
				break
			}
			next, w, err := c.graphql(ctx, moreQuery, map[string]string{"q": queries[source], "after": s.PageInfo.EndCursor})
			if err != nil {
				return nil, "", false, err
			}
			if s = next["search"]; s == nil {
				return nil, "", false, fmt.Errorf("GitHub search failed: %s", w)
			}
			if w != "" {
				warn = w
			}
		}
	}
	return tasks, warn, limited, nil
}

// graphql runs a search query. warn carries errors that came with partial data.
func (c *Client) graphql(ctx context.Context, q string, vars map[string]string) (map[string]*searchPage, string, error) {
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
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
		Data   map[string]*searchPage
		Errors []struct{ Message string }
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, "", err
	}
	warn := ""
	if len(out.Errors) > 0 {
		warn = out.Errors[0].Message
	}
	return out.Data, warn, nil
}

func appendTasks(tasks []Task, source string, nodes []node) []Task {
	for _, n := range nodes {
		if n.URL == "" {
			continue // hidden from this token, for example by organization SSO
		}
		t := Task{URL: n.URL, Title: n.Title, Repo: n.Repository.NameWithOwner, Updated: n.UpdatedAt, Source: source, Branch: n.HeadRefName}
		if n.Author != nil {
			t.Author = n.Author.Login
		}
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
	return tasks
}

type notification struct {
	Reason    string
	UpdatedAt time.Time `json:"updated_at"`
	Subject   struct {
		Title, URL, Type string
		LatestCommentURL string `json:"latest_comment_url"`
	}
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
	var notes []Task
	modified := ""
	url := api + "/notifications?per_page=50"
	for pages := 1; url != ""; pages++ {
		res, err := c.do(ctx, "GET", url, nil, hdr)
		if err != nil {
			return reachError(err)
		}
		if pages == 1 {
			if s, err := strconv.Atoi(res.Header.Get("X-Poll-Interval")); err == nil {
				c.pollEvery = max(time.Duration(s)*time.Second, time.Minute)
			}
			if res.StatusCode == http.StatusNotModified {
				res.Body.Close()
				return nil
			}
			modified = res.Header.Get("Last-Modified")
			hdr = nil // later pages are always fetched in full
		}
		var list []notification
		if res.StatusCode != http.StatusOK {
			err = fmt.Errorf("Notifications unavailable (%s). The token needs the notifications or repo scope.", res.Status)
		} else {
			err = json.NewDecoder(res.Body).Decode(&list)
		}
		res.Body.Close()
		if err != nil {
			return err // keep the previous list and ask again next time
		}
		notes = appendNotes(notes, list)
		url = nextPage(res.Header.Get("Link"))
		if pages == maxNotePages {
			break
		}
	}
	c.notes, c.lastModified, c.moreNotes = notes, modified, url != ""
	return nil
}

func appendNotes(notes []Task, list []notification) []Task {
	for _, n := range list {
		source := "notification"
		if n.Reason == "mention" || n.Reason == "team_mention" {
			source = "mentioned"
		}
		t := Task{
			URL:     webURL(n.Subject.URL, n.Repository.HTMLURL),
			Title:   n.Subject.Title,
			Repo:    n.Repository.FullName,
			Updated: n.UpdatedAt,
			Source:  source,
		}
		// "author" is activity on something you opened, "comment" is activity where you took part.
		if n.Reason == "author" || n.Reason == "comment" {
			t.CommentAPI = n.Subject.LatestCommentURL
		}
		notes = append(notes, t)
	}
	return notes
}

// nextPage reads the "next" address from a Link header. Only API addresses are
// followed, so the token is never sent anywhere else.
func nextPage(link string) string {
	for _, part := range strings.Split(link, ",") {
		u, rel, ok := strings.Cut(strings.TrimSpace(part), ";")
		u = strings.Trim(u, "<>")
		if ok && strings.Contains(rel, `rel="next"`) && strings.HasPrefix(u, api+"/") {
			return u
		}
	}
	return ""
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
