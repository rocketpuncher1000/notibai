package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCommentAPIOnlyMatchesComments(t *testing.T) {
	old := api
	api = "https://api.github.com"
	defer func() { api = old }()
	for url, want := range map[string]bool{
		"https://api.github.com/repos/a/b/issues/comments/55": true,
		"https://api.github.com/repos/a/b/pulls/comments/9":   true,
		"https://api.github.com/repos/a/b/pulls/529":          false, // no comment yet: the thread itself
		"https://api.github.com/repos/a/b/issues/529":         false,
		"https://evil.example/repos/a/b/issues/comments/55":   false,
		"https://api.github.com/repos/a/b/issues/comments/x":  false,
		"": false,
	} {
		if got := commentAPI(url); got != want {
			t.Errorf("%q: got %v, want %v", url, got, want)
		}
	}
}

func TestAddCommentsNamesWhoReplied(t *testing.T) {
	reads := map[string]int{}
	c, base := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		reads[r.URL.Path]++
		switch {
		case strings.HasSuffix(r.URL.Path, "/comments/1"):
			fmt.Fprint(w, `{"user":{"login":"Mia-Santos"}}`)
		case strings.HasSuffix(r.URL.Path, "/comments/2"):
			fmt.Fprint(w, `{"user":{"login":"CMosqueda"}}`) // you, in other letters
		case strings.HasSuffix(r.URL.Path, "/comments/3"):
			w.WriteHeader(404)
		case strings.HasSuffix(r.URL.Path, "/comments/7"):
			fmt.Fprint(w, `{"user":{"login":"vercel[bot]","type":"Bot"}}`)
		default:
			w.WriteHeader(502)
		}
	})
	c.Login = "cmosqueda"
	at := func(n int) string { return fmt.Sprintf("%s/repos/a/b/issues/comments/%d", base, n) }
	c.notes = []Task{
		{URL: "https://github.com/a/b/pull/1", Source: "notification", CommentAPI: at(1)},
		{URL: "https://github.com/a/b/pull/2", Source: "notification", CommentAPI: at(2)},
		{URL: "https://github.com/a/b/pull/3", Source: "notification", CommentAPI: at(3)},
		{URL: "https://github.com/a/b/pull/4", Source: "notification", CommentAPI: at(4)},
		{URL: "https://github.com/a/b/pull/5", Source: "mentioned", CommentAPI: at(1)},    // a mention stays a mention
		{URL: "https://github.com/a/b/pull/6", Source: "notification"},                    // CI or a merge: no comment
		{URL: "https://github.com/a/b/pull/7", Source: "notification", CommentAPI: at(7)}, // a bot is not a reply
	}
	c.addComments(context.Background())
	got := func(i int) string { return c.notes[i].Source + ":" + c.notes[i].Commenter }
	if got(0) != "comment:Mia-Santos" || got(1) != "notification:" || got(2) != "notification:" || got(3) != "notification:" || got(4) != "mentioned:" || got(5) != "notification:" || got(6) != "notification:" {
		t.Fatalf("%v", []string{got(0), got(1), got(2), got(3), got(4), got(5), got(6)})
	}

	c.addComments(context.Background())
	if got(0) != "comment:Mia-Santos" {
		t.Error("the answer is lost on the next sync", got(0))
	}
	for _, n := range []int{1, 2, 3} {
		if reads[fmt.Sprintf("/repos/a/b/issues/comments/%d", n)] != 1 {
			t.Errorf("comment %d was read %d times, want once", n, reads[fmt.Sprintf("/repos/a/b/issues/comments/%d", n)])
		}
	}
	if reads["/repos/a/b/issues/comments/4"] != 2 {
		t.Errorf("a failed read should be tried again, got %d reads", reads["/repos/a/b/issues/comments/4"])
	}
}

