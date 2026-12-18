package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRefOf(t *testing.T) {
	for url, want := range map[string]struct {
		kind string
		n    int
	}{
		"https://github.com/a/b/pull/418":                  {"pr", 418},
		"https://github.com/a/b/issues/2":                  {"issue", 2},
		"https://github.com/a/b":                           {"", 0},
		"https://github.com/a/b/pull/12/x":                 {"", 0},
		"https://github.com/a/b/actions/9":                 {"", 0},
		"https://example.com/a/b/pull/1":                   {"", 0},
		"https://github.com/a/b/pull/99999999999999999999": {"", 0},
	} {
		if kind, n := refOf(url); kind != want.kind || n != want.n {
			t.Errorf("%s: got %q %d, want %q %d", url, kind, n, want.kind, want.n)
		}
	}
}

func TestSearchReadsTheAuthor(t *testing.T) {
	nodes := []node{
		{URL: "https://github.com/a/b/pull/1", Author: &struct{ Login string }{"sam"}},
		{URL: "https://github.com/a/b/issues/2"}, // a deleted account has no author
	}
	got := appendTasks(nil, "review", nodes)
	if got[0].Author != "sam" || got[1].Author != "" {
		t.Fatalf("%+v", got)
	}
}

func TestRankCarriesNumberTypeAndAuthor(t *testing.T) {
	items := Rank([]Task{
		{URL: "https://github.com/a/b/pull/7", Repo: "a/b", Source: "notification"},
		{URL: "https://github.com/a/b/pull/7", Repo: "a/b", Source: "review", Author: "sam"},
		{URL: "https://github.com/a/b/issues/3", Repo: "a/b", Source: "assigned", Author: "mia"},
		{URL: "https://github.com/a/b", Repo: "a/b", Source: "notification"},
	}, nil)
	by := map[string]Item{}
	for _, it := range items {
		by[it.URL] = it
	}
	if p := by["https://github.com/a/b/pull/7"]; p.Number != 7 || p.Type != "pr" || p.Author != "sam" {
		t.Errorf("pull request: %+v", p)
	}
	if i := by["https://github.com/a/b/issues/3"]; i.Number != 3 || i.Type != "issue" || i.Author != "mia" {
		t.Errorf("issue: %+v", i)
	}
	if r := by["https://github.com/a/b"]; r.Number != 0 || r.Type != "" || r.Author != "" {
		t.Errorf("repository page: %+v", r)
	}
}

func TestAddAuthorsAsksOnceForNotificationOnlyPages(t *testing.T) {
	asked := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		b, _ := io.ReadAll(r.Body)
		q := string(b)
		for _, want := range []string{"pull/5", "issues/6"} {
			if !strings.Contains(q, want) {
				t.Errorf("the query leaves out %s: %s", want, q)
			}
		}
		if strings.Contains(q, "pull/1\"") || strings.Contains(q, "actions") {
			t.Errorf("asked about a page that is known or is not a pull request or issue: %s", q)
		}
		fmt.Fprint(w, `{"data":{"a0":{"author":{"login":"mia"}},"a1":null}}`)
	})
	c.notes = []Task{
		{URL: "https://github.com/a/b/pull/5", Source: "notification"},
		{URL: "https://github.com/a/b/issues/6", Source: "notification"},
		{URL: "https://github.com/a/b/pull/1", Source: "notification"},
		{URL: "https://github.com/a/b/actions/runs/9", Source: "notification"},
	}
	found := []Task{{URL: "https://github.com/a/b/pull/1", Author: "sam"}}
	c.addAuthors(context.Background(), found)
	if c.notes[0].Author != "mia" || c.notes[1].Author != "" || c.notes[2].Author != "sam" || c.notes[3].Author != "" {
		t.Fatalf("%+v", c.notes)
	}
	c.addAuthors(context.Background(), found) // a later sync costs nothing
	if asked != 1 {
		t.Errorf("GitHub was asked %d times, want 1", asked)
	}
}

func TestAddAuthorsSurvivesAFailure(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) })
	c.notes = []Task{{URL: "https://github.com/a/b/pull/5", Source: "notification"}}
	c.addAuthors(context.Background(), nil)
	if c.notes[0].Author != "" {
		t.Fatal(c.notes[0])
	}
}
