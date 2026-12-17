package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.7.0", "0.6.0", true},
		{"v0.6.1", "0.6.0", true},
		{"v1.0.0", "0.9.9", true},
		{"v0.10.0", "0.9.0", true}, // numbers, not text
		{"v0.6.0", "0.6.0", false},
		{"v0.5.0", "0.6.0", false},
		{"v0.7.0-beta.1", "0.6.0", true},
		{"nightly", "0.6.0", false},
		{"v0.7.0", "dev", false},
	} {
		if got := newer(c.latest, c.current); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func fakeReleases(t *testing.T, status int, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the update check must not send the token")
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	old := releasesAPI
	releasesAPI = srv.URL
	t.Cleanup(func() { srv.Close(); releasesAPI = old })
}

func TestCheckUpdate(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name         string
		status       int
		body         string
		state, inMsg string
	}{
		{"available", 200, `{"tag_name":"v0.7.0","html_url":"https://github.com/rocketpuncher1000/notibai/releases/tag/v0.7.0"}`, "available", ""},
		{"up to date", 200, `{"tag_name":"v0.6.0","html_url":"https://github.com/rocketpuncher1000/notibai/releases/tag/v0.6.0"}`, "latest", ""},
		{"no releases", 404, `{}`, "error", "No releases"},
		{"rate limited", 403, `{}`, "error", "limiting"},
		{"server error", 502, ``, "error", "502"},
		{"garbage", 200, `<html>`, "error", "could not read"},
	}
	for _, c := range cases {
		fakeReleases(t, c.status, c.body)
		u := checkUpdate(ctx, http.DefaultClient, "0.6.0")
		if u.State != c.state || !strings.Contains(u.Message, c.inMsg) {
			t.Errorf("%s: %+v", c.name, u)
		}
	}

	fakeReleases(t, 200, `{"tag_name":"v0.7.0","html_url":"https://evil.example/download.exe"}`)
	if u := checkUpdate(ctx, http.DefaultClient, "0.6.0"); u.URL != releasesPage || u.Latest != "0.7.0" {
		t.Errorf("a foreign link must be replaced by the releases page: %+v", u)
	}
	if u := checkUpdate(ctx, http.DefaultClient, "dev"); u.State != "error" {
		t.Errorf("unreadable own version: %+v", u)
	}
	releasesAPI = "http://127.0.0.1:1/"
	if u := checkUpdate(ctx, http.DefaultClient, "0.6.0"); u.State != "error" || !strings.Contains(u.Message, "Could not connect") || strings.Contains(u.Message, "tries again") {
		t.Errorf("offline: %+v", u)
	}
}