func TestRankPutsACommentWhereItCanBeSeen(t *testing.T) {
	tasks := []Task{
		{URL: "https://github.com/a/b/pull/7", Repo: "a/b", Title: "x", Source: "authored", Updated: time.Now()},
		{URL: "https://github.com/a/b/pull/7", Repo: "a/b", Title: "x", Source: "comment", Commenter: "mia", CommentAPI: "api/c/1"},
		{URL: "https://github.com/a/b/pull/8", Repo: "a/b", Title: "y", Source: "authored"},
	}
	items := Rank(tasks, nil)
	if len(items) != 2 || items[0].URL != "https://github.com/a/b/pull/7" {
		t.Fatalf("%+v", items)
	}
	it := items[0]
	if it.Kind != "comment" || it.Rank != rankMine || it.Reason != "New comment" || it.Commenter != "mia" || !strings.Contains(it.Why, "mia commented") {
		t.Errorf("%+v", it)
	}
	if items[1].Commenter != "" || items[1].Kind != "mine" {
		t.Errorf("a PR nobody commented on is unchanged: %+v", items[1])
	}
}

func TestACommentOnYourCheckedOutBranchStillAlerts(t *testing.T) {
	repos := []Repo{{Path: `C:\code\b`, Slugs: []string{"a/b"}, Branch: "feat/x"}}
	items := Rank([]Task{{URL: "https://github.com/a/b/pull/9", Repo: "a/b", Branch: "feat/x", Source: "comment", Commenter: "mia", CommentAPI: "api/c/1"}}, repos)
	if items[0].Kind != "branch" || items[0].Commenter != "mia" || !alertKind(items[0]) {
		t.Fatalf("%+v", items[0])
	}
}

func TestNewAlertsForComments(t *testing.T) {
	now := time.Now()
	withComment := func(c string) []Item {
		return []Item{{ID: "u1", Repo: "a/b", Title: "x", Kind: "mine", Reason: "Your pull request"}, {ID: "u2", Repo: "a/b", Title: "y", Kind: "comment", Reason: "New comment", Commenter: "mia", comment: c}}
	}
	// First sync: silent, but remembered.
	fresh, seen := newAlerts(withComment("c1"), nil, Config{}, now)
	if len(fresh) != 0 {
		t.Fatalf("the first sync should be silent: %+v", fresh)
	}
	// Same comment again: nothing.
	if fresh, seen = newAlerts(withComment("c1"), seen, Config{}, now); len(fresh) != 0 {
		t.Fatalf("an old comment rang again: %+v", fresh)
	}
	// A different comment on the same task: one alert.
	fresh, seen = newAlerts(withComment("c2"), seen, Config{}, now)
	if len(fresh) != 1 || fresh[0].ID != "u2" {
		t.Fatalf("%+v", fresh)
	}
	m := alertMessage(fresh, Config{})
	if m["title"] != "mia commented" || m["body"] != "a/b: y" {
		t.Errorf("%v", m)
	}
	// Muted repositories stay quiet.
	if fresh, _ = newAlerts(withComment("c3"), seen, Config{Muted: map[string]bool{"a/b": true}}, now); len(fresh) != 0 {
		t.Errorf("a muted repository rang: %+v", fresh)
	}
}

// TestLiveReadCommenter reads one real comment. Run it with NOTIBAI_LIVE_TOKEN and NOTIBAI_LIVE_COMMENT
// set to the API address of a comment.
func TestLiveReadCommenter(t *testing.T) {
	token, url := os.Getenv("NOTIBAI_LIVE_TOKEN"), os.Getenv("NOTIBAI_LIVE_COMMENT")
	if token == "" || url == "" {
		t.Skip("set NOTIBAI_LIVE_TOKEN and NOTIBAI_LIVE_COMMENT to run against GitHub")
	}
	if !commentAPI(url) {
		t.Fatalf("not a comment address: %s", url)
	}
	who, ok := NewClient(token).readCommenter(context.Background(), url)
	t.Logf("commenter %q ok=%v", who, ok)
	if !ok || who == "" {
		t.Fatal("could not read the commenter")
	}
}
