package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	newPRDays    = 7  // how long a new pull request stays in the Local tab
	newPRPerRepo = 10 // the newest open pull requests read from each repository
	newPRBatch   = 20 // repositories per request
	newPRRepos   = 40 // repositories read at most
)

var slugRe = regexp.MustCompile(`^[a-z0-9._-]+/[a-z0-9._-]+$`)

// newPRQuery asks for the newest open pull requests of each repository, one request for many.
// Slugs come from git remotes on disk, so anything that is not a plain owner/name is left out.
func newPRQuery(slugs []string) string {
	var b strings.Builder
	b.WriteString("query{")
	for i, s := range slugs {
		owner, name, ok := strings.Cut(s, "/")
		if !ok || !slugRe.MatchString(s) {
			continue
		}
		fmt.Fprintf(&b, ` r%d: repository(owner:%q,name:%q){pullRequests(states:OPEN,first:%d,orderBy:{field:CREATED_AT,direction:DESC}){nodes{url title createdAt updatedAt isDraft headRefName author{login __typename} repository{nameWithOwner} headRepository{nameWithOwner}}}}`,
			i, owner, name, newPRPerRepo)
	}
	b.WriteString(" }")
	return b.String()
}

// newPRTasks keeps what a person would want to know about: pull requests other people opened
// recently and have not left as a draft. Bots are skipped so a dependency updater does not fill the list.
func newPRTasks(body []byte, login string, now time.Time) []Task {
	var out struct {
		Data map[string]*struct {
			PullRequests struct {
				Nodes []struct {
					URL, Title, HeadRefName string
					CreatedAt, UpdatedAt    time.Time
					IsDraft                 bool
					Author                  *struct {
						Login    string
						Typename string `json:"__typename"`
					}
					Repository     struct{ NameWithOwner string }
					HeadRepository *struct{ NameWithOwner string }
				}
			}
		}
	}
	if json.Unmarshal(body, &out) != nil {
		return nil
	}
	var tasks []Task
	cutoff := now.Add(-newPRDays * 24 * time.Hour)
	for _, repo := range out.Data { // null for a repository this token cannot see
		if repo == nil {
			continue
		}
		for _, n := range repo.PullRequests.Nodes {
			author := ""
			if n.Author != nil {
				if n.Author.Typename == "Bot" {
					continue
				}
				author = n.Author.Login
			}
			if n.URL == "" || n.IsDraft || n.CreatedAt.Before(cutoff) || strings.EqualFold(author, login) {
				continue
			}
			t := Task{URL: n.URL, Title: n.Title, Repo: n.Repository.NameWithOwner, Updated: n.UpdatedAt, Source: "new", Branch: n.HeadRefName, Author: author}
			if n.HeadRepository != nil {
				t.HeadRepo = n.HeadRepository.NameWithOwner
			}
			tasks = append(tasks, t)
		}
	}
	return tasks
}

// newPRs reads new pull requests in the cloned repositories. It is best effort: a repository that
// cannot be read, or a failed request, just adds nothing. The main search reports real problems.
func (c *Client) newPRs(ctx context.Context) []Task {
	slugs := c.NewPRs
	if len(slugs) > newPRRepos {
		slugs = slugs[:newPRRepos]
	}
	var tasks []Task
	for len(slugs) > 0 {
		n := min(len(slugs), newPRBatch)
		batch := slugs[:n]
		slugs = slugs[n:]
		body, err := json.Marshal(map[string]string{"query": newPRQuery(batch)})
		if err != nil {
			continue
		}
		res, err := c.do(ctx, "POST", api+"/graphql", bytes.NewReader(body), nil)
		if err != nil {
			return tasks
		}
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			tasks = append(tasks, newPRTasks(buf.Bytes(), c.Login, time.Now())...)
		}
	}
	return tasks
}

// cloneSlugs lists each cloned GitHub repository once, in a steady order.
func cloneSlugs(repos []Repo) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range repos {
		for _, s := range r.Slugs {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}
