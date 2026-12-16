package main

import (
	"testing"
	"time"
)

func TestParseSlug(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/Acme/API.git":       "acme/api",
		"git@github.com:acme/api.git":           "acme/api",
		"ssh://git@ssh.github.com:443/acme/api": "acme/api",
		"git@github-work:acme/api":              "acme/api",
		"https://gitlab.com/acme/api.git":       "",
		"https://github.com.evil.test/acme/api": "",
		`C:\repos\bare.git`:                     "",
	} {
		if got := parseSlug(in); got != want {
			t.Errorf("parseSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRankOrderAndMerge(t *testing.T) {
	repos := []Repo{{Slugs: []string{"acme/api"}, Branch: "feat/login"}}
	items := Rank([]Task{
		{URL: "rest", Repo: "acme/docs", Source: "notification"},
		{URL: "local", Repo: "acme/api", Source: "notification"},
		{URL: "mention", Repo: "acme/reports", Source: "mentioned"},
		{URL: "branch", Repo: "Acme/API", Source: "authored", Branch: "feat/login"},
		{URL: "review", Repo: "acme/other", Source: "review"},
		{URL: "review", Repo: "acme/other", Source: "notification"},
	}, repos)
	want := []string{"review", "branch", "mention", "local", "rest"}
	if len(items) != len(want) {
		t.Fatalf("got %d items, want %d", len(items), len(want))
	}
	for i, id := range want {
		if items[i].ID != id || items[i].Rank != i+1 {
			t.Errorf("item %d = %s rank %d, want %s", i, items[i].ID, items[i].Rank, id)
		}
	}
}

func TestVisible(t *testing.T) {
	now := time.Now()
	items := []Item{{ID: "done", Updated: now}, {ID: "changed", Updated: now}, {ID: "snoozed"}, {ID: "plain"}, {ID: "pinned"}}
	got := Visible(items, Config{
		Done:    map[string]time.Time{"done": now, "changed": now.Add(-time.Hour)},
		Snoozed: map[string]time.Time{"snoozed": now.Add(time.Hour)},
		Pinned:  map[string]bool{"pinned": true},
	}, now)
	if len(got) != 3 || got[0].ID != "pinned" || got[1].ID != "changed" || got[2].ID != "plain" {
		t.Errorf("unexpected: %+v", got)
	}
}

func TestWebURL(t *testing.T) {
	if got := webURL(api+"/repos/a/b/pulls/3", "x"); got != "https://github.com/a/b/pull/3" {
		t.Error(got)
	}
	if got := webURL("", "https://github.com/a/b"); got != "https://github.com/a/b" {
		t.Error(got)
	}
}

func TestOpenURLRefusesOtherHosts(t *testing.T) {
	if openURL(Browser{}, "file:///c:/x.exe") == nil {
		t.Error("expected refusal")
	}
}
