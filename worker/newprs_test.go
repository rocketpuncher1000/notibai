package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNewPRQuery(t *testing.T) {
	q := newPRQuery([]string{"acme/api", `evil"){x}/y`, "no-slash", "acme/web"})
	if !strings.Contains(q, `repository(owner:"acme",name:"api")`) || !strings.Contains(q, `repository(owner:"acme",name:"web")`) {
		t.Errorf("good repositories missing: %s", q)
	}
	if strings.Contains(q, "evil") || strings.Contains(q, "no-slash") {
		t.Errorf("a remote that is not a plain owner/name must be left out: %s", q)
	}
}

func prJSON(url, author, typ string, draft bool, created time.Time) string {
	d := "false"
	if draft {
		d = "true"
	}
	return `{"url":"` + url + `","title":"T ` + url + `","createdAt":"` + created.Format(time.RFC3339) + `","updatedAt":"` + created.Format(time.RFC3339) + `","isDraft":` + d +
		`,"headRefName":"feat/x","author":{"login":"` + author + `","__typename":"` + typ + `"},"repository":{"nameWithOwner":"Acme/API"},"headRepository":{"nameWithOwner":"Acme/API"}}`
}

func TestNewPRTasks(t *testing.T) {
	now := time.Now()
	body := `{"data":{"r0":{"pullRequests":{"nodes":[` + strings.Join([]string{
		prJSON("https://github.com/acme/api/pull/1", "jay", "User", false, now.Add(-time.Hour)),
		prJSON("https://github.com/acme/api/pull/2", "jay", "User", true, now.Add(-time.Hour)),        // draft
		prJSON("https://github.com/acme/api/pull/3", "dependabot", "Bot", false, now.Add(-time.Hour)), // bot
		prJSON("https://github.com/acme/api/pull/4", "Me", "User", false, now.Add(-time.Hour)),        // mine, any case
		prJSON("https://github.com/acme/api/pull/5", "jay", "User", false, now.Add(-8*24*time.Hour)),  // too old
		prJSON("https://github.com/acme/api/pull/6", "mira", "User", false, now.Add(-6*24*time.Hour)), // inside the window
	}, ",") + `]}},"r1":null},"errors":[{"type":"NOT_FOUND"}]}`
	got := newPRTasks([]byte(body), "me", now)
	if len(got) != 2 || got[0].URL != "https://github.com/acme/api/pull/1" && got[1].URL != "https://github.com/acme/api/pull/1" {
		t.Fatalf("got %+v", got)
	}
	for _, g := range got {
		if g.Source != "new" || g.Author == "" || g.Branch != "feat/x" {
			t.Errorf("task fields: %+v", g)
		}
	}
	if newPRTasks([]byte("not json"), "me", now) != nil {
		t.Error("garbage must give nothing")
	}
}

func TestNewPRRanksQuietlyInLocal(t *testing.T) {
	repos := []Repo{{Path: `C:\code\api`, Slugs: []string{"acme/api"}, Branch: "main"}}
	tasks := []Task{
		{URL: "https://github.com/acme/api/pull/418", Title: "Reading position", Repo: "Acme/API", Source: "new", Author: "mia-santos", Branch: "s7/x"},
		{URL: "https://github.com/other/far/pull/1", Title: "Not cloned", Repo: "other/far", Source: "new"},
		{URL: "https://github.com/acme/api/pull/9", Title: "Asked of me", Repo: "acme/api", Source: "review"},
		{URL: "https://github.com/acme/api/pull/9", Title: "Asked of me", Repo: "acme/api", Source: "new"},
	}
	items := Rank(tasks, repos)
	if len(items) != 2 {
		t.Fatalf("an uncloned new PR must be dropped, and the same PR must merge: %+v", items)
	}
	by := map[string]Item{}
	for _, it := range items {
		by[it.URL] = it
	}
	n := by["https://github.com/acme/api/pull/418"]
	if n.Rank != rankLocal || n.Reason != "New pull request" || n.Kind != "local" || !n.Local || !strings.Contains(n.Why, "mia-santos") {
		t.Errorf("new PR: %+v", n)
	}
	if alertKind(n) {
		t.Error("a new pull request must never ping")
	}
	if r := by["https://github.com/acme/api/pull/9"]; r.Rank != rankReview || r.Reason != "Review requested" {
		t.Errorf("a requested review keeps its higher rank: %+v", r)
	}
}

func TestClientNewPRs(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		queries = append(queries, string(b))
		io.WriteString(w, `{"data":{"r0":{"pullRequests":{"nodes":[`+prJSON("https://github.com/acme/api/pull/418", "jay", "User", false, time.Now().Add(-time.Minute))+`]}}}}`)
	}))
	defer srv.Close()
	old := api
	api = srv.URL
	defer func() { api = old }()

	c := &Client{token: "t", Login: "me", http: srv.Client(), NewPRs: []string{"acme/api"}}
	if got := c.newPRs(t.Context()); len(got) != 1 || got[0].Author != "jay" {
		t.Errorf("got %+v", got)
	}
	many := make([]string, 70)
	for i := range many {
		many[i] = "acme/r" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	queries = nil
	c.NewPRs = many
	c.newPRs(t.Context())
	if len(queries) != 2 { // 70 repositories are capped at 40, which is two requests of 20
		t.Errorf("requests = %d, want 2", len(queries))
	}
}

func TestCloneSlugs(t *testing.T) {
	got := cloneSlugs([]Repo{{Slugs: []string{"b/x", "a/y"}}, {Slugs: []string{"a/y", "c/z"}}})
	if strings.Join(got, ",") != "a/y,b/x,c/z" {
		t.Errorf("got %v", got)
	}
}

// Runs against the real GitHub API: NOTIBAI_LIVE_TOKEN=... NOTIBAI_LIVE_REPO=owner/name go test -run Live -v
func TestLiveNewPRs(t *testing.T) {
	token, repo := os.Getenv("NOTIBAI_LIVE_TOKEN"), os.Getenv("NOTIBAI_LIVE_REPO")
	if token == "" || repo == "" {
		t.Skip("set NOTIBAI_LIVE_TOKEN and NOTIBAI_LIVE_REPO to run against GitHub")
	}
	c := NewClient(token)
	if err := c.Verify(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.NewPRs = []string{strings.ToLower(repo)}
	got := c.newPRs(t.Context())
	for _, g := range got {
		t.Logf("%s | %s | by %s", g.URL, g.Title, g.Author)
	}
	if len(got) == 0 {
		t.Error("no new pull requests found")
	}
}
