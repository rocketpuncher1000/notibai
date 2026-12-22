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

func TestForkWithTheSameBranchNameIsNotYourBranch(t *testing.T) {
	repos := []Repo{{Slugs: []string{"acme/api"}, Branch: "develop"}}
	items := Rank([]Task{
		{URL: "fork", Repo: "acme/api", HeadRepo: "sam/api", Branch: "develop", Source: "new"},
		{URL: "same", Repo: "acme/api", HeadRepo: "Acme/API", Branch: "develop", Source: "new"},
		{URL: "own", Repo: "acme/api", HeadRepo: "me/api", Branch: "develop", Source: "authored"},
	}, repos)
	got := map[string]string{}
	for _, it := range items {
		got[it.ID] = it.Kind
	}
	if got["fork"] != "local" {
		t.Errorf("another person's fork is only a new pull request: %q", got["fork"])
	}
	if got["same"] != "branch" || got["own"] != "branch" {
		t.Errorf("same repository = %q, your own from a fork = %q, want branch", got["same"], got["own"])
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

func TestRankKindAndOverlap(t *testing.T) {
	repos := []Repo{{Path: `C:\r\api`, Slugs: []string{"acme/api"}, Branch: "main", Changed: []string{"auth/login.go", "README.md"}}}
	items := Rank([]Task{
		{URL: "pr", Repo: "acme/api", Source: "mentioned", Branch: "feat/x", Files: []string{"auth/login.go", "auth/token.go"}},
		{URL: "far", Repo: "acme/web", Source: "review", Files: []string{"auth/login.go"}},
		{URL: "mine", Repo: "acme/docs", Source: "authored"},
		{URL: "note", Repo: "acme/api", Source: "notification"},
	}, repos)
	got := map[string]Item{}
	for _, it := range items {
		got[it.ID] = it
	}
	if it := got["pr"]; it.Kind != "mention" || len(it.Overlap) != 1 || it.Overlap[0] != "auth/login.go" {
		t.Errorf("pr = kind %q overlap %v", it.Kind, it.Overlap)
	}
	if it := got["far"]; it.Kind != "review" || len(it.Overlap) != 0 {
		t.Errorf("a repository that is not cloned cannot overlap: %+v", it)
	}
	if got["mine"].Kind != "mine" || got["note"].Kind != "local" {
		t.Errorf("kinds: mine=%q note=%q", got["mine"].Kind, got["note"].Kind)
	}
}

func TestOverlap(t *testing.T) {
	if got := overlap([]string{"a", "b", "c"}, []string{"c", "a", "z"}); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Errorf("got %v", got)
	}
	if overlap(nil, []string{"a"}) != nil || overlap([]string{"a"}, nil) != nil {
		t.Error("no files means no overlap")
	}
}

func TestMutedAndHiddenCount(t *testing.T) {
	now := time.Now()
	items := []Item{
		{ID: "a", Repo: "Acme/Noisy"},
		{ID: "b", Repo: "acme/api"},
		{ID: "c", Repo: "acme/api", Updated: now},
		{ID: "d", Repo: "acme/api"},
	}
	cfg := Config{
		Muted:   map[string]bool{"acme/noisy": true},
		Done:    map[string]time.Time{"b": now},
		Snoozed: map[string]time.Time{"d": now.Add(time.Hour), "a": now.Add(time.Hour)},
	}
	got := Visible(items, cfg, now)
	if len(got) != 1 || got[0].ID != "c" {
		t.Errorf("visible = %+v", got)
	}
	if n := CountHidden(items, cfg, now); n != 2 { // b and d; a is muted, so Restore would not bring it back
		t.Errorf("hidden = %d, want 2", n)
	}
}

func TestNewAlerts(t *testing.T) {
	now := time.Now()
	items := []Item{
		{ID: "rev", Kind: "review", Repo: "acme/api", Title: "Add limits", Reason: "Review requested"},
		{ID: "mention-local", Kind: "mention", Local: true},
		{ID: "mention-far", Kind: "mention"},
		{ID: "branch", Kind: "branch", Local: true},
		{ID: "muted", Kind: "review", Repo: "acme/noisy"},
		{ID: "snoozed", Kind: "review", Repo: "acme/api"},
		{ID: "old", Kind: "assigned", Local: true},
	}
	cfg := Config{Muted: map[string]bool{"acme/noisy": true}, Snoozed: map[string]time.Time{"snoozed": now.Add(time.Hour)}}

	if fresh, cur := newAlerts(items, nil, cfg, now); len(fresh) != 0 || len(cur) != 5 {
		t.Errorf("the first sync must stay quiet but remember: fresh %d, remembered %d", len(fresh), len(cur))
	}
	fresh, cur := newAlerts(items, map[string]bool{"old": true}, cfg, now)
	if len(fresh) != 2 || fresh[0].ID != "rev" || fresh[1].ID != "mention-local" {
		t.Errorf("fresh = %+v", fresh)
	}
	if again, _ := newAlerts(items, cur, cfg, now); len(again) != 0 {
		t.Errorf("the same tasks must not ring twice: %+v", again)
	}
	if !cur["muted"] || !cur["snoozed"] {
		t.Error("muted and snoozed tasks are remembered so they stay quiet when they come back")
	}
}

func TestAlertMessage(t *testing.T) {
	one := alertMessage([]Item{{ID: "a", Repo: "acme/api", Title: "Add limits", Reason: "Review requested"}}, Config{})
	if one["title"] != "Review requested" || one["body"] != "acme/api: Add limits" || one["toast"] != true || one["popup"] != true {
		t.Errorf("one task: %v", one)
	}
	two := alertMessage([]Item{{ID: "a", Repo: "r", Title: "t", Reason: "Mentioned you"}, {ID: "b"}}, Config{ToastsOff: true, PopupOff: true})
	if two["title"] != "2 new tasks need you" || two["count"] != 2 || two["toast"] != false || two["popup"] != false {
		t.Errorf("two tasks: %v", two)
	}
}
