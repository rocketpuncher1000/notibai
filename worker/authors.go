package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var refURL = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(pull|issues)/(\d+)$`)

// refOf says what a task page is: "pr" or "issue" and its number, or "" and 0 for anything else,
// such as a repository page.
func refOf(url string) (string, int) {
	m := refURL.FindStringSubmatch(url)
	if m == nil {
		return "", 0
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0
	}
	if m[1] == "pull" {
		return "pr", n
	}
	return "issue", n
}

// maxAuthorLookups caps how many new pages one sync asks about.
const maxAuthorLookups = 40

// addAuthors names who opened each pull request or issue that arrived only as a notification, since the
// notification list does not say. One batched request asks about the pages not seen before, and the answers
// are kept, so each page is asked about once. The author is only a label, so a failure is silent.
func (c *Client) addAuthors(ctx context.Context, found []Task) {
	if c.authors == nil {
		c.authors = map[string]string{}
	}
	for _, t := range found {
		if t.Author != "" {
			c.authors[t.URL] = t.Author
		}
	}
	var ask []string
	for _, t := range c.notes {
		if _, ok := c.authors[t.URL]; ok {
			continue
		}
		if kind, _ := refOf(t.URL); kind != "" && len(ask) < maxAuthorLookups {
			ask = append(ask, t.URL)
			c.authors[t.URL] = "" // not asked twice, even if the answer fails
		}
	}
	if len(ask) > 0 {
		for url, login := range c.lookUpAuthors(ctx, ask) {
			c.authors[url] = login
		}
	}
	for i := range c.notes {
		if c.notes[i].Author == "" {
			c.notes[i].Author = c.authors[c.notes[i].URL]
		}
	}
}

func (c *Client) lookUpAuthors(ctx context.Context, urls []string) map[string]string {
	var q strings.Builder
	q.WriteString("query{")
	for i, u := range urls {
		fmt.Fprintf(&q, ` a%d: resource(url:%q){... on Issue{author{login}} ... on PullRequest{author{login}}}`, i, u)
	}
	q.WriteString("}")
	body, err := json.Marshal(map[string]any{"query": q.String()})
	if err != nil {
		return nil
	}
	res, err := c.do(ctx, "POST", api+"/graphql", bytes.NewReader(body), nil)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	var out struct {
		Data map[string]*struct{ Author *struct{ Login string } }
	}
	if json.NewDecoder(res.Body).Decode(&out) != nil {
		return nil
	}
	found := map[string]string{}
	for i, u := range urls {
		if n := out.Data[fmt.Sprintf("a%d", i)]; n != nil && n.Author != nil {
			found[u] = n.Author.Login
		}
	}
	return found
}
