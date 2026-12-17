package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	repoSlug     = "rocketpuncher1000/notibai"
	releasesPage = "https://github.com/" + repoSlug + "/releases"
)

// releasesAPI is a variable so tests can point it at a local server.
var releasesAPI = api + "/repos/" + repoSlug + "/releases/latest"

// updateInfo is what the person sees under Settings, General. State is "", "checking", "latest",
// "available" or "error".
type updateInfo struct {
	State   string `json:"state"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	URL     string `json:"url"`
	Message string `json:"message"`
	Checked string `json:"checked"`
}

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

func parseVersion(s string) ([3]int, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

// newer reports whether latest is a higher version than current. Versions that cannot be read
// are never reported as newer, so an odd tag never nags.
func newer(latest, current string) bool {
	l, ok1 := parseVersion(latest)
	c, ok2 := parseVersion(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// checkUpdate asks GitHub for the latest published release. It sends no token and nothing about
// the person: only the request itself, as any browser would.
func checkUpdate(ctx context.Context, client *http.Client, current string) updateInfo {
	u := updateInfo{Current: current, Checked: time.Now().Format(time.RFC3339)}
	fail := func(msg string) updateInfo { u.State, u.Message = "error", msg; return u }
	if _, ok := parseVersion(current); !ok {
		return fail("NotiBai could not read its own version number.")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", releasesAPI, nil)
	if err != nil {
		return fail(err.Error())
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "notibai")
	res, err := client.Do(req)
	if err != nil {
		// A manual check is not retried, so leave out the sentence about retrying.
		return fail(strings.ReplaceAll(reachError(err).Error(), " NotiBai tries again every minute.", ""))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return fail("No releases have been published yet.")
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		return fail("GitHub is limiting requests from this connection. Try again in a few minutes.")
	case res.StatusCode != http.StatusOK:
		return fail(fmt.Sprintf("GitHub could not answer the update check (%s).", res.Status))
	}
	var rel struct {
		Tag string `json:"tag_name"`
		URL string `json:"html_url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil || rel.Tag == "" {
		return fail("GitHub sent an answer NotiBai could not read.")
	}
	u.Latest = strings.TrimPrefix(rel.Tag, "v")
	// Only ever send the person to this project's own release pages.
	u.URL = releasesPage
	if strings.HasPrefix(rel.URL, releasesPage+"/") {
		u.URL = rel.URL
	}
	u.State = "latest"
	if newer(rel.Tag, current) {
		u.State = "available"
	}
	return u
}
